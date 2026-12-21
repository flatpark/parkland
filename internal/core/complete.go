package core

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/flatpark/parkland/internal/perms"
)

// Completion of the other-files row's add field: the names flatpak takes
// (flatpak-context.c, flatpak_context_parse_filesystem), shipped with the
// page, and the entries of a directory on the host, asked for as the
// path is typed (ListPath).

// Completion labels of the filesystem row (UITexts).
const (
	labelHomePath = "A path in the home directory"
	labelHostPath = "An absolute path on the host"
)

// fsSpecial are the special names with where each points, in the order
// the completion lists them; each is offered when the host flatpak
// understands its catalogue entry.
var fsSpecial = []struct{ name, entry, path string }{
	{"home", "filesystem:home", "~"},
	{"host", "filesystem:host", "/"},
	{"host-os", "filesystem:host-os", "/usr"},
	{"host-etc", "filesystem:host-etc", "/etc"},
	{"host-root", "filesystem:host-root", "/"},
}

// fsSuggest gives the filesystem:other row, where it takes new paths,
// what can be typed there: flatpak's xdg-* names with where each points
// on this host (a user directory that is not set is left out: flatpak
// does not share it), the special names (home, host…), and the starts of
// a path (~/, /), which ListPath continues.
func (p *Parkland) fsSuggest(groups []Group) {
	var row *Row
	for gi := range groups {
		for ri := range groups[gi].Rows {
			if r := &groups[gi].Rows[ri]; r.Entry == "filesystem:other" && r.Add {
				row = r
			}
		}
	}
	if row == nil {
		return
	}
	h := p.host()
	short := func(path string) string { return tildePath(path, h.Home) }
	for _, n := range perms.XdgNames() {
		s := Suggestion{Name: n}
		t := h.Resolve(strings.TrimSuffix(n, "/"))
		if t.Unset && n != "xdg-run/" {
			continue
		}
		if t.Path != "" {
			s.Path = short(t.Path)
			if strings.HasSuffix(n, "/") {
				s.Path += "/…"
			}
		}
		row.Suggest = append(row.Suggest, s)
	}
	for _, sp := range fsSpecial {
		ce, ok := perms.Lookup(sp.entry)
		if !ok || !supported(ce, p.version) {
			continue
		}
		label := ce.Label
		row.Suggest = append(row.Suggest, Suggestion{Name: sp.name, Path: sp.path, Label: &label})
	}
	homeLabel, hostLabel := labelHomePath, labelHostPath
	row.Suggest = append(row.Suggest,
		Suggestion{Name: "~/", Path: h.Home, Label: &homeLabel},
		Suggestion{Name: "/", Label: &hostLabel})
}

// busCommon are the bus names apps most often need, for the bus rows'
// completion: the names most used in FlatPark's manifests (talk and
// own), most used first. It is not every name on the bus: anything else
// is still typed in.
var busCommon = map[string][]string{
	"session-bus": {
		"org.freedesktop.secrets",
		"org.freedesktop.Notifications",
		"org.kde.StatusNotifierWatcher",
		"org.freedesktop.Flatpak",
		"org.kde.kwalletd6",
		"org.kde.kwalletd5",
		"org.a11y.Bus",
		"org.mpris.MediaPlayer2.*",
		"org.freedesktop.FileManager1",
		"org.freedesktop.ScreenSaver",
		"org.gnome.ScreenSaver",
		"org.gtk.vfs.*",
		"org.gnome.SessionManager",
		"org.gnome.Shell",
		"org.gnome.Mutter.IdleMonitor.*",
		"org.kde.KWin",
		"org.gnome.OnlineAccounts",
		"com.canonical.AppMenu.Registrar",
		"ca.desrt.dconf",
	},
	"system-bus": {
		"org.freedesktop.Avahi",
		"org.bluez",
		"org.freedesktop.login1",
		"org.freedesktop.UPower",
		"org.freedesktop.UDisks2",
		"org.freedesktop.NetworkManager",
		"org.freedesktop.PolicyKit1",
		"org.freedesktop.PackageKit",
		"org.freedesktop.fwupd",
		"org.freedesktop.ColorManager",
		"net.hadess.PowerProfiles",
		"org.freedesktop.UPower.PowerProfiles",
		"org.freedesktop.ModemManager1",
		"org.freedesktop.RealtimeKit1",
		"org.freedesktop.Accounts",
		"org.freedesktop.hostname1",
		"org.freedesktop.timedate1",
		"org.freedesktop.locale1",
		"org.freedesktop.systemd1",
	},
}

// busSuggest gives the session and system bus rows, where they take new
// names, the common names not already in the list.
func busSuggest(groups []Group) {
	for gi := range groups {
		for ri := range groups[gi].Rows {
			r := &groups[gi].Rows[ri]
			names, ok := busCommon[r.Entry]
			if !ok || !r.Add {
				continue
			}
			for _, n := range names {
				if !slices.ContainsFunc(r.Values, func(v Value) bool { return v.Name == n }) {
					r.Suggest = append(r.Suggest, Suggestion{Name: n})
				}
			}
		}
	}
}

// tildePath writes path under home with ~.
func tildePath(path, home string) string {
	home = strings.TrimSuffix(home, "/")
	if home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}

// PathList is a directory's entries, for the completion of a path.
type PathList struct {
	Dir string `json:"dir"` // as asked, e.g. "xdg-config/"
	// Entries are the names in it, directories first and ending in "/";
	// at most maxPathEntries.
	Entries []string `json:"entries,omitempty"`
	// Reason when nothing is listed: management (Parkland runs in a
	// sandbox, which has its own home and /usr: the host's directories
	// are seen through the management mode), missing (no such
	// directory, or not a place flatpak shares), error.
	Reason string `json:"reason,omitempty"`
}

const maxPathEntries = 1000

// ListPath lists the host directory a typed permission's path is in:
// dir is the text up to its last "/" ("~/", "~/Games/", "home/x/",
// "/mnt/", "xdg-config/", "xdg-download/sub/", "xdg-run/"), the names in
// it are what the rest completes to. In a sandbox it is the host's
// (find through flatpak-spawn --host, in the management mode).
func (p *Parkland) ListPath(dir string) PathList {
	out := PathList{Dir: dir}
	path, ok := p.typedDir(dir)
	if !ok {
		out.Reason = "missing"
		return out
	}
	var entries []string
	var err error
	if p.env.InSandbox {
		if !p.Management().Active {
			out.Reason = "management"
			return out
		}
		entries, err = p.hostList(path)
	} else {
		entries, err = localList(path)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		out.Reason = "missing"
	case err != nil:
		out.Reason = "error"
	default:
		sortEntries(entries)
		if len(entries) > maxPathEntries {
			entries = entries[:maxPathEntries]
		}
		out.Entries = entries
	}
	return out
}

// typedDir is the host path of a typed directory (ending in "/").
func (p *Parkland) typedDir(dir string) (string, bool) {
	if !strings.HasSuffix(dir, "/") || strings.ContainsAny(dir, ":\\") {
		return "", false
	}
	if dir == "/" {
		return "/", true
	}
	if rest, ok := strings.CutPrefix(dir, "home/"); ok { // flatpak's alias of ~/
		dir = "~/" + rest
	}
	t := p.host().Resolve(strings.TrimRight(dir, "/"))
	if t.Path == "" || t.Host || t.Unset {
		return "", false
	}
	return t.Path, true
}

// localList lists path as this process sees it (outside a sandbox: the
// host). A link is listed as what it points to.
func localList(path string) ([]string, error) {
	des, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, de := range des {
		name, isDir := de.Name(), de.IsDir()
		if de.Type()&fs.ModeSymlink != 0 {
			if fi, err := os.Stat(filepath.Join(path, name)); err == nil {
				isDir = fi.IsDir()
			}
		}
		if isDir {
			name += "/"
		}
		out = append(out, name)
	}
	return out, nil
}

// hostList lists path on the host with find: one "TYPE/NAME" record per
// entry, NUL-terminated (%Y: the type a link points to; names with a
// newline survive), errors to /dev/null so they cannot run into a record.
func (p *Parkland) hostList(path string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := p.runHost(ctx, p.hostCommand("sh", "-c",
		`test -d "$1" || exit 3; exec find "$1" -mindepth 1 -maxdepth 1 -printf '%Y/%f\0' 2>/dev/null`, "sh", path))
	if r.Code == 3 {
		return nil, fs.ErrNotExist
	}
	if !r.OK && r.Output == "" {
		return nil, errors.New(r.Error)
	}
	var out []string
	for _, rec := range strings.Split(r.Output, "\x00") {
		typ, name, ok := strings.Cut(rec, "/")
		if !ok || len(typ) != 1 || name == "" {
			continue
		}
		if typ == "d" {
			name += "/"
		}
		out = append(out, name)
	}
	return out, nil
}

// sortEntries puts directories first, each part by name without case.
func sortEntries(e []string) {
	sort.SliceStable(e, func(i, j int) bool {
		di, dj := strings.HasSuffix(e[i], "/"), strings.HasSuffix(e[j], "/")
		if di != dj {
			return di
		}
		return strings.ToLower(e[i]) < strings.ToLower(e[j])
	})
}
