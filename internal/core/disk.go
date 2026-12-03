package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/flatpark/manager/internal/diskuse"
	"github.com/flatpark/manager/internal/installs"
	"github.com/flatpark/manager/internal/perms"
)

// The Disk tabs. Sizes are measured in the background (diskuse.Runner)
// and kept for the session; a page asks again while something is running
// and shows the running totals. Nothing here deletes anything: that needs
// the management profile, which this version does not have.

// Measured is one measured path.
type Measured struct {
	Path  string       `json:"path"`
	State string       `json:"state,omitempty"` // "", running, done, error
	Size  diskuse.Size `json:"size"`
	Error string       `json:"error,omitempty"`
	// When it was measured (RFC 3339; "" not yet).
	When string `json:"when,omitempty"`
	// Children are the entries directly in it, largest first (for a data
	// directory).
	Children []Child `json:"children,omitempty"`
}

// Child is one entry of a measured directory.
type Child struct {
	Name string       `json:"name"`
	Size diskuse.Size `json:"size"`
}

func measured(path string, s diskuse.Status) Measured {
	m := Measured{Path: path, State: s.State, Size: s.Size, Error: s.Error}
	if !s.When.IsZero() {
		m.When = s.When.UTC().Format(time.RFC3339)
	}
	for name, sz := range s.Children {
		m.Children = append(m.Children, Child{name, sz})
	}
	sort.Slice(m.Children, func(i, j int) bool {
		if m.Children[i].Size.Bytes != m.Children[j].Size.Bytes {
			return m.Children[i].Size.Bytes > m.Children[j].Size.Bytes
		}
		return m.Children[i].Name < m.Children[j].Name
	})
	return m
}

// AppDisk is an app's Disk tab.
type AppDisk struct {
	Key     string      `json:"key"`
	Deploy  Measured    `json:"deploy"`
	Runtime *RuntimeUse `json:"runtime,omitempty"`
	// Data is ~/.var/app/<id>; DataExists false: the app has not run yet
	// (or its data was deleted).
	Data       Measured    `json:"data"`
	DataExists bool        `json:"data_exists"`
	Access     []AccessRow `json:"access"`
	// UserDirsGuessed: user-dirs.dirs could not be read, the xdg-*
	// directories are their default names.
	UserDirsGuessed bool `json:"user_dirs_guessed,omitempty"`
	Running         bool `json:"running"`
}

// RuntimeUse is the runtime an app runs on.
type RuntimeUse struct {
	Ref          string `json:"ref"`
	Installation string `json:"installation,omitempty"`
	// Missing: not installed in a visible installation.
	Missing bool `json:"missing,omitempty"`
	Measured
	// SharedWith is how many other apps run on it.
	SharedWith int `json:"shared_with"`
}

// AccessRow is one filesystem permission in effect.
type AccessRow struct {
	Name    string `json:"name"`    // as the override names it: xdg-download, ~/Games, home
	Display string `json:"display"` // with the mode, as flatpak override writes it
	Mode    string `json:"mode"`    // ro, rw, create
	Prov    Prov   `json:"prov"`
	diskuse.Target
	// Readable: the manager can read it (and so measure it); otherwise
	// measuring needs the management profile.
	Readable bool `json:"readable"`
	// Auto: measured without asking (readable, and not the whole home).
	Auto    bool      `json:"auto,omitempty"`
	Measure *Measured `json:"measure,omitempty"`
}

// GlobalDisk is the global page's Disk tab.
type GlobalDisk struct {
	// VarApp is ~/.var/app as a whole; Apps its directories (largest
	// first) and Leftovers those of apps that are not installed.
	VarApp    Measured  `json:"var_app"`
	VarAppErr string    `json:"var_app_error,omitempty"`
	Apps      []AppData `json:"apps"`
	Leftovers []AppData `json:"leftovers"`
	// Uncertain says why an app might be installed where the manager does
	// not look (installations.d invisible in the sandbox, …).
	Uncertain []string     `json:"uncertain,omitempty"`
	Runtimes  []RuntimeRow `json:"runtimes"`
	Running   bool         `json:"running"`
}

// AppData is one directory of ~/.var/app.
type AppData struct {
	ID        string       `json:"id"`
	Path      string       `json:"path"`
	Key       string       `json:"key,omitempty"` // the app's row, when installed
	Name      string       `json:"name,omitempty"`
	Installed bool         `json:"installed"`
	Modified  string       `json:"modified,omitempty"`
	Size      diskuse.Size `json:"size"`
	Sized     bool         `json:"sized"` // Size is known (the whole directory was measured)
}

// RuntimeRow is one installed runtime or extension.
type RuntimeRow struct {
	Ref          string `json:"ref"`
	ID           string `json:"id"`
	Branch       string `json:"branch"`
	Installation string `json:"installation"`
	// ExtensionOf is the ref an extension extends ("" a runtime);
	// extensions are not counted as used or unused.
	ExtensionOf string   `json:"extension_of,omitempty"`
	UsedBy      []string `json:"used_by"`
	Unused      bool     `json:"unused,omitempty"`
	Measured
}

func (m *Manager) varApp() string { return filepath.Join(m.env.Home, ".var", "app") }

// host is where the host's directories are, as far as the manager can tell.
func (m *Manager) host() diskuse.Host {
	get := m.env.Getenv
	h := diskuse.Host{Home: m.env.Home, RuntimeDir: m.env.RuntimeDir()}
	if m.env.InSandbox {
		h.ConfigHome, h.DataHome = get("HOST_XDG_CONFIG_HOME"), get("HOST_XDG_DATA_HOME")
		h.CacheHome, h.StateHome = get("HOST_XDG_CACHE_HOME"), get("HOST_XDG_STATE_HOME")
	} else {
		h.ConfigHome, h.DataHome = get("XDG_CONFIG_HOME"), get("XDG_DATA_HOME")
		h.CacheHome, h.StateHome = get("XDG_CACHE_HOME"), get("XDG_STATE_HOME")
	}
	// flatpak binds the host's user-dirs.dirs into the app's own config
	// directory; outside a sandbox it is the host's.
	files := []string{}
	if c := get("XDG_CONFIG_HOME"); c != "" {
		files = append(files, filepath.Join(c, "user-dirs.dirs"))
	}
	files = append(files, filepath.Join(h.Home, ".config", "user-dirs.dirs"))
	if h.ConfigHome != "" {
		files = append(files, filepath.Join(h.ConfigHome, "user-dirs.dirs"))
	}
	h.UserDirs = diskuse.LoadUserDirs(h.Home, files...)
	return h
}

// runtimes lists the runtimes of every installation with the apps on them.
func (m *Manager) runtimes() []RuntimeRow {
	m.mu.Lock()
	insts, apps := m.insts, m.apps
	m.mu.Unlock()
	var rows []RuntimeRow
	index := map[string][]int{} // ref → rows
	for _, in := range insts {
		for _, r := range diskuse.Runtimes(in.Path) {
			index[r.Ref()] = append(index[r.Ref()], len(rows))
			rows = append(rows, RuntimeRow{Ref: r.Ref(), ID: r.ID, Branch: r.Branch, Installation: in.Name(),
				ExtensionOf: r.ExtensionOf, UsedBy: []string{}, Measured: Measured{Path: r.Dir}})
		}
	}
	for _, a := range apps {
		if i, ok := m.runtimeOf(a, rows, index); ok {
			if !contains(rows[i].UsedBy, a.ID) {
				rows[i].UsedBy = append(rows[i].UsedBy, a.ID)
			}
		}
	}
	for i := range rows {
		sort.Strings(rows[i].UsedBy)
		rows[i].Unused = rows[i].ExtensionOf == "" && len(rows[i].UsedBy) == 0
		rows[i].Measured = measured(rows[i].Path, m.disk.Get(rows[i].Path))
	}
	return rows
}

// runtimeOf finds an app's runtime: in its own installation first, as
// flatpak looks, then in the others.
func (m *Manager) runtimeOf(a *installs.App, rows []RuntimeRow, index map[string][]int) (int, bool) {
	cands := index[a.Runtime]
	for _, i := range cands {
		if rows[i].Installation == a.Installation.Name() {
			return i, true
		}
	}
	if len(cands) > 0 {
		return cands[0], true
	}
	return 0, false
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// accessRows are the filesystem permissions in effect, resolved.
func (m *Manager) accessRows(st *perms.Stack, h diskuse.Host) []AccessRow {
	out := []AccessRow{}
	for _, e := range st.Entries() {
		if e.Item.Kind != perms.KindFilesystem || !e.State.Present || e.State.Value == "none" ||
			e.Item.Name == perms.HostReset {
			continue
		}
		r := AccessRow{Name: e.Item.Name, Display: display(e.Item, e.State), Mode: e.State.Value, Prov: prov(e),
			Target: h.Resolve(e.Item.Name)}
		if r.Path != "" {
			r.Readable = diskuse.Readable(r.Path)
			r.Auto = r.Readable && r.Name != "home" && !isAncestor(r.Path, h.Home)
			if s := m.disk.Get(r.Path); s.State != "" {
				x := measured(r.Path, s)
				x.Children = nil
				r.Measure = &x
			}
		}
		out = append(out, r)
	}
	return out
}

// isAncestor: dir is path or above it.
func isAncestor(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && !strings.HasPrefix(rel, "..")
}

var dirOptions = diskuse.Options{Split: true}

// AppDisk is an app's Disk tab; with start, the measurements that run
// without asking are started (those already made are kept).
func (m *Manager) AppDisk(key string, start bool) (*AppDisk, error) {
	a, err := m.find(key)
	if err != nil {
		return nil, err
	}
	h := m.host()
	d := &AppDisk{Key: rowKey(a), UserDirsGuessed: h.UserDirs == nil}
	data := filepath.Join(m.varApp(), a.ID)
	_, err = os.Stat(data)
	d.DataExists = err == nil
	rts := m.runtimes()
	index := map[string][]int{}
	for i, r := range rts {
		index[r.Ref] = append(index[r.Ref], i)
	}
	var rt *RuntimeRow
	if i, ok := m.runtimeOf(a, rts, index); ok {
		rt = &rts[i]
	}
	st := m.stack(a)
	if start {
		m.disk.Start(a.DeployDir, diskuse.Options{})
		if rt != nil {
			m.disk.Start(rt.Path, diskuse.Options{})
		}
		if d.DataExists {
			m.disk.Start(data, dirOptions)
		}
		for _, r := range m.accessRows(st, h) {
			if r.Auto {
				m.disk.Start(r.Path, diskuse.Options{FollowRoot: true})
			}
		}
	}
	d.Deploy = measured(a.DeployDir, m.disk.Get(a.DeployDir))
	d.Deploy.Children = nil
	if a.Runtime != "" {
		ru := &RuntimeUse{Ref: a.Runtime, Missing: rt == nil}
		if rt != nil {
			ru.Installation = rt.Installation
			ru.Measured = measured(rt.Path, m.disk.Get(rt.Path))
			ru.SharedWith = len(rt.UsedBy) - 1
			if ru.SharedWith < 0 {
				ru.SharedWith = 0
			}
		}
		d.Runtime = ru
	}
	d.Data = measured(data, m.disk.Get(data))
	d.Access = m.accessRows(st, h)
	d.Running = d.Deploy.State == diskuse.StateRunning || d.Data.State == diskuse.StateRunning ||
		d.Runtime != nil && d.Runtime.State == diskuse.StateRunning
	for _, r := range d.Access {
		if r.Measure != nil && r.Measure.State == diskuse.StateRunning {
			d.Running = true
		}
	}
	return d, nil
}

// GlobalDiskPage is the global Disk tab; with start, ~/.var/app and the
// runtimes are measured.
func (m *Manager) GlobalDiskPage(start bool) *GlobalDisk {
	g := &GlobalDisk{Apps: []AppData{}, Leftovers: []AppData{}}
	va := m.varApp()
	m.mu.Lock()
	apps := m.apps
	m.mu.Unlock()
	installed := map[string]bool{}
	rowOf := map[string]*installs.App{}
	for _, a := range apps {
		installed[a.ID] = true
		if _, ok := rowOf[a.ID]; !ok {
			rowOf[a.ID] = a
		}
	}
	dirs, err := diskuse.DataDirs(va, installed)
	if err != nil {
		g.VarAppErr = err.Error()
	}
	if start && err == nil {
		m.disk.Start(va, dirOptions)
	}
	if start {
		for _, r := range m.runtimes() {
			m.disk.Start(r.Path, diskuse.Options{})
		}
	}
	vs := m.disk.Get(va)
	g.VarApp = measured(va, vs)
	g.VarApp.Children = nil
	for _, dd := range dirs {
		ad := AppData{ID: dd.ID, Path: dd.Path, Installed: dd.Installed}
		if !dd.Modified.IsZero() {
			ad.Modified = dd.Modified.UTC().Format(time.RFC3339)
		}
		if vs.State == diskuse.StateDone {
			ad.Size, ad.Sized = vs.Children[dd.ID], true
		}
		if a := rowOf[dd.ID]; a != nil {
			ad.Key, ad.Name = rowKey(a), a.Name
		}
		g.Apps = append(g.Apps, ad)
		if !dd.Installed {
			g.Leftovers = append(g.Leftovers, ad)
		}
	}
	sort.SliceStable(g.Apps, func(i, j int) bool { return g.Apps[i].Size.Bytes > g.Apps[j].Size.Bytes })
	g.Runtimes = m.runtimes()
	g.Running = g.VarApp.State == diskuse.StateRunning
	for _, r := range g.Runtimes {
		if r.State == diskuse.StateRunning {
			g.Running = true
		}
	}
	if m.env.InSandbox {
		if _, err := os.Stat("/run/host/etc/flatpak"); err != nil {
			g.Uncertain = append(g.Uncertain, "installations.d")
		}
	}
	for _, p := range m.Problems() {
		if strings.Contains(p, "installations.d") {
			g.Uncertain = append(g.Uncertain, p)
		}
	}
	return g
}

// ErrNotListed: a path the page does not show; the manager only measures
// and opens what it lists.
var ErrNotListed = errors.New("not a path this page lists")

// DiskMeasure measures one directory of an app's Disk tab (a filesystem
// permission's target, on request).
func (m *Manager) DiskMeasure(key, path string) (*AppDisk, error) {
	d, err := m.AppDisk(key, false)
	if err != nil {
		return nil, err
	}
	for _, r := range d.Access {
		if r.Path == path && r.Readable && !r.Host {
			m.disk.Forget(path)
			m.disk.Start(path, diskuse.Options{FollowRoot: true})
			return m.AppDisk(key, false)
		}
	}
	return d, ErrNotListed
}

// DiskRefresh forgets a Disk tab's measurements and starts them again
// (key GlobalKey: the global one).
func (m *Manager) DiskRefresh(key string) error {
	if key == GlobalKey {
		paths := []string{m.varApp()}
		for _, r := range m.runtimes() {
			paths = append(paths, r.Path)
		}
		m.disk.Forget(paths...)
		m.GlobalDiskPage(true)
		return nil
	}
	d, err := m.AppDisk(key, false)
	if err != nil {
		return err
	}
	paths := []string{d.Deploy.Path, d.Data.Path}
	if d.Runtime != nil && d.Runtime.Path != "" {
		paths = append(paths, d.Runtime.Path)
	}
	for _, r := range d.Access {
		if r.Measure != nil {
			paths = append(paths, r.Path)
		}
	}
	m.disk.Forget(paths...)
	_, err = m.AppDisk(key, true)
	return err
}

// OpenablePath checks a directory the page offers to open: an app's data
// directory or another directory of ~/.var/app.
func (m *Manager) OpenablePath(path string) (string, error) {
	p := filepath.Clean(path)
	va := m.varApp()
	if filepath.Dir(p) != va {
		return "", ErrNotListed
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", ErrNotListed
	}
	return p, nil
}

// waitDisk waits for a Disk tab's measurements (--dump).
func (m *Manager) waitDisk(ctx context.Context, key string) (any, error) {
	for {
		var running bool
		var out any
		if key == GlobalKey {
			g := m.GlobalDiskPage(false)
			running, out = g.Running, g
		} else {
			d, err := m.AppDisk(key, false)
			if err != nil {
				return nil, err
			}
			running, out = d.Running, d
		}
		if !running {
			return out, nil
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// DiskNow measures a Disk tab and waits for it (--dump).
func (m *Manager) DiskNow(ctx context.Context, key string) (any, error) {
	if key == GlobalKey {
		m.GlobalDiskPage(true)
	} else if _, err := m.AppDisk(key, true); err != nil {
		return nil, err
	}
	return m.waitDisk(ctx, key)
}
