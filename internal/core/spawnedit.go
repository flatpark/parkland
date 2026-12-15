package core

import (
	"errors"
	"fmt"
	"strings"

	"github.com/flatpark/flatpark-spawn/deploy"
	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/parkland/internal/installs"
)

// Changes of the flatpark-spawn panel. The switch is the app's override
// (spawnswitch.go); the level and the lists are config.yaml, written by
// spawnconf.Edit (comments and layout kept, the stamp of what the page
// read checked against the disk). After every change the apps it
// concerns are synced (deploy.Sync: their policy and shims), and their
// entries written again when the level moved into or out of full (full
// has the host's files).

// SpawnEdit is one change of the panel. Op is one of
//
// on an app's page:
//
//	on            switch on (Level: the level to run at; "" keeps the
//	              effective one, or the packager's or fallback when that
//	              is off)
//	off           switch off: the switch's entries and ROOT/apps/<id> go,
//	              config.yaml keeps the app's settings
//	level         Level for the app
//	clear-level   drop the app's own level (it inherits default:)
//	add, remove   Name in List (forward, local, shims); removing a name the
//	              app inherits writes -name, adding one back drops it
//	follow-global delete apps.<id>: the app follows the global settings
//	upgrade       move the app to the newest payload (the carried one)
//	repair        deploy the payload again and point the app at it (its
//	              payload is gone)
//
// on the global page:
//
//	level         default: (picking it for apps switched on)
//	add, remove   Name in the global List (local, shims)
//	off-all       switch every app off
//	gc            remove what nothing uses below ROOT (spawnTidy)
//	delete-unused Name: the app id of what flatpark-spawn keeps for an app
//	              no longer installed (SpawnPanel.Unused), "*" all of them:
//	              its apps.<id>, ROOT/apps/<id>, status file and the
//	              switch's entries in its override
//	repair        Name: the app id of a leftover (deploy.Check): an app no
//	              longer installed loses the entries, the others are
//	              repaired as on their page
//
// Stamp is SpawnPanel.Stamp and Revision Detail.Revision of the page the
// change was made on.
type SpawnEdit struct {
	Op       string `json:"op"`
	Level    string `json:"level,omitempty"`
	List     string `json:"list,omitempty"`
	Name     string `json:"name,omitempty"`
	Stamp    string `json:"stamp"`
	Revision string `json:"revision"`
}

// SpawnEffect is when a change takes effect (spawnconf.Effect, for the
// page to put into words) and what happened to the switch.
type SpawnEffect struct {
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
	Rewrote     bool `json:"rewrote,omitempty"`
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
}

// spawnOps turns a change of config.yaml into spawnconf operations (none
// for the other changes).
func spawnOps(app string, e SpawnEdit) ([]spawnconf.Op, error) {
	switch e.Op {
	case "level":
		l, ok := spawnconf.ParseLevel(e.Level)
		if !ok {
			return nil, fmt.Errorf("unknown level %q", e.Level)
		}
		if l == spawnconf.Off {
			return nil, errors.New("off is the switch, not a level")
		}
		return []spawnconf.Op{spawnconf.SetLevel(app, l)}, nil
	case "clear-level":
		if app == "" {
			return nil, errors.New("default: cannot be cleared")
		}
		return []spawnconf.Op{spawnconf.ClearLevel(app)}, nil
	case "add", "remove":
		switch e.List {
		case spawnconf.KeyForward, spawnconf.KeyLocal, spawnconf.KeyShims:
		default:
			return nil, fmt.Errorf("unknown list %q", e.List)
		}
		if e.Op == "add" {
			return []spawnconf.Op{spawnconf.Add(app, e.List, e.Name)}, nil
		}
		return []spawnconf.Op{spawnconf.Remove(app, e.List, e.Name)}, nil
	case "follow-global":
		if app == "" {
			return nil, errors.New("the global settings have no app to delete")
		}
		return []spawnconf.Op{spawnconf.DeleteApp(app)}, nil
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

// SpawnPreview is what switching on, or a change of the level, would
// add to the app's override, for the page to ask first.
type SpawnPreview struct {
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
func onLevel(cfg spawnconf.Config, id, asked string, hint string) (spawnconf.Level, error) {
	if asked != "" {
		l, ok := spawnconf.ParseLevel(asked)
		if !ok || l == spawnconf.Off {
			return "", fmt.Errorf("unknown level %q", asked)
		}
		return l, nil
	}
	if eff := spawnconf.Resolve(cfg, id); eff.Level != spawnconf.Off {
		return eff.Level, nil
	}
	if l, ok := spawnconf.ParseLevel(hint); ok && l != spawnconf.Off {
		return l, nil
	}
	return spawnconf.Fallback, nil
}

// PreviewSpawn says what switching on (op on) or a level (op level) would
// add to the app's override, writing nothing.
func (p *Parkland) PreviewSpawn(key string, e SpawnEdit) (SpawnPreview, error) {
	a, err := p.spawnApp(key)
	if err != nil {
		return SpawnPreview{}, err
	}
	s := p.loadSpawn()
	var level spawnconf.Level
	switch e.Op {
	case "on":
		if level, err = onLevel(s.cfg, a.ID, e.Level, p.suggestedLevel(a)); err != nil {
			return SpawnPreview{}, err
		}
	case "level":
		l, ok := spawnconf.ParseLevel(e.Level)
		if !ok {
			return SpawnPreview{}, fmt.Errorf("unknown level %q", e.Level)
		}
		level = l
	default:
		return SpawnPreview{Level: string(spawnconf.Resolve(s.cfg, a.ID).Level)}, nil
	}
	pv := SpawnPreview{Level: string(level)}
	md := appMetadata(a)
	sw := p.switchState(a.ID)
	pv.Version = sw.Version
	if !sw.On {
		pv.Version = p.newestPayload()
	}
	if pv.Version == "" {
		pv.Version = "0.0.0" // only for the entries' shape
	}
	d := p.spawnDeploy()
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
	if info, err := p.metainfo(a); err == nil && info.Spawn != nil {
		return info.Spawn.Level
	}
	return ""
}

// spawnApp is the app of a page the switch is offered on.
func (p *Parkland) spawnApp(key string) (*installs.App, error) {
	if key == GlobalKey {
		return nil, errors.New("the global page has no switch")
	}
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	if a.ID == SelfID {
		return nil, errors.New("flatpark-spawn is not switched on for Parkland itself")
	}
	return a, nil
}

func effectOf(res spawnconf.Result, app string) SpawnEffect {
	f := res.Effect(app)
	return SpawnEffect{Changed: res.Changed, Wider: f.Wider, Narrower: f.Narrower, Restart: f.Restart(),
		ShimsChanged: f.ShimsChanged, Global: app == ""}
}

// editConfig runs a change of config.yaml (dry: only checks it).
func (p *Parkland) editConfig(app string, e SpawnEdit, dry bool, ops ...spawnconf.Op) (spawnconf.Result, error) {
	res, err := spawnconf.Edit(p.spawnPaths().Config, spawnconf.EditOptions{Home: p.env.Home, Expect: e.Stamp, DryRun: dry}, ops...)
	if errors.Is(err, spawnconf.ErrConflict) {
		err = fmt.Errorf("%w (%v)", ErrConflict, err)
	}
	return res, err
}

// SetSpawn makes a change of the panel and returns the page read back
// from disk with when the change takes effect.
//
// Errors come with the page as it is on disk (*EditError): ErrConflict
// (config.yaml or the override changed since the page was read; nothing
// was written), spawnconf.ErrInvalidFile, spawnconf.ErrLayout (a way of
// writing the file Edit cannot change), ErrNoPayload, deploy's errors.
func (p *Parkland) SetSpawn(key string, e SpawnEdit) (*Detail, *SpawnEffect, error) {
	fail := func(err error, eff *SpawnEffect) (*Detail, *SpawnEffect, error) {
		d, derr := p.Detail(key)
		if derr != nil {
			return nil, eff, err
		}
		return d, eff, &EditError{Err: err, Detail: d}
	}
	var eff *SpawnEffect
	var err error
	if key == GlobalKey {
		eff, err = p.setSpawnGlobal(e)
	} else {
		var a *installs.App
		if a, err = p.spawnApp(key); err == nil {
			eff, err = p.setSpawnApp(a, e)
		}
	}
	if err != nil {
		return fail(err, eff)
	}
	d, err := p.Detail(key)
	return d, eff, err
}

func (p *Parkland) setSpawnApp(a *installs.App, e SpawnEdit) (*SpawnEffect, error) {
	ops, err := spawnOps(a.ID, e)
	if err != nil {
		return nil, err
	}
	md := appMetadata(a)
	d := p.spawnDeploy()
	sw := p.switchState(a.ID)
	rev := e.Revision
	switch e.Op {
	case "on":
		if sw.On {
			return &SpawnEffect{Version: sw.Version, Level: string(d.Effective(a.ID).Level)}, nil
		}
		s := p.loadSpawn()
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
		eff := &SpawnEffect{SwitchedOn: true, Restart: true, Level: string(level)}
		var lops []spawnconf.Op
		if spawnconf.Resolve(s.cfg, a.ID).Level != level {
			lops = append(lops, spawnconf.SetLevel(a.ID, level))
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
			return &SpawnEffect{}, nil
		}
		if _, err := p.switchOff(a.ID, md, &rev); err != nil {
			return nil, err
		}
		return &SpawnEffect{SwitchedOff: true, Restart: true}, nil
	case "upgrade", "repair":
		if !sw.On {
			return nil, fmt.Errorf("%s: %w", a.ID, deploy.ErrNotOn)
		}
		version, err := p.installPayload()
		if err != nil {
			return nil, err
		}
		if e.Op == "upgrade" && deploy.CompareVersions(version, sw.Version) <= 0 {
			return &SpawnEffect{Version: sw.Version}, nil
		}
		changed, err := p.rewriteSwitch(a.ID, md, version, &rev, e.Op == "repair")
		if err != nil {
			return nil, err
		}
		return &SpawnEffect{Rewrote: changed, Restart: changed, Version: version}, d.Sync(a.ID)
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
func (p *Parkland) syncAll(eff *SpawnEffect) {
	d := p.spawnDeploy()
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

func (p *Parkland) setSpawnGlobal(e SpawnEdit) (*SpawnEffect, error) {
	ops, err := spawnOps("", e)
	if err != nil {
		return nil, err
	}
	d := p.spawnDeploy()
	switch e.Op {
	case "off-all":
		apps, err := d.Enabled()
		if err != nil {
			return nil, err
		}
		eff := &SpawnEffect{Global: true, SwitchedOff: true, Restart: true}
		for _, a := range apps {
			if _, err := p.switchOff(a.App, p.metadataOf(a.App), nil); err != nil {
				eff.Errors = append(eff.Errors, fmt.Sprintf("%s: %v", a.App, err))
				continue
			}
			eff.Apps++
		}
		return eff, nil
	case "gc":
		removed, err := p.spawnTidy()
		return &SpawnEffect{Global: true, Removed: removed}, err
	case "repair":
		return p.repairLeftover(e.Name)
	case "delete-unused":
		return p.deleteSpawnUnused(e.Name, e.Stamp)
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
func (p *Parkland) repairLeftover(id string) (*SpawnEffect, error) {
	probs := p.spawnProblems()[id]
	if len(probs) == 0 {
		return &SpawnEffect{Global: true}, nil
	}
	kinds := map[string]bool{}
	for _, pr := range probs {
		kinds[pr.Kind] = true
	}
	d := p.spawnDeploy()
	eff := &SpawnEffect{Global: true}
	if kinds[deploy.ProblemUninstalled] {
		if _, err := p.switchOff(id, deploy.Metadata{}, nil); err != nil {
			return nil, err
		}
		eff.SwitchedOff, eff.Apps = true, 1
		return eff, nil
	}
	md := p.metadataOf(id)
	if kinds[deploy.ProblemPayloadMissing] || kinds[deploy.ProblemOutdated] {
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
