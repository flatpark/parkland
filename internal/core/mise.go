package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/flatpark/parkland/internal/appinfo"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
)

// The mise tab: apps that declare FlatPark's shared extension
// org.flatpark.Mise (flatpark docs/packagers/toolchains.md) get mise in
// their sandbox, each with its own tools under ~/.var/app/<id>/. The tab
// shows the switch (FLATPARK_MISE=off in the app's user override, which
// the extension's wrapper reads) and the tools, read from the files
// without starting the app; in management mode it runs the app's own mise
// on the host (flatpak run --command=mise) to install and remove them.

// MiseExtension is the extension's id; its point is lib/flatpark-mise,
// branch 1 (the ABI major).
const (
	MiseExtension = "org.flatpark.Mise"
	miseBranch    = "1"
	miseEnv       = "FLATPARK_MISE"
)

var miseItem = perms.Item{Kind: perms.KindEnv, Name: miseEnv}

// usesMise: the app's metadata declares the extension point.
func usesMise(a *installs.App) bool {
	if a.Metadata == nil {
		return false
	}
	for _, g := range a.Metadata.Groups() {
		tagged, ok := strings.CutPrefix(g, "Extension ")
		if !ok {
			continue
		}
		if name, _, _ := strings.Cut(tagged, "@"); name == MiseExtension {
			return true
		}
	}
	return false
}

// miseOffValue: the wrapper's off values (mise-wrapper.sh).
func miseOffValue(v string) bool {
	switch v {
	case "off", "0", "false", "no":
		return true
	}
	return false
}

// miseState is FLATPARK_MISE as the app gets it: on, and where the value
// comes from ("" not set).
func miseState(st *perms.Stack) (on bool, value, source string) {
	s := st.Effective().StateOf(miseItem)
	if !s.Present || s.Value == "unset" {
		return true, "", ""
	}
	value = strings.TrimPrefix(s.Value, "=")
	for _, e := range st.Entries() {
		if e.Item == miseItem {
			source = layerName(e.Source)
		}
	}
	return !miseOffValue(value), value, source
}

// MisePanel is an app's mise tab.
type MisePanel struct {
	// On: the app runs with mise (FLATPARK_MISE unset, or not an off
	// value); Value is what the variable says, Source the layer it comes
	// from (manifest, user-global, user-app, …; "" unset).
	On     bool   `json:"on"`
	Value  string `json:"value,omitempty"`
	Source string `json:"source,omitempty"`
	// Extension: org.flatpark.Mise is installed in an installation
	// Parkland sees (flatpak installs it with the app; without it the
	// app's PATH names a directory that is empty).
	Extension bool `json:"extension"`
	// DataDir and ConfigDir are the app's mise directories on the host.
	DataDir   string `json:"data_dir"`
	ConfigDir string `json:"config_dir"`
	// DataExists, ConfigExists: the directory is there (mise makes the
	// config directory with the first global config it writes).
	DataExists   bool `json:"data_exists"`
	ConfigExists bool `json:"config_exists"`
	// Configs are the global config files read (config.toml and conf.d/),
	// with their content for the tab's preview.
	Configs []MiseConfig `json:"configs,omitempty"`
	// Job is the last change of the app's tools since Parkland started.
	Job *MiseJob `json:"job,omitempty"`
	// Seeded: the package's suggested tools were copied into conf.d
	// (mise ran once in the app). Suggested are those of the package.
	Seeded    bool     `json:"seeded"`
	Suggested []string `json:"suggested,omitempty"`
	// Tools are the tools the app's own global config asks for. Others
	// counts the installed tools it does not: installed for a project or
	// for another config mise found (the sandbox sees the host's
	// ~/.config/mise/config.toml as a config of a folder above the
	// project); not listed, as they are not the app's to manage here.
	Tools  []MiseTool `json:"tools"`
	Others int        `json:"others"`
	// OtherConfigs are the configs mise has seen in the app (its tracked
	// configs) that may ask for those: one Parkland can read when it
	// names one of them; one it cannot (outside ~/.var/app, which the
	// sandbox does not see) always.
	OtherConfigs []string `json:"other_configs,omitempty"`
	// Missing counts the tools the global config asks for that have no
	// installed version (`mise install` installs them).
	Missing int      `json:"missing"`
	Errors  []string `json:"errors,omitempty"`
}

// MiseConfig is one global config file: Name relative to the config
// directory (config.toml, conf.d/flatpark.toml).
type MiseConfig struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

// MiseTool is one tool of the app's global config, with what is installed.
type MiseTool struct {
	// Name is how the config names it, or mise's short name of an
	// installed one; Full is its backend (core:node, aqua:cli/cli).
	Name string `json:"name"`
	Full string `json:"full,omitempty"`
	// Requested is what the global config asks for, Config the file
	// (relative to the config directory) that says so.
	Requested string        `json:"requested,omitempty"`
	Config    string        `json:"config,omitempty"`
	Versions  []MiseVersion `json:"versions"`
}

// MiseVersion is one installed version.
type MiseVersion struct {
	Version string `json:"version"`
	// Aliases are mise's links to it (latest, 24, 24.1).
	Aliases []string `json:"aliases,omitempty"`
}

func (p *Parkland) miseDirs(id string) (data, config string) {
	app := filepath.Join(p.varApp(), id)
	return filepath.Join(app, "data", "mise"), filepath.Join(app, "config", "mise")
}

// miseInstalled: the extension is deployed in some installation.
func (p *Parkland) miseInstalled(arch string) bool {
	p.mu.Lock()
	insts := p.insts
	p.mu.Unlock()
	for _, in := range insts {
		if isDir(filepath.Join(in.Path, "runtime", MiseExtension, arch, miseBranch, "active")) {
			return true
		}
	}
	return false
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// openMiseRoot anchors the app directory lookup in ~/.var/app so an
// app-directory link cannot point the reader outside the app data tree.
func (p *Parkland) openMiseRoot(id string) (*os.Root, error) {
	root, err := os.OpenRoot(p.varApp())
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.OpenRoot(id)
}

// misePanel reads an app's mise tab (nil: it does not declare mise).
func (p *Parkland) misePanel(a *installs.App, st *perms.Stack) *MisePanel {
	if !usesMise(a) {
		return nil
	}
	m := &MisePanel{Tools: []MiseTool{}, Extension: p.miseInstalled(a.Arch)}
	m.On, m.Value, m.Source = miseState(st)
	m.DataDir, m.ConfigDir = p.miseDirs(a.ID)
	m.Job = p.MiseJobOf(rowKey(a))
	if deploy, err := os.OpenRoot(a.DeployDir); err == nil {
		defer deploy.Close()
		if b, err := readMiseFile(deploy, "files/share/flatpark/mise/config.toml"); err == nil {
			if names, err := miseConfigText("config.toml", string(b)); err == nil {
				for _, t := range names {
					m.Suggested = append(m.Suggested, t.name)
				}
			}
		}
	}
	app := filepath.Join(p.varApp(), a.ID)
	root, err := p.openMiseRoot(a.ID)
	if err != nil {
		return m
	}
	defer root.Close()
	const data, config = "data/mise", "config/mise"
	m.DataExists, m.ConfigExists = miseIsDir(root, data), miseIsDir(root, config)
	_, err = root.Stat(filepath.Join(data, ".flatpark-seeded"))
	m.Seeded = err == nil
	installed, err := readMiseInstalls(root, filepath.Join(data, "installs"))
	if err != nil {
		m.Errors = append(m.Errors, err.Error())
	}
	var tools []MiseTool
	used := map[int]bool{}
	for _, f := range miseConfigFiles(root, config) {
		b, err := readMiseFile(root, f)
		if err != nil {
			m.Errors = append(m.Errors, err.Error())
			continue
		}
		rel, _ := filepath.Rel(config, f)
		path := filepath.Join(app, f)
		m.Configs = append(m.Configs, MiseConfig{Name: rel, Path: path, Content: string(b[:min(len(b), miseOutputMax)])})
		ts, err := miseConfigText(path, string(b))
		if err != nil {
			m.Errors = append(m.Errors, err.Error())
			continue
		}
		for _, t := range ts {
			// One row per tool: a later file's entry replaces an
			// earlier one.
			tool := MiseTool{Name: t.name, Requested: t.version, Config: rel, Versions: []MiseVersion{}}
			if i := matchInstall(installed, t.name); i >= 0 {
				used[i] = true
				tool.Full, tool.Versions = installed[i].full, installed[i].versions
			}
			if len(tool.Versions) == 0 {
				m.Missing++
			}
			if i := slices.IndexFunc(tools, func(x MiseTool) bool { return x.Name == t.name }); i >= 0 {
				tools[i] = tool
				continue
			}
			tools = append(tools, tool)
		}
	}
	var others []miseInstall
	for i, in := range installed {
		if !used[i] && len(in.versions) > 0 {
			m.Others++
			others = append(others, in)
		}
	}
	if len(others) > 0 {
		m.OtherConfigs = p.miseOtherConfigs(a.ID, m.ConfigDir, others)
	}
	sort.SliceStable(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	m.Tools = append(m.Tools, tools...)
	return m
}

// miseConfigFiles are the global config files mise reads in the app:
// config.toml, config.local.toml and conf.d/*.toml.
func miseConfigFiles(root *os.Root, dir string) []string {
	var out []string
	for _, n := range []string{"config.toml", "config.local.toml"} {
		if f := filepath.Join(dir, n); miseIsRegular(root, f) {
			out = append(out, f)
		}
	}
	ds, _ := fs.ReadDir(root.FS(), filepath.Join(dir, "conf.d"))
	for _, d := range ds {
		if strings.HasSuffix(d.Name(), ".toml") && !d.IsDir() {
			out = append(out, filepath.Join(dir, "conf.d", d.Name()))
		}
	}
	return out
}

func miseIsDir(root *os.Root, path string) bool {
	fi, err := root.Stat(path)
	return err == nil && fi.IsDir()
}

func miseIsRegular(root *os.Root, path string) bool {
	fi, err := root.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// readMiseFile confines symlink resolution and reads only regular files.
func readMiseFile(root *os.Root, path string) ([]byte, error) {
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", path, ErrMiseConfig)
	}
	return io.ReadAll(f)
}

type miseConfTool struct{ name, version string }

// miseConfigTools is a config file's [tools], in the file's order. A
// tool's value is a version, a list of them, or a table with version.
func miseConfigTools(path string) ([]miseConfTool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return miseConfigText(path, string(b))
}

// miseConfigText reads the tools and versions from a config.
func miseConfigText(path, content string) ([]miseConfTool, error) {
	var doc struct {
		Tools map[string]any `toml:"tools"`
	}
	md, err := toml.Decode(content, &doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var out []miseConfTool
	seen := map[string]bool{}
	for _, k := range md.Keys() {
		if len(k) != 2 || k[0] != "tools" || seen[k[1]] {
			continue
		}
		seen[k[1]] = true
		out = append(out, miseConfTool{k[1], miseVersionText(doc.Tools[k[1]])})
	}
	return out, nil
}

func miseVersionText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		if s, ok := x["version"].(string); ok {
			return s
		}
	case []any:
		var vs []string
		for _, e := range x {
			if s := miseVersionText(e); s != "" {
				vs = append(vs, s)
			}
		}
		return strings.Join(vs, ", ")
	}
	return ""
}

type miseInstall struct {
	dir, short, full string
	versions         []MiseVersion
}

// readMiseInstalls lists data/mise/installs: a directory per tool (its
// name sanitised: aqua:cli/cli is aqua-cli-cli) holding a directory per
// version and links to them (latest, 24); .mise-installs.toml (and each
// tool's .mise.backend.toml) names the tool and its backend.
func readMiseInstalls(root *os.Root, dir string) ([]miseInstall, error) {
	ents, err := fs.ReadDir(root.FS(), dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var index map[string]struct {
		Short string `toml:"short"`
		Full  string `toml:"full"`
	}
	if b, err := readMiseFile(root, filepath.Join(dir, ".mise-installs.toml")); err == nil {
		_, _ = toml.Decode(string(b), &index)
	}
	var out []miseInstall
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		in := miseInstall{dir: e.Name(), short: e.Name()}
		if x, ok := index[e.Name()]; ok {
			in.short, in.full = x.Short, x.Full
		} else {
			var b struct {
				Short string `toml:"short"`
				Full  string `toml:"full"`
			}
			if data, err := readMiseFile(root, filepath.Join(dir, e.Name(), ".mise.backend.toml")); err == nil {
				if _, err := toml.Decode(string(data), &b); err == nil && b.Short != "" {
					in.short, in.full = b.Short, b.Full
				}
			}
		}
		vs, _ := fs.ReadDir(root.FS(), filepath.Join(dir, e.Name()))
		aliases := map[string][]string{}
		for _, v := range vs {
			if v.Type()&os.ModeSymlink == 0 || strings.HasPrefix(v.Name(), ".") {
				continue
			}
			t, err := root.Readlink(filepath.Join(dir, e.Name(), v.Name()))
			if err != nil {
				continue
			}
			t = filepath.Base(filepath.Clean(t))
			aliases[t] = append(aliases[t], v.Name())
		}
		for _, v := range vs {
			if !v.IsDir() || strings.HasPrefix(v.Name(), ".") {
				continue
			}
			in.versions = append(in.versions, MiseVersion{Version: v.Name(), Aliases: aliases[v.Name()]})
		}
		sort.Slice(in.versions, func(i, j int) bool { return appinfo.Vercmp(in.versions[i].Version, in.versions[j].Version) > 0 })
		out = append(out, in)
	}
	return out, nil
}

// matchInstall finds the installed tool a config entry names: by mise's
// short or full name, or by the directory name it sanitises to.
func matchInstall(ins []miseInstall, name string) int {
	san := strings.NewReplacer(":", "-", "/", "-").Replace(name)
	for i, in := range ins {
		if in.short == name || in.full == name || in.dir == san {
			return i
		}
	}
	return -1
}

// SetMise switches mise on or off for an app (revision: the page's
// Detail.Revision). Off writes FLATPARK_MISE=off into the user override;
// on takes that out again, or unsets the variable when a lower layer
// sets it off.
func (p *Parkland) SetMise(key string, on bool, revision string) (*Detail, error) {
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Detail, error) {
		d, derr := p.Detail(key)
		if derr != nil {
			return nil, err
		}
		return d, &EditError{Err: err, Detail: d}
	}
	if !usesMise(a) {
		return fail(fmt.Errorf("%s does not use mise", a.ID))
	}
	path := p.paths.UserAppOverridePath(a.ID)
	if fingerprint(path) != revision {
		return fail(ErrConflict)
	}
	st := p.stack(a)
	if cur, _, _ := miseState(st); cur == on {
		return p.Detail(key)
	}
	// On: the variable gone, or unset over a lower layer's off.
	want := perms.State{}
	if !on {
		want = perms.State{Present: true, Value: "=off"}
	}
	plan, err := st.PlanUser(perms.Change{Item: miseItem, State: want})
	if err != nil && on {
		plan, err = st.PlanUser(perms.Change{Item: miseItem, State: perms.State{Present: true, Value: "unset"}})
	}
	if err != nil {
		return fail(explain(err))
	}
	if !plan.Empty() {
		data, err := st.ApplyUser(plan)
		if err != nil {
			return fail(err)
		}
		if err := p.writeFile(path, data); err != nil {
			return fail(err)
		}
	}
	return p.Detail(key)
}

// MiseOp is a change of an app's tools, made by the app's own mise.
type MiseOp struct {
	// Op: install (what the config asks for), use (Tool: a spec such as
	// node@24, into the global config and installed), uninstall (Tool's
	// Version), unuse (Tool out of the global config, with its versions
	// no config uses any more), prune (versions no config uses), delete
	// (all of the app's mise data and config).
	Op      string `json:"op"`
	Tool    string `json:"tool,omitempty"`
	Version string `json:"version,omitempty"`
}

// Errors of MiseRun.
var (
	ErrMiseOff  = errors.New("mise is switched off for this app")
	ErrMiseSpec = errors.New("not a tool as mise writes it, such as node@24 or aqua:cli/cli")
)

// miseSpec is what MiseOp takes as a tool or version: mise's names
// (backend:owner/repo, a version, @version), nothing a shell or flag
// parser would read otherwise.
var miseSpec = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:/@+~^=<>-]*$`)

// MiseCommand is the host command that runs mise in app a with args, in
// / so that no project's mise.toml around the caller's directory counts.
func MiseCommand(a *installs.App, args ...string) []string {
	argv := []string{"flatpak", "run", InstallationFlag(a.Installation), "--branch=" + a.Branch, "--arch=" + a.Arch, "--command=mise", "--cwd=/", a.ID}
	return append(argv, args...)
}

// miseTimeout bounds one mise run: installing downloads.
const miseTimeout = 20 * time.Minute

// ErrMiseBusy: a change of the app's tools is still running.
var ErrMiseBusy = errors.New("mise is still running for this app")

// MiseJob is a change of an app's tools, running or done: the window
// shows its output as it comes and polls until Running is false.
type MiseJob struct {
	Op      string   `json:"op"`
	Tool    string   `json:"tool,omitempty"`
	Command []string `json:"command"`
	// Output is the end of what the command printed (stdout and stderr).
	Output  string      `json:"output"`
	Running bool        `json:"running"`
	Result  *HostResult `json:"result,omitempty"`
}

type miseJob struct {
	mu  sync.Mutex
	job MiseJob
	out tailBuffer
}

func (j *miseJob) snapshot() *MiseJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	c := j.job
	c.Output = j.out.String()
	return &c
}

func (j *miseJob) Write(b []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.out.Write(b)
}

// tailBuffer keeps the last miseOutputMax bytes written to it.
type tailBuffer struct{ b []byte }

const miseOutputMax = 64 << 10

func (t *tailBuffer) Write(b []byte) (int, error) {
	t.b = append(t.b, b...)
	if over := len(t.b) - miseOutputMax; over > 0 {
		t.b = append(t.b[:0], t.b[over:]...)
	}
	return len(b), nil
}

func (t *tailBuffer) String() string { return string(t.b) }

// miseArgv is the host command of op for app a.
func (p *Parkland) miseArgv(a *installs.App, op MiseOp) ([]string, error) {
	for _, s := range []string{op.Tool, op.Version} {
		if s != "" && !miseSpec.MatchString(s) {
			return nil, fmt.Errorf("%q: %w", s, ErrMiseSpec)
		}
	}
	if op.Op == "delete" {
		return p.miseDeleteCommand(a.ID), nil
	}
	if on, _, _ := miseState(p.stack(a)); !on {
		return nil, ErrMiseOff
	}
	var args []string
	switch op.Op {
	case "install":
		args = []string{"install", "--yes"}
	case "use":
		if op.Tool == "" {
			return nil, ErrMiseSpec
		}
		args = []string{"use", "--global", "--yes", op.Tool}
	case "uninstall":
		if op.Tool == "" || op.Version == "" {
			return nil, ErrMiseSpec
		}
		args = []string{"uninstall", "--yes", op.Tool + "@" + op.Version}
	case "unuse":
		if op.Tool == "" {
			return nil, ErrMiseSpec
		}
		args = []string{"unuse", "--global", "--yes", op.Tool}
	case "prune":
		args = []string{"prune", "--yes"}
	default:
		return nil, fmt.Errorf("unknown mise op %q", op.Op)
	}
	return p.hostCommand(MiseCommand(a, args...)...), nil
}

// MiseStart starts a change of the app's tools (management mode), one at
// a time per app; MiseJobOf follows it. Every op but delete runs the
// app's own mise, so mise must be on.
func (p *Parkland) MiseStart(key string, op MiseOp) (*MiseJob, error) {
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	if !usesMise(a) {
		return nil, fmt.Errorf("%s does not use mise", a.ID)
	}
	if !p.Management().Active {
		return nil, ErrNoManagement
	}
	argv, err := p.miseArgv(a, op)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	if old := p.miseJobs[a.ID]; old != nil && old.snapshot().Running {
		p.mu.Unlock()
		return nil, ErrMiseBusy
	}
	j := &miseJob{job: MiseJob{Op: op.Op, Tool: op.Tool, Command: argv, Running: true}}
	if p.miseJobs == nil {
		p.miseJobs = map[string]*miseJob{}
	}
	p.miseJobs[a.ID] = j
	p.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), miseTimeout)
		defer cancel()
		r := p.streamHost(ctx, argv, j)
		p.disk.Forget(filepath.Join(p.varApp(), a.ID), p.varApp())
		j.mu.Lock()
		j.job.Running, j.job.Result = false, &r
		j.mu.Unlock()
	}()
	return j.snapshot(), nil
}

// MiseJobOf is the app's last change of its tools (nil none since
// Parkland started).
func (p *Parkland) MiseJobOf(key string) *MiseJob {
	a, err := p.find(key)
	if err != nil {
		return nil
	}
	p.mu.Lock()
	j := p.miseJobs[a.ID]
	p.mu.Unlock()
	if j == nil {
		return nil
	}
	return j.snapshot()
}

// streamHost runs a host command, its output written to w as it comes
// (the test runner's all at the end), the whole of it in the result.
func (p *Parkland) streamHost(ctx context.Context, argv []string, w io.Writer) HostResult {
	if p.run != nil {
		r := p.runHost(ctx, argv)
		_, _ = io.WriteString(w, r.Output)
		r.Output = ""
		return r
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = w, w
	err := cmd.Run()
	r := HostResult{Command: argv}
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		r.Code, r.Error = ee.ExitCode(), fmt.Sprintf("exit status %d", ee.ExitCode())
	case err != nil:
		r.Code, r.Error = -1, err.Error()
	default:
		r.OK = true
	}
	return r
}

// miseTracked are the config files mise has seen in the app: the links
// of its state directory's tracked-configs (XDG_STATE_HOME is
// ~/.var/app/<id>/.local/state), outside the app's own global config.
func (p *Parkland) miseTracked(id, configDir string) []string {
	dir := filepath.Join(p.varApp(), id, ".local", "state", "mise", "tracked-configs")
	ents, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ents {
		t, err := os.Readlink(filepath.Join(dir, e.Name()))
		if err != nil || !filepath.IsAbs(t) {
			continue
		}
		t = filepath.Clean(t)
		if isAncestor(configDir, t) || slices.Contains(out, t) {
			continue
		}
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// miseOtherConfigs are the tracked configs that ask for one of the tools
// in others. The sandbox cannot see most of them (they are in the home
// directory, outside ~/.var/app): in management mode they are read on the
// host, all in one command; without it, each one the sandbox cannot see
// is listed, as it may.
func (p *Parkland) miseOtherConfigs(id, configDir string, others []miseInstall) []string {
	tracked := p.miseTracked(id, configDir)
	var hidden []string
	for _, f := range tracked {
		if p.env.InSandbox && !isAncestor(p.varApp(), f) {
			hidden = append(hidden, f)
		}
	}
	var host map[string]string // path → content, as the host read them
	if len(hidden) > 0 && p.Management().Active {
		host = p.hostReadFiles(hidden)
	}
	var out []string
	for _, f := range tracked {
		var ts []miseConfTool
		var err error
		if content, ok := host[f]; ok {
			ts, err = miseConfigText(f, content)
		} else if host != nil && slices.Contains(hidden, f) {
			continue // the host has no such file
		} else {
			ts, err = miseConfigTools(f)
		}
		switch {
		case errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission):
			if host == nil && slices.Contains(hidden, f) {
				out = append(out, f) // the sandbox only cannot see it
			}
			continue
		case err != nil:
			out = append(out, f) // there, but not TOML as Parkland reads it
			continue
		}
		for _, t := range ts {
			if matchInstall(others, t.name) >= 0 {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// hostReadFiles reads files on the host in one command: each one there
// as its path and content, NUL-separated (config files hold no NUL). nil
// when the command fails.
func (p *Parkland) hostReadFiles(paths []string) map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	script := `for f; do [ -f "$f" ] && [ -r "$f" ] || continue; printf '%s\0' "$f"; head -c 65536 -- "$f"; printf '\0'; done`
	r := p.runHost(ctx, p.hostCommand(append([]string{"sh", "-c", script, "sh"}, paths...)...))
	if !r.OK {
		return nil
	}
	out := map[string]string{}
	parts := strings.Split(r.Output, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		out[parts[i]] = parts[i+1]
	}
	return out
}

// ErrMiseConfig: not one of the app's mise config files.
var ErrMiseConfig = errors.New("not a mise config file of this app")

// MiseConfigFile reads one of the app's mise config files (its own, or a
// tracked one) for the tab's preview; one the sandbox cannot see is read
// on the host in management mode.
func (p *Parkland) MiseConfigFile(key, path string) (string, error) {
	a, err := p.find(key)
	if err != nil {
		return "", err
	}
	if !usesMise(a) {
		return "", ErrMiseConfig
	}
	path = filepath.Clean(path)
	_, conf := p.miseDirs(a.ID)
	if rel, err := filepath.Rel(filepath.Join(p.varApp(), a.ID), path); err == nil && filepath.IsLocal(rel) {
		if root, err := p.openMiseRoot(a.ID); err == nil {
			defer root.Close()
			if slices.Contains(miseConfigFiles(root, "config/mise"), rel) {
				b, err := readMiseFile(root, rel)
				return string(b[:min(len(b), miseOutputMax)]), err
			}
		}
	}
	if !slices.Contains(p.miseTracked(a.ID, conf), path) {
		return "", ErrMiseConfig
	}
	b, err := os.ReadFile(path)
	if err == nil {
		return string(b[:min(len(b), miseOutputMax)]), nil
	}
	if !p.env.InSandbox || isAncestor(p.varApp(), path) {
		return "", err
	}
	if !p.Management().Active {
		return "", ErrNoManagement
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r := p.runHost(ctx, p.hostCommand("cat", "--", path))
	if !r.OK {
		return "", fmt.Errorf("%s: %s", path, strings.TrimSpace(r.Output+" "+r.Error))
	}
	return r.Output[:min(len(r.Output), miseOutputMax)], nil
}
