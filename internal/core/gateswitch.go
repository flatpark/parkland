package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/flatpark/gate/deploy"
	"github.com/flatpark/gate/gateconf"

	"github.com/flatpark/parkland/internal/gatepayload"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/keyfile"
	"github.com/flatpark/parkland/internal/perms"
)

// The gate switch (gate README, Switching it on): an
// app is switched on when its user override has the entries
// deploy.Entries lists. What those entries are, which of them belong to
// the switch and how they combine with what the file already has is the
// deploy package's (rpak and `gate enable` use the same, so "on"
// means the same everywhere); Parkland only writes the result through its
// own override layer (perms.ApplyPlan: what `flatpak override` would
// write, with the page's revision checked), not deploy's line editor.
// Below ROOT (payloads, apps/<id>/, config.yaml, status/) deploy writes
// itself.

// ErrNoPayload: neither this build nor ROOT has a payload to switch on
// with.
var ErrNoPayload = errors.New("no gate payload: this build of Parkland carries none and none is deployed")

// gateDeploy is a copy of the Deploy (Rescan fills in SystemDirs).
func (p *Parkland) gateDeploy() *deploy.Deploy {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := *p.gate
	d.SystemDirs = slices.Clone(p.gate.SystemDirs)
	return &d
}

// gatePaths are config.yaml and the status files below ROOT.
func (p *Parkland) gatePaths() gateconf.Paths { return p.gateDeploy().Paths() }

// Carried is the version of the payload this build carries ("" none).
func (p *Parkland) Carried() string {
	if p.payload == nil {
		return ""
	}
	return gatepayload.Version(p.payload)
}

// appMetadata is what deploy needs of the app's metadata.
func appMetadata(a *installs.App) deploy.Metadata {
	b, _ := os.ReadFile(a.MetadataPath)
	return deploy.ParseMetadata(b)
}

// gateState of an app's override (Off for a file deploy cannot read).
func (p *Parkland) switchState(id string) deploy.AppState {
	st, _ := p.gateDeploy().State(id)
	return st
}

// gateOn: the app is switched on.
func (p *Parkland) gateOn(id string) bool { return p.switchState(id).On }

// installPayload puts the carried payload below ROOT and says which
// version to switch on with: the carried one, or a newer one already
// deployed (rpak's, say: payloads only move up). Without a carried
// payload the newest deployed one is used.
func (p *Parkland) installPayload() (string, error) {
	d := p.gateDeploy()
	v := ""
	if p.payload != nil {
		got, err := d.Install(p.payload)
		if err != nil {
			return "", err
		}
		v = got
	}
	if vs, err := d.Versions(); err == nil && len(vs) > 0 {
		if latest := vs[len(vs)-1]; v == "" || deploy.CompareVersions(latest, v) > 0 {
			v = latest
		}
	}
	if v == "" {
		return "", ErrNoPayload
	}
	return v, nil
}

// switchPlan is what an edit of deploy's (WriteOverride, RemoveOverride)
// does to the override existing (nil: no file), as a plan for Parkland's
// override layer: deploy edits a scratch copy, and the entries whose
// state differs afterwards become drops and flags. The flags come in the
// order of order (the entries written), so that the file is the one
// `flatpak override` with the entries' flags would write (the order a
// GHashTable is filled in shows in the file).
func (p *Parkland) switchPlan(app string, existing []byte, order []deploy.Entry, edit func(d *deploy.Deploy) error) (perms.Plan, error) {
	tmp, err := os.MkdirTemp("", "parkland-gate-")
	if err != nil {
		return perms.Plan{}, err
	}
	defer os.RemoveAll(tmp)
	d := p.gateDeploy()
	d.UserDir = tmp
	file := d.OverrideFile(app)
	if existing != nil {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return perms.Plan{}, err
		}
		if err := os.WriteFile(file, existing, 0o644); err != nil {
			return perms.Plan{}, err
		}
	}
	if err := edit(d); err != nil {
		return perms.Plan{}, err
	}
	after, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return perms.Plan{}, err
	}
	return diffPlan(existing, after, order)
}

// entryItem is the perms item of a switch entry.
func entryItem(e deploy.Entry) (perms.Item, bool) {
	switch e.Group {
	case deploy.GroupContext:
		if e.Key == deploy.KeyFilesystems {
			name, _, err := perms.ParseFilesystem(e.Value, false)
			return perms.Item{Kind: perms.KindFilesystem, Name: name}, err == nil
		}
	case deploy.GroupSessionBus:
		return perms.Item{Kind: perms.KindSessionBus, Name: e.Key}, true
	case deploy.GroupEnvironment:
		return perms.Item{Kind: perms.KindEnv, Name: e.Key}, true
	}
	return perms.Item{}, false
}

// diffPlan: drops and flags that turn the entries of before into those of
// after (the kinds the switch writes: filesystems, session bus names,
// environment variables), the flags in the order of order.
func diffPlan(before, after []byte, order []deploy.Entry) (perms.Plan, error) {
	parse := func(b []byte) (*perms.Context, error) {
		if b == nil {
			return perms.NewContext(), nil
		}
		c, _, err := perms.ParseMetadata(b)
		return c, err
	}
	bc, err := parse(before)
	if err != nil {
		return perms.Plan{}, err
	}
	ac, err := parse(after)
	if err != nil {
		return perms.Plan{}, err
	}
	seen := map[perms.Item]bool{}
	var items []perms.Item
	for _, e := range order {
		if it, ok := entryItem(e); ok && !seen[it] {
			seen[it] = true
			items = append(items, it)
		}
	}
	for _, c := range []*perms.Context{bc, ac} {
		for _, it := range c.Items() {
			switch it.Kind {
			case perms.KindFilesystem, perms.KindSessionBus, perms.KindEnv:
				if !seen[it] {
					seen[it] = true
					items = append(items, it)
				}
			}
		}
	}
	var plan perms.Plan
	for _, it := range items {
		b, a := bc.StateOf(it), ac.StateOf(it)
		if b.Equal(a, it.Kind) {
			continue
		}
		if !a.Present {
			plan.Drops = append(plan.Drops, it)
			continue
		}
		flags, err := perms.FlagsFor(it, a)
		if err != nil || flags == nil {
			return perms.Plan{}, fmt.Errorf("%v: cannot write %q", it, a.Value)
		}
		plan.Flags = append(plan.Flags, flags...)
	}
	return plan, nil
}

// readOverride is the app's user override (nil: none). A symlink is not
// edited, as deploy refuses it too.
func readOverride(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if st.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s: %w", path, deploy.ErrSymlink)
	}
	return os.ReadFile(path)
}

// tidyOff takes out what switching on added to the file's layout and
// switching off leaves behind (GKeyFile keeps an emptied group and the
// blank line it put before a group it added): an empty [Context] and
// blank lines at the end. A file flatpak wrote has neither.
func tidyOff(data []byte) []byte {
	kf, err := keyfile.Parse(data)
	if err != nil {
		return data
	}
	if kf.HasGroup(perms.SectionContext) {
		if keys, _ := kf.Keys(perms.SectionContext); len(keys) == 0 {
			_ = kf.RemoveGroup(perms.SectionContext)
		}
	}
	out := kf.Bytes()
	for bytes.HasSuffix(out, []byte("\n\n")) {
		out = out[:len(out)-1]
	}
	return out
}

// writeSwitch runs edit against the app's override and writes the result
// through the override layer. revision, when not nil, is the page's
// Detail.Revision: a file changed since is ErrConflict, nothing written.
// order: the entries written (switchPlan); off: the edit switches off
// (tidyOff). It reports whether the file changed.
func (p *Parkland) writeSwitch(app string, revision *string, order []deploy.Entry, off bool, edit func(d *deploy.Deploy) error) (bool, error) {
	path := p.paths.UserAppOverridePath(app)
	if revision != nil && fingerprint(path) != *revision {
		return false, ErrConflict
	}
	existing, err := readOverride(path)
	if err != nil {
		return false, err
	}
	plan, err := p.switchPlan(app, existing, order, edit)
	if err != nil || plan.Empty() {
		return false, err
	}
	data, err := perms.ApplyPlan(existing, plan)
	if err != nil {
		return false, err
	}
	if off {
		data = tidyOff(data)
	}
	return true, p.writeFile(path, data)
}

// entriesFor are the switch's entries for the app with the payload of
// version at its effective level now.
func (p *Parkland) entriesFor(id string, md deploy.Metadata, version string) ([]deploy.Entry, error) {
	d := p.gateDeploy()
	return d.Entries(id, version, md, d.Effective(id).Level)
}

// rewriteSwitch writes the app's entries again for its level now (full
// has home and /tmp, the others not) and version ("" the one it
// uses). force: write over whatever payload the override names (repair
// of a payload that is gone; normally payloads only move up).
func (p *Parkland) rewriteSwitch(id string, md deploy.Metadata, version string, revision *string, force bool) (bool, error) {
	st := p.switchState(id)
	if !st.On {
		return false, fmt.Errorf("%s: %w", id, deploy.ErrNotOn)
	}
	if version == "" {
		version = st.Version
		if st.Old {
			// flatpark-spawn's payload, which is not below ROOT.
			v, err := p.installPayload()
			if err != nil {
				return false, err
			}
			version = v
		}
	}
	entries, err := p.entriesFor(id, md, version)
	if err != nil {
		return false, err
	}
	return p.writeSwitch(id, revision, entries, false, func(d *deploy.Deploy) error {
		if force {
			if err := d.RemoveOverride(id, md); err != nil {
				return err
			}
		}
		return d.WriteOverride(id, entries, md)
	})
}

// switchOff removes the switch's entries from the app's override and its
// directory below ROOT (config.yaml: dropLevels).
func (p *Parkland) switchOff(id string, md deploy.Metadata, revision *string) (bool, error) {
	changed, err := p.writeSwitch(id, revision, nil, true, func(d *deploy.Deploy) error { return d.RemoveOverride(id, md) })
	if err != nil {
		return changed, err
	}
	return changed, p.gateDeploy().RemoveAppDir(id)
}

// dropLevels deletes the sections of config.yaml that only set a level, of
// apps just switched off: switching on asks for the level again. A
// section with commands of its own is kept whole. A file with errors is
// left alone. kept: some app has a section still.
func (p *Parkland) dropLevels(ids ...string) (kept bool, err error) {
	s := p.loadGate()
	if s.err != nil {
		return false, nil
	}
	var ops []gateconf.Op
	for _, id := range ids {
		a, ok := s.cfg.Apps[id]
		switch {
		case !ok:
		case len(a.Forward)+len(a.Local)+len(a.Shims) > 0:
			kept = true
		default:
			ops = append(ops, gateconf.DeleteApp(id))
		}
	}
	if len(ops) > 0 {
		_, err = p.editConfig("", GateEdit{Stamp: s.stamp}, false, ops...)
	}
	return kept, err
}

// metadataOf is an installed app's metadata, Metadata{} for one that is
// not installed (a leftover override).
func (p *Parkland) metadataOf(id string) deploy.Metadata {
	if a, err := p.find(id); err == nil {
		return appMetadata(a)
	}
	return deploy.Metadata{}
}

// GateStartup is what Parkland does once it has started, as
// `gate sync` does, and more: every app switched on that is
// installed moves up to the newest payload (the carried one, deployed
// first, or a newer one deployed), its entries are brought in line with
// its level and its policy and shims written again (a hand-edited
// config.yaml, a policy that went missing). What nothing uses below ROOT
// is cleared out first (gateTidy), so the payloads the apps were on
// before stay for this run: a running app keeps the payload it started
// with until it restarts, and the next start clears it out. Switches
// flatpark-spawn wrote (deploy.AppState.Old) are written again as gate's. What else is
// left over (Check) is shown on the pages, not repaired here.
func (p *Parkland) GateStartup() []error {
	d := p.gateDeploy()
	var errs []error
	// Before anything reads config.yaml: up to 0.4 gate was flatpark-spawn,
	// with a ROOT of that name.
	if _, err := d.AdoptOldRoot(); err != nil {
		errs = append(errs, err)
	}
	apps, err := d.Enabled()
	if err != nil {
		return append(errs, err)
	}
	if _, err := p.gateTidy(); err != nil {
		errs = append(errs, err)
	}
	newest := ""
	if len(apps) > 0 {
		if newest, err = p.installPayload(); err != nil && !errors.Is(err, ErrNoPayload) {
			errs = append(errs, err)
		}
	}
	for _, a := range apps {
		if !d.Installed(a.App) {
			continue
		}
		version, force := "", false
		if a.Old {
			// Written again under today's name; without a payload to
			// point it at it stays, and works, as it is.
			if newest == "" {
				continue
			}
			version = newest
		} else if newest != "" && deploy.CompareVersions(newest, a.Version) > 0 {
			version = newest
			// A payload that is gone cannot be moved up from: written over.
			_, err := os.Stat(d.Lib(a.Version))
			force = err != nil
		} else if _, err := os.Stat(d.Lib(a.Version)); err != nil {
			continue
		}
		if _, err := p.rewriteSwitch(a.App, p.metadataOf(a.App), version, nil, force); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := d.Sync(a.App); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// gateTidy clears out below ROOT what nothing uses any more (DESIGN,
// gate 开关): the directories of apps no override switches on
// (an app switched off by hand, or by an older gate), the
// development builds (0.3.2-18-gHASH, 0.4.0-dev) no override and no
// running sandbox names that a release at least as new is deployed or
// carried for, and then what deploy.GC removes (payloads nothing names
// but the newest, or the newest two when what runs is not known; their
// shims; dead temporaries). It runs when the window starts and for the
// global page's gc. It returns what it removed.
func (p *Parkland) gateTidy() ([]string, error) {
	d := p.gateDeploy()
	apps, err := d.Enabled()
	if err != nil {
		return nil, err
	}
	running := p.gateRunning()
	on, used := map[string]bool{}, map[string]bool{}
	for _, a := range apps {
		on[a.App], used[a.Version] = true, true
	}
	var removed []string
	entries, _ := os.ReadDir(filepath.Join(d.Root, "apps"))
	for _, e := range entries {
		if !e.IsDir() || on[e.Name()] || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if err := d.RemoveAppDir(e.Name()); err == nil {
			removed = append(removed, d.AppDir(e.Name()))
		}
	}
	versions, err := d.Versions()
	if err != nil {
		return removed, err
	}
	release := ""
	for _, v := range append(versions, p.Carried()) {
		if isRelease(v) && (release == "" || deploy.CompareVersions(v, release) > 0) {
			release = v
		}
	}
	for _, v := range versions {
		if release != "" && !used[v] && !running.Names(d, v) && !isRelease(v) && deploy.CompareVersions(v, release) < 0 {
			if os.RemoveAll(d.PayloadDir(v)) == nil {
				removed = append(removed, d.PayloadDir(v))
			}
		}
	}
	gc, err := d.GC(running)
	return append(removed, gc...), err
}

// gateUse is what keeps the deployed payloads, as gateTidy and gate's GC
// decide, for the global page and gc's message: Running is what runs (nil
// not known), RunningOn the apps (ids) a running sandbox of which uses a
// version, Removable the versions gc would remove now.
type gateUse struct {
	Running   *deploy.Running
	RunningOn map[string][]string
	Removable []string
}

// gateKeepNewest is how many of the newest payloads gate's GC keeps when
// nothing names them: one, or deploy's keepVersions (two) when what runs
// is not known.
func gateKeepNewest(running *deploy.Running) int {
	if running == nil {
		return 2
	}
	return 1
}

// gateUseOf is gateUse with running (gateRunning). The apps looked at are
// those switched on and those with a directory below ROOT (one switched
// off may still run).
func (p *Parkland) gateUseOf(running *deploy.Running) gateUse {
	d := p.gateDeploy()
	u := gateUse{Running: running, RunningOn: map[string][]string{}}
	versions, _ := d.Versions()
	apps, _ := d.Enabled()
	used, ids := map[string]bool{}, map[string]bool{}
	for _, a := range apps {
		used[a.Version], ids[a.App] = true, true
	}
	if es, err := os.ReadDir(filepath.Join(d.Root, "apps")); err == nil {
		for _, e := range es {
			if e.IsDir() && gateconf.ValidAppID(e.Name()) {
				ids[e.Name()] = true
			}
		}
	}
	sorted := slices.Sorted(maps.Keys(ids))
	newest := gateKeepNewest(running)
	for i, v := range versions {
		for _, id := range sorted {
			if running.NamesApp(d, id, v) {
				u.RunningOn[v] = append(u.RunningOn[v], id)
			}
		}
		if !used[v] && !running.Names(d, v) && i < len(versions)-newest {
			u.Removable = append(u.Removable, v)
		}
	}
	return u
}

// gateRunning is what the running sandboxes were started with, for
// gateTidy: read from $XDG_RUNTIME_DIR/.flatpak outside a sandbox,
// through the host in the management mode (a sandbox sees only its own
// instance there), and nil, not known, otherwise or when that fails.
func (p *Parkland) gateRunning() *deploy.Running {
	if !p.env.InSandbox {
		r, err := deploy.ReadRunning(p.env.RuntimeDir())
		if err != nil {
			return nil
		}
		return r
	}
	if !p.Management().Active {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res := p.runHost(ctx, p.hostCommand("sh", "-c", deploy.RunningScript))
	if !res.OK {
		return nil
	}
	return deploy.ParseRunning([]byte(res.Output))
}

// isRelease: a version a release was made of, MAJOR.MINOR.PATCH and
// nothing after it.
func isRelease(v string) bool {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, s := range parts {
		if s == "" || strings.Trim(s, "0123456789") != "" {
			return false
		}
	}
	return true
}

// gateProblems are deploy.Check's findings, by app.
func (p *Parkland) gateProblems() map[string][]deploy.Problem {
	probs, _ := p.gateDeploy().Check()
	out := map[string][]deploy.Problem{}
	for _, pr := range probs {
		out[pr.App] = append(out[pr.App], pr)
	}
	return out
}

// autoShims counts the app's automatic shims for its payload (-1: none
// made yet, as before the host side first answered or below fallback).
func (p *Parkland) autoShims(id, version string) int {
	d := p.gateDeploy()
	entries, err := os.ReadDir(filepath.Join(d.AppDir(id), "auto-"+version))
	if err != nil {
		return -1
	}
	return len(entries)
}
