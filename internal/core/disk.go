package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/flatpark/parkland/internal/diskuse"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
)

// The Disk tabs. Sizes are measured in the background (diskuse.Runner)
// and kept for the session; a page asks again while something is running
// and shows the running totals. Deleting (data, caches, left-over data,
// unused runtimes) and measuring what Parkland cannot read go through the
// host and need the management mode (manage.go).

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
	// UserDirsGuessed: the host's user-dirs.dirs could not be read (or
	// only flatpak's partial copy), so some xdg-* directory in Access is
	// its default name.
	UserDirsGuessed bool `json:"user_dirs_guessed,omitempty"`
	Running         bool `json:"running"`
	// Management is the mode the page's delete actions need.
	Management Management `json:"management"`
	// Self: Parkland's own page (its data is not deleted from here).
	Self bool `json:"self,omitempty"`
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
	// Readable: Parkland can read it (and so measure it); otherwise
	// measuring needs the management mode.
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
	// Uncertain says why an app might be installed where Parkland does
	// not look (installations.d invisible in the sandbox, …).
	Uncertain []string     `json:"uncertain,omitempty"`
	Runtimes  []RuntimeRow `json:"runtimes"`
	// StaleOverrides are the user overrides of apps that are not
	// installed (Uncertain applies to them too).
	StaleOverrides []StaleOverride `json:"stale_overrides"`
	Running        bool            `json:"running"`
	// Management is the mode the page's delete actions need.
	Management Management `json:"management"`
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

// StaleOverride is a user override file (overrides/<id>) of an app that
// no visible installation has.
type StaleOverride struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Modified string `json:"modified,omitempty"`
	// Content is the file as it is (an override is a few lines); Path
	// and Content are "" when only Parked is left.
	Content string `json:"content"`
	// Parked are the entries the user had turned off (parked.go).
	Parked *StaleParked `json:"parked,omitempty"`
}

// RuntimeRow is one installed runtime or extension, and whether
// `flatpak uninstall --unused` would take it (usage.go).
type RuntimeRow struct {
	Ref          string `json:"ref"`
	ID           string `json:"id"`
	Branch       string `json:"branch"`
	Installation string `json:"installation"`
	// ExtensionOf is the ref an extension extends ("" a runtime).
	ExtensionOf string `json:"extension_of,omitempty"`
	// UsedBy are the apps that run on it (their runtime=), as the app
	// list shows them.
	UsedBy []string `json:"used_by"`
	// Needed says what keeps it in use, as flatpak counts it: apps
	// running on it, sdk=, extension points, extra data, a pin.
	Needed []Need `json:"needed"`
	// Pins are the installation's pinned patterns that match it.
	Pins []string `json:"pins,omitempty"`
	// PinsUnknown: the installation's pins could not be read (the
	// sandbox cannot read repo/config, and without the management mode
	// the host's flatpak cannot be asked).
	PinsUnknown bool `json:"pins_unknown,omitempty"`
	// Unused: nothing needs it and it is not pinned, so
	// `flatpak uninstall --unused` would uninstall it (and no app of
	// another installation runs on it, which flatpak does not check).
	// Unverified: nothing needs it, but the pins are unknown.
	Unused     bool `json:"unused,omitempty"`
	Unverified bool `json:"unverified,omitempty"`
	Measured
	inst installs.Installation
}

func (p *Parkland) varApp() string { return filepath.Join(p.env.Home, ".var", "app") }

// host is where the host's directories are, as far as Parkland can tell.
func (p *Parkland) host() diskuse.Host {
	get := p.env.Getenv
	h := diskuse.Host{Home: p.env.Home, RuntimeDir: p.env.RuntimeDir()}
	if p.env.InSandbox {
		h.ConfigHome, h.DataHome = get("HOST_XDG_CONFIG_HOME"), get("HOST_XDG_DATA_HOME")
		h.CacheHome, h.StateHome = get("HOST_XDG_CACHE_HOME"), get("HOST_XDG_STATE_HOME")
	} else {
		h.ConfigHome, h.DataHome = get("XDG_CONFIG_HOME"), get("XDG_DATA_HOME")
		h.CacheHome, h.StateHome = get("XDG_CACHE_HOME"), get("XDG_STATE_HOME")
	}
	// The host's user-dirs.dirs. In a sandbox it is usually out of sight
	// and the app's own XDG_CONFIG_HOME holds the copy flatpak writes,
	// which names only some directories (UserDirsPartial); it is read
	// when the host's cannot be.
	var files []string
	if h.ConfigHome != "" {
		files = append(files, filepath.Join(h.ConfigHome, "user-dirs.dirs"))
	}
	files = append(files, filepath.Join(h.Home, ".config", "user-dirs.dirs"))
	appCopy := -1
	if c := get("XDG_CONFIG_HOME"); c != "" {
		if p.env.InSandbox {
			appCopy = len(files)
		}
		files = append(files, filepath.Join(c, "user-dirs.dirs"))
	}
	var from int
	h.UserDirs, from = diskuse.LoadUserDirsFrom(h.Home, files...)
	h.UserDirsPartial = from >= 0 && from == appCopy
	return h
}

// runtimes lists the runtimes of every installation, what uses them
// and whether they are unused.
func (p *Parkland) runtimes() []RuntimeRow {
	p.mu.Lock()
	insts, apps, all := p.insts, p.apps, p.allApps
	p.mu.Unlock()
	var rows []RuntimeRow
	index := map[string][]int{} // ref → rows
	var uinsts []*usageInst
	var user *usageInst
	byPath := map[string]*usageInst{}
	for _, in := range insts {
		u := newUsageInst(in, p.pinsOf(in))
		uinsts = append(uinsts, u)
		byPath[in.Path] = u
		if in.IsUser() {
			user = u
		}
		for _, r := range diskuse.Runtimes(in.Path) {
			u.addRuntime("runtime/"+r.Ref(), r.Metadata)
			index[r.Ref()] = append(index[r.Ref()], len(rows))
			rows = append(rows, RuntimeRow{Ref: r.Ref(), ID: r.ID, Branch: r.Branch, Installation: in.Name(),
				ExtensionOf: r.ExtensionOf, UsedBy: []string{}, Measured: Measured{Path: r.Dir}, inst: in})
		}
	}
	for _, a := range all {
		if u := byPath[a.Installation.Path]; u != nil {
			u.addApp(a.Ref(), a.Metadata)
		}
	}
	for _, a := range apps {
		if i, ok := p.runtimeOf(a, rows, index); ok {
			if !contains(rows[i].UsedBy, a.ID) {
				rows[i].UsedBy = append(rows[i].UsedBy, a.ID)
			}
		}
	}
	use := usageOf(uinsts, user, hostReasons(p.env.Getenv))
	for i := range rows {
		r := &rows[i]
		sort.Strings(r.UsedBy)
		u := byPath[r.inst.Path]
		ref := "runtime/" + r.Ref
		needs, used := use[u][ref]
		r.Needed = needs
		if r.Needed == nil {
			r.Needed = []Need{}
		}
		if u.pins == nil {
			r.PinsUnknown = true
		} else {
			r.Pins = u.pins.Match(ref)
		}
		// flatpak only looks for apps in the runtime's own installation
		// (and the user one, for a system runtime): a user runtime a
		// system app runs on is unused to it. Parkland keeps it.
		free := !used && len(r.UsedBy) == 0
		r.Unused = free && !r.PinsUnknown
		r.Unverified = free && r.PinsUnknown
		r.Measured = measured(r.Path, p.disk.Get(r.Path))
	}
	return rows
}

// pinsOf reads an installation's pins: from its repo/config when
// Parkland can read it (outside the sandbox), else from the host's
// `flatpak pin` in the management mode (kept until the next rescan or
// refresh); nil when neither works.
func (p *Parkland) pinsOf(in installs.Installation) *installs.Pins {
	pins, err := installs.ReadPins(in.Path)
	if err == nil {
		return pins
	}
	if !p.env.InSandbox && errors.Is(err, os.ErrNotExist) {
		return installs.NewPins(nil) // no repo yet: nothing pinned
	}
	p.mu.Lock()
	pins, ok := p.pinCache[in.Path]
	p.mu.Unlock()
	if ok {
		return pins
	}
	if !p.Management().Active {
		return nil
	}
	pins, _ = p.hostPins(context.Background(), in)
	p.mu.Lock()
	if p.pinCache == nil {
		p.pinCache = map[string]*installs.Pins{}
	}
	p.pinCache[in.Path] = pins
	p.mu.Unlock()
	return pins
}

// hostPins asks the host's flatpak for an installation's pins.
func (p *Parkland) hostPins(ctx context.Context, in installs.Installation) (*installs.Pins, error) {
	r := p.runHost(ctx, p.hostCommand("flatpak", "pin", InstallationFlag(in)))
	if !r.OK {
		return nil, fmt.Errorf("flatpak pin on the host: %s: %s", r.Error, strings.TrimSpace(r.Output))
	}
	return installs.ParsePinList(r.Output), nil
}

// forgetPins drops the pins the host listed, so they are asked again.
func (p *Parkland) forgetPins() {
	p.mu.Lock()
	p.pinCache = nil
	p.mu.Unlock()
}

// runtimeOf finds an app's runtime: in its own installation first, as
// flatpak looks, then in the others.
func (p *Parkland) runtimeOf(a *installs.App, rows []RuntimeRow, index map[string][]int) (int, bool) {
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
func (p *Parkland) accessRows(st *perms.Stack, h diskuse.Host) []AccessRow {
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
			if s := p.disk.Get(r.Path); s.State != "" {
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

// mountinfo is where the sandbox's mounts are listed (tests change it).
var mountinfo = "/proc/self/mountinfo"

// dataOptions measure a directory of ~/.var/app, split by entry. In the
// sandbox, Parkland's own ~/.var/app/<id> holds the host directories
// flatpak mounts there for its permissions (xdg-data/flatpak: the user
// installation, …): they are what it may reach, not its data, and are
// left out of its data and of ~/.var/app as a whole.
// A filesystem permission's target that holds ~/.var/app leaves them out
// too (accessOptions).
func (p *Parkland) dataOptions() diskuse.Options {
	return diskuse.Options{Split: true, Exclude: p.ownMounts()}
}

func (p *Parkland) accessOptions() diskuse.Options {
	return diskuse.Options{FollowRoot: true, Exclude: p.ownMounts()}
}

// ownMounts are the mount points inside Parkland's own ~/.var/app/<id>
// (none outside the sandbox).
func (p *Parkland) ownMounts() []string {
	if !p.env.InSandbox {
		return nil
	}
	return diskuse.MountsUnder(mountinfo, filepath.Join(p.varApp(), SelfID))
}

// AppDisk is an app's Disk tab; with start, the measurements that run
// without asking are started (those already made are kept).
func (p *Parkland) AppDisk(key string, start bool) (*AppDisk, error) {
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	h := p.host()
	d := &AppDisk{Key: rowKey(a), Management: p.Management(), Self: a.ID == SelfID}
	data := filepath.Join(p.varApp(), a.ID)
	_, err = os.Stat(data)
	d.DataExists = err == nil
	rts := p.runtimes()
	index := map[string][]int{}
	for i, r := range rts {
		index[r.Ref] = append(index[r.Ref], i)
	}
	var rt *RuntimeRow
	if i, ok := p.runtimeOf(a, rts, index); ok {
		rt = &rts[i]
	}
	st := p.stack(a)
	if start {
		p.disk.Start(a.DeployDir, diskuse.Options{})
		if rt != nil {
			p.disk.Start(rt.Path, diskuse.Options{})
		}
		if d.DataExists {
			p.disk.Start(data, p.dataOptions())
		}
		for _, r := range p.accessRows(st, h) {
			if r.Auto {
				p.disk.Start(r.Path, p.accessOptions())
			}
		}
	}
	d.Deploy = measured(a.DeployDir, p.disk.Get(a.DeployDir))
	d.Deploy.Children = nil
	if a.Runtime != "" {
		ru := &RuntimeUse{Ref: a.Runtime, Missing: rt == nil}
		if rt != nil {
			ru.Installation = rt.Installation
			ru.Measured = measured(rt.Path, p.disk.Get(rt.Path))
			ru.SharedWith = len(rt.UsedBy) - 1
			if ru.SharedWith < 0 {
				ru.SharedWith = 0
			}
		}
		d.Runtime = ru
	}
	d.Data = measured(data, p.disk.Get(data))
	d.Access = p.accessRows(st, h)
	for _, r := range d.Access {
		d.UserDirsGuessed = d.UserDirsGuessed || r.Guessed
	}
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
func (p *Parkland) GlobalDiskPage(start bool) *GlobalDisk {
	g := &GlobalDisk{Apps: []AppData{}, Leftovers: []AppData{}, StaleOverrides: []StaleOverride{}, Management: p.Management()}
	va := p.varApp()
	p.mu.Lock()
	apps := p.apps
	p.mu.Unlock()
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
		p.disk.Start(va, p.dataOptions())
	}
	if start {
		p.forgetPins()
		for _, r := range p.runtimes() {
			p.disk.Start(r.Path, diskuse.Options{})
		}
	}
	vs := p.disk.Get(va)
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
	g.StaleOverrides = p.staleOverrides()
	g.Runtimes = p.runtimes()
	g.Running = g.VarApp.State == diskuse.StateRunning
	for _, r := range g.Runtimes {
		if r.State == diskuse.StateRunning {
			g.Running = true
		}
	}
	if p.env.InSandbox {
		if _, err := os.Stat("/run/host/etc/flatpak"); err != nil {
			g.Uncertain = append(g.Uncertain, "installations.d")
		}
	}
	for _, p := range p.Problems() {
		if strings.Contains(p, "installations.d") {
			g.Uncertain = append(g.Uncertain, p)
		}
	}
	return g
}

// staleOverrides lists the user overrides of apps no visible
// installation has (any branch, any installation: a user override applies
// to them all). The global override is not one.
func (p *Parkland) staleOverrides() []StaleOverride {
	p.mu.Lock()
	all := p.allApps
	p.mu.Unlock()
	installed := map[string]bool{}
	for _, a := range all {
		installed[a.ID] = true
	}
	out := []StaleOverride{}
	out = p.staleOverrideFiles(installed, out)
	parked := p.staleParked(installed)
	for i := range out {
		if sp, ok := parked[out[i].ID]; ok {
			out[i].Parked = &sp
			delete(parked, out[i].ID)
		}
	}
	for id, sp := range parked {
		out = append(out, StaleOverride{ID: id, Parked: &sp})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (p *Parkland) staleOverrideFiles(installed map[string]bool, out []StaleOverride) []StaleOverride {
	dir := filepath.Dir(p.paths.UserAppOverridePath(SelfID))
	ents, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range ents {
		name := e.Name()
		if !e.Type().IsRegular() || name == "global" || strings.HasPrefix(name, ".") || installed[name] {
			continue
		}
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		so := StaleOverride{ID: name, Path: path, Content: string(data)}
		if fi, err := e.Info(); err == nil {
			so.Modified = fi.ModTime().UTC().Format(time.RFC3339)
		}
		out = append(out, so)
	}
	return out
}

// DeleteStaleOverrides deletes user overrides the global Disk tab lists
// as stale, and the parked entries listed with them (by path); any other
// path is refused. It needs no management mode: Parkland writes the user
// overrides itself.
func (p *Parkland) DeleteStaleOverrides(paths []string) error {
	stale := map[string]bool{}
	parked := map[string]bool{}
	for _, s := range p.staleOverrides() {
		if s.Path != "" {
			stale[s.Path] = true
		}
		if s.Parked != nil {
			parked[s.Parked.Path] = true
		}
	}
	for _, path := range paths {
		if c := filepath.Clean(path); !stale[c] && !parked[c] {
			return fmt.Errorf("%s: %w", path, ErrNotListed)
		}
	}
	for _, path := range paths {
		c := filepath.Clean(path)
		if parked[c] {
			if err := os.Remove(c); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		if err := perms.ResetOverride(c); err != nil {
			return err
		}
	}
	return nil
}

// ErrNotListed: a path the page does not show; Parkland only measures
// and opens what it lists.
var ErrNotListed = errors.New("not a path this page lists")

// DiskMeasure measures one directory of an app's Disk tab (a filesystem
// permission's target, on request).
func (p *Parkland) DiskMeasure(key, path string) (*AppDisk, error) {
	d, err := p.AppDisk(key, false)
	if err != nil {
		return nil, err
	}
	for _, r := range d.Access {
		if r.Path != path || r.Host {
			continue
		}
		o := p.accessOptions()
		if !r.Readable {
			// Parkland cannot read it: the host's du measures it.
			if !d.Management.Active {
				return d, ErrNoManagement
			}
			o.Via = p.hostDu
		}
		p.disk.Forget(path)
		p.disk.Start(path, o)
		return p.AppDisk(key, false)
	}
	return d, ErrNotListed
}

// DiskRefresh forgets a Disk tab's measurements and starts them again
// (key GlobalKey: the global one).
func (p *Parkland) DiskRefresh(key string) error {
	if key == GlobalKey {
		paths := []string{p.varApp()}
		for _, r := range p.runtimes() {
			paths = append(paths, r.Path)
		}
		p.disk.Forget(paths...)
		p.GlobalDiskPage(true)
		return nil
	}
	d, err := p.AppDisk(key, false)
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
	p.disk.Forget(paths...)
	_, err = p.AppDisk(key, true)
	return err
}

// OpenablePath checks a directory the page offers to open: an app's data
// directory, or a directory in one (the mise tab's), that is in
// ~/.var/app also once links are followed.
func (p *Parkland) OpenablePath(path string) (string, error) {
	clean := filepath.Clean(path)
	va := p.varApp()
	if !isAncestor(va, clean) || clean == va {
		return "", ErrNotListed
	}
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", err
	}
	if rva, err := filepath.EvalSymlinks(va); err != nil || !isAncestor(rva, real) {
		return "", ErrNotListed
	}
	fi, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", ErrNotListed
	}
	return clean, nil
}

// waitDisk waits for a Disk tab's measurements (--dump).
func (p *Parkland) waitDisk(ctx context.Context, key string) (any, error) {
	for {
		var running bool
		var out any
		if key == GlobalKey {
			g := p.GlobalDiskPage(false)
			running, out = g.Running, g
		} else {
			d, err := p.AppDisk(key, false)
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
func (p *Parkland) DiskNow(ctx context.Context, key string) (any, error) {
	if key == GlobalKey {
		p.GlobalDiskPage(true)
	} else if _, err := p.AppDisk(key, true); err != nil {
		return nil, err
	}
	return p.waitDisk(ctx, key)
}
