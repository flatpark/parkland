package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
)

// globalFixture is the fixture with Parkland itself installed too (user
// installation), for self-protection.
func globalFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.fp.Install(t, flatpaktest.App{ID: SelfID, Metadata: selfMeta}, false)
	f.p.Rescan()
	return f
}

func (f *fixture) globalPath() string { return f.p.paths.UserAppOverridePath("") }

func (f *fixture) exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

func impactOf(xs []AppImpact, id string) *AppImpact {
	for i := range xs {
		if xs[i].ID == id {
			return &xs[i]
		}
	}
	return nil
}

func changeNames(a *AppImpact) []string {
	var out []string
	for _, c := range a.Changes {
		out = append(out, c.Entry+"="+c.Name+":"+c.Before+">"+c.After)
	}
	return out
}

func rowOf(rows []AppRow, id string) *AppRow {
	for i := range rows {
		if rows[i].ID == id {
			return &rows[i]
		}
	}
	return nil
}

func layer(entry, value string, rev string) Edit {
	return Edit{Op: "layer", Entry: entry, Value: value, Revision: rev}
}

func TestPreviewGlobal(t *testing.T) {
	f := globalFixture(t)
	// Plain's own override gives x11 back: exempt from a deny of x11 (with
	// the same knock-on on its fallback-x11 as now, so nothing changes).
	f.fp.Override(t, false, "org.example.Plain", nil, "--socket=x11")

	pv, err := f.p.PreviewGlobal(layer("socket:x11", "deny", ""))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pv.Flags, []string{"--nosocket=x11"}) || pv.Command != "flatpak override --user --nosocket=x11" || pv.Revision != "" {
		t.Errorf("flags %q command %q revision %q", pv.Flags, pv.Command, pv.Revision)
	}
	// Sys is installed twice (user and system): two rows, by key.
	if len(pv.Affected) != 2 || pv.Affected[0].Key != "system/org.example.Sys" || pv.Affected[1].Key != "user/org.example.Sys" {
		t.Fatalf("affected %+v", pv.Affected)
	}
	for _, sys := range pv.Affected {
		if got := changeNames(&sys); !reflect.DeepEqual(got, []string{"socket:x11=x11:on>off"}) || !sys.Changes[0].Lost {
			t.Errorf("Sys changes %v", got)
		}
		if !reflect.DeepEqual(sys.Hints, []string{"no-display"}) {
			t.Errorf("Sys hints %v", sys.Hints)
		}
	}
	plain := impactOf(pv.Exempt, "org.example.Plain")
	if plain == nil || len(pv.Exempt) != 1 {
		t.Fatalf("exempt %+v", pv.Exempt)
	}
	if got := changeNames(plain); !reflect.DeepEqual(got, []string{"socket:fallback-x11=fallback-x11:on>off", "socket:x11=x11:on>off"}) {
		t.Errorf("Plain would lose %v", got)
	}
	if !reflect.DeepEqual(plain.Hints, []string{"x11-session-only"}) {
		t.Errorf("Plain hints %v", plain.Hints)
	}
	// Parkland has fallback-x11, which a reset x11 takes along.
	if pv.Self == nil || !reflect.DeepEqual(changeNames(pv.Self), []string{"socket:fallback-x11=fallback-x11:on>off"}) {
		t.Fatalf("self %+v", pv.Self)
	}
	if !reflect.DeepEqual(pv.Self.Hints, []string{"x11-session-only"}) {
		t.Errorf("self hints %v", pv.Self.Hints)
	}
	if pv.Related != nil {
		t.Errorf("related %+v", pv.Related)
	}

	// Network, the session bus name flatpark-spawn needs.
	pv, err = f.p.PreviewGlobal(layer("share:network", "deny", ""))
	if err != nil {
		t.Fatal(err)
	}
	if a := impactOf(pv.Affected, "org.example.Plain"); a == nil || !reflect.DeepEqual(a.Hints, []string{"no-network"}) {
		t.Errorf("network: %+v", pv.Affected)
	}
	// no-spawn only for an app flatpark-spawn is switched on for.
	f.switchOn(t, "user/org.example.Spawned", "")
	pv, err = f.p.PreviewGlobal(Edit{Op: "layer", Entry: "session-bus", Name: FlatpakTalkName, Value: "deny"})
	if err != nil {
		t.Fatal(err)
	}
	if a := impactOf(pv.Affected, "org.example.Spawned"); a == nil || !reflect.DeepEqual(a.Hints, []string{"no-spawn"}) || len(pv.Affected) != 1 {
		t.Errorf("talk-name: %+v", pv.Affected)
	}
	if !reflect.DeepEqual(pv.Flags, []string{"--no-talk-name=org.freedesktop.Flatpak"}) {
		t.Errorf("flags %q", pv.Flags)
	}
	pv, err = f.p.PreviewGlobal(layer("filesystem:home", "deny", ""))
	if err != nil {
		t.Fatal(err)
	}
	if a := impactOf(pv.Affected, "org.example.Spawned"); a == nil || !reflect.DeepEqual(a.Hints, []string{"no-home"}) {
		t.Errorf("home: %+v", pv.Affected)
	}

	// A path no app has as such: no app is affected, but Plain's
	// xdg-download is the same directory and Spawned's home holds it.
	pv, err = f.p.PreviewGlobal(Edit{Op: "layer", Entry: "filesystem:other", Name: "~/Downloads", Value: "deny"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Affected) != 0 || pv.Self != nil {
		t.Fatalf("affected %+v self %+v", pv.Affected, pv.Self)
	}
	dl := filepath.Join(f.fp.Home, "Downloads")
	want := []RelatedEntry{ // by name, as the list sorts
		{Key: "user/org.example.Spawned", ID: "org.example.Spawned", Name: "Spawned", Entry: "home", Resolved: f.fp.Home},
		{Key: "user/org.example.Plain", ID: "org.example.Plain", Name: "普通应用", Entry: "xdg-download", Resolved: dl},
	}
	if !reflect.DeepEqual(pv.Related, want) {
		t.Errorf("related\n%+v\nwant\n%+v", pv.Related, want)
	}

	// Unset of something the global does not have: nothing to do.
	pv, err = f.p.PreviewGlobal(layer("socket:x11", "unset", ""))
	if err != nil || len(pv.Flags) != 0 || len(pv.Affected) != 0 {
		t.Errorf("unset: %+v %v", pv, err)
	}
	if _, err := f.p.PreviewGlobal(layer("filesystem:host-reset", "deny", "")); !errors.Is(err, perms.ErrHostReset) {
		t.Errorf("host-reset: %v", err)
	}
	if f.exists(t, f.globalPath()) {
		t.Error("a preview wrote the global override")
	}
}

func TestApplyGlobalLayerWithExceptions(t *testing.T) {
	f := globalFixture(t)
	// The system installation's row; the user one shares the override
	// (overrides go by app id), so both are kept.
	sysKey := "system/org.example.Sys"
	e := layer("socket:x11", "deny", "")
	e.Keep = []string{sysKey}
	d, err := f.p.Apply(GlobalKey, e)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := perms.ApplyOverride(nil, "--nosocket=x11")
	if got := f.read(t, f.globalPath()); got != string(want) {
		t.Errorf("global:\n%s", got)
	}
	if r := findRow(d, "socket:x11"); r == nil || r.Layer != "deny" {
		t.Errorf("x11 row %+v", r)
	}
	if r := findRow(d, "socket:wayland"); r == nil || r.Layer != "" {
		t.Errorf("wayland row %+v", r)
	}
	// What flatpak runs the apps with: Sys keeps x11 (its exception),
	// Parkland keeps fallback-x11 (self-protection), Plain loses both.
	show := func(id string, system bool) string { return string(f.fp.ShowPermissions(t, system, id)) }
	if s := show("org.example.Sys", true); !strings.Contains(s, "sockets=x11;") {
		t.Errorf("Sys:\n%s", s)
	}
	if s := show(SelfID, false); !strings.Contains(s, "fallback-x11") {
		t.Errorf("Parkland:\n%s", s)
	}
	if s := show("org.example.Plain", false); strings.Contains(s, "x11") {
		t.Errorf("Plain:\n%s", s)
	}
	if got := f.read(t, f.p.paths.UserAppOverridePath("org.example.Sys")); got != "[Context]\nsockets=x11;\n" {
		t.Errorf("Sys override:\n%s", got)
	}
	if got := f.read(t, f.p.paths.UserAppOverridePath(SelfID)); got != "[Context]\nsockets=fallback-x11;\n" {
		t.Errorf("Parkland override:\n%s", got)
	}
	// The page's summary (exempt: both Sys rows and Parkland), the app
	// page, the list.
	if s := d.Summary; s == nil || *s != (GlobalSummary{Denied: 1, Affected: 1, Exempt: 3, CanUndo: true}) {
		t.Errorf("summary %+v", d.Summary)
	}
	pd, err := f.p.Detail("org.example.Plain")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pd.GlobalDenied, []ItemRef{{"socket:fallback-x11", "fallback-x11"}, {"socket:x11", "x11"}}) ||
		!reflect.DeepEqual(pd.GlobalHints, []string{"x11-session-only"}) {
		t.Errorf("Plain page: %+v %v", pd.GlobalDenied, pd.GlobalHints)
	}
	f.check(t, pd, false)
	rows := f.p.List()
	if r := rowOf(rows, "org.example.Plain"); r == nil || !r.GlobalDenied {
		t.Errorf("Plain row %+v", r)
	}
	for _, r := range rows {
		if r.ID == "org.example.Sys" && r.GlobalDenied {
			t.Errorf("Sys row %+v", r)
		}
	}

	// Allow and unset; exceptions only go with deny.
	if _, err := f.p.Apply(GlobalKey, Edit{Op: "layer", Entry: "socket:x11", Value: "allow", Revision: d.Revision, Keep: []string{sysKey}}); err == nil {
		t.Error("allow with Keep accepted")
	}
	d, err = f.p.Apply(GlobalKey, layer("socket:x11", "unset", d.Revision))
	if err != nil {
		t.Fatal(err)
	}
	if r := findRow(d, "socket:x11"); r.Layer != "" || d.Summary.Denied != 0 {
		t.Errorf("after unset: %+v %+v", r, d.Summary)
	}
	d, err = f.p.Apply(GlobalKey, Edit{Op: "layer", Entry: "filesystem:other", Name: "xdg-download:ro", Value: "allow", Revision: d.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.read(t, f.globalPath()); got != "[Context]\nfilesystems=xdg-download:ro;\n" {
		t.Errorf("global:\n%s", got)
	}
	if r := findRow(d, "filesystem:other"); len(r.Values) != 1 || r.Values[0].Layer != "allow" {
		t.Errorf("other row %+v", r.Values)
	}
	// Stale revision.
	if _, err := f.p.Apply(GlobalKey, layer("socket:x11", "deny", "stale")); !errors.Is(err, ErrConflict) {
		t.Errorf("stale: %v", err)
	}
	// Not on an app page.
	if _, err := f.p.Apply("org.example.Plain", layer("socket:x11", "deny", "")); err == nil {
		t.Error("layer edit on an app page accepted")
	}
}

func TestApplyGlobalRollback(t *testing.T) {
	f := globalFixture(t)
	sysOver := f.p.paths.UserAppOverridePath("org.example.Sys")
	f.fp.Override(t, false, "org.example.Sys", nil, "--share=network")
	before := f.read(t, sysOver)
	global := f.globalPath()
	f.p.writeFile = func(path string, data []byte) error {
		if path == global {
			return errors.New("injected write failure")
		}
		return perms.WriteOverride(path, data)
	}
	e := layer("socket:x11", "deny", "")
	e.Keep = []string{f.p.Resolve("org.example.Sys")}
	d, err := f.p.Apply(GlobalKey, e)
	if err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("error %v", err)
	}
	var ee *EditError
	if !errors.As(err, &ee) || d == nil {
		t.Errorf("no page with the error: %v", err)
	}
	if f.exists(t, global) {
		t.Error("global override written")
	}
	if got := f.read(t, sysOver); got != before {
		t.Errorf("Sys override not put back:\n%s", got)
	}
	if f.exists(t, f.p.paths.UserAppOverridePath(SelfID)) {
		t.Error("Parkland's override left behind")
	}
	if f.p.canUndo() {
		t.Error("a failed edit recorded for undo")
	}

	// The exception for Parkland itself fails after Sys's was written.
	selfOver := f.p.paths.UserAppOverridePath(SelfID)
	var wrote []string
	f.p.writeFile = func(path string, data []byte) error {
		if path == selfOver {
			return errors.New("injected write failure")
		}
		wrote = append(wrote, path)
		return perms.WriteOverride(path, data)
	}
	if _, err := f.p.Apply(GlobalKey, e); err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("error %v", err)
	}
	if !slices.Contains(wrote, sysOver) {
		t.Fatalf("Sys's exception was not written first: %v", wrote)
	}
	if f.exists(t, global) || f.exists(t, selfOver) || f.read(t, sysOver) != before {
		t.Error("not rolled back")
	}
}

func TestUndoGlobal(t *testing.T) {
	f := globalFixture(t)
	if _, err := f.p.UndoGlobal(); !errors.Is(err, ErrNothingToUndo) {
		t.Errorf("nothing: %v", err)
	}
	f.fp.Override(t, false, "", nil, "--socket=cups")
	globalBefore := f.read(t, f.globalPath())
	sysOver := f.p.paths.UserAppOverridePath("org.example.Sys")
	selfOver := f.p.paths.UserAppOverridePath(SelfID)

	e := layer("socket:x11", "deny", fingerprint(f.globalPath()))
	e.Keep = []string{f.p.Resolve("org.example.Sys")}
	if _, err := f.p.Apply(GlobalKey, e); err != nil {
		t.Fatal(err)
	}
	if !f.exists(t, sysOver) || !f.exists(t, selfOver) {
		t.Fatal("no exceptions written")
	}
	d, err := f.p.UndoGlobal()
	if err != nil {
		t.Fatal(err)
	}
	if got := f.read(t, f.globalPath()); got != globalBefore {
		t.Errorf("global not restored:\n%s", got)
	}
	if f.exists(t, sysOver) || f.exists(t, selfOver) {
		t.Error("exceptions not removed")
	}
	if d.Summary.CanUndo {
		t.Error("can undo twice")
	}
	if _, err := f.p.UndoGlobal(); !errors.Is(err, ErrNothingToUndo) {
		t.Errorf("second undo: %v", err)
	}

	// Changed outside since: nothing is touched.
	e.Revision = fingerprint(f.globalPath())
	if _, err := f.p.Apply(GlobalKey, e); err != nil {
		t.Fatal(err)
	}
	f.fp.Override(t, false, "org.example.Sys", []byte(f.read(t, sysOver)), "--socket=wayland")
	globalNow, sysNow, selfNow := f.read(t, f.globalPath()), f.read(t, sysOver), f.read(t, selfOver)
	d, err = f.p.UndoGlobal()
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if d == nil || d.Summary.CanUndo {
		t.Errorf("page %+v", d)
	}
	if f.read(t, f.globalPath()) != globalNow || f.read(t, sysOver) != sysNow || f.read(t, selfOver) != selfNow {
		t.Error("a conflicting undo touched files")
	}
}

func TestClearGlobalDenies(t *testing.T) {
	f := globalFixture(t)
	start := f.fp.Override(t, false, "", nil, "--nosocket=x11", "--socket=cups", "--nofilesystem=home", "--filesystem=xdg-music:ro",
		"--no-talk-name=org.a.B", "--talk-name=org.c.D", "--system-no-talk-name=org.e.F", "--unset-env=FOO", "--env=BAR=1",
		"--nofilesystem=host:reset", "--nodevice=dri")
	d, err := f.p.Detail(GlobalKey)
	if err != nil {
		t.Fatal(err)
	}
	// !x11, !home, !host:reset (and the !host it records), org.a.B,
	// org.e.F, FOO, !dri.
	if d.Summary.Denied != 8 {
		t.Errorf("denied %d", d.Summary.Denied)
	}
	if r := findRow(d, "filesystem:host-reset"); r.Layer != "deny" {
		t.Errorf("host-reset row %+v", r)
	}
	d, err = f.p.ClearGlobalDenies(d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	keep := []string{"--socket=cups", "--filesystem=xdg-music:ro", "--talk-name=org.c.D", "--env=BAR=1"}
	// flatpak's file with the rest, in a re-saved file's layout (see
	// TestGoldenGlobalLayer).
	want := f.fp.Override(t, false, "", f.fp.Override(t, false, "", nil, keep...), keep...)
	got := f.read(t, f.globalPath())
	if got != string(want) {
		t.Errorf("cleared:\n%s--- want\n%s", got, want)
	}
	if d.Summary.Denied != 0 || !d.Summary.CanUndo {
		t.Errorf("summary %+v", d.Summary)
	}
	os.WriteFile(f.globalPath(), []byte(got), 0o644) // the reference run rewrote it; same bytes
	if _, err := f.p.UndoGlobal(); err != nil {
		t.Fatal(err)
	}
	if f.read(t, f.globalPath()) != string(start) {
		t.Error("undo did not restore the denies")
	}
	if _, err := f.p.ClearGlobalDenies("stale"); !errors.Is(err, ErrConflict) {
		t.Errorf("stale: %v", err)
	}
}

func TestRecoverGlobal(t *testing.T) {
	f := globalFixture(t)
	global := f.globalPath()
	f.fp.Override(t, false, "", nil, "--nosocket=x11")
	d, _ := f.p.Detail(GlobalKey)
	if _, err := f.p.RecoverGlobal(d.Revision); err == nil {
		t.Error("recovered a good file")
	}
	broken := "[Context]\nsockets=x11\n[oops\n"
	if err := os.WriteFile(global, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	d, _ = f.p.Detail(GlobalKey)
	if len(d.Errors) == 0 {
		t.Fatal("broken file not reported")
	}
	if _, err := f.p.PreviewGlobal(layer("socket:x11", "deny", d.Revision)); !errors.Is(err, ErrGlobalBroken) {
		t.Errorf("preview on a broken file: %v", err)
	}
	if _, err := f.p.Apply(GlobalKey, layer("socket:x11", "deny", d.Revision)); !errors.Is(err, ErrGlobalBroken) {
		t.Errorf("apply on a broken file: %v", err)
	}
	d, err := f.p.RecoverGlobal(d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if f.exists(t, global) || len(d.Errors) != 0 {
		t.Error("still there")
	}
	m, _ := filepath.Glob(global + ".broken-*")
	if len(m) != 1 || f.read(t, m[0]) != broken {
		t.Fatalf("moved to %v", m)
	}
	if !regexp.MustCompile(`/global\.broken-\d{8}T\d{6}Z$`).MatchString(m[0]) {
		t.Errorf("name %s", m[0])
	}
	if _, err := f.p.RecoverGlobal(""); err == nil {
		t.Error("recovered no file")
	}
}

func TestResetSelfKeepsGlobalDenied(t *testing.T) {
	f := globalFixture(t)
	f.fp.Override(t, false, "", nil, "--nosocket=wayland", "--unshare=ipc", "--nosocket=pulseaudio")
	selfOver := f.p.paths.UserAppOverridePath(SelfID)
	f.fp.Override(t, false, SelfID, nil, "--share=network")
	d, err := f.p.Reset(f.p.Resolve(SelfID))
	if err != nil {
		t.Fatal(err)
	}
	// Parkland's manifest has ipc and wayland (not pulseaudio).
	want := []ItemRef{{"share:ipc", "ipc"}, {"socket:wayland", "wayland"}}
	if !reflect.DeepEqual(d.SelfKept, want) {
		t.Errorf("kept %+v", d.SelfKept)
	}
	if got := f.read(t, selfOver); got != "[Context]\nshared=ipc;\nsockets=wayland;\n" {
		t.Errorf("override:\n%s", got)
	}
	f.check(t, d, false)
	if len(d.GlobalDenied) != 0 {
		t.Errorf("still denied %+v", d.GlobalDenied)
	}
	// Another app's reset keeps nothing.
	d, err = f.p.Reset("org.example.Plain")
	if err != nil || d.SelfKept != nil || len(d.GlobalDenied) == 0 {
		t.Errorf("Plain: %+v %v", d.SelfKept, err)
	}
	// Without a global override, Parkland's reset deletes the file.
	os.Remove(f.globalPath())
	if d, err = f.p.Reset(f.p.Resolve(SelfID)); err != nil || d.SelfKept != nil || f.exists(t, selfOver) {
		t.Errorf("no global: %+v %v", d.SelfKept, err)
	}
}

// A global override that takes the talk-name away from an app whose
// manifest gives it (the switch then writes none of its own, which would
// win over the global override): the switch stays on, the row and the
// panel say the global settings block it.
func TestSpawnReasonGlobalDenied(t *testing.T) {
	f := globalFixture(t)
	const id = "org.example.Spawned"
	f.switchOn(t, "user/"+id, "listed")
	r := rowOf(f.p.List(), id)
	if !r.Spawn || !r.SpawnActive || slices.Contains(r.Warnings, "spawn-blocked") || r.SpawnTalkReason != "" {
		t.Fatalf("before: %+v", r)
	}
	f.fp.Override(t, false, "", nil, "--no-talk-name="+FlatpakTalkName)
	r = rowOf(f.p.List(), id)
	if !r.Spawn || r.SpawnActive || !slices.Contains(r.Warnings, "spawn-blocked") || r.SpawnTalkReason != "global-denied-talk" || !r.GlobalDenied {
		t.Errorf("row %+v", r)
	}
	d, err := f.p.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Spawn.On || d.Spawn.Blocked != "global" || !reflect.DeepEqual(d.GlobalHints, []string{"no-spawn"}) {
		t.Errorf("panel on %v blocked %q hints %v", d.Spawn.On, d.Spawn.Blocked, d.GlobalHints)
	}
	// The app's own override taking it away is not the global's doing.
	os.Remove(f.globalPath())
	over := f.fp.OverridePath(id, false)
	cur, _ := os.ReadFile(over)
	f.fp.Override(t, false, id, cur, "--no-talk-name="+FlatpakTalkName)
	r = rowOf(f.p.List(), id)
	if !r.Spawn || !slices.Contains(r.Warnings, "spawn-blocked") || r.SpawnTalkReason != "" {
		t.Errorf("own override: %+v", r)
	}
	if d, _ = f.p.Detail(id); d.Spawn.Blocked != "user" {
		t.Errorf("own override: blocked %q", d.Spawn.Blocked)
	}
	// Plain's manifest has no talk-name: the switch writes it into Plain's
	// own override, which a global deny does not reach.
	f.switchOn(t, "user/org.example.Plain", "")
	f.fp.Override(t, false, "", nil, "--no-talk-name="+FlatpakTalkName)
	if d, _ = f.p.Detail("org.example.Plain"); d.Spawn.Blocked != "" || !d.App.SpawnActive {
		t.Errorf("plain under a global deny: %+v", d.Spawn)
	}
}

// BenchmarkGlobal300: the global page (its Summary simulates every app),
// the app list (each row's GlobalDenied) and a preview, over 300 apps in an
// isolated installation (every tenth one system-wide, every seventh with
// its own override), with a global override that denies four things.
// Setting up installs the 300 apps with flatpak and takes a while.
func BenchmarkGlobal300(b *testing.B) {
	flatpaktest.Skip(b)
	fp := flatpaktest.New(b)
	for i := 0; i < 300; i++ {
		id := fmt.Sprintf("org.example.Bench%03d", i)
		fp.Install(b, flatpaktest.App{ID: id, Metadata: "[Application]\nname=" + id + "\nruntime=org.freedesktop.Platform/x86_64/26.08\n\n" +
			"[Context]\nshared=network;ipc;\nsockets=x11;fallback-x11;wayland;pulseaudio;\ndevices=dri;\nfilesystems=home;xdg-download;~/Games:ro;\n\n" +
			"[Session Bus Policy]\norg.freedesktop.Flatpak=talk\norg.kde.StatusNotifierWatcher=talk\n"}, i%10 == 0)
		if i%7 == 0 {
			fp.Override(b, false, id, nil, "--socket=x11", "--filesystem=home")
		}
	}
	fp.Override(b, false, "", nil, "--nosocket=x11", "--nofilesystem=home", "--unshare=network", "--no-talk-name=org.freedesktop.Flatpak")
	env := map[string]string{}
	for _, kv := range fp.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	p := New(Options{Env: installs.Env{Getenv: func(k string) string { return env[k] }, Home: fp.Home},
		FlatpakVersion: "1.18.6", SpawnRoot: filepath.Join(fp.Root, "spawn-root"), Languages: []string{"C"}})
	if n := len(p.List()); n < 300 {
		b.Fatalf("%d rows", n)
	}
	d, err := p.Detail(GlobalKey)
	if err != nil {
		b.Fatal(err)
	}
	b.Logf("summary %+v", *d.Summary)
	b.Run("detail", func(b *testing.B) {
		for b.Loop() {
			if _, err := p.Detail(GlobalKey); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("summary", func(b *testing.B) {
		global := perms.LoadGlobalStack(p.paths).Layers[perms.LayerUserApp].Context
		for b.Loop() {
			p.globalSummary(global)
		}
	})
	b.Run("list", func(b *testing.B) {
		for b.Loop() {
			p.List()
		}
	})
	b.Run("preview", func(b *testing.B) {
		for b.Loop() {
			if _, err := p.PreviewGlobal(Edit{Op: "layer", Entry: "socket:pulseaudio", Value: "deny"}); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestExemptFromGlobal(t *testing.T) {
	f := globalFixture(t)
	f.fp.Override(t, false, "", nil, "--nosocket=wayland", "--unshare=ipc", "--nosocket=pulseaudio")
	key := f.p.Resolve("org.example.Plain")
	d, err := f.p.Detail(key)
	if err != nil {
		t.Fatal(err)
	}
	wayland := ItemRef{"socket:wayland", "wayland"}
	if !slices.Contains(d.GlobalDenied, wayland) || len(d.GlobalDenied) < 2 {
		t.Fatalf("Plain should lose wayland and more: %+v", d.GlobalDenied)
	}
	rest := len(d.GlobalDenied) - 1

	if _, err := f.p.ExemptFromGlobal(key, []ItemRef{wayland}, "stale"); !errors.Is(err, ErrConflict) {
		t.Errorf("stale revision: %v", err)
	}
	d, err = f.p.ExemptFromGlobal(key, []ItemRef{wayland}, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(d.GlobalDenied, wayland) || len(d.GlobalDenied) != rest {
		t.Errorf("after one: %+v", d.GlobalDenied)
	}
	f.check(t, d, false)

	d, err = f.p.ExemptFromGlobal(key, nil, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.GlobalDenied) != 0 {
		t.Errorf("after all: %+v", d.GlobalDenied)
	}
	f.check(t, d, false)

	if _, err := f.p.ExemptFromGlobal(GlobalKey, nil, ""); err == nil {
		t.Error("global page accepted")
	}
}
