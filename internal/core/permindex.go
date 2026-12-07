package core

import (
	"fmt"
	"sort"
	"strings"

	"github.com/flatpark/parkland/internal/diskuse"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
)

// The permission index behind the app list's "by permission" filter
// (Flatseal #845, #793; parkland#29): for every permission, which apps
// have it in effect, which asked for it in the manifest and lost it, and
// where that comes from. Access through a wider grant counts: home and
// host reach every path under them, the whole session bus reaches every
// name on it, org.kde.* reaches org.kde.X; a revoked ~/Downloads is still
// reached through home (flatpak only drops the entry, it hides nothing).

// PermIndex is every permission the list can be filtered by.
type PermIndex struct {
	Terms []PermTerm `json:"terms"`
}

// PermTerm is one permission: a catalogue switch, or one value of a list
// (a path, a bus name, a variable) that some app has or that is worth
// asking about (the common paths).
type PermTerm struct {
	// ID is the entry for a switch, "<entry>=<name>" for a list value.
	ID    string `json:"id"`
	Entry string `json:"entry"`
	Group string `json:"group"`
	// Name is the list value ("" for a switch); Label the switch's label.
	Name  string `json:"name,omitempty"`
	Label *Text  `json:"label,omitempty"`
	// Path is where a filesystem value points on this host (~ for the
	// home directory), when that differs from Name.
	Path string `json:"path,omitempty"`
	// Common orders the terms the filter offers before anything is typed
	// (1 first; 0: not offered until searched for).
	Common int `json:"common,omitempty"`
	// Apps maps the app rows (AppRow.Key) the permission concerns.
	Apps map[string]PermHit `json:"apps"`
}

// PermHit is what one app has of a permission.
type PermHit struct {
	// Granted: the app has it in effect (directly or through Via).
	// Otherwise its manifest asks for it and a layer above takes it away.
	Granted bool `json:"granted"`
	// Value is the effective state of the entry that gives it (on, if:…,
	// ro, rw, create, talk, own, =value, present); for a denied one, what
	// the manifest asks.
	Value string `json:"value,omitempty"`
	// Source is the layer that last changed the entry: manifest,
	// system-global, system-app, user-global, user-app.
	Source string `json:"source,omitempty"`
	// Via is the wider entry that gives it (home, host, session-bus,
	// org.kde.*), "" when the app's own entry does.
	Via string `json:"via,omitempty"`
	// Changed: the user's or the system's overrides changed the app's own
	// entry from what the manifest says.
	Changed bool `json:"changed,omitempty"`
}

// commonTerms are offered first, in this order: the ones that matter
// most when looking over what apps can do.
var commonTerms = []string{
	"share:network",
	"filesystem:host",
	"filesystem:home",
	"filesystem:other=xdg-download",
	"filesystem:other=xdg-documents",
	"filesystem:other=~/.ssh",
	"socket:x11",
	"socket:session-bus",
	"session-bus=org.freedesktop.Flatpak",
	"socket:system-bus",
	"device:all",
	"socket:pulseaudio",
	"device:input",
	"socket:ssh-auth",
	"socket:gpg-agent",
	"allow:devel",
	"device:kvm",
}

func termID(entry, name string) string {
	if name == "" {
		return entry
	}
	return entry + "=" + name
}

// reservedDirs are the host directories --filesystem=host leaves out
// (flatpak-context.c, dont_mount_in_root and the reserved prefixes).
var reservedDirs = []string{"/app", "/bin", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/proc", "/root",
	"/run/flatpak", "/run/host", "/sbin", "/sys", "/usr"}

// hostCovers says whether a --filesystem=<host-wide> entry reaches path.
func hostCovers(entry, path string) bool {
	under := func(dirs ...string) bool {
		for _, d := range dirs {
			if isAncestor(d, path) {
				return true
			}
		}
		return false
	}
	switch entry {
	case "host-root":
		return true
	case "host":
		return !under(reservedDirs...)
	case "host-os":
		return under("/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64")
	case "host-etc":
		return under("/etc")
	}
	return false
}

// fsGrant is one filesystem entry an app has in effect.
type fsGrant struct {
	name, value string
	target      diskuse.Target
}

// appPerms is one app's entries, ready for the terms.
type appPerms struct {
	key     string
	entries map[perms.Item]perms.EntryState
	fs      []fsGrant
	// buses: the whole bus in effect, and the wildcard names granted.
	sessionAll, systemAll   string // the socket's state ("" none)
	sessionWild, systemWild []perms.EntryState
}

func (p *Parkland) appPerms(a *installs.App, resolve func(string) diskuse.Target) appPerms {
	return stackPerms(rowKey(a), p.stack(a), resolve)
}

// stackPerms is appPerms for a stack (one with a changed layer, too).
func stackPerms(key string, st *perms.Stack, resolve func(string) diskuse.Target) appPerms {
	ap := appPerms{key: key, entries: map[perms.Item]perms.EntryState{}}
	for _, e := range st.Entries() {
		ap.entries[e.Item] = e
		if !perms.Granted(e.Item.Kind, e.State) {
			continue
		}
		switch e.Item.Kind {
		case perms.KindFilesystem:
			if e.Item.Name != perms.HostReset {
				ap.fs = append(ap.fs, fsGrant{e.Item.Name, e.State.Value, resolve(e.Item.Name)})
			}
		case perms.KindSocket:
			switch e.Item.Name {
			case "session-bus":
				ap.sessionAll = e.State.Value
			case "system-bus":
				ap.systemAll = e.State.Value
			}
		case perms.KindSessionBus:
			if strings.HasSuffix(e.Item.Name, ".*") {
				ap.sessionWild = append(ap.sessionWild, e)
			}
		case perms.KindSystemBus:
			if strings.HasSuffix(e.Item.Name, ".*") {
				ap.systemWild = append(ap.systemWild, e)
			}
		}
	}
	return ap
}

// hit is what the app has of one item: its own entry, else a wider one
// that reaches it, else the manifest's ask that a layer took away.
func (ap appPerms) hit(it perms.Item, resolve func(string) diskuse.Target) (PermHit, bool) {
	e, own := ap.entries[it]
	if own && perms.Granted(it.Kind, e.State) {
		v := e.State.Value
		if v == "" && e.State.Present {
			v = "present"
		}
		return PermHit{Granted: true, Value: v, Source: layerName(e.Source), Changed: e.DiffersFromManifest}, true
	}
	if h, ok := ap.covered(it, resolve); ok {
		return h, true
	}
	if own && perms.Granted(it.Kind, e.Manifest) {
		v := e.Manifest.Value
		if v == "" {
			v = "present"
		}
		return PermHit{Value: v, Source: layerName(e.Source), Changed: true}, true
	}
	return PermHit{}, false
}

// covered finds a wider entry that reaches the item.
func (ap appPerms) covered(it perms.Item, resolve func(string) diskuse.Target) (PermHit, bool) {
	via := func(name, value string) (PermHit, bool) {
		return PermHit{Granted: true, Value: value, Source: layerName(ap.source(it.Kind, name)), Via: name}, true
	}
	switch it.Kind {
	case perms.KindFilesystem:
		t := resolve(it.Name)
		if it.Name == "home" {
			t = diskuse.Target{Path: resolve("~").Path}
		}
		if t.Host || t.Path == "" {
			return PermHit{}, false
		}
		// The nearest entry that reaches it: its own path written another
		// way, then the closest directory above it, then the host-wide ones.
		best := -1
		for i, g := range ap.fs {
			if g.name == it.Name || g.target.Host || g.target.Path == "" || !isAncestor(g.target.Path, t.Path) {
				continue
			}
			if best < 0 || len(g.target.Path) > len(ap.fs[best].target.Path) {
				best = i
			}
		}
		if best >= 0 {
			return via(ap.fs[best].name, ap.fs[best].value)
		}
		for _, name := range []string{"host", "host-root", "host-os", "host-etc"} {
			for _, g := range ap.fs {
				if g.name == name && hostCovers(name, t.Path) {
					return via(g.name, g.value)
				}
			}
		}
	case perms.KindSessionBus, perms.KindSystemBus:
		all, wild, socket := ap.sessionAll, ap.sessionWild, "session-bus"
		if it.Kind == perms.KindSystemBus {
			all, wild, socket = ap.systemAll, ap.systemWild, "system-bus"
		}
		if all != "" {
			e := ap.entries[perms.Item{Kind: perms.KindSocket, Name: socket}]
			return PermHit{Granted: true, Value: all, Source: layerName(e.Source), Via: socket}, true
		}
		for _, w := range wild {
			prefix := strings.TrimSuffix(w.Item.Name, "*")
			if w.Item.Name != it.Name && strings.HasPrefix(it.Name, prefix) {
				return via(w.Item.Name, w.State.Value)
			}
		}
	}
	return PermHit{}, false
}

func (ap appPerms) source(k perms.ItemKind, name string) perms.LayerKind {
	if k == perms.KindSessionBus || k == perms.KindSystemBus {
		return ap.entries[perms.Item{Kind: k, Name: name}].Source
	}
	return ap.entries[perms.Item{Kind: perms.KindFilesystem, Name: name}].Source
}

// listTerm is whether an item is one of a list's values (the filesystem
// entries shown as switches are not).
func listTerm(it perms.Item) bool {
	switch it.Kind {
	case perms.KindFilesystem:
		return !fsToggles[it.Name]
	case perms.KindPersistent, perms.KindEnv, perms.KindSessionBus, perms.KindSystemBus, perms.KindUSBEnumerable:
		return true
	}
	return false
}

// resolver is h.Resolve with a cache.
func resolver(h diskuse.Host) func(string) diskuse.Target {
	resolved := map[string]diskuse.Target{}
	return func(name string) diskuse.Target {
		t, ok := resolved[name]
		if !ok {
			t = h.Resolve(name)
			resolved[name] = t
		}
		return t
	}
}

// termItem is the item a term ID names, with its catalogue entry.
func termItem(id string) (perms.Entry, perms.Item, error) {
	entry, name, _ := strings.Cut(id, "=")
	ce, ok := perms.Lookup(entry)
	if !ok {
		return perms.Entry{}, perms.Item{}, fmt.Errorf("unknown permission %q", id)
	}
	if ce.Type == perms.Toggle {
		if name != "" {
			return perms.Entry{}, perms.Item{}, fmt.Errorf("unknown permission %q", id)
		}
		return ce, perms.Item{Kind: ce.Kind, Name: ce.Name}, nil
	}
	if name == "" {
		return perms.Entry{}, perms.Item{}, fmt.Errorf("no value in %q", id)
	}
	return ce, perms.Item{Kind: ce.Kind, Name: name}, nil
}

// PermissionIndex builds the index over the installed apps.
func (p *Parkland) PermissionIndex() *PermIndex {
	apps := p.appsSnapshot()
	h := p.host()
	resolve := resolver(h)
	all := make([]appPerms, 0, len(apps))
	// The list values to index: every value some app's layers set, and
	// the common paths whether or not any app names them.
	values := map[perms.Item]bool{}
	for _, a := range apps {
		ap := p.appPerms(a, resolve)
		all = append(all, ap)
		for it := range ap.entries {
			if listTerm(it) {
				values[it] = true
			}
		}
	}
	common := map[string]int{}
	for i, id := range commonTerms {
		common[id] = i + 1
		if entry, name, ok := strings.Cut(id, "="); ok {
			ce, _ := perms.Lookup(entry)
			values[perms.Item{Kind: ce.Kind, Name: name}] = true
		}
	}

	idx := &PermIndex{}
	add := func(ce perms.Entry, it perms.Item, name string) {
		term := PermTerm{ID: termID(ce.ID, name), Entry: ce.ID, Group: string(ce.Group), Name: name,
			Apps: map[string]PermHit{}}
		if name == "" {
			l := text(ce.Label)
			term.Label = &l
		} else if it.Kind == perms.KindFilesystem {
			if t := resolve(name); t.Path != "" {
				if pth := tildePath(t.Path, h.Home); pth != name {
					term.Path = pth
				}
			}
		}
		term.Common = common[term.ID]
		for _, ap := range all {
			if hit, ok := ap.hit(it, resolve); ok {
				term.Apps[ap.key] = hit
			}
		}
		idx.Terms = append(idx.Terms, term)
	}
	for _, ce := range perms.Catalog {
		if ce.Type == perms.Toggle && ce.ID != "filesystem:host-reset" {
			add(ce, perms.Item{Kind: ce.Kind, Name: ce.Name}, "")
		}
	}
	items := make([]perms.Item, 0, len(values))
	for it := range values {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].Name < items[j].Name
	})
	for _, it := range items {
		ce, ok := perms.EntryFor(it)
		if !ok {
			continue
		}
		add(ce, it, it.Name)
	}
	return idx
}
