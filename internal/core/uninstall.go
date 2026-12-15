package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/keyfile"
	"github.com/flatpark/parkland/internal/perms"
)

// Uninstalling an app (DESIGN.md, 卸载): the host's flatpak does it,
// through `flatpak-spawn --host`, which needs the talk-name
// org.freedesktop.Flatpak — the management mode. Parkland turns the
// mode on by writing that talk-name into its own user override (the
// same writer as every other edit); it takes effect when Parkland
// restarts.

// SelfID is Parkland's own app id.
const SelfID = "org.flatpark.Parkland"

// Runner runs a host command and returns its combined output and exit
// code (tests inject one; nothing is ever run for real there).
type Runner func(ctx context.Context, argv []string) (output string, code int, err error)

// ExecRunner runs argv as a process.
func ExecRunner(ctx context.Context, argv []string) (string, int, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out.String(), ee.ExitCode(), nil
	}
	if err != nil {
		return out.String(), -1, err
	}
	return out.String(), 0, nil
}

// InstallationFlag is how flatpak's command line names an installation:
// --user, --system, or --installation=<id> for one of installations.d.
func InstallationFlag(in installs.Installation) string {
	switch in.Kind {
	case installs.KindUser:
		return "--user"
	case installs.KindSystemDefault:
		return "--system"
	}
	return "--installation=" + in.ID
}

// UninstallCommand is the command that uninstalls app a (with its data in
// ~/.var/app when deleteData), as run from inside the sandbox.
func UninstallCommand(a *installs.App, deleteData bool) []string {
	argv := []string{"flatpak-spawn", "--host", "flatpak", "uninstall", "-y", "--noninteractive"}
	if deleteData {
		argv = append(argv, "--delete-data")
	}
	return append(argv, InstallationFlag(a.Installation), a.Ref())
}

// Management is the state of the management mode.
type Management struct {
	// Active: the running Parkland has the talk-name (it can run host
	// commands now).
	Active bool `json:"active"`
	// Requested: Parkland's own user override grants it (in effect from
	// the next start; Active and !Requested: off after a restart, or given
	// by another layer).
	Requested bool `json:"requested"`
	// InSandbox: false when Parkland runs outside Flatpak (host commands
	// then run directly, no mode needed).
	InSandbox bool `json:"in_sandbox"`
	// OverridePath is Parkland's own user override.
	OverridePath string `json:"override_path"`
	Revision     string `json:"revision"`
	// Restart: Requested differs from Active; restart Parkland.
	Restart bool `json:"restart,omitempty"`
}

// sandboxTalksToFlatpak reads the sandbox's /.flatpak-info: whether its
// session bus policy (what flatpak's D-Bus proxy enforces) lets the app
// talk to org.freedesktop.Flatpak.
func sandboxTalksToFlatpak(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	ctx, _, err := perms.ParseMetadata(data)
	if err != nil {
		// /.flatpak-info is not a full metadata file everywhere; fall back
		// to the group itself.
		kf, kerr := keyfile.Parse(data)
		if kerr != nil {
			return false
		}
		v, _ := kf.String("Session Bus Policy", FlatpakTalkName)
		return v == "talk" || v == "own"
	}
	return hasTalkName(ctx)
}

// selfStack is Parkland's own permissions (the sandbox's metadata, so
// the manifest layer is what /.flatpak-info says the app was built with).
func (p *Parkland) selfStack() *perms.Stack {
	meta := ""
	if a, err := p.find(SelfID); err == nil {
		meta = a.MetadataPath
	}
	return perms.LoadStack(SelfID, meta, false, p.paths)
}

// Management says whether the management mode is on.
func (p *Parkland) Management() Management {
	path := p.paths.UserAppOverridePath(SelfID)
	mg := Management{InSandbox: p.env.InSandbox, OverridePath: path, Revision: fingerprint(path)}
	if p.env.InSandbox {
		mg.Active = sandboxTalksToFlatpak(p.selfInfo)
	} else {
		mg.Active = true
	}
	if l := p.selfStack().Layers[perms.LayerUserApp]; l.Context != nil {
		v := l.Context.StateOf(perms.Item{Kind: perms.KindSessionBus, Name: FlatpakTalkName}).Value
		mg.Requested = v == "talk" || v == "own"
	}
	mg.Restart = p.env.InSandbox && mg.Active != mg.Requested
	return mg
}

// SetManagement turns the management mode on (the talk-name in the
// Parkland's own user override) or off (that entry deleted). revision is
// Management.Revision as shown.
func (p *Parkland) SetManagement(on bool, revision string) (Management, error) {
	path := p.paths.UserAppOverridePath(SelfID)
	if fingerprint(path) != revision {
		return p.Management(), ErrConflict
	}
	st := p.selfStack()
	user := st.Layers[perms.LayerUserApp]
	if user.Err != nil {
		return p.Management(), user.Err
	}
	it := perms.Item{Kind: perms.KindSessionBus, Name: FlatpakTalkName}
	var plan perms.Plan
	if on {
		plan.Flags = []string{"--talk-name=" + FlatpakTalkName}
	} else if user.Context != nil && user.Context.StateOf(it).Present {
		plan.Drops = []perms.Item{it}
	}
	if !plan.Empty() {
		data, err := st.ApplyUser(plan)
		if err != nil {
			return p.Management(), err
		}
		if err := perms.WriteOverride(path, data); err != nil {
			return p.Management(), err
		}
	}
	return p.Management(), nil
}

// UninstallInfo is what the uninstall dialog shows.
type UninstallInfo struct {
	Key          string `json:"key"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Ref          string `json:"ref"`
	Installation string `json:"installation"`
	InstallKind  string `json:"install_kind"`
	// Self: Parkland itself, which cannot uninstall itself.
	Self bool `json:"self,omitempty"`
	// DataPath is ~/.var/app/<id>; DataExists whether it is there.
	DataPath   string     `json:"data_path"`
	DataExists bool       `json:"data_exists"`
	Data       Measured   `json:"data"`
	Running    bool       `json:"running,omitempty"`
	Management Management `json:"management"`
	// Command is what runs without and with --delete-data.
	Command           []string `json:"command"`
	CommandDeleteData []string `json:"command_delete_data"`
	// Last: no other installation or branch has the app, so what applies
	// to every one of them (its user override, flatpark-spawn's settings)
	// can go with it. Override is the app's user override ("" none),
	// Parked its parked entries (those go anyway). Spawn is what
	// flatpark-spawn keeps for the app, nil nothing.
	Last     bool         `json:"last"`
	Override string       `json:"override,omitempty"`
	Parked   int          `json:"parked,omitempty"`
	Spawn    *SpawnUnused `json:"spawn,omitempty"`
}

// UninstallOptions are the uninstall dialog's choices. DeleteOverride and
// DeleteSpawn apply only once the app is gone from every installation
// (UninstallInfo.Last).
type UninstallOptions struct {
	DeleteData     bool `json:"delete_data"`
	DeleteOverride bool `json:"delete_override"`
	DeleteSpawn    bool `json:"delete_spawn"`
}

// ErrSelf: Parkland does not uninstall itself.
var ErrSelf = errors.New("Parkland does not uninstall itself; use a software centre or flatpak uninstall")

// ErrNoManagement: uninstalling, deleting and measuring on the host need
// the management mode.
var ErrNoManagement = errors.New("this needs management mode (talk-name org.freedesktop.Flatpak)")

// UninstallInfo is the dialog's data; the data directory is measured in
// the background (asked again while it runs).
func (p *Parkland) UninstallInfo(key string) (*UninstallInfo, error) {
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	data := filepath.Join(p.varApp(), a.ID)
	u := &UninstallInfo{Key: rowKey(a), ID: a.ID, Name: a.Name, Ref: a.Ref(), Installation: a.Installation.Name(),
		InstallKind: "system", Self: a.ID == SelfID, DataPath: data, Management: p.Management(),
		Command: UninstallCommand(a, false), CommandDeleteData: UninstallCommand(a, true)}
	if a.Installation.IsUser() {
		u.InstallKind = "user"
	}
	if _, err := os.Stat(data); err == nil {
		u.DataExists = true
		p.disk.Start(data, p.dataOptions())
		u.Data = measured(data, p.disk.Get(data))
		u.Data.Children = nil
	}
	running, _ := p.runningApps()
	u.Running = running[a.ID]
	u.Last = true
	p.mu.Lock()
	for _, o := range p.allApps {
		if o.ID == a.ID && (rowKey(o) != u.Key || o.Ref() != a.Ref()) {
			u.Last = false
		}
	}
	p.mu.Unlock()
	if path := p.paths.UserAppOverridePath(a.ID); fileExists(path) {
		u.Override = path
	}
	u.Parked = len(p.parked(a.ID))
	if a.ID != SelfID {
		if sk, ok := p.spawnKept(p.loadSpawn().cfg, a.ID); ok {
			u.Spawn = &sk
		}
	}
	return u, nil
}

// UninstallResult is what an uninstall did.
type UninstallResult struct {
	Command []string `json:"command"`
	Output  string   `json:"output"`
	Code    int      `json:"code"`
	OK      bool     `json:"ok"`
	Error   string   `json:"error,omitempty"`
	// Next is the row to show afterwards ("" none left).
	Next string `json:"next,omitempty"`
	// Removed: what was deleted after the app (its override,
	// flatpark-spawn's settings); CleanError why some of it was not.
	// Kept: the app is still installed elsewhere, so they were kept.
	Removed    []string `json:"removed,omitempty"`
	CleanError string   `json:"clean_error,omitempty"`
	Kept       bool     `json:"kept,omitempty"`
}

// Uninstall runs the host's flatpak uninstall for an app and rescans.
func (p *Parkland) Uninstall(ctx context.Context, key string, opt UninstallOptions) (*UninstallResult, error) {
	deleteData := opt.DeleteData
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	if a.ID == SelfID {
		return nil, ErrSelf
	}
	if !p.Management().Active {
		return nil, ErrNoManagement
	}
	argv := UninstallCommand(a, deleteData)
	if !p.env.InSandbox {
		argv = argv[2:] // outside a sandbox the host's flatpak is ours
	}
	run := p.run
	if run == nil {
		run = ExecRunner
	}
	before := p.List()
	r := &UninstallResult{Command: argv}
	out, code, err := run(ctx, argv)
	r.Output, r.Code, r.OK = out, code, err == nil && code == 0
	if err != nil {
		r.Error = err.Error()
	} else if code != 0 {
		r.Error = fmt.Sprintf("exit status %d", code)
	}
	p.Rescan()
	if r.OK {
		p.dropParked(a.ID)
		if opt.DeleteOverride || opt.DeleteSpawn {
			r.Removed, r.Kept = p.cleanUninstalled(a.ID, opt, r)
		}
	}
	if deleteData {
		p.disk.Forget(filepath.Join(p.varApp(), a.ID), p.varApp())
	}
	r.Next = nextRow(before, p.List(), rowKey(a))
	return r, nil
}

// cleanUninstalled deletes, after an uninstall, what applied to the app in
// every installation, once it is gone from all of them: what
// flatpark-spawn kept (first: it edits the override), then the user
// override. kept: the app is still installed, nothing was deleted.
func (p *Parkland) cleanUninstalled(id string, opt UninstallOptions, r *UninstallResult) (removed []string, kept bool) {
	if p.installedIDs()[id] {
		return nil, true
	}
	var errs []error
	if opt.DeleteSpawn {
		rm, err := p.removeSpawnKept([]string{id}, "")
		removed = append(removed, rm...)
		if err != nil {
			errs = append(errs, err)
		}
	}
	if opt.DeleteOverride {
		path := p.paths.UserAppOverridePath(id)
		if fileExists(path) {
			if err := perms.ResetOverride(path); err != nil {
				errs = append(errs, err)
			} else {
				removed = append(removed, path)
			}
		}
		// What switching on deployed is of no use without the override.
		if !opt.DeleteSpawn {
			p.spawnDeploy().RemoveAppDir(id)
		}
	}
	if err := errors.Join(errs...); err != nil {
		r.CleanError = err.Error()
	}
	return removed, false
}

// nextRow picks the row after key in the old list that is still there
// (else the one before, else the first).
func nextRow(before, after []AppRow, key string) string {
	still := map[string]bool{}
	for _, r := range after {
		still[r.Key] = true
	}
	if still[key] {
		return key
	}
	idx := -1
	for i, r := range before {
		if r.Key == key {
			idx = i
		}
	}
	for i := idx + 1; idx >= 0 && i < len(before); i++ {
		if still[before[i].Key] {
			return before[i].Key
		}
	}
	for i := idx - 1; i >= 0; i-- {
		if still[before[i].Key] {
			return before[i].Key
		}
	}
	if len(after) > 0 {
		return after[0].Key
	}
	return ""
}

// fileExists: path is there (and not a directory).
func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}
