package core

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/flatpark/gate/deploy"
	"github.com/flatpark/gate/gateconf"

	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/gatepayload"
)

// The gate switch, against the fixture's isolated installation
// and its own ROOT (fixture.gate.Root): nothing here touches the user's
// overrides or ROOT.

const gateID = "org.example.Switched" // its manifest has the talk-name
const gateKey = "user/" + gateID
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
	if err := os.MkdirAll(filepath.Dir(f.gate.Config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.gate.Config, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

func edit(d *Detail, e GateEdit) GateEdit {
	e.Stamp, e.Revision = d.Gate.Stamp, d.Revision
	return e
}

// gateSet makes a change on the page as it is now.
func (f *fixture) gateSet(t *testing.T, key string, e GateEdit) (*Detail, *GateEffect) {
	t.Helper()
	d, err := f.p.Detail(key)
	if err != nil {
		t.Fatal(err)
	}
	if key == GlobalKey {
		e.Stamp = d.Gate.Stamp
	} else {
		e = edit(d, e)
	}
	d, eff, err := f.p.SetGate(key, e)
	if err != nil {
		t.Fatalf("%s %+v: %v", key, e, err)
	}
	return d, eff
}

// switchOn switches gate on for the app (at level, "" the
// default way).
func (f *fixture) switchOn(t *testing.T, key, level string) *Detail {
	t.Helper()
	d, eff := f.gateSet(t, key, GateEdit{Op: "on", Level: level})
	if !eff.SwitchedOn || !d.Gate.On {
		t.Fatalf("on: %+v %+v", eff, d.Gate)
	}
	return d
}

func (f *fixture) deploy() *deploy.Deploy { return f.p.gateDeploy() }

// On, a level, full and back, off: the override is what it was, byte for
// byte, with the user's own entries in it; ROOT/apps/<id> goes,
// config.yaml keeps the commands set for the app.
func TestGateSwitchRoundTrip(t *testing.T) {
	f := newFixture(t)
	over := f.fp.OverridePath(plainID, false)
	orig := f.fp.Override(t, false, plainID, nil, "--socket=x11", "--env=FOO=bar baz", "--filesystem=~/Music:ro",
		"--talk-name=org.kde.StatusNotifierWatcher", "--nofilesystem=xdg-download", "--env=LD_PRELOAD=/usr/lib/mine.so")
	f.p.Rescan()

	d := f.switchOn(t, plainKey, "")
	p := d.Gate
	if p.Version != testPayload || p.Level != "fallback" || !p.TalkAdded || len(p.FS) != 0 || p.Blocked != "" || p.PayloadMissing {
		t.Errorf("panel after on: %+v", p)
	}
	if !d.App.Gate || !d.App.GateActive || d.App.GateLevel != "fallback" {
		t.Errorf("row after on: %+v", d.App)
	}
	f.check(t, d, false) // flatpak reads the file as Parkland does
	got := f.read(t, over)
	for _, want := range []string{
		"org.freedesktop.Flatpak=talk", "FLATPARK_GATE_TALK=1", "FLATPARK_GATE_ENABLE=1",
		"FLATPARK_GATE_ROOT=" + f.gate.Root, "LD_PRELOAD=" + filepath.Join(f.gate.Root, testPayload, "lib", "libgate.so") + ":/usr/lib/mine.so",
		"FOO=bar baz", "~/Music:ro", "!xdg-download", "org.kde.StatusNotifierWatcher=talk",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("override lacks %q:\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(f.gate.Root, testPayload, "bin", "gate")); err != nil {
		t.Errorf("payload not deployed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.deploy().AppDir(plainID), "policy")); err != nil {
		t.Errorf("no policy: %v", err)
	}
	// Switching on writes the level as the app's own, the default one too.
	if !d.Gate.Own || !strings.Contains(f.read(t, f.gate.Config), "level: fallback") {
		t.Errorf("the level is not the app's own: %+v", d.Gate)
	}

	// full: the host's files come in, and go again.
	d, eff := f.gateSet(t, plainKey, GateEdit{Op: "level", Level: "full"})
	if !eff.Rewrote || !eff.Restart || d.Gate.Level != "full" || !reflect.DeepEqual(d.Gate.FS, []string{"home", "/tmp"}) {
		t.Errorf("full: %+v %+v", eff, d.Gate)
	}
	if got := f.read(t, over); !strings.Contains(got, "home;") || !strings.Contains(got, "/tmp;") || !strings.Contains(got, "FLATPARK_GATE_FS=home,/tmp") {
		t.Errorf("full override:\n%s", got)
	}
	f.check(t, d, false)
	d, eff = f.gateSet(t, plainKey, GateEdit{Op: "level", Level: "listed"})
	if !eff.Rewrote || d.Gate.Level != "listed" || len(d.Gate.FS) != 0 || strings.Contains(f.read(t, over), "home;") {
		t.Errorf("out of full: %+v\n%s", eff, f.read(t, over))
	}
	// A list: config.yaml and the shims, the override untouched.
	before := f.read(t, over)
	d, eff = f.gateSet(t, plainKey, GateEdit{Op: "add", List: "shims", Name: "nvim"})
	if eff.Rewrote || f.read(t, over) != before || len(d.Gate.Shims) != 1 {
		t.Errorf("add shim: %+v %+v", eff, d.Gate.Shims)
	}
	if target, err := os.Readlink(filepath.Join(f.deploy().ShimDir(plainID, testPayload), "nvim")); err != nil || !strings.HasSuffix(target, "/bin/gate") {
		t.Errorf("shim: %q %v", target, err)
	}
	cfg := f.read(t, f.gate.Config)

	d, eff = f.gateSet(t, plainKey, GateEdit{Op: "off"})
	if !eff.SwitchedOff || !eff.Kept || d.Gate.On || d.App.Gate {
		t.Errorf("off: %+v %+v", eff, d.Gate)
	}
	if got := f.read(t, over); got != string(orig) {
		t.Errorf("after on and off the override differs\n--- now\n%s--- before\n%s", got, orig)
	}
	if _, err := os.Stat(f.deploy().AppDir(plainID)); !os.IsNotExist(err) {
		t.Errorf("ROOT/apps/<id> left: %v", err)
	}
	if f.read(t, f.gate.Config) != cfg {
		t.Error("off changed config.yaml")
	}

	// Without an override of its own the app gets one and loses it again.
	os.Remove(over)
	f.switchOn(t, plainKey, "explicit")
	if d, _ = f.gateSet(t, plainKey, GateEdit{Op: "off"}); d.HasOverride || f.exists(t, over) {
		t.Errorf("an override is left: %q", f.read(t, over))
	}

	// A section with nothing but the level goes with the switch.
	f.writeConfig(t, "# mine\ndefault: listed\napps:\n  org.example.Other:\n    level: full\n")
	f.switchOn(t, plainKey, "full")
	if !strings.Contains(f.read(t, f.gate.Config), plainID) {
		t.Fatal("switching on wrote no level")
	}
	_, eff = f.gateSet(t, plainKey, GateEdit{Op: "off"})
	if cfg := f.read(t, f.gate.Config); eff.Kept || len(eff.Errors) != 0 || strings.Contains(cfg, plainID) || !strings.Contains(cfg, "org.example.Other") || !strings.Contains(cfg, "# mine") {
		t.Errorf("off, level only: %+v\n%s", eff, cfg)
	}
	// A file with errors does not keep the switch on.
	f.switchOn(t, plainKey, "")
	f.writeConfig(t, "default: nope\n")
	if d, eff = f.gateSet(t, plainKey, GateEdit{Op: "off"}); d.Gate.On || len(eff.Errors) != 0 {
		t.Errorf("off with a broken config.yaml: %+v", eff)
	}
}

// Parkland writes the switch as `flatpak override` itself would write
// the entries' flags.
func TestGateSwitchAsFlatpakWrites(t *testing.T) {
	f := newFixture(t)
	orig := f.fp.Override(t, false, plainID, nil, "--socket=x11", "--filesystem=~/Music:ro")
	f.p.Rescan()
	f.switchOn(t, plainKey, "full")
	a, _ := f.p.find(plainKey)
	entries, err := f.deploy().Entries(plainID, testPayload, appMetadata(a), gateconf.Full)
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
func TestGateSwitchManifestTalk(t *testing.T) {
	f := newFixture(t)
	over := f.fp.OverridePath(gateID, false)
	d := f.switchOn(t, gateKey, "")
	// The packager suggests listed (effective level off is not the case
	// here: default fallback stays).
	if d.Gate.TalkAdded || strings.Contains(f.read(t, over), "org.freedesktop.Flatpak") || strings.Contains(f.read(t, over), "FLATPARK_GATE_TALK") {
		t.Errorf("talk-name written:\n%s", f.read(t, over))
	}
	if !d.App.GateActive {
		t.Errorf("row: %+v", d.App)
	}
	f.gateSet(t, gateKey, GateEdit{Op: "off"})
	if f.exists(t, over) {
		t.Errorf("override left:\n%s", f.read(t, over))
	}

	// The user's own talk-name in the override (Plain's manifest has none).
	orig := f.fp.Override(t, false, plainID, nil, "--talk-name=org.freedesktop.Flatpak")
	f.switchOn(t, plainKey, "")
	if got := f.read(t, f.fp.OverridePath(plainID, false)); strings.Contains(got, "FLATPARK_GATE_TALK") {
		t.Errorf("the user's talk-name marked as the switch's:\n%s", got)
	}
	f.gateSet(t, plainKey, GateEdit{Op: "off"})
	if got := f.read(t, f.fp.OverridePath(plainID, false)); got != string(orig) {
		t.Errorf("the user's talk-name: %q, want %q", got, orig)
	}
}

// Switching on an app whose effective level is off writes the packager's
// level (or fallback) for it.
func TestGateSwitchFromOff(t *testing.T) {
	f := newFixture(t)
	f.writeConfig(t, "# mine\ndefault: off\n")
	pv, err := f.p.PreviewGate(gateKey, GateEdit{Op: "on"})
	if err != nil || pv.Level != "listed" || pv.Talk {
		t.Errorf("preview: %+v %v", pv, err)
	}
	d := f.switchOn(t, gateKey, "")
	if d.Gate.Level != "listed" || d.Gate.Source != "apps."+gateID {
		t.Errorf("level %q from %q", d.Gate.Level, d.Gate.Source)
	}
	d = f.switchOn(t, plainKey, "")
	if d.Gate.Level != "fallback" {
		t.Errorf("plain: %q", d.Gate.Level)
	}
	if got := f.read(t, f.gate.Config); !strings.HasPrefix(got, "# mine\ndefault: off\n") || !strings.Contains(got, plainID) {
		t.Errorf("config.yaml:\n%s", got)
	}
	// The global page shows default off and both apps on.
	g, _ := f.p.Detail(GlobalKey)
	if g.Gate.Default != "off" || len(g.Gate.Enabled) != 2 || g.Gate.Enabled[0].Key == "" {
		t.Errorf("global: %+v", g.Gate)
	}
	// off is not a level to pick.
	if _, _, err := f.p.SetGate(GlobalKey, GateEdit{Op: "level", Level: "off", Stamp: g.Gate.Stamp}); err == nil {
		t.Error("default: off accepted")
	}
	pv, _ = f.p.PreviewGate(plainKey, GateEdit{Op: "level", Level: "full"})
	if !reflect.DeepEqual(pv.FS, []string{"home", "/tmp"}) {
		t.Errorf("preview full: %+v", pv)
	}
}

// Off for every app at once.
func TestGateOffAll(t *testing.T) {
	f := newFixture(t)
	orig := f.fp.Override(t, false, plainID, nil, "--socket=x11")
	f.switchOn(t, plainKey, "")
	f.switchOn(t, gateKey, "full")
	g, eff := f.gateSet(t, GlobalKey, GateEdit{Op: "off-all"})
	if eff.Apps != 2 || len(eff.Errors) != 0 || len(g.Gate.Enabled) != 0 || len(g.Gate.Unused) != 0 {
		t.Errorf("off-all: %+v %+v", eff, g.Gate.Enabled)
	}
	if got := f.read(t, f.fp.OverridePath(plainID, false)); got != string(orig) {
		t.Errorf("plain: %q", got)
	}
	if f.exists(t, f.fp.OverridePath(gateID, false)) {
		t.Error("gated's override left")
	}
	for _, r := range f.p.List() {
		if r.Gate {
			t.Errorf("still on: %s", r.Key)
		}
	}
}

// Payloads only move up: a newer one deployed (rpak's) is used and kept,
// an older carried one never replaces it.
func TestGateOnlyUp(t *testing.T) {
	f := newFixture(t)
	d := f.switchOn(t, plainKey, "")
	if d.Gate.Outdated {
		t.Errorf("outdated at once: %+v", d.Gate)
	}
	// rpak deploys 0.5.0.
	if _, err := f.deploy().Install(gatepayload.Fake("0.5.0")); err != nil {
		t.Fatal(err)
	}
	d, _ = f.p.Detail(plainKey)
	if !d.Gate.Outdated || d.Gate.Newest != "0.5.0" {
		t.Errorf("not outdated: %+v", d.Gate)
	}
	d, eff := f.gateSet(t, plainKey, GateEdit{Op: "upgrade"})
	if !eff.Rewrote || eff.Version != "0.5.0" || d.Gate.Version != "0.5.0" || d.Gate.Outdated {
		t.Errorf("upgrade: %+v %+v", eff, d.Gate)
	}
	// Changes keep 0.5.0 although Parkland carries 0.4.0.
	d, _ = f.gateSet(t, plainKey, GateEdit{Op: "level", Level: "full"})
	if d.Gate.Version != "0.5.0" {
		t.Errorf("level change moved to %s", d.Gate.Version)
	}
	if _, eff = f.gateSet(t, plainKey, GateEdit{Op: "upgrade"}); eff.Rewrote || eff.Version != "0.5.0" {
		t.Errorf("upgrade to the carried 0.4.0: %+v", eff)
	}
	// A new app is switched on with the newest deployed payload.
	if d = f.switchOn(t, gateKey, ""); d.Gate.Version != "0.5.0" {
		t.Errorf("new app on %s", d.Gate.Version)
	}
	// GC: 0.4.0, carried, is on no override and nothing running names it.
	g, eff := f.gateSet(t, GlobalKey, GateEdit{Op: "gc"})
	if !eff.Tidied || !slices.Contains(eff.Removed, f.deploy().PayloadDir("0.4.0")) || !reflect.DeepEqual(g.Gate.Deployed, []string{"0.5.0"}) {
		t.Errorf("gc: %+v %v", eff, g.Gate.Deployed)
	}
	// A sandbox started on 0.4.0 still runs: it stays.
	if _, err := f.deploy().Install(gatepayload.Fake("0.4.0")); err != nil {
		t.Fatal(err)
	}
	inst := filepath.Join(f.fp.RunDir, ".flatpak", "17")
	os.MkdirAll(inst, 0o755)
	os.WriteFile(filepath.Join(inst, ".ref"), nil, 0o644)
	os.WriteFile(filepath.Join(inst, "info"), []byte("[Environment]\nLD_PRELOAD="+f.deploy().PayloadDir("0.4.0")+"/lib/libgate.so\n"), 0o644)
	if g, eff = f.gateSet(t, GlobalKey, GateEdit{Op: "gc"}); len(eff.Removed) != 0 || !reflect.DeepEqual(g.Gate.Deployed, []string{"0.4.0", "0.5.0"}) {
		t.Errorf("gc with 0.4.0 running: %+v %v", eff, g.Gate.Deployed)
	}
	os.RemoveAll(inst)
	if _, err := f.deploy().Install(gatepayload.Fake("0.6.0")); err != nil {
		t.Fatal(err)
	}
	if g, eff = f.gateSet(t, GlobalKey, GateEdit{Op: "gc"}); !slices.Contains(eff.Removed, f.deploy().PayloadDir("0.4.0")) || !reflect.DeepEqual(g.Gate.Deployed, []string{"0.5.0", "0.6.0"}) {
		t.Errorf("gc: %+v %v", eff, g.Gate.Deployed)
	}
}

// What is left over: a payload that is gone, an app that is gone, a
// missing policy; and the startup sync.
func TestGateLeftovers(t *testing.T) {
	f := newFixture(t)
	f.switchOn(t, plainKey, "")
	dep := f.deploy()

	os.RemoveAll(filepath.Join(dep.AppDir(plainID), "policy"))
	if errs := f.p.GateStartup(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if _, err := os.Stat(filepath.Join(dep.AppDir(plainID), "policy")); err != nil {
		t.Errorf("startup did not write the policy: %v", err)
	}
	// config.yaml edited by hand to full: startup writes the host's files.
	f.writeConfig(t, "apps:\n  "+plainID+":\n    level: full\n")
	f.p.GateStartup()
	if !strings.Contains(f.read(t, f.fp.OverridePath(plainID, false)), "FLATPARK_GATE_FS=home,/tmp") {
		t.Errorf("startup kept the entries of fallback:\n%s", f.read(t, f.fp.OverridePath(plainID, false)))
	}

	// The payload is gone.
	os.RemoveAll(dep.PayloadDir(testPayload))
	d, _ := f.p.Detail(plainKey)
	if !d.Gate.PayloadMissing || !slices.Contains(d.App.Warnings, "gate-payload") {
		t.Errorf("payload missing: %+v %v", d.Gate, d.App.Warnings)
	}
	g, _ := f.p.Detail(GlobalKey)
	if len(g.Gate.Leftovers) != 1 || g.Gate.Leftovers[0].Kind != deploy.ProblemPayloadMissing || g.Gate.Leftovers[0].Key != plainKey {
		t.Errorf("leftovers: %+v", g.Gate.Leftovers)
	}
	d, eff := f.gateSet(t, plainKey, GateEdit{Op: "repair"})
	if d.Gate.PayloadMissing || eff.Version != testPayload {
		t.Errorf("repair: %+v %+v", eff, d.Gate)
	}

	// An app no longer installed, its override still switched on.
	const gone = "org.example.Gone"
	entries, _ := dep.Entries(gone, testPayload, deploy.Metadata{}, gateconf.Fallback)
	if err := dep.WriteOverride(gone, entries, deploy.Metadata{}); err != nil {
		t.Fatal(err)
	}
	g, _ = f.p.Detail(GlobalKey)
	var kinds []string
	for _, l := range g.Gate.Leftovers {
		if l.App == gone {
			kinds = append(kinds, l.Kind)
		}
	}
	if !slices.Contains(kinds, deploy.ProblemUninstalled) {
		t.Fatalf("leftovers: %+v", g.Gate.Leftovers)
	}
	g, eff = f.gateSet(t, GlobalKey, GateEdit{Op: "repair", Name: gone})
	if !eff.SwitchedOff || f.exists(t, f.fp.OverridePath(gone, false)) || len(g.Gate.Leftovers) != 0 {
		t.Errorf("repair of %s: %+v %+v", gone, eff, g.Gate.Leftovers)
	}
}

// A page read before the override changed: nothing written.
func TestGateConflict(t *testing.T) {
	f := newFixture(t)
	d, _ := f.p.Detail(plainKey)
	f.fp.Override(t, false, plainID, nil, "--socket=x11")
	before := f.read(t, f.fp.OverridePath(plainID, false))
	_, _, err := f.p.SetGate(plainKey, edit(d, GateEdit{Op: "on"}))
	var ee *EditError
	if !errors.Is(err, ErrConflict) || !errors.As(err, &ee) || ee.Detail == nil || ee.Detail.Gate.On {
		t.Fatalf("stale on: %v", err)
	}
	if f.read(t, f.fp.OverridePath(plainID, false)) != before {
		t.Error("written despite the conflict")
	}
	if _, err := os.Stat(f.gate.Root); !os.IsNotExist(err) {
		t.Errorf("ROOT made despite the conflict: %v", err)
	}
	// A stale config.yaml stamp, too.
	d, _ = f.p.Detail(plainKey)
	f.writeConfig(t, "default: explicit\n")
	if _, _, err := f.p.SetGate(plainKey, edit(d, GateEdit{Op: "on"})); !errors.Is(err, ErrConflict) {
		t.Errorf("stale stamp: %v", err)
	}
}

// The panel: lists with their lookups, the four levels, the route
// preview; Parkland's own page has no switch.
func TestGatePanel(t *testing.T) {
	f := newFixture(t)
	if d, _ := f.p.Detail(gateKey); d.Gate == nil || d.Gate.On || d.Gate.Suggested == nil ||
		d.Gate.Suggested.Level != "listed" || len(d.Gate.Suggested.Forward) != 3 || d.Gate.Suggested.Note["zh"] == "" || d.Gate.Carried != testPayload {
		t.Errorf("suggestion %+v", d.Gate)
	}
	f.writeConfig(t, `# my settings
default: explicit
shims: [nvim, rg]
local: [python3]
apps:
  org.example.Switched:
    level: listed
    forward: [git, gh]
    shims: [-rg, fd]
`)
	f.switchOn(t, gateKey, "")
	os.MkdirAll(filepath.Join(f.gate.State, "status"), 0o755)
	os.WriteFile(f.gate.StatusFile(gateID), []byte(`{"version":"0.4.0","updated":"2026-12-08T10:00:00Z","level":"listed",
"config_error":"","shims":[{"name":"nvim","path":"/usr/bin/nvim"},{"name":"fd","missing":true}],
"forward":[{"name":"git","path":"/usr/bin/git"}]}`), 0o644)
	os.MkdirAll(filepath.Join(f.deploy().AppDir(gateID), "auto-"+testPayload), 0o755)
	os.Symlink("x", filepath.Join(f.deploy().AppDir(gateID), "auto-"+testPayload, "git"))

	d, err := f.p.Detail(gateKey)
	if err != nil {
		t.Fatal(err)
	}
	writeDumps(t, f.p, gateID, plainID, "system/org.example.Sys", GlobalKey)
	p := d.Gate
	if p.Level != "listed" || p.Source != "apps."+gateID || p.Default != "explicit" || !p.On || p.Blocked != "" || p.AutoShims != 1 {
		t.Errorf("panel: %+v", p)
	}
	look := func(list []GateName) map[string]string {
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
		why   gateconf.Reason
	}{
		{RouteQuery{Command: "git status"}, "host", gateconf.ReasonHostHas},
		{RouteQuery{Command: "node x.js"}, "sandbox", gateconf.ReasonNotListed},
		{RouteQuery{Command: "python3 -c 1"}, "sandbox", gateconf.ReasonLocal},
		{RouteQuery{Command: "git status", Level: "explicit"}, "sandbox", gateconf.ReasonExplicit},
		{RouteQuery{Command: "node x.js", Level: "fallback", SandboxHas: "no"}, "host", gateconf.ReasonHostHas},
		{RouteQuery{Command: "cat /app/x", Level: "full"}, "sandbox", gateconf.ReasonPrivate},
		{RouteQuery{Command: "./run"}, "sandbox", gateconf.ReasonRelative},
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
	if d, _ = f.gateSet(t, gateKey, GateEdit{Op: "add", List: "forward", Name: "node"}); len(d.Gate.Forward) != 3 {
		t.Errorf("forward %+v", d.Gate.Forward)
	}
	// follow-global drops apps.<id>: default explicit.
	if d, _ = f.gateSet(t, gateKey, GateEdit{Op: "follow-global"}); d.Gate.Level != "explicit" || d.Gate.Own {
		t.Errorf("follow-global: %+v", d.Gate)
	}

	// A key a newer gate writes: read-only, with the hint.
	f.writeConfig(t, "default: listed\nfuture_key: 1\n")
	d, _ = f.p.Detail(d.Key)
	if !d.Gate.Newer || len(d.Gate.Problems) == 0 || !d.Gate.Strict || d.Gate.Editable {
		t.Errorf("newer config: %+v", d.Gate)
	}
	if !slices.Contains(d.App.Warnings, "gate-config") {
		t.Errorf("row warnings %v", d.App.Warnings)
	}
	g, _ := f.p.Detail(GlobalKey)
	if g.Gate == nil || g.Gate.Editable {
		t.Errorf("global gate: %+v", g.Gate)
	}

	// Parkland itself.
	f.fp.Install(t, flatpaktest.App{ID: SelfID, Metadata: selfMeta}, false)
	f.p.Rescan()
	sd, _ := f.p.Detail("user/" + SelfID)
	if sd.Gate == nil || !sd.Gate.Self {
		t.Errorf("self: %+v", sd.Gate)
	}
	if _, _, err := f.p.SetGate(sd.Key, edit(sd, GateEdit{Op: "on"})); err == nil {
		t.Error("switched on for Parkland")
	}
}

// A change of the global settings syncs every app switched on; default
// full writes their host's files.
func TestGateGlobalSync(t *testing.T) {
	f := newFixture(t)
	f.switchOn(t, plainKey, "")
	f.switchOn(t, gateKey, "")
	_, eff := f.gateSet(t, GlobalKey, GateEdit{Op: "add", List: "shims", Name: "rg"})
	if eff.Apps != 2 || len(eff.Errors) != 0 {
		t.Errorf("shim: %+v", eff)
	}
	for _, id := range []string{plainID, gateID} {
		if _, err := os.Lstat(filepath.Join(f.deploy().ShimDir(id, testPayload), "rg")); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	// default: is for apps whose level was taken out by hand.
	f.gateSet(t, plainKey, GateEdit{Op: "clear-level"})
	_, eff = f.gateSet(t, GlobalKey, GateEdit{Op: "level", Level: "full"})
	if !eff.Rewrote || eff.Apps != 2 {
		t.Errorf("default full: %+v", eff)
	}
	if !strings.Contains(f.read(t, f.fp.OverridePath(plainID, false)), "FLATPARK_GATE_FS=home,/tmp") {
		t.Errorf("plain:\n%s", f.read(t, f.fp.OverridePath(plainID, false)))
	}
}

// Startup moves every app switched on up to the newest payload, and
// clears out what nothing uses below ROOT first: development builds a
// release supersedes, the directories of apps switched off by hand, and
// what deploy.GC removes. The payload an app was on stays for that run
// (the app may still be running on it); the next start clears it out.
func TestGateStartupMovesUpAndTidies(t *testing.T) {
	f := newFixture(t)
	dep := f.deploy()
	// Nothing switched on: startup deploys nothing.
	if errs := f.p.GateStartup(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if vs, _ := dep.Versions(); len(vs) != 0 {
		t.Errorf("deployed with nothing switched on: %v", vs)
	}
	const old, stale = "0.3.2-8-g98d2b8b", "0.3.2-18-g3651e24"
	for _, v := range []string{old, stale} {
		if _, err := dep.Install(gatepayload.Fake(v)); err != nil {
			t.Fatal(err)
		}
	}
	// plainID is on an old development build, gateID on one that is gone.
	f.switchOn(t, plainKey, "")
	f.switchOn(t, gateKey, "")
	for _, id := range []string{plainID, gateID} {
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

	if errs := f.p.GateStartup(); len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, id := range []string{plainID, gateID} {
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

	if errs := f.p.GateStartup(); len(errs) != 0 {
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

// Up to 0.4 gate was flatpark-spawn, with its own ROOT and variables: the
// first start of this Parkland carries both over.
func TestGateStartupOldName(t *testing.T) {
	f := newFixture(t)
	dep := f.deploy()
	f.switchOn(t, plainKey, "full")
	path := dep.OverrideFile(plainID)
	names := strings.NewReplacer("/libgate.so", "/libflatpark-spawn.so", "bin/gate", "bin/flatpark-spawn",
		"flatpark-gate", "flatpark-spawn", "FLATPARK_GATE", "FLATPARK_SPAWN")
	override := names.Replace(f.read(t, path))
	if !strings.Contains(override, "/libflatpark-spawn.so") || strings.Contains(override, "flatpark-gate") {
		t.Fatalf("not the old name's override:\n%s", override)
	}
	if err := os.WriteFile(path, []byte(override), 0o644); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(filepath.Dir(dep.Root), "flatpark-spawn")
	if err := os.Rename(dep.Root, old); err != nil {
		t.Fatal(err)
	}
	if st := f.p.switchState(plainID); !st.On || !st.Old {
		t.Fatalf("before: %+v", st)
	}
	if errs := f.p.GateStartup(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if st := f.p.switchState(plainID); !st.On || st.Old || st.Version != testPayload {
		t.Errorf("after: %+v", st)
	}
	if got := f.read(t, path); strings.Contains(strings.ToLower(got), "spawn") || !strings.Contains(got, "FLATPARK_GATE_FS=") {
		t.Errorf("override:\n%s", got)
	}
	// The level came along; the old ROOT stays for an app still running.
	if got := f.p.gateDeploy().Effective(plainID).Level; got != "full" {
		t.Errorf("level %s", got)
	}
	if _, err := os.Stat(filepath.Join(old, testPayload, "lib")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dep.AppDir(plainID), "policy")); err != nil {
		t.Error(err)
	}
}

// place: a command is in one list only, whatever it was in before.
func TestGatePlace(t *testing.T) {
	f := newFixture(t)
	f.writeConfig(t, `default: fallback
shims: [rg]
local: [python3]
apps:
  org.example.Switched:
    forward: [git, nvim]
    shims: [nvim]
`)
	f.switchOn(t, gateKey, "")
	names := func(list []GateName) string {
		var out []string
		for _, n := range list {
			if n.Removed {
				out = append(out, "-"+n.Name)
			} else {
				out = append(out, n.Name)
			}
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	for _, c := range []struct{ name, list, forward, local, shims string }{
		{"git", "local", "nvim", "git python3", "nvim rg"},
		{"nvim", "shims", "", "git python3", "nvim rg"},
		{"git", "forward", "git", "python3", "nvim rg"},
		// Global names: the app's own place, and back to the global one.
		{"python3", "forward", "git python3", "-python3", "nvim rg"},
		{"python3", "local", "git", "python3", "nvim rg"},
		{"rg", "", "git", "python3", "-rg nvim"},
		{"rg", "shims", "git", "python3", "nvim rg"},
		{"/usr/bin/node", "forward", "/usr/bin/node git", "python3", "nvim rg"},
		{"/usr/bin/node", "", "git", "python3", "nvim rg"},
		{"nvim", "", "git", "python3", "rg"},
		{"git", "", "", "python3", "rg"}, // the last: apps.<id> goes
	} {
		d, _ := f.gateSet(t, gateKey, GateEdit{Op: "place", List: c.list, Name: c.name})
		if g := d.Gate; names(g.Forward) != c.forward || names(g.Local) != c.local || names(g.Shims) != c.shims {
			t.Errorf("%s to %q: forward %q, local %q, shims %q; want %+v", c.name, c.list, names(g.Forward), names(g.Local), names(g.Shims), c)
		}
	}
	g, _ := f.gateSet(t, GlobalKey, GateEdit{Op: "place", List: "shims", Name: "python3"})
	if names(g.Gate.Local) != "" || names(g.Gate.Shims) != "python3 rg" {
		t.Errorf("global: local %+v, shims %+v", g.Gate.Local, g.Gate.Shims)
	}
	for _, e := range []GateEdit{{Op: "place", List: "forward", Name: "git"}, {Op: "place", List: "nope", Name: "git"}} {
		e.Stamp = g.Gate.Stamp
		if _, _, err := f.p.SetGate(GlobalKey, e); err == nil {
			t.Errorf("global %+v: no error", e)
		}
	}
}

// The search path on the global page: a directory is looked in or skipped.
func TestGateSearchPath(t *testing.T) {
	f := newFixture(t)
	f.writeConfig(t, "# mine\nexclude_path: [/snap/bin]\n")
	for _, c := range []struct {
		e                GateEdit
		include, exclude string
	}{
		{GateEdit{Op: "place", List: "include_path", Name: "/opt/a"}, "/opt/a", "/snap/bin"},
		{GateEdit{Op: "place", List: "include_path", Name: "/snap/bin"}, "/opt/a /snap/bin", ""},
		{GateEdit{Op: "place", List: "exclude_path", Name: "/opt/a"}, "/snap/bin", "/opt/a"},
		{GateEdit{Op: "place", Name: "/snap/bin"}, "", "/opt/a"},
		{GateEdit{Op: "use-login"}, "", "/opt/a"},
	} {
		g, _ := f.gateSet(t, GlobalKey, c.e)
		if in, ex := strings.Join(g.Gate.IncludePath, " "), strings.Join(g.Gate.ExcludePath, " "); in != c.include || ex != c.exclude {
			t.Errorf("%+v: include %q, exclude %q", c.e, in, ex)
		}
	}
	g, _ := f.p.Detail(GlobalKey)
	if g.Gate.UseLoginShellPath || !strings.Contains(f.read(t, f.gate.Config), "# mine") {
		t.Errorf("use-login:\n%s", f.read(t, f.gate.Config))
	}
	for _, e := range []GateEdit{{Op: "place", List: "include_path", Name: "bin"}, {Op: "place", List: "nope", Name: "/opt"}} {
		e.Stamp = g.Gate.Stamp
		if _, _, err := f.p.SetGate(GlobalKey, e); err == nil {
			t.Errorf("%+v: no error", e)
		}
	}
}

// gateUseOf: a payload no override names that another app's running
// sandbox uses is busy, not removable; without a running sandbox it goes.
func TestGateUseOf(t *testing.T) {
	f := newFixture(t)
	dep := f.deploy()
	f.switchOn(t, plainKey, "")
	const old = "0.0.1"
	if _, err := dep.Install(gatepayload.Fake(old)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dep.ShimDir(gateID, old), 0o755); err != nil {
		t.Fatal(err)
	}
	info := "[Application]\nname=" + gateID + "\n\n[Environment]\nLD_PRELOAD=" + dep.PayloadDir(old) +
		"/lib/libgate.so\nFLATPARK_GATE_SHIMS=" + dep.ShimDir(gateID, old) + "\n"
	u := f.p.gateUseOf(deploy.ParseRunning([]byte(info)))
	if !reflect.DeepEqual(u.RunningOn, map[string][]string{old: {gateID}}) || len(u.Removable) != 0 {
		t.Errorf("running on %s: %+v", old, u)
	}
	if b := f.p.gateBusy(u); len(b) != 1 || b[0].Version != old {
		t.Errorf("busy: %+v", b)
	}
	if u := f.p.gateUseOf(deploy.NewRunning()); !reflect.DeepEqual(u.Removable, []string{old}) {
		t.Errorf("nothing running: %+v", u)
	}
	if u := f.p.gateUseOf(nil); len(u.Removable) != 0 {
		t.Errorf("not known: %+v", u)
	}
}
