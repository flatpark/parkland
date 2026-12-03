// Package gui is the window: a Wails v3 front end (wired up in the main
// package, gui_on.go, since Wails needs cgo; the page is assets/) over
// internal/core. The Service the page calls lives here without Wails so it
// is built and tested with the core packages; it only passes calls through
// to core.Manager and turns errors into values the page can show.
package gui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/manager/internal/core"
	"github.com/flatpark/manager/internal/keyfile"
	"github.com/flatpark/manager/internal/portal"
)

// AppID is the Flatpak id; it is also the single-instance bus name's
// prefix, which a Flatpak app may own without extra permissions.
const AppID = "org.flatpark.Manager"

// Service is what the page calls.
type Service struct {
	m       *core.Manager
	version string
	lang    string
	// OpenURL opens a link outside (the Wails browser manager).
	OpenURL func(string) error
	// ConfigDir keeps the manager's own state (intro-seen).
	ConfigDir string
	// OpenDirectory shows a directory in the file manager (the portal's
	// OpenDirectory; tests replace it).
	OpenDirectory func(string) error

	mu    sync.Mutex
	start string // the page to open first, from --app
}

// NewService wraps a manager; start is an app id, row key or "global".
func NewService(m *core.Manager, version, start string) *Service {
	dir, _ := os.UserConfigDir()
	s := &Service{m: m, version: version, lang: Lang(os.Getenv), ConfigDir: filepath.Join(dir, "flatpark-manager"),
		OpenDirectory: func(p string) error { return portal.OpenDirectory("", p) }}
	s.SetStart(start)
	return s
}

// Lang is the UI language: zh for a Chinese locale, en otherwise
// (FPM_LANG overrides).
func Lang(getenv func(string) string) string {
	if l := getenv("FPM_LANG"); l == "zh" || l == "en" {
		return l
	}
	for _, n := range keyfile.LanguageNames(getenv) {
		if strings.HasPrefix(n, "zh") {
			return "zh"
		}
		if n != "C" {
			return "en"
		}
	}
	return "en"
}

// SetStart picks the page to show (a second launch with --app).
func (s *Service) SetStart(idOrKey string) string {
	key := ""
	switch {
	case idOrKey == core.GlobalKey:
		key = core.GlobalKey
	case idOrKey != "":
		if key = s.m.Resolve(idOrKey); key == "" {
			s.m.Rescan()
			key = s.m.Resolve(idOrKey)
		}
	}
	s.mu.Lock()
	s.start = key
	s.mu.Unlock()
	return key
}

// Env is what the page needs once.
type Env struct {
	Version        string `json:"version"`
	Lang           string `json:"lang"`
	FlatpakVersion string `json:"flatpak_version"`
	InSandbox      bool   `json:"in_sandbox"`
	IntroSeen      bool   `json:"intro_seen"`
	// Start is the page to open ("" the first app, or the intro).
	Start string `json:"start"`
	// StartMissing: --app named an app that is not installed.
	StartMissing string   `json:"start_missing,omitempty"`
	Problems     []string `json:"problems,omitempty"`
}

func (s *Service) introFile() string { return filepath.Join(s.ConfigDir, "intro-seen") }

func (s *Service) Env() Env {
	s.mu.Lock()
	start := s.start
	s.mu.Unlock()
	_, err := os.Stat(s.introFile())
	_, sandbox := os.Stat("/.flatpak-info")
	return Env{Version: s.version, Lang: s.lang, FlatpakVersion: s.m.FlatpakVersion(), InSandbox: sandbox == nil,
		IntroSeen: err == nil, Start: start, Problems: s.m.Problems()}
}

// IntroSeen records that the intro page was shown.
func (s *Service) IntroSeen() error {
	if err := os.MkdirAll(s.ConfigDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.introFile(), nil, 0o644)
}

// List is the app list.
func (s *Service) List() []core.AppRow { return s.m.List() }

// Detail is a page.
func (s *Service) Detail(key string) (*core.Detail, error) { return s.m.Detail(key) }

// Result is a page after an edit, with the edit's error (the page is then
// the disk's state). Conflict: the file had changed outside.
type Result struct {
	Detail   *core.Detail `json:"detail"`
	Error    string       `json:"error,omitempty"`
	Conflict bool         `json:"conflict,omitempty"`
}

func result(d *core.Detail, err error) Result {
	r := Result{Detail: d}
	if err != nil {
		r.Error = err.Error()
		r.Conflict = errors.Is(err, core.ErrConflict)
		var ee *core.EditError
		if errors.As(err, &ee) {
			r.Detail = ee.Detail
		}
	}
	return r
}

// Apply makes an edit (written at once).
func (s *Service) Apply(key string, e core.Edit) Result { return result(s.m.Apply(key, e)) }

// SetOption turns a FlatPark suggestion on or off. Below: the suggestion
// is given by a lower layer and cannot be turned off here.
func (s *Service) SetOption(key, slug string, on bool, revision string) OptionResult {
	d, err := s.m.SetOption(key, slug, on, revision)
	return OptionResult{Result: result(d, err), Below: errors.Is(err, core.ErrProvidedBelow)}
}

// OptionResult is a page after SetOption.
type OptionResult struct {
	Result
	Below bool `json:"below,omitempty"`
}

// Reset restores an app's (or the global page's) defaults.
func (s *Service) Reset(key string) Result { return result(s.m.Reset(key)) }

// PortalResult is the portal panel after a change.
type PortalResult struct {
	Panel *core.PortalPanel `json:"panel"`
	Error string            `json:"error,omitempty"`
}

// SetPortal stores a portal permission.
func (s *Service) SetPortal(key, portalID, value string) PortalResult {
	p, err := s.m.SetPortal(key, portalID, value)
	r := PortalResult{Panel: p}
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

// SpawnResult is the page after a change of the flatpark-spawn panel, with
// when it takes effect. Code says what went wrong, for the page to put
// into words: conflict (a file changed outside; reloaded, nothing written),
// layout (config.yaml is written in a way that cannot be changed
// automatically), invalid (config.yaml cannot be read), permission
// (config.yaml was changed, the talk-name was not), or "" with Error.
type SpawnResult struct {
	Detail *core.Detail      `json:"detail"`
	Effect *core.SpawnEffect `json:"effect,omitempty"`
	Error  string            `json:"error,omitempty"`
	Code   string            `json:"code,omitempty"`
}

// SetSpawn makes a change of the flatpark-spawn panel (config.yaml, and
// for a change of the level the app's talk-name).
func (s *Service) SetSpawn(key string, e core.SpawnEdit) SpawnResult {
	d, eff, err := s.m.SetSpawn(key, e)
	r := SpawnResult{Detail: d, Effect: eff}
	if err == nil {
		return r
	}
	r.Error = err.Error()
	var pe *core.PermissionError
	switch {
	case errors.Is(err, core.ErrConflict):
		r.Code = "conflict"
	case errors.Is(err, spawnconf.ErrLayout):
		r.Code = "layout"
	case errors.Is(err, spawnconf.ErrInvalidFile):
		r.Code = "invalid"
	case errors.As(err, &pe):
		r.Code = "permission"
	}
	return r
}

// PreviewSpawn says what a change would do (whether it grants the
// talk-name, which the page asks about first), writing nothing.
func (s *Service) PreviewSpawn(key string, e core.SpawnEdit) (core.SpawnPreview, error) {
	return s.m.PreviewSpawn(key, e)
}

// Route previews where a command goes.
func (s *Service) Route(key string, q core.RouteQuery) (core.RouteResult, error) {
	return s.m.Route(key, q)
}

// Refresh is what the page reloads when the window regains focus.
type Refresh struct {
	List []core.AppRow `json:"list"`
	// Changed are the files of the shown page that changed on disk; the
	// page is then Detail, read again.
	Changed []string     `json:"changed,omitempty"`
	Detail  *core.Detail `json:"detail,omitempty"`
}

// Focus rescans the apps and, when a file of the shown page changed, reads
// the page again.
func (s *Service) Focus(key string) Refresh {
	s.m.Rescan()
	r := Refresh{List: s.m.List()}
	if key == "" {
		return r
	}
	if r.Changed = s.m.Changed(key); len(r.Changed) > 0 {
		r.Detail, _ = s.m.Detail(key)
	}
	return r
}

// Icon is an app's icon as a data: URL ("" none).
func (s *Service) Icon(key string) string {
	p := s.m.IconPath(key)
	if p == "" {
		return ""
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Size() > 1<<20 {
		return ""
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	mime := "image/png"
	switch strings.ToLower(filepath.Ext(p)) {
	case ".svg", ".svgz":
		mime = "image/svg+xml"
		if strings.HasSuffix(p, ".svgz") {
			return "" // gzip; WebKit does not unpack it in a data: URL
		}
	case ".xpm":
		return ""
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// Open opens a documentation link (https) or the app's page in the
// software centre (appstream:).
func (s *Service) Open(url string) error {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "appstream:") {
		return fmt.Errorf("not opening %q", url)
	}
	if s.OpenURL == nil {
		return errors.New("no browser")
	}
	return s.OpenURL(url)
}

// AppArg is the value of --app in a command line (a second launch's).
func AppArg(args []string) string {
	for i, a := range args {
		if v, ok := strings.CutPrefix(a, "--app="); ok {
			return v
		}
		if (a == "--app" || a == "-app") && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// AppDisk is an app's Disk tab; start begins the measurements that run
// without asking. The page asks again while Running.
func (s *Service) AppDisk(key string, start bool) (*core.AppDisk, error) {
	return s.m.AppDisk(key, start)
}

// GlobalDisk is the global Disk tab.
func (s *Service) GlobalDisk(start bool) *core.GlobalDisk { return s.m.GlobalDiskPage(start) }

// DiskMeasure measures one directory an app may reach, on request.
func (s *Service) DiskMeasure(key, path string) (*core.AppDisk, error) {
	return s.m.DiskMeasure(key, path)
}

// DiskRefresh measures a Disk tab again (key "global": the global one).
func (s *Service) DiskRefresh(key string) error { return s.m.DiskRefresh(key) }

// OpenDir shows a data directory of ~/.var/app in the file manager.
func (s *Service) OpenDir(path string) error {
	p, err := s.m.OpenablePath(path)
	if err != nil {
		return err
	}
	if s.OpenDirectory == nil {
		return errors.New("no file manager")
	}
	return s.OpenDirectory(p)
}

// Management is the management profile's state.
func (s *Service) Management() core.Management { return s.m.Management() }

// ManagementResult is the profile after a change.
type ManagementResult struct {
	Management core.Management `json:"management"`
	Error      string          `json:"error,omitempty"`
	Conflict   bool            `json:"conflict,omitempty"`
}

// SetManagement turns the management profile on or off (in the manager's
// own override; it takes effect at the next start).
func (s *Service) SetManagement(on bool, revision string) ManagementResult {
	mg, err := s.m.SetManagement(on, revision)
	r := ManagementResult{Management: mg}
	if err != nil {
		r.Error, r.Conflict = err.Error(), errors.Is(err, core.ErrConflict)
	}
	return r
}

// UninstallInfo is the uninstall dialog's data.
func (s *Service) UninstallInfo(key string) (*core.UninstallInfo, error) {
	return s.m.UninstallInfo(key)
}

// UninstallReply is what an uninstall did, with the list afterwards. Code
// is self or management when it was refused before running anything.
type UninstallReply struct {
	*core.UninstallResult
	List  []core.AppRow `json:"list,omitempty"`
	Error string        `json:"error,omitempty"`
	Code  string        `json:"code,omitempty"`
}

// Uninstall runs the host's flatpak uninstall (deleteData: with
// --delete-data) and rescans.
func (s *Service) Uninstall(key string, deleteData bool) UninstallReply {
	r, err := s.m.Uninstall(context.Background(), key, deleteData)
	rep := UninstallReply{UninstallResult: r}
	switch {
	case errors.Is(err, core.ErrSelf):
		rep.Code = "self"
	case errors.Is(err, core.ErrNoManagement):
		rep.Code = "management"
	}
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	if r.Error != "" {
		rep.Error = r.Error
	}
	rep.List = s.m.List()
	return rep
}
