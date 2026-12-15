package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/flatpark/flatpark-spawn/deploy"
	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/parkland/internal/appinfo"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
)

// The flatpark-spawn panel: the switch (spawnswitch.go), what spawnconf
// reads from config.yaml and the host side's status file. Changes go
// through SetSpawn (spawnedit.go).

// FlatpakTalkName is the permission flatpark-spawn needs.
const FlatpakTalkName = deploy.TalkName

type spawnState struct {
	cfg    spawnconf.Config
	exists bool
	stamp  string // spawnconf.Stamp of what was read, for Edit's Expect
	err    error
	// problems: deploy.Check's, by app (the list fills it in).
	problems map[string][]deploy.Problem
}

func (p *Parkland) loadSpawn() spawnState {
	c, exists, stamp, err := spawnconf.LoadStamp(p.spawnPaths().Config, p.env.Home)
	return spawnState{cfg: c, exists: exists, stamp: stamp, err: err}
}

// hasTalkName: the app may call org.freedesktop.Flatpak (talk or own, by
// name or by a "prefix.*" name), or has the whole session bus.
func hasTalkName(c *perms.Context) bool {
	if c.StateOf(perms.Item{Kind: perms.KindSocket, Name: "session-bus"}).Value == "on" {
		return true
	}
	for _, it := range c.Items() {
		if it.Kind != perms.KindSessionBus {
			continue
		}
		v := c.StateOf(it).Value
		if v != "talk" && v != "own" {
			continue
		}
		if it.Name == FlatpakTalkName {
			return true
		}
		if p, ok := strings.CutSuffix(it.Name, ".*"); ok && strings.HasPrefix(FlatpakTalkName, p+".") {
			return true
		}
	}
	return false
}

// SpawnName is one name of a list, with what the host found for it.
type SpawnName struct {
	Name string `json:"name"`
	// Inherited from the global list (shown lighter); Removed: the app's
	// "-name" drops a global entry.
	Inherited bool `json:"inherited,omitempty"`
	Removed   bool `json:"removed,omitempty"`
	// Lookup: found (Path), missing, or unknown (no status yet).
	Lookup string `json:"lookup,omitempty"`
	Path   string `json:"path,omitempty"`
}

// LevelInfo is one level with what it exposes of the host. Off is not
// one: the switch is the off (flatpark-spawn README, Levels).
type LevelInfo struct {
	ID      string `json:"id"`
	Exposes Text   `json:"exposes"`
}

// Levels are the levels to pick from while an app is switched on, each
// with what it exposes (flatpark-spawn README, Levels: on at full the
// app works as if installed on the host; the others are a smaller,
// configurable reach). What the app's code can do is the same at every
// level, said once by the switch: run any command on the host as you.
var Levels = []LevelInfo{
	{"explicit", Text{"Only what is asked for explicitly: flatpark-spawn CMD, host-spawn, a terminal's host shell, and the shims you list.",
		"仅显式调用: flatpark-spawn CMD、host-spawn、终端的宿主 shell, 以及你列出的 shim。"}},
	{"listed", Text{"The above, and the commands listed under forward.",
		"上述调用, 以及 forward 中列出的命令。"}},
	{"fallback", Text{"The sandbox first, the host for what it lacks (git, node, gh), also for programs that look commands up themselves (automatic shims at the end of PATH).",
		"沙箱优先, 沙箱缺少的命令 (git、node、gh) 到宿主执行; 自己查找命令的程序也一样 (自动 shim 位于 PATH 末尾)。"}},
	{"full", Text{"As if installed on the host: the host's commands first, also for names the sandbox has (where the preload library sees the exec; automatic shims at the end of PATH for what the sandbox lacks), and your home directory and /tmp (--filesystem=home and /tmp).",
		"像装在宿主上一样: 优先使用宿主的命令, 沙箱中同名的也不例外 (经 preload 判定; 沙箱缺少的命令另有位于 PATH 末尾的自动 shim), 并能访问你的主目录与 /tmp (--filesystem=home 与 /tmp)。"}},
}

// SpawnStatus is the host agent's status file, as far as the panel uses it.
type SpawnStatus struct {
	Exists      bool   `json:"exists"`
	Error       string `json:"error,omitempty"`
	Version     string `json:"version,omitempty"`
	Updated     string `json:"updated,omitempty"`
	Level       string `json:"level,omitempty"`
	ConfigError string `json:"config_error,omitempty"`
}

// SpawnApp is an app switched on (the global page's list).
type SpawnApp struct {
	ID string `json:"id"`
	// Key is the app's row ("" when it is not installed).
	Key     string `json:"key,omitempty"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Level   string `json:"level"`
}

// SpawnProblem is one leftover deploy.Check found: Kind is
// deploy.Problem*, payload-missing, uninstalled, outdated, no-policy.
type SpawnProblem struct {
	App  string `json:"app"`
	Key  string `json:"key,omitempty"`
	Kind string `json:"kind"`
	Msg  string `json:"msg"`
}

// SpawnPanel is an app's flatpark-spawn panel (or, without App, the
// global settings).
type SpawnPanel struct {
	App          string `json:"app,omitempty"`
	ConfigPath   string `json:"config_path"`
	ConfigExists bool   `json:"config_exists"`
	// Problems: the file cannot be used (with lines); the agent then runs
	// the defaults, or explicit when Strict. Newer: an unknown key, as a
	// newer flatpark-spawn would write: update Parkland.
	Problems []string `json:"problems,omitempty"`
	Strict   bool     `json:"strict,omitempty"`
	Newer    bool     `json:"newer,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	// Editable: the file was read (or is missing) and can be changed;
	// false while it has problems (the panel is then read-only). Stamp is
	// what was read, sent back with a change (SpawnEdit.Stamp).
	Editable bool   `json:"editable"`
	Stamp    string `json:"stamp"`
	// Suggested is the packager's suggestion from the app's metainfo
	// (flatpark::spawn::*), nil none.
	Suggested *appinfo.SpawnHint `json:"suggested,omitempty"`

	// The switch: On, with the payload Version the override names.
	// Carried is the payload this Parkland carries ("" none; CarriedError
	// why). Self: Parkland's own page, which has no switch.
	On           bool   `json:"on"`
	Version      string `json:"version,omitempty"`
	Carried      string `json:"carried,omitempty"`
	CarriedError string `json:"carried_error,omitempty"`
	Self         bool   `json:"self,omitempty"`
	// Newest is the payload switching on would use: the carried one or a
	// newer one deployed ("" none: the switch cannot be turned on).
	// Leftovers deploy.Check found for the app: PayloadMissing (every
	// process prints an ld.so error line; repair deploys it again),
	// Outdated (Newest is newer than Version: upgrade), NoPolicy.
	PayloadMissing bool   `json:"payload_missing,omitempty"`
	Outdated       bool   `json:"outdated,omitempty"`
	Newest         string `json:"newest,omitempty"`
	NoPolicy       bool   `json:"no_policy,omitempty"`
	// Blocked: switched on, but the talk-name is not in effect: "global"
	// (the user global override takes it away), "user" (the app's own
	// override says otherwise; the switch leaves a user's entry alone).
	Blocked string `json:"blocked,omitempty"`
	// TalkAdded: the switch wrote the talk-name (the manifest does not
	// have it). FS: what level full added (home, /tmp).
	TalkAdded bool     `json:"talk_added,omitempty"`
	FS        []string `json:"fs,omitempty"`
	// AutoShims: the automatic shims made for the app (-1: none yet).
	AutoShims int `json:"auto_shims"`

	Level string `json:"level"`
	// Source: "apps.<id>" or "default". Own: the file has an apps.<id> for
	// the app (its level or lists), which "follow the global settings"
	// deletes.
	Source  string      `json:"source"`
	Own     bool        `json:"own,omitempty"`
	Default string      `json:"default"`
	Levels  []LevelInfo `json:"levels"`

	Forward []SpawnName `json:"forward"`
	// ForwardUnused: the level does not use forward (explicit).
	ForwardUnused bool        `json:"forward_unused,omitempty"`
	Local         []SpawnName `json:"local"`
	Shims         []SpawnName `json:"shims"`

	Status SpawnStatus `json:"status"`

	// The global page: the lists and paths of config.yaml, the apps with
	// a section in it (Apps), ROOT, the payloads deployed below it, the
	// apps switched on and what is left over.
	UseLoginShellPath bool           `json:"use_login_shell_path,omitempty"`
	IncludePath       []string       `json:"include_path,omitempty"`
	ExcludePath       []string       `json:"exclude_path,omitempty"`
	Apps              []string       `json:"apps,omitempty"`
	Root              string         `json:"root,omitempty"`
	Deployed          []string       `json:"deployed,omitempty"`
	Enabled           []SpawnApp     `json:"enabled,omitempty"`
	Leftovers         []SpawnProblem `json:"leftovers,omitempty"`
	// Unused is what flatpark-spawn keeps for apps no visible installation
	// has (delete-unused).
	Unused []SpawnUnused `json:"unused,omitempty"`
}

func (s spawnState) fill(p *SpawnPanel) {
	p.ConfigExists = s.exists
	var ce *spawnconf.Error
	if errors.As(s.err, &ce) {
		for _, pr := range ce.Problems {
			p.Problems = append(p.Problems, ce.Format(pr))
			if strings.Contains(pr.Msg, "unknown key") {
				p.Newer = true
			}
		}
		p.Strict = ce.Strict
	} else if s.err != nil {
		p.Problems = append(p.Problems, s.err.Error())
	}
	for _, w := range s.cfg.Warnings {
		p.Warnings = append(p.Warnings, spawnconf.FormatProblem(p.ConfigPath, w))
	}
	p.Default = string(s.cfg.Default)
	p.Levels = Levels
	p.Editable = s.err == nil
	p.Stamp = s.stamp
}

func (p *Parkland) fillCarried(panel *SpawnPanel) {
	panel.Carried = p.Carried()
	panel.Newest = p.newestPayload()
	if p.payloadErr != nil {
		panel.CarriedError = p.payloadErr.Error()
	}
}

func (p *Parkland) spawnPanel(a *installs.App, st *perms.Stack, s spawnState) *SpawnPanel {
	paths := p.spawnPaths()
	panel := &SpawnPanel{App: a.ID, ConfigPath: paths.Config, AutoShims: -1}
	s.fill(panel)
	p.fillCarried(panel)
	panel.Self = a.ID == SelfID
	sw := p.switchState(a.ID)
	panel.On, panel.Version, panel.TalkAdded, panel.FS = sw.On, sw.Version, sw.Talk, sw.FS
	eff := spawnconf.Resolve(s.cfg, a.ID)
	app, own := s.cfg.Apps[a.ID]
	panel.Own = own
	panel.Level = string(eff.Level)
	panel.Source = "default"
	if eff.Configured && app.Level != "" {
		panel.Source = "apps." + a.ID
	}
	if sw.On {
		for _, pr := range p.spawnProblems()[a.ID] {
			switch pr.Kind {
			case deploy.ProblemPayloadMissing:
				panel.PayloadMissing = true
			case deploy.ProblemNoPolicy:
				panel.NoPolicy = true
			}
		}
		panel.Outdated = panel.Newest != "" && deploy.CompareVersions(panel.Newest, sw.Version) > 0
		if !hasTalkName(st.Effective()) {
			panel.Blocked = "user"
			if spawnTalkReason(st, false) == "global-denied-talk" {
				panel.Blocked = "global"
			}
		}
		panel.AutoShims = p.autoShims(a.ID, sw.Version)
	}

	status, err := paths.ReadStatus(a.ID)
	switch {
	case err == nil:
		panel.Status = SpawnStatus{Exists: true, Version: status.Version, Updated: status.Updated,
			Level: string(status.Level), ConfigError: status.ConfigError}
	case errors.Is(err, fs.ErrNotExist):
	default:
		panel.Status.Error = err.Error()
	}
	lookup := func(list []spawnconf.Lookup, n *SpawnName) {
		n.Lookup = "unknown"
		for _, l := range list {
			if l.Name == n.Name {
				switch {
				case l.Path != "":
					n.Lookup, n.Path = "found", l.Path
				case l.Missing:
					n.Lookup = "missing"
				}
			}
		}
	}
	panel.Forward = []SpawnName{}
	for _, f := range app.Forward {
		n := SpawnName{Name: f}
		lookup(status.Forward, &n)
		panel.Forward = append(panel.Forward, n)
	}
	panel.ForwardUnused = !eff.Level.Intercepts()
	panel.Shims = merged(s.cfg.Shims, app.Shims, eff.Shims, func(n *SpawnName) { lookup(status.Shims, n) })
	panel.Local = merged(s.cfg.Local, app.Local, eff.Local, nil)
	return panel
}

// newestPayload is the newest payload an app could move up to: the
// carried one or the newest deployed ("" none).
func (p *Parkland) newestPayload() string {
	n := p.Carried()
	if vs, err := p.spawnDeploy().Versions(); err == nil && len(vs) > 0 {
		if latest := vs[len(vs)-1]; n == "" || deploy.CompareVersions(latest, n) > 0 {
			n = latest
		}
	}
	return n
}

// merged lists an effective list with each name's origin, then the app's
// "-name" removals.
func merged(global, own, eff []string, look func(*SpawnName)) []SpawnName {
	out := []SpawnName{}
	for _, n := range eff {
		sn := SpawnName{Name: n, Inherited: slices.Contains(global, n) && !slices.Contains(own, n)}
		if look != nil {
			look(&sn)
		}
		out = append(out, sn)
	}
	for _, n := range own {
		if r, ok := strings.CutPrefix(n, "-"); ok {
			out = append(out, SpawnName{Name: r, Removed: true, Inherited: true})
		}
	}
	return out
}

func (p *Parkland) spawnGlobal() *SpawnPanel {
	s := p.loadSpawn()
	d := p.spawnDeploy()
	panel := &SpawnPanel{ConfigPath: d.Paths().Config, Root: d.Root, AutoShims: -1}
	s.fill(panel)
	p.fillCarried(panel)
	panel.Level = string(s.cfg.Default)
	panel.Source = "default"
	panel.UseLoginShellPath = s.cfg.UseLoginShellPath
	panel.IncludePath, panel.ExcludePath = s.cfg.IncludePath, s.cfg.ExcludePath
	panel.Shims = merged(nil, s.cfg.Shims, s.cfg.Shims, nil)
	panel.Local = merged(nil, s.cfg.Local, s.cfg.Local, nil)
	panel.Forward = []SpawnName{}
	for id := range s.cfg.Apps {
		panel.Apps = append(panel.Apps, id)
	}
	slices.Sort(panel.Apps)
	panel.Deployed, _ = d.Versions()
	keyOf := func(id string) (string, string) {
		if a, err := p.find(id); err == nil {
			return rowKey(a), a.Name
		}
		return "", id
	}
	enabled, _ := d.Enabled()
	for _, a := range enabled {
		key, name := keyOf(a.App)
		panel.Enabled = append(panel.Enabled, SpawnApp{ID: a.App, Key: key, Name: name, Version: a.Version,
			Level: string(spawnconf.Resolve(s.cfg, a.App).Level)})
	}
	probs, _ := d.Check()
	for _, pr := range probs {
		key, _ := keyOf(pr.App)
		panel.Leftovers = append(panel.Leftovers, SpawnProblem{App: pr.App, Key: key, Kind: pr.Kind, Msg: pr.Msg})
	}
	panel.Unused = p.spawnUnused(s.cfg)
	return panel
}

// RouteQuery asks where a command line would go. SandboxHas and HostHas
// are the assumptions: "yes", "no", or "" to guess (the sandbox: the app's
// own /app/bin and the runtime's usual tools; the host: the status file's
// lookups, else yes).
type RouteQuery struct {
	Command    string `json:"command"`
	Cwd        string `json:"cwd"`
	SandboxHas string `json:"sandbox_has"`
	HostHas    string `json:"host_has"`
	// Level previews another level than the configured one ("" it).
	Level string `json:"level"`
}

// RouteResult is spawnconf.Route's decision.
type RouteResult struct {
	Argv       []string `json:"argv"`
	Where      string   `json:"where"` // sandbox, host
	Target     string   `json:"target"`
	Reason     string   `json:"reason"`
	AskedHost  bool     `json:"asked_host"`
	Level      string   `json:"level"`
	SandboxHas bool     `json:"sandbox_has"` // the assumption used for argv[0]
	HostHas    bool     `json:"host_has"`
	Error      string   `json:"error,omitempty"`
}

// runtimeTools are names every runtime's /usr/bin has (Parkland cannot
// look into the app's runtime).
var runtimeTools = []string{"sh", "bash", "cat", "ls", "env", "grep", "sed", "awk", "find", "xargs", "cp",
	"mv", "rm", "mkdir", "ln", "head", "tail", "sort", "tr", "cut", "test", "true", "false", "python3",
	"perl", "tar", "gzip", "xz", "curl", "which", "id", "uname", "date", "sleep", "kill", "ps"}

// Route previews where a command goes for an app.
func (p *Parkland) Route(key string, q RouteQuery) (RouteResult, error) {
	a, err := p.find(key)
	if err != nil {
		return RouteResult{}, err
	}
	argv := SplitCommand(q.Command)
	s := p.loadSpawn()
	eff := spawnconf.Resolve(s.cfg, a.ID)
	if q.Level != "" {
		l, ok := spawnconf.ParseLevel(q.Level)
		if !ok {
			return RouteResult{}, errors.New("unknown level " + q.Level)
		}
		if eff.Level != l {
			app := s.cfg.Apps[a.ID]
			app.Level = l
			c := s.cfg
			c.Apps = map[string]spawnconf.App{}
			for k, v := range s.cfg.Apps {
				c.Apps[k] = v
			}
			c.Apps[a.ID] = app
			eff = spawnconf.Resolve(c, a.ID)
		}
	}
	status, _ := p.spawnPaths().ReadStatus(a.ID)
	bin := filepath.Join(a.DeployDir, "files", "bin")
	sandboxHas := func(name string) bool {
		switch q.SandboxHas {
		case "yes":
			return true
		case "no":
			return false
		}
		if fi, err := os.Stat(filepath.Join(bin, name)); err == nil && !fi.IsDir() {
			return true
		}
		return slices.Contains(runtimeTools, name)
	}
	hostHas := func(name string) bool {
		switch q.HostHas {
		case "yes":
			return true
		case "no":
			return false
		}
		for _, l := range append(append([]spawnconf.Lookup(nil), status.Forward...), status.Shims...) {
			if l.Name == name {
				return l.Path != ""
			}
		}
		return true
	}
	missing := func(path string) bool {
		if rest, ok := strings.CutPrefix(path, "/app/"); ok {
			_, err := os.Stat(filepath.Join(a.DeployDir, "files", rest))
			return err != nil
		}
		return !sandboxHas(filepath.Base(path))
	}
	cwd := q.Cwd
	if cwd == "" {
		cwd = p.env.Home
	}
	res := RouteResult{Argv: argv, Level: string(eff.Level)}
	if len(argv) > 0 {
		name := filepath.Base(argv[0])
		res.SandboxHas, res.HostHas = sandboxHas(name), hostHas(name)
	}
	d := spawnconf.Route(eff, argv, cwd, spawnconf.Facts{
		PathSearch: true, Path: "/app/bin:/usr/bin",
		SandboxHas: sandboxHas, Missing: missing, HostHas: hostHas,
	})
	res.Where, res.Target, res.Reason, res.AskedHost = d.Where.String(), d.Target, string(d.Reason), d.AskedHost
	return res, nil
}

// SplitCommand splits a command line into words the way a shell would for
// plain words, single and double quotes and backslashes (no expansion).
func SplitCommand(s string) []string {
	var out []string
	var cur strings.Builder
	in := false
	var quote rune
	for i := 0; i < len(s); i++ {
		c := rune(s[i])
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				cur.WriteRune(c)
			}
		case quote == '"':
			switch {
			case c == '"':
				quote = 0
			case c == '\\' && i+1 < len(s) && strings.ContainsRune(`"\$`+"`", rune(s[i+1])):
				i++
				cur.WriteByte(s[i])
			default:
				cur.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote, in = c, true
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			in = true
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(c)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}
