package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/flatpark/manager/internal/installs"
	"github.com/flatpark/manager/internal/keyfile"
	"github.com/flatpark/manager/internal/perms"
)

// Uninstalling an app (DESIGN.md, 卸载): the host's flatpak does it,
// through `flatpak-spawn --host`, which needs the talk-name
// org.freedesktop.Flatpak — the management profile. The manager turns the
// profile on by writing that talk-name into its own user override (the
// same writer as every other edit); it takes effect when the manager
// restarts.

// SelfID is the manager's own app id.
const SelfID = "org.flatpark.Manager"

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

// Management is the state of the management profile.
type Management struct {
	// Active: the running manager has the talk-name (it can run host
	// commands now).
	Active bool `json:"active"`
	// Requested: the manager's own user override grants it (in effect from
	// the next start; Active and !Requested: off after a restart, or given
	// by another layer).
	Requested bool `json:"requested"`
	// InSandbox: false when the manager runs outside Flatpak (host commands
	// then run directly, no profile needed).
	InSandbox bool `json:"in_sandbox"`
	// OverridePath is the manager's own user override.
	OverridePath string `json:"override_path"`
	Revision     string `json:"revision"`
	// Restart: Requested differs from Active; restart the manager.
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

// selfStack is the manager's own permissions (the sandbox's metadata, so
// the manifest layer is what /.flatpak-info says the app was built with).
func (m *Manager) selfStack() *perms.Stack {
	meta := ""
	if a, err := m.find(SelfID); err == nil {
		meta = a.MetadataPath
	}
	return perms.LoadStack(SelfID, meta, false, m.paths)
}

// Management says whether the management profile is on.
func (m *Manager) Management() Management {
	path := m.paths.UserAppOverridePath(SelfID)
	mg := Management{InSandbox: m.env.InSandbox, OverridePath: path, Revision: fingerprint(path)}
	if m.env.InSandbox {
		mg.Active = sandboxTalksToFlatpak(m.selfInfo)
	} else {
		mg.Active = true
	}
	if l := m.selfStack().Layers[perms.LayerUserApp]; l.Context != nil {
		v := l.Context.StateOf(perms.Item{Kind: perms.KindSessionBus, Name: FlatpakTalkName}).Value
		mg.Requested = v == "talk" || v == "own"
	}
	mg.Restart = m.env.InSandbox && mg.Active != mg.Requested
	return mg
}

// SetManagement turns the management profile on (the talk-name in the
// manager's own user override) or off (that entry deleted). revision is
// Management.Revision as shown.
func (m *Manager) SetManagement(on bool, revision string) (Management, error) {
	path := m.paths.UserAppOverridePath(SelfID)
	if fingerprint(path) != revision {
		return m.Management(), ErrConflict
	}
	st := m.selfStack()
	user := st.Layers[perms.LayerUserApp]
	if user.Err != nil {
		return m.Management(), user.Err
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
			return m.Management(), err
		}
		if err := perms.WriteOverride(path, data); err != nil {
			return m.Management(), err
		}
	}
	return m.Management(), nil
}

// UninstallInfo is what the uninstall dialog shows.
type UninstallInfo struct {
	Key          string `json:"key"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Ref          string `json:"ref"`
	Installation string `json:"installation"`
	InstallKind  string `json:"install_kind"`
	// Self: the manager itself, which cannot uninstall itself.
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
}

// ErrSelf: the manager does not uninstall itself.
var ErrSelf = errors.New("FlatPark Manager does not uninstall itself; use a software centre or flatpak uninstall")

// ErrNoManagement: uninstalling needs the management profile.
var ErrNoManagement = errors.New("uninstalling needs the management profile (talk-name org.freedesktop.Flatpak)")

// UninstallInfo is the dialog's data; the data directory is measured in
// the background (asked again while it runs).
func (m *Manager) UninstallInfo(key string) (*UninstallInfo, error) {
	a, err := m.find(key)
	if err != nil {
		return nil, err
	}
	data := filepath.Join(m.varApp(), a.ID)
	u := &UninstallInfo{Key: rowKey(a), ID: a.ID, Name: a.Name, Ref: a.Ref(), Installation: a.Installation.Name(),
		InstallKind: "system", Self: a.ID == SelfID, DataPath: data, Management: m.Management(),
		Command: UninstallCommand(a, false), CommandDeleteData: UninstallCommand(a, true)}
	if a.Installation.IsUser() {
		u.InstallKind = "user"
	}
	if _, err := os.Stat(data); err == nil {
		u.DataExists = true
		m.disk.Start(data, dirOptions)
		u.Data = measured(data, m.disk.Get(data))
		u.Data.Children = nil
	}
	running, _ := m.runningApps()
	u.Running = running[a.ID]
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
}

// Uninstall runs the host's flatpak uninstall for an app and rescans.
func (m *Manager) Uninstall(ctx context.Context, key string, deleteData bool) (*UninstallResult, error) {
	a, err := m.find(key)
	if err != nil {
		return nil, err
	}
	if a.ID == SelfID {
		return nil, ErrSelf
	}
	if !m.Management().Active {
		return nil, ErrNoManagement
	}
	argv := UninstallCommand(a, deleteData)
	if !m.env.InSandbox {
		argv = argv[2:] // outside a sandbox the host's flatpak is ours
	}
	run := m.run
	if run == nil {
		run = ExecRunner
	}
	before := m.List()
	r := &UninstallResult{Command: argv}
	out, code, err := run(ctx, argv)
	r.Output, r.Code, r.OK = out, code, err == nil && code == 0
	if err != nil {
		r.Error = err.Error()
	} else if code != 0 {
		r.Error = fmt.Sprintf("exit status %d", code)
	}
	m.Rescan()
	if deleteData {
		m.disk.Forget(filepath.Join(m.varApp(), a.ID), m.varApp())
	}
	r.Next = nextRow(before, m.List(), rowKey(a))
	return r, nil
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
