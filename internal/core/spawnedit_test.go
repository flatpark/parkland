package core

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/flatpark/flatpark-spawn/deploy"
	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/spawnpayload"
)

// The flatpark-spawn switch, against the fixture's isolated installation
// and its own ROOT (fixture.spawn.Root): nothing here touches the user's
// overrides or ROOT.

const spawnID = "org.example.Spawned" // its manifest has the talk-name
const spawnKey = "user/" + spawnID
const plainID = "org.example.Plain" // no talk-name of its own
const plainKey = "user/" + plainID

func (f *fixture) read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func (f *fixture) writeConfig(t *testing.T, cfg string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(f.spawn.Config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.spawn.Config, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

func edit(d *Detail, e SpawnEdit) SpawnEdit {
	e.Stamp, e.Revision = d.Spawn.Stamp, d.Revision
	return e
}

// spawnSet makes a change on the page as it is now.
func (f *fixture) spawnSet(t *testing.T, key string, e SpawnEdit) (*Detail, *SpawnEffect) {
	t.Helper()
	d, err := f.p.Detail(key)
	if err != nil {
		t.Fatal(err)
	}
	if key == GlobalKey {
		e.Stamp = d.Spawn.Stamp
	} else {
		e = edit(d, e)
	}
	d, eff, err := f.p.SetSpawn(key, e)
	if err != nil {
		t.Fatalf("%s %+v: %v", key, e, err)
	}
	return d, eff
}

// switchOn switches flatpark-spawn on for the app (at level, "" the
// default way).
func (f *fixture) switchOn(t *testing.T, key, level string) *Detail {
	t.Helper()
	d, eff := f.spawnSet(t, key, SpawnEdit{Op: "on", Level: level})
	if !eff.SwitchedOn || !d.Spawn.On {
		t.Fatalf("on: %+v %+v", eff, d.Spawn)
	}
	return d
}

func (f *fixture) deploy() *deploy.Deploy { return f.p.spawnDeploy() }

// On, a level, full and back, off: the override is what it was, byte for
// byte, with the user's own entries in it; ROOT/apps/<id> goes,
// config.yaml stays.
func TestSpawnSwitchRoundTrip(t *testing.T) {
	f := newFixture(t)
	over := f.fp.OverridePath(plainID, false)
	orig := f.fp.Override(t, false, plainID, nil, "--socket=x11", "--env=FOO=bar baz", "--filesystem=~/Music:ro",
		"--talk-name=org.kde.StatusNotifierWatcher", "--nofilesystem=xdg-download", "--env=LD_PRELOAD=/usr/lib/mine.so")
	f.p.Rescan()

	d := f.switchOn(t, plainKey, "")
	p := d.Spawn
	if p.Version != testPayload || p.Level != "fallback" || !p.TalkAdded || len(p.FS) != 0 || p.Blocked != "" || p.PayloadMissing {
		t.Errorf("panel after on: %+v", p)
	}
	if !d.App.Spawn || !d.App.SpawnActive || d.App.SpawnLevel != "fallback" {
		t.Errorf("row after on: %+v", d.App)
	}
	f.check(t, d, false) // flatpak reads the file as Parkland does
	got := f.read(t, over)
	for _, want := range []string{
		"org.freedesktop.Flatpak=talk", "FLATPARK_SPAWN_TALK=1", "FLATPARK_SPAWN_ENABLE=1",
		"FLATPARK_SPAWN_ROOT=" + f.spawn.Root, "LD_PRELOAD=" + filepath.Join(f.spawn.Root, testPayload, "lib", "libflatpark-spawn.so") + ":/usr/lib/mine.so",
		"FOO=bar baz", "~/Music:ro", "!xdg-download", "org.kde.StatusNotifierWatcher=talk",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("override lacks %q:\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(f.spawn.Root, testPayload, "bin", "flatpark-spawn")); err != nil {
		t.Errorf("payload not deployed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.deploy().AppDir(plainID), "policy")); err != nil {
		t.Errorf("no policy: %v", err)
	}
	// Switching on at an effective level of fallback writes nothing to
	// config.yaml.
	if _, err := os.Stat(f.spawn.Config); err == nil {
		t.Errorf("config.yaml written: %s", f.read(t, f.spawn.Config))
	}

	// full: the host's files come in, and go again.
	d, eff := f.spawnSet(t, plainKey, SpawnEdit{Op: "level", Level: "full"})
	if !eff.Rewrote || !eff.Restart || d.Spawn.Level != "full" || !reflect.DeepEqual(d.Spawn.FS, []string{"home", "/tmp"}) {
		t.Errorf("full: %+v %+v", eff, d.Spawn)
	}
	if got := f.read(t, over); !strings.Contains(got, "home;") || !strings.Contains(got, "/tmp;") || !strings.Contains(got, "FLATPARK_SPAWN_FS=home,/tmp") {
		t.Errorf("full override:\n%s", got)
	}
	f.check(t, d, false)
	d, eff = f.spawnSet(t, plainKey, SpawnEdit{Op: "level", Level: "listed"})
	if !eff.Rewrote || d.Spawn.Level != "listed" || len(d.Spawn.FS) != 0 || strings.Contains(f.read(t, over), "home;") {
		t.Errorf("out of full: %+v\n%s", eff, f.read(t, over))
	}
	// A list: config.yaml and the shims, the override untouched.
	before := f.read(t, over)
	d, eff = f.spawnSet(t, plainKey, SpawnEdit{Op: "add", List: "shims", Name: "nvim"})
	if eff.Rewrote || f.read(t, over) != before || len(d.Spawn.Shims) != 1 {
		t.Errorf("add shim: %+v %+v", eff, d.Spawn.Shims)
	}
	if target, err := os.Readlink(filepath.Join(f.deploy().ShimDir(plainID, testPayload), "nvim")); err != nil || !strings.HasSuffix(target, "/bin/flatpark-spawn") {
		t.Errorf("shim: %q %v", target, err)
	}
	cfg := f.read(t, f.spawn.Config)

	d, eff = f.spawnSet(t, plainKey, SpawnEdit{Op: "off"})
	if !eff.SwitchedOff || d.Spawn.On || d.App.Spawn {
		t.Errorf("off: %+v %+v", eff, d.Spawn)
	}
	if got := f.read(t, over); got != string(orig) {
		t.Errorf("after on and off the override differs\n--- now\n%s--- before\n%s", got, orig)
	}
	if _, err := os.Stat(f.deploy().AppDir(plainID)); !os.IsNotExist(err) {
		t.Errorf("ROOT/apps/<id> left: %v", err)
	}
	if f.read(t, f.spawn.Config) != cfg {
		t.Error("off changed config.yaml")
	}

	// Without an override of its own the app gets one and loses it again.
	os.Remove(over)
	f.switchOn(t, plainKey, "explicit")
	if d, _ = f.spawnSet(t, plainKey, SpawnEdit{Op: "off"}); d.HasOverride || f.exists(t, over) {
		t.Errorf("an override is left: %q", f.read(t, over))
	}
}

// Parkland writes the switch as `flatpak override` itself would write
// the entries' flags.
func TestSpawnSwitchAsFlatpakWrites(t *testing.T) {
	f := newFixture(t)
	orig := f.fp.Override(t, false, plainID, nil, "--socket=x11", "--filesystem=~/Music:ro")
	f.p.Rescan()
	f.switchOn(t, plainKey, "full")
	a, _ := f.p.find(plainKey)
	entries, err := f.deploy().Entries(plainID, testPayload, appMetadata(a), spawnconf.Full)
	if err != nil {
		t.Fatal(err)
	}
	var flags []string
	for _, e := range entries {
		flags = append(flags, e.Flag())
	}
	ours := f.read(t, f.fp.OverridePath(plainID, false))
	want := f.fp.Override(t, false, plainID, orig, flags...)
	if ours != string(want) {
		t.Errorf("Parkland's file\n%s\nflatpak's\n%s", ours, want)
	}
}

// A talk-name the manifest has is neither written nor taken away; nor is
// one the user wrote into the override.
func TestSpawnSwitchManifestTalk(t *testing.T) {
	f := newFixture(t)
	over := f.fp.OverridePath(spawnID, false)
	d := f.switchOn(t, spawnKey, "")
	// The packager suggests listed (effective level off is not the case
	// here: default fallback stays).
	if d.Spawn.TalkAdded || strings.Contains(f.read(t, over), "org.freedesktop.Flatpak") || strings.Contains(f.read(t, over), "FLATPARK_SPAWN_TALK") {
		t.Errorf("talk-name written:\n%s", f.read(t, over))
	}
	if !d.App.SpawnActive {
		t.Errorf("row: %+v", d.App)
	}
	f.spawnSet(t, spawnKey, SpawnEdit{Op: "off"})
	if f.exists(t, over) {
		t.Errorf("override left:\n%s", f.read(t, over))
	}

	// The user's own talk-name in the override (Plain's manifest has none).
	orig := f.fp.Override(t, false, plainID, nil, "--talk-name=org.freedesktop.Flatpak")
	f.switchOn(t, plainKey, "")
	if got := f.read(t, f.fp.OverridePath(plainID, false)); strings.Contains(got, "FLATPARK_SPAWN_TALK") {
		t.Errorf("the user's talk-name marked as the switch's:\n%s", got)
	}
	f.spawnSet(t, plainKey, SpawnEdit{Op: "off"})
	if got := f.read(t, f.fp.OverridePath(plainID, false)); got != string(orig) {
		t.Errorf("the user's talk-name: %q, want %q", got, orig)
	}
}

// Switching on an app whose effective level is off writes the packager's
// level (or fallback) for it.
func TestSpawnSwitchFromOff(t *testing.T) {
	f := newFixture(t)
	f.writeConfig(t, "# mine\ndefault: off\n")
	pv, err := f.p.PreviewSpawn(spawnKey, SpawnEdit{Op: "on"})
	if err != nil || pv.Level != "listed" || pv.Talk {
		t.Errorf("preview: %+v %v", pv, err)
	}
	d := f.switchOn(t, spawnKey, "")
	if d.Spawn.Level != "listed" || d.Spawn.Source != "apps."+spawnID {
		t.Errorf("level %q from %q", d.Spawn.Level, d.Spawn.Source)
	}
	d = f.switchOn(t, plainKey, "")
	if d.Spawn.Level != "fallback" {
		t.Errorf("plain: %q", d.Spawn.Level)
	}
	if got := f.read(t, f.spawn.Config); !strings.HasPrefix(got, "# mine\ndefault: off\n") || !strings.Contains(got, plainID) {
		t.Errorf("config.yaml:\n%s", got)
	}
	// The global page shows default off and both apps on.
	g, _ := f.p.Detail(GlobalKey)
	if g.Spawn.Default != "off" || len(g.Spawn.Enabled) != 2 || g.Spawn.Enabled[0].Key == "" {
		t.Errorf("global: %+v", g.Spawn)
	}
	// off is not a level to pick.
	if _, _, err := f.p.SetSpawn(GlobalKey, SpawnEdit{Op: "level", Level: "off", Stamp: g.Spawn.Stamp}); err == nil {
		t.Error("default: off accepted")
	}
	pv, _ = f.p.PreviewSpawn(plainKey, SpawnEdit{Op: "level", Level: "full"})
	if !reflect.DeepEqual(pv.FS, []string{"home", "/tmp"}) {
		t.Errorf("preview full: %+v", pv)
	}
}

// Off for every app at once.
func TestSpawnOffAll(t *testing.T) {
	f := newFixture(t)
	orig := f.fp.Override(t, false, plainID, nil, "--socket=x11")
	f.switchOn(t, plainKey, "")
	f.switchOn(t, spawnKey, "full")
	g, eff := f.spawnSet(t, GlobalKey, SpawnEdit{Op: "off-all"})
	if eff.Apps != 2 || len(eff.Errors) != 0 || len(g.Spawn.Enabled) != 0 {
		t.Errorf("off-all: %+v %+v", eff, g.Spawn.Enabled)
	}
	if got := f.read(t, f.fp.OverridePath(plainID, false)); got != string(orig) {
		t.Errorf("plain: %q", got)
	}
	if f.exists(t, f.fp.OverridePath(spawnID, false)) {
		t.Error("spawned's override left")
	}
	for _, r := range f.p.List() {
		if r.Spawn {
			t.Errorf("still on: %s", r.Key)
		}
	}
}

// Payloads only move up: a newer one deployed (rpak's) is used and kept,
// an older carried one never replaces it.
func TestSpawnOnlyUp(t *testing.T) {
	f := newFixture(t)
	d := f.switchOn(t, plainKey, "")
	if d.Spawn.Outdated {
		t.Errorf("outdated at once: %+v", d.Spawn)
	}
	// rpak deploys 0.5.0.
	if _, err := f.deploy().Install(spawnpayload.Fake("0.5.0")); err != nil {
		t.Fatal(err)
	}
	d, _ = f.p.Detail(plainKey)
	if !d.Spawn.Outdated || d.Spawn.Newest != "0.5.0" {
		t.Errorf("not outdated: %+v", d.Spawn)
	}
	d, eff := f.spawnSet(t, plainKey, SpawnEdit{Op: "upgrade"})
	if !eff.Rewrote || eff.Version != "0.5.0" || d.Spawn.Version != "0.5.0" || d.Spawn.Outdated {
		t.Errorf("upgrade: %+v %+v", eff, d.Spawn)
	}
	// Changes keep 0.5.0 although Parkland carries 0.4.0.
	d, _ = f.spawnSet(t, plainKey, SpawnEdit{Op: "level", Level: "full"})
	if d.Spawn.Version != "0.5.0" {
		t.Errorf("level change moved to %s", d.Spawn.Version)
	}
	if _, eff = f.spawnSet(t, plainKey, SpawnEdit{Op: "upgrade"}); eff.Rewrote || eff.Version != "0.5.0" {
		t.Errorf("upgrade to the carried 0.4.0: %+v", eff)
	}
	// A new app is switched on with the newest deployed payload.
	if d = f.switchOn(t, spawnKey, ""); d.Spawn.Version != "0.5.0" {
		t.Errorf("new app on %s", d.Spawn.Version)
	}
	// GC keeps both (in use, and the newest two).
	g, eff := f.spawnSet(t, GlobalKey, SpawnEdit{Op: "gc"})
	if len(eff.Removed) != 0 || !reflect.DeepEqual(g.Spawn.Deployed, []string{"0.4.0", "0.5.0"}) {
		t.Errorf("gc: %+v %v", eff, g.Spawn.Deployed)
	}
	if _, err := f.deploy().Install(spawnpayload.Fake("0.6.0")); err != nil {
		t.Fatal(err)
	}
	if g, eff = f.spawnSet(t, GlobalKey, SpawnEdit{Op: "gc"}); !slices.Contains(eff.Removed, f.deploy().PayloadDir("0.4.0")) || !reflect.DeepEqual(g.Spawn.Deployed, []string{"0.5.0", "0.6.0"}) {
		t.Errorf("gc: %+v %v", eff, g.Spawn.Deployed)
	}
}

// What is left over: a payload that is gone, an app that is gone, a
// missing policy; and the startup sync.
func TestSpawnLeftovers(t *testing.T) {
	f := newFixture(t)
	f.switchOn(t, plainKey, "")
	dep := f.deploy()

	os.RemoveAll(filepath.Join(dep.AppDir(plainID), "policy"))
	if errs := f.p.SpawnStartup(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if _, err := os.Stat(filepath.Join(dep.AppDir(plainID), "policy")); err != nil {
		t.Errorf("startup did not write the policy: %v", err)
	}
	// config.yaml edited by hand to full: startup writes the host's files.
	f.writeConfig(t, "apps:\n  "+plainID+":\n    level: full\n")
	f.p.SpawnStartup()
	if !strings.Contains(f.read(t, f.fp.OverridePath(plainID, false)), "FLATPARK_SPAWN_FS=home,/tmp") {
		t.Errorf("startup kept the entries of fallback:\n%s", f.read(t, f.fp.OverridePath(plainID, false)))
	}

	// The payload is gone.
	os.RemoveAll(dep.PayloadDir(testPayload))
	d, _ := f.p.Detail(plainKey)
	if !d.Spawn.PayloadMissing || !slices.Contains(d.App.Warnings, "spawn-payload") {
		t.Errorf("payload missing: %+v %v", d.Spawn, d.App.Warnings)
	}
	g, _ := f.p.Detail(GlobalKey)
	if len(g.Spawn.Leftovers) != 1 || g.Spawn.Leftovers[0].Kind != deploy.ProblemPayloadMissing || g.Spawn.Leftovers[0].Key != plainKey {
		t.Errorf("leftovers: %+v", g.Spawn.Leftovers)
	}
	d, eff := f.spawnSet(t, plainKey, SpawnEdit{Op: "repair"})
	if d.Spawn.PayloadMissing || eff.Version != testPayload {
		t.Errorf("repair: %+v %+v", eff, d.Spawn)
	}

	// An app no longer installed, its override still switched on.
	const gone = "org.example.Gone"
	entries, _ := dep.Entries(gone, testPayload, deploy.Metadata{}, spawnconf.Fallback)
	if err := dep.WriteOverride(gone, entries, deploy.Metadata{}); err != nil {
		t.Fatal(err)
	}
	g, _ = f.p.Detail(GlobalKey)
	var kinds []string
	for _, l := range g.Spawn.Leftovers {
		if l.App == gone {
			kinds = append(kinds, l.Kind)
		}
	}
	if !slices.Contains(kinds, deploy.ProblemUninstalled) {
		t.Fatalf("leftovers: %+v", g.Spawn.Leftovers)
	}
	g, eff = f.spawnSet(t, GlobalKey, SpawnEdit{Op: "repair", Name: gone})
	if !eff.SwitchedOff || f.exists(t, f.fp.OverridePath(gone, false)) || len(g.Spawn.Leftovers) != 0 {
		t.Errorf("repair of %s: %+v %+v", gone, eff, g.Spawn.Leftovers)
	}
}

// A page read before the override changed: nothing written.
func TestSpawnConflict(t *testing.T) {
	f := newFixture(t)
	d, _ := f.p.Detail(plainKey)
	f.fp.Override(t, false, plainID, nil, "--socket=x11")
	before := f.read(t, f.fp.OverridePath(plainID, false))
	_, _, err := f.p.SetSpawn(plainKey, edit(d, SpawnEdit{Op: "on"}))
	var ee *EditError
	if !errors.Is(err, ErrConflict) || !errors.As(err, &ee) || ee.Detail == nil || ee.Detail.Spawn.On {
		t.Fatalf("stale on: %v", err)
	}
	if f.read(t, f.fp.OverridePath(plainID, false)) != before {
		t.Error("written despite the conflict")
	}
	if _, err := os.Stat(f.spawn.Root); !os.IsNotExist(err) {
		t.Errorf("ROOT made despite the conflict: %v", err)
	}
	// A stale config.yaml stamp, too.
	d, _ = f.p.Detail(plainKey)
	f.writeConfig(t, "default: explicit\n")
	if _, _, err := f.p.SetSpawn(plainKey, edit(d, SpawnEdit{Op: "on"})); !errors.Is(err, ErrConflict) {
		t.Errorf("stale stamp: %v", err)
	}
}

// The panel: lists with their lookups, the four levels, the route
// preview; Parkland's own page has no switch.
func TestSpawnPanel(t *testing.T) {
	f := newFixture(t)
	if d, _ := f.p.Detail(spawnKey); d.Spawn == nil || d.Spawn.On || d.Spawn.Suggested == nil ||
		d.Spawn.Suggested.Level != "listed" || len(d.Spawn.Suggested.Forward) != 3 || d.Spawn.Suggested.Note["zh"] == "" || d.Spawn.Carried != testPayload {
		t.Errorf("suggestion %+v", d.Spawn)
	}
	f.writeConfig(t, `# my settings
default: explicit
shims: [nvim, rg]
local: [python3]
apps:
  org.example.Spawned:
    level: listed
    forward: [git, gh]
    shims: [-rg, fd]
`)
	f.switchOn(t, spawnKey, "")
	os.MkdirAll(filepath.Join(f.spawn.State, "status"), 0o755)
	os.WriteFile(f.spawn.StatusFile(spawnID), []byte(`{"version":"0.4.0","updated":"2026-12-08T10:00:00Z","level":"listed",
"config_error":"","shims":[{"name":"nvim","path":"/usr/bin/nvim"},{"name":"fd","missing":true}],
"forward":[{"name":"git","path":"/usr/bin/git"}]}`), 0o644)
	os.MkdirAll(filepath.Join(f.deploy().AppDir(spawnID), "auto-"+testPayload), 0o755)
	os.Symlink("x", filepath.Join(f.deploy().AppDir(spawnID), "auto-"+testPayload, "git"))

	d, err := f.p.Detail(spawnKey)
	if err != nil {
		t.Fatal(err)
	}
	writeDumps(t, f.p, spawnID, plainID, "system/org.example.Sys", GlobalKey)
	p := d.Spawn
	if p.Level != "listed" || p.Source != "apps."+spawnID || p.Default != "explicit" || !p.On || p.Blocked != "" || p.AutoShims != 1 {
		t.Errorf("panel: %+v", p)
	}
	look := func(list []SpawnName) map[string]string {
		out := map[string]string{}
		for _, n := range list {
			s := n.Lookup
			if n.Inherited {
				s += ",inherited"
			}
			if n.Removed {
				s += ",removed"
			}
			out[n.Name] = s
		}
		return out
	}
	if got, want := look(p.Forward), map[string]string{"git": "found", "gh": "unknown"}; !reflect.DeepEqual(got, want) {
		t.Errorf("forward %v, want %v", got, want)
	}
	if got, want := look(p.Shims), map[string]string{"nvim": "found,inherited", "fd": "missing", "rg": ",inherited,removed"}; !reflect.DeepEqual(got, want) {
		t.Errorf("shims %v, want %v", got, want)
	}
	if got, want := look(p.Local), map[string]string{"python3": ",inherited"}; !reflect.DeepEqual(got, want) {
		t.Errorf("local %v, want %v", got, want)
	}
	if !p.Status.Exists || p.Status.Level != "listed" {
		t.Errorf("status %+v", p.Status)
	}
	if len(p.Levels) != 4 || p.Levels[0].ID != "explicit" {
		t.Errorf("levels %+v", p.Levels)
	}

	for _, c := range []struct {
		q     RouteQuery
		where string
		why   spawnconf.Reason
	}{
		{RouteQuery{Command: "git status"}, "host", spawnconf.ReasonHostHas},
		{RouteQuery{Command: "node x.js"}, "sandbox", spawnconf.ReasonNotListed},
		{RouteQuery{Command: "python3 -c 1"}, "sandbox", spawnconf.ReasonLocal},
		{RouteQuery{Command: "git status", Level: "explicit"}, "sandbox", spawnconf.ReasonExplicit},
		{RouteQuery{Command: "node x.js", Level: "fallback", SandboxHas: "no"}, "host", spawnconf.ReasonHostHas},
		{RouteQuery{Command: "cat /app/x", Level: "full"}, "sandbox", spawnconf.ReasonPrivate},
		{RouteQuery{Command: "./run"}, "sandbox", spawnconf.ReasonRelative},
	} {
		r, err := f.p.Route(d.Key, c.q)
		if err != nil {
			t.Fatal(err)
		}
		if r.Where != c.where || r.Reason != string(c.why) {
			t.Errorf("%+v: %s (%s), want %s (%s)", c.q, r.Where, r.Reason, c.where, c.why)
		}
	}

	// The packager's list names, added after switching on.
	if d, _ = f.spawnSet(t, spawnKey, SpawnEdit{Op: "add", List: "forward", Name: "node"}); len(d.Spawn.Forward) != 3 {
		t.Errorf("forward %+v", d.Spawn.Forward)
	}
	// follow-global drops apps.<id>: default explicit.
	if d, _ = f.spawnSet(t, spawnKey, SpawnEdit{Op: "follow-global"}); d.Spawn.Level != "explicit" || d.Spawn.Own {
		t.Errorf("follow-global: %+v", d.Spawn)
	}

	// A key a newer flatpark-spawn writes: read-only, with the hint.
	f.writeConfig(t, "default: listed\nfuture_key: 1\n")
	d, _ = f.p.Detail(d.Key)
	if !d.Spawn.Newer || len(d.Spawn.Problems) == 0 || !d.Spawn.Strict || d.Spawn.Editable {
		t.Errorf("newer config: %+v", d.Spawn)
	}
	if !slices.Contains(d.App.Warnings, "spawn-config") {
		t.Errorf("row warnings %v", d.App.Warnings)
	}
	g, _ := f.p.Detail(GlobalKey)
	if g.Spawn == nil || g.Spawn.Editable {
		t.Errorf("global spawn: %+v", g.Spawn)
	}

	// Parkland itself.
	f.fp.Install(t, flatpaktest.App{ID: SelfID, Metadata: selfMeta}, false)
	f.p.Rescan()
	sd, _ := f.p.Detail("user/" + SelfID)
	if sd.Spawn == nil || !sd.Spawn.Self {
		t.Errorf("self: %+v", sd.Spawn)
	}
	if _, _, err := f.p.SetSpawn(sd.Key, edit(sd, SpawnEdit{Op: "on"})); err == nil {
		t.Error("switched on for Parkland")
	}
}

// A change of the global settings syncs every app switched on; default
// full writes their host's files.
func TestSpawnGlobalSync(t *testing.T) {
	f := newFixture(t)
	f.switchOn(t, plainKey, "")
	f.switchOn(t, spawnKey, "")
	_, eff := f.spawnSet(t, GlobalKey, SpawnEdit{Op: "add", List: "shims", Name: "rg"})
	if eff.Apps != 2 || len(eff.Errors) != 0 {
		t.Errorf("shim: %+v", eff)
	}
	for _, id := range []string{plainID, spawnID} {
		if _, err := os.Lstat(filepath.Join(f.deploy().ShimDir(id, testPayload), "rg")); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	_, eff = f.spawnSet(t, GlobalKey, SpawnEdit{Op: "level", Level: "full"})
	if !eff.Rewrote || eff.Apps != 2 {
		t.Errorf("default full: %+v", eff)
	}
	if !strings.Contains(f.read(t, f.fp.OverridePath(plainID, false)), "FLATPARK_SPAWN_FS=home,/tmp") {
		t.Errorf("plain:\n%s", f.read(t, f.fp.OverridePath(plainID, false)))
	}
}

// Startup moves every app switched on up to the newest payload, and
// clears out what nothing uses below ROOT first: development builds a
// release supersedes, the directories of apps switched off by hand, and
// what deploy.GC removes. The payload an app was on stays for that run
// (the app may still be running on it); the next start clears it out.
func TestSpawnStartupMovesUpAndTidies(t *testing.T) {
	f := newFixture(t)
	dep := f.deploy()
	// Nothing switched on: startup deploys nothing.
	if errs := f.p.SpawnStartup(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if vs, _ := dep.Versions(); len(vs) != 0 {
		t.Errorf("deployed with nothing switched on: %v", vs)
	}
	const old, stale = "0.3.2-8-g98d2b8b", "0.3.2-18-g3651e24"
	for _, v := range []string{old, stale} {
		if _, err := dep.Install(spawnpayload.Fake(v)); err != nil {
			t.Fatal(err)
		}
	}
	// plainID is on an old development build, spawnID on one that is gone.
	f.switchOn(t, plainKey, "")
	f.switchOn(t, spawnKey, "")
	for _, id := range []string{plainID, spawnID} {
		if _, err := f.p.rewriteSwitch(id, f.p.metadataOf(id), old, nil, true); err != nil {
			t.Fatal(err)
		}
		if err := dep.Sync(id); err != nil {
			t.Fatal(err)
		}
	}
	os.RemoveAll(dep.PayloadDir(testPayload))
	// An app switched off by hand left its directory.
	if err := os.MkdirAll(filepath.Join(dep.AppDir("org.example.Gone"), "shims-"+stale), 0o755); err != nil {
		t.Fatal(err)
	}

	if errs := f.p.SpawnStartup(); len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, id := range []string{plainID, spawnID} {
		if st := f.p.switchState(id); !st.On || st.Version != testPayload {
			t.Errorf("%s after startup: %+v", id, st)
		}
		if _, err := os.Stat(dep.ShimDir(id, testPayload)); err != nil {
			t.Errorf("%s: no shims for %s: %v", id, testPayload, err)
		}
	}
	// stale goes (no override, older than the carried release); old stays
	// for this run (the apps were on it).
	if vs, _ := dep.Versions(); !reflect.DeepEqual(vs, []string{old, testPayload}) {
		t.Errorf("versions after the first start: %v", vs)
	}
	if _, err := os.Stat(dep.AppDir("org.example.Gone")); !os.IsNotExist(err) {
		t.Errorf("the directory of an app switched off stayed: %v", err)
	}

	if errs := f.p.SpawnStartup(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if vs, _ := dep.Versions(); !reflect.DeepEqual(vs, []string{testPayload}) {
		t.Errorf("versions after the next start: %v", vs)
	}
	if _, err := os.Stat(dep.ShimDir(plainID, old)); !os.IsNotExist(err) {
		t.Errorf("the shims of %s stayed: %v", old, err)
	}
}

func TestIsRelease(t *testing.T) {
	for v, want := range map[string]bool{"0.4.0": true, "10.20.30": true, "0.4.0-dev": false, "0.3.2-18-g3651e24": false, "0.4": false, "0.4.0.1": false, "": false} {
		if got := isRelease(v); got != want {
			t.Errorf("isRelease(%q) = %v", v, got)
		}
	}
}
