package core

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// setRemoteURL points remote "test" of an installation's repo/config at url.
func setRemoteURL(t *testing.T, installation, url string) {
	t.Helper()
	path := filepath.Join(installation, "repo", "config")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	in := false
	for _, l := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(l, "[") {
			in = l == `[remote "test"]`
		}
		if in && strings.HasPrefix(l, "url=") {
			l = "url=" + url
		}
		out = append(out, l)
	}
	if err := os.WriteFile(path, []byte(strings.Join(out, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFlatpakrepoOf(t *testing.T) {
	for _, c := range []struct{ name, url, want string }{
		{"flathub", "https://dl.flathub.org/repo/", "https://dl.flathub.org/repo/flathub.flatpakrepo"},
		{"fh", "https://dl.flathub.org/repo", "https://dl.flathub.org/repo/flathub.flatpakrepo"},
		{"flatpark", "", "https://dl.flatpark.org/flatpark.flatpakrepo"},
		{"flathub", "https://mirror.example/repo/", ""}, // the URL says it is not Flathub
		{"other", "", ""},
	} {
		if got := flatpakrepoOf(c.name, c.url); got != c.want {
			t.Errorf("flatpakrepoOf(%q, %q) = %q, want %q", c.name, c.url, got, c.want)
		}
	}
}

func TestHeredocEnd(t *testing.T) {
	if got := heredocEnd([]byte("a\nPARKLAND_EOF\nPARKLAND_EOF_1\n")); got != "PARKLAND_EOF_2" {
		t.Errorf("got %s", got)
	}
}

// TestExport makes the script on the fixture and runs it with stand-ins
// for flatpak, rpak and sudo: the override files come out as they were,
// and the commands are the expected ones.
func TestExport(t *testing.T) {
	f := newFixture(t)
	arch := rowByKey(t, f.p.List(), "user/org.example.Plain").Arch
	ref := func(id string) string { return "app/" + id + "/" + arch + "/stable" }

	global := f.fp.Override(t, false, "", nil, "--unshare=network")
	plain := f.fp.Override(t, false, "org.example.Plain", nil, "--filesystem=~/Music:ro", "--env=A=it's")
	sysGlobal := f.fp.Override(t, true, "", nil, "--nosocket=x11")
	sysApp := f.fp.Override(t, true, "org.example.Sys", nil, "--share=network")
	// The user's remote "test" is Flathub; the system's is unknown.
	setRemoteURL(t, f.fp.UserDir, "https://dl.flathub.org/repo/")
	setRemoteURL(t, f.fp.SystemDir, "https://example.org/repo/")
	f.writePatches(t, `{"version": 1, "apps": {
  "`+ref("org.example.Plain")+`": {"force-runtime": {"target": "", "remote": "flathub", "method": "patch",
    "original_runtime": "org.freedesktop.Platform/x86_64/25.08", "runtime": "org.freedesktop.Platform/x86_64/26.08"}},
  "`+ref("org.example.Switched")+`": {"extra-data": {"remote": "flatpark", "upstream_commit": "abc",
    "sources": [{"name": "app.deb", "url": "https://example.com/app 2.deb", "sha256": "00", "size": 1}]}}
}}`)
	f.p.Rescan()

	all := ExportOptions{Global: true, System: true}
	r := f.p.Export(all)
	if !r.HasSystem || !r.HasGlobal || r.Overrides != 4 || r.Selected != 4 || len(r.Apps) != 4 {
		t.Errorf("counts: %+v", r)
	}
	if !r.RpakForced || !r.Rpak || r.Patched != 2 {
		t.Errorf("rpak: %+v", r)
	}
	if !slices.Equal(r.Unresolved, []string{"test"}) {
		t.Errorf("unresolved %v", r.Unresolved)
	}
	keys := map[string]ExportApp{}
	for _, a := range r.Apps {
		keys[a.Key] = a
	}
	if a := keys["user/"+ref("org.example.Plain")]; !a.Patched || !a.Override || a.Origin != "flathub" || a.Row != "user/org.example.Plain" {
		t.Errorf("plain: %+v", a)
	}

	// Leaving an app out leaves out its install and its override; with no
	// apps there is nothing to install and no rpak.
	one := f.p.Export(ExportOptions{Exclude: []string{"user/" + ref("org.example.Plain")}})
	if one.Selected != 3 || one.Patched != 1 || strings.Contains(one.Script, "org.example.Plain") || one.Overrides != 0 {
		t.Errorf("without Plain: %+v\n%s", one, one.Script)
	}
	var every []string
	for k := range keys {
		every = append(every, k)
	}
	if off := f.p.Export(ExportOptions{Exclude: every, Global: true}); off.RpakForced || strings.Contains(off.Script, " install ") ||
		strings.Contains(off.Script, "rpak ") || off.Overrides != 1 {
		t.Errorf("without apps:\n%s", off.Script)
	}

	// Run it.
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	log := filepath.Join(root, "log")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"flatpak": `echo "flatpak $*" >> "$LOG"`,
		"rpak":    `echo "rpak $*" >> "$LOG"`,
		"sudo":    `echo "sudo $1" >> "$LOG"; exec "$@"`,
		// The script refuses root; CI runs the tests as root.
		"id": `echo 1000`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	user, sys := filepath.Join(root, "user"), filepath.Join(root, "sys")
	if err := os.MkdirAll(filepath.Join(user, "overrides"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(user, "overrides", "global"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "export.sh")
	if err := os.WriteFile(script, []byte(r.Script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script)
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + root, "LOG=" + log,
		"FLATPAK_USER_DIR=" + user, "FLATPAK_SYSTEM_DIR=" + sys}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script: %v: %s\n%s", err, out, r.Script)
	}
	for path, want := range map[string][]byte{
		filepath.Join(user, "overrides", "global"):              global,
		filepath.Join(user, "overrides", "global.parkland-bak"): []byte("old\n"),
		filepath.Join(user, "overrides", "org.example.Plain"):   plain,
		filepath.Join(sys, "overrides", "global"):               sysGlobal,
		filepath.Join(sys, "overrides", "org.example.Sys"):      sysApp,
	} {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %q (%v), want %q", path, got, err, want)
		}
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"sudo mkdir", "sudo sh", "sudo sh",
		"flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo",
		"flatpak remote-add --user --if-not-exists flatpark https://dl.flatpark.org/flatpark.flatpakrepo",
		"rpak install --user -y --noninteractive --or-update flathub " + ref("org.example.Sys"),
		"rpak install --system -y --noninteractive --or-update test " + ref("org.example.Sys"),
		"rpak install --user -y --noninteractive --or-update --force-runtime flathub " + ref("org.example.Plain"),
		"rpak install --user -y --noninteractive --or-update --extra-data=app.deb=https://example.com/app 2.deb flatpark " + ref("org.example.Switched"),
	}
	if got := strings.Split(strings.TrimSpace(string(data)), "\n"); !slices.Equal(got, want) {
		t.Errorf("commands:\n%s\nwant:\n%s\nscript:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"), r.Script)
	}

	// Compact: no comments, still the same commands.
	c := f.p.Export(ExportOptions{Compact: true})
	for _, l := range strings.Split(c.Script, "\n")[1:] {
		if strings.HasPrefix(l, "# ") && !strings.Contains(l, "is not one Parkland knows") {
			t.Errorf("compact has a comment: %s", l)
		}
	}

	// Apps from a local repository cannot be exported: not chosen even
	// when not left out, and their overrides stay out too.
	f.writePatches(t, `{"version": 1, "apps": {}}`)
	setRemoteURL(t, f.fp.UserDir, "file:///somewhere")
	f.p.Rescan()
	loc := f.p.Export(ExportOptions{})
	for _, a := range loc.Apps {
		if (a.InstallKind == "user") != (a.Skip == "local") {
			t.Errorf("local: %+v", a)
		}
	}
	if loc.Selected != 1 || strings.Contains(loc.Script, "org.example.Plain") {
		t.Errorf("local: selected %d\n%s", loc.Selected, loc.Script)
	}
}
