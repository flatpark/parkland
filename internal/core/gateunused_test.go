package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func unusedIDs(t *testing.T, f *fixture, p *Parkland) []string {
	t.Helper()
	g, err := p.Detail(GlobalKey)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, u := range g.Gate.Unused {
		out = append(out, u.ID)
	}
	return out
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// What gate keeps for apps that are not installed is listed on
// the global tab and deleted there, one or all; those of installed
// apps only while they are switched off.
func TestGateUnused(t *testing.T) {
	f := newFixture(t)
	f.writeConfig(t, "# mine\napps:\n  org.example.Gone:\n    level: full\n  org.example.Plain:\n    shims: [git]\n")
	dep := f.p.gateDeploy()
	touch(t, filepath.Join(dep.AppDir("org.example.Dir"), "policy"))
	touch(t, f.gate.StatusFile("org.example.Status"))
	touch(t, f.gate.StatusFile(plainID))
	f.p.Rescan()

	f.switchOn(t, plainKey, "")
	if got := strings.Join(unusedIDs(t, f, f.p), " "); got != "org.example.Dir org.example.Gone org.example.Status" {
		t.Fatalf("unused: %s", got)
	}
	if _, _, err := f.p.SetGate(GlobalKey, GateEdit{Op: "delete-unused", Name: plainID}); !errors.Is(err, ErrNotListed) {
		t.Errorf("installed app: %v", err)
	}
	_, eff := f.gateSet(t, GlobalKey, GateEdit{Op: "delete-unused", Name: "org.example.Gone"})
	if eff.Deleted != 1 || len(eff.Removed) != 1 {
		t.Errorf("one: %+v", eff)
	}
	cfg := f.read(t, f.gate.Config)
	if strings.Contains(cfg, "Gone") || !strings.Contains(cfg, "org.example.Plain") || !strings.Contains(cfg, "# mine") {
		t.Errorf("config.yaml:\n%s", cfg)
	}
	_, eff = f.gateSet(t, GlobalKey, GateEdit{Op: "delete-unused", Name: "*"})
	if eff.Deleted != 2 {
		t.Errorf("all: %+v", eff)
	}
	if ids := unusedIDs(t, f, f.p); len(ids) != 0 {
		t.Errorf("left: %v", ids)
	}
	if _, err := os.Stat(f.gate.StatusFile(plainID)); err != nil {
		t.Error("a switched-on app's status file went")
	}

	// Switched off, its section stays and is listed.
	f.gateSet(t, plainKey, GateEdit{Op: "off"})
	g, _ := f.p.Detail(GlobalKey)
	if u := g.Gate.Unused; len(u) != 1 || u[0].ID != plainID || u[0].Key == "" || u[0].Name == "" || !strings.Contains(u[0].Settings, "shims: [git]") {
		t.Fatalf("switched off: %+v", u)
	}
	f.gateSet(t, GlobalKey, GateEdit{Op: "delete-unused", Name: plainID})
	if ids := unusedIDs(t, f, f.p); len(ids) != 0 || strings.Contains(f.read(t, f.gate.Config), plainID) {
		t.Errorf("switched off, deleted: %v", ids)
	}
	// Without a section there is nothing to list.
	f.switchOn(t, plainKey, "")
	f.gateSet(t, plainKey, GateEdit{Op: "off"})
	if ids := unusedIDs(t, f, f.p); strings.Contains(f.read(t, f.gate.Config), plainID) != (len(ids) == 1) {
		t.Errorf("no section: %v", ids)
	}
}

// Uninstalling with both options takes the app's user override and what
// gate keeps for it; without them both stay; and nothing goes
// while the app is still installed.
func TestUninstallCleanup(t *testing.T) {
	f := newFixture(t)
	f.switchOn(t, plainKey, "listed")
	over := f.p.paths.UserAppOverridePath(plainID)
	dep := f.p.gateDeploy()
	touch(t, f.gate.StatusFile(plainID))
	if !strings.Contains(f.read(t, f.gate.Config), plainID) {
		t.Fatal("switching on wrote no level")
	}

	// Still installed (the runner does nothing): kept.
	p, _ := sandboxed(t, f, infoWith, 0)
	u, err := p.UninstallInfo(plainKey)
	if err != nil {
		t.Fatal(err)
	}
	if !u.Last || u.Override != over || u.Gate == nil || !u.Gate.On || !u.Gate.Config || u.Gate.Dir == "" || u.Gate.Status == "" {
		t.Errorf("info %+v gate %+v", u, u.Gate)
	}
	all := UninstallOptions{DeleteOverride: true, DeleteGate: true}
	if r, _ := p.Uninstall(context.Background(), plainKey, all); !r.Kept || len(r.Removed) != 0 || !fileExists(over) {
		t.Errorf("still installed: %+v", r)
	}

	// The runner uninstalls it from the fixture.
	gone := func(ctx context.Context, argv []string) (string, int, error) {
		return "", 0, os.RemoveAll(filepath.Join(f.fp.UserDir, "app", plainID))
	}
	p = sandboxedRun(t, f, infoWith, gone)
	r, err := p.Uninstall(context.Background(), plainKey, all)
	if err != nil || !r.OK || r.Kept || r.CleanError != "" {
		t.Fatalf("uninstall %+v: %v", r, err)
	}
	if fileExists(over) || fileExists(f.gate.StatusFile(plainID)) || strings.Contains(f.read(t, f.gate.Config), plainID) {
		t.Errorf("left: removed %v", r.Removed)
	}
	if _, err := os.Stat(dep.AppDir(plainID)); err == nil {
		t.Error("ROOT/apps/<id> left")
	}
	if ids := unusedIDs(t, f, p); len(ids) != 0 {
		t.Errorf("unused after: %v", ids)
	}
}

// Without the options the override and gate's settings stay,
// and show up as unused.
func TestUninstallKeeps(t *testing.T) {
	f := newFixture(t)
	f.switchOn(t, plainKey, "")
	over := f.p.paths.UserAppOverridePath(plainID)
	p := sandboxedRun(t, f, infoWith, func(ctx context.Context, argv []string) (string, int, error) {
		return "", 0, os.RemoveAll(filepath.Join(f.fp.UserDir, "app", plainID))
	})
	r, err := p.Uninstall(context.Background(), plainKey, UninstallOptions{})
	if err != nil || !r.OK || len(r.Removed) != 0 {
		t.Fatalf("uninstall %+v: %v", r, err)
	}
	if !fileExists(over) {
		t.Error("override went")
	}
	if ids := unusedIDs(t, f, p); len(ids) != 1 || ids[0] != plainID {
		t.Errorf("unused: %v", ids)
	}
}
