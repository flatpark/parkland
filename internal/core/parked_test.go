package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Turning an override's list entry off takes it out of the override
// (flatpak sees the layers below) and keeps it in Parkland's data; on
// again writes the same flag back.
func TestParkEntries(t *testing.T) {
	f := newFixture(t)
	key := "user/org.example.Plain"
	d := f.detail(t, key)
	apply := func(e Edit) {
		t.Helper()
		e.Revision = d.Revision
		nd, err := f.p.Apply(key, e)
		if err != nil {
			t.Fatalf("%+v: %v", e, err)
		}
		d = nd
	}
	ov := f.p.paths.UserAppOverridePath("org.example.Plain")
	apply(Edit{Op: "add", Entry: "environment", Value: "FOO=bar baz"})
	apply(Edit{Op: "add", Entry: "session-bus", Value: "org.example.Svc", Policy: "own"})
	apply(Edit{Op: "revoke", Entry: "filesystem:other", Name: "xdg-download"})
	apply(Edit{Op: "add", Entry: "usb:enumerable", Value: "vnd:12ab"})

	for _, c := range [][2]string{{"environment", "FOO"}, {"session-bus", "org.example.Svc"},
		{"filesystem:other", "xdg-download"}, {"usb:enumerable", "vnd:12ab"}} {
		if v := findValue(d, c[0], c[1]); v == nil || !v.Parkable {
			t.Fatalf("%s %s not parkable: %+v", c[0], c[1], v)
		}
		apply(Edit{Op: "park", Entry: c[0], Name: c[1]})
	}
	f.check(t, d, false)
	if d.HasOverride {
		data, _ := os.ReadFile(ov)
		t.Errorf("override left after parking everything:\n%s", data)
	}
	if v := findValue(d, "environment", "FOO"); v == nil || !v.Parked || v.Flag != "--env=FOO=bar baz" || v.Action != "" {
		t.Errorf("parked FOO: %+v", v)
	}
	// The manifest's entry shows again, the parked revoke next to it.
	var manifest, parked bool
	for _, v := range findRow(d, "filesystem:other").Values {
		if v.Name == "xdg-download" {
			manifest = manifest || !v.Parked && v.Prov.Origin == "manifest"
			parked = parked || v.Parked && v.Flag == "--nofilesystem=xdg-download"
		}
	}
	if !manifest || !parked {
		t.Errorf("xdg-download: %+v", findRow(d, "filesystem:other").Values)
	}

	// A fresh Parkland reads them back.
	d = f.detail(t, key)
	if v := findValue(d, "session-bus", "org.example.Svc"); v == nil || !v.Parked || v.Flag != "--own-name=org.example.Svc" {
		t.Errorf("parked bus name: %+v", v)
	}

	apply(Edit{Op: "unpark", Entry: "environment", Name: "FOO"})
	if v := findValue(d, "environment", "FOO"); v == nil || v.Parked || v.State != "=bar baz" || v.Action != "revert" {
		t.Errorf("FOO back: %+v", v)
	}
	apply(Edit{Op: "unpark", Entry: "filesystem:other", Name: "xdg-download"})
	if v := findValue(d, "filesystem:other", "xdg-download"); !v.Revoked {
		t.Errorf("xdg-download revoked again: %+v", v)
	}
	f.check(t, d, false)
	apply(Edit{Op: "forget", Entry: "usb:enumerable", Name: "vnd:12ab"})
	if v := findValue(d, "usb:enumerable", "vnd:12ab"); v != nil {
		t.Errorf("forgotten USB rule shown: %+v", v)
	}

	// Typed again by hand, as it was: the parked copy is not shown twice.
	apply(Edit{Op: "add", Entry: "session-bus", Value: "org.example.Svc", Policy: "own"})
	n := 0
	for _, v := range findRow(d, "session-bus").Values {
		if v.Name == "org.example.Svc" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("org.example.Svc shown %d times", n)
	}
	// Restore defaults keeps what was parked.
	apply(Edit{Op: "park", Entry: "environment", Name: "FOO"})
	if _, err := f.p.Reset(key); err != nil {
		t.Fatal(err)
	}
	if v := findValue(f.detail(t, key), "environment", "FOO"); v == nil || !v.Parked {
		t.Errorf("reset lost the parked entry: %+v", v)
	}

	// Entries of the manifest, and the global page, are not parked.
	if _, err := f.p.Apply(key, Edit{Op: "park", Entry: "environment", Name: "PLAIN", Revision: d.Revision}); err == nil {
		t.Error("parked the manifest's variable")
	}
	g := f.detail(t, GlobalKey)
	if _, err := f.p.Apply(GlobalKey, Edit{Op: "park", Entry: "environment", Name: "X", Revision: g.Revision}); err == nil {
		t.Error("parked on the global page")
	}
}

// The parked entries of an app that is gone are listed with the stale
// overrides and deleted with them; Parkland's own uninstall drops them.
func TestStaleParked(t *testing.T) {
	f := diskFixture(t)
	dir := filepath.Join(f.p.ownData, "parked")
	put(t, dir, map[string]string{
		"org.example.Gone.json":  `{"id":"org.example.Gone","entries":[{"flags":["--env=A=1"]}]}`,
		"org.example.Gone2.json": `{"id":"org.example.Gone2","entries":[{"flags":["--talk-name=org.x"]}]}`,
		"org.example.Plain.json": `{"id":"org.example.Plain","entries":[{"flags":["--env=B=2"]}]}`,
	})
	gone := f.fp.OverridePath("org.example.Gone", false)
	put(t, filepath.Dir(gone), map[string]string{"org.example.Gone": "[Context]\nshared=network;\n"})
	so := f.p.GlobalDiskPage(false).StaleOverrides
	if len(so) != 2 || so[0].ID != "org.example.Gone" || so[0].Path != gone || so[0].Parked == nil ||
		strings.Join(so[0].Parked.Flags, "|") != "--env=A=1" ||
		so[1].ID != "org.example.Gone2" || so[1].Path != "" || so[1].Parked == nil {
		t.Fatalf("stale %+v", so)
	}
	if err := f.p.DeleteStaleOverrides([]string{filepath.Join(dir, "org.example.Plain.json")}); err == nil {
		t.Error("deleted an installed app's parked entries")
	}
	if err := f.p.DeleteStaleOverrides([]string{gone, so[0].Parked.Path, so[1].Parked.Path}); err != nil {
		t.Fatal(err)
	}
	if so := f.p.GlobalDiskPage(false).StaleOverrides; len(so) != 0 {
		t.Errorf("after delete %+v", so)
	}

	// Still installed: kept. Not any more: dropped.
	f.p.dropParked("org.example.Plain")
	if _, err := os.Stat(filepath.Join(dir, "org.example.Plain.json")); err != nil {
		t.Error("dropped while installed:", err)
	}
	put(t, dir, map[string]string{"org.example.Gone.json": `{"id":"org.example.Gone","entries":[{"flags":["--env=A=1"]}]}`})
	f.p.dropParked("org.example.Gone")
	if _, err := os.Stat(filepath.Join(dir, "org.example.Gone.json")); !os.IsNotExist(err) {
		t.Error("not dropped:", err)
	}
}

// An app whose entries are all turned off still counts as configured.
func TestParkedRowConfigured(t *testing.T) {
	f := newFixture(t)
	key := "user/org.example.Plain"
	d := f.detail(t, key)
	d, err := f.p.Apply(key, Edit{Op: "add", Entry: "environment", Value: "FOO=1", Revision: d.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if d, err = f.p.Apply(key, Edit{Op: "park", Entry: "environment", Name: "FOO", Revision: d.Revision}); err != nil {
		t.Fatal(err)
	}
	if d.HasOverride || !d.App.HasParked {
		t.Errorf("after parking: override %v, parked %v", d.HasOverride, d.App.HasParked)
	}
	if d, err = f.p.Apply(key, Edit{Op: "forget", Entry: "environment", Name: "FOO", Revision: d.Revision}); err != nil || d.App.HasParked {
		t.Errorf("after forgetting: %v %v", err, d.App.HasParked)
	}
}
