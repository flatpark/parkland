// Package installs finds Flatpak installations, lists the applications in
// them and the running instances, by reading the installation directories
// directly (no flatpak binary, no D-Bus), so it also works inside a sandbox
// that has read-only access to those directories.
//
// The layout and rules follow flatpak 1.18.6 common/flatpak-dir.c; function
// names in comments refer to it. Broken files never fail a whole listing:
// the affected entry is skipped and reported as a Problem.
package installs

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/flatpark/parkland/internal/keyfile"
)

// Env is the environment discovery runs in.
type Env struct {
	Getenv func(string) string
	Home   string
	// InSandbox makes host paths come from HOST_XDG_* and /run/host:
	// inside a Flatpak sandbox XDG_DATA_HOME is the app's private directory
	// and /etc is the runtime's.
	InSandbox bool
}

// HostEnv is the environment of the current process.
func HostEnv() Env {
	home, _ := os.UserHomeDir()
	_, err := os.Stat("/.flatpak-info")
	return Env{Getenv: os.Getenv, Home: home, InSandbox: err == nil}
}

func (e Env) get(name string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(name)
}

// Kind is the type of an installation.
type Kind int

const (
	KindUser          Kind = iota // per-user installation
	KindSystemDefault             // the default system installation
	KindSystemExtra               // from installations.d
)

// Installation is one Flatpak installation directory.
type Installation struct {
	Kind Kind
	// ID is "user", "default", or the installations.d id.
	ID          string
	DisplayName string
	Path        string
	Priority    int
	StorageType string
}

// Name is how `flatpak list --columns=installation` names it
// (flatpak_dir_get_name): "user", "system" or "system (<id>)".
func (i Installation) Name() string {
	switch i.Kind {
	case KindUser:
		return "user"
	case KindSystemDefault:
		return "system"
	}
	return "system (" + i.ID + ")"
}

// IsUser reports whether it is the per-user installation.
func (i Installation) IsUser() bool { return i.Kind == KindUser }

// Problem is something that could not be read; the listing goes on.
type Problem struct {
	Path string
	Err  error
}

func (p Problem) Error() string { return p.Path + ": " + p.Err.Error() }

// UserDir is the per-user installation (flatpak_get_user_base_dir_location):
// $FLATPAK_USER_DIR, else <data home>/flatpak where the data home is
// $HOST_XDG_DATA_HOME or, outside a sandbox, $XDG_DATA_HOME, else
// ~/.local/share.
func (e Env) UserDir() string {
	if d := e.get("FLATPAK_USER_DIR"); d != "" {
		return d
	}
	return filepath.Join(e.dataHome(), "flatpak")
}

func (e Env) dataHome() string {
	if d := e.get("HOST_XDG_DATA_HOME"); d != "" {
		return d
	}
	if !e.InSandbox {
		if d := e.get("XDG_DATA_HOME"); d != "" && filepath.IsAbs(d) {
			return d
		}
	}
	return filepath.Join(e.Home, ".local", "share")
}

// SystemDir is the default system installation
// (flatpak_get_system_default_base_dir_location): $FLATPAK_SYSTEM_DIR,
// else /var/lib/flatpak.
func (e Env) SystemDir() string {
	if d := e.get("FLATPAK_SYSTEM_DIR"); d != "" {
		return d
	}
	return "/var/lib/flatpak"
}

// ConfigDir is flatpak's configuration directory (get_config_dir_location):
// $FLATPAK_CONFIG_DIR, else /etc/flatpak, which inside a sandbox is the
// host's /etc seen through --filesystem=host-etc at /run/host/etc.
func (e Env) ConfigDir() string {
	if d := e.get("FLATPAK_CONFIG_DIR"); d != "" {
		return d
	}
	if e.InSandbox {
		return "/run/host/etc/flatpak"
	}
	return "/etc/flatpak"
}

// RuntimeDir is $XDG_RUNTIME_DIR, else /run/user/<uid>.
func (e Env) RuntimeDir() string {
	if d := e.get("XDG_RUNTIME_DIR"); d != "" {
		return d
	}
	return fmt.Sprintf("/run/user/%d", os.Getuid())
}

// Discover returns the user installation, then the system installations
// sorted by priority (highest first) like get_system_locations; the default
// system installation has priority 0.
func Discover(e Env) ([]Installation, []Problem) {
	out := []Installation{{Kind: KindUser, ID: "user", DisplayName: "User installation", Path: e.UserDir()}}
	extra, problems := readInstallationsD(filepath.Join(e.ConfigDir(), "installations.d"))
	sys := append(extra, Installation{Kind: KindSystemDefault, ID: "default", DisplayName: "Default system installation", Path: e.SystemDir()})
	sort.SliceStable(sys, func(i, j int) bool { return sys[i].Priority > sys[j].Priority })
	return append(out, sys...), problems
}

// isGoodInstallationID is is_good_installation_id.
func isGoodInstallationID(id string) bool {
	switch id {
	case "", "user", "default", "system":
		return false
	}
	if len(id) > 80 || strings.ContainsAny(id, " /\n") {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] >= 0x80 {
			return false
		}
	}
	return true
}

// readInstallationsD is system_locations_from_configuration +
// append_locations_from_config_file. flatpak stops at the first broken file;
// here a broken file or group is reported and the others are still read.
func readInstallationsD(dir string) ([]Installation, []Problem) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []Problem{{dir, err}}
	}
	var out []Installation
	var problems []Problem
	seen := map[string]bool{}
	for _, de := range entries {
		if !de.Type().IsRegular() || !strings.HasSuffix(de.Name(), ".conf") {
			continue
		}
		path := filepath.Join(dir, de.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			problems = append(problems, Problem{path, err})
			continue
		}
		kf, err := keyfile.Parse(data)
		if err != nil {
			problems = append(problems, Problem{path, err})
			continue
		}
		for _, g := range kf.Groups() {
			if !strings.HasPrefix(g, `Installation "`) {
				if strings.HasPrefix(g, "Installation ") {
					problems = append(problems, Problem{path, fmt.Errorf("installation without quotes (%s), ignored", g)})
				}
				continue
			}
			id := strings.TrimPrefix(g, `Installation "`)
			if !strings.HasSuffix(id, `"`) {
				problems = append(problems, Problem{path, fmt.Errorf("installation without closing quote (%s), ignored", g)})
				continue
			}
			id = strings.TrimSuffix(id, `"`)
			if !isGoodInstallationID(id) {
				problems = append(problems, Problem{path, fmt.Errorf("bad installation ID %q, ignored", id)})
				continue
			}
			if seen[id] {
				problems = append(problems, Problem{path, fmt.Errorf("duplicate installation ID %q, ignored", id)})
				continue
			}
			p, err := kf.String(g, "Path")
			if err != nil {
				problems = append(problems, Problem{path, fmt.Errorf("installation %q: no usable Path: %w", id, err)})
				continue
			}
			seen[id] = true
			inst := Installation{Kind: KindSystemExtra, ID: id, Path: p}
			inst.DisplayName, _ = kf.String(g, "DisplayName")
			inst.StorageType, _ = kf.String(g, "StorageType")
			if pr, err := kf.String(g, "Priority"); err == nil {
				inst.Priority = asciiStrtoll(pr)
			}
			out = append(out, inst)
		}
	}
	return out, problems
}

// asciiStrtoll is g_ascii_strtoll (…, NULL, 10) clamped to int: leading
// blanks and a sign, then as many digits as there are.
func asciiStrtoll(s string) int {
	s = strings.TrimLeft(s, " \t\n\v\f\r")
	end := 0
	if end < len(s) && (s[end] == '+' || s[end] == '-') {
		end++
	}
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, err := strconv.ParseInt(s[:end], 10, 32)
	if err != nil {
		return 0
	}
	return int(n)
}
