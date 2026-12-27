package diskuse

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Where a filesystem permission points: flatpak's names
// (flatpak-context.c, flatpak_context_parse_filesystem and
// flatpak_context_export) turned into host paths.

// Host says where the host's directories are.
type Host struct {
	Home string
	// ConfigHome, DataHome, CacheHome, StateHome, RuntimeDir are the host's
	// XDG directories ("" the defaults under Home; RuntimeDir "" unknown).
	ConfigHome, DataHome, CacheHome, StateHome, RuntimeDir string
	// UserDirs are XDG_<NAME>_DIR of user-dirs.dirs by name (DOWNLOAD,
	// …); nil when that file could not be read (see LoadUserDirs).
	UserDirs map[string]string
	// UserDirsPartial: UserDirs is the copy flatpak writes into a sandbox
	// (the app's own XDG_CONFIG_HOME), which names only some of the host's
	// directories (1.18.6: only DOWNLOAD for an app without access to
	// the others); a directory it does not name is guessed, not unset.
	UserDirsPartial bool
}

func (h Host) config() string { return or(h.ConfigHome, filepath.Join(h.Home, ".config")) }
func (h Host) data() string   { return or(h.DataHome, filepath.Join(h.Home, ".local", "share")) }
func (h Host) cache() string  { return or(h.CacheHome, filepath.Join(h.Home, ".cache")) }
func (h Host) state() string  { return or(h.StateHome, filepath.Join(h.Home, ".local", "state")) }

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// LoadUserDirs reads the first user-dirs.dirs of files that can be read
// (inside a sandbox the host's is usually not visible); nil when none.
func LoadUserDirs(home string, files ...string) map[string]string {
	m, _ := LoadUserDirsFrom(home, files...)
	return m
}

// LoadUserDirsFrom is LoadUserDirs, with the index in files of the one
// read (-1 none).
func LoadUserDirsFrom(home string, files ...string) (map[string]string, int) {
	for i, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		return ParseUserDirs(string(data), home), i
	}
	return nil, -1
}

// ParseUserDirs reads user-dirs.dirs lines, XDG_DOWNLOAD_DIR="$HOME/Downloads".
func ParseUserDirs(data, home string) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || !strings.HasPrefix(k, "XDG_") || !strings.HasSuffix(k, "_DIR") {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch {
		case strings.HasPrefix(v, "$HOME/"):
			v = filepath.Join(home, v[len("$HOME/"):])
		case v == "$HOME":
			v = home
		case !filepath.IsAbs(v):
			continue
		}
		out[strings.TrimSuffix(strings.TrimPrefix(k, "XDG_"), "_DIR")] = filepath.Clean(v)
	}
	return out
}

// xdgUserDirs: flatpak's xdg-* names of user directories, with the key in
// user-dirs.dirs and the English default name xdg-user-dirs uses.
var xdgUserDirs = map[string][2]string{
	"xdg-desktop":      {"DESKTOP", "Desktop"},
	"xdg-documents":    {"DOCUMENTS", "Documents"},
	"xdg-download":     {"DOWNLOAD", "Downloads"},
	"xdg-music":        {"MUSIC", "Music"},
	"xdg-pictures":     {"PICTURES", "Pictures"},
	"xdg-public-share": {"PUBLICSHARE", "Public"},
	"xdg-templates":    {"TEMPLATES", "Templates"},
	"xdg-videos":       {"VIDEOS", "Videos"},
}

// Target is where a filesystem permission points.
type Target struct {
	// Path is the host path ("" for host, host-os, host-etc, host-root,
	// and an unset user directory).
	Path string `json:"path,omitempty"`
	// Guessed: user-dirs.dirs could not be read, so the directory's
	// default name is assumed.
	Guessed bool `json:"guessed,omitempty"`
	// Host: one of the host-wide entries, listed but never measured.
	Host bool `json:"host,omitempty"`
	// Unset: a user directory that is not set (or is the home directory),
	// which flatpak then does not share.
	Unset bool `json:"unset,omitempty"`
}

// Resolve turns a filesystem permission's name (as in an override:
// "xdg-download/sub", "~/Games", "/mnt/data", "home") into its target.
func (h Host) Resolve(name string) Target {
	switch name {
	case "host", "host-os", "host-etc", "host-root", "host-reset":
		return Target{Host: true}
	case "home", "~":
		return Target{Path: h.Home}
	}
	if rest, ok := strings.CutPrefix(name, "~/"); ok {
		return Target{Path: filepath.Join(h.Home, rest)}
	}
	if filepath.IsAbs(name) {
		return Target{Path: filepath.Clean(name)}
	}
	base, sub, _ := strings.Cut(name, "/")
	var dir string
	t := Target{}
	switch base {
	case "xdg-config":
		dir = h.config()
	case "xdg-data":
		dir = h.data()
	case "xdg-cache":
		dir = h.cache()
	case "xdg-state":
		dir = h.state()
	case "xdg-run":
		if h.RuntimeDir == "" {
			return Target{Unset: true}
		}
		dir = h.RuntimeDir
	default:
		ud, ok := xdgUserDirs[base]
		if !ok {
			return Target{Unset: true}
		}
		if h.UserDirs == nil {
			dir, t.Guessed = filepath.Join(h.Home, ud[1]), true
		} else if d, ok := h.UserDirs[ud[0]]; ok && d != h.Home {
			dir = d
		} else if !ok && h.UserDirsPartial {
			dir, t.Guessed = filepath.Join(h.Home, ud[1]), true
		} else {
			return Target{Unset: true}
		}
	}
	t.Path = filepath.Join(dir, sub)
	return t
}

// Readable reports whether this process can list (or read) path.
func Readable(path string) bool {
	fi, err := os.Stat(path)
	if err != nil {
		return false
	}
	if fi.Mode().IsRegular() {
		return unix.Faccessat(unix.AT_FDCWD, path, unix.R_OK, unix.AT_EACCESS) == nil
	}
	if !fi.IsDir() {
		return false
	}
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.ReadDir(1)
	return err == nil || errors.Is(err, io.EOF)
}
