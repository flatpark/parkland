package core

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/flatpark/parkland/internal/diskuse"
	"github.com/flatpark/parkland/internal/flatpaktest"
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
	want := [][]string{
		{"flatpak-spawn", "--host", "rm", "-rf", "--one-file-system", "--", filepath.Join(plain, "cache")},
		{"flatpak-spawn", "--host", "rm", "-rf", "--one-file-system", "--", filepath.Join(va, "org.example.Gone")},
	}
	if !reflect.DeepEqual(*ran, want) {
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

	// Without the profile nothing runs.
	off, _, offRan := managed(t, infoWithout, ok)
	offPlain := filepath.Join(off.varApp(), "org.example.Plain")
	if _, err := off.DeleteData(context.Background(), offPlain, false); !errors.Is(err, ErrNoManagement) || len(*offRan) != 0 {
		t.Errorf("no profile: %v %v", err, *offRan)
	}
}

func TestRemoveRuntimes(t *testing.T) {
	hostList := "org.freedesktop.Platform/x86_64/26.08\n"
	p, f, ran := managed(t, infoWith, func(argv []string) (string, int) {
		if strings.Join(argv[2:4], " ") == "flatpak list" {
			return hostList, 0
		}
		return "Uninstalling…\n", 0
	})
	rts := map[string]RuntimeRow{}
	for _, r := range p.runtimes() {
		rts[r.Ref] = r
	}
	old := rts["org.example.Old/x86_64/1"]
	res, err := p.RemoveRuntimes(context.Background(), []string{old.Path})
	if err != nil || !res.OK || len(res.Results) != 1 {
		t.Fatalf("remove: %+v %v", res, err)
	}
	want := [][]string{
		{"flatpak-spawn", "--host", "flatpak", "list", "--app", "--columns=runtime"},
		{"flatpak-spawn", "--host", "flatpak", "uninstall", "-y", "--noninteractive", "--user", "runtime/org.example.Old/x86_64/1"},
	}
	if !reflect.DeepEqual(*ran, want) {
		t.Errorf("ran %v", *ran)
	}

	// In use, an extension, or not listed: refused before anything runs.
	*ran = nil
	for _, path := range []string{rts["org.freedesktop.Platform/x86_64/26.08"].Path,
		rts["org.freedesktop.Platform.GL.default/x86_64/26.08"].Path, filepath.Join(f.fp.UserDir, "runtime")} {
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

// A path Parkland cannot read is measured on the host, with the profile.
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
