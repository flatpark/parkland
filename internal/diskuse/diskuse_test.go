package diskuse

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func mk(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, rel)
		if strings.HasSuffix(rel, "/") {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// du is `du -sb` (apparent bytes, each inode once), when the host has it.
func du(t *testing.T, path string, args ...string) int64 {
	t.Helper()
	out, err := exec.Command("du", append(append([]string{"-sb"}, args...), path)...).Output()
	if err != nil {
		t.Skipf("du: %v", err)
	}
	n, err := strconv.ParseInt(strings.Fields(string(out))[0], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMeasureDedupesInodes(t *testing.T) {
	root := t.TempDir()
	mk(t, root, map[string]string{
		"config/settings.ini":   strings.Repeat("x", 1000),
		"data/big.bin":          strings.Repeat("y", 100000),
		"cache/a/b/c/deep.txt":  "deep",
		"cache/empty/":          "",
		".local/share/app.json": "{}",
		"top.txt":               "top",
	})
	// Hard links: the same 100 kB three times, in two children.
	big := filepath.Join(root, "data", "big.bin")
	if err := os.Link(big, filepath.Join(root, "data", "big-link.bin")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(big, filepath.Join(root, "cache", "big-link.bin")); err != nil {
		t.Fatal(err)
	}
	// Symbolic links are counted (their own size) and never followed.
	os.Symlink("/usr", filepath.Join(root, "usr-link"))
	os.Symlink(filepath.Join(root, "data"), filepath.Join(root, "cache", "loop"))

	res, err := Measure(context.Background(), root, Options{Split: true, Workers: 3})
	if err != nil {
		t.Fatal(err)
	}
	want := du(t, root)
	if res.Bytes != want {
		t.Errorf("bytes %d, du -sb %d", res.Bytes, want)
	}
	if res.Bytes < 100000 || res.Bytes > 200000 {
		t.Errorf("the hard-linked file counted %d bytes", res.Bytes)
	}
	var sum int64
	for _, c := range res.Children {
		sum += c.Bytes
	}
	if sum != res.Bytes {
		t.Errorf("children %d != %d (a directory itself is zero bytes)", sum, res.Bytes)
	}
	for _, name := range []string{"config", "data", "cache", ".local", "top.txt", "usr-link"} {
		if _, ok := res.Children[name]; !ok {
			t.Errorf("no child %s in %v", name, res.Children)
		}
	}
	// Whichever child's worker reaches the inode first carries the file;
	// with several workers that is either data or cache, never both.
	data, cache := res.Children["data"].Bytes, res.Children["cache"].Bytes
	if (data >= 100000) == (cache >= 100000) {
		t.Errorf("data %d, cache %d: exactly one should carry the hard-linked file", data, cache)
	}
	// Each child agrees with du on its own (no links across children there).
	if got, want := res.Children["config"].Bytes, du(t, filepath.Join(root, "config")); got != want {
		t.Errorf("config %d, du %d", got, want)
	}
	// Same answer with one worker.
	one, _ := Measure(context.Background(), root, Options{Workers: 1})
	if one.Size != res.Size {
		t.Errorf("one worker %+v, three %+v", one.Size, res.Size)
	}
}

func TestMeasureRootAndErrors(t *testing.T) {
	root := t.TempDir()
	mk(t, root, map[string]string{"d/f": "12345", "locked/secret": "s"})
	os.Symlink(filepath.Join(root, "d"), filepath.Join(root, "link"))
	l, _ := Measure(context.Background(), filepath.Join(root, "link"), Options{})
	if l.Files != 1 {
		t.Errorf("a link at the root is one inode: %+v", l)
	}
	f, _ := Measure(context.Background(), filepath.Join(root, "link"), Options{FollowRoot: true})
	if f.Files != 2 || f.Bytes < 5 {
		t.Errorf("followed root %+v", f)
	}
	if _, err := Measure(context.Background(), filepath.Join(root, "none"), Options{}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	if os.Getuid() != 0 {
		os.Chmod(filepath.Join(root, "locked"), 0)
		defer os.Chmod(filepath.Join(root, "locked"), 0o755)
		r, err := Measure(context.Background(), root, Options{})
		if err != nil || r.Unreadable != 1 {
			t.Errorf("unreadable dir: %+v %v", r, err)
		}
	}
}

func TestMeasureCancel(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 50; i++ {
		mk(t, root, map[string]string{fmt.Sprintf("d%d/e/f", i): "x"})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Measure(ctx, root, Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestRunner(t *testing.T) {
	root := t.TempDir()
	mk(t, root, map[string]string{"a/x": "hello", "b/y": "world!"})
	r := NewRunner()
	if s := r.Get(root); s.State != StateNone {
		t.Fatalf("not started: %+v", s)
	}
	r.Start(root, Options{Split: true})
	if err := r.Wait(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	s := r.Get(root)
	if s.State != StateDone || s.Bytes != du(t, root) || len(s.Children) != 2 || s.When.IsZero() {
		t.Fatalf("done: %+v", s)
	}
	// Cached for the session: a change on disk shows only after Forget.
	mk(t, root, map[string]string{"c/z": strings.Repeat("z", 5000)})
	r.Start(root, Options{Split: true})
	r.Wait(context.Background(), root)
	if r.Get(root).Bytes != s.Bytes {
		t.Error("measured again without Forget")
	}
	r.Forget(root)
	r.Start(root, Options{Split: true})
	r.Wait(context.Background(), root)
	if got := r.Get(root); got.Bytes <= s.Bytes || len(got.Children) != 3 {
		t.Errorf("after Forget: %+v", got)
	}
	r.Start(filepath.Join(root, "none"), Options{})
	r.Wait(context.Background(), filepath.Join(root, "none"))
	if e := r.Get(filepath.Join(root, "none")); e.State != StateError || e.Error == "" {
		t.Errorf("error: %+v", e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := r.Wait(ctx, root); err != nil {
		t.Error(err)
	}
}

func TestResolve(t *testing.T) {
	h := Host{Home: "/home/u", RuntimeDir: "/run/user/1000",
		UserDirs: ParseUserDirs("# comment\nXDG_DOWNLOAD_DIR=\"$HOME/下载\"\nXDG_MUSIC_DIR=\"$HOME\"\nXDG_VIDEOS_DIR=\"/media/videos\"\nXDG_BAD_DIR=\"relative\"\n", "/home/u")}
	for name, want := range map[string]Target{
		"home":                  {Path: "/home/u"},
		"~/Games":               {Path: "/home/u/Games"},
		"/mnt/data":             {Path: "/mnt/data"},
		"host":                  {Host: true},
		"host-etc":              {Host: true},
		"xdg-download":          {Path: "/home/u/下载"},
		"xdg-download/Books":    {Path: "/home/u/下载/Books"},
		"xdg-music":             {Unset: true}, // the home directory: flatpak skips it
		"xdg-documents":         {Unset: true}, // not in the file
		"xdg-videos":            {Path: "/media/videos"},
		"xdg-config/kdeglobals": {Path: "/home/u/.config/kdeglobals"},
		"xdg-data/fonts":        {Path: "/home/u/.local/share/fonts"},
		"xdg-cache":             {Path: "/home/u/.cache"},
		"xdg-run/pipewire-0":    {Path: "/run/user/1000/pipewire-0"},
		"xdg-nonsense":          {Unset: true},
	} {
		if got := h.Resolve(name); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	// Without user-dirs.dirs the English default name is a guess.
	h.UserDirs = nil
	if got := h.Resolve("xdg-pictures/Shots"); got != (Target{Path: "/home/u/Pictures/Shots", Guessed: true}) {
		t.Errorf("guess %+v", got)
	}
	h.ConfigHome = "/cfg"
	if got := h.Resolve("xdg-config/x"); got.Path != "/cfg/x" {
		t.Errorf("config home %+v", got)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "user-dirs.dirs"), []byte(`XDG_DESKTOP_DIR="$HOME/桌面"`), 0o644)
	if m := LoadUserDirs("/h", filepath.Join(dir, "none"), filepath.Join(dir, "user-dirs.dirs")); m["DESKTOP"] != "/h/桌面" {
		t.Errorf("load %v", m)
	}
	if LoadUserDirs("/h", filepath.Join(dir, "none")) != nil {
		t.Error("nothing readable is nil")
	}
	if !Readable(dir) || Readable(filepath.Join(dir, "none")) {
		t.Error("readable")
	}
}

func TestLeftovers(t *testing.T) {
	varApp := t.TempDir()
	mk(t, varApp, map[string]string{
		"org.example.Installed/config/x": "1",
		"org.example.Gone/data/y":        "2",
		"com.old.Thing/":                 "",
		".hidden/":                       "",
		"stray-file":                     "not a directory",
	})
	dirs, err := DataDirs(varApp, map[string]bool{"org.example.Installed": true, "org.example.Other": true})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range dirs {
		ids = append(ids, d.ID)
	}
	if !reflect.DeepEqual(ids, []string{"com.old.Thing", "org.example.Gone", "org.example.Installed"}) {
		t.Errorf("dirs %v", ids)
	}
	left := Leftovers(dirs)
	if len(left) != 2 || left[0].ID != "com.old.Thing" || left[1].ID != "org.example.Gone" || left[1].Modified.IsZero() {
		t.Errorf("leftovers %+v", left)
	}
	if _, err := DataDirs(filepath.Join(varApp, "none"), nil); err == nil {
		t.Error("missing ~/.var/app")
	}
}

func TestRuntimes(t *testing.T) {
	inst := t.TempDir()
	add := func(id, arch, branch, meta string) {
		d := filepath.Join(inst, "runtime", id, arch, branch, "abc123")
		mk(t, d, map[string]string{"deploy": "x", "metadata": meta, "files/lib/x.so": "lib"})
		os.Symlink("abc123", filepath.Join(inst, "runtime", id, arch, branch, "active"))
	}
	add("org.example.Platform", "x86_64", "26.08", "[Runtime]\nname=org.example.Platform\n")
	add("org.example.Platform.GL.default", "x86_64", "26.08", "[Runtime]\nname=org.example.Platform.GL.default\n\n[ExtensionOf]\nref=runtime/org.example.Platform/x86_64/26.08\n")
	mk(t, filepath.Join(inst, "runtime", "org.example.Broken", "x86_64", "1"), map[string]string{"active/metadata": ""})
	rs := Runtimes(inst)
	if len(rs) != 2 || rs[0].Ref() != "org.example.Platform/x86_64/26.08" || rs[0].ExtensionOf != "" ||
		rs[1].ExtensionOf != "runtime/org.example.Platform/x86_64/26.08" || !strings.HasSuffix(rs[0].Dir, "abc123") {
		t.Errorf("runtimes %+v", rs)
	}
	if Runtimes(filepath.Join(inst, "none")) != nil {
		t.Error("no runtime dir")
	}
}

// TestHostVarApp compares a few of this machine's app data directories
// with du -sb (both only read). A running app may write in between, so a
// mismatch is retried once.
func TestHostVarApp(t *testing.T) {
	if testing.Short() || os.Getenv("FPM_SKIP_HOST") != "" {
		t.Skip("host check skipped")
	}
	home, _ := os.UserHomeDir()
	dirs, err := DataDirs(filepath.Join(home, ".var", "app"), nil)
	if err != nil {
		t.Skip(err)
	}
	n := 0
	for _, d := range dirs {
		if n == 4 {
			break
		}
		var got Result
		var want int64
		for try := 0; try < 2; try++ {
			got, err = Measure(context.Background(), d.Path, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if want = du(t, d.Path); got.Bytes == want {
				break
			}
		}
		if got.Bytes != want {
			t.Errorf("%s: %d, du -sb %d", d.ID, got.Bytes, want)
		}
		t.Logf("%s: %d bytes (du -sb %d), %d inodes", d.ID, got.Bytes, want, got.Files)
		n++
	}
}

func TestMountsUnderAndExclude(t *testing.T) {
	root := t.TempDir()
	mi := filepath.Join(root, "mountinfo")
	dir := filepath.Join(root, "app")
	os.WriteFile(mi, []byte("1 0 0:1 / / rw - x x rw\n"+
		"2 1 0:1 / "+dir+" rw - x x rw\n"+
		"3 2 0:1 / "+dir+"/data/flatpak rw - x x rw\n"+
		"4 2 0:1 / "+dir+"/a\\040b rw - x x rw\n"+
		"5 1 0:1 / "+dir+"x rw - x x rw\n"+
		"6 2 0:1 / "+dir+"/data/flatpak rw - x x rw\n"), 0o644)
	got := MountsUnder(mi, dir)
	want := []string{filepath.Join(dir, "data/flatpak"), filepath.Join(dir, "a b")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mounts %q, want %q", got, want)
	}
	if MountsUnder(filepath.Join(root, "none"), dir) != nil {
		t.Error("missing mountinfo")
	}
	for rel, n := range map[string]int{"keep/f": 10, "data/flatpak/big": 1000, "a b/c": 100} {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, make([]byte, n), 0o644)
	}
	r, err := Measure(context.Background(), dir, Options{Split: true, Exclude: got})
	if err != nil || r.Bytes != 10 || r.Children["data"].Bytes != 0 || r.Children["a b"] != (Size{}) {
		t.Errorf("measured %+v %v", r, err)
	}
}

func TestReadableSkipsSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	mk(t, dir, map[string]string{"regular": "contents"})
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() { done <- Readable(fifo) }()
	select {
	case readable := <-done:
		if readable {
			t.Error("pipe reported as readable")
		}
	case <-time.After(time.Second):
		t.Fatal("readability probe blocked on a pipe")
	}
	if !Readable(dir) || !Readable(filepath.Join(dir, "regular")) {
		t.Error("readable directory or regular file was rejected")
	}
}

func TestWalkSkipsReplacedDirectory(t *testing.T) {
	rootPath, outside := t.TempDir(), t.TempDir()
	mk(t, rootPath, map[string]string{"parent/child/local": "local"})
	mk(t, outside, map[string]string{"child/external": "external"})
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	parent, err := root.Stat("parent")
	if err != nil {
		t.Fatal(err)
	}
	child, err := root.Stat("parent/child")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Rename("parent", "moved"); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink(outside, "parent"); err != nil {
		t.Fatal(err)
	}
	w := &walker{ctx: context.Background(), root: root, path: rootPath}
	w.dir("parent", "", parent)
	w.dir("parent/child", "", child)
	if got := w.total(); got.Unreadable != 2 || got.Files != 0 {
		t.Errorf("scan after a directory was replaced: %+v", got)
	}
}
