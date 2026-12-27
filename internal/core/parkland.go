// Package core is what Parkland's window shows and the operations it
// offers, without the window: the app list, an app's permissions with their
// provenance, edits written straight to the user override, the global
// override, portal permissions, the gate panel. The Wails service
// (internal/gui) and `--dump` are thin layers over it; everything here is
// pure Go and testable against isolated installations.
package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"

	"github.com/flatpark/gate/deploy"
	"github.com/flatpark/gate/gateconf"
	"github.com/flatpark/rpak/patches"

	"github.com/flatpark/parkland/internal/diskuse"
	"github.com/flatpark/parkland/internal/gatepayload"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/keyfile"
	"github.com/flatpark/parkland/internal/perms"
)

// GlobalKey names the global override page.
const GlobalKey = "global"

// PortalStore is the permission store as Parkland uses it
// (portal.Store; tests use a map).
type PortalStore interface {
	All() (map[string]map[string][]string, error)
	Set(appID, portalID, value string) error
}

// Options configure a Parkland. Zero fields are filled in by New.
type Options struct {
	Env installs.Env
	// FlatpakVersion is the host flatpak's version; "" detects it.
	FlatpakVersion string
	// Portals is the permission store, nil when it is unavailable
	// (PortalError says why).
	Portals     PortalStore
	PortalError error
	// GateRoot is gate's ROOT (payloads, apps/, config.yaml,
	// status/); "" gateconf.RootPath. Tests give their own.
	GateRoot string
	// GatePayload is the payload switching on deploys; nil the one this
	// build carries (gatepayload.Embedded), if any.
	GatePayload fs.FS
	// Languages is the lookup order for translated app names.
	Languages []string
	// Run runs host commands (uninstall); nil: ExecRunner.
	Run Runner
	// Launch starts an app (the Run button); nil: ExecLauncher.
	Launch Launcher
	// SelfInfo is the sandbox's own info file (default /.flatpak-info),
	// read for the management mode.
	SelfInfo string
	// DataDir is Parkland's own data (parked entries); default
	// $XDG_DATA_HOME/parkland, inside the sandbox its private one.
	DataDir string
}

// Parkland holds the last listing; its methods are safe for concurrent use.
type Parkland struct {
	env       installs.Env
	version   string
	portals   PortalStore
	portalErr error
	gate      *deploy.Deploy // SystemDirs set by Rescan, under mu
	// payload is what switching on deploys (nil: none; payloadErr why).
	payload    fs.FS
	payloadErr error
	langs      []string
	paths      perms.OverridePaths
	disk       *diskuse.Runner
	run        Runner
	launch     Launcher
	selfInfo   string
	ownData    string

	mu       sync.Mutex
	apps     []*installs.App           // the listed branch of each (installation, id)
	allApps  []*installs.App           // every deployed branch (what keeps runtimes in use)
	pinCache map[string]*installs.Pins // installation path → pins the host listed (nil: it could not)
	insts    []installs.Installation
	problems []string
	remotes  map[string]map[string]string      // installation path → remote → url
	patches  map[string]map[string]patches.App // installation path → ref → rpak's record
	seen     map[string]string                 // watched file → fingerprint
	// miseJobs are the apps' last changes of their mise tools, by app id.
	miseJobs map[string]*miseJob
	// undo is what the last global layer edit's files were (global.go).
	undo []fileSnap

	// writeFile writes an override file (perms.WriteOverride; tests make
	// it fail).
	writeFile func(path string, data []byte) error
}

// New makes a Parkland and lists the apps.
func New(o Options) *Parkland {
	if o.Env.Getenv == nil {
		o.Env = installs.HostEnv()
	}
	if o.Languages == nil {
		o.Languages = keyfile.LanguageNames(o.Env.Getenv)
	}
	if o.FlatpakVersion == "" {
		o.FlatpakVersion = DetectFlatpakVersion(o.Env)
	}
	if o.GateRoot == "" {
		o.GateRoot = gateconf.RootPath(o.Env.Getenv)
	}
	gate := &deploy.Deploy{Root: o.GateRoot, Home: o.Env.Home, UID: os.Getuid(), UserDir: o.Env.UserDir()}
	payload, payloadErr := o.GatePayload, error(nil)
	if payload == nil {
		payload, payloadErr = gatepayload.Embedded()
	}
	p := &Parkland{env: o.Env, version: o.FlatpakVersion, portals: o.Portals, portalErr: o.PortalError,
		gate: gate, payload: payload, payloadErr: payloadErr, langs: o.Languages, disk: diskuse.NewRunner(), run: o.Run, launch: o.Launch, selfInfo: o.SelfInfo,
		writeFile: perms.WriteOverride}
	p.ownData = o.DataDir
	if p.ownData == "" {
		p.ownData = defaultDataDir(o.Env)
	}
	if p.selfInfo == "" {
		p.selfInfo = installs.SandboxInfoPath
	}
	if p.portals == nil && p.portalErr == nil {
		p.portalErr = errors.New("no permission store")
	}
	p.paths = perms.OverridePaths{UserDir: o.Env.UserDir(), SystemDir: o.Env.SystemDir()}
	p.Rescan()
	return p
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
func (p *Parkland) FlatpakVersion() string { return p.version }

// Paths are the override locations in use.
func (p *Parkland) Paths() perms.OverridePaths { return p.paths }

// Rescan lists the installations and their apps again.
func (p *Parkland) Rescan() {
	insts, iprobs := installs.Discover(p.env)
	all, aprobs := installs.ListAll(insts, installs.Options{Languages: p.langs})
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
		useMetainfoName(pick[k], p.langs)
		apps = append(apps, pick[k])
	}
	remotes := map[string]map[string]string{}
	for _, in := range insts {
		remotes[in.Path] = readRemotes(filepath.Join(in.Path, "repo", "config"))
	}
	pats, pprobs := loadPatches(insts)
	probs = append(probs, pprobs...)
	p.mu.Lock()
	p.apps, p.allApps, p.insts, p.problems, p.remotes, p.patches = apps, all, insts, probs, remotes, pats
	p.gate.SystemDirs = nil
	for _, in := range insts {
		if !in.IsUser() {
			p.gate.SystemDirs = append(p.gate.SystemDirs, in.Path)
		}
	}
	p.pinCache = nil
	p.mu.Unlock()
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
	// HasParked: entries the user turned off are kept for it (parked.go);
	// it counts as configured, so the filter still finds the app.
	HasParked bool `json:"has_parked,omitempty"`
	// Gate: gate is switched on for the app (its override has
	// the switch's entries), at GateLevel.
	Gate      bool   `json:"gate"`
	GateLevel string `json:"gate_level,omitempty"`
	// GateActive: switched on, with the talk-name in effect and a level
	// above off, so requests reach the host at all.
	GateActive bool `json:"gate_active,omitempty"`
	Running    bool `json:"running"`
	// Warnings are short codes the list marks with ⚠ (see warning texts
	// in the GUI): gate-blocked, gate-payload, gate-config,
	// override-error.
	Warnings []string `json:"warnings,omitempty"`
	// GateTalkReason says why gate-blocked's talk-name is missing:
	// global-denied-talk (the user global override takes it away), or ""
	// (the app's own override).
	GateTalkReason string `json:"gate_talk_reason,omitempty"`
	// GlobalDenied: the user global override takes something away from
	// the app (Detail.GlobalDenied says what).
	GlobalDenied bool `json:"global_denied,omitempty"`
	// Mise: the app declares org.flatpark.Mise.
	Mise bool `json:"mise,omitempty"`
	// Patch is what rpak patch changed about the app (nil: nothing).
	Patch *PatchInfo `json:"patch,omitempty"`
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
func (p *Parkland) List() []AppRow {
	p.mu.Lock()
	apps := p.apps
	remotes := p.remotes
	p.mu.Unlock()
	running, _ := p.runningApps()
	cfg := p.loadGate()
	cfg.problems = p.gateProblems()
	rows := make([]AppRow, 0, len(apps))
	for _, a := range apps {
		rows = append(rows, p.row(a, remotes, running, cfg))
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

func (p *Parkland) row(a *installs.App, remotes map[string]map[string]string, running map[string]bool, cfg gateState) AppRow {
	r := AppRow{Key: rowKey(a), ID: a.ID, Name: a.Name, Origin: a.Origin, Installation: a.Installation.Name(),
		Branch: a.Branch, Arch: a.Arch, Icon: a.Icon, HasIcon: a.Icon != "", Running: running[a.ID]}
	r.FlatPark = IsFlatPark(a.Origin, remotes[a.Installation.Path][a.Origin])
	r.InstallKind, r.Runtime = "system", a.Runtime
	if a.Installation.IsUser() {
		r.InstallKind = "user"
	}
	if info, err := p.metainfo(a); err == nil {
		r.Developer, r.Version, r.HasOptions = info.Developer, info.Version(), len(info.Options) > 0
	}
	st := p.stack(a)
	r.HasOverride = st.HasUserOverride()
	r.HasParked = len(p.parked(a.ID)) > 0
	if len(st.Errors()) > 0 {
		r.Warnings = append(r.Warnings, "override-error")
	}
	if p.gateOn(a.ID) {
		r.Gate = true
		eff := gateconf.Resolve(cfg.cfg, a.ID)
		r.GateLevel = string(eff.Level)
		if cfg.err != nil {
			r.Warnings = append(r.Warnings, "gate-config")
		}
		for _, pr := range cfg.problems[a.ID] {
			if pr.Kind == deploy.ProblemPayloadMissing {
				r.Warnings = append(r.Warnings, "gate-payload")
			}
		}
		talk := hasTalkName(st.Effective())
		r.GateActive = talk && eff.Level != gateconf.Off
		if !talk {
			r.Warnings = append(r.Warnings, "gate-blocked")
			r.GateTalkReason = gateTalkReason(st, talk)
		}
	}
	r.Mise = usesMise(a)
	denied, _, _ := globalDenied(st)
	r.GlobalDenied = len(denied) > 0
	if r.Patch = p.patchOf(a); r.Patch != nil && r.Patch.Lost {
		r.Warnings = append(r.Warnings, "rpak-patch-lost")
	}
	return r
}

// Problems are what could not be read while listing.
func (p *Parkland) Problems() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.problems...)
}

// Installations lists where apps were looked for.
func (p *Parkland) Installations() []installs.Installation {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]installs.Installation(nil), p.insts...)
}

// find returns the app of a row key, or the first row of an app id (the
// user installation first, as `flatpak run` looks).
func (p *Parkland) find(key string) (*installs.App, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.apps {
		if rowKey(a) == key {
			return a, nil
		}
	}
	for _, a := range p.apps {
		if a.ID == key {
			return a, nil
		}
	}
	return nil, fmt.Errorf("%s: no such app", key)
}

// Resolve returns the row key for an app id or key ("" when not installed).
func (p *Parkland) Resolve(idOrKey string) string {
	a, err := p.find(idOrKey)
	if err != nil {
		return ""
	}
	return rowKey(a)
}

// Icon reads the image selected from the app's deployment (empty when unavailable).
func (p *Parkland) Icon(key string) (string, []byte) {
	a, err := p.find(key)
	if err != nil || a.Icon == "" {
		return "", nil
	}
	rel, err := filepath.Rel(a.DeployDir, a.Icon)
	if err != nil || !filepath.IsLocal(rel) {
		return "", nil
	}
	root, err := os.OpenRoot(a.DeployDir)
	if err != nil {
		return "", nil
	}
	defer root.Close()
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", nil
	}
	defer f.Close()
	const maxIconSize = 1 << 20
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxIconSize {
		return "", nil
	}
	data, err := io.ReadAll(io.LimitReader(f, maxIconSize+1))
	if err != nil || len(data) > maxIconSize {
		return "", nil
	}
	return a.Icon, data
}

func (p *Parkland) stack(a *installs.App) *perms.Stack {
	return perms.LoadStack(a.ID, a.MetadataPath, !a.Installation.IsUser(), p.paths)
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

// defaultDataDir is $XDG_DATA_HOME/parkland (inside the sandbox
// ~/.var/app/<self>/data/parkland), else ~/.local/share/parkland.
func defaultDataDir(e installs.Env) string {
	if e.Getenv != nil {
		if d := e.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
			return filepath.Join(d, "parkland")
		}
	}
	return filepath.Join(e.Home, ".local", "share", "parkland")
}
