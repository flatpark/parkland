package core

import (
	"errors"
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
