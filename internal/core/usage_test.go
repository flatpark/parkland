package core

import (
	"os"
	osexec "os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/keyfile"
)

// TestUnusedLikeFlatpak builds installations with every way flatpak
// keeps a runtime, and compares the runtimes Parkland calls unused with
// what the real `flatpak uninstall --unused` would uninstall, for the
// user and the system installation.
func TestUnusedLikeFlatpak(t *testing.T) {
	f := newFixture(t)
	fp := f.fp
	app := func(id, meta string) {
		fp.Install(t, flatpaktest.App{ID: id, Metadata: "[Application]\nname=" + id + "\n" + meta}, false)
	}
	rt := func(ref, meta string) {
		id := strings.Split(ref, "/")[0]
		fp.InstallRuntime(t, ref, "[Runtime]\nname="+id+"\n"+meta)
	}
	ext := func(ref, of, meta string) {
		rt(ref, "\n[ExtensionOf]\nref=runtime/"+of+"\n"+meta)
	}

	// An app: its runtime; the runtime's sdk; extension points of both.
	app("org.example.One", "runtime=org.a.Platform/x86_64/1\nsdk=org.a.Sdk/x86_64/1\n\n"+
		"[Extension org.example.One.Locale]\ndirectory=share/runtime/locale\n\n"+
		"[Extension org.example.Plugins]\ndirectory=plugins\nsubdirectories=true\nversion=2\n")
	rt("org.a.Platform/x86_64/1", "runtime=org.a.Platform/x86_64/1\nsdk=org.a.Sdk/x86_64/1\n\n"+
		"[Extension org.a.Platform.GL]\ndirectory=lib/GL\nversions=1;1-extra\nversion=1\nsubdirectories=true\nno-autodownload=true\n\n"+
		"[Extension org.a.Platform.VAAPI.Intel]\ndirectory=lib/dri/intel\nno-autodownload=true\nautoprune-unless=have-intel-gpu\n\n"+
		"[Extension org.a.Platform.Icons@v1]\ndirectory=share/icons\nversion=1.0\n\n"+
		"[Extension org.a.Platform.Codecs]\ndirectory=lib/codecs\nautoprune-unless=have-kernel-module-parkland_test_none\n")
	rt("org.a.Sdk/x86_64/1", "runtime=org.a.Platform/x86_64/1\nsdk=org.a.Sdk/x86_64/1\n")
	ext("org.a.Platform.GL.default/x86_64/1", "org.a.Platform/x86_64/1", "")
	ext("org.a.Platform.GL.mesa/x86_64/1-extra", "org.a.Platform/x86_64/1", "")
	ext("org.a.Platform.GL.default/x86_64/9", "org.a.Platform/x86_64/1", "") // a branch no point names
	ext("org.a.Platform.VAAPI.Intel/x86_64/1", "org.a.Platform/x86_64/1", "")
	ext("org.a.Platform.Icons/x86_64/1.0", "org.a.Platform/x86_64/1", "")
	ext("org.a.Platform.Codecs/x86_64/1", "org.a.Platform/x86_64/1", "") // auto-pruned: no such module
	ext("org.example.One.Locale/x86_64/stable", "org.example.One/x86_64/stable", "")
	ext("org.example.Plugins.Foo/x86_64/2", "org.example.One/x86_64/stable", "")
	ext("org.example.Plugins.Bar/x86_64/3", "org.example.One/x86_64/stable", "")
	ext("org.example.Lonely/x86_64/1", "org.example.Old/x86_64/1", "")
	rt("org.example.Old/x86_64/1", "")

	// Pinned runtimes are roots: they keep their sdk; a pinned extension
	// with extra data keeps the runtime it extends unless NoRuntime.
	rt("org.example.Pinned/x86_64/1", "sdk=org.example.PinSdk/x86_64/1\n")
	rt("org.example.PinSdk/x86_64/1", "")
	// (The [Extra Data] group goes into the deployed metadata afterwards:
	// installing it would download the data.)
	extra := "\n[Extra Data]\nname=x\nuri=https://example.org/x\nsize=1\n"
	ext("org.example.Extra/x86_64/1", "org.example.ExtraBase/x86_64/1", "runtime=runtime/org.example.ExtraBase/x86_64/1\n")
	appendMeta(t, fp.UserDir, "org.example.Extra/x86_64/1", extra)
	rt("org.example.ExtraBase/x86_64/1", "")
	ext("org.example.ExtraNo/x86_64/1", "org.example.ExtraBase2/x86_64/1", "runtime=runtime/org.example.ExtraBase2/x86_64/1\n")
	appendMeta(t, fp.UserDir, "org.example.ExtraNo/x86_64/1", extra+"NoRuntime=true\n")
	rt("org.example.ExtraBase2/x86_64/1", "")
	fp.MustRun(t, "pin", "--user", "org.example.Pinne*/x86_64")
	fp.MustRun(t, "pin", "--user", "runtime/org.example.Extra/x86_64/1")
	fp.MustRun(t, "pin", "--user", "org.example.ExtraNo")

	// The system installation: a user app runs on a system runtime; a
	// system runtime the user installation also has is not the one used;
	// a system app; a system pin.
	app("org.example.Two", "runtime=org.b.Platform/x86_64/1\n")
	rt("org.b.Platform/x86_64/1", "")
	fp.MoveToSystem(t, "runtime", "org.b.Platform")
	app("org.example.SysApp", "runtime=org.c.Platform/x86_64/1\n")
	rt("org.c.Platform/x86_64/1", "")
	rt("org.c.Old/x86_64/1", "")
	rt("org.c.Kept/x86_64/1", "")
	fp.MoveToSystem(t, "app", "org.example.SysApp")
	fp.MoveToSystem(t, "runtime", "org.c.Platform")
	fp.MoveToSystem(t, "runtime", "org.c.Old")
	fp.MoveToSystem(t, "runtime", "org.c.Kept")
	sysA := filepath.Join(fp.SystemDir, "runtime", "org.a.Platform")
	if out, err := osexec.Command("cp", "-a", filepath.Join(fp.UserDir, "runtime", "org.a.Platform"), sysA).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	setSystemPins(t, fp, "runtime/org.c.Kept/x86_64/1")
	// A user runtime only a system app runs on: flatpak does not look at
	// the system installation's apps and would uninstall it; Parkland
	// keeps it.
	app("org.example.SysApp2", "runtime=org.d.Platform/x86_64/1\n")
	rt("org.d.Platform/x86_64/1", "")
	fp.MoveToSystem(t, "app", "org.example.SysApp2")

	f.p.Rescan()
	got := map[string][]string{}
	rows := map[string]RuntimeRow{}
	for _, r := range f.p.runtimes() {
		if r.PinsUnknown {
			t.Errorf("%s: pins unknown", r.Ref)
		}
		rows[r.Installation+" "+r.Ref] = r
		if r.Unused {
			got[r.Installation] = append(got[r.Installation], r.ID+"//"+r.Branch)
		}
	}
	for _, inst := range []string{"user", "system"} {
		want := fp.Unused(t, inst == "system")
		if inst == "user" {
			want = without(want, "org.d.Platform//1")
		}
		sort.Strings(want)
		sort.Strings(got[inst])
		if !reflect.DeepEqual(got[inst], want) {
			t.Errorf("%s unused:\n ours    %v\n flatpak %v", inst, got[inst], want)
		}
	}
	// The cases are all there (not merely agreeing on nothing).
	for key, unused := range map[string]bool{
		"user org.a.Sdk/x86_64/1": false, "user org.a.Platform.GL.mesa/x86_64/1-extra": false,
		"user org.a.Platform.GL.default/x86_64/9": true, "user org.a.Platform.Icons/x86_64/1.0": false,
		"user org.a.Platform.Codecs/x86_64/1": true, "user org.example.One.Locale/x86_64/stable": false,
		"user org.example.Plugins.Foo/x86_64/2": false, "user org.example.Plugins.Bar/x86_64/3": true,
		"user org.example.Lonely/x86_64/1": true, "user org.example.Old/x86_64/1": true,
		"user org.example.PinSdk/x86_64/1": false, "user org.example.ExtraBase/x86_64/1": false,
		"user org.example.ExtraBase2/x86_64/1": true, "user org.d.Platform/x86_64/1": false,
		"system org.b.Platform/x86_64/1": false, "system org.a.Platform/x86_64/1": true,
		"system org.c.Platform/x86_64/1": false, "system org.c.Old/x86_64/1": true, "system org.c.Kept/x86_64/1": false,
	} {
		r, ok := rows[key]
		if !ok || r.Unused != unused {
			t.Errorf("%s: unused %v, want %v (%+v)", key, r.Unused, unused, r.Needed)
		}
	}
	if r := rows["user org.example.PinSdk/x86_64/1"]; !reflect.DeepEqual(r.Needed,
		[]Need{{Ref: "runtime/org.example.Pinned/x86_64/1", Via: "sdk", Installation: "user"}}) {
		t.Errorf("pin sdk needed %+v", r.Needed)
	}
	if r := rows["user org.example.Pinned/x86_64/1"]; strings.Join(r.Pins, " ") != "org.example.Pinne*/x86_64" {
		t.Errorf("pins %+v", r.Pins)
	}
	if r := rows["system org.b.Platform/x86_64/1"]; !reflect.DeepEqual(r.Needed,
		[]Need{{Ref: "app/org.example.Two/x86_64/stable", Via: "runtime", Installation: "user"}}) {
		t.Errorf("shadowed user app %+v", r.Needed)
	}
}

func without(xs []string, x string) []string {
	var out []string
	found := false
	for _, y := range xs {
		if y == x {
			found = true
			continue
		}
		out = append(out, y)
	}
	if !found {
		return append(out, "(flatpak keeps "+x+")")
	}
	return out
}

// appendMeta adds text to a deployed runtime's metadata.
func appendMeta(t *testing.T, inst, ref, text string) {
	t.Helper()
	path := filepath.Join(inst, "runtime", ref, "active", "metadata")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Deployed files are read-only (hard links into the repo): replace it.
	os.Remove(path)
	if err := os.WriteFile(path, append(data, text...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// setSystemPins writes the system installation's pins into its
// repo/config, as the system helper would.
func setSystemPins(t *testing.T, fp *flatpaktest.Env, patterns ...string) {
	t.Helper()
	path := filepath.Join(fp.SystemDir, "repo", "config")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	kf, err := keyfile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := kf.SetValue("core", "xa.pinned", strings.Join(patterns, ";")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, kf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReasons(t *testing.T) {
	no, yes := false, true
	rs := reasons{intelGPU: &no, modules: map[string]bool{"amdgpu": true}, desktops: []string{"GNOME"}}
	for _, c := range []struct {
		id, list string
		want     bool
	}{
		{"org.freedesktop.Platform.VAAPI.Intel", "have-intel-gpu", false},
		{"org.freedesktop.Platform.amd", "have-kernel-module-amdgpu", true},
		{"org.freedesktop.Platform.VAAPI.nvidia", "have-kernel-module-nvidia", false},
		{"org.x.Ext", "on-xdg-desktop-gnome", true},
		{"org.x.Ext", "on-xdg-desktop-kde;have-intel-gpu", false},
		{"org.freedesktop.Platform.GL.Debug.nvidia-550-1", "active-gl-driver", true}, // unknown: kept
		{"org.gtk.Gtk3theme.Adwaita", "active-gtk-theme", true},
		{"nodot", "active-gl-driver", false},
	} {
		if got := rs.match(c.id, c.list); got != c.want {
			t.Errorf("%s %s: %v", c.id, c.list, got)
		}
	}
	if !(reasons{}).match("org.x.Intel", "have-intel-gpu") || !(reasons{intelGPU: &yes}).match("org.x.Intel", "have-intel-gpu") {
		t.Error("unknown or present intel gpu")
	}
}
