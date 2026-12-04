package core

import (
	"errors"
	"fmt"

	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
)

// Changes of the flatpark-spawn panel: config.yaml is written by
// spawnconf.Edit (comments and layout kept, the stamp of what the page read
// checked against the disk), and an app's org.freedesktop.Flatpak talk-name
// follows the result in the same call, by flatpark-spawn set's rule
// (cmd/flatpark-spawn/set.go, syncPermission):
//
//   - the app ends up at off: the talk-name is taken away (=none in the
//     user override, what flatpak override --no-talk-name writes);
//   - the app ends up with an apps.<id> of its own at another level: it is
//     granted (=talk);
//   - the app only follows default: its permission is left as it is.
//
// The permission is only synchronised by changes of the level (setting or
// clearing it, following the global settings) and by "fix"; a change of a
// list leaves it alone.

// SpawnEdit is one change of the panel. Op is one of
//
//	level         Level for the app (or default:, on the global page)
//	clear-level   drop the app's own level (it inherits default:)
//	add, remove   Name in List (forward, local, shims); removing a name the
//	              app inherits writes -name, adding one back drops it
//	follow-global delete apps.<id>: the app follows the global settings
//	fix           only bring the talk-name in line with the level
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
// page to put into words) and what happened to the permission.
type SpawnEffect struct {
	// Changed: config.yaml was changed (false: the change was there
	// already).
	Changed bool `json:"changed"`
	// Wider: at the app's next request; Narrower: within about 30 seconds,
	// at once on a restart; Restart: only once the app starts again.
	Wider        bool `json:"wider,omitempty"`
	Narrower     bool `json:"narrower,omitempty"`
	Restart      bool `json:"restart,omitempty"`
	SwitchedOn   bool `json:"switched_on,omitempty"`
	SwitchedOff  bool `json:"switched_off,omitempty"`
	ShimsChanged bool `json:"shims_changed,omitempty"`
	// Global: the change is of the global settings, and the effect is
	// that on the apps that follow them.
	Global bool `json:"global,omitempty"`
	// Permission: "granted" or "revoked" when the talk-name was changed.
	// StillReaches: revoked, but the app still reaches
	// org.freedesktop.Flatpak (the whole session bus, a wildcard name).
	Permission   string `json:"permission,omitempty"`
	StillReaches bool   `json:"still_reaches,omitempty"`
}

// PermissionError is the second step failing: config.yaml was changed, the
// talk-name was not.
type PermissionError struct {
	Grant bool
	Err   error
}

func (e *PermissionError) Error() string {
	what := "taken away"
	if e.Grant {
		what = "granted"
	}
	return fmt.Sprintf("config.yaml was changed, but the permission %s could not be %s: %v", FlatpakTalkName, what, e.Err)
}
func (e *PermissionError) Unwrap() error { return e.Err }

// writeOverride writes a user override; a variable so that tests can make
// the second step fail.
var writeOverride = defaultWriteOverride

var defaultWriteOverride = perms.WriteOverride

// spawnOps turns a change into spawnconf operations (none for fix).
func spawnOps(app string, e SpawnEdit) ([]spawnconf.Op, error) {
	switch e.Op {
	case "level":
		l, ok := spawnconf.ParseLevel(e.Level)
		if !ok {
			return nil, fmt.Errorf("unknown level %q", e.Level)
		}
		return []spawnconf.Op{spawnconf.SetLevel(app, l)}, nil
	case "clear-level":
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
	case "fix":
		if app == "" {
			return nil, errors.New("nothing to fix on the global page")
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unknown change %q", e.Op)
}

// syncs: whether a change of this kind brings the permission in line.
func syncs(e SpawnEdit) bool {
	switch e.Op {
	case "level", "clear-level", "follow-global", "fix":
		return true
	}
	return false
}

// wantTalkName: what the permission should be for the app under c; act
// false when it is the user's to decide (the app only follows default:).
func wantTalkName(c spawnconf.Config, id string) (want, act bool) {
	eff := spawnconf.Resolve(c, id)
	switch {
	case eff.Level == spawnconf.Off:
		return false, true
	case eff.Configured:
		return true, true
	}
	return false, false
}

// SpawnPreview is what a change would do, for the page to ask before a
// change that takes the app out of its sandbox.
type SpawnPreview struct {
	// Grants: the change would give the app the talk-name.
	Grants bool        `json:"grants"`
	Effect SpawnEffect `json:"effect"`
}

// PreviewSpawn computes a change without writing anything.
func (p *Parkland) PreviewSpawn(key string, e SpawnEdit) (SpawnPreview, error) {
	a, app, err := p.spawnTarget(key)
	if err != nil {
		return SpawnPreview{}, err
	}
	ops, err := spawnOps(app, e)
	if err != nil {
		return SpawnPreview{}, err
	}
	var after spawnconf.Config
	var eff SpawnEffect
	if len(ops) > 0 {
		res, err := spawnconf.Edit(p.spawn.Config, spawnconf.EditOptions{Home: p.env.Home, Expect: e.Stamp, DryRun: true}, ops...)
		if err != nil {
			return SpawnPreview{}, err
		}
		after, eff = res.After, effectOf(res, app)
	} else {
		s := p.loadSpawn()
		if s.err != nil {
			return SpawnPreview{}, s.err
		}
		after = s.cfg
	}
	preview := SpawnPreview{Effect: eff}
	if a != nil && syncs(e) {
		if want, act := wantTalkName(after, a.ID); act && want {
			preview.Grants = !hasTalkName(p.stack(a).Effective())
		}
	}
	return preview, nil
}

// spawnTarget is the app of a page (nil and "" for the global page).
func (p *Parkland) spawnTarget(key string) (*installs.App, string, error) {
	if key == GlobalKey {
		return nil, "", nil
	}
	a, err := p.find(key)
	if err != nil {
		return nil, "", err
	}
	if !a.HasExtension(SpawnExtension) {
		return nil, "", fmt.Errorf("%s does not use flatpark-spawn", a.ID)
	}
	return a, a.ID, nil
}

func effectOf(res spawnconf.Result, app string) SpawnEffect {
	f := res.Effect(app)
	return SpawnEffect{Changed: res.Changed, Wider: f.Wider, Narrower: f.Narrower, Restart: f.Restart(),
		SwitchedOn: f.SwitchedOn, SwitchedOff: f.SwitchedOff, ShimsChanged: f.ShimsChanged, Global: app == ""}
}

// SetSpawn makes a change of the panel: config.yaml, then (for a change of
// the level) the app's talk-name, and returns the page read back from disk
// with when the change takes effect.
//
// Errors come with the page as it is on disk (*EditError): ErrConflict
// (config.yaml or the override changed since the page was read; nothing
// was written), spawnconf.ErrInvalidFile, spawnconf.ErrLayout (a way of
// writing the file Edit cannot change), and *PermissionError when
// config.yaml was written but the override was not.
func (p *Parkland) SetSpawn(key string, e SpawnEdit) (*Detail, *SpawnEffect, error) {
	a, app, err := p.spawnTarget(key)
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error, eff *SpawnEffect) (*Detail, *SpawnEffect, error) {
		d, derr := p.Detail(key)
		if derr != nil {
			return nil, eff, err
		}
		return d, eff, &EditError{Err: err, Detail: d}
	}
	ops, err := spawnOps(app, e)
	if err != nil {
		return fail(err, nil)
	}
	// The override first: if it changed outside, nothing is written, so a
	// change never stops half way because of a stale page.
	if a != nil && syncs(e) && fingerprint(p.paths.UserAppOverridePath(a.ID)) != e.Revision {
		return fail(ErrConflict, nil)
	}
	var after spawnconf.Config
	eff := &SpawnEffect{Global: a == nil}
	if len(ops) > 0 {
		res, err := spawnconf.Edit(p.spawn.Config, spawnconf.EditOptions{Home: p.env.Home, Expect: e.Stamp}, ops...)
		if err != nil {
			if errors.Is(err, spawnconf.ErrConflict) {
				err = fmt.Errorf("%w (%v)", ErrConflict, err)
			}
			return fail(err, nil)
		}
		after = res.After
		x := effectOf(res, app)
		eff = &x
	} else {
		s := p.loadSpawn()
		if s.err != nil {
			return fail(s.err, nil)
		}
		if s.stamp != e.Stamp {
			return fail(ErrConflict, nil)
		}
		after = s.cfg
	}
	if a != nil && syncs(e) {
		if want, act := wantTalkName(after, a.ID); act {
			if err := p.syncTalkName(a, want, eff); err != nil {
				return fail(err, eff)
			}
		}
	}
	d, err := p.Detail(key)
	return d, eff, err
}

// syncTalkName gives the app the talk-name or takes it away, unless it is
// that way already.
func (p *Parkland) syncTalkName(a *installs.App, want bool, eff *SpawnEffect) error {
	st := p.stack(a)
	if hasTalkName(st.Effective()) == want {
		return nil
	}
	v := "none"
	if want {
		v = "talk"
	}
	ch := perms.Change{Item: perms.Item{Kind: perms.KindSessionBus, Name: FlatpakTalkName}, State: perms.State{Present: true, Value: v}}
	plan, err := st.PlanUser(ch)
	if err != nil {
		return &PermissionError{Grant: want, Err: explain(err)}
	}
	if !plan.Empty() {
		data, err := st.ApplyUser(plan)
		if err != nil {
			return &PermissionError{Grant: want, Err: err}
		}
		if err := writeOverride(p.paths.UserAppOverridePath(a.ID), data); err != nil {
			return &PermissionError{Grant: want, Err: err}
		}
	}
	if want {
		eff.Permission = "granted"
		return nil
	}
	eff.Permission = "revoked"
	eff.StillReaches = hasTalkName(p.stack(a).Effective())
	return nil
}
