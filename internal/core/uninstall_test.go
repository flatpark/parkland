package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/installs"
)

const selfMeta = `[Application]
name=org.flatpark.Parkland
runtime=org.gnome.Platform/x86_64/51

[Context]
shared=ipc;
sockets=wayland;fallback-x11;
filesystems=xdg-data/flatpak/overrides:create;

[Session Bus Policy]
org.freedesktop.impl.portal.PermissionStore=talk
`

func TestUninstallCommand(t *testing.T) {
	app := func(in installs.Installation) *installs.App {
		return &installs.App{ID: "org.example.App", Arch: "x86_64", Branch: "stable", Installation: in}
	}
	user := installs.Installation{Kind: installs.KindUser, ID: "user"}
	sys := installs.Installation{Kind: installs.KindSystemDefault, ID: "default"}
	extra := installs.Installation{Kind: installs.KindSystemExtra, ID: "steamos"}
	base := "flatpak-spawn --host flatpak uninstall -y --noninteractive "
	for _, c := range []struct {
		in   installs.Installation
		del  bool
		want string
	}{
		{user, false, base + "--user app/org.example.App/x86_64/stable"},
		{user, true, base + "--delete-data --user app/org.example.App/x86_64/stable"},
		{sys, false, base + "--system app/org.example.App/x86_64/stable"},
		{sys, true, base + "--delete-data --system app/org.example.App/x86_64/stable"},
		{extra, false, base + "--installation=steamos app/org.example.App/x86_64/stable"},
		{extra, true, base + "--delete-data --installation=steamos app/org.example.App/x86_64/stable"},
	} {
		if got := strings.Join(UninstallCommand(app(c.in), c.del), " "); got != c.want {
			t.Errorf("%s delete=%v:\n got %s\nwant %s", c.in.Name(), c.del, got, c.want)
		}
	}
}

// sandboxed is a Parkland over the fixture's installations that believes
// it runs in a sandbox with the given /.flatpak-info, and records the
// commands it would run (none is run).
func sandboxed(t *testing.T, f *fixture, info string, code int) (*Parkland, *[][]string) {
	t.Helper()
	var ran [][]string
	p := sandboxedRun(t, f, info, func(ctx context.Context, argv []string) (string, int, error) {
		ran = append(ran, argv)
		return "Uninstalling…\n", code, nil
	})
	return p, &ran
}

// sandboxedRun is sandboxed with a runner of the test's.
func sandboxedRun(t *testing.T, f *fixture, info string, run Runner) *Parkland {
	t.Helper()
	path := filepath.Join(f.fp.Root, "flatpak-info")
	if err := os.WriteFile(path, []byte(info), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, kv := range f.fp.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	return New(Options{
		Env:            installs.Env{Getenv: func(k string) string { return env[k] }, Home: f.fp.Home, InSandbox: true},
		FlatpakVersion: "1.18.6", Portals: f.store, SpawnRoot: f.spawn.Root, Languages: []string{"C"}, SelfInfo: path,
		Run: run,
	})
}

const infoWithout = "[Application]\nname=org.flatpark.Parkland\n\n[Session Bus Policy]\norg.freedesktop.impl.portal.PermissionStore=talk\n"
const infoWith = infoWithout + "org.freedesktop.Flatpak=talk\n"

func TestManagementMode(t *testing.T) {
	f := newFixture(t)
	f.fp.Install(t, flatpaktest.App{ID: SelfID, Metadata: selfMeta}, false)
	p, ran := sandboxed(t, f, infoWithout, 0)
	over := f.fp.OverridePath(SelfID, false)

	mg := p.Management()
	if mg.Active || mg.Requested || mg.Restart || !mg.InSandbox || mg.OverridePath != over {
		t.Fatalf("off: %+v", mg)
	}
	// Uninstalling without the mode is refused, nothing runs.
	if _, err := p.Uninstall(context.Background(), "user/org.example.Plain", UninstallOptions{}); !errors.Is(err, ErrNoManagement) {
		t.Errorf("no mode: %v", err)
	}

	// On: Parkland's own user override gets the talk-name, exactly as
	// `flatpak override --user --talk-name=org.freedesktop.Flatpak` writes it.
	mg, err := p.SetManagement(true, mg.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if !mg.Requested || mg.Active || !mg.Restart {
		t.Errorf("on, before restart: %+v", mg)
	}
	got, _ := os.ReadFile(over)
	want := f.fp.Override(t, false, SelfID, nil, "--talk-name=org.freedesktop.Flatpak")
	if string(got) != string(want) {
		t.Errorf("override\n%s\nflatpak writes\n%s", got, want)
	}
	perm := string(f.fp.ShowPermissions(t, false, SelfID))
	if !strings.Contains(perm, "org.freedesktop.Flatpak=talk") {
		t.Errorf("flatpak info:\n%s", perm)
	}

	// After the restart the sandbox has it.
	p2, _ := sandboxed(t, f, infoWith, 0)
	if mg := p2.Management(); !mg.Active || !mg.Requested || mg.Restart {
		t.Errorf("after restart %+v", mg)
	}

	// A stale revision is refused; off deletes the entry (no --no-talk-name),
	// keeping the rest of the file.
	f.fp.Override(t, false, SelfID, want, "--env=FOO=1")
	if _, err := p2.SetManagement(false, mg.Revision); !errors.Is(err, ErrConflict) {
		t.Errorf("stale: %v", err)
	}
	mg, err = p2.SetManagement(false, p2.Management().Revision)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(over)
	if mg.Requested || !mg.Restart || strings.Contains(string(got), "Flatpak") || !strings.Contains(string(got), "FOO=1") {
		t.Errorf("off: %+v\n%s", mg, got)
	}
	if strings.Contains(string(f.fp.ShowPermissions(t, false, SelfID)), "org.freedesktop.Flatpak") {
		t.Error("flatpak info still has the talk-name")
	}
	if len(*ran) != 0 {
		t.Errorf("ran %v", *ran)
	}
}

func TestUninstall(t *testing.T) {
	f := newFixture(t)
	f.fp.Install(t, flatpaktest.App{ID: SelfID, Metadata: selfMeta}, false)
	put(t, filepath.Join(f.fp.Home, ".var", "app"), map[string]string{"org.example.Plain/config/x": "12345"})
	p, ran := sandboxed(t, f, infoWith, 0)

	u, err := p.UninstallInfo("user/org.example.Plain")
	if err != nil {
		t.Fatal(err)
	}
	if u.Ref != "app/org.example.Plain/x86_64/stable" || u.InstallKind != "user" || !u.DataExists || u.Self ||
		!u.Management.Active || u.Command[len(u.Command)-2] != "--user" || u.CommandDeleteData[6] != "--delete-data" {
		t.Errorf("info %+v", u)
	}
	if su, _ := p.UninstallInfo("system/org.example.Sys"); su.InstallKind != "system" ||
		!reflect.DeepEqual(su.Command[6:], []string{"--system", "app/org.example.Sys/x86_64/stable"}) || su.DataExists {
		t.Errorf("system info %+v", su)
	}
	if self, _ := p.UninstallInfo("user/" + SelfID); !self.Self {
		t.Error("self not marked")
	}
	if _, err := p.Uninstall(context.Background(), "user/"+SelfID, UninstallOptions{}); !errors.Is(err, ErrSelf) {
		t.Errorf("self: %v", err)
	}

	// The injected runner records the command; the app is still installed
	// (nothing ran), so the page stays on it.
	r, err := p.Uninstall(context.Background(), "user/org.example.Plain", UninstallOptions{DeleteData: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"flatpak-spawn", "--host", "flatpak", "uninstall", "-y", "--noninteractive", "--delete-data",
		"--user", "app/org.example.Plain/x86_64/stable"}
	if !r.OK || r.Code != 0 || r.Output != "Uninstalling…\n" || len(*ran) != 1 || !reflect.DeepEqual((*ran)[0], want) ||
		r.Next != "user/org.example.Plain" {
		t.Errorf("result %+v ran %v", r, *ran)
	}
	// A failing command reports its exit code.
	pf, _ := sandboxed(t, f, infoWith, 1)
	if r, _ := pf.Uninstall(context.Background(), "system/org.example.Sys", UninstallOptions{}); r.OK || r.Code != 1 || r.Error == "" {
		t.Errorf("failure %+v", r)
	}
	if _, err := os.Stat(filepath.Join(f.fp.UserDir, "app", "org.example.Plain")); err != nil {
		t.Error("the fixture app is gone: something really uninstalled")
	}
}

func TestNextRow(t *testing.T) {
	rows := func(keys ...string) []AppRow {
		var out []AppRow
		for _, k := range keys {
			out = append(out, AppRow{Key: k})
		}
		return out
	}
	for _, c := range []struct {
		before, after []AppRow
		key, want     string
	}{
		{rows("a", "b", "c"), rows("a", "c"), "b", "c"},
		{rows("a", "b", "c"), rows("a", "b"), "c", "b"},
		{rows("a"), nil, "a", ""},
		{rows("a", "b"), rows("a", "b"), "b", "b"},
	} {
		if got := nextRow(c.before, c.after, c.key); got != c.want {
			t.Errorf("%s: %q, want %q", c.key, got, c.want)
		}
	}
}
