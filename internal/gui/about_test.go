package gui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/flatpark/parkland/internal/core"
	"github.com/flatpark/parkland/internal/installs"
)

// TestAbout: outside a sandbox /etc/os-release is the system's; inside it
// is the runtime's and the system's is /run/host/os-release.
func TestAbout(t *testing.T) {
	home := t.TempDir()
	p := core.New(core.Options{Env: installs.Env{Getenv: func(string) string { return "" }, Home: home}, FlatpakVersion: "1.18.6"})
	s := NewService(p, "test", "")
	s.ConfigDir = filepath.Join(home, ".config", "parkland")
	root := t.TempDir() + "/"
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(root+name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(root+name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{"LANG": "zh_CN.UTF-8", "XDG_CURRENT_DESKTOP": "GNOME", "XDG_SESSION_TYPE": "wayland"}
	getenv := func(k string) string { return env[k] }

	write("etc/os-release", "NAME=x\nPRETTY_NAME=\"Debian sid\"\n")
	write("proc/sys/kernel/osrelease", "7.3.10\n")
	a := s.about(root, home, getenv)
	if a.Install != "host" || a.OS != "Debian sid" || a.Runtime != "" || a.Kernel != "7.3.10" || a.Flatpak != "1.18.6" ||
		a.Version != "test" || a.ConfigDir != "~/.config/parkland" || a.Desktop != "GNOME wayland" || a.Locale != "zh_CN.UTF-8" {
		t.Errorf("outside: %+v", a)
	}

	write(".flatpak-info", "[Application]\n")
	write("etc/os-release", "PRETTY_NAME='GNOME 51'\n")
	write("run/host/os-release", "PRETTY_NAME=\"Debian sid\"\n")
	if a = s.about(root, home, getenv); a.Install != "flatpak" || a.OS != "Debian sid" || a.Runtime != "GNOME 51" {
		t.Errorf("inside: %+v", a)
	}
	if got := tilde(home+"x/y", home); got != home+"x/y" {
		t.Errorf("tilde of a sibling directory: %s", got)
	}
}
