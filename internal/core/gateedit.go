package core

import (
	"errors"
	"fmt"
	"strings"

	"github.com/flatpark/gate/deploy"
	"github.com/flatpark/gate/gateconf"

	"github.com/flatpark/parkland/internal/installs"
)

// Changes of the gate panel. The switch is the app's override
// (gateswitch.go); the level and the lists are config.yaml, written by
// gateconf.Edit (comments and layout kept, the stamp of what the page
// read checked against the disk). After every change the apps it
// concerns are synced (deploy.Sync: their policy and shims), and their
// entries written again when the level moved into or out of full (full
// has the host's files).

// GateEdit is one change of the panel. Op is one of
//
// on an app's page:
//
//	on            switch on (Level: the level to run at; "" keeps the
//	              effective one, or the packager's or fallback when that
//	              is off)
//	off           switch off: the switch's entries and ROOT/apps/<id> go,
//	              config.yaml keeps the app's section only when it names
//	              commands (dropLevels)
//	level         Level for the app
//	clear-level   drop the app's own level (it inherits default:)
//	add, remove   Name in List (forward, local, shims); removing a name the
//	              app inherits writes -name, adding one back drops it
//	place         Name in List and in no other list, in one change: a
//	              command has one place. List "" takes it out of all
//	follow-global delete apps.<id>: the app follows the global settings
//	upgrade       move the app to the newest payload (the carried one)
//	repair        deploy the payload again and point the app at it (its
//	              payload is gone)
//
// on the global page:
//
//	level         default: (picking it for apps switched on)
//	add, remove, place
//	              Name in the global List (local, shims)
//	              or a directory in include_path or exclude_path
//	use-login     On: use_login_shell_path
//	off-all       switch every app off
//	gc            remove what nothing uses below ROOT (gateTidy)
//	delete-unused Name: the app id of what gate keeps for an app
//	              no longer installed or switched off (GatePanel.Unused), "*" all of them:
//	              its apps.<id>, ROOT/apps/<id>, status file and the
//	              switch's entries in its override
//	repair        Name: the app id of a leftover (deploy.Check): an app no
//	              longer installed loses the entries, the others are
//	              repaired as on their page
//
// Stamp is GatePanel.Stamp and Revision Detail.Revision of the page the
// change was made on.
type GateEdit struct {
	Op       string `json:"op"`
	Level    string `json:"level,omitempty"`
	List     string `json:"list,omitempty"`
	Name     string `json:"name,omitempty"`
	On       bool   `json:"on,omitempty"`
	Stamp    string `json:"stamp"`
	Revision string `json:"revision"`
}

// GateEffect is when a change takes effect (gateconf.Effect, for the
// page to put into words) and what happened to the switch.
type GateEffect struct {
	// Changed: config.yaml was changed (false: the change was there
	// already).
	Changed bool `json:"changed"`
	// Wider: at the app's next request; Narrower: within about 30 seconds,
	// at once on a restart; Restart: only once the app starts again.
	Wider        bool `json:"wider,omitempty"`
	Narrower     bool `json:"narrower,omitempty"`
	Restart      bool `json:"restart,omitempty"`
	ShimsChanged bool `json:"shims_changed,omitempty"`
	// Global: the change is of the global settings, and the effect is
	// that on the apps that follow them.
	Global bool `json:"global,omitempty"`
	// SwitchedOn, SwitchedOff: the switch (restart the app). Rewrote: the
	// app's override entries were written again (another payload, the
	// host's files of full): a restart.
	SwitchedOn  bool `json:"switched_on,omitempty"`
	SwitchedOff bool `json:"switched_off,omitempty"`
	// Kept: switched off, config.yaml still has the commands set for it.
	Kept    bool `json:"kept,omitempty"`
	Rewrote bool `json:"rewrote,omitempty"`
	// Level the app runs at now (on), Version the payload.
	Level   string `json:"level,omitempty"`
	Version string `json:"version,omitempty"`
	// Apps: how many apps were synced or switched off (global page);
	// Removed: what gc removed; Errors: apps a step failed for.
	Apps int `json:"apps,omitempty"`
	// Deleted: the apps delete-unused deleted what was kept for.
	Deleted int      `json:"deleted,omitempty"`
	Removed []string `json:"removed,omitempty"`
	Errors  []string `json:"errors,omitempty"`
	// Tidied: the change was gc (Removed empty when it found nothing);
	// Busy: what it kept because running apps use it.
	Tidied bool       `json:"tidied,omitempty"`
	Busy   []GateBusy `json:"busy,omitempty"`
}

// gateOps turns a change of config.yaml into gateconf operations (none
// for the other changes).
func gateOps(app string, e GateEdit) ([]gateconf.Op, error) {
	switch e.Op {
	case "level":
		l, ok := gateconf.ParseLevel(e.Level)
		if !ok {
			return nil, fmt.Errorf("unknown level %q", e.Level)
		}
		if l == gateconf.Off {
			return nil, errors.New("off is the switch, not a level")
		}
		return []gateconf.Op{gateconf.SetLevel(app, l)}, nil
	case "clear-level":
		if app == "" {
			return nil, errors.New("default: cannot be cleared")
		}
		return []gateconf.Op{gateconf.ClearLevel(app)}, nil
	case "add", "remove":
		switch e.List {
		case gateconf.KeyForward, gateconf.KeyLocal, gateconf.KeyShims:
		default:
			return nil, fmt.Errorf("unknown list %q", e.List)
		}
		if e.Op == "add" {
			return []gateconf.Op{gateconf.Add(app, e.List, e.Name)}, nil
		}
		return []gateconf.Op{gateconf.Remove(app, e.List, e.Name)}, nil
	case "place":
		return placeOps(app, e.List, e.Name)
	case "use-login":
		if app != "" {
			return nil, errors.New("use_login_shell_path is global")
		}
		return []gateconf.Op{gateconf.UseLogin(e.On)}, nil
	case "follow-global":
		if app == "" {
			return nil, errors.New("the global settings have no app to delete")
		}
		return []gateconf.Op{gateconf.DeleteApp(app)}, nil
	case "on", "off", "upgrade", "repair":
		return nil, nil
	case "off-all", "gc", "delete-unused":
		if app != "" {
			return nil, fmt.Errorf("%s is a change of the global page", e.Op)
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unknown change %q", e.Op)
}

// placeOps puts name in list and takes it out of the others ("": out of
// all). The add comes first, so that apps.<id> is never empty in between.
// On the global page a path is a directory of the search path: it is in
// include_path or exclude_path.
func placeOps(app, list, name string) ([]gateconf.Op, error) {
	var ops []gateconf.Op
	if dir := list == gateconf.KeyInclude || list == gateconf.KeyExclude; app == "" && (dir || list == "" && strings.Contains(name, "/")) {
		if dir {
			ops = append(ops, gateconf.Add("", list, name))
		}
		for _, l := range []string{gateconf.KeyInclude, gateconf.KeyExclude} {
			if l != list {
				ops = append(ops, gateconf.Remove("", l, name))
			}
		}
		return ops, nil
	}
	switch list {
	case "":
	case gateconf.KeyForward, gateconf.KeyLocal, gateconf.KeyShims:
		ops = append(ops, gateconf.Add(app, list, name))
	default:
		return nil, fmt.Errorf("unknown list %q", list)
	}
	for _, l := range []string{gateconf.KeyForward, gateconf.KeyLocal, gateconf.KeyShims} {
		// forward is per app, and the only list that takes paths.
		if l == list || (l == gateconf.KeyForward && app == "") || (l != gateconf.KeyForward && !gateconf.ValidName(name)) {
			continue
		}
		ops = append(ops, gateconf.Remove(app, l, name))
	}
	return ops, nil
}

// GatePreview is what switching on, or a change of the level, would
// add to the app's override, for the page to ask first.
type GatePreview struct {
	// Level the app would run at.
	Level string `json:"level"`
	// Talk: the talk-name org.freedesktop.Flatpak would be added (the
	// manifest does not have it); FS: the host's files of full that would
	// be added (host, /tmp).
	Talk bool     `json:"talk,omitempty"`
	FS   []string `json:"fs,omitempty"`
	// Version is the payload it would use.
	Version string `json:"version,omitempty"`
}

// onLevel is the level switching on runs the app at: the asked one, else
// the effective one, else (that is off) the packager's or fallback.
func onLevel(cfg gateconf.Config, id, asked string, hint string) (gateconf.Level, error) {
	if asked != "" {
		l, ok := gateconf.ParseLevel(asked)
		if !ok || l == gateconf.Off {
			return "", fmt.Errorf("unknown level %q", asked)
		}
		return l, nil
	}
	if eff := gateconf.Resolve(cfg, id); eff.Level != gateconf.Off {
		return eff.Level, nil
	}
	if l, ok := gateconf.ParseLevel(hint); ok && l != gateconf.Off {
		return l, nil
	}
	return gateconf.Fallback, nil
}

// PreviewGate says what switching on (op on) or a level (op level) would
// add to the app's override, writing nothing.
func (p *Parkland) PreviewGate(key string, e GateEdit) (GatePreview, error) {
	a, err := p.gateApp(key)
	if err != nil {
		return GatePreview{}, err
	}
	s := p.loadGate()
	var level gateconf.Level
	switch e.Op {
	case "on":
		if level, err = onLevel(s.cfg, a.ID, e.Level, p.suggestedLevel(a)); err != nil {
			return GatePreview{}, err
		}
	case "level":
		l, ok := gateconf.ParseLevel(e.Level)
		if !ok {
			return GatePreview{}, fmt.Errorf("unknown level %q", e.Level)
		}
		level = l
	default:
		return GatePreview{Level: string(gateconf.Resolve(s.cfg, a.ID).Level)}, nil
	}
	pv := GatePreview{Level: string(level)}
	md := appMetadata(a)
	sw := p.switchState(a.ID)
	pv.Version = sw.Version
	if !sw.On {
		pv.Version = p.newestPayload()
	}
	if pv.Version == "" {
		pv.Version = "0.0.0" // only for the entries' shape
	}
	d := p.gateDeploy()
	entries, err := d.Entries(a.ID, pv.Version, md, level)
	if err != nil {
		return pv, err
	}
	existing, _ := readOverride(p.paths.UserAppOverridePath(a.ID))
	plan, err := p.switchPlan(a.ID, existing, entries, func(d *deploy.Deploy) error { return d.WriteOverride(a.ID, entries, md) })
	if err != nil && !errors.Is(err, deploy.ErrDowngrade) {
		return pv, err
	}
	for _, f := range plan.Flags {
		switch {
		case f == "--talk-name="+FlatpakTalkName:
			pv.Talk = true
		case f == "--filesystem=home" || f == "--filesystem=/tmp":
			pv.FS = append(pv.FS, strings.TrimPrefix(f, "--filesystem="))
		}
	}
	return pv, nil
}

// suggestedLevel is the packager's level for the app ("" none).
func (p *Parkland) suggestedLevel(a *installs.App) string {
	if info, err := p.metainfo(a); err == nil && info.Gate != nil {
		return info.Gate.Level
	}
	return ""
}

// gateApp is the app of a page the switch is offered on.
func (p *Parkland) gateApp(key string) (*installs.App, error) {
	if key == GlobalKey {
		return nil, errors.New("the global page has no switch")
	}
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	if a.ID == SelfID {
		return nil, errors.New("gate is not switched on for Parkland itself")
	}
	return a, nil
}

func effectOf(res gateconf.Result, app string) GateEffect {
	f := res.Effect(app)
	return GateEffect{Changed: res.Changed, Wider: f.Wider, Narrower: f.Narrower, Restart: f.Restart(),
		ShimsChanged: f.ShimsChanged, Global: app == ""}
}

// editConfig runs a change of config.yaml (dry: only checks it).
func (p *Parkland) editConfig(app string, e GateEdit, dry bool, ops ...gateconf.Op) (gateconf.Result, error) {
	res, err := gateconf.Edit(p.gatePaths().Config, gateconf.EditOptions{Home: p.env.Home, Expect: e.Stamp, DryRun: dry}, ops...)
	if errors.Is(err, gateconf.ErrConflict) {
		err = fmt.Errorf("%w (%v)", ErrConflict, err)
	}
	return res, err
}

// SetGate makes a change of the panel and returns the page read back
// from disk with when the change takes effect.
//
// Errors come with the page as it is on disk (*EditError): ErrConflict
// (config.yaml or the override changed since the page was read; nothing
// was written), gateconf.ErrInvalidFile, gateconf.ErrLayout (a way of
// writing the file Edit cannot change), ErrNoPayload, deploy's errors.
func (p *Parkland) SetGate(key string, e GateEdit) (*Detail, *GateEffect, error) {
	fail := func(err error, eff *GateEffect) (*Detail, *GateEffect, error) {
		d, derr := p.Detail(key)
		if derr != nil {
			return nil, eff, err
		}
		return d, eff, &EditError{Err: err, Detail: d}
	}
	var eff *GateEffect
	var err error
	if key == GlobalKey {
		eff, err = p.setGateGlobal(e)
	} else {
		var a *installs.App
		if a, err = p.gateApp(key); err == nil {
			eff, err = p.setGateApp(a, e)
		}
	}
	if err != nil {
		return fail(err, eff)
	}
	d, err := p.Detail(key)
	return d, eff, err
}

func (p *Parkland) setGateApp(a *installs.App, e GateEdit) (*GateEffect, error) {
	ops, err := gateOps(a.ID, e)
	if err != nil {
		return nil, err
	}
	md := appMetadata(a)
	d := p.gateDeploy()
	sw := p.switchState(a.ID)
	rev := e.Revision
	switch e.Op {
	case "on":
		if sw.On {
			return &GateEffect{Version: sw.Version, Level: string(d.Effective(a.ID).Level)}, nil
		}
		s := p.loadGate()
		if s.err != nil {
			return nil, s.err
		}
		// Both checked before anything (the payload too) is written.
		if s.stamp != e.Stamp || fingerprint(p.paths.UserAppOverridePath(a.ID)) != rev {
			return nil, ErrConflict
		}
		level, err := onLevel(s.cfg, a.ID, e.Level, p.suggestedLevel(a))
		if err != nil {
			return nil, err
		}
		eff := &GateEffect{SwitchedOn: true, Restart: true, Level: string(level)}
		var lops []gateconf.Op
		// The app's own, also when default: says the same: what was picked
		// here does not move with it.
		if s.cfg.Apps[a.ID].Level != level {
			lops = append(lops, gateconf.SetLevel(a.ID, level))
			// Checked before anything is written.
			if _, err := p.editConfig(a.ID, e, true, lops...); err != nil {
				return nil, err
			}
		}
		version, err := p.installPayload()
		if err != nil {
			return nil, err
		}
		eff.Version = version
		entries, err := d.Entries(a.ID, version, md, level)
		if err != nil {
			return nil, err
		}
		if _, err := p.writeSwitch(a.ID, &rev, entries, false, func(d *deploy.Deploy) error { return d.WriteOverride(a.ID, entries, md) }); err != nil {
			return nil, err
		}
		if len(lops) > 0 {
			res, err := p.editConfig(a.ID, e, false, lops...)
			if err != nil {
				return eff, fmt.Errorf("switched on, but the level was not written: %w", err)
			}
			eff.Changed = res.Changed
		}
		// The level as written (a concurrent edit aside, the same).
		if _, err := p.rewriteSwitch(a.ID, md, version, nil, false); err != nil {
			return eff, err
		}
		return eff, d.Sync(a.ID)
	case "off":
		if !sw.On {
			return &GateEffect{}, nil
		}
		if _, err := p.switchOff(a.ID, md, &rev); err != nil {
			return nil, err
		}
		eff := &GateEffect{SwitchedOff: true, Restart: true}
		if eff.Kept, err = p.dropLevels(a.ID); err != nil {
			eff.Errors = append(eff.Errors, err.Error())
		}
		return eff, nil
	case "upgrade", "repair":
		if !sw.On {
			return nil, fmt.Errorf("%s: %w", a.ID, deploy.ErrNotOn)
		}
		version, err := p.installPayload()
		if err != nil {
			return nil, err
		}
		if e.Op == "upgrade" && !sw.Old && deploy.CompareVersions(version, sw.Version) <= 0 {
			return &GateEffect{Version: sw.Version}, nil
		}
		changed, err := p.rewriteSwitch(a.ID, md, version, &rev, e.Op == "repair")
		if err != nil {
			return nil, err
		}
		return &GateEffect{Rewrote: changed, Restart: changed, Version: version}, d.Sync(a.ID)
	}
	// A change of config.yaml: only while the switch is on (the page
	// shows the level and lists only then).
	if !sw.On {
		return nil, fmt.Errorf("%s: %w", a.ID, deploy.ErrNotOn)
	}
	path := p.paths.UserAppOverridePath(a.ID)
	if fingerprint(path) != rev {
		return nil, ErrConflict
	}
	res, err := p.editConfig(a.ID, e, false, ops...)
	if err != nil {
		return nil, err
	}
	x := effectOf(res, a.ID)
	eff := &x
	eff.Level = string(d.Effective(a.ID).Level)
	changed, err := p.rewriteSwitch(a.ID, md, "", nil, false)
	if err != nil {
		return eff, err
	}
	if changed {
		eff.Rewrote, eff.Restart = true, true
	}
	return eff, d.Sync(a.ID)
}

// syncAll brings every app switched on in line after a change of the
// global settings: entries (full), policy and shims.
func (p *Parkland) syncAll(eff *GateEffect) {
	d := p.gateDeploy()
	apps, err := d.Enabled()
	if err != nil {
		eff.Errors = append(eff.Errors, err.Error())
		return
	}
	for _, a := range apps {
		if !d.Installed(a.App) {
			continue
		}
		changed, err := p.rewriteSwitch(a.App, p.metadataOf(a.App), "", nil, false)
		if err == nil {
			err = d.Sync(a.App)
		}
		if err != nil {
			eff.Errors = append(eff.Errors, err.Error())
			continue
		}
		if changed {
			eff.Rewrote, eff.Restart = true, true
		}
		eff.Apps++
	}
}

func (p *Parkland) setGateGlobal(e GateEdit) (*GateEffect, error) {
	ops, err := gateOps("", e)
	if err != nil {
		return nil, err
	}
	d := p.gateDeploy()
	switch e.Op {
	case "off-all":
		apps, err := d.Enabled()
		if err != nil {
			return nil, err
		}
		eff := &GateEffect{Global: true, SwitchedOff: true, Restart: true}
		var off []string
		for _, a := range apps {
			if _, err := p.switchOff(a.App, p.metadataOf(a.App), nil); err != nil {
				eff.Errors = append(eff.Errors, fmt.Sprintf("%s: %v", a.App, err))
				continue
			}
			eff.Apps++
			off = append(off, a.App)
		}
		if eff.Kept, err = p.dropLevels(off...); err != nil {
			eff.Errors = append(eff.Errors, err.Error())
		}
		return eff, nil
	case "gc":
		removed, err := p.gateTidy()
		return &GateEffect{Global: true, Tidied: true, Removed: removed, Busy: p.gateBusy(p.gateUseOf(p.gateRunning()))}, err
	case "repair":
		return p.repairLeftover(e.Name)
	case "delete-unused":
		return p.deleteGateUnused(e.Name, e.Stamp)
	case "on", "off", "upgrade":
		return nil, fmt.Errorf("%s is a change of an app's page", e.Op)
	}
	res, err := p.editConfig("", e, false, ops...)
	if err != nil {
		return nil, err
	}
	x := effectOf(res, "")
	eff := &x
	if res.Changed {
		p.syncAll(eff)
	}
	return eff, nil
}

// repairLeftover repairs what deploy.Check found for an app: an app no
// longer installed loses the switch's entries and its directory; one
// whose payload is gone gets it again; an outdated one moves up; a
// missing policy is written.
func (p *Parkland) repairLeftover(id string) (*GateEffect, error) {
	probs := p.gateProblems()[id]
	if len(probs) == 0 {
		return &GateEffect{Global: true}, nil
	}
	kinds := map[string]bool{}
	for _, pr := range probs {
		kinds[pr.Kind] = true
	}
	d := p.gateDeploy()
	eff := &GateEffect{Global: true}
	if kinds[deploy.ProblemUninstalled] {
		if _, err := p.switchOff(id, deploy.Metadata{}, nil); err != nil {
			return nil, err
		}
		eff.SwitchedOff, eff.Apps = true, 1
		return eff, nil
	}
	md := p.metadataOf(id)
	if kinds[deploy.ProblemPayloadMissing] || kinds[deploy.ProblemOutdated] || kinds[deploy.ProblemOldName] {
		version, err := p.installPayload()
		if err != nil {
			return nil, err
		}
		changed, err := p.rewriteSwitch(id, md, version, nil, kinds[deploy.ProblemPayloadMissing])
		if err != nil {
			return nil, err
		}
		eff.Rewrote, eff.Restart, eff.Version = changed, changed, version
	}
	eff.Apps = 1
	return eff, d.Sync(id)
}
