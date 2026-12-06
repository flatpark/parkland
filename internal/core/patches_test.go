package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flatpark/rpak/patches"
)

// writePatches writes rpak's patches file of the user installation.
func (f *fixture) writePatches(t *testing.T, data string) {
	t.Helper()
	path := patches.Path(f.fp.UserDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func rowByKey(t *testing.T, rows []AppRow, key string) AppRow {
	t.Helper()
	for _, r := range rows {
		if r.Key == key {
			return r
		}
	}
	t.Fatalf("no row %s", key)
	return AppRow{}
}

func TestPatches(t *testing.T) {
	f := newFixture(t)
	arch := rowByKey(t, f.p.List(), "user/org.example.Plain").Arch
	ref := func(id string) string { return "app/" + id + "/" + arch + "/stable" }
	// Plain is patched in place and runs on the record's runtime; Spawned's
	// record says 27.08 but 26.08 is deployed (updated with flatpak); Gone
	// is no longer installed; the system Sys is not the user's record.
	f.writePatches(t, `{"version": 1, "apps": {
  "`+ref("org.example.Plain")+`": {"force-runtime": {"target": "", "remote": "flathub", "method": "patch",
    "original_runtime": "org.freedesktop.Platform/x86_64/25.08", "runtime": "org.freedesktop.Platform/x86_64/26.08"}},
  "`+ref("org.example.Spawned")+`": {"force-runtime": {"remote": "flathub", "method": "patch",
    "original_runtime": "org.freedesktop.Platform/x86_64/26.08", "runtime": "org.freedesktop.Platform/x86_64/27.08"},
    "future": {}},
  "`+ref("org.example.Gone")+`": {"force-runtime": {"remote": "flathub", "method": "patch"}}
}}`)
	f.p.Rescan()
	rows := f.p.List()

	plain := rowByKey(t, rows, "user/org.example.Plain")
	if plain.Patch == nil || plain.Patch.Lost || plain.Patch.Original != "org.freedesktop.Platform/x86_64/25.08" ||
		plain.Patch.Remote != "flathub" || !slices.Equal(plain.Patch.Kinds, []string{"force-runtime"}) {
		t.Errorf("plain: %+v", plain.Patch)
	}
	if slices.Contains(plain.Warnings, "rpak-patch-lost") {
		t.Errorf("plain warns: %v", plain.Warnings)
	}

	sp := rowByKey(t, rows, "user/org.example.Spawned")
	if sp.Patch == nil || !sp.Patch.Lost || !slices.Equal(sp.Patch.Kinds, []string{"force-runtime", "future"}) {
		t.Errorf("spawned: %+v", sp.Patch)
	}
	if !slices.Contains(sp.Warnings, "rpak-patch-lost") {
		t.Errorf("spawned: no rpak-patch-lost in %v", sp.Warnings)
	}

	for _, k := range []string{"system/org.example.Sys", "user/org.example.Sys"} {
		if r := rowByKey(t, rows, k); r.Patch != nil {
			t.Errorf("%s: %+v", k, r.Patch)
		}
	}

	d, err := f.p.Detail("user/org.example.Plain")
	if err != nil {
		t.Fatal(err)
	}
	if d.App.Patch == nil {
		t.Error("detail: no patch")
	}
	// rpak changing the file reloads the page.
	f.writePatches(t, `{"version": 1, "apps": {}}`)
	if ch := f.p.Changed(d.Key); !slices.Contains(ch, patches.Path(f.fp.UserDir)) {
		t.Errorf("changed %v", ch)
	}
	f.p.Rescan()
	if r := rowByKey(t, f.p.List(), "user/org.example.Plain"); r.Patch != nil {
		t.Errorf("after reset: %+v", r.Patch)
	}

	// An unreadable file is a problem, not a failure.
	f.writePatches(t, `{"version": 9}`)
	f.p.Rescan()
	if !slices.ContainsFunc(f.p.Problems(), func(s string) bool { return strings.Contains(s, "unknown version 9") }) {
		t.Errorf("problems %v", f.p.Problems())
	}
}

func TestPatchInfoExtraData(t *testing.T) {
	f := newFixture(t)
	a, err := f.p.find("user/org.example.Plain")
	if err != nil {
		t.Fatal(err)
	}
	pa := patches.App{Ref: a.Ref(), ExtraData: &patches.ExtraData{Remote: "flathub", Sources: []patches.Source{
		{Name: "b.deb", File: patches.File{URL: "https://new/b.deb"}, Base: patches.File{URL: "https://old/b.deb"}},
		{Name: "a.deb", File: patches.File{URL: "https://new/a.deb"}}}}}
	// Extra-data patches are reexported: an origin other than rpak-local
	// means the app was reinstalled without rpak.
	pi := patchInfo(a, pa)
	if !pi.Lost || len(pi.Sources) != 2 || pi.Sources[0].Name != "a.deb" || pi.Sources[1].Base != "https://old/b.deb" {
		t.Errorf("%+v", pi)
	}
	orig := a.Origin
	a.Origin = patches.LocalRemote
	defer func() { a.Origin = orig }()
	if pi := patchInfo(a, pa); pi.Lost {
		t.Errorf("from rpak-local: %+v", pi)
	}
}
