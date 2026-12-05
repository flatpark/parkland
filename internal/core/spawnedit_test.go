package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flatpark/flatpark-spawn/spawnconf"
)

const spawnID = "org.example.Spawned"
const spawnKey = "user/" + spawnID

// spawnFixture is the fixture with a config.yaml that gives the app a level
// of its own; the manifest grants the talk-name.
func spawnFixture(t *testing.T, cfg string) *fixture {
	t.Helper()
	f := newFixture(t)
	f.deploySpawn(t)
	if err := os.MkdirAll(filepath.Dir(f.spawn.Config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.spawn.Config, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

const spawnCfg = `# my settings, kept by every change
default: explicit
shims: [nvim]   # the editor
apps:
  org.example.Spawned:
    level: listed  # chosen by hand
    forward: [git]
`

func (f *fixture) read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func edit(d *Detail, e SpawnEdit) SpawnEdit {
	e.Stamp, e.Revision = d.Spawn.Stamp, d.Revision
	return e
}

// A change of the level writes config.yaml and the override in one call,
// and the page shows both.
func TestSpawnSetLevel(t *testing.T) {
	f := spawnFixture(t, spawnCfg)
	over := f.fp.OverridePath(spawnID, false)
	d, err := f.p.Detail(spawnKey)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Spawn.Editable || d.Spawn.Stamp == "" || !d.Spawn.Own || !d.Spawn.TalkName {
		t.Fatalf("panel: %+v", d.Spawn)
	}

	// listed → off: level off, the talk-name taken away.
	d, eff, err := f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "level", Level: "off"}))
	if err != nil {
		t.Fatal(err)
	}
	cfg := f.read(t, f.spawn.Config)
	if !strings.Contains(cfg, "level: off  # chosen by hand") || !strings.Contains(cfg, "# my settings, kept by every change") ||
		!strings.Contains(cfg, "shims: [nvim]   # the editor") {
		t.Errorf("config.yaml:\n%s", cfg)
	}
	if o := f.read(t, over); !strings.Contains(o, "org.freedesktop.Flatpak=none") {
		t.Errorf("override:\n%s", o)
	}
	if !eff.Changed || !eff.SwitchedOff || !eff.Restart || eff.Permission != "revoked" || eff.StillReaches {
		t.Errorf("effect: %+v", eff)
	}
	if d.Spawn.Level != "off" || d.Spawn.TalkName || d.Spawn.Mismatch {
		t.Errorf("panel after off: %+v", d.Spawn)
	}
	f.check(t, d, false)

	// off → listed asks first (the preview says it grants), then grants.
	p, err := f.p.PreviewSpawn(spawnKey, edit(d, SpawnEdit{Op: "level", Level: "listed"}))
	if err != nil || !p.Grants || !p.Effect.SwitchedOn {
		t.Errorf("preview: %+v %v", p, err)
	}
	if fileNow := f.read(t, f.spawn.Config); fileNow != cfg {
		t.Error("the preview wrote config.yaml")
	}
	d, eff, err = f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "level", Level: "listed"}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.read(t, f.spawn.Config), "level: listed  # chosen by hand") {
		t.Errorf("config.yaml:\n%s", f.read(t, f.spawn.Config))
	}
	if !eff.SwitchedOn || eff.Permission != "granted" || !d.Spawn.TalkName || !d.Spawn.Active || d.Spawn.Mismatch {
		t.Errorf("after listed: %+v %+v", eff, d.Spawn)
	}
	f.check(t, d, false)

	// Tightening: no restart, within about 30 seconds; the permission
	// stays (it is right already).
	d, eff, err = f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "level", Level: "explicit"}))
	if err != nil || !eff.Narrower || eff.Restart || eff.Permission != "" {
		t.Errorf("explicit: %+v %v", eff, err)
	}

	// A list: removing the inherited shim writes -nvim; no permission change.
	before := f.read(t, over)
	d, eff, err = f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "remove", List: "shims", Name: "nvim"}))
	if err != nil || !eff.ShimsChanged || !eff.Restart || eff.Permission != "" {
		t.Errorf("shims-=nvim: %+v %v", eff, err)
	}
	if !strings.Contains(f.read(t, f.spawn.Config), "-nvim") || f.read(t, over) != before {
		t.Errorf("config.yaml:\n%s", f.read(t, f.spawn.Config))
	}
	removed := false
	for _, n := range d.Spawn.Shims {
		removed = removed || n.Name == "nvim" && n.Removed
	}
	if !removed {
		t.Errorf("shims: %+v", d.Spawn.Shims)
	}
	// ... and adding it back drops the -nvim.
	d, _, err = f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "add", List: "shims", Name: "nvim"}))
	if err != nil || strings.Contains(f.read(t, f.spawn.Config), "-nvim") {
		t.Errorf("shims+=nvim: %v\n%s", err, f.read(t, f.spawn.Config))
	}

	// Follow the global settings: apps.<id> goes, the permission is left.
	before = f.read(t, over)
	d, _, err = f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "follow-global"}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.read(t, f.spawn.Config), spawnID) || f.read(t, over) != before {
		t.Errorf("follow-global:\n%s", f.read(t, f.spawn.Config))
	}
	if d.Spawn.Own || d.Spawn.Source != "default" || d.Spawn.Level != "explicit" {
		t.Errorf("panel: %+v", d.Spawn)
	}

	// The global page: default.
	g, _ := f.p.Detail(GlobalKey)
	g, eff, err = f.p.SetSpawn(GlobalKey, SpawnEdit{Op: "level", Level: "fallback", Stamp: g.Spawn.Stamp})
	if err != nil || !eff.Global || g.Spawn.Default != "fallback" || !strings.Contains(f.read(t, f.spawn.Config), "default: fallback") {
		t.Errorf("default: %+v %v", eff, err)
	}
	if _, _, err := f.p.SetSpawn(GlobalKey, SpawnEdit{Op: "follow-global", Stamp: g.Spawn.Stamp}); err == nil {
		t.Error("follow-global on the global page")
	}
}

// The mismatch is fixed by the button: only the permission changes.
func TestSpawnFix(t *testing.T) {
	f := spawnFixture(t, spawnCfg)
	f.fp.Override(t, false, spawnID, nil, "--no-talk-name=org.freedesktop.Flatpak")
	d, _ := f.p.Detail(spawnKey)
	if !d.Spawn.Mismatch {
		t.Fatalf("no mismatch: %+v", d.Spawn)
	}
	cfg := f.read(t, f.spawn.Config)
	d, eff, err := f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "fix"}))
	if err != nil || eff.Permission != "granted" || d.Spawn.Mismatch || !d.Spawn.TalkName {
		t.Errorf("fix: %+v %+v %v", eff, d.Spawn, err)
	}
	if f.read(t, f.spawn.Config) != cfg {
		t.Error("fix changed config.yaml")
	}
	f.check(t, d, false)
}

// A file changed outside since the page was read: nothing is written, and
// the page returned is the disk's.
func TestSpawnConflict(t *testing.T) {
	f := spawnFixture(t, spawnCfg)
	over := f.fp.OverridePath(spawnID, false)
	d, _ := f.p.Detail(spawnKey)

	// config.yaml changed (flatpark-spawn set, an editor).
	outside := spawnCfg + "# edited outside\n"
	os.WriteFile(f.spawn.Config, []byte(outside), 0o644)
	d2, _, err := f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "level", Level: "off"}))
	var ee *EditError
	if !errors.Is(err, ErrConflict) || !errors.As(err, &ee) || d2 == nil {
		t.Fatalf("got %v", err)
	}
	if f.read(t, f.spawn.Config) != outside || f.read(t, over) != "" {
		t.Errorf("written after a conflict:\n%s\n%s", f.read(t, f.spawn.Config), f.read(t, over))
	}
	if d2.Spawn.Stamp == d.Spawn.Stamp || d2.Spawn.Level != "listed" {
		t.Errorf("page not the disk's: %+v", d2.Spawn)
	}

	// The override changed (flatpak override): config.yaml is not touched
	// either, so a change never stops half way on a stale page.
	f.fp.Override(t, false, spawnID, nil, "--socket=x11")
	_, _, err = f.p.SetSpawn(spawnKey, edit(d2, SpawnEdit{Op: "level", Level: "off"}))
	if !errors.Is(err, ErrConflict) || f.read(t, f.spawn.Config) != outside {
		t.Errorf("override conflict: %v\n%s", err, f.read(t, f.spawn.Config))
	}

	// A list change does not look at the override.
	d3, _ := f.p.Detail(spawnKey)
	if _, _, err := f.p.SetSpawn(spawnKey, SpawnEdit{Op: "add", List: "forward", Name: "gh", Stamp: d3.Spawn.Stamp}); err != nil {
		t.Errorf("list change: %v", err)
	}
}

// The second step failing: config.yaml was changed, the override was not;
// the error says so and the page shows the disk, with the mismatch.
func TestSpawnPermissionFails(t *testing.T) {
	f := spawnFixture(t, spawnCfg)
	over := f.fp.OverridePath(spawnID, false)
	d, _ := f.p.Detail(spawnKey)
	writeOverride = func(string, []byte) error { return errors.New("disk full") }
	t.Cleanup(func() { writeOverride = defaultWriteOverride })

	d, eff, err := f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "level", Level: "off"}))
	var pe *PermissionError
	if !errors.As(err, &pe) || pe.Grant || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("got %v", err)
	}
	if eff == nil || !eff.SwitchedOff {
		t.Errorf("effect: %+v", eff)
	}
	if !strings.Contains(f.read(t, f.spawn.Config), "level: off") || f.read(t, over) != "" {
		t.Errorf("files:\n%s\n%s", f.read(t, f.spawn.Config), f.read(t, over))
	}
	if d == nil || d.Spawn.Level != "off" || !d.Spawn.TalkName || !d.Spawn.Mismatch {
		t.Errorf("page: %+v", d)
	}
	f.check(t, d, false)

	// The fix button retries the second step.
	writeOverride = defaultWriteOverride
	d, eff, err = f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "fix"}))
	if err != nil || eff.Permission != "revoked" || d.Spawn.Mismatch {
		t.Errorf("fix: %+v %v", eff, err)
	}
}

// A file Parkland cannot read is not written (the panel is read-only).
func TestSpawnInvalidFile(t *testing.T) {
	f := spawnFixture(t, "default: [\n")
	d, _ := f.p.Detail(spawnKey)
	if d.Spawn.Editable || len(d.Spawn.Problems) == 0 {
		t.Errorf("panel: %+v", d.Spawn)
	}
	_, _, err := f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "level", Level: "off"}))
	if !errors.Is(err, spawnconf.ErrInvalidFile) || f.read(t, f.spawn.Config) != "default: [\n" {
		t.Errorf("got %v", err)
	}
	if _, _, err := f.p.SetSpawn(spawnKey, edit(d, SpawnEdit{Op: "level", Level: "bogus"})); err == nil {
		t.Error("unknown level accepted")
	}
}

// A way of writing the file Edit cannot change in place: nothing is
// written, the page says so (spawnconf.ErrLayout).
func TestSpawnLayout(t *testing.T) {
	f := spawnFixture(t, "default: !!str full\n")
	g, _ := f.p.Detail(GlobalKey)
	if !g.Spawn.Editable {
		t.Fatalf("panel: %+v", g.Spawn)
	}
	g2, _, err := f.p.SetSpawn(GlobalKey, SpawnEdit{Op: "level", Level: "off", Stamp: g.Spawn.Stamp})
	var ee *EditError
	if !errors.Is(err, spawnconf.ErrLayout) || !errors.As(err, &ee) || g2 == nil || f.read(t, f.spawn.Config) != "default: !!str full\n" {
		t.Errorf("got %v", err)
	}
}
