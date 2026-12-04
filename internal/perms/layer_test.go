package perms

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
)

// memStack is an app's stack from file contents ("" = no file).
func memStack(t *testing.T, manifest, userGlobal, userApp string) *Stack {
	t.Helper()
	s := &Stack{AppID: "org.example.App"}
	for k := range s.Layers {
		s.Layers[k].Kind = LayerKind(k)
	}
	set := func(k LayerKind, data string) {
		if data == "" {
			return
		}
		c, _, err := ParseMetadata([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		s.Layers[k] = Layer{Kind: k, Exists: true, Data: []byte(data), Context: c}
	}
	set(LayerManifest, manifest)
	set(LayerUserGlobal, userGlobal)
	set(LayerUserApp, userApp)
	return s
}

func changedItems(d Diff) []Item {
	var out []Item
	for _, c := range d.Changes {
		out = append(out, c.Item)
	}
	return out
}

const displayManifest = "[Application]\nname=org.example.App\n\n[Context]\nsockets=x11;fallback-x11;wayland;\nfilesystems=xdg-documents;\n"

func TestSimulateDenyX11(t *testing.T) {
	s := memStack(t, displayManifest, "", "")
	d, err := s.SimulateUserGlobal([]byte("[Context]\nsockets=!x11;\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Item{{KindSocket, "fallback-x11"}, {KindSocket, "x11"}}
	if got := changedItems(d); !reflect.DeepEqual(got, want) {
		t.Fatalf("changes %v, want %v", got, want)
	}
	for _, c := range d.Changes {
		if c.Before.Value != "on" || c.After.Value != "off" || !c.Lost() {
			t.Errorf("%v: %+v → %+v", c.Item, c.Before, c.After)
		}
	}
	if d.After.StateOf(Item{KindSocket, "wayland"}).Value != "on" {
		t.Error("wayland lost")
	}

	// Back again: the same items, gained.
	g := memStack(t, displayManifest, "[Context]\nsockets=!x11;\n", "")
	d, err = g.SimulateUserGlobal(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := changedItems(d); !reflect.DeepEqual(got, want) || len(d.Lost()) != 0 {
		t.Fatalf("removing the global: %v (lost %v)", got, d.Lost())
	}
}

func TestSimulateExceptionInAppOverride(t *testing.T) {
	// The app's own user override grants x11 again: x11 is not reported.
	s := memStack(t, displayManifest, "", "[Context]\nsockets=x11;\n")
	d, err := s.SimulateUserGlobal([]byte("[Context]\nsockets=!x11;\n"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Has(Item{KindSocket, "x11"}) {
		t.Errorf("x11 reported: %+v", d.Changes)
	}
	// Its x11 reset already dropped fallback-x11 below, global or not.
	if !d.Empty() {
		t.Errorf("changes %+v", d.Changes)
	}
}

func TestSimulateNoHomeKeepsXdgDocuments(t *testing.T) {
	s := memStack(t, displayManifest, "", "")
	d, err := s.SimulateUserGlobal([]byte("[Context]\nfilesystems=!home;\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Empty() {
		t.Errorf("!home changes %+v", d.Changes)
	}
	if st := d.After.StateOf(Item{KindFilesystem, "xdg-documents"}); st.Value != "rw" {
		t.Errorf("xdg-documents %+v", st)
	}
	// With home in the manifest, home is lost and xdg-documents stays.
	s = memStack(t, "[Context]\nfilesystems=home;xdg-documents:ro;\n", "", "")
	d, _ = s.SimulateUserGlobal([]byte("[Context]\nfilesystems=!home;\n"))
	if got := changedItems(d); !reflect.DeepEqual(got, []Item{{KindFilesystem, "home"}}) {
		t.Errorf("changes %v", got)
	}
}

func TestSimulateHostResetKnockOn(t *testing.T) {
	s := memStack(t, "[Context]\nfilesystems=home;xdg-download:ro;~/Games;\n", "", "")
	d, err := s.SimulateUserGlobal([]byte("[Context]\nfilesystems=!host:reset;\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Item{{KindFilesystem, "home"}, {KindFilesystem, "xdg-download"}, {KindFilesystem, "~/Games"}}
	if got := changedItems(d); !reflect.DeepEqual(got, want) {
		t.Errorf("changes %v, want %v", got, want)
	}
	if _, err := s.SimulateUserGlobal([]byte("[Context\n")); err == nil {
		t.Error("broken data accepted")
	}
}

func TestLayerValueOf(t *testing.T) {
	c, _, err := ParseMetadata([]byte("[Context]\nsockets=!x11;wayland;if:pulseaudio:has-wayland;\nfilesystems=!home;xdg-download:ro;\nunset-environment=A;\n\n[Environment]\nA=\nB=1\n\n[Session Bus Policy]\norg.a.B=none\norg.c.D=talk\n"))
	if err != nil {
		t.Fatal(err)
	}
	for it, want := range map[Item]LayerValue{
		{KindSocket, "x11"}: LayerDeny, {KindSocket, "wayland"}: LayerAllow, {KindSocket, "pulseaudio"}: LayerConditional,
		{KindSocket, "cups"}: LayerUnset, {KindFilesystem, "home"}: LayerDeny, {KindFilesystem, "xdg-download"}: LayerAllow,
		{KindEnv, "A"}: LayerDeny, {KindEnv, "B"}: LayerAllow, {KindSessionBus, "org.a.B"}: LayerDeny,
		{KindSessionBus, "org.c.D"}: LayerAllow, {KindSessionBus, "org.e.F"}: LayerUnset,
	} {
		if got := LayerValueOf(c, it); got != want {
			t.Errorf("%v: %s, want %s", it, got, want)
		}
	}
	if got := LayerValueOf(nil, Item{KindSocket, "x11"}); got != LayerUnset {
		t.Errorf("nil: %s", got)
	}
	want := []Item{{KindSocket, "x11"}, {KindFilesystem, "home"}, {KindEnv, "A"}, {KindSessionBus, "org.a.B"}}
	if got := c.Denies(); !reflect.DeepEqual(got, want) {
		t.Errorf("Denies %v, want %v", got, want)
	}
}

func TestPlanLayerRejects(t *testing.T) {
	for _, tc := range []struct {
		it   Item
		v    LayerValue
		mode string
		err  error
	}{
		{Item{KindA11yBus, "org.a.B"}, LayerDeny, "", ErrLayerKind},
		{Item{KindPolicy, "a.b"}, LayerDeny, "", ErrLayerKind},
		{Item{KindUSBHidden, "all"}, LayerDeny, "", ErrUnreachable},
		{Item{KindPersistent, ".x"}, LayerDeny, "", ErrUnreachable},
	} {
		if _, err := PlanLayerMode(nil, tc.it, tc.v, tc.mode); !errors.Is(err, tc.err) {
			t.Errorf("%v %s: %v, want %v", tc.it, tc.v, err, tc.err)
		}
	}
	for _, tc := range []struct {
		it   Item
		v    LayerValue
		mode string
	}{
		{Item{KindSocket, "teleport"}, LayerAllow, ""},
		{Item{KindSocket, "x11"}, LayerAllow, "ro"},
		{Item{KindFilesystem, "~/x"}, LayerAllow, "bogus"},
		{Item{KindFilesystem, "relative"}, LayerDeny, ""},
		{Item{KindSessionBus, "nodots"}, LayerDeny, ""},
		{Item{KindSessionBus, "org.a.B"}, LayerAllow, "see"},
		{Item{KindEnv, "A"}, LayerAllow, ""},
		{Item{KindSocket, "x11"}, "maybe", ""},
	} {
		if _, err := PlanLayerMode(nil, tc.it, tc.v, tc.mode); err == nil {
			t.Errorf("%v %s %q accepted", tc.it, tc.v, tc.mode)
		}
	}
	// Unset of something the file does not have: nothing to do.
	if p, err := PlanLayer([]byte("[Context]\nsockets=wayland;\n"), Item{KindSocket, "x11"}, LayerUnset); err != nil || !p.Empty() {
		t.Errorf("unset absent: %+v %v", p, err)
	}
}

// TestSimulateMatchesFlatpak: apps installed in an isolated installation
// (one user, one system), each global written by `flatpak override
// --user` itself; the effective permissions EffectiveWithUserGlobal
// predicts from the stack read before the global was written must be what
// `flatpak info --show-permissions` prints afterwards.
func TestSimulateMatchesFlatpak(t *testing.T) {
	flatpaktest.Skip(t)
	env := flatpaktest.New(t)
	meta := func(id string) string {
		return "[Application]\nname=" + id + "\nruntime=org.freedesktop.Platform/x86_64/26.08\n\n[Context]\n" +
			"shared=network;ipc;\nsockets=x11;fallback-x11;wayland;pulseaudio;\ndevices=dri;\n" +
			"filesystems=home;xdg-documents;xdg-download:ro;~/Games;\n\n[Session Bus Policy]\norg.freedesktop.Flatpak=talk\n\n[Environment]\nGTK_THEME=Adwaita\n"
	}
	const userApp, sysApp, keptApp = "org.example.SimUser", "org.example.SimSys", "org.example.SimKept"
	env.Install(t, flatpaktest.App{ID: userApp, Metadata: meta(userApp)}, false)
	env.Install(t, flatpaktest.App{ID: sysApp, Metadata: meta(sysApp)}, true)
	env.Install(t, flatpaktest.App{ID: keptApp, Metadata: meta(keptApp)}, false)
	// keptApp's own override gives x11 and home back.
	env.Override(t, false, keptApp, nil, "--socket=x11", "--filesystem=home")
	// A system-level global under everything, for the system app.
	env.Override(t, true, "", nil, "--nosocket=pulseaudio")
	paths := OverridePaths{UserDir: env.UserDir, SystemDir: env.SystemDir}
	metaPath := func(dir, id string) string {
		return filepath.Join(dir, "app", id, "x86_64", "stable", "active", "metadata")
	}
	apps := []struct {
		id     string
		system bool
		meta   string
	}{
		{userApp, false, metaPath(env.UserDir, userApp)},
		{sysApp, true, metaPath(env.SystemDir, sysApp)},
		{keptApp, false, metaPath(env.UserDir, keptApp)},
	}
	globals := map[string][]string{
		"deny-x11":       {"--nosocket=x11"},
		"deny-home":      {"--nofilesystem=home"},
		"deny-network":   {"--unshare=network", "--no-talk-name=org.freedesktop.Flatpak", "--nodevice=dri"},
		"deny-path":      {"--nofilesystem=~/Games", "--nofilesystem=xdg-download"},
		"unset-env":      {"--unset-env=GTK_THEME", "--unset-env=OTHER"},
		"host-reset":     {"--nofilesystem=host:reset"},
		"allow-and-deny": {"--socket=cups", "--filesystem=~/Music:ro", "--nosocket=wayland"},
	}
	global := env.OverridePath("", false)
	for name, flags := range globals {
		t.Run(name, func(t *testing.T) {
			if err := os.Remove(global); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			var stacks []*Stack
			for _, a := range apps {
				stacks = append(stacks, LoadStack(a.id, a.meta, a.system, paths))
			}
			data := env.Override(t, false, "", nil, flags...)
			for i, a := range apps {
				st := stacks[i]
				pred, err := st.EffectiveWithUserGlobal(data)
				if err != nil {
					t.Fatal(err)
				}
				want := string(env.ShowPermissions(t, a.system, a.id))
				if got := string(pred.InfoText()); got != want {
					t.Errorf("%s: predicted\n%s--- flatpak info\n%s", a.id, got, want)
				}
				// The diff is consistent with what flatpak reports.
				d, err := st.SimulateUserGlobal(data)
				if err != nil {
					t.Fatal(err)
				}
				if string(d.After.InfoText()) != want {
					t.Errorf("%s: diff's After differs", a.id)
				}
				if d.Empty() != (string(st.Effective().InfoText()) == want) {
					t.Errorf("%s: diff %v, but info before/after equal: %v", a.id, changedItems(d), d.Empty())
				}
				if a.id == keptApp && (d.Has(Item{KindSocket, "x11"}) || d.Has(Item{KindFilesystem, "home"})) {
					t.Errorf("%s: its exceptions reported: %v", a.id, changedItems(d))
				}
			}
		})
	}
}
