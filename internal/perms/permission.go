package perms

import (
	"fmt"
	"sort"
	"strings"
)

// Permission is one entry of shared/sockets/devices/features, a port of
// struct FlatpakPermission in flatpak common/flatpak-context.c (1.18.6).
//
// Allowed means unconditionally allowed. Otherwise the permission is
// allowed when one of Conditionals holds ("if:x11:has-wayland" style
// conditional permissions, flatpak 1.17.0). Reset means the entry replaces
// what lower layers said instead of adding conditions to it; every
// unconditional "x" or "!x" implies it.
type Permission struct {
	Allowed      bool
	Reset        bool
	Conditionals []string // sorted with strcmp

	// Only used while deserialising, as in flatpak.
	disallowIfConditional bool
	origReset             bool
	origConditionals      []string
}

func (p *Permission) clone() *Permission {
	// flatpak_permission_dup: the deserialisation state is not copied.
	return &Permission{
		Allowed:      p.Allowed,
		Reset:        p.Reset,
		Conditionals: append([]string(nil), p.Conditionals...),
	}
}

// Conditional reports whether the entry is allowed only under conditions.
func (p *Permission) Conditional() bool { return !p.Allowed && len(p.Conditionals) > 0 }

// flatpak_permission_set_not_allowed
func (p *Permission) setNotAllowed() {
	p.Allowed = false
	p.Reset = true
	p.Conditionals = nil
}

// flatpak_permission_set_allowed
func (p *Permission) setAllowed() {
	p.Allowed = true
	p.Reset = true
	p.Conditionals = nil
}

// flatpak_permission_set_allowed_if
func (p *Permission) setAllowedIf(cond string) {
	if p.Allowed {
		return
	}
	for _, c := range p.Conditionals {
		if c == cond {
			return
		}
	}
	p.Conditionals = append(p.Conditionals, cond)
	sort.Strings(p.Conditionals)
}

// flatpak_permission_serialize
func (p *Permission) serialize(name string, flatten bool) []string {
	switch {
	case p.Allowed:
		return []string{name}
	case len(p.Conditionals) > 0:
		var out []string
		if p.Reset && !flatten {
			out = append(out, "!"+name)
		}
		// Backwards compatibility for flatpak < 1.17: an unconditional entry
		// first, which newer versions ignore when conditionals follow.
		out = append(out, name)
		for _, c := range p.Conditionals {
			out = append(out, "if:"+name+":"+c)
		}
		return out
	default:
		if flatten {
			return nil
		}
		return []string{"!" + name}
	}
}

// flatpak_permission_to_args
func (p *Permission) toArgs(arg, noarg, name string) []string {
	switch {
	case p.Allowed:
		return []string{"--" + arg + "=" + name}
	case len(p.Conditionals) > 0:
		var out []string
		if p.Reset {
			out = append(out, "--"+noarg+"="+name)
		}
		for _, c := range p.Conditionals {
			out = append(out, "--"+arg+"-if="+name+":"+c)
		}
		return out
	default:
		return []string{"--" + noarg + "=" + name}
	}
}

// flatpak_permission_deserialize
func (p *Permission) deserialize(negated bool, cond string, hasCond bool) {
	if !hasCond {
		if negated {
			p.Allowed = false
			p.Reset = true
		} else {
			// Might be the backwards-compat entry of a later conditional.
			p.disallowIfConditional = true
			p.origReset = p.Reset
			p.Conditionals, p.origConditionals = p.origConditionals, p.Conditionals
			p.Allowed = true
			p.Reset = true
		}
		return
	}
	if p.disallowIfConditional {
		p.Allowed = false
		p.Reset = p.origReset
		p.disallowIfConditional = false
		p.Conditionals = p.origConditionals
		p.origConditionals = nil
	}
	p.Conditionals = append(p.Conditionals, cond)
	sort.Strings(p.Conditionals)
}

// flatpak_permission_merge. Note the early return when a conditional is
// already present: flatpak stops there (skipping the remaining conditionals
// and the sort), and so do we.
func (p *Permission) merge(other *Permission) {
	if other.Reset {
		p.Reset = true
		p.Conditionals = nil
	}
	p.Allowed = other.Allowed
	for _, c := range other.Conditionals {
		for _, have := range p.Conditionals {
			if have == c {
				return
			}
		}
		p.Conditionals = append(p.Conditionals, c)
	}
	sort.Strings(p.Conditionals)
}

// Condition names known to flatpak 1.18.6 (flatpak_context_conditions).
var knownConditions = []string{"true", "false", "has-input-device", "has-usb-device", "has-wayland", "has-usb-portal"}

// Conditions flatpak 1.18.6 treats as always true (flatpak_context_true_conditions).
var alwaysTrueConditions = map[string]bool{"true": true, "has-input-device": true, "has-usb-device": true}

// Evaluator answers a runtime condition such as "has-wayland"; it is only
// asked about known conditions that are not always true.
type Evaluator func(condition string) bool

// AllowedWith is flatpak_permission_compute_allowed.
func (p *Permission) AllowedWith(eval Evaluator) bool {
	if p.Allowed {
		return true
	}
	for _, c := range p.Conditionals {
		negated := strings.HasPrefix(c, "!")
		name := strings.TrimPrefix(c, "!")
		known := false
		for _, k := range knownConditions {
			if k == name {
				known = true
			}
		}
		if !known {
			continue
		}
		if alwaysTrueConditions[name] && !negated {
			return true
		}
		if eval != nil && eval(name) == !negated {
			return true
		}
	}
	return false
}

// PermTable is a FlatpakContext permissions hash table. flatpak always
// serialises it sorted by name, so a Go map is enough.
type PermTable map[string]*Permission

func (t PermTable) ensure(name string) *Permission {
	p := t[name]
	if p == nil {
		p = &Permission{}
		t[name] = p
	}
	return p
}

func (t PermTable) sortedNames() []string {
	names := make([]string, 0, len(t))
	for n := range t {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (t PermTable) clone() PermTable {
	c := make(PermTable, len(t))
	for n, p := range t {
		c[n] = p.clone()
	}
	return c
}

// flatpak_permissions_to_strv
func (t PermTable) toStrv(flatten bool) []string {
	var out []string
	for _, n := range t.sortedNames() {
		out = append(out, t[n].serialize(n, flatten)...)
	}
	return out
}

// flatpak_permissions_from_strv. Names are not validated here, exactly as
// in flatpak: unknown sockets in a file survive a load/save round trip.
func (t PermTable) fromStrv(strv []string) error {
	for _, s := range strv {
		tokens := strings.SplitN(s, ":", 3)
		var name, cond string
		negated, hasCond := false, false
		if tokens[0] == "if" {
			if len(tokens) != 3 {
				return fmt.Errorf("invalid permission syntax: %s", s)
			}
			name, cond, hasCond = tokens[1], tokens[2], true
		} else {
			if len(tokens) != 1 {
				return fmt.Errorf("invalid permission syntax: %s", s)
			}
			name = tokens[0]
			if strings.HasPrefix(name, "!") {
				name, negated = name[1:], true
			}
		}
		t.ensure(name).deserialize(negated, cond, hasCond)
	}
	return nil
}

// flatpak_permissions_merge, including the fallback-x11 rule: resetting x11
// in a higher layer also drops fallback-x11 from the lower one.
func (t PermTable) merge(other PermTable) {
	if x11 := other["x11"]; x11 != nil && x11.Reset {
		delete(t, "fallback-x11")
	}
	for name, op := range other {
		if p := t[name]; p != nil {
			p.merge(op)
		} else {
			t[name] = op.clone()
		}
	}
}
