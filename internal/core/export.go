package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/flatpark/rpak/patches"

	"github.com/flatpark/parkland/internal/installs"
)

// Export (the global page's Export tab, flatpark/parkland#32): a shell
// script that sets up this machine's apps and overrides on another one.
// Its first part writes the override files as they are (a heredoc each,
// the old file kept as .parkland-bak), not `flatpak override` flags: the
// file is what flatpak reads, and turning it back into flags would have
// to map every negation and unset. The second part adds the remotes and
// installs the apps, through rpak when an app has an rpak patch (rpak
// install with the patch's flags installs it patched again).
//
// The script runs as the user: user overrides go to the user's flatpak
// directory, and only the system-level ones are written with sudo.

// ExportOptions say what the script holds.
type ExportOptions struct {
	// Exclude are the apps left out (ExportApp.Key); every other installed
	// app the script can install is exported, with its overrides (user,
	// and system-level when System). An app it cannot install (Skip) is
	// never exported.
	Exclude []string `json:"exclude"`
	// Global: the user global override. System: the system-level
	// overrides (the global one and the exported system apps'), written
	// with sudo.
	Global bool `json:"global"`
	System bool `json:"system"`
	// Rpak installs with rpak instead of flatpak (always, when an exported
	// app has an rpak patch).
	Rpak bool `json:"rpak"`
	// Compact leaves out the comments and puts each install on one line.
	Compact bool `json:"compact"`
}

// ExportApp is an app the export can hold: one deployed branch.
type ExportApp struct {
	// Key is installation/ref (user/app/ID/ARCH/BRANCH); Row the app list
	// row it belongs to (for its icon).
	Key  string `json:"key"`
	Row  string `json:"row"`
	ID   string `json:"id"`
	Name string `json:"name"`
	Ref  string `json:"ref"`
	// Origin is the remote it is installed from (the upstream one for an
	// rpak-patched app).
	Origin      string `json:"origin"`
	InstallKind string `json:"install_kind"`
	// Override: it has a user override; Patched: an rpak patch; Skip why
	// the script cannot install it ("" it can): local (a local repository
	// or bundle) or patch (an rpak patch kind Parkland does not know).
	Override bool   `json:"override,omitempty"`
	Patched  bool   `json:"patched,omitempty"`
	Skip     string `json:"skip,omitempty"`
}

// ExportResult is the script and what the page says about it.
type ExportResult struct {
	Script string `json:"script"`
	// Apps are all the installed apps (those with Skip cannot be chosen);
	// Selected how many are exported.
	Apps     []ExportApp `json:"apps"`
	Selected int         `json:"selected"`
	// HasGlobal: there is a user global override; HasSystem: there are
	// system-level overrides (the System option is only offered then).
	HasGlobal bool `json:"has_global"`
	HasSystem bool `json:"has_system"`
	// Overrides counts the override files in the script.
	Overrides int `json:"overrides"`
	// Patched is the number of exported apps with an rpak patch; then the
	// script needs rpak (RpakForced).
	Patched    int  `json:"patched"`
	RpakForced bool `json:"rpak_forced"`
	Rpak       bool `json:"rpak"`
	// Unresolved are remotes the script cannot add (the user adds them
	// first).
	Unresolved []string `json:"unresolved,omitempty"`
}

// knownRemote is a remote whose .flatpakrepo file is known: remote-add
// with it is one command, the GPG key included (an OCI registry needs no
// key: repo is its URL). Remotes are matched by URL (repo/config), or by
// name when the URL cannot be read. Title and homepage fill in what a
// remote's own configuration leaves out; preset: the Remotes tab's add
// dialog offers it (Flathub and FlatPark for an installation that lacks
// them, as Parkland's own has them). The others were discussed in
// flatpark#1664.
type knownRemote struct {
	name, url, repo string
	title, homepage string
	preset          bool
}

var knownRemotes = []knownRemote{
	{name: "flathub", url: "https://dl.flathub.org/repo/", repo: "https://dl.flathub.org/repo/flathub.flatpakrepo",
		title: "Flathub", homepage: "https://flathub.org/", preset: true},
	{name: "flatpark", url: "https://dl.flatpark.org/", repo: "https://dl.flatpark.org/flatpark.flatpakrepo",
		title: "FlatPark", homepage: "https://flatpark.org/", preset: true},
	{name: "flathub-beta", url: "https://dl.flathub.org/beta-repo/", repo: "https://dl.flathub.org/beta-repo/flathub-beta.flatpakrepo",
		title: "Flathub Beta", homepage: "https://docs.flathub.org/docs/for-users/installation#flathub-beta-repository", preset: true},
	{name: "gnome-nightly", url: "https://nightly.gnome.org/repo/", repo: "https://nightly.gnome.org/gnome-nightly.flatpakrepo",
		title: "GNOME Nightly", homepage: "https://nightly.gnome.org/", preset: true},
	{name: "cosmic", url: "https://apt.pop-os.org/cosmic/", repo: "https://apt.pop-os.org/cosmic/cosmic.flatpakrepo",
		title: "COSMIC", homepage: "https://system76.com/cosmic", preset: true},
	{name: "appcenter", url: "https://flatpak.elementaryos.org/repo/", repo: "https://flatpak.elementary.io/repo.flatpakrepo",
		title: "AppCenter", homepage: "https://appcenter.elementary.io/", preset: true},
	{name: "fedora", url: "oci+https://registry.fedoraproject.org", repo: "oci+https://registry.fedoraproject.org",
		title: "Fedora Flatpaks", homepage: "https://fedoraproject.org/wiki/Flatpak", preset: true},
}

// knownRemoteOf is the known remote that remote name with url is ("" url:
// not readable, matched by name); nil when it is none of them.
func knownRemoteOf(name, url string) *knownRemote {
	norm := func(s string) string { return strings.TrimSuffix(s, "/") }
	for i, k := range knownRemotes {
		if url != "" && norm(url) == norm(k.url) || url == "" && name == k.name {
			return &knownRemotes[i]
		}
	}
	return nil
}

// flatpakrepoOf is the .flatpakrepo URL of remote name with url ("" when
// the URL is not known).
func flatpakrepoOf(name, url string) string {
	if k := knownRemoteOf(name, url); k != nil {
		return k.repo
	}
	return ""
}

// sq quotes s for sh when it needs quoting.
func sq(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:,+@%") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// exportOverride is an override file the script writes.
type exportOverride struct {
	name   string // file name in overrides/: global or an app id
	data   []byte
	system bool
}

// exportInstall is one install command: refs of one installation from
// one remote, with the rpak patch flags they share.
type exportInstall struct {
	inst   installs.Installation
	remote string
	flags  []string
	refs   []string
}

type exportRemote struct {
	inst      installs.Installation
	name, url string
	repo      string // .flatpakrepo URL, "" unresolved
}

// patchFlags are the rpak install flags that patch an app as record pa
// says; ok is false when it has a kind rpak install cannot be given.
func patchFlags(pa patches.App) (flags []string, ok bool) {
	if r := pa.ForceRuntime; r != nil {
		if r.Target == "" || r.Target == "latest" {
			flags = append(flags, "--force-runtime")
		} else {
			flags = append(flags, "--force-runtime="+r.Target)
		}
	}
	if x := pa.ExtraData; x != nil {
		srcs := append([]patches.Source(nil), x.Sources...)
		sort.Slice(srcs, func(i, j int) bool { return srcs[i].Name < srcs[j].Name })
		for _, s := range srcs {
			flags = append(flags, "--extra-data="+s.Name+"="+s.URL)
		}
	}
	return flags, len(pa.Other) == 0
}

func instOrder(in installs.Installation) string {
	if in.IsUser() {
		return "0"
	}
	if in.Kind == installs.KindSystemDefault {
		return "1"
	}
	return "2" + in.ID
}

// exportPlan is how an app is installed: from remote with rpak's flags
// ("" skip when it cannot be).
type exportPlan struct {
	remote, url string
	flags       []string
	skip        string
}

func planApp(a *installs.App, remotes map[string]map[string]string, pats map[string]map[string]patches.App) exportPlan {
	pl := exportPlan{remote: a.Origin}
	if pa, ok := pats[a.Installation.Path][a.Ref()]; ok && isPatched(pats, a) {
		if pa.Remote() != "" {
			pl.remote = pa.Remote()
		}
		f, ok := patchFlags(pa)
		if !ok {
			pl.skip = "patch"
			return pl
		}
		pl.flags = f
	}
	pl.url = remotes[a.Installation.Path][pl.remote]
	if pl.remote == patches.LocalRemote || strings.HasPrefix(pl.url, "file:") {
		pl.skip = "local"
		return pl
	}
	// A known remote goes by its usual name, whatever it is called here,
	// so it is not added twice where it already is.
	if k := knownRemoteOf(pl.remote, pl.url); k != nil {
		pl.remote = k.name
	}
	return pl
}

// exportKey is an app's ExportApp.Key.
func exportKey(a *installs.App) string { return instKey(a.Installation) + "/" + a.Ref() }

// Export builds the script.
func (p *Parkland) Export(o ExportOptions) *ExportResult {
	p.mu.Lock()
	all, rows, remotes, pats := p.allApps, p.apps, p.remotes, p.patches
	p.mu.Unlock()
	res := &ExportResult{Apps: []ExportApp{}}
	names := map[string]string{}
	for _, a := range rows {
		names[rowKey(a)] = a.Name
	}
	exclude := map[string]bool{}
	for _, k := range o.Exclude {
		exclude[k] = true
	}
	exists := func(dir, name string) bool {
		_, err := os.Stat(filepath.Join(dir, "overrides", name))
		return err == nil
	}

	sorted := append([]*installs.App(nil), all...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if x, y := instOrder(a.Installation), instOrder(b.Installation); x != y {
			return x < y
		}
		return a.Ref() < b.Ref()
	})

	// The apps to choose from, and the chosen ones' plans.
	var chosen []*installs.App
	plans := map[*installs.App]exportPlan{}
	userIDs, sysIDs := map[string]bool{}, map[string]bool{}
	for _, a := range sorted {
		pl := planApp(a, remotes, pats)
		name := names[rowKey(a)]
		if name == "" {
			name = a.ID
		}
		res.Apps = append(res.Apps, ExportApp{Key: exportKey(a), Row: rowKey(a), ID: a.ID, Name: name, Ref: a.Ref(),
			Origin: pl.remote, InstallKind: kindOf(a.Installation), Override: exists(p.paths.UserDir, a.ID),
			Patched: isPatched(pats, a), Skip: pl.skip})
		if a.Installation.Kind == installs.KindSystemDefault && exists(p.paths.SystemDir, a.ID) {
			res.HasSystem = true
		}
		if exclude[exportKey(a)] || pl.skip != "" {
			continue
		}
		chosen = append(chosen, a)
		plans[a] = pl
		userIDs[a.ID] = true
		if a.Installation.Kind == installs.KindSystemDefault {
			sysIDs[a.ID] = true
		}
	}
	res.Selected = len(chosen)
	res.HasGlobal = exists(p.paths.UserDir, "global")
	if exists(p.paths.SystemDir, "global") {
		res.HasSystem = true
	}

	// Overrides: the user global, the chosen apps' user overrides; the
	// system global and the chosen system apps' system-level ones.
	var ovs []exportOverride
	read := func(dir, name string, system bool) {
		if data, err := os.ReadFile(filepath.Join(dir, "overrides", name)); err == nil {
			ovs = append(ovs, exportOverride{name: name, data: data, system: system})
		}
	}
	if o.Global {
		read(p.paths.UserDir, "global", false)
	}
	for _, id := range sortedKeys(userIDs) {
		read(p.paths.UserDir, id, false)
	}
	if o.System {
		read(p.paths.SystemDir, "global", true)
		for _, id := range sortedKeys(sysIDs) {
			read(p.paths.SystemDir, id, true)
		}
	}
	res.Overrides = len(ovs)

	// Installs: grouped by installation and remote; patched apps from their
	// upstream remote, with their patch's flags.
	var cmds []*exportInstall
	remoteSeen := map[string]*exportRemote{}
	var rems []*exportRemote
	group := map[string]*exportInstall{}
	for _, a := range chosen {
		if isPatched(pats, a) {
			res.Patched++
		}
		pl := plans[a]
		rk := a.Installation.Path + "\x00" + pl.remote
		if remoteSeen[rk] == nil {
			r := &exportRemote{inst: a.Installation, name: pl.remote, url: pl.url, repo: flatpakrepoOf(pl.remote, pl.url)}
			remoteSeen[rk] = r
			rems = append(rems, r)
			if r.repo == "" {
				res.Unresolved = append(res.Unresolved, pl.remote)
			}
		}
		gk := rk + "\x00" + strings.Join(pl.flags, " ")
		// An extra-data patch is per app (rpak patches one app at a time).
		if hasExtraData(pl.flags) {
			gk += "\x00" + a.Ref()
		}
		g := group[gk]
		if g == nil {
			g = &exportInstall{inst: a.Installation, remote: pl.remote, flags: pl.flags}
			group[gk] = g
			cmds = append(cmds, g)
		}
		g.refs = append(g.refs, a.Ref())
	}
	// Unpatched installs first, then the patched ones.
	sort.SliceStable(cmds, func(i, j int) bool { return len(cmds[i].flags) == 0 && len(cmds[j].flags) > 0 })
	res.RpakForced = res.Patched > 0
	res.Rpak = o.Rpak || res.RpakForced
	res.Unresolved = dedupe(res.Unresolved)
	res.Script = renderExport(o, res, ovs, rems, cmds, time.Now())
	return res
}

// isPatched: app a has an rpak record (only the user installation is
// patched, and records of apps since uninstalled are not matched).
func isPatched(pats map[string]map[string]patches.App, a *installs.App) bool {
	_, ok := pats[a.Installation.Path][a.Ref()]
	return ok && a.Installation.IsUser()
}

func hasExtraData(flags []string) bool {
	for _, f := range flags {
		if strings.HasPrefix(f, "--extra-data=") {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dedupe(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range s {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// heredocEnd is a heredoc delimiter that is no line of data.
func heredocEnd(data []byte) string {
	end := "PARKLAND_EOF"
	for i := 1; ; i++ {
		clash := false
		for _, l := range strings.Split(string(data), "\n") {
			if l == end {
				clash = true
				break
			}
		}
		if !clash {
			return end
		}
		end = fmt.Sprintf("PARKLAND_EOF_%d", i)
	}
}

func renderExport(o ExportOptions, res *ExportResult, ovs []exportOverride, rems []*exportRemote, cmds []*exportInstall, now time.Time) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	c := func(format string, a ...any) {
		if !o.Compact {
			w("# "+format+"\n", a...)
		}
	}
	blank := func() {
		if !o.Compact {
			b.WriteString("\n")
		}
	}
	w("#!/bin/sh\n")
	napps := 0
	for _, g := range cmds {
		napps += len(g.refs)
	}
	c("Exported by Parkland on %s: %d apps to install, %d override files.", now.Format("2006-01-02"), napps, len(ovs))
	c("Run it as your user (sh FILE); it asks for sudo where it needs root.")
	c("An override file it replaces is kept as FILE.parkland-bak.")
	w("set -u\n")
	w("if [ \"$(id -u)\" = 0 ]; then echo 'parkland: run this as your user, not root' >&2; exit 1; fi\n")
	fp := "flatpak"
	if res.Rpak && len(cmds) > 0 {
		fp = "rpak"
		if res.RpakForced {
			c("rpak: %d apps have rpak patches, installed patched again.", res.Patched)
		}
		w("command -v rpak >/dev/null 2>&1 || { echo 'parkland: needs rpak: https://github.com/flatpark/rpak' >&2; exit 1; }\n")
	}
	w("fail=0\n")
	w("run() { \"$@\" || { echo \"parkland: failed: $*\" >&2; fail=1; }; }\n")

	var user, sys []exportOverride
	for _, ov := range ovs {
		if ov.system {
			sys = append(sys, ov)
		} else {
			user = append(user, ov)
		}
	}
	put := func(fn, dir string, ov exportOverride) {
		end := heredocEnd(ov.data)
		data := string(ov.data)
		if data != "" && !strings.HasSuffix(data, "\n") {
			data += "\n"
		}
		w("%s \"$%s/%s\" <<'%s'\n%s%s\n", fn, dir, ov.name, end, data, end)
	}
	if len(user) > 0 {
		blank()
		c("User overrides")
		w("ov=\"${FLATPAK_USER_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/flatpak}/overrides\"\n")
		w("mkdir -p \"$ov\" || exit 1\n")
		w("put() { { [ ! -e \"$1\" ] || cp -p \"$1\" \"$1.parkland-bak\"; } && cat > \"$1\" || { echo \"parkland: cannot write $1\" >&2; fail=1; }; }\n")
		for _, ov := range user {
			put("put", "ov", ov)
		}
	}
	if len(sys) > 0 {
		blank()
		c("System-level overrides (root: sudo)")
		w("sov=\"${FLATPAK_SYSTEM_DIR:-/var/lib/flatpak}/overrides\"\n")
		w("sudo mkdir -p \"$sov\" || exit 1\n")
		w("sput() { sudo sh -c '{ [ ! -e \"$1\" ] || cp -p \"$1\" \"$1.parkland-bak\"; } && cat > \"$1\"' sh \"$1\" || { echo \"parkland: cannot write $1\" >&2; fail=1; }; }\n")
		for _, ov := range sys {
			put("sput", "sov", ov)
		}
	}
	if len(rems) > 0 {
		blank()
		c("Remotes")
		for _, r := range rems {
			if r.repo != "" {
				w("run flatpak remote-add %s --if-not-exists %s %s\n", InstallationFlag(r.inst), sq(r.name), r.repo)
				continue
			}
			if r.url != "" {
				w("# remote %s (%s %s) is not one Parkland knows: add it first, from its .flatpakrepo file\n", r.name, InstallationFlag(r.inst), r.url)
			} else {
				w("# remote %s (%s) is not one Parkland knows: add it first, from its .flatpakrepo file\n", r.name, InstallationFlag(r.inst))
			}
		}
	}
	if len(cmds) > 0 {
		blank()
		c("Apps")
		for _, g := range cmds {
			args := []string{"run", fp, "install", InstallationFlag(g.inst), "-y", "--noninteractive", "--or-update"}
			for _, f := range g.flags {
				args = append(args, sq(f))
			}
			args = append(args, sq(g.remote))
			if o.Compact {
				for _, r := range g.refs {
					args = append(args, sq(r))
				}
				w("%s\n", strings.Join(args, " "))
				continue
			}
			w("%s", strings.Join(args, " "))
			for _, r := range g.refs {
				w(" \\\n  %s", sq(r))
			}
			w("\n")
		}
	}
	blank()
	w("[ \"$fail\" = 0 ] || echo 'parkland: some steps failed, see above' >&2\n")
	w("exit \"$fail\"\n")
	return b.String()
}

// kindOf is user or system (AppRow.InstallKind).
func kindOf(in installs.Installation) string {
	if in.IsUser() {
		return "user"
	}
	return "system"
}
