package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/flatpark/parkland/internal/diskuse"
)

func put(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// fakeRuntime deploys a runtime directory the way flatpak lays it out
// (enough for listing and measuring).
func fakeRuntime(t *testing.T, inst, ref, extensionOf string) {
	t.Helper()
	meta := "[Runtime]\nname=" + strings.Split(ref, "/")[0] + "\n"
	if extensionOf != "" {
		meta += "\n[ExtensionOf]\nref=" + extensionOf + "\n"
	}
	fakeRuntimeMeta(t, inst, ref, meta)
}

// fakePlatform deploys a platform runtime with what its real metadata
// says about other runtimes: its sdk and the GL extension point.
func fakePlatform(t *testing.T, inst, ref string) {
	t.Helper()
	id, rest, _ := strings.Cut(ref, "/")
	sdk := strings.TrimSuffix(id, ".Platform") + ".Sdk/" + rest
	fakeRuntimeMeta(t, inst, ref, "[Runtime]\nname="+id+"\nruntime="+ref+"\nsdk="+sdk+"\n\n"+
		"[Extension org.freedesktop.Platform.GL]\nversions=26.08;26.08-extra;1.4\nversion=1.4\nsubdirectories=true\nno-autodownload=true\n")
}

func fakeRuntimeMeta(t *testing.T, inst, ref, meta string) {
	t.Helper()
	parts := strings.Split(ref, "/")
	dir := filepath.Join(inst, "runtime", parts[0], parts[1], parts[2])
	put(t, filepath.Join(dir, "0123abcd"), map[string]string{"deploy": "d", "metadata": meta,
		"files/lib/libx.so": strings.Repeat("L", 20000)})
	if err := os.Symlink("0123abcd", filepath.Join(dir, "active")); err != nil {
		t.Fatal(err)
	}
}

func diskFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	va := filepath.Join(f.fp.Home, ".var", "app")
	put(t, va, map[string]string{
		"org.example.Plain/config/plain.ini":   strings.Repeat("p", 3000),
		"org.example.Plain/cache/blob":         strings.Repeat("c", 50000),
		"org.example.Plain/.local/state/x":     "x",
		"org.example.Gone/data/left.db":        strings.Repeat("g", 7000),
		"com.example.LongGone/config/settings": "s",
	})
	put(t, f.fp.Home, map[string]string{"Games/save.dat": strings.Repeat("s", 1234)})
	fakePlatform(t, f.fp.UserDir, "org.freedesktop.Platform/x86_64/26.08")
	fakeRuntime(t, f.fp.UserDir, "org.freedesktop.Platform.GL.default/x86_64/26.08", "runtime/org.freedesktop.Platform/x86_64/26.08")
	fakeRuntime(t, f.fp.UserDir, "org.freedesktop.Sdk/x86_64/26.08", "")
	fakeRuntime(t, f.fp.UserDir, "org.example.Old/x86_64/1", "")
	// An extension no metadata points at: unused, as flatpak counts it.
	fakeRuntime(t, f.fp.UserDir, "org.example.Lonely/x86_64/1", "runtime/org.example.Old/x86_64/1")
	return f
}

func waitFor(t *testing.T, f *fixture, key string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := f.p.waitDisk(ctx, key); err != nil {
		t.Fatal(err)
	}
}

func TestAppDisk(t *testing.T) {
	f := diskFixture(t)
	key := "user/org.example.Plain"
	d, err := f.p.AppDisk(key, false)
	if err != nil {
		t.Fatal(err)
	}
	if d.Deploy.State != "" || d.Running {
		t.Errorf("nothing measured before asking: %+v", d.Deploy)
	}
	if _, err := f.p.AppDisk(key, true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, f, key)
	d, _ = f.p.AppDisk(key, false)

	data := filepath.Join(f.fp.Home, ".var", "app", "org.example.Plain")
	want, _ := diskuse.Measure(context.Background(), data, diskuse.Options{})
	if !d.DataExists || d.Data.State != "done" || d.Data.Size != want.Size || d.Data.When == "" {
		t.Errorf("data %+v, want %+v", d.Data, want.Size)
	}
	if len(d.Data.Children) != 3 || d.Data.Children[0].Name != "cache" || d.Data.Children[0].Size.Bytes != 50000 {
		t.Errorf("children %+v", d.Data.Children)
	}
	dep, _ := diskuse.Measure(context.Background(), d.Deploy.Path, diskuse.Options{})
	if d.Deploy.State != "done" || d.Deploy.Size != dep.Size || dep.Bytes == 0 {
		t.Errorf("deploy %+v, want %+v", d.Deploy, dep.Size)
	}
	// Three apps run on the runtime (the system one finds it in the user
	// installation): shared with two others.
	if r := d.Runtime; r == nil || r.Missing || r.SharedWith != 2 || r.State != "done" || r.Size.Bytes < 20000 ||
		r.Installation != "user" {
		t.Errorf("runtime %+v", d.Runtime)
	}

	// filesystems=xdg-download;~/Games:ro — no user-dirs.dirs in the
	// fixture's home, so Downloads is a guess; ~/Games is readable and
	// measured without asking.
	if len(d.Access) != 2 || !d.UserDirsGuessed {
		t.Fatalf("access %+v", d.Access)
	}
	byName := map[string]AccessRow{}
	for _, r := range d.Access {
		byName[r.Name] = r
	}
	dl, games := byName["xdg-download"], byName["~/Games"]
	if dl.Path != filepath.Join(f.fp.Home, "Downloads") || !dl.Guessed || dl.Readable || dl.Mode != "rw" || dl.Measure != nil ||
		dl.Prov.Origin != "manifest" {
		t.Errorf("xdg-download %+v", dl)
	}
	if games.Display != "~/Games:ro" || games.Mode != "ro" || !games.Readable || !games.Auto || games.Measure == nil ||
		games.Measure.Size.Bytes != 1234 {
		t.Errorf("~/Games %+v %+v", games, games.Measure)
	}

	// A user-dirs.dirs makes it certain; home is never measured by itself.
	put(t, f.fp.Home, map[string]string{".config/user-dirs.dirs": `XDG_DOWNLOAD_DIR="$HOME/下载"` + "\n"})
	f.fp.Override(t, false, "org.example.Plain", nil, "--filesystem=home", "--filesystem=host-etc")
	d, _ = f.p.AppDisk(key, true)
	byName = map[string]AccessRow{}
	for _, r := range d.Access {
		byName[r.Name] = r
	}
	if r := byName["xdg-download"]; r.Path != filepath.Join(f.fp.Home, "下载") || r.Guessed || d.UserDirsGuessed {
		t.Errorf("user-dirs %+v", r)
	}
	if r := byName["home"]; !r.Readable || r.Auto || r.Measure != nil || r.Prov.Origin != "user-added" {
		t.Errorf("home %+v", r)
	}
	if r := byName["host-etc"]; !r.Host || r.Path != "" || r.Readable {
		t.Errorf("host-etc %+v", r)
	}
	// Measured on request; only what the page lists.
	d, err = f.p.DiskMeasure(key, f.fp.Home)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, f, key)
	d, _ = f.p.AppDisk(key, false)
	for _, r := range d.Access {
		if r.Name == "home" && (r.Measure == nil || r.Measure.State != "done" || r.Measure.Size.Bytes < 60000) {
			t.Errorf("home measured %+v", r.Measure)
		}
	}
	if _, err := f.p.DiskMeasure(key, "/etc"); !errors.Is(err, ErrNotListed) {
		t.Errorf("/etc: %v", err)
	}

	// Refresh measures again: a new file shows.
	put(t, data, map[string]string{"data/new": strings.Repeat("n", 9000)})
	if err := f.p.DiskRefresh(key); err != nil {
		t.Fatal(err)
	}
	waitFor(t, f, key)
	if d2, _ := f.p.AppDisk(key, false); d2.Data.Size.Bytes != want.Bytes+9000 {
		t.Errorf("after refresh %d, want %d", d2.Data.Size.Bytes, want.Bytes+9000)
	}

	// An app that never ran has no data directory.
	if d, _ := f.p.AppDisk("user/org.example.Switched", true); d.DataExists {
		t.Error("Switched has no data")
	}

	dump, err := f.p.MakeDumpWith(key, DumpOptions{Disk: true})
	if err != nil || dump.DiskError != "" {
		t.Fatal(err, dump.DiskError)
	}
	if ad, ok := dump.Disk.(*AppDisk); !ok || ad.Running || ad.Data.State != "done" {
		t.Errorf("dump disk %+v", dump.Disk)
	}
}

func TestGlobalDisk(t *testing.T) {
	f := diskFixture(t)
	g := f.p.GlobalDiskPage(true)
	waitFor(t, f, GlobalKey)
	g = f.p.GlobalDiskPage(false)
	if g.VarAppErr != "" || g.VarApp.State != "done" {
		t.Fatalf("var app %+v %s", g.VarApp, g.VarAppErr)
	}
	va := filepath.Join(f.fp.Home, ".var", "app")
	want, _ := diskuse.Measure(context.Background(), va, diskuse.Options{})
	if g.VarApp.Size != want.Size {
		t.Errorf("~/.var/app %+v, want %+v", g.VarApp.Size, want.Size)
	}
	var ids []string
	var sum int64
	for _, a := range g.Apps {
		ids = append(ids, a.ID)
		sum += a.Size.Bytes
		if !a.Sized {
			t.Errorf("%s not sized", a.ID)
		}
	}
	if strings.Join(ids, " ") != "org.example.Plain org.example.Gone com.example.LongGone" || sum != want.Bytes {
		t.Errorf("apps %v (sum %d of %d)", ids, sum, want.Bytes)
	}
	if g.Apps[0].Key != "user/org.example.Plain" || g.Apps[0].Name != "普通应用" || !g.Apps[0].Installed {
		t.Errorf("installed row %+v", g.Apps[0])
	}
	// Left behind: neither installation has these ids.
	if len(g.Leftovers) != 2 || g.Leftovers[0].ID != "com.example.LongGone" || g.Leftovers[1].ID != "org.example.Gone" ||
		g.Leftovers[1].Size.Bytes != 7000 || g.Leftovers[1].Modified == "" || g.Leftovers[1].Key != "" {
		t.Errorf("leftovers %+v", g.Leftovers)
	}
	rts := map[string]RuntimeRow{}
	for _, r := range g.Runtimes {
		rts[r.Ref] = r
	}
	if p := rts["org.freedesktop.Platform/x86_64/26.08"]; p.Unused || strings.Join(p.UsedBy, " ") != "org.example.Plain org.example.Switched org.example.Sys" ||
		p.State != "done" || p.Size.Bytes < 20000 {
		t.Errorf("platform %+v", p)
	}
	if gl := rts["org.freedesktop.Platform.GL.default/x86_64/26.08"]; gl.Unused || gl.ExtensionOf == "" ||
		!reflect.DeepEqual(gl.Needed, []Need{{Ref: "runtime/org.freedesktop.Platform/x86_64/26.08", Via: "extension", Installation: "user"}}) {
		t.Errorf("extension %+v", gl)
	}
	// The platform's sdk= keeps the SDK.
	if sdk := rts["org.freedesktop.Sdk/x86_64/26.08"]; sdk.Unused || len(sdk.UsedBy) != 0 ||
		!reflect.DeepEqual(sdk.Needed, []Need{{Ref: "runtime/org.freedesktop.Platform/x86_64/26.08", Via: "sdk", Installation: "user"}}) {
		t.Errorf("sdk %+v", sdk)
	}
	if old := rts["org.example.Old/x86_64/1"]; !old.Unused || old.PinsUnknown || len(old.Needed) != 0 {
		t.Errorf("unused %+v", old)
	}
	if l := rts["org.example.Lonely/x86_64/1"]; !l.Unused {
		t.Errorf("lonely extension %+v", l)
	}

	// Opening: only a directory of ~/.var/app.
	if p, err := f.p.OpenablePath(filepath.Join(va, "org.example.Gone")); err != nil || p != filepath.Join(va, "org.example.Gone") {
		t.Errorf("open leftover: %q %v", p, err)
	}
	for _, bad := range []string{va, "/etc", filepath.Join(va, "org.example.Gone", "data"), filepath.Join(va, "..", "..")} {
		if _, err := f.p.OpenablePath(bad); err == nil {
			t.Errorf("opened %s", bad)
		}
	}
	dump, err := f.p.MakeDumpWith(GlobalKey, DumpOptions{Disk: true})
	if err != nil {
		t.Fatal(err)
	}
	if gd, ok := dump.Disk.(*GlobalDisk); !ok || len(gd.Leftovers) != 2 {
		t.Errorf("dump %+v", dump.Disk)
	}
}

// The user overrides of apps no visible installation has are listed and
// can be deleted; installed apps' and the global override are not.
func TestStaleOverrides(t *testing.T) {
	f := diskFixture(t)
	gone := f.fp.OverridePath("org.example.Gone", false)
	put(t, filepath.Dir(gone), map[string]string{
		"org.example.Gone":  "[Context]\nshared=network;\n",
		"org.example.Plain": "[Context]\nshared=!network;\n",
		"global":            "[Context]\nsockets=!x11;\n",
	})
	g := f.p.GlobalDiskPage(false)
	if len(g.StaleOverrides) != 1 || g.StaleOverrides[0].ID != "org.example.Gone" || g.StaleOverrides[0].Path != gone ||
		!strings.Contains(g.StaleOverrides[0].Content, "network") || g.StaleOverrides[0].Modified == "" {
		t.Fatalf("stale %+v", g.StaleOverrides)
	}
	for _, bad := range []string{f.fp.OverridePath("org.example.Plain", false), f.fp.OverridePath("", false), "/etc/passwd"} {
		if err := f.p.DeleteStaleOverrides([]string{gone, bad}); !errors.Is(err, ErrNotListed) {
			t.Errorf("deleted %s: %v", bad, err)
		}
	}
	if _, err := os.Stat(gone); err != nil {
		t.Fatal("a refused call deleted something:", err)
	}
	if err := f.p.DeleteStaleOverrides([]string{gone}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	if _, err := os.Stat(f.fp.OverridePath("org.example.Plain", false)); err != nil {
		t.Errorf("installed app's override: %v", err)
	}
	if g := f.p.GlobalDiskPage(false); len(g.StaleOverrides) != 0 {
		t.Errorf("after delete %+v", g.StaleOverrides)
	}
}

// In the sandbox, the host directories flatpak mounts inside Parkland's
// own ~/.var/app/<id> for its permissions (xdg-data/flatpak, …) are not
// its data: ~/.var/app counts only what is there on the host.
func TestGlobalDiskSkipsOwnMounts(t *testing.T) {
	f := diskFixture(t)
	va := filepath.Join(f.fp.Home, ".var", "app")
	self := filepath.Join(va, SelfID)
	put(t, self, map[string]string{
		"config/parkland.ini":       strings.Repeat("o", 100),
		"data/flatpak/repo/objects": strings.Repeat("F", 90000), // the user installation, mounted
		"config/flatpark gate/a":    strings.Repeat("S", 5000),  // xdg-config/…, mounted
	})
	mi := filepath.Join(f.fp.Root, "mountinfo")
	if err := os.WriteFile(mi, []byte(
		"1 0 0:1 / / rw - btrfs /dev/x rw\n"+
			"2 1 0:1 /@home"+va+" "+va+" ro - btrfs /dev/x rw\n"+
			"3 2 0:1 /@home"+self+" "+self+" rw - btrfs /dev/x rw\n"+
			"4 3 0:1 /@home/u/.local/share/flatpak "+self+"/data/flatpak rw - btrfs /dev/x rw\n"+
			"5 3 0:1 /@home/u/.config/flatpark\\040gate "+self+"/config/flatpark\\040gate rw - btrfs /dev/x rw\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := mountinfo
	mountinfo = mi
	t.Cleanup(func() { mountinfo = old })
	p, _ := sandboxed(t, f, infoWithout, 0)
	f.p = p
	p.GlobalDiskPage(true)
	waitFor(t, f, GlobalKey)
	g := p.GlobalDiskPage(false)
	all, _ := diskuse.Measure(context.Background(), va, diskuse.Options{})
	if want := all.Bytes - 90000 - 5000; g.VarApp.Size.Bytes != want {
		t.Errorf("~/.var/app %d bytes, want %d (mounts left out)", g.VarApp.Size.Bytes, want)
	}
	for _, a := range g.Apps {
		if a.ID == SelfID && a.Size.Bytes != 100 {
			t.Errorf("own data %d bytes, want 100", a.Size.Bytes)
		}
	}
}
