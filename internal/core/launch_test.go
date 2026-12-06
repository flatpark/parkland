package core

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
)

func TestLaunch(t *testing.T) {
	f := newFixture(t)
	f.fp.Install(t, flatpaktest.App{ID: SelfID, Metadata: selfMeta}, false)
	launched := func(p *Parkland) *[][]string {
		var got [][]string
		p.launch = func(argv []string) error { got = append(got, argv); return nil }
		return &got
	}

	// Without the management mode nothing starts.
	p, _ := sandboxed(t, f, infoWithout, 0)
	got := launched(p)
	if err := p.Launch("user/org.example.Plain"); !errors.Is(err, ErrNoManagement) || len(*got) != 0 {
		t.Errorf("no mode: %v %v", err, *got)
	}

	p, _ = sandboxed(t, f, infoWith, 0)
	got = launched(p)
	if err := p.Launch("user/" + SelfID); !errors.Is(err, ErrSelfLaunch) {
		t.Errorf("self: %v", err)
	}
	if err := p.Launch("user/org.example.Plain"); err != nil {
		t.Fatal(err)
	}
	a, _ := p.find("user/org.example.Plain")
	want := "flatpak-spawn --host flatpak run --user --branch=" + a.Branch + " --arch=" + a.Arch + " org.example.Plain"
	if len(*got) != 1 || strings.Join((*got)[0], " ") != want {
		t.Errorf("ran %v, want %s", *got, want)
	}

	// An early failure is the error.
	p.launch = func([]string) error { return errors.New("error: app not installed") }
	if err := p.Launch("user/org.example.Plain"); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("failure: %v", err)
	}
}

func TestExecLauncher(t *testing.T) {
	if err := ExecLauncher([]string{"sh", "-c", "echo boom >&2; exit 3"}); err == nil || err.Error() != "boom" {
		t.Errorf("early exit: %v", err)
	}
	if err := ExecLauncher([]string{"sh", "-c", "sleep 5"}); err != nil {
		t.Errorf("still running: %v", err)
	}
}

func TestRestartApp(t *testing.T) {
	f := newFixture(t)
	f.fp.Install(t, flatpaktest.App{ID: SelfID, Metadata: selfMeta}, false)

	p, ran := sandboxed(t, f, infoWithout, 0)
	if err := p.RestartApp("user/org.example.Plain"); !errors.Is(err, ErrNoManagement) || len(*ran) != 0 {
		t.Errorf("no mode: %v %v", err, *ran)
	}

	p, ran = sandboxed(t, f, infoWith, 0)
	var launched [][]string
	p.launch = func(argv []string) error { launched = append(launched, argv); return nil }
	if err := p.RestartApp("user/" + SelfID); !errors.Is(err, ErrSelfLaunch) || len(*ran) != 0 {
		t.Errorf("self: %v %v", err, *ran)
	}
	if err := p.RestartApp("user/org.example.Plain"); err != nil {
		t.Fatal(err)
	}
	if len(*ran) != 1 || strings.Join((*ran)[0][:4], " ") != "flatpak-spawn --host sh -c" || (*ran)[0][len((*ran)[0])-1] != "org.example.Plain" {
		t.Errorf("stopped with %q", *ran)
	}
	if len(launched) != 1 || launched[0][len(launched[0])-1] != "org.example.Plain" {
		t.Errorf("started %v", launched)
	}

	// A failed stop starts nothing.
	p, _ = sandboxed(t, f, infoWith, 1)
	launched = nil
	p.launch = func(argv []string) error { launched = append(launched, argv); return nil }
	if err := p.RestartApp("user/org.example.Plain"); err == nil || len(launched) != 0 {
		t.Errorf("failed stop: %v %v", err, launched)
	}
}

// TestStopScript runs the stop script with a fake flatpak on PATH whose
// ps lists the app until kill is called.
func TestStopScript(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "running")
	fake := `#!/bin/sh
case "$1" in
ps) [ -e "` + state + `" ] && echo org.x.Y; echo org.x.Other ;;
kill) echo "kill $2" >> "` + state + `.log"; rm -f "` + state + `" ;;
esac`
	if err := os.WriteFile(filepath.Join(dir, "flatpak"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(app string) (string, error) {
		cmd := exec.Command("sh", "-c", stopScript, "sh", app)
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run("org.x.Y"); err != nil {
		t.Fatalf("not running: %v %s", err, out)
	}
	if _, err := os.Stat(state + ".log"); err == nil {
		t.Error("killed an app that does not run")
	}
	os.WriteFile(state, nil, 0o644)
	if out, err := run("org.x.Y"); err != nil {
		t.Fatalf("running: %v %s", err, out)
	}
	if b, _ := os.ReadFile(state + ".log"); string(b) != "kill org.x.Y\n" {
		t.Errorf("kill log %q", b)
	}
}
