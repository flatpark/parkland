package installs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPins(t *testing.T) {
	p := NewPins([]string{"", "runtime/org.kde.Platform/x86_64/6.10", "org.gnome.*", "org.gnome.*",
		"org.freedesktop.Sdk//24.08", "org.example.Trailing/", "app/org.x.App", "bad glob!", "org.a.B/x86_64/1/extra"})
	if len(p.Patterns) != 7 {
		t.Errorf("patterns %v", p.Patterns)
	}
	for ref, want := range map[string]string{
		"runtime/org.kde.Platform/x86_64/6.10":      "runtime/org.kde.Platform/x86_64/6.10",
		"runtime/org.kde.Platform/x86_64/6.9":       "",
		"runtime/org.kde.Platform/aarch64/6.10":     "",
		"runtime/org.gnome.Platform/x86_64/51":      "org.gnome.*",
		"runtime/org.gnome.Sdk.Docs/x86_64/51":      "org.gnome.*", // * crosses dots
		"runtime/org.gnomeX/x86_64/51":              "",
		"runtime/org.freedesktop.Sdk/aarch64/24.08": "org.freedesktop.Sdk//24.08", // empty part: any arch
		"runtime/org.freedesktop.Sdk/x86_64/25.08":  "",
		"runtime/org.example.Trailing/x86_64/1":     "", // a trailing / leaves the arch empty
		"app/org.gnome.Maps/x86_64/stable":          "", // runtimes only
	} {
		if got := strings.Join(p.Match(ref), ";"); got != want {
			t.Errorf("%s: %q, want %q", ref, got, want)
		}
	}
	for _, bad := range []string{"app/x", "", "runtime/", "a/b/c/d", "a b", "a+b"} {
		if _, err := PinRegexp(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestReadPins(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadPins(dir); err == nil {
		t.Error("no repo/config")
	}
	cfg := filepath.Join(dir, "repo", "config")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte("[core]\nrepo_version=1\n"), 0o644)
	if p, err := ReadPins(dir); err != nil || len(p.Patterns) != 0 {
		t.Errorf("none: %v %v", p, err)
	}
	os.WriteFile(cfg, []byte("[core]\nrepo_version=1\nxa.pinned=runtime/org.a.B/x86_64/1;org.c.*\n\n[remote \"x\"]\nurl=https://x\n"), 0o644)
	if p, err := ReadPins(dir); err != nil || strings.Join(p.Patterns, " ") != "runtime/org.a.B/x86_64/1 org.c.*" {
		t.Errorf("pins: %v %v", p, err)
	}
	// What `flatpak pin` prints, with and without a terminal.
	for _, out := range []string{"  runtime/org.a.B/x86_64/1\n  org.c.*\n", "Pinned patterns:\n  runtime/org.a.B/x86_64/1\n  org.c.*\n"} {
		if p := ParsePinList(out); strings.Join(p.Patterns, " ") != "runtime/org.a.B/x86_64/1 org.c.*" {
			t.Errorf("%q: %v", out, p.Patterns)
		}
	}
	if p := ParsePinList("No pinned patterns\n"); len(p.Patterns) != 0 {
		t.Errorf("none: %v", p.Patterns)
	}
}
