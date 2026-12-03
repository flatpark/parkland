// Package core is what the manager's window shows and the operations it
// offers, without the window: the app list, an app's permissions with their
// provenance, edits written straight to the user override, the global
// override, portal permissions, the flatpark-spawn panel. The Wails service
// (internal/gui) and `--dump` are thin layers over it; everything here is
// pure Go and testable against isolated installations.
package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/manager/internal/diskuse"
	"github.com/flatpark/manager/internal/installs"
	"github.com/flatpark/manager/internal/keyfile"
	"github.com/flatpark/manager/internal/perms"
)

// SpawnExtension is the extension point of flatpark-spawn.
const SpawnExtension = "org.flatpark.Spawn"

// GlobalKey names the global override page.
const GlobalKey = "global"

// PortalStore is the permission store as the manager uses it
// (portal.Store; tests use a map).
type PortalStore interface {
	All() (map[string]map[string][]string, error)
	Set(appID, portalID, value string) error
}

// Options configure a Manager. Zero fields are filled in by New.
type Options struct {
	Env installs.Env
	// FlatpakVersion is the host flatpak's version; "" detects it.
	FlatpakVersion string
	// Portals is the permission store, nil when it is unavailable
	// (PortalError says why).
	Portals     PortalStore
	PortalError error
	// Spawn locates flatpark-spawn's config.yaml and status files.
	Spawn *spawnconf.Paths
	// Languages is the lookup order for translated app names.
	Languages []string
	// Run runs host commands (uninstall); nil: ExecRunner.
	Run Runner
	// SelfInfo is the sandbox's own info file (default /.flatpak-info),
	// read for the management profile.
	SelfInfo string
}

// Manager holds the last listing; its methods are safe for concurrent use.
type Manager struct {
	env       installs.Env
	version   string
	portals   PortalStore
	portalErr error
	spawn     spawnconf.Paths
	langs     []string
	paths     perms.OverridePaths
	disk      *diskuse.Runner
	run       Runner
	selfInfo  string

	mu       sync.Mutex
	apps     []*installs.App // the listed branch of each (installation, id)
	insts    []installs.Installation
	problems []string
	remotes  map[string]map[string]string // installation path → remote → url
	seen     map[string]string            // watched file → fingerprint
}

// New makes a Manager and lists the apps.
func New(o Options) *Manager {
	if o.Env.Getenv == nil {
		o.Env = installs.HostEnv()
	}
	if o.Languages == nil {
		o.Languages = keyfile.LanguageNames(o.Env.Getenv)
	}
	if o.FlatpakVersion == "" {
		o.FlatpakVersion = DetectFlatpakVersion(o.Env)
	}
	if o.Spawn == nil {
		p := spawnconf.HostPaths(o.Env.Getenv)
		o.Spawn = &p
	}
	m := &Manager{env: o.Env, version: o.FlatpakVersion, portals: o.Portals, portalErr: o.PortalError,
		spawn: *o.Spawn, langs: o.Languages, disk: diskuse.NewRunner(), run: o.Run, selfInfo: o.SelfInfo}
	if m.selfInfo == "" {
		m.selfInfo = installs.SandboxInfoPath
	}
	if m.portals == nil && m.portalErr == nil {
		m.portalErr = errors.New("no permission store")
	}
	m.paths = perms.OverridePaths{UserDir: o.Env.UserDir(), SystemDir: o.Env.SystemDir()}
	m.Rescan()
	return m
}

// DetectFlatpakVersion is the host flatpak's version: inside a sandbox
// from /.flatpak-info, outside from `flatpak --version`; "" when unknown
// (every permission then counts as supported).
func DetectFlatpakVersion(e installs.Env) string {
	if e.InSandbox {
		v, _ := installs.FlatpakVersion(installs.SandboxInfoPath)
		return v
	}
	out, err := exec.Command("flatpak", "--version").Output()
	if err != nil {
		return ""
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}

// FlatpakVersion is the host flatpak's version ("" unknown).
func (m *Manager) FlatpakVersion() string { return m.version }

// Paths are the override locations in use.
func (m *Manager) Paths() perms.OverridePaths { return m.paths }

// Rescan lists the installations and their apps again.
func (m *Manager) Rescan() {
	insts, iprobs := installs.Discover(m.env)
	all, aprobs := installs.ListAll(insts, installs.Options{Languages: m.langs})
	var probs []string
	for _, p := range iprobs {
		probs = append(probs, p.Error())
	}
	for _, p := range aprobs {
		probs = append(probs, p.Error())
	}
	// One row per installation and id: the branch `flatpak run` picks
	// (current), else the first listed.
	type key struct{ inst, id string }
	pick := map[key]*installs.App{}
	var order []key
	for _, a := range all {
		k := key{a.Installation.Path, a.ID}
		old, ok := pick[k]
		if !ok {
			order = append(order, k)
			pick[k] = a
		} else if a.Current && !old.Current {
			pick[k] = a
		}
	}
	apps := make([]*installs.App, 0, len(order))
	for _, k := range order {
		apps = append(apps, pick[k])
	}
	remotes := map[string]map[string]string{}
	for _, in := range insts {
		remotes[in.Path] = readRemotes(filepath.Join(in.Path, "repo", "config"))
	}
	m.mu.Lock()
	m.apps, m.insts, m.problems, m.remotes = apps, insts, probs, remotes
	m.mu.Unlock()
}

// readRemotes reads the remotes' URLs from an installation's repo/config;
// empty when it cannot be read (the default sandbox permissions do not
// include it).
func readRemotes(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	kf, err := keyfile.Parse(data)
	if err != nil {
		return out
	}
	for _, g := range kf.Groups() {
		name, ok := strings.CutPrefix(g, `remote "`)
		if !ok || !strings.HasSuffix(name, `"`) {
			continue
		}
		if u, err := kf.String(g, "url"); err == nil {
			out[strings.TrimSuffix(name, `"`)] = u
		}
	}
	return out
}

// IsFlatPark tells a FlatPark app by its origin: the remote FlatPark's
// .flatpakrepo files name "flatpark" (or "flatpark-pr<N>", a PR's test
// repository), or, when the installation's repo/config is readable, any
// remote whose URL is on flatpark.org (dl.flatpark.org, test.flatpark.org).
func IsFlatPark(origin, remoteURL string) bool {
	if origin == "flatpark" || strings.HasPrefix(origin, "flatpark-pr") {
		return true
	}
	if u, err := url.Parse(remoteURL); err == nil && u.Host != "" {
		h := strings.ToLower(u.Hostname())
		return h == "flatpark.org" || strings.HasSuffix(h, ".flatpark.org")
	}
	return false
}

// AppRow is one line of the app list.
type AppRow struct {
	Key          string `json:"key"` // "<installation>/<app id>"
	ID           string `json:"id"`
	Name         string `json:"name"`
	Origin       string `json:"origin"`
	Installation string `json:"installation"` // user, system, system (<id>)
	// InstallKind is user or system (the default or an installations.d one).
	InstallKind string `json:"install_kind"`
	// Runtime is the [Application] runtime ref (id/arch/branch).
	Runtime string `json:"runtime,omitempty"`
	// Developer and Version come from the metainfo ("" none).
	Developer string `json:"developer,omitempty"`
	Version   string `json:"version,omitempty"`
	// HasOptions: the metainfo has FlatPark suggestions (flatpark::option::*).
	HasOptions  bool   `json:"has_options,omitempty"`
	Branch      string `json:"branch"`
	Arch        string `json:"arch"`
	Icon        string `json:"-"` // file path
	HasIcon     bool   `json:"has_icon"`
	FlatPark    bool   `json:"flatpark"`
	HasOverride bool   `json:"has_override"`
	Spawn       bool   `json:"spawn"`
	SpawnLevel  string `json:"spawn_level,omitempty"`
	// SpawnActive: the app has the permission and a level above off, so
	// requests reach the host at all (without the permission flatpark-spawn
	// does nothing, whatever the level says).
	SpawnActive bool `json:"spawn_active,omitempty"`
	Running     bool `json:"running"`
	// Warnings are short codes the list marks with ⚠ (see warning texts
	// in the GUI): spawn-talk-name, spawn-config, override-error.
	Warnings []string `json:"warnings,omitempty"`
}

func instKey(in installs.Installation) string {
	if in.IsUser() {
		return "user"
	}
	if in.ID == "" || in.ID == "default" {
		return "system"
	}
	return "system-" + in.ID
}

// rowKey is the stable key of an app row.
func rowKey(a *installs.App) string { return instKey(a.Installation) + "/" + a.ID }

// List returns the app list, sorted by name.
func (m *Manager) List() []AppRow {
	m.mu.Lock()
	apps := m.apps
	remotes := m.remotes
	m.mu.Unlock()
	running, _ := m.runningApps()
	cfg := m.loadSpawn()
	rows := make([]AppRow, 0, len(apps))
	for _, a := range apps {
		rows = append(rows, m.row(a, remotes, running, cfg))
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := strings.ToLower(rows[i].Name), strings.ToLower(rows[j].Name)
		if a != b {
			return a < b
		}
		return rows[i].Key < rows[j].Key
	})
	return rows
}

func (m *Manager) row(a *installs.App, remotes map[string]map[string]string, running map[string]bool, cfg spawnState) AppRow {
	r := AppRow{Key: rowKey(a), ID: a.ID, Name: a.Name, Origin: a.Origin, Installation: a.Installation.Name(),
		Branch: a.Branch, Arch: a.Arch, Icon: a.Icon, HasIcon: a.Icon != "", Running: running[a.ID]}
	r.FlatPark = IsFlatPark(a.Origin, remotes[a.Installation.Path][a.Origin])
	r.InstallKind, r.Runtime = "system", a.Runtime
	if a.Installation.IsUser() {
		r.InstallKind = "user"
	}
	if info, err := m.metainfo(a); err == nil {
		r.Developer, r.Version, r.HasOptions = info.Developer, info.Version(), len(info.Options) > 0
	}
	st := m.stack(a)
	r.HasOverride = st.HasUserOverride()
	if len(st.Errors()) > 0 {
		r.Warnings = append(r.Warnings, "override-error")
	}
	if a.HasExtension(SpawnExtension) {
		r.Spawn = true
		eff := spawnconf.Resolve(cfg.cfg, a.ID)
		r.SpawnLevel = string(eff.Level)
		if cfg.err != nil {
			r.Warnings = append(r.Warnings, "spawn-config")
		}
		talk := hasTalkName(st.Effective())
		r.SpawnActive = talk && eff.Level != spawnconf.Off
		if talkMismatch(eff, talk) {
			r.Warnings = append(r.Warnings, "spawn-talk-name")
		}
	}
	return r
}

// Problems are what could not be read while listing.
func (m *Manager) Problems() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.problems...)
}

// Installations lists where apps were looked for.
func (m *Manager) Installations() []installs.Installation {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]installs.Installation(nil), m.insts...)
}

// find returns the app of a row key, or the first row of an app id (the
// user installation first, as `flatpak run` looks).
func (m *Manager) find(key string) (*installs.App, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.apps {
		if rowKey(a) == key {
			return a, nil
		}
	}
	for _, a := range m.apps {
		if a.ID == key {
			return a, nil
		}
	}
	return nil, fmt.Errorf("%s: no such app", key)
}

// Resolve returns the row key for an app id or key ("" when not installed).
func (m *Manager) Resolve(idOrKey string) string {
	a, err := m.find(idOrKey)
	if err != nil {
		return ""
	}
	return rowKey(a)
}

// IconPath is the icon file of an app row ("" none).
func (m *Manager) IconPath(key string) string {
	a, err := m.find(key)
	if err != nil {
		return ""
	}
	return a.Icon
}

func (m *Manager) stack(a *installs.App) *perms.Stack {
	return perms.LoadStack(a.ID, a.MetadataPath, !a.Installation.IsUser(), m.paths)
}

// fingerprint identifies a file's content ("" when missing).
func fingerprint(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}
