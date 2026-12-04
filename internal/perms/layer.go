package perms

import (
	"errors"
	"fmt"
	"strings"
)

// Writing one override layer directly. PlanUser works from the wanted
// effective state, which cannot express "deny" on the global page: there
// the stack below the user's global override is empty, so "off" is already
// off and nothing would be written. A user global override is merged after
// the manifest and the system overrides and before the app's own user
// override (flatpak_deploy_get_overrides), so a negation written there
// takes a grant away from every app whose own user override does not give
// it back. PlanLayer therefore says what the layer itself contains.

// LayerValue is what an override layer itself says about an item.
type LayerValue string

const (
	LayerAllow LayerValue = "allow" // the layer grants it
	LayerDeny  LayerValue = "deny"  // the layer negates it (!x, none, unset-environment)
	LayerUnset LayerValue = "unset" // the layer has no entry: lower layers decide
	// LayerConditional is only reported by LayerValueOf: an "if:" entry,
	// read-only like everywhere else.
	LayerConditional LayerValue = "conditional"
)

// ErrHostReset is returned for allow or deny of host-reset in a layer:
// "!host:reset" in a global override discards the file access every app's
// manifest grants.
var ErrHostReset = errors.New("!host:reset in a global override would clear the file access of every app; not written")

// ErrLayerKind is returned for items PlanLayer has no spelling for.
var ErrLayerKind = errors.New("no layer editor for this kind")

// ParseLayerValue checks a LayerValue given as a string.
func ParseLayerValue(s string) (LayerValue, error) {
	switch v := LayerValue(s); v {
	case LayerAllow, LayerDeny, LayerUnset:
		return v, nil
	}
	return "", fmt.Errorf("unknown layer value %q (allow, deny, unset)", s)
}

// PlanLayer is the plan that puts item it in state v in the override being
// written (existing, nil = no file), regardless of the layers below. Allow
// grants filesystems read-write and bus names "talk"; PlanLayerMode picks
// another mode.
func PlanLayer(existing []byte, it Item, v LayerValue) (Plan, error) {
	return PlanLayerMode(existing, it, v, "")
}

// PlanLayerMode is PlanLayer with the mode an allow grants: a filesystem
// mode (ro, rw, create) or a bus policy (talk, own); "" is rw or talk.
// The plan only uses flags `flatpak override` has (written through
// applyPlan, so the file is what flatpak writes) and, for unset, a Drop of
// the layer's own entry. flatpak's couplings (a reset x11 also drops
// fallback-x11 from the layers below) are not compensated: they are what
// the entry means, and SimulateUserGlobal shows them.
func PlanLayerMode(existing []byte, it Item, v LayerValue, mode string) (Plan, error) {
	ctx := NewContext()
	if len(existing) > 0 {
		c, _, err := ParseMetadata(existing)
		if err != nil {
			return Plan{}, err
		}
		ctx = c
	}
	if it.Kind.IsToggle() {
		if p := ctx.permTable(it.Kind)[it.Name]; p != nil && p.Conditional() {
			return Plan{}, fmt.Errorf("%v: %w", it, ErrConditional)
		}
	}
	if it == (Item{KindFilesystem, HostReset}) && v != LayerUnset {
		return Plan{}, fmt.Errorf("%v: %w", it, ErrHostReset)
	}
	if v == LayerUnset {
		if !ctx.StateOf(it).Present {
			return Plan{}, nil
		}
		switch it.Kind {
		case KindA11yBus, KindPolicy:
			return Plan{}, fmt.Errorf("%v: %w", it, ErrLayerKind)
		}
		return Plan{Drops: []Item{it}}, nil
	}
	flags, err := layerEntryFlags(it, v, mode)
	if err != nil {
		return Plan{}, err
	}
	// Validate the way flatpak's option parser would (unknown sockets,
	// bad paths, bad bus names).
	if _, err := ParseFlags(flags...); err != nil {
		return Plan{}, err
	}
	return Plan{Flags: flags}, nil
}

func layerEntryFlags(it Item, v LayerValue, mode string) ([]string, error) {
	if v != LayerAllow && v != LayerDeny {
		return nil, fmt.Errorf("unknown layer value %q", v)
	}
	allow := v == LayerAllow
	switch it.Kind {
	case KindShare, KindSocket, KindDevice, KindFeature:
		if mode != "" {
			return nil, fmt.Errorf("%v: a switch takes no mode", it)
		}
		return flagsFor(it, State{true, map[bool]string{true: "on", false: "off"}[allow]})
	case KindFilesystem:
		if !allow {
			if mode != "" && mode != "none" {
				return nil, fmt.Errorf("%v: deny takes no mode", it)
			}
			return []string{"--nofilesystem=" + UnparseFilesystem(it.Name, FsReadWrite)}, nil
		}
		switch mode {
		case "", "rw":
			mode = "rw"
		case "ro", "create":
		default:
			return nil, fmt.Errorf("%v: unknown filesystem mode %q (ro, rw, create)", it, mode)
		}
		return flagsFor(it, State{true, mode})
	case KindSessionBus, KindSystemBus:
		st := State{true, "none"}
		if allow {
			switch mode {
			case "", "talk":
				st.Value = "talk"
			case "own":
				st.Value = "own"
			default:
				return nil, fmt.Errorf("%v: unknown bus policy %q (talk, own)", it, mode)
			}
		} else if mode != "" && mode != "none" {
			return nil, fmt.Errorf("%v: deny takes no policy", it)
		}
		return flagsFor(it, st)
	case KindEnv:
		if allow {
			// A value is needed; that is the list's add (--env=VAR=VALUE).
			return nil, fmt.Errorf("%v: set a variable with --env=VAR=VALUE, not allow", it)
		}
		return []string{"--unset-env=" + it.Name}, nil
	case KindPersistent, KindUSBEnumerable:
		if allow {
			return flagsFor(it, State{Present: true})
		}
		// flatpak merges these as a union: no layer can take a lower
		// layer's entry away.
		return nil, fmt.Errorf("%v: %w", it, ErrUnreachable)
	case KindUSBHidden:
		if allow {
			return flagsFor(it, State{Present: true})
		}
		return nil, fmt.Errorf("%v: %w", it, ErrUnreachable)
	}
	return nil, fmt.Errorf("%v: %w", it, ErrLayerKind)
}

// LayerValueOf is what override c itself says about it (nil = no file).
func LayerValueOf(c *Context, it Item) LayerValue {
	if c == nil {
		return LayerUnset
	}
	st := c.StateOf(it)
	if !st.Present {
		return LayerUnset
	}
	if strings.HasPrefix(st.Value, "if:") {
		return LayerConditional
	}
	if IsDeny(it.Kind, st) {
		return LayerDeny
	}
	return LayerAllow
}

// IsDeny reports whether an override entry in state st only takes access
// away: a negated switch, a hidden filesystem (including host-reset), a
// bus name with policy none, an unset environment variable.
func IsDeny(k ItemKind, st State) bool {
	if !st.Present {
		return false
	}
	switch k {
	case KindShare, KindSocket, KindDevice, KindFeature:
		return st.Value == "off"
	case KindFilesystem, KindSessionBus, KindSystemBus, KindA11yBus:
		return st.Value == "none"
	case KindEnv:
		return st.Value == "unset"
	}
	return false
}

// Denies lists the entries of c that only take access away (IsDeny), in
// Items order.
func (c *Context) Denies() []Item {
	var out []Item
	for _, it := range c.Items() {
		if IsDeny(it.Kind, c.StateOf(it)) {
			out = append(out, it)
		}
	}
	return out
}

// ApplyPlan applies a plan to override file contents (nil = no file):
// drops, then the flags as `flatpak override` applies them.
func ApplyPlan(existing []byte, p Plan) ([]byte, error) { return applyPlan(existing, p) }

// Replace returns a copy of the stack with layer k read from data instead
// (nil = no file at that level), parsed as flatpak would.
func (s *Stack) Replace(k LayerKind, data []byte) (*Stack, error) {
	n := *s
	l := Layer{Kind: k, Path: s.Layers[k].Path}
	if data != nil {
		c, _, err := ParseMetadata(data)
		if err != nil {
			return nil, err
		}
		l.Exists, l.Data, l.Context = true, data, c
	}
	n.Layers[k] = l
	return &n, nil
}

// ItemChange is one item whose effective state changes.
type ItemChange struct {
	Item          Item
	Before, After State
}

// Lost reports whether the change takes access away (by the order rank
// gives; for kinds without one, granted before and not after).
func (c ItemChange) Lost() bool {
	rb, ok1 := rank(c.Item.Kind, c.Before)
	ra, ok2 := rank(c.Item.Kind, c.After)
	if ok1 && ok2 {
		return ra < rb
	}
	return Granted(c.Item.Kind, c.Before) && !Granted(c.Item.Kind, c.After)
}

// Diff is how an app's effective permissions change.
type Diff struct {
	Changes []ItemChange
	// Before and After are the effective permissions.
	Before, After *Context
}

// Empty reports whether nothing changes.
func (d Diff) Empty() bool { return len(d.Changes) == 0 }

// Lost is the changes that take access away.
func (d Diff) Lost() []ItemChange {
	var out []ItemChange
	for _, c := range d.Changes {
		if c.Lost() {
			out = append(out, c)
		}
	}
	return out
}

// Has reports whether item it changes.
func (d Diff) Has(it Item) bool {
	for _, c := range d.Changes {
		if c.Item == it {
			return true
		}
	}
	return false
}

// sameEffect compares two effective states by what they give the app: a
// filesystem or bus name that is absent and one that is "none" (a
// negation with nothing below it to take away) give the same access.
// Environment variables are compared as they are: an unset-environment
// entry unsets a variable the runtime may set, which absence does not.
func sameEffect(k ItemKind, a, b State) bool {
	switch k {
	case KindFilesystem, KindSessionBus, KindSystemBus, KindA11yBus:
		if !a.Present {
			a = State{true, "none"}
		}
		if !b.Present {
			b = State{true, "none"}
		}
	}
	return a.Equal(b, k)
}

// Compare lists the items whose state differs between two effective
// contexts, with knock-on changes (fallback-x11, a host:reset's
// filesystems) included as they show up in the contexts. A negation that
// takes nothing away ("!home" for an app without home) is no change.
func Compare(before, after *Context) Diff {
	d := Diff{Before: before, After: after}
	seen := map[Item]bool{}
	var items []Item
	for _, c := range []*Context{before, after} {
		for _, it := range c.Items() {
			if !seen[it] {
				seen[it] = true
				items = append(items, it)
			}
		}
	}
	sortItems(items)
	for _, it := range items {
		b, a := before.StateOf(it), after.StateOf(it)
		if !sameEffect(it.Kind, b, a) {
			d.Changes = append(d.Changes, ItemChange{Item: it, Before: b, After: a})
		}
	}
	return d
}

// SimulateUserGlobal compares the stack's effective permissions with the
// user-level global override replaced by data (nil or empty = no file)
// against what they are now. Only items whose effective state changes are
// reported, gains and losses alike.
func (s *Stack) SimulateUserGlobal(data []byte) (Diff, error) {
	after, err := s.EffectiveWithUserGlobal(data)
	if err != nil {
		return Diff{}, err
	}
	return Compare(s.Effective(), after), nil
}

// EffectiveWithUserGlobal is the effective permission set with the
// user-level global override replaced by data (nil or empty = no file).
func (s *Stack) EffectiveWithUserGlobal(data []byte) (*Context, error) {
	if len(data) == 0 {
		data = nil
	}
	n, err := s.Replace(LayerUserGlobal, data)
	if err != nil {
		return nil, err
	}
	return n.Effective(), nil
}
