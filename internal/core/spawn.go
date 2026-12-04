package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/parkland/internal/appinfo"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
)

// The flatpark-spawn panel: what spawnconf reads from config.yaml and the
// host side's status file. Changes go through spawnconf.Edit (spawnedit.go).

// FlatpakTalkName is the permission flatpark-spawn needs.
const FlatpakTalkName = "org.freedesktop.Flatpak"

type spawnState struct {
	cfg    spawnconf.Config
	exists bool
	stamp  string // spawnconf.Stamp of what was read, for Edit's Expect
	err    error
}

func (p *Parkland) loadSpawn() spawnState {
	c, exists, stamp, err := spawnconf.LoadStamp(p.spawn.Config, p.env.Home)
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

// talkMismatch: level off with the permission (the app can still reach the
// host itself), or a level set for the app without the permission
// (flatpark-spawn then does nothing at all).
func talkMismatch(eff spawnconf.Effective, talk bool) bool {
	if eff.Level == spawnconf.Off {
		return talk
	}
	return !talk && eff.Configured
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

// LevelInfo is one level with its two fixed lines.
type LevelInfo struct {
	ID        string `json:"id"`
	Host      Text   `json:"host"`      // what the app's normal operation runs on the host
	Malicious Text   `json:"malicious"` // what malicious code in the app can do
}

// Levels are flatpark-spawn's levels, with the two lines its README gives
// each (flatpark-spawn README, Levels).
var Levels = []LevelInfo{
	{"off",
		Text{"Nothing: flatpark-spawn sets nothing up and refuses every request.",
			"无: flatpark-spawn 不做任何设置, 并拒绝所有请求。"},
		Text{"Run any command on the host as you, as long as the app still has the permission. For a real off, also take the permission away.",
			"只要应用仍持有权限, 即可以你的身份在宿主上执行任意命令。彻底关闭需同时收回权限。"}},
	{"explicit",
		Text{"Only what is asked for explicitly: flatpark-spawn CMD, host-spawn, a terminal's host shell, and shims.",
			"仅显式调用: flatpark-spawn CMD、host-spawn、终端的宿主 shell 及 shim。"},
		Text{"Run any command on the host as you.", "以你的身份在宿主上执行任意命令。"}},
	{"listed",
		Text{"The above, and the commands listed under forward.", "上述调用, 以及 forward 中列出的命令。"},
		Text{"Run any command on the host as you.", "以你的身份在宿主上执行任意命令。"}},
	{"fallback",
		Text{"What the sandbox lacks (git, node, gh), and what forward lists; the sandbox's own sh, cat, python3 stay in the sandbox.",
			"沙箱中缺少的命令 (git、node、gh) 及 forward 中列出的命令; 沙箱自带的 sh、cat、python3 仍在沙箱执行。"},
		Text{"Run any command on the host as you.", "以你的身份在宿主上执行任意命令。"}},
	{"full",
		Text{"Everything the host has, the host's copy first, also for names the sandbox has too.",
			"宿主上的所有命令, 优先使用宿主版本, 沙箱中同名的命令也不例外。"},
		Text{"Run any command on the host as you.", "以你的身份在宿主上执行任意命令。"}},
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

	Level string `json:"level"`
	// Source: "apps.<id>" or "default". Own: the file has an apps.<id> for
	// the app (its level or lists), which "follow the global settings"
	// deletes.
	Source  string      `json:"source"`
	Own     bool        `json:"own,omitempty"`
	Default string      `json:"default"`
	Levels  []LevelInfo `json:"levels"`

	Forward []SpawnName `json:"forward"`
	// ForwardUnused: the level does not use forward (explicit, off).
	ForwardUnused bool        `json:"forward_unused,omitempty"`
	Local         []SpawnName `json:"local"`
	Shims         []SpawnName `json:"shims"`

	// TalkName: the app has --talk-name=org.freedesktop.Flatpak (or the
	// whole session bus). Mismatch: see talkMismatch; Active: requests
	// reach the host side at all.
	TalkName bool `json:"talk_name"`
	Mismatch bool `json:"mismatch"`
	// MismatchReason: global-denied-talk when the talk-name is missing
	// because the user global override takes it away ("" otherwise).
	MismatchReason string      `json:"mismatch_reason,omitempty"`
	Active         bool        `json:"active"`
	Status         SpawnStatus `json:"status"`

	// Global settings (the global page). Installed: the extension
	// (runtime/org.flatpark.Spawn) is deployed in some installation; without
	// it the settings do nothing and the page shows them greyed out.
	Installed         bool     `json:"installed"`
	UseLoginShellPath bool     `json:"use_login_shell_path,omitempty"`
	IncludePath       []string `json:"include_path,omitempty"`
	ExcludePath       []string `json:"exclude_path,omitempty"`
	Apps              []string `json:"apps,omitempty"`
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

func (p *Parkland) spawnPanel(a *installs.App, st *perms.Stack, s spawnState) *SpawnPanel {
	panel := &SpawnPanel{App: a.ID, ConfigPath: p.spawn.Config}
	s.fill(panel)
	eff := spawnconf.Resolve(s.cfg, a.ID)
	app, own := s.cfg.Apps[a.ID]
	panel.Own = own
	panel.Level = string(eff.Level)
	panel.Source = "default"
	if eff.Configured && app.Level != "" {
		panel.Source = "apps." + a.ID
	}
	panel.TalkName = hasTalkName(st.Effective())
	panel.Mismatch = talkMismatch(eff, panel.TalkName)
	if panel.Mismatch {
		panel.MismatchReason = spawnTalkReason(st, panel.TalkName)
	}
	panel.Active = panel.TalkName && eff.Level != spawnconf.Off

	status, err := p.spawn.ReadStatus(a.ID)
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
	panel := &SpawnPanel{ConfigPath: p.spawn.Config}
	s.fill(panel)
	panel.Level = string(s.cfg.Default)
	panel.Source = "default"
	panel.Installed = p.spawnInstalled()
	panel.UseLoginShellPath = s.cfg.UseLoginShellPath
	panel.IncludePath, panel.ExcludePath = s.cfg.IncludePath, s.cfg.ExcludePath
	panel.Shims = merged(nil, s.cfg.Shims, s.cfg.Shims, nil)
	panel.Local = merged(nil, s.cfg.Local, s.cfg.Local, nil)
	panel.Forward = []SpawnName{}
	for id := range s.cfg.Apps {
		panel.Apps = append(panel.Apps, id)
	}
	slices.Sort(panel.Apps)
	return panel
}

// spawnInstalled: some installation has the extension deployed
// (runtime/org.flatpark.Spawn/<arch>/<branch>/active), as installing an app
// that declares it pulls it in.
func (p *Parkland) spawnInstalled() bool {
	for _, in := range p.Installations() {
		m, _ := filepath.Glob(filepath.Join(in.Path, "runtime", SpawnExtension, "*", "*", "active"))
		for _, d := range m {
			if fi, err := os.Stat(d); err == nil && fi.IsDir() {
				return true
			}
		}
	}
	return false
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
	status, _ := p.spawn.ReadStatus(a.ID)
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
