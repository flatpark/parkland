package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flatpark/parkland/internal/diskuse"
	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/installs"
)

// managed is a sandboxed Parkland over the disk fixture whose host
// commands answer with reply (nothing runs); it records them.
func managed(t *testing.T, info string, reply func(argv []string) (string, int)) (*Parkland, *fixture, *[][]string) {
	t.Helper()
	f := diskFixture(t)
	f.fp.Install(t, flatpaktest.App{ID: SelfID, Metadata: selfMeta}, false)
	p, _ := sandboxed(t, f, info, 0)
	var ran [][]string
	p.run = func(ctx context.Context, argv []string) (string, int, error) {
		ran = append(ran, argv)
		out, code := reply(argv)
		return out, code, nil
	}
	return p, f, &ran
}

func ok(argv []string) (string, int) { return "", 0 }

func TestDeleteData(t *testing.T) {
	p, f, ran := managed(t, infoWith, ok)
	va := filepath.Join(f.fp.Home, ".var", "app")
	plain := filepath.Join(va, "org.example.Plain")

	r, err := p.DeleteData(context.Background(), plain, true)
	if err != nil || !r.OK {
		t.Fatalf("cache: %+v %v", r, err)
	}
	r, err = p.DeleteData(context.Background(), filepath.Join(va, "org.example.Gone"), false)
	if err != nil || !r.OK {
		t.Fatalf("leftover: %+v %v", r, err)
	}
	if len(*ran) != 2 || !slices.Equal((*ran)[0][:3], []string{"flatpak-spawn", "--host", "sh"}) ||
		!slices.Equal((*ran)[0][5:], []string{"sh", va, filepath.Base(plain), "cache"}) ||
		!slices.Equal((*ran)[1], []string{"flatpak-spawn", "--host", "rm", "-rf", "--one-file-system", "--", filepath.Join(va, "org.example.Gone")}) {
		t.Errorf("ran %v", *ran)
	}

	// No cache directory: nothing to run.
	*ran = nil
	if r, err := p.DeleteData(context.Background(), filepath.Join(va, "com.example.LongGone"), true); err != nil || !r.OK || len(*ran) != 0 {
		t.Errorf("no cache: %+v %v %v", r, err, *ran)
	}

	// Only a directory directly in ~/.var/app, never Parkland's own.
	put(t, va, map[string]string{SelfID + "/config/x": "x"})
	for _, bad := range []string{va, "/etc", filepath.Join(plain, "config"), filepath.Join(va, "..", ".."),
		filepath.Join(va, "org.example.Missing"), filepath.Join(va, SelfID)} {
		if _, err := p.DeleteData(context.Background(), bad, false); err == nil {
			t.Errorf("deleted %s", bad)
		}
	}
	if len(*ran) != 0 {
		t.Errorf("ran %v", *ran)
	}

	// Without the mode nothing runs.
	off, _, offRan := managed(t, infoWithout, ok)
	offPlain := filepath.Join(off.varApp(), "org.example.Plain")
	if _, err := off.DeleteData(context.Background(), offPlain, false); !errors.Is(err, ErrNoManagement) || len(*offRan) != 0 {
		t.Errorf("no mode: %v %v", err, *offRan)
	}
}

func TestRemoveRuntimes(t *testing.T) {
	hostList, hostPins := "org.freedesktop.Platform/x86_64/26.08\n", ""
	p, f, ran := managed(t, infoWith, func(argv []string) (string, int) {
		switch strings.Join(argv[2:4], " ") {
		case "flatpak list":
			return hostList, 0
		case "flatpak pin":
			return hostPins, 0
		}
		return "Uninstalling…\n", 0
	})
	rts := map[string]RuntimeRow{}
	for _, r := range p.runtimes() {
		rts[r.Ref] = r
	}
	old, lonely := rts["org.example.Old/x86_64/1"], rts["org.example.Lonely/x86_64/1"]
	// An unused extension goes too.
	res, err := p.RemoveRuntimes(context.Background(), []string{old.Path, lonely.Path})
	if err != nil || !res.OK || len(res.Results) != 1 {
		t.Fatalf("remove: %+v %v", res, err)
	}
	want := [][]string{
		{"flatpak-spawn", "--host", "flatpak", "list", "--app", "--columns=runtime"},
		{"flatpak-spawn", "--host", "flatpak", "pin", "--user"},
		{"flatpak-spawn", "--host", "flatpak", "uninstall", "-y", "--noninteractive", "--user",
			"runtime/org.example.Old/x86_64/1", "runtime/org.example.Lonely/x86_64/1"},
	}
	if !reflect.DeepEqual(*ran, want) {
		t.Errorf("ran %v", *ran)
	}

	// In use (an app's runtime, an extension a platform points at, the
	// platform's sdk), or not listed: refused before anything runs.
	*ran = nil
	for _, path := range []string{rts["org.freedesktop.Platform/x86_64/26.08"].Path,
		rts["org.freedesktop.Platform.GL.default/x86_64/26.08"].Path, rts["org.freedesktop.Sdk/x86_64/26.08"].Path,
		filepath.Join(f.fp.UserDir, "runtime")} {
		if _, err := p.RemoveRuntimes(context.Background(), []string{old.Path, path}); err == nil {
			t.Errorf("removed %s", path)
		}
	}
	if len(*ran) != 0 {
		t.Errorf("ran %v", *ran)
	}

	// An app the host lists (in an installation Parkland cannot see) runs
	// on it: refused after asking.
	hostList = "org.example.Old/x86_64/1\n"
	if _, err := p.RemoveRuntimes(context.Background(), []string{old.Path}); !errors.Is(err, ErrInUse) || len(*ran) != 1 {
		t.Errorf("host in use: %v %v", err, *ran)
	}
	// The host's flatpak has pinned it since Parkland listed it.
	*ran, hostList, hostPins = nil, "", "  org.example.*\n"
	if _, err := p.RemoveRuntimes(context.Background(), []string{old.Path}); !errors.Is(err, ErrPinned) || len(*ran) != 2 {
		t.Errorf("host pinned: %v %v", err, *ran)
	}
}

func TestPinRuntime(t *testing.T) {
	hostPins := ""
	p, _, ran := managed(t, infoWith, func(argv []string) (string, int) {
		if strings.Join(argv[2:4], " ") == "flatpak pin" && len(argv) == 5 {
			return hostPins, 0
		}
		return "", 0
	})
	rts := map[string]RuntimeRow{}
	for _, r := range p.runtimes() {
		rts[r.Ref] = r
	}
	old := rts["org.example.Old/x86_64/1"]
	if r, err := p.PinRuntime(context.Background(), old.Path, true); err != nil || !r.OK {
		t.Fatalf("pin: %+v %v", r, err)
	}
	// Unpinning removes every pattern that matches it.
	hostPins = "  org.example.*\n  runtime/org.freedesktop.Platform/x86_64/26.08\n  runtime/org.example.Old/x86_64/1\n"
	if r, err := p.PinRuntime(context.Background(), old.Path, false); err != nil || !r.OK {
		t.Fatalf("unpin: %+v %v", r, err)
	}
	// Not pinned: nothing to remove.
	hostPins = ""
	if r, err := p.PinRuntime(context.Background(), old.Path, false); err != nil || !r.OK {
		t.Fatalf("unpin again: %+v %v", r, err)
	}
	want := [][]string{
		{"flatpak-spawn", "--host", "flatpak", "pin", "--user", "runtime/org.example.Old/x86_64/1"},
		{"flatpak-spawn", "--host", "flatpak", "pin", "--user"},
		{"flatpak-spawn", "--host", "flatpak", "pin", "--user", "--remove", "org.example.*", "runtime/org.example.Old/x86_64/1"},
		{"flatpak-spawn", "--host", "flatpak", "pin", "--user"},
	}
	if !reflect.DeepEqual(*ran, want) {
		t.Errorf("ran %v", *ran)
	}
	if _, err := p.PinRuntime(context.Background(), "/etc", true); !errors.Is(err, ErrNotListed) {
		t.Errorf("not listed: %v", err)
	}
	off, _, offRan := managed(t, infoWithout, ok)
	if _, err := off.PinRuntime(context.Background(), old.Path, true); !errors.Is(err, ErrNoManagement) || len(*offRan) != 0 {
		t.Errorf("no mode: %v %v", err, *offRan)
	}
}

// TestPinsRead: the pins come from repo/config when Parkland can read
// it (written here by the real flatpak), else from the host's flatpak in
// management mode; without either, nothing is called unused.
func TestPinsRead(t *testing.T) {
	flatpaktest.Skip(t)
	p, f, ran := managed(t, infoWith, func(argv []string) (string, int) {
		return "  runtime/org.example.Old/x86_64/1\n", 0
	})
	f.fp.MustRun(t, "pin", "--user", "org.example.Old")
	f.fp.MustRun(t, "pin", "--user", "runtime/org.freedesktop.Platform/x86_64/26.08")
	rows := func(p *Parkland) map[string]RuntimeRow {
		m := map[string]RuntimeRow{}
		for _, r := range p.runtimes() {
			m[r.Ref] = r
		}
		return m
	}
	rts := rows(p)
	if old := rts["org.example.Old/x86_64/1"]; old.Unused || old.Unverified || strings.Join(old.Pins, " ") != "org.example.Old" ||
		!reflect.DeepEqual(old.Needed, []Need{{Via: "pin"}}) {
		t.Errorf("pinned %+v", old)
	}
	if pl := rts["org.freedesktop.Platform/x86_64/26.08"]; len(pl.Pins) != 1 || pl.Needed[0].Via != "pin" {
		t.Errorf("pinned platform %+v", pl)
	}
	// Lonely says it extends the pinned Old, but nothing points at it:
	// still unused ([ExtensionOf] is not a reason to keep it).
	if l := rts["org.example.Lonely/x86_64/1"]; !l.Unused {
		t.Errorf("lonely %+v", l)
	}
	if len(*ran) != 0 {
		t.Errorf("ran %v", *ran)
	}

	// repo/config unreadable (as in the sandbox): the host is asked, once.
	cfg := filepath.Join(f.fp.UserDir, "repo", "config")
	if err := os.Chmod(cfg, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(cfg, 0o644) })
	if _, err := os.ReadFile(cfg); err == nil {
		t.Skip("repo/config still readable (root?)")
	}
	p.forgetPins()
	rts = rows(p)
	rows(p)
	if old := rts["org.example.Old/x86_64/1"]; old.Unused || strings.Join(old.Pins, " ") != "runtime/org.example.Old/x86_64/1" {
		t.Errorf("host pins %+v", old)
	}
	if !reflect.DeepEqual(*ran, [][]string{{"flatpak-spawn", "--host", "flatpak", "pin", "--user"}}) {
		t.Errorf("ran %v", *ran)
	}
	// Without the mode: unknown, so unverified and never unused.
	off, _, offRan := managed(t, infoWithout, ok)
	offCfg := filepath.Join(off.insts[0].Path, "repo", "config")
	for _, in := range off.insts {
		if in.IsUser() {
			offCfg = filepath.Join(in.Path, "repo", "config")
		}
	}
	if err := os.Chmod(offCfg, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(offCfg, 0o644) })
	if old := rows(off)["org.example.Old/x86_64/1"]; old.Unused || !old.Unverified || !old.PinsUnknown || len(*offRan) != 0 {
		t.Errorf("unknown pins %+v %v", old, *offRan)
	}
}

func TestHostDu(t *testing.T) {
	path := "/home/u/Secret"
	p, _, ran := managed(t, infoWith, func(argv []string) (string, int) {
		switch argv[4] {
		case "-b":
			return "du: cannot read directory '/home/u/Secret/locked': Permission denied\n12345\t" + path + "\n", 1
		case "-B1":
			return "16384\t" + path + "\n", 0
		}
		return "7\t" + path + "\n", 0
	})
	res, err := p.hostDu(context.Background(), path, diskuse.Options{FollowRoot: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Bytes != 12345 || res.Allocated != 16384 || res.Files != 7 || res.Unreadable != 1 {
		t.Errorf("result %+v", res)
	}
	if got := strings.Join((*ran)[0], " "); got != "flatpak-spawn --host du -s -b -D -- "+path {
		t.Errorf("command %s", got)
	}
	if _, err := p.hostDu(context.Background(), "/elsewhere", diskuse.Options{}); err == nil {
		t.Error("no total, no error")
	}
}

// A path Parkland cannot read is measured on the host, with the mode.
func TestDiskMeasureOnHost(t *testing.T) {
	p, _, _ := managed(t, infoWith, func(argv []string) (string, int) {
		return "4096\t" + argv[len(argv)-1] + "\n", 0
	})
	key := "user/org.example.Plain"
	d, err := p.AppDisk(key, false)
	if err != nil {
		t.Fatal(err)
	}
	var target string
	for _, r := range d.Access {
		if r.Path != "" && !r.Host && !r.Readable {
			target = r.Path
		}
	}
	if target == "" {
		t.Skip("the fixture app reaches no unreadable path")
	}
	if _, err := p.DiskMeasure(key, target); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := p.disk.Wait(ctx, target); err != nil {
		t.Fatal(err)
	}
	if s := p.disk.Get(target); s.State != diskuse.StateDone || s.Bytes != 4096 {
		t.Errorf("status %+v", s)
	}
}

func TestCleanupStaysInApp(t *testing.T) {
	p := &Parkland{env: installs.Env{Home: t.TempDir()}}
	app := filepath.Join(p.varApp(), miseID)
	put(t, app, map[string]string{"data/mise/tool": "local", "config/mise/config.toml": "local"})
	outside := t.TempDir()
	put(t, outside, map[string]string{"mise/keep": "external", "cache/keep": "external"})
	run := func(id, kind string) HostResult {
		t.Helper()
		return p.runHost(context.Background(), p.removeAppChildrenCommand(id, kind))
	}
	if err := os.Symlink(outside, filepath.Join(p.varApp(), "org.example.Alias")); err != nil {
		t.Fatal(err)
	}
	if r := run("org.example.Alias", "cache"); r.OK {
		t.Error("cache cleanup accepted a redirected app directory")
	}
	cache := filepath.Join(app, "cache")
	if err := os.Symlink(filepath.Join(outside, "cache"), cache); err != nil {
		t.Fatal(err)
	}
	if r := run(miseID, "cache"); !r.OK {
		t.Fatalf("cache link cleanup: %+v", r)
	}
	if _, err := os.Lstat(cache); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("cache link should be gone: %v", err)
	}
	if err := os.Rename(filepath.Join(app, "data"), filepath.Join(app, "old-data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(app, "data")); err != nil {
		t.Fatal(err)
	}
	if r := run(miseID, "mise"); r.OK {
		t.Error("mise cleanup accepted a redirected data directory")
	}
	for _, name := range []string{"mise/keep", "cache/keep"} {
		if _, err := os.Stat(filepath.Join(outside, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(app, "data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("old-data", filepath.Join(app, "data")); err != nil {
		t.Fatal(err)
	}
	if r := run(miseID, "mise"); !r.OK {
		t.Fatalf("app-local cleanup: %+v", r)
	}
	for _, name := range []string{"old-data/mise", "config/mise"} {
		if _, err := os.Stat(filepath.Join(app, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s should be gone: %v", name, err)
		}
	}
}
