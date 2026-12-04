package core

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
)

// TestHostMatchesFlatpak reads (never writes) this machine's installations
// and overrides: the listed app ids are `flatpak list --app`'s, and each
// app's page shows what `flatpak info --show-permissions` prints. No
// permission store is used. Skip with FPM_SKIP_HOST=1 or -short.
func TestHostMatchesFlatpak(t *testing.T) {
	if testing.Short() || os.Getenv("FPM_SKIP_HOST") != "" {
		t.Skip("host comparison skipped")
	}
	flatpaktest.Skip(t)
	out, err := exec.Command(flatpaktest.Binary, "list", "--app", "--columns=application,installation").Output()
	if err != nil {
		t.Skip("flatpak list failed:", err)
	}
	var want []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 2 {
			continue
		}
		if !slices.Contains(want, f[0]) {
			want = append(want, f[0])
		}
	}
	p := New(Options{})
	var got []string
	rows := p.List()
	for _, r := range rows {
		if !slices.Contains(got, r.ID) {
			got = append(got, r.ID)
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("app ids differ\nours    %v\nflatpak %v", got, want)
	}
	n := 0
	for _, r := range rows {
		flag := "--user"
		if r.Installation != "user" {
			if r.Installation != "system" {
				continue // installations.d: flatpak info needs --installation
			}
			flag = "--system"
		}
		ref := "app/" + r.ID + "/" + r.Arch + "/" + r.Branch
		info, err := exec.Command(flatpaktest.Binary, "info", flag, "--show-permissions", ref).Output()
		if err != nil {
			t.Errorf("%s: flatpak info: %v", r.Key, err)
			continue
		}
		d, err := p.Detail(r.Key)
		if err != nil {
			t.Fatal(err)
		}
		if d.Effective != string(info) {
			t.Errorf("%s differs\n--- ours\n%s--- flatpak\n%s", r.Key, d.Effective, info)
		}
		n++
	}
	t.Logf("%d apps, %d pages compared with flatpak info", len(got), n)
}

// TestHostUnusedMatchesFlatpak compares the runtimes Parkland calls
// unused in this machine's user and system installations with what
// `flatpak uninstall --unused` lists. Nothing is uninstalled: without a
// terminal flatpak answers no to its own question
// (flatpak_yes_no_prompt). Skip with FPM_SKIP_HOST=1 or -short.
func TestHostUnusedMatchesFlatpak(t *testing.T) {
	if testing.Short() || os.Getenv("FPM_SKIP_HOST") != "" {
		t.Skip("host comparison skipped")
	}
	flatpaktest.Skip(t)
	p := New(Options{})
	got := map[string][]string{}
	n := 0
	for _, r := range p.runtimes() {
		if r.PinsUnknown {
			t.Errorf("%s (%s): pins unknown", r.Ref, r.Installation)
		}
		if r.Unused {
			got[r.Installation] = append(got[r.Installation], r.ID+"//"+r.Branch)
		}
		n++
	}
	for _, inst := range []string{"user", "system"} {
		cmd := exec.Command(flatpaktest.Binary, "uninstall", "--"+inst, "--unused")
		out, _ := cmd.Output()
		var want []string
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) == 4 && strings.HasSuffix(f[0], ".") && f[3] == "r" {
				want = append(want, f[1]+"//"+f[2])
			}
		}
		slices.Sort(want)
		slices.Sort(got[inst])
		if !slices.Equal(got[inst], want) {
			t.Errorf("%s unused differ\nours    %v\nflatpak %v", inst, got[inst], want)
		}
	}
	t.Logf("%d runtimes, unused: %v", n, got)
}
