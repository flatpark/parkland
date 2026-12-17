package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/flatpark/parkland/internal/diskuse"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/keyfile"
)

// The global page's Remotes tab: every installation's remotes, what is
// installed from each, and adding, deleting, enabling and disabling them.
// Listing reads the host's `flatpak remotes` in the management mode (it
// also sees /etc/flatpak/remotes.d), else the installations' repo/config
// when the sandbox can read it. Every change runs the host's flatpak, as
// uninstalling does. Flathub and FlatPark are never deleted or disabled:
// Parkland itself comes from FlatPark and runs on a Flathub runtime.

// RemoteRow is one remote of one installation.
type RemoteRow struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	URL   string `json:"url,omitempty"`
	// Installation is its name (user, system, system (<id>)); InstallPath
	// names it in the calls back.
	Installation string `json:"installation"`
	InstallKind  string `json:"install_kind"`
	InstallPath  string `json:"install_path"`
	Disabled     bool   `json:"disabled,omitempty"`
	// What the remote says of itself (its .flatpakrepo file's Comment,
	// Description, Homepage), with Parkland's own title and homepage of a
	// known remote where it says nothing; Priority and Collection as
	// flatpak keeps them ("" unset).
	Comment     string `json:"comment,omitempty"`
	Description string `json:"description,omitempty"`
	Homepage    string `json:"homepage,omitempty"`
	Priority    string `json:"priority,omitempty"`
	Collection  string `json:"collection,omitempty"`
	// Partial: the installation's remotes could not be read, so the row
	// only knows a name its apps or runtimes were installed from.
	Partial bool `json:"partial,omitempty"`
	// Options are flatpak's other options of it (no-gpg-verify,
	// no-enumerate, ...), as `flatpak remotes` shows them.
	Options []string `json:"options,omitempty"`
	// Protected: Flathub or FlatPark, which Parkland needs; it is neither
	// deleted nor disabled.
	Protected bool `json:"protected,omitempty"`
	// Apps are the listed apps installed from it (their keys and names);
	// Runtimes the number of runtimes and extensions.
	Apps     []RemoteApp `json:"apps"`
	Runtimes int         `json:"runtimes"`
}

// RemoteApp is an app installed from a remote.
type RemoteApp struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// RemotePreset is a remote the add dialog offers by name.
type RemotePreset struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	// Repo is its .flatpakrepo file (URL and GPG key in one), or an OCI
	// registry's URL.
	Repo     string `json:"repo"`
	URL      string `json:"url"`
	Homepage string `json:"homepage,omitempty"`
}

// RemoteInstallation is an installation remotes can be added to.
type RemoteInstallation struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
}

// Remotes is the Remotes tab.
type Remotes struct {
	Remotes       []RemoteRow          `json:"remotes"`
	Installations []RemoteInstallation `json:"installations"`
	Presets       []RemotePreset       `json:"presets"`
	// SelfInstall is the path of the installation Parkland runs from (""
	// unknown): the add dialog's first choice.
	SelfInstall string `json:"self_install,omitempty"`
	// Unread are the installations whose remotes could not be read (the
	// sandbox cannot read repo/config and the management mode is off, or
	// the host's flatpak failed: Errors).
	Unread     []string   `json:"unread,omitempty"`
	Errors     []string   `json:"errors,omitempty"`
	Management Management `json:"management"`
}

// RemoteAdd is a remote to add: Location is a .flatpakrepo file (URL or
// a path on the host) or a repository URL; Title is optional.
type RemoteAdd struct {
	Install  string `json:"install"` // installation path
	Name     string `json:"name"`
	Title    string `json:"title,omitempty"`
	Location string `json:"location"`
}

// Errors of the remote actions.
var (
	// ErrProtectedRemote: Flathub or FlatPark.
	ErrProtectedRemote = errors.New("Parkland needs this remote: it is not deleted or disabled")
	// ErrRemoteExists: the installation has a remote of that name.
	ErrRemoteExists = errors.New("the installation already has a remote of this name")
	// ErrNoRemote: the installation has no remote of that name.
	ErrNoRemote = errors.New("no such remote")
	// ErrRemoteName, ErrRemoteLocation: what flatpak would not take (or
	// would take as an option).
	ErrRemoteName     = errors.New("a remote name is letters, digits and . _ -, not starting with . or -")
	ErrRemoteLocation = errors.New("give a .flatpakrepo URL or path, or a repository URL")
)

var remoteNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// protectedRemote tells Flathub and FlatPark by URL (any name), or by
// name when the URL is not known. Flathub's beta repository and
// FlatPark's PR test repositories are not protected.
func protectedRemote(name, rawURL string) bool {
	if rawURL == "" {
		return name == "flathub" || name == "flatpark"
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	path := strings.Trim(u.Path, "/")
	switch host {
	case "dl.flathub.org", "flathub.org":
		return path == "repo"
	case "dl.flatpark.org":
		return path == ""
	}
	return false
}

// remoteList is one installation's remotes as read.
type remoteList struct {
	rows []RemoteRow
	ok   bool
	err  string
}

// hostRemotes asks the host's flatpak for an installation's remotes.
func (p *Parkland) hostRemotes(ctx context.Context, in installs.Installation) remoteList {
	r := p.runHost(ctx, p.hostCommand("flatpak", "remotes", InstallationFlag(in), "--show-disabled", "--columns="+remoteColumns))
	if !r.OK {
		return remoteList{err: fmt.Sprintf("flatpak remotes %s: %s %s", InstallationFlag(in), r.Error, strings.TrimSpace(r.Output))}
	}
	return remoteList{rows: parseRemotes(r.Output), ok: true}
}

// remoteColumns are the columns asked of `flatpak remotes`, in the order
// parseRemotes reads them (the free text last).
const remoteColumns = "name,title,url,collection,priority,options,homepage,comment,description"

// parseRemotes reads `flatpak remotes --columns=` remoteColumns
// when its output is not a terminal: a line for each, tab-separated,
// "-" for an empty cell. The options are comma-separated and include the
// installation's name, which is dropped (the row has it).
func parseRemotes(out string) []RemoteRow {
	var rows []RemoteRow
	cell := func(s string) string {
		s = strings.TrimSpace(s)
		if s == "-" {
			return ""
		}
		return s
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 6 || cell(f[0]) == "" {
			continue
		}
		at := func(i int) string {
			if i < len(f) {
				return cell(f[i])
			}
			return ""
		}
		row := RemoteRow{Name: at(0), Title: at(1), URL: at(2), Collection: at(3), Priority: at(4),
			Homepage: at(6), Comment: at(7), Description: at(8)}
		for _, o := range strings.Split(at(5), ",") {
			switch o = strings.TrimSpace(o); {
			case o == "":
			case o == "disabled":
				row.Disabled = true
			case o == "user" || o == "system" || strings.HasPrefix(o, "system ("):
				// the installation
			default:
				row.Options = append(row.Options, o)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// fileRemotes reads an installation's remotes from its repo/config.
func fileRemotes(in installs.Installation) remoteList {
	data, err := os.ReadFile(filepath.Join(in.Path, "repo", "config"))
	if errors.Is(err, os.ErrNotExist) {
		if _, serr := os.Stat(filepath.Join(in.Path, "repo")); errors.Is(serr, os.ErrNotExist) {
			return remoteList{ok: true} // no repository yet: no remotes
		}
	}
	if err != nil {
		return remoteList{}
	}
	kf, err := keyfile.Parse(data)
	if err != nil {
		return remoteList{err: fmt.Sprintf("%s: %v", filepath.Join(in.Path, "repo", "config"), err)}
	}
	var rows []RemoteRow
	for _, g := range kf.Groups() {
		name, ok := strings.CutPrefix(g, `remote "`)
		if !ok || !strings.HasSuffix(name, `"`) {
			continue
		}
		row := RemoteRow{Name: strings.TrimSuffix(name, `"`)}
		row.URL, _ = kf.String(g, "url")
		row.Title, _ = kf.String(g, "xa.title")
		row.Comment, _ = kf.String(g, "xa.comment")
		row.Description, _ = kf.String(g, "xa.description")
		row.Homepage, _ = kf.String(g, "xa.homepage")
		row.Priority, _ = kf.String(g, "xa.prio")
		row.Collection, _ = kf.String(g, "collection-id")
		if v, _ := kf.String(g, "xa.disable"); v == "true" {
			row.Disabled = true
		}
		if v, _ := kf.String(g, "gpg-verify"); v == "false" {
			row.Options = append(row.Options, "no-gpg-verify")
		}
		if v, _ := kf.String(g, "xa.noenumerate"); v == "true" {
			row.Options = append(row.Options, "no-enumerate")
		}
		rows = append(rows, row)
	}
	return remoteList{rows: rows, ok: true}
}

// remotesOf reads an installation's remotes: from the host in the
// management mode, else from repo/config.
func (p *Parkland) remotesOf(ctx context.Context, in installs.Installation, active bool) remoteList {
	if active {
		return p.hostRemotes(ctx, in)
	}
	return fileRemotes(in)
}

// runtimeOrigins counts an installation's runtimes by their origin.
func runtimeOrigins(in installs.Installation) map[string]int {
	out := map[string]int{}
	for _, r := range diskuse.Runtimes(in.Path) {
		data, err := os.ReadFile(filepath.Join(r.Dir, "deploy"))
		if err != nil {
			continue
		}
		if d, err := installs.ParseDeployData(data); err == nil {
			out[d.Origin]++
		}
	}
	return out
}

// Remotes lists every installation's remotes.
func (p *Parkland) Remotes(ctx context.Context) *Remotes {
	p.mu.Lock()
	insts, apps := p.insts, p.apps
	p.mu.Unlock()
	mg := p.Management()
	res := &Remotes{Remotes: []RemoteRow{}, Installations: []RemoteInstallation{}, Management: mg}
	for _, k := range knownRemotes {
		if k.preset {
			res.Presets = append(res.Presets, RemotePreset{Name: k.name, Title: k.title, Repo: k.repo, URL: k.url, Homepage: k.homepage})
		}
	}
	for _, a := range apps {
		if a.ID == SelfID && (res.SelfInstall == "" || a.Installation.IsUser()) {
			res.SelfInstall = a.Installation.Path
		}
	}
	for _, in := range insts {
		res.Installations = append(res.Installations, RemoteInstallation{Name: in.Name(), Kind: kindOf(in), Path: in.Path})
		l := p.remotesOf(ctx, in, mg.Active)
		rts := runtimeOrigins(in)
		if !l.ok {
			res.Unread = append(res.Unread, in.Name())
			if l.err != "" {
				res.Errors = append(res.Errors, l.err)
			}
			l.rows = originRemotes(in, apps, rts)
		}
		for _, row := range l.rows {
			row.Installation, row.InstallKind, row.InstallPath = in.Name(), kindOf(in), in.Path
			if k := knownRemoteOf(row.Name, row.URL); k != nil {
				if row.Title == "" {
					row.Title = k.title
				}
				if row.Homepage == "" {
					row.Homepage = k.homepage
				}
			}
			row.Protected = protectedRemote(row.Name, row.URL)
			row.Apps = []RemoteApp{}
			for _, a := range apps {
				if a.Installation.Path == in.Path && a.Origin == row.Name {
					row.Apps = append(row.Apps, RemoteApp{Key: rowKey(a), Name: a.Name})
				}
			}
			row.Runtimes = rts[row.Name]
			res.Remotes = append(res.Remotes, row)
		}
	}
	return res
}

// originRemotes stands in for an installation's remotes that could not be
// read: the names its apps and runtimes were installed from (a known
// remote's URL when the name is one), marked Partial.
func originRemotes(in installs.Installation, apps []*installs.App, rts map[string]int) []RemoteRow {
	seen := map[string]bool{}
	var names []string
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, a := range apps {
		if a.Installation.Path == in.Path {
			add(a.Origin)
		}
	}
	for n := range rts {
		add(n)
	}
	sort.Strings(names)
	rows := make([]RemoteRow, 0, len(names))
	for _, n := range names {
		row := RemoteRow{Name: n, Partial: true}
		if k := knownRemoteOf(n, ""); k != nil {
			row.URL = k.url
		}
		rows = append(rows, row)
	}
	return rows
}

// remoteInstallation is the installation at path.
func (p *Parkland) remoteInstallation(path string) (installs.Installation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, in := range p.insts {
		if in.Path == path {
			return in, nil
		}
	}
	return installs.Installation{}, ErrNotListed
}

// findRemote is remote name of the installation at path, as the host
// lists it now.
func (p *Parkland) findRemote(ctx context.Context, path, name string) (installs.Installation, *RemoteRow, error) {
	in, err := p.remoteInstallation(path)
	if err != nil {
		return in, nil, err
	}
	if !p.Management().Active {
		return in, nil, ErrNoManagement
	}
	l := p.hostRemotes(ctx, in)
	if !l.ok {
		return in, nil, errors.New(l.err)
	}
	for i := range l.rows {
		if l.rows[i].Name == name {
			return in, &l.rows[i], nil
		}
	}
	return in, nil, fmt.Errorf("%s: %w", name, ErrNoRemote)
}

// AddRemote adds a remote (`flatpak remote-add`; a .flatpakrepo location
// brings its URL and GPG key).
func (p *Parkland) AddRemote(ctx context.Context, a RemoteAdd) (*HostResult, error) {
	a.Name, a.Title, a.Location = strings.TrimSpace(a.Name), strings.TrimSpace(a.Title), strings.TrimSpace(a.Location)
	if !remoteNameRe.MatchString(a.Name) {
		return nil, ErrRemoteName
	}
	if a.Location == "" || strings.HasPrefix(a.Location, "-") || strings.ContainsAny(a.Location, "\n\r") || strings.ContainsAny(a.Title, "\n\r") {
		return nil, ErrRemoteLocation
	}
	in, row, err := p.findRemote(ctx, a.Install, a.Name)
	if err != nil && !errors.Is(err, ErrNoRemote) {
		return nil, err
	}
	if row != nil {
		return nil, fmt.Errorf("%s: %w", a.Name, ErrRemoteExists)
	}
	argv := []string{"flatpak", "remote-add", InstallationFlag(in)}
	if a.Title != "" {
		argv = append(argv, "--title="+a.Title)
	}
	argv = append(argv, a.Name, a.Location)
	r := p.runHost(ctx, p.hostCommand(argv...))
	p.Rescan()
	return &r, nil
}

// DeleteRemote deletes a remote (`flatpak remote-delete --force`: what is
// installed from it stays, without updates). Flathub and FlatPark are
// refused.
func (p *Parkland) DeleteRemote(ctx context.Context, path, name string) (*HostResult, error) {
	in, row, err := p.findRemote(ctx, path, name)
	if err != nil {
		return nil, err
	}
	if row.Protected = protectedRemote(row.Name, row.URL); row.Protected {
		return nil, fmt.Errorf("%s: %w", name, ErrProtectedRemote)
	}
	r := p.runHost(ctx, p.hostCommand("flatpak", "remote-delete", InstallationFlag(in), "--force", name))
	p.Rescan()
	return &r, nil
}

// SetRemoteEnabled enables or disables a remote (`flatpak remote-modify
// --enable/--disable`). Flathub and FlatPark are not disabled.
func (p *Parkland) SetRemoteEnabled(ctx context.Context, path, name string, on bool) (*HostResult, error) {
	in, row, err := p.findRemote(ctx, path, name)
	if err != nil {
		return nil, err
	}
	if !on && protectedRemote(row.Name, row.URL) {
		return nil, fmt.Errorf("%s: %w", name, ErrProtectedRemote)
	}
	flag := "--disable"
	if on {
		flag = "--enable"
	}
	r := p.runHost(ctx, p.hostCommand("flatpak", "remote-modify", InstallationFlag(in), flag, name))
	return &r, nil
}
