// Package flatpaktest runs the real /usr/bin/flatpak in an isolated
// environment for tests: every directory flatpak could touch (user and
// system installation, configuration, HOME, XDG dirs, runtime dir) points
// into a temporary directory, the environment is not inherited, and D-Bus is
// unreachable. It is only imported by tests.
//
// /usr/bin/flatpak is used on purpose: on the development machine the
// flatpak on PATH is the rpak wrapper.
package flatpaktest

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Binary is the flatpak used for reference results.
const Binary = "/usr/bin/flatpak"

// Env is an isolated flatpak environment rooted in a temporary directory.
type Env struct {
	Root      string
	UserDir   string // FLATPAK_USER_DIR
	SystemDir string // FLATPAK_SYSTEM_DIR
	ConfigDir string // FLATPAK_CONFIG_DIR
	Home      string
	RunDir    string // XDG_RUNTIME_DIR
}

// Available reports whether the reference flatpak exists.
func Available() bool {
	_, err := os.Stat(Binary)
	return err == nil
}

// Skip skips the test when the reference flatpak is missing.
func Skip(t testing.TB) {
	t.Helper()
	if !Available() {
		t.Skipf("%s not found", Binary)
	}
}

// New creates an isolated environment under t.TempDir().
func New(t testing.TB) *Env {
	t.Helper()
	Skip(t)
	return NewAt(t, t.TempDir())
}

// NewAt creates an isolated environment under root (which must be a fresh
// temporary directory).
func NewAt(t testing.TB, root string) *Env {
	t.Helper()
	e := &Env{
		Root:      root,
		UserDir:   filepath.Join(root, "user"),
		SystemDir: filepath.Join(root, "system"),
		ConfigDir: filepath.Join(root, "etc"),
		Home:      filepath.Join(root, "home"),
		RunDir:    filepath.Join(root, "run"),
	}
	for _, d := range []string{e.UserDir, e.SystemDir, e.ConfigDir, e.Home, e.RunDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	e.mustBeIsolated(t)
	return e
}

func (e *Env) mustBeIsolated(t testing.TB) {
	t.Helper()
	tmp := os.TempDir()
	for _, d := range []string{e.UserDir, e.SystemDir, e.ConfigDir, e.Home, e.RunDir} {
		if !strings.HasPrefix(d, tmp+string(filepath.Separator)) {
			t.Fatalf("refusing to run flatpak with %s outside %s", d, tmp)
		}
	}
}

// Environ is the complete environment flatpak runs with.
func (e *Env) Environ() []string {
	return []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + e.Home,
		"XDG_DATA_HOME=" + filepath.Join(e.Home, ".local/share"),
		"XDG_CONFIG_HOME=" + filepath.Join(e.Home, ".config"),
		"XDG_CACHE_HOME=" + filepath.Join(e.Home, ".cache"),
		"XDG_STATE_HOME=" + filepath.Join(e.Home, ".local/state"),
		"XDG_RUNTIME_DIR=" + e.RunDir,
		"FLATPAK_USER_DIR=" + e.UserDir,
		"FLATPAK_SYSTEM_DIR=" + e.SystemDir,
		"FLATPAK_CONFIG_DIR=" + e.ConfigDir,
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(e.RunDir, "no-bus"),
		"DBUS_SYSTEM_BUS_ADDRESS=unix:path=" + filepath.Join(e.RunDir, "no-system-bus"),
		"LC_ALL=C.UTF-8",
	}
}

// Run runs flatpak with args and returns stdout.
func (e *Env) Run(args ...string) ([]byte, error) {
	cmd := exec.Command(Binary, args...)
	cmd.Env = e.Environ()
	cmd.Dir = e.Root
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), fmt.Errorf("flatpak %s: %w: %s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.Bytes(), nil
}

// MustRun runs flatpak and fails the test on error.
func (e *Env) MustRun(t testing.TB, args ...string) []byte {
	t.Helper()
	out, err := e.Run(args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// OverridePath is the override file flatpak writes for appID ("" = global)
// at the user (or system) level.
func (e *Env) OverridePath(appID string, system bool) string {
	name := appID
	if name == "" {
		name = "global"
	}
	dir := e.UserDir
	if system {
		dir = e.SystemDir
	}
	return filepath.Join(dir, "overrides", name)
}

// Override runs `flatpak override --user|--system <flags> [appID]` and
// returns the resulting file. existing, when non-nil, is written first;
// otherwise any previous file is removed.
func (e *Env) Override(t testing.TB, system bool, appID string, existing []byte, flags ...string) []byte {
	t.Helper()
	path := e.OverridePath(appID, system)
	if existing != nil {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, existing, 0o644); err != nil {
			t.Fatal(err)
		}
	} else if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	level := "--user"
	if system {
		level = "--system"
	}
	args := append([]string{"override", level}, flags...)
	if appID != "" {
		args = append(args, appID)
	}
	e.MustRun(t, args...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// App describes a test application to build and install.
type App struct {
	ID       string
	Branch   string // default "stable"
	Metadata string // full metadata file; [Application] is required
	Desktop  string // optional export/share/applications/<id>.desktop
	Icon     []byte // optional export/share/icons/hicolor/64x64/apps/<id>.png
	// Files are more files of the build, by path relative to it
	// (files/share/metainfo/<id>.metainfo.xml, …).
	Files map[string]string
}

// Install builds app into a local repo and installs it into the user
// installation (no runtime needed: --no-deps). With system it is also
// copied into the system installation, which flatpak reads without its
// system helper because the directory is writable.
func (e *Env) Install(t testing.TB, app App, system bool) {
	t.Helper()
	if app.Branch == "" {
		app.Branch = "stable"
	}
	build := filepath.Join(e.Root, "build", app.ID)
	files := filepath.Join(build, "files", "bin")
	if err := os.MkdirAll(files, 0o755); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(files, "app"), []byte("#!/bin/sh\n"), 0o755))
	// build-export refuses a build directory without export/ ("not finalized").
	must(os.MkdirAll(filepath.Join(build, "export"), 0o755))
	must(os.WriteFile(filepath.Join(build, "metadata"), []byte(app.Metadata), 0o644))
	if app.Desktop != "" {
		d := filepath.Join(build, "export", "share", "applications")
		must(os.MkdirAll(d, 0o755))
		must(os.WriteFile(filepath.Join(d, app.ID+".desktop"), []byte(app.Desktop), 0o644))
	}
	if app.Icon != nil {
		d := filepath.Join(build, "export", "share", "icons", "hicolor", "64x64", "apps")
		must(os.MkdirAll(d, 0o755))
		must(os.WriteFile(filepath.Join(d, app.ID+".png"), app.Icon, 0o644))
	}
	for rel, content := range app.Files {
		p := filepath.Join(build, filepath.FromSlash(rel))
		must(os.MkdirAll(filepath.Dir(p), 0o755))
		must(os.WriteFile(p, []byte(content), 0o644))
	}
	repo := filepath.Join(e.Root, "repo")
	e.MustRun(t, "build-export", "--arch=x86_64", repo, build, app.Branch)
	if _, err := os.Stat(filepath.Join(e.UserDir, "repo", "config")); err != nil || !e.hasRemote() {
		e.MustRun(t, "--user", "remote-add", "--if-not-exists", "--no-gpg-verify", "test", "file://"+repo)
	}
	e.MustRun(t, "--user", "install", "--noninteractive", "--no-deps", "-y", "test", "app/"+app.ID+"/x86_64/"+app.Branch)
	if system {
		e.copyToSystem(t, app.ID)
	}
}

func (e *Env) hasRemote() bool {
	data, err := os.ReadFile(filepath.Join(e.UserDir, "repo", "config"))
	return err == nil && bytes.Contains(data, []byte(`[remote "test"]`))
}

func (e *Env) copyToSystem(t testing.TB, appID string) {
	t.Helper()
	e.ensureSystemRepo(t)
	if err := os.MkdirAll(filepath.Join(e.SystemDir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("cp", "-a", filepath.Join(e.UserDir, "app", appID), filepath.Join(e.SystemDir, "app", appID))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cp app: %v: %s", err, out)
	}
}

// ShowPermissions runs `flatpak info --user|--system --show-permissions`.
func (e *Env) ShowPermissions(t testing.TB, system bool, appID string) []byte {
	t.Helper()
	level := "--user"
	if system {
		level = "--system"
	}
	return e.MustRun(t, "info", level, "--show-permissions", appID)
}

// InstallRuntime builds a runtime (or an extension: a runtime whose
// metadata has [ExtensionOf]) from its metadata into the local repo and
// installs it into the user installation, without what it relates to
// and unpinned (flatpak pins a runtime installed explicitly).
// ref is id/arch/branch.
func (e *Env) InstallRuntime(t testing.TB, ref, metadata string) {
	t.Helper()
	parts := strings.Split(ref, "/")
	if len(parts) != 3 {
		t.Fatalf("runtime ref %q", ref)
	}
	build := filepath.Join(e.Root, "build", "runtime", ref)
	for rel, content := range map[string]string{"usr/lib/x": ref, "files/.keep": "", "metadata": metadata} {
		p := filepath.Join(build, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo := filepath.Join(e.Root, "repo")
	e.MustRun(t, "build-export", "--runtime", "--arch="+parts[1], repo, build, parts[2])
	if !e.hasRemote() {
		e.MustRun(t, "--user", "remote-add", "--if-not-exists", "--no-gpg-verify", "test", "file://"+repo)
	}
	e.MustRun(t, "--user", "install", "--noninteractive", "--no-deps", "--no-related", "--no-auto-pin", "-y",
		"test", "runtime/"+ref)
}

// MoveToSystem moves an app's or a runtime's deployments (kind "app" or
// "runtime", every arch and branch) from the user installation into the
// system one, which flatpak reads without its system helper.
func (e *Env) MoveToSystem(t testing.TB, kind, id string) {
	t.Helper()
	e.ensureSystemRepo(t)
	if err := os.MkdirAll(filepath.Join(e.SystemDir, kind), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(e.UserDir, kind, id), filepath.Join(e.SystemDir, kind, id)); err != nil {
		t.Fatal(err)
	}
}

func (e *Env) ensureSystemRepo(t testing.TB) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(e.SystemDir, "repo")); err == nil {
		return
	}
	cmd := exec.Command("cp", "-a", filepath.Join(e.UserDir, "repo"), filepath.Join(e.SystemDir, "repo"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cp repo: %v: %s", err, out)
	}
}

// Unused is what `flatpak uninstall --unused` would uninstall from the
// user or the system installation, as id//branch (answering no to its
// question, so nothing is uninstalled).
func (e *Env) Unused(t testing.TB, system bool) []string {
	t.Helper()
	level := "--user"
	if system {
		level = "--system"
	}
	out, _ := e.Run("uninstall", level, "--unused")
	var refs []string
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		// " 1.	   	org.example.Old	1	r"
		if len(f) == 4 && strings.HasSuffix(f[0], ".") && f[3] == "r" {
			refs = append(refs, f[1]+"//"+f[2])
		}
	}
	if len(refs) == 0 && !strings.Contains(string(out), "Nothing unused") {
		t.Fatalf("flatpak uninstall --unused: %s", out)
	}
	return refs
}
