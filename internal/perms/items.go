package perms

import (
	"sort"
	"strings"
)

// ItemKind says which part of a context an Item lives in.
type ItemKind int

const (
	KindShare ItemKind = iota
	KindSocket
	KindDevice
	KindFeature
	KindFilesystem
	KindPersistent
	KindEnv
	KindSessionBus
	KindSystemBus
	KindA11yBus
	KindUSBEnumerable
	KindUSBHidden
	KindPolicy // generic "[Policy subsystem] key"
)

var kindNames = []string{"share", "socket", "device", "feature", "filesystem", "persistent", "env",
	"session-bus", "system-bus", "a11y-bus", "usb", "nousb", "policy"}

func (k ItemKind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "unknown"
}

// IsToggle reports whether items of this kind are on/off permissions.
func (k ItemKind) IsToggle() bool { return k <= KindFeature }

// Item names one permission entry: a socket, a filesystem location, an
// environment variable, a bus name, a USB query...
type Item struct {
	Kind ItemKind
	Name string
}

func (it Item) String() string { return it.Kind.String() + ":" + it.Name }

// State is the value of an item in a context.
//
//	toggles:     Value "on", "off" or "if:<cond>,<cond>" (conditional)
//	filesystem:  Value "none" (hidden), "ro", "rw", "create"
//	persistent:  Present only
//	env:         Value "=<value>" or "unset"
//	bus:         Value "none", "see", "talk", "own"
//	usb:         Present only
//	policy:      Value is the values joined with ";"
//
// Present is false when the context has no entry; for toggles that is the
// same as "off".
type State struct {
	Present bool
	Value   string
}

// Equal compares two states of items of kind k.
func (s State) Equal(o State, k ItemKind) bool {
	if k.IsToggle() {
		return s.Value == o.Value
	}
	return s.Present == o.Present && s.Value == o.Value
}

func (c *Context) permTable(k ItemKind) PermTable {
	switch k {
	case KindShare:
		return c.Shares
	case KindSocket:
		return c.Sockets
	case KindDevice:
		return c.Devices
	case KindFeature:
		return c.Features
	}
	return nil
}

// StateOf returns the state of an item in c.
func (c *Context) StateOf(it Item) State {
	switch it.Kind {
	case KindShare, KindSocket, KindDevice, KindFeature:
		p := c.permTable(it.Kind)[it.Name]
		switch {
		case p == nil:
			return State{Value: "off"}
		case p.Allowed:
			return State{true, "on"}
		case len(p.Conditionals) > 0:
			return State{true, "if:" + strings.Join(p.Conditionals, ",")}
		}
		return State{true, "off"}
	case KindFilesystem:
		if m, ok := c.Filesystems.Lookup(it.Name); ok {
			return State{true, m.String()}
		}
	case KindPersistent:
		return State{Present: c.Persistent.Contains(it.Name)}
	case KindEnv:
		if v, ok := c.Env.Lookup(it.Name); ok {
			if v.Unset {
				return State{true, "unset"}
			}
			return State{true, "=" + v.Value}
		}
	case KindSessionBus, KindSystemBus, KindA11yBus:
		if p, ok := c.busTable(it.Kind).Lookup(it.Name); ok {
			return State{true, p.String()}
		}
	case KindUSBEnumerable:
		return State{Present: c.USBEnumerable.Contains(it.Name)}
	case KindUSBHidden:
		return State{Present: c.USBHidden.Contains(it.Name)}
	case KindPolicy:
		if vs, ok := c.GenericPolicy.Lookup(it.Name); ok {
			return State{true, strings.Join(vs, ";")}
		}
	}
	return State{}
}

// Items lists every item c has an entry for, sorted by kind then name.
func (c *Context) Items() []Item {
	var out []Item
	for _, k := range []ItemKind{KindShare, KindSocket, KindDevice, KindFeature} {
		for n := range c.permTable(k) {
			out = append(out, Item{k, n})
		}
	}
	add := func(k ItemKind, keys []string) {
		for _, n := range keys {
			out = append(out, Item{k, n})
		}
	}
	add(KindFilesystem, c.Filesystems.Keys())
	add(KindPersistent, c.Persistent.Keys())
	add(KindEnv, c.Env.Keys())
	add(KindSessionBus, c.SessionBus.Keys())
	add(KindSystemBus, c.SystemBus.Keys())
	add(KindA11yBus, c.A11yBus.Keys())
	add(KindUSBEnumerable, c.USBEnumerable.Keys())
	add(KindUSBHidden, c.USBHidden.Keys())
	add(KindPolicy, c.GenericPolicy.Keys())
	sortItems(out)
	return out
}

func sortItems(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].Name < items[j].Name
	})
}

func (c *Context) busTable(k ItemKind) interface {
	Lookup(string) (Policy, bool)
	Remove(string) bool
} {
	switch k {
	case KindSessionBus:
		return c.SessionBus
	case KindSystemBus:
		return c.SystemBus
	}
	return c.A11yBus
}

// drop removes an item's entry from c, so lower layers show through.
func (c *Context) drop(it Item) bool {
	switch it.Kind {
	case KindShare, KindSocket, KindDevice, KindFeature:
		t := c.permTable(it.Kind)
		if _, ok := t[it.Name]; ok {
			delete(t, it.Name)
			return true
		}
		return false
	case KindFilesystem:
		return c.Filesystems.Remove(it.Name)
	case KindPersistent:
		return c.Persistent.Remove(it.Name)
	case KindEnv:
		return c.Env.Remove(it.Name)
	case KindSessionBus, KindSystemBus, KindA11yBus:
		return c.busTable(it.Kind).Remove(it.Name)
	case KindUSBEnumerable:
		return c.USBEnumerable.Remove(it.Name)
	case KindUSBHidden:
		return c.USBHidden.Remove(it.Name)
	case KindPolicy:
		return c.GenericPolicy.Remove(it.Name)
	}
	return false
}

// rank orders states of one kind from "less access" to "more access", for
// telling an added permission from a revoked one. ok is false when the
// kind has no such order (environment variables, generic policies).
func rank(k ItemKind, s State) (int, bool) {
	switch {
	case k.IsToggle():
		switch {
		case s.Value == "on":
			return 2, true
		case strings.HasPrefix(s.Value, "if:"):
			return 1, true
		}
		return 0, true
	case k == KindFilesystem:
		switch s.Value {
		case "ro":
			return 1, true
		case "rw", "create":
			return 2, true
		}
		return 0, true
	case k == KindPersistent || k == KindUSBEnumerable:
		if s.Present {
			return 1, true
		}
		return 0, true
	case k == KindUSBHidden:
		if s.Present {
			return 0, true
		}
		return 1, true
	case k == KindSessionBus || k == KindSystemBus || k == KindA11yBus:
		switch s.Value {
		case "see":
			return 1, true
		case "talk":
			return 2, true
		case "own":
			return 3, true
		}
		return 0, true
	}
	return 0, false
}

// Granted reports whether the state gives the app access.
func Granted(k ItemKind, s State) bool {
	r, ok := rank(k, s)
	if !ok {
		return s.Present && s.Value != "unset"
	}
	if k == KindUSBHidden {
		return false
	}
	return r > 0
}
