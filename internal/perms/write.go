package perms

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/flatpark/parkland/internal/keyfile"
)

// ApplyOverride does what `flatpak override <flags>` does to an override
// file (flatpak_builtin_override): load the file (nil = no file yet) into a
// context, merge the flags' context into it, save it back into the same
// key file. The result is byte-identical to the file flatpak writes, for
// any file in GLib's layout (which is what flatpak and this package write);
// other files keep their comments and layout outside the rewritten parts.
func ApplyOverride(existing []byte, flags ...string) ([]byte, error) {
	return applyPlan(existing, Plan{Flags: flags})
}

// Plan is a set of changes to one user-level override file.
type Plan struct {
	// Drops removes entries from the override so lower layers show
	// through again; flatpak override has no flag for that.
	Drops []Item
	// Flags are then applied as `flatpak override` would.
	Flags []string
}

// Empty reports whether the plan changes nothing.
func (p Plan) Empty() bool { return len(p.Drops) == 0 && len(p.Flags) == 0 }

// Command is the equivalent flatpak command line when there are no drops.
func (p Plan) Command(appID string) string {
	args := append([]string{"flatpak", "override", "--user"}, p.Flags...)
	if appID != "" {
		args = append(args, appID)
	}
	return strings.Join(args, " ")
}

func applyPlan(existing []byte, p Plan) ([]byte, error) {
	arg, err := ParseFlags(p.Flags...)
	if err != nil {
		return nil, err
	}
	kf, err := keyfileOrNew(existing)
	if err != nil {
		return nil, err
	}
	ov := NewContext()
	if err := ov.LoadMetadata(kf); err != nil {
		return nil, err
	}
	for _, it := range p.Drops {
		ov.drop(it)
	}
	ov.Merge(arg)
	ov.SaveMetadata(kf, false)
	return kf.Bytes(), nil
}

// ErrConditional is returned when a change would touch a conditional
// ("if:") permission of the override being written; those are read-only.
var ErrConditional = errors.New("conditional permission is read-only")

// ErrUnreachable is returned when no override can produce the wanted state
// (for example removing a persistent path the manifest declares: flatpak
// merges persistent paths and USB rules and has no way to revoke them).
var ErrUnreachable = errors.New("state cannot be reached with a user override")

// Change is a wanted effective state for one item.
type Change struct {
	Item  Item
	State State
}

// ToggleChange is a Change turning a named permission on or off.
func ToggleChange(kind ItemKind, name string, on bool) Change {
	v := "off"
	if on {
		v = "on"
	}
	return Change{Item{kind, name}, State{true, v}}
}

// flagsFor returns the flatpak override flags that give it state st in the
// layer being written; nil when there is none (only a drop can do it).
func flagsFor(it Item, st State) ([]string, error) {
	switch it.Kind {
	case KindShare, KindSocket, KindDevice, KindFeature:
		arg := map[ItemKind][2]string{
			KindShare: {"share", "unshare"}, KindSocket: {"socket", "nosocket"},
			KindDevice: {"device", "nodevice"}, KindFeature: {"allow", "disallow"},
		}[it.Kind]
		switch st.Value {
		case "on":
			return []string{"--" + arg[0] + "=" + it.Name}, nil
		case "off":
			return []string{"--" + arg[1] + "=" + it.Name}, nil
		}
		return nil, fmt.Errorf("%v: %w", it, ErrConditional)
	case KindFilesystem:
		if !st.Present {
			return nil, nil
		}
		if it.Name == HostReset {
			return []string{"--nofilesystem=host:reset"}, nil
		}
		p := UnparseFilesystem(it.Name, FsReadWrite)
		switch st.Value {
		case "none":
			return []string{"--nofilesystem=" + p}, nil
		case "ro":
			return []string{"--filesystem=" + p + ":ro"}, nil
		case "rw":
			return []string{"--filesystem=" + p}, nil
		case "create":
			return []string{"--filesystem=" + p + ":create"}, nil
		}
	case KindPersistent:
		if st.Present {
			return []string{"--persist=" + it.Name}, nil
		}
		return nil, nil
	case KindEnv:
		switch {
		case !st.Present:
			return nil, nil
		case st.Value == "unset":
			return []string{"--unset-env=" + it.Name}, nil
		case strings.HasPrefix(st.Value, "="):
			return []string{"--env=" + it.Name + st.Value}, nil
		}
	case KindSessionBus, KindSystemBus:
		if !st.Present {
			return nil, nil
		}
		prefix := ""
		if it.Kind == KindSystemBus {
			prefix = "system-"
		}
		switch st.Value {
		case "talk":
			return []string{"--" + prefix + "talk-name=" + it.Name}, nil
		case "own":
			return []string{"--" + prefix + "own-name=" + it.Name}, nil
		case "none":
			return []string{"--" + prefix + "no-talk-name=" + it.Name}, nil
		}
		// "see" has no command-line spelling (flatpak_policy_to_name_option).
		return nil, nil
	case KindUSBEnumerable:
		if st.Present {
			return []string{"--usb=" + it.Name}, nil
		}
		return nil, nil
	case KindUSBHidden:
		if st.Present {
			return []string{"--nousb=" + it.Name}, nil
		}
		return nil, nil
	}
	return nil, fmt.Errorf("%v: %w (no editor for this kind)", it, ErrUnreachable)
}

// PlanUser works out the user-level override changes that make the app's
// effective permissions match the wanted states, leaving every other item as
// it is now. For each item it prefers removing the user override's own entry
// (falling back to what lower layers say) and otherwise adds the flag
// flatpak override would use. The plan is checked by recomputing the
// effective permissions exactly as flatpak does; side effects (resetting
// x11 also drops a lower layer's fallback-x11, host:reset clears all lower
// filesystem entries) are compensated with extra entries.
//
// Two couplings are exceptions, because they are what the change means in
// flatpak: changing host-reset discards (or restores) all lower filesystem
// entries, and changing x11 resets fallback-x11 too (flatpak_permissions_merge:
// "If we reset the x11 conditionals, the fallback-x11 permission also must
// go"). Items of those couplings the caller did not list follow from it.
func (s *Stack) PlanUser(changes ...Change) (Plan, error) {
	user := s.Layers[LayerUserApp]
	if user.Err != nil {
		return Plan{}, user.Err
	}
	base := user.Context
	if base == nil {
		base = NewContext()
	}
	over := s.overrides()

	current := s.Effective()
	want := map[Item]State{}
	var order []Item
	for _, it := range current.Items() {
		want[it] = current.StateOf(it)
		order = append(order, it)
	}
	var changed []Item
	for _, ch := range changes {
		if _, ok := want[ch.Item]; !ok {
			order = append(order, ch.Item)
		}
		if ch.Item.Kind.IsToggle() && !ch.State.Present {
			ch.State = State{true, "off"}
		}
		want[ch.Item] = ch.State
		changed = append(changed, ch.Item)
	}
	sortItems(order)

	var plan Plan
	eval := func(p Plan) (*Context, error) {
		u := base.Clone()
		for _, it := range p.Drops {
			u.drop(it)
		}
		arg, err := ParseFlags(p.Flags...)
		if err != nil {
			return nil, err
		}
		u.Merge(arg)
		o := over
		o[LayerUserApp] = u
		return s.effectiveWith(o, LayerUserApp), nil
	}
	matches := func(c *Context, it Item) bool { return c.StateOf(it).Equal(want[it], it.Kind) }

	fix := func(it Item) error {
		eff, err := eval(plan)
		if err != nil {
			return err
		}
		if matches(eff, it) {
			return nil
		}
		if it.Kind.IsToggle() {
			if p := base.permTable(it.Kind)[it.Name]; p != nil && p.Conditional() {
				return fmt.Errorf("%v: %w", it, ErrConditional)
			}
		}
		if base.StateOf(it).Present {
			try := plan
			try.Drops = append(append([]Item(nil), plan.Drops...), it)
			if eff, err := eval(try); err == nil && matches(eff, it) {
				plan = try
				return nil
			}
		}
		flags, err := flagsFor(it, want[it])
		if err != nil {
			return err
		}
		if flags != nil {
			try := plan
			try.Flags = append(append([]string(nil), plan.Flags...), flags...)
			if eff, err := eval(try); err == nil && matches(eff, it) {
				plan = try
				return nil
			}
		}
		return fmt.Errorf("%v → %+v: %w", it, want[it], ErrUnreachable)
	}

	sortItems(changed)
	for _, it := range changed {
		if err := fix(it); err != nil {
			return Plan{}, err
		}
	}
	// Compensate side effects on items nobody asked to change.
	for round := 0; round < 3; round++ {
		eff, err := eval(plan)
		if err != nil {
			return Plan{}, err
		}
		all := append([]Item(nil), order...)
		for _, it := range eff.Items() {
			if _, ok := want[it]; !ok {
				want[it] = State{}
				if it.Kind.IsToggle() {
					want[it] = State{Value: "off"}
				}
				all = append(all, it)
			}
		}
		var bad []Item
		for _, it := range all {
			if Follows(it, changed) {
				continue
			}
			if !matches(eff, it) {
				bad = append(bad, it)
			}
		}
		if len(bad) == 0 {
			return plan, nil
		}
		for _, it := range bad {
			if err := fix(it); err != nil {
				return Plan{}, err
			}
		}
	}
	return Plan{}, fmt.Errorf("plan did not converge: %w", ErrUnreachable)
}

// Follows reports whether item it is left to follow from the changed items
// instead of being kept as it was (see PlanUser).
func Follows(it Item, changed []Item) bool {
	for _, c := range changed {
		if c == it {
			return false
		}
	}
	for _, c := range changed {
		if c == (Item{KindFilesystem, HostReset}) && it.Kind == KindFilesystem {
			return true
		}
		if c == (Item{KindSocket, "x11"}) && it == (Item{KindSocket, "fallback-x11"}) {
			return true
		}
	}
	return false
}

// ApplyUser applies a plan to the stack's user-level override and returns
// the new file contents (not written).
func (s *Stack) ApplyUser(p Plan) ([]byte, error) {
	l := s.Layers[LayerUserApp]
	if l.Err != nil {
		return nil, l.Err
	}
	return applyPlan(l.Data, p)
}

// WriteOverride writes override file contents atomically, creating the
// overrides directory like flatpak_save_override_keyfile (mode 0755).
// Contents without a single key (every entry was taken out) delete the
// file instead, as ResetOverride does: flatpak reads both the same, and
// an empty file would still count as "has an override".
func WriteOverride(path string, data []byte) error {
	if Blank(data) {
		return ResetOverride(path)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Blank reports whether override file contents set nothing: no key in any
// group (only group headers, comments or blank lines). Unparsable contents
// are not blank.
func Blank(data []byte) bool {
	kf, err := keyfile.Parse(data)
	if err != nil {
		return false
	}
	for _, g := range kf.Groups() {
		if keys, _ := kf.Keys(g); len(keys) > 0 {
			return false
		}
	}
	return true
}

// ResetOverride is "restore defaults": delete the user override file, as
// `flatpak override --user --reset <app-id>` does
// (flatpak_remove_override_keyfile). A missing file is not an error.
func ResetOverride(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// FlagsFor is the `flatpak override` spelling of an item in a state (nil
// when there is none, e.g. a bus name's "see").
func FlagsFor(it Item, st State) ([]string, error) { return flagsFor(it, st) }
