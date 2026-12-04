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
