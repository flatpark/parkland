package keyfile

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
)

// Files written by GLib's own GKeyFile (through the real flatpak in an
// isolated environment) round-trip unchanged and parse to the values GLib
// was given.
func TestGLibWrittenFiles(t *testing.T) {
	env := flatpaktest.New(t)
	files := map[string][]byte{}

	// flatpak override (g_key_file_save_to_file).
	files["override"] = env.Override(t, false, "org.example.Kf", nil,
		"--socket=x11", "--nosocket=wayland", "--filesystem=~/a\\:b:ro", "--filesystem=~/sp ace",
		"--env=LEAD= x", "--env=SEMI=a;b", "--unset-env=U", "--talk-name=org.a.B", "--usb=vnd:0123",
		"--add-policy=sub.key=v1")
	files["override-global"] = env.Override(t, false, "", nil, "--share=network", "--persist=.x")

	// flatpak build-finish rewrites the metadata with GKeyFile.
	build := filepath.Join(env.Root, "bf")
	if err := os.MkdirAll(filepath.Join(build, "files", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(build, "files", "bin", "app"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	md := "[Application]\nname=org.example.Kf\nruntime=org.example.P/x86_64/1\n"
	if err := os.WriteFile(filepath.Join(build, "metadata"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	env.MustRun(t, "build-finish", "--command=app", "--socket=x11", "--talk-name=org.a.B", "--env=X= a b",
		"--extension=org.example.Ext=directory=lib/ext", "--metadata=Application=tags=a;b", build)
	if data, err := os.ReadFile(filepath.Join(build, "metadata")); err != nil {
		t.Fatal(err)
	} else {
		files["build-finish-metadata"] = data
	}

	// flatpak remote-add and remote-modify write the OSTree repo config with GKeyFile.
	env.Install(t, flatpaktest.App{ID: "org.example.KfApp", Metadata: "[Application]\nname=org.example.KfApp\nruntime=org.example.P/x86_64/1\ncommand=app\n"}, false)
	env.MustRun(t, "--user", "remote-modify", "--title=Test Remote", "--comment=a; b", "test")
	if data, err := os.ReadFile(filepath.Join(env.UserDir, "repo", "config")); err != nil {
		t.Fatal(err)
	} else {
		files["repo-config"] = data
	}

	for name, data := range files {
		t.Run(name, func(t *testing.T) {
			f, err := Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			if got := f.Bytes(); string(got) != string(data) {
				t.Fatalf("round trip changed the file\n--- glib\n%s--- ours\n%s", data, got)
			}
		})
	}

	// Values come back as flatpak passed them to GLib.
	f, _ := Parse(files["override"])
	if v, _ := f.String("Environment", "LEAD"); v != " x" {
		t.Errorf("LEAD = %q", v)
	}
	if v, _ := f.String("Environment", "SEMI"); v != "a;b" {
		t.Errorf("SEMI = %q", v)
	}
	if l, _ := f.StringList("Context", "filesystems"); !reflect.DeepEqual(l, []string{`~/a\:b:ro`, "~/sp ace"}) {
		t.Errorf("filesystems = %q", l)
	}
	f, _ = Parse(files["build-finish-metadata"])
	if v, _ := f.String("Environment", "X"); v != " a b" {
		t.Errorf("X = %q", v)
	}
	if v, _ := f.String("Extension org.example.Ext", "directory"); v != "lib/ext" {
		t.Errorf("extension directory = %q", v)
	}
	f, _ = Parse(files["repo-config"])
	if v, _ := f.String(`remote "test"`, "xa.comment"); v != "a; b" {
		t.Errorf("xa.comment = %q", v)
	}
}

// Read-only: every key file of this machine's flatpak installations that we
// will read in practice (override files, deployed metadata, exported desktop
// files) round-trips unchanged. Skipped with -short or FPM_SKIP_HOST=1.
func TestHostFilesRoundTrip(t *testing.T) {
	if testing.Short() || os.Getenv("FPM_SKIP_HOST") != "" {
		t.Skip("host test skipped")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	var paths []string
	for _, base := range []string{filepath.Join(home, ".local/share/flatpak"), "/var/lib/flatpak"} {
		for _, pattern := range []string{
			"overrides/*",
			"app/*/*/*/active/metadata",
			"runtime/*/*/*/active/metadata",
			"app/*/*/*/active/export/share/applications/*.desktop",
		} {
			m, _ := filepath.Glob(filepath.Join(base, pattern))
			paths = append(paths, m...)
		}
	}
	if len(paths) == 0 {
		t.Skip("no flatpak files on this machine")
	}
	checked := 0
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		f, err := Parse(data)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if string(f.Bytes()) != string(data) {
			t.Errorf("%s: round trip changed the file", p)
		}
		checked++
	}
	t.Logf("round-tripped %d host files", checked)
}
