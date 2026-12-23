package gui

import (
	"os"
	"runtime"
	"strings"
)

// About is Parkland and the system it runs on, for the settings' About
// card and the bug report copied from it (Cellar's internal/about has the
// same facts). An empty value is not known.
type About struct {
	Version       string `json:"version"`
	Install       string `json:"install"`    // flatpak | host
	ConfigDir     string `json:"config_dir"` // the home directory as ~
	Flatpak       string `json:"flatpak"`
	FlatparkSpawn string `json:"flatpark_spawn"` // the payload this build carries
	OS            string `json:"os"`
	Runtime       string `json:"runtime"` // the flatpak runtime
	Kernel        string `json:"kernel"`
	Arch          string `json:"arch"`
	Desktop       string `json:"desktop"`
	Locale        string `json:"locale"`
	Go            string `json:"go"`
}

// About is read when the settings open.
func (s *Service) About() About {
	home, _ := os.UserHomeDir()
	return s.about("/", home, os.Getenv)
}

// about reads the system's files below root (tests make their own).
func (s *Service) about(root, home string, getenv func(string) string) About {
	a := About{Version: s.version, Install: "host", ConfigDir: tilde(s.ConfigDir, home),
		Flatpak: s.p.FlatpakVersion(), FlatparkSpawn: s.p.Carried(),
		Arch: runtime.GOARCH, Go: runtime.Version()}
	a.OS = osName(root + "etc/os-release")
	if _, err := os.Stat(root + ".flatpak-info"); err == nil {
		// Inside, /etc/os-release is the runtime's.
		a.Install, a.Runtime, a.OS = "flatpak", a.OS, osName(root+"run/host/os-release")
	}
	if b, err := os.ReadFile(root + "proc/sys/kernel/osrelease"); err == nil {
		a.Kernel = strings.TrimSpace(string(b))
	}
	a.Desktop = strings.TrimSpace(getenv("XDG_CURRENT_DESKTOP") + " " + getenv("XDG_SESSION_TYPE"))
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if a.Locale = getenv(name); a.Locale != "" {
			break
		}
	}
	return a
}

// tilde writes a path under home as ~/..., so that a copied report does
// not carry the user's name.
func tilde(path, home string) string {
	if rest, ok := strings.CutPrefix(path, home); ok && home != "" && (rest == "" || rest[0] == '/') {
		return "~" + rest
	}
	return path
}

// osName is an os-release file's PRETTY_NAME.
func osName(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for l := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}
