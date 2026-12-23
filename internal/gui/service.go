// Package gui is the window: a Wails v3 front end (wired up in the main
// package, gui_on.go, since Wails needs cgo; the page is assets/) over
// internal/core. The Service the page calls lives here without Wails so it
// is built and tested with the core packages; it only passes calls through
// to core.Parkland and turns errors into values the page can show.
package gui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/flatpark/gate/gateconf"

	"github.com/flatpark/parkland/internal/core"
	"github.com/flatpark/parkland/internal/keyfile"
	"github.com/flatpark/parkland/internal/portal"
	"github.com/flatpark/parkland/locales"
)

// AppID is the Flatpak id; it is also the single-instance bus name's
// prefix, which a Flatpak app may own without extra permissions.
const AppID = "org.flatpark.Parkland"

// Service is what the page calls.
type Service struct {
	p       *core.Parkland
	version string
	lang    string
	// OpenURL opens a link outside (the Wails browser manager).
	OpenURL func(string) error
	// ConfigDir keeps Parkland's own state (intro-seen, settings.json).
	ConfigDir string
	// Spawn starts a new Parkland (Restart); the Flatpak portal's Spawn
	// inside the sandbox, a detached process outside. Quit closes this
	// one (set by the window).
	Spawn func(argv []string) error
	Quit  func()
	// OpenDirectory opens a directory in the file manager
	// (portal.OpenDirectory; the window sets one that passes an activation
	// token, tests replace it).
	OpenDirectory func(string) error
	// CopyText puts text on the clipboard; SaveAs asks where to save a
	// file named name (through the file chooser portal in the sandbox) and
	// returns its path, "" when cancelled (both set by the window).
	CopyText func(string) error
	SaveAs   func(name string) (string, error)

	mu    sync.Mutex
	start string // the page to open first, from --app
}

// NewService wraps a core.Parkland; start is an app id, row key or "global".
func NewService(p *core.Parkland, version, start string) *Service {
	dir, _ := os.UserConfigDir()
	s := &Service{p: p, version: version, lang: Lang(os.Getenv), ConfigDir: filepath.Join(dir, "parkland"),
		OpenDirectory: func(p string) error { return portal.OpenDirectory("", p, "") },
		Spawn:         spawn}
	s.SetStart(start)
	return s
}

// Lang is the UI language for a system locale: en (the source language)
// plus every locale file under locales/ (locales.Codes). FPM_LANG
// wins when it names a supported language. Otherwise the candidates of
// LANGUAGE/LC_ALL/LC_MESSAGES/LANG (keyfile.LanguageNames) are tried in
// order, each first as an exact code (pt_BR.UTF-8 → pt-BR), then by its
// language part (pt_BR → pt); en when none matches.
func Lang(getenv func(string) string) string { return langIn(getenv, locales.Codes()) }

// langIn is Lang with the supported language codes given (tests try their
// own list).
func langIn(getenv func(string) string, codes []string) string {
	if l := getenv("FPM_LANG"); l != "" {
		if c := locales.Match(l, codes); c != "" {
			return c
		}
	}
	for _, n := range keyfile.LanguageNames(getenv) {
		if c := locales.Match(n, codes); c != "" {
			return c
		}
	}
	return locales.Source
}

// SettingsKey is Parkland's own Settings page as a start page (--app
// settings, what a restart from that page reopens).
const SettingsKey = "settings"

// SetStart picks the page to show (a second launch with --app).
func (s *Service) SetStart(idOrKey string) string {
	key := ""
	switch {
	case idOrKey == core.GlobalKey, idOrKey == SettingsKey:
		key = idOrKey
	case idOrKey != "":
		if key = s.p.Resolve(idOrKey); key == "" {
			s.p.Rescan()
			key = s.p.Resolve(idOrKey)
		}
	}
	s.mu.Lock()
	s.start = key
	s.mu.Unlock()
	return key
}

// Env is what the page needs once.
type Env struct {
	Version string `json:"version"`
	// Lang is the page's language: Prefs.Lang, else SystemLang.
	Lang       string `json:"lang"`
	SystemLang string `json:"system_lang"`
	// Languages are the languages the settings offer: en and every locale
	// file, each with its own name (locales.List).
	Languages      []locales.Lang `json:"languages"`
	Prefs          Prefs          `json:"prefs"`
	FlatpakVersion string         `json:"flatpak_version"`
	InSandbox      bool           `json:"in_sandbox"`
	IntroSeen      bool           `json:"intro_seen"`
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
	prefs := s.prefs()
	lang := s.lang
	if prefs.Lang != "" {
		lang = prefs.Lang
	}
	return Env{Version: s.version, Lang: lang, SystemLang: s.lang, Languages: locales.List(), Prefs: prefs,
		FlatpakVersion: s.p.FlatpakVersion(), InSandbox: sandbox == nil,
		IntroSeen: err == nil, Start: start, Problems: s.p.Problems()}
}

// IntroSeen records that the intro page was shown.
func (s *Service) IntroSeen() error {
	if err := os.MkdirAll(s.ConfigDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.introFile(), nil, 0o644)
}

// List is the app list.
func (s *Service) List() []core.AppRow { return s.p.List() }

// PermissionIndex is what the list's permission filter matches against:
// every permission and the apps that have it or asked for it.
func (s *Service) PermissionIndex() *core.PermIndex { return s.p.PermissionIndex() }

// Detail is a page.
func (s *Service) Detail(key string) (*core.Detail, error) { return s.p.Detail(key) }

// ListPath lists the host directory a typed filesystem path is in, for
// its completion.
func (s *Service) ListPath(dir string) core.PathList { return s.p.ListPath(dir) }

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
func (s *Service) Apply(key string, e core.Edit) Result { return result(s.p.Apply(key, e)) }

// PreviewResult is what a layer edit of the global page would do, or why
// it cannot be made (Conflict: the page is stale; Broken: the global
// override cannot be read, RecoverGlobal moves it aside).
type PreviewResult struct {
	Preview  *core.GlobalPreview `json:"preview,omitempty"`
	Error    string              `json:"error,omitempty"`
	Conflict bool                `json:"conflict,omitempty"`
	Broken   bool                `json:"broken,omitempty"`
}

// PreviewGlobal says what a layer edit (Op "layer") of the global page
// would do to every app, writing nothing.
func (s *Service) PreviewGlobal(e core.Edit) PreviewResult {
	pv, err := s.p.PreviewGlobal(e)
	r := PreviewResult{Preview: pv}
	if err != nil {
		r.Error = err.Error()
		r.Conflict = errors.Is(err, core.ErrConflict)
		r.Broken = errors.Is(err, core.ErrGlobalBroken)
	}
	return r
}

// UndoGlobal undoes the last layer edit (or ClearGlobalDenies) of the
// global page; Conflict: a file it wrote changed since, nothing undone.
func (s *Service) UndoGlobal() Result { return result(s.p.UndoGlobal()) }

// BatchResult is a batch edit's preview or outcome, with the app list
// after it (ApplyBatch, UndoBatch); Conflict: an override changed since
// the preview, nothing was written.
type BatchResult struct {
	Preview  *core.BatchPreview `json:"preview,omitempty"`
	List     []core.AppRow      `json:"list,omitempty"`
	Error    string             `json:"error,omitempty"`
	Conflict bool               `json:"conflict,omitempty"`
}

func (s *Service) batchResult(pv *core.BatchPreview, err error, list bool) BatchResult {
	r := BatchResult{Preview: pv}
	if err != nil {
		r.Error = err.Error()
		r.Conflict = errors.Is(err, core.ErrConflict)
	}
	if list {
		r.List = s.p.List()
	}
	return r
}

// PreviewBatch says what a batch edit of the advanced filter would do.
func (s *Service) PreviewBatch(b core.Batch) BatchResult {
	pv, err := s.p.PreviewBatch(b)
	return s.batchResult(pv, err, false)
}

// ApplyBatch writes a batch edit into the chosen apps' overrides.
func (s *Service) ApplyBatch(b core.Batch) BatchResult {
	pv, err := s.p.ApplyBatch(b)
	return s.batchResult(pv, err, true)
}

// UndoBatch takes the last batch (or global edit) back.
func (s *Service) UndoBatch() BatchResult { return s.batchResult(nil, s.p.UndoBatch(), true) }

// ClearGlobalDenies removes every deny entry from the global override.
func (s *Service) ClearGlobalDenies(revision string) Result {
	return result(s.p.ClearGlobalDenies(revision))
}

// RecoverGlobal moves a global override flatpak cannot read aside.
func (s *Service) RecoverGlobal(revision string) Result { return result(s.p.RecoverGlobal(revision)) }

// ExemptFromGlobal gives the app back what the user global override takes
// away from it (the items named, or all of them), in its own override.
func (s *Service) ExemptFromGlobal(key string, refs []core.ItemRef, revision string) Result {
	return result(s.p.ExemptFromGlobal(key, refs, revision))
}

// SetOption turns a FlatPark suggestion on or off. Below: the suggestion
// is given by a lower layer and cannot be turned off here.
func (s *Service) SetOption(key, slug string, on bool, revision string) OptionResult {
	d, err := s.p.SetOption(key, slug, on, revision)
	return OptionResult{Result: result(d, err), Below: errors.Is(err, core.ErrProvidedBelow)}
}

// OptionResult is a page after SetOption.
type OptionResult struct {
	Result
	Below bool `json:"below,omitempty"`
}

// SetMise switches mise on or off for an app.
func (s *Service) SetMise(key string, on bool, revision string) Result {
	return result(s.p.SetMise(key, on, revision))
}

// MiseStart starts a change of an app's mise tools (management mode);
// MiseJob follows it. Code: management, mise-off, busy.
func (s *Service) MiseStart(key string, op core.MiseOp) MiseReply {
	j, err := s.p.MiseStart(key, op)
	rep := MiseReply{Job: j}
	if err != nil {
		rep.Error = err.Error()
		switch {
		case errors.Is(err, core.ErrNoManagement):
			rep.Code = "management"
		case errors.Is(err, core.ErrMiseOff):
			rep.Code = "mise-off"
		case errors.Is(err, core.ErrMiseBusy):
			rep.Code = "busy"
		}
	}
	return rep
}

// MiseReply is MiseStart's answer.
type MiseReply struct {
	Job   *core.MiseJob `json:"job,omitempty"`
	Error string        `json:"error,omitempty"`
	Code  string        `json:"code,omitempty"`
}

// MiseConfigFile reads one of an app's mise config files for the preview
// (Code management: it is outside the sandbox's view).
func (s *Service) MiseConfigFile(key, path string) MiseFileReply {
	c, err := s.p.MiseConfigFile(key, path)
	r := MiseFileReply{Content: c}
	if err != nil {
		r.Error = err.Error()
		if errors.Is(err, core.ErrNoManagement) {
			r.Code = "management"
		}
	}
	return r
}

// MiseFileReply is a config file's content, or why it cannot be read.
type MiseFileReply struct {
	Content string `json:"content"`
	Error   string `json:"error,omitempty"`
	Code    string `json:"code,omitempty"`
}

// MiseJob is an app's last change of its mise tools, running or done.
func (s *Service) MiseJob(key string) *core.MiseJob { return s.p.MiseJobOf(key) }

// Reset restores an app's (or the global page's) defaults.
func (s *Service) Reset(key string) Result { return result(s.p.Reset(key)) }

// Launch starts an app on the host (management mode).
func (s *Service) Launch(key string) error { return s.p.Launch(key) }

// RestartApp stops an app and starts it again (management mode).
func (s *Service) RestartApp(key string) error { return s.p.RestartApp(key) }

// PortalResult is the portal panel after a change.
type PortalResult struct {
	Panel *core.PortalPanel `json:"panel"`
	Error string            `json:"error,omitempty"`
}

// SetPortal stores a portal permission.
func (s *Service) SetPortal(key, portalID, value string) PortalResult {
	p, err := s.p.SetPortal(key, portalID, value)
	r := PortalResult{Panel: p}
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

// GateResult is the page after a change of the gate panel, with
// when it takes effect. Code says what went wrong, for the page to put
// into words: conflict (a file changed outside; reloaded, nothing written),
// layout (config.yaml is written in a way that cannot be changed
// automatically), invalid (config.yaml cannot be read), no-payload
// (nothing to switch on with), or "" with Error.
type GateResult struct {
	Detail *core.Detail     `json:"detail"`
	Effect *core.GateEffect `json:"effect,omitempty"`
	Error  string           `json:"error,omitempty"`
	Code   string           `json:"code,omitempty"`
}

// SetGate makes a change of the gate panel: the switch (the
// app's override), config.yaml, the payloads below ROOT.
func (s *Service) SetGate(key string, e core.GateEdit) GateResult {
	d, eff, err := s.p.SetGate(key, e)
	r := GateResult{Detail: d, Effect: eff}
	if err == nil {
		return r
	}
	r.Error = err.Error()
	switch {
	case errors.Is(err, core.ErrConflict):
		r.Code = "conflict"
	case errors.Is(err, gateconf.ErrLayout):
		r.Code = "layout"
	case errors.Is(err, gateconf.ErrInvalidFile):
		r.Code = "invalid"
	case errors.Is(err, core.ErrNoPayload):
		r.Code = "no-payload"
	}
	return r
}

// PreviewGate says what switching on or a level would add to the app's
// override (the talk-name, home and /tmp at full), which the page asks about
// first; it writes nothing.
func (s *Service) PreviewGate(key string, e core.GateEdit) (core.GatePreview, error) {
	return s.p.PreviewGate(key, e)
}

// Route previews where a command goes.
func (s *Service) Route(key string, q core.RouteQuery) (core.RouteResult, error) {
	return s.p.Route(key, q)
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
	s.p.Rescan()
	r := Refresh{List: s.p.List()}
	if key == "" {
		return r
	}
	if r.Changed = s.p.Changed(key); len(r.Changed) > 0 {
		r.Detail, _ = s.p.Detail(key)
	}
	return r
}

// Icon is an app's icon as a data: URL ("" none).
func (s *Service) Icon(key string) string {
	p := s.p.IconPath(key)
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

// Export is the export script (the global page's Export tab).
func (s *Service) Export(o core.ExportOptions) *core.ExportResult { return s.p.Export(o) }

// Copy puts text on the clipboard.
func (s *Service) Copy(text string) error {
	if s.CopyText == nil {
		return errors.New("no clipboard")
	}
	return s.CopyText(text)
}

// SaveScript asks where to save the export script and writes it there
// (executable); "" when the user cancelled.
func (s *Service) SaveScript(text string) (string, error) {
	if s.SaveAs == nil {
		return "", errors.New("no file chooser")
	}
	path, err := s.SaveAs("parkland-export.sh")
	if err != nil || path == "" {
		return "", err
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		return "", err
	}
	return path, nil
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
	return s.p.AppDisk(key, start)
}

// GlobalDisk is the global Disk tab.
func (s *Service) GlobalDisk(start bool) *core.GlobalDisk { return s.p.GlobalDiskPage(start) }

// DiskMeasure measures one directory an app may reach, on request.
func (s *Service) DiskMeasure(key, path string) (*core.AppDisk, error) {
	return s.p.DiskMeasure(key, path)
}

// DiskRefresh measures a Disk tab again (key "global": the global one).
func (s *Service) DiskRefresh(key string) error { return s.p.DiskRefresh(key) }

// OpenDir shows a data directory of ~/.var/app in the file manager.
func (s *Service) OpenDir(path string) error {
	p, err := s.p.OpenablePath(path)
	if err != nil {
		return err
	}
	if s.OpenDirectory == nil {
		return errors.New("no file manager")
	}
	return s.OpenDirectory(p)
}

// DeleteReply is what a delete action of the Disk tabs did. Code is
// management when it was refused for want of the mode.
type DeleteReply struct {
	Results []core.HostResult `json:"results,omitempty"`
	OK      bool              `json:"ok"`
	Error   string            `json:"error,omitempty"`
	Code    string            `json:"code,omitempty"`
}

func deleteReply(results []core.HostResult, err error) DeleteReply {
	r := DeleteReply{Results: results, OK: err == nil}
	for _, x := range results {
		if !x.OK {
			r.OK = false
			if r.Error == "" {
				r.Error = x.Error
			}
		}
	}
	if err != nil {
		r.Error = err.Error()
		if errors.Is(err, core.ErrNoManagement) {
			r.Code = "management"
		}
	}
	return r
}

// DeleteData deletes a directory of ~/.var/app (an app's data, or left
// over), or with cacheOnly its cache.
func (s *Service) DeleteData(path string, cacheOnly bool) DeleteReply {
	r, err := s.p.DeleteData(context.Background(), path, cacheOnly)
	if err != nil {
		return deleteReply(nil, err)
	}
	return deleteReply([]core.HostResult{*r}, nil)
}

// DeleteStaleOverrides deletes the user overrides of apps that are not
// installed (by path, as the global Disk tab lists them).
func (s *Service) DeleteStaleOverrides(paths []string) DeleteReply {
	return deleteReply(nil, s.p.DeleteStaleOverrides(paths))
}

// RemoveRuntimes uninstalls unused runtimes (by their directory).
func (s *Service) RemoveRuntimes(paths []string) DeleteReply {
	r, err := s.p.RemoveRuntimes(context.Background(), paths)
	if err != nil {
		return deleteReply(nil, err)
	}
	return deleteReply(r.Results, nil)
}

// PinRuntime pins a runtime (by its directory) or takes its pins away.
func (s *Service) PinRuntime(path string, pin bool) DeleteReply {
	r, err := s.p.PinRuntime(context.Background(), path, pin)
	if err != nil {
		return deleteReply(nil, err)
	}
	return deleteReply([]core.HostResult{*r}, nil)
}

// Remotes lists every installation's remotes (the global Remotes tab).
func (s *Service) Remotes() *core.Remotes { return s.p.Remotes(context.Background()) }

// hostReply is a remote action's reply: one host command or a refusal.
func hostReply(r *core.HostResult, err error) DeleteReply {
	if err != nil {
		return deleteReply(nil, err)
	}
	return deleteReply([]core.HostResult{*r}, nil)
}

// AddRemote adds a remote to an installation (by its path).
func (s *Service) AddRemote(a core.RemoteAdd) DeleteReply {
	return hostReply(s.p.AddRemote(context.Background(), a))
}

// DeleteRemote deletes a remote; Flathub and FlatPark are refused.
func (s *Service) DeleteRemote(install, name string) DeleteReply {
	return hostReply(s.p.DeleteRemote(context.Background(), install, name))
}

// SetRemoteEnabled enables or disables a remote; Flathub and FlatPark
// are not disabled.
func (s *Service) SetRemoteEnabled(install, name string, on bool) DeleteReply {
	return hostReply(s.p.SetRemoteEnabled(context.Background(), install, name, on))
}

// Management is the management mode's state.
func (s *Service) Management() core.Management { return s.p.Management() }

// ManagementResult is the mode after a change.
type ManagementResult struct {
	Management core.Management `json:"management"`
	Error      string          `json:"error,omitempty"`
	Conflict   bool            `json:"conflict,omitempty"`
}

// SetManagement turns the management mode on or off (in Parkland's
// own override; it takes effect at the next start).
func (s *Service) SetManagement(on bool, revision string) ManagementResult {
	mg, err := s.p.SetManagement(on, revision)
	r := ManagementResult{Management: mg}
	if err != nil {
		r.Error, r.Conflict = err.Error(), errors.Is(err, core.ErrConflict)
	}
	return r
}

// Restart starts a new Parkland on page start (a key, "global",
// "settings" or "") and quits this one. The management mode is a
// permission of Parkland's own sandbox, so it only takes effect in a new
// one. The new process waits for this one's single-instance name
// (--restarted) before it opens its window.
func (s *Service) Restart(start string) error {
	if s.Spawn == nil || s.Quit == nil {
		return errNoRestart
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	argv := []string{exe, "--restarted"}
	if start != "" {
		argv = append(argv, "--app", start)
	}
	if err := s.Spawn(argv); err != nil {
		return err
	}
	// After the call has answered the page.
	go s.Quit()
	return nil
}

// spawn starts a new Parkland: in a new sandbox through the Flatpak
// portal (which reads Parkland's override again), or outside Flatpak as a
// process of its own session that outlives this one.
func spawn(argv []string) error {
	if _, err := os.Stat("/.flatpak-info"); err == nil {
		return portal.Spawn("", argv)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// UninstallInfo is the uninstall dialog's data.
func (s *Service) UninstallInfo(key string) (*core.UninstallInfo, error) {
	return s.p.UninstallInfo(key)
}

// UninstallReply is what an uninstall did, with the list afterwards. Code
// is self or management when it was refused before running anything.
type UninstallReply struct {
	*core.UninstallResult
	List  []core.AppRow `json:"list,omitempty"`
	Error string        `json:"error,omitempty"`
	Code  string        `json:"code,omitempty"`
}

// Uninstall runs the host's flatpak uninstall (DeleteData: with
// --delete-data), rescans, and deletes the app's user override and
// gate settings when asked and it is gone everywhere.
func (s *Service) Uninstall(key string, opt core.UninstallOptions) UninstallReply {
	r, err := s.p.Uninstall(context.Background(), key, opt)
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
	rep.List = s.p.List()
	return rep
}
