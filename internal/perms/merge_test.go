package perms

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
)

// Merge tests: an app is installed into an isolated user installation and
// copied into an isolated system installation; overrides at every level
// are written with the real `flatpak override`; `flatpak info
// --show-permissions` is the reference for the merged result.

const oracleApp = "org.example.Oracle"

const oracleMetadata = `[Application]
name=org.example.Oracle
runtime=org.example.Platform/x86_64/1
command=app

[Context]
shared=network;ipc;
sockets=x11;wayland;fallback-x11;pulseaudio;pcsc;if:pcsc:has-usb-device;
devices=dri;!all;all;if:all:!has-input-device;input;
features=devel;
filesystems=home;xdg-download:ro;~/.config/oracle:create;!~/.ssh;/opt/oracle;
persistent=.oracle;
unset-environment=UNSET_ME;

[Session Bus Policy]
org.freedesktop.Notifications=talk
org.example.Oracle.*=own
org.gnome.Shell=see

[System Bus Policy]
org.freedesktop.UPower=talk

[Environment]
FOO=manifest
UNSET_ME=
SPACED=\sleading

[USB Devices]
enumerable-devices=vnd:0123;
hidden-devices=vnd:0123+dev:0001;

[Policy subsystem]
key=a;b;

[Extension org.flatpark.Spawn]
directory=lib/spawn
version=1
`

type layerFlags struct {
	sysGlobal, sysApp, userGlobal, userApp []string
}

type mergeScenario struct {
	name   string
	layers layerFlags
}

func mergeScenarios() []mergeScenario {
	f := func(flags ...string) []string { return flags }
	return []mergeScenario{
		{"none", layerFlags{}},
		{"user-revokes-x11-drops-fallback", layerFlags{userApp: f("--nosocket=x11")}},
		{"global-revokes-x11-app-restores-fallback", layerFlags{userGlobal: f("--nosocket=x11"), userApp: f("--socket=fallback-x11")}},
		{"system-host-reset-user-adds", layerFlags{sysGlobal: f("--nofilesystem=host:reset", "--filesystem=~/sys"), userApp: f("--filesystem=~/after:ro")}},
		{"user-host-reset", layerFlags{userGlobal: f("--filesystem=~/global"), userApp: f("--nofilesystem=host:reset", "--filesystem=xdg-music")}},
		{"env-chain", layerFlags{sysApp: f("--unset-env=FOO"), userGlobal: f("--env=FOO=global", "--env=G=1"), userApp: f("--env=BAR=1", "--unset-env=G", "--env=UNSET_ME=back")}},
		{"bus-chain", layerFlags{userGlobal: f("--no-talk-name=org.freedesktop.Notifications"), userApp: f("--talk-name=org.freedesktop.Notifications", "--system-no-talk-name=org.freedesktop.UPower", "--own-name=org.example.Oracle.Extra")}},
		{"usb", layerFlags{sysGlobal: f("--nousb=all"), userApp: f("--usb=all", "--nousb=vnd:0123", "--usb=cls:03:*")}},
		{"conditional-override", layerFlags{userApp: f("--socket-if=x11:has-wayland", "--device-if=all:!has-input-device", "--device-if=all:true")}},
		{"features", layerFlags{sysApp: f("--allow=bluetooth"), userGlobal: f("--disallow=devel"), userApp: f("--allow=multiarch")}},
		{"generic-policy", layerFlags{userGlobal: f("--add-policy=subsystem.key=g"), userApp: f("--remove-policy=subsystem.key=a", "--add-policy=subsystem.key=c", "--add-policy=new.k=v")}},
		{"persistent", layerFlags{userApp: f("--persist=.more"), sysApp: f("--persist=.sys")}},
		{"filesystem-modes", layerFlags{sysApp: f("--filesystem=xdg-download"), userGlobal: f("--nofilesystem=home", "--filesystem=~/.ssh:ro"), userApp: f("--filesystem=/opt/oracle:ro", "--nofilesystem=~/.config/oracle")}},
		{"shares", layerFlags{userGlobal: f("--unshare=network"), userApp: f("--unshare=ipc"), sysGlobal: f("--share=network")}},
		{"everything", layerFlags{
			sysGlobal:  f("--nosocket=pulseaudio", "--filesystem=xdg-documents", "--env=SYS=1"),
			sysApp:     f("--socket=cups", "--talk-name=org.sys.App", "--persist=.sysapp"),
			userGlobal: f("--nosocket=x11", "--nodevice=dri", "--unset-env=SYS", "--usb=vnd:9999"),
			userApp:    f("--socket=x11", "--device=kvm", "--nofilesystem=home", "--filesystem=~/Projects", "--env=SYS=user", "--system-own-name=org.example.Oracle.Sys"),
		}},
	}
}

type oracle struct {
	env   *flatpaktest.Env
	paths OverridePaths
	// metadata paths of the deployed app in each installation
	userMetadata, sysMetadata string
}

func newOracle(t *testing.T) *oracle {
	t.Helper()
	env := flatpaktest.New(t)
	env.Install(t, flatpaktest.App{ID: oracleApp, Metadata: oracleMetadata}, true)
	o := &oracle{env: env, paths: OverridePaths{UserDir: env.UserDir, SystemDir: env.SystemDir}}
	o.userMetadata = filepath.Join(env.UserDir, "app", oracleApp, "current", "active", "metadata")
	o.sysMetadata = filepath.Join(env.SystemDir, "app", oracleApp, "current", "active", "metadata")
	for _, p := range []string{o.userMetadata, o.sysMetadata} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

func (o *oracle) clearOverrides(t *testing.T) {
	for _, d := range []string{o.env.UserDir, o.env.SystemDir} {
		if err := os.RemoveAll(filepath.Join(d, "overrides")); err != nil {
			t.Fatal(err)
		}
	}
}

func (o *oracle) writeLayers(t *testing.T, l layerFlags) {
	t.Helper()
	o.clearOverrides(t)
	if l.sysGlobal != nil {
		o.env.Override(t, true, "", nil, l.sysGlobal...)
	}
	if l.sysApp != nil {
		o.env.Override(t, true, oracleApp, nil, l.sysApp...)
	}
	if l.userGlobal != nil {
		o.env.Override(t, false, "", nil, l.userGlobal...)
	}
	if l.userApp != nil {
		o.env.Override(t, false, oracleApp, nil, l.userApp...)
	}
}

func (o *oracle) stack(system bool) *Stack {
	md := o.userMetadata
	if system {
		md = o.sysMetadata
	}
	return LoadStack(oracleApp, md, system, o.paths)
}

func TestEffectiveMatchesFlatpakInfo(t *testing.T) {
	o := newOracle(t)
	compared := 0
	for _, sc := range mergeScenarios() {
		t.Run(sc.name, func(t *testing.T) {
			o.writeLayers(t, sc.layers)
			for _, system := range []bool{false, true} {
				want := o.env.ShowPermissions(t, system, oracleApp)
				s := o.stack(system)
				if errs := s.Errors(); len(errs) > 0 {
					t.Fatal(errs)
				}
				got := s.Effective().InfoText()
				compared++
				if string(got) != string(want) {
					t.Fatalf("system=%v: differs from flatpak info --show-permissions\n--- flatpak\n%s--- ours\n%s", system, want, got)
				}
			}
		})
	}
	t.Logf("compared %d merged permission sets with flatpak info --show-permissions", compared)
}

func entry(t *testing.T, s *Stack, kind ItemKind, name string) EntryState {
	t.Helper()
	return s.Lookup(Item{kind, name})
}

func TestProvenance(t *testing.T) {
	o := newOracle(t)
	o.writeLayers(t, layerFlags{
		sysApp:     []string{"--socket=cups", "--nofilesystem=/opt/oracle"},
		userGlobal: []string{"--nosocket=pulseaudio", "--env=G=1"},
		userApp:    []string{"--nosocket=x11", "--filesystem=~/Projects:ro", "--talk-name=org.example.New", "--env=FOO=user", "--filesystem=/opt/oracle"},
	})
	sys := o.stack(true)
	user := o.stack(false)

	check := func(s *Stack, kind ItemKind, name string, src LayerKind, origin Origin, state string) {
		t.Helper()
		e := entry(t, s, kind, name)
		if e.Source != src || e.Origin != origin || e.State.Value != state {
			t.Errorf("%v:%s = source %v origin %v state %q; want %v %v %q", kind, name, e.Source, e.Origin, e.State.Value, src, origin, state)
		}
	}
	check(sys, KindSocket, "wayland", LayerManifest, OriginManifest, "on")
	check(sys, KindSocket, "cups", LayerSystemApp, OriginSystem, "on")
	check(user, KindSocket, "cups", LayerNone, OriginNone, "off") // system overrides do not apply to user installs
	check(sys, KindSocket, "pulseaudio", LayerUserGlobal, OriginUserRevoked, "off")
	check(sys, KindSocket, "x11", LayerUserApp, OriginUserRevoked, "off")
	// Resetting x11 also removed the manifest's fallback-x11.
	check(sys, KindSocket, "fallback-x11", LayerUserApp, OriginUserRevoked, "off")
	check(sys, KindFilesystem, "~/Projects", LayerUserApp, OriginUserAdded, "ro")
	check(sys, KindFilesystem, "/opt/oracle", LayerUserApp, OriginUserAdded, "rw")
	check(user, KindFilesystem, "/opt/oracle", LayerManifest, OriginManifest, "rw")
	check(sys, KindSessionBus, "org.example.New", LayerUserApp, OriginUserAdded, "talk")
	check(sys, KindEnv, "FOO", LayerUserApp, OriginUserChanged, "=user")
	check(sys, KindEnv, "G", LayerUserGlobal, OriginUserChanged, "=1")
	check(sys, KindSocket, "pcsc", LayerManifest, OriginManifest, "if:has-usb-device")

	if e := entry(t, sys, KindSocket, "pcsc"); !e.Conditional {
		t.Error("pcsc should be conditional")
	}
	if e := entry(t, sys, KindSocket, "x11"); !e.DiffersFromManifest {
		t.Error("x11 should differ from the manifest")
	}
	if e := entry(t, sys, KindSocket, "wayland"); e.DiffersFromManifest {
		t.Error("wayland should not differ from the manifest")
	}
	if !user.HasUserOverride() {
		t.Error("HasUserOverride = false")
	}
}

// Plans are checked twice: the written file must make flatpak compute the
// state we predicted, and a plan without drops must produce the same file
// as running flatpak override with the plan's flags.
func TestPlanUserAgainstFlatpak(t *testing.T) {
	o := newOracle(t)
	type planCase struct {
		name    string
		layers  layerFlags
		changes []Change
		drops   bool // expect the plan to use drops
	}
	fs := func(path, v string) Change { return Change{Item{KindFilesystem, path}, State{v != "", v}} }
	cases := []planCase{
		{name: "revoke-x11", changes: []Change{ToggleChange(KindSocket, "x11", false)}},
		{name: "revoke-x11-keep-fallback", changes: []Change{ToggleChange(KindSocket, "x11", false), ToggleChange(KindSocket, "fallback-x11", true)}},
		{name: "regrant-x11-drops-entry", layers: layerFlags{userApp: []string{"--nosocket=x11", "--socket=cups"}},
			changes: []Change{ToggleChange(KindSocket, "x11", true)}, drops: true},
		{name: "add-and-revoke-paths", changes: []Change{fs("~/Games", "ro"), fs("home", "none"), fs("xdg-download", "rw")}},
		{name: "undo-user-path", layers: layerFlags{userApp: []string{"--filesystem=~/Games:ro", "--talk-name=org.a.B"}},
			changes: []Change{fs("~/Games", "")}, drops: true},
		{name: "host-reset", changes: []Change{fs(HostReset, "none")}},
		{name: "undo-host-reset", layers: layerFlags{userApp: []string{"--nofilesystem=host:reset"}},
			changes: []Change{fs(HostReset, ""), fs("host", "")}, drops: true},
		{name: "env", changes: []Change{
			{Item{KindEnv, "FOO"}, State{true, "=changed"}},
			{Item{KindEnv, "NEW"}, State{true, "=x y;z"}},
			{Item{KindEnv, "UNSET_ME"}, State{true, "=restored"}},
		}},
		{name: "env-unset", changes: []Change{{Item{KindEnv, "FOO"}, State{true, "unset"}}}},
		{name: "bus", changes: []Change{
			{Item{KindSessionBus, "org.freedesktop.Notifications"}, State{true, "none"}},
			{Item{KindSessionBus, "org.freedesktop.Flatpak"}, State{true, "talk"}},
			{Item{KindSystemBus, "org.freedesktop.UPower"}, State{true, "none"}},
			{Item{KindSystemBus, "org.freedesktop.login1"}, State{true, "talk"}},
		}},
		{name: "usb", changes: []Change{
			{Item{KindUSBEnumerable, "all"}, State{Present: true}},
			{Item{KindUSBHidden, "vnd:0123"}, State{Present: true}},
		}},
		{name: "persistent", changes: []Change{{Item{KindPersistent, ".new"}, State{Present: true}}}},
		{name: "devices-features-shares", changes: []Change{
			ToggleChange(KindDevice, "kvm", true), ToggleChange(KindDevice, "dri", false),
			ToggleChange(KindFeature, "devel", false), ToggleChange(KindFeature, "bluetooth", true),
			ToggleChange(KindShare, "network", false),
		}},
		{name: "over-global", layers: layerFlags{userGlobal: []string{"--nosocket=wayland", "--nofilesystem=home"}},
			changes: []Change{ToggleChange(KindSocket, "wayland", true), fs("home", "rw")}},
	}
	for _, tc := range cases {
		for _, system := range []bool{false, true} {
			name := tc.name + map[bool]string{false: "/user", true: "/system"}[system]
			t.Run(name, func(t *testing.T) {
				o.writeLayers(t, tc.layers)
				s := o.stack(system)
				plan, err := s.PlanUser(tc.changes...)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("plan: drops %v, flags %q", plan.Drops, plan.Flags)
				if tc.drops != (len(plan.Drops) > 0) {
					t.Errorf("drops = %v, want drops: %v", plan.Drops, tc.drops)
				}
				before := s.Layers[LayerUserApp].Data
				data, err := s.ApplyUser(plan)
				if err != nil {
					t.Fatal(err)
				}
				if len(plan.Drops) == 0 {
					var start []byte
					if s.Layers[LayerUserApp].Exists {
						start = before
					}
					want := o.env.Override(t, false, oracleApp, start, plan.Flags...)
					if string(want) != string(data) {
						t.Fatalf("plan %q: file differs from flatpak override\n--- flatpak\n%s--- ours\n%s", plan.Flags, want, data)
					}
				}
				path := o.paths.UserAppOverridePath(oracleApp)
				if err := WriteOverride(path, data); err != nil {
					t.Fatal(err)
				}
				after := o.stack(system)
				if got, want := string(after.Effective().InfoText()), string(o.env.ShowPermissions(t, system, oracleApp)); got != want {
					t.Fatalf("after writing, flatpak computes\n%s\nwe predict\n%s", want, got)
				}
				eff := after.Effective()
				for _, ch := range tc.changes {
					if st := eff.StateOf(ch.Item); !st.Equal(ch.State, ch.Item.Kind) {
						t.Errorf("%v = %+v, want %+v", ch.Item, st, ch.State)
					}
				}
				// Nothing else changed.
				prev := s.Effective()
				changed := map[Item]bool{}
				var changedItems []Item
				for _, ch := range tc.changes {
					changed[ch.Item] = true
					changedItems = append(changedItems, ch.Item)
				}
				for _, it := range append(prev.Items(), eff.Items()...) {
					if changed[it] || Follows(it, changedItems) {
						continue
					}
					if !prev.StateOf(it).Equal(eff.StateOf(it), it.Kind) {
						t.Errorf("%v changed from %+v to %+v", it, prev.StateOf(it), eff.StateOf(it))
					}
				}
			})
		}
	}
}

func TestPlanUserRefusals(t *testing.T) {
	o := newOracle(t)
	o.writeLayers(t, layerFlags{userApp: []string{"--socket-if=cups:has-wayland"}})
	s := o.stack(false)
	if _, err := s.PlanUser(ToggleChange(KindSocket, "cups", true)); err == nil || !strings.Contains(err.Error(), ErrConditional.Error()) {
		t.Errorf("changing a conditional user entry: err = %v", err)
	}
	// The manifest's persistent path and USB rule cannot be revoked.
	if _, err := s.PlanUser(Change{Item{KindPersistent, ".oracle"}, State{}}); err == nil {
		t.Error("removing a manifest persistent path should fail")
	}
	if _, err := s.PlanUser(Change{Item{KindUSBEnumerable, "vnd:0123"}, State{}}); err == nil {
		t.Error("removing a manifest USB rule should fail")
	}
	// The conditional entry survives an unrelated change untouched.
	plan, err := s.PlanUser(ToggleChange(KindSocket, "x11", false))
	if err != nil {
		t.Fatal(err)
	}
	data, err := s.ApplyUser(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "if:cups:has-wayland") {
		t.Errorf("conditional lost:\n%s", data)
	}
}

func TestResetOverride(t *testing.T) {
	o := newOracle(t)
	o.writeLayers(t, layerFlags{userApp: []string{"--nosocket=x11"}})
	path := o.paths.UserAppOverridePath(oracleApp)
	if err := ResetOverride(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("override still there: %v", err)
	}
	if err := ResetOverride(path); err != nil {
		t.Fatalf("second reset: %v", err)
	}
	if got, want := string(o.stack(false).Effective().InfoText()), string(o.env.ShowPermissions(t, false, oracleApp)); got != want {
		t.Fatalf("after reset\n%s\nvs flatpak\n%s", got, want)
	}
}

// Taking every entry out leaves no file behind (not an empty one), and an
// empty file someone else left is not an override.
func TestBlankOverride(t *testing.T) {
	o := newOracle(t)
	o.writeLayers(t, layerFlags{userApp: []string{"--nosocket=x11"}})
	path := o.paths.UserAppOverridePath(oracleApp)
	st := o.stack(false)
	data, err := st.ApplyUser(Plan{Drops: []Item{{KindSocket, "x11"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !Blank(data) {
		t.Fatalf("not blank after dropping the only entry:\n%s", data)
	}
	if err := WriteOverride(path, data); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("empty override still there: %v", err)
	}
	for _, c := range []string{"", "[Context]\n", "# note\n\n[Context]\n[Session Bus Policy]\n"} {
		if err := os.WriteFile(path, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
		if o.stack(false).HasUserOverride() {
			t.Errorf("%q counts as an override", c)
		}
	}
	if Blank([]byte("[Context]\nsockets=!x11;\n")) {
		t.Error("an override with a key is blank")
	}
}

// The global page edits <user dir>/overrides/global, which applies to every
// app; the written file matches flatpak override and flatpak applies it.
func TestGlobalStack(t *testing.T) {
	o := newOracle(t)
	o.writeLayers(t, layerFlags{userGlobal: []string{"--nosocket=x11", "--env=G=1"}})
	g := LoadGlobalStack(o.paths)
	if got := string(g.Effective().Format()); got != "[Environment]\nG=1\n" {
		t.Errorf("global effective (flattened):\n%s", got)
	}
	plan, err := g.PlanUser(
		ToggleChange(KindSocket, "wayland", false),
		Change{Item{KindFilesystem, "xdg-download"}, State{true, "ro"}},
		Change{Item{KindEnv, "G"}, State{}},
	)
	if err != nil {
		t.Fatal(err)
	}
	data, err := g.ApplyUser(plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Drops) == 0 {
		t.Fatalf("expected the env var to be dropped: %+v", plan)
	}
	// Removing [Environment] leaves the blank line that separated it in
	// [Context], exactly as GKeyFile does when flatpak drops a group
	// (golden case existing/a11y-dropped-on-resave shows the same).
	if want := "[Context]\nsockets=!x11;\nfilesystems=xdg-download:ro;\n\n"; string(data) != want {
		t.Fatalf("global override\n--- want\n%q\n--- ours\n%q", want, data)
	}
	if err := WriteOverride(o.paths.UserAppOverridePath(""), data); err != nil {
		t.Fatal(err)
	}
	for _, system := range []bool{false, true} {
		if got, want := string(o.stack(system).Effective().InfoText()), string(o.env.ShowPermissions(t, system, oracleApp)); got != want {
			t.Fatalf("system=%v after global edit\n--- flatpak\n%s--- ours\n%s", system, want, got)
		}
	}
}
