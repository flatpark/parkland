package perms

import (
	"os"
	"os/exec"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/installs"
)

// Read-only: for every app installed on this machine, with this machine's
// real overrides, the effective permissions equal `flatpak info
// --show-permissions`. Skipped with -short, FPM_SKIP_HOST=1 or without
// flatpak.
func TestEffectiveMatchesFlatpakInfoHost(t *testing.T) {
	if testing.Short() || os.Getenv("FPM_SKIP_HOST") != "" {
		t.Skip("host test skipped")
	}
	flatpaktest.Skip(t)
	env := installs.HostEnv()
	insts, _ := installs.Discover(env)
	apps, _ := installs.ListAll(insts, installs.Options{})
	if len(apps) == 0 {
		t.Skip("no apps installed")
	}
	paths := OverridePaths{UserDir: env.UserDir(), SystemDir: env.SystemDir()}
	compared := 0
	for _, a := range apps {
		level := "--system"
		if a.Installation.IsUser() {
			level = "--user"
		} else if a.Installation.Kind == installs.KindSystemExtra {
			level = "--installation=" + a.Installation.ID
		}
		want, err := exec.Command(flatpaktest.Binary, "info", level, "--show-permissions", a.Ref()).Output()
		if err != nil {
			t.Errorf("%s: flatpak info: %v", a.Ref(), err)
			continue
		}
		s := LoadStack(a.ID, a.MetadataPath, !a.Installation.IsUser(), paths)
		if errs := s.Errors(); len(errs) > 0 {
			t.Errorf("%s: %v", a.Ref(), errs)
			continue
		}
		if got := s.Effective().InfoText(); string(got) != string(want) {
			t.Errorf("%s differs\n--- flatpak\n%s--- ours\n%s", a.Ref(), want, got)
		}
		compared++
	}
	t.Logf("%d installed apps match flatpak info --show-permissions", compared)
}
