package perms

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/flatpark/parkland/internal/keyfile"
)

// LayerKind identifies where a permission came from, lowest first.
type LayerKind int

const (
	LayerNone         LayerKind = iota // not set anywhere
	LayerManifest                      // the app's metadata
	LayerSystemGlobal                  // <system dir>/overrides/global
	LayerSystemApp                     // <system dir>/overrides/<app-id>
	LayerUserGlobal                    // <user dir>/overrides/global
	LayerUserApp                       // <user dir>/overrides/<app-id>
)

func (k LayerKind) String() string {
	return [...]string{"none", "manifest", "system-global", "system-app", "user-global", "user-app"}[k]
}

// IsSystem reports whether the layer is a system-level override.
func (k LayerKind) IsSystem() bool { return k == LayerSystemGlobal || k == LayerSystemApp }

// IsUser reports whether the layer is a user-level override.
func (k LayerKind) IsUser() bool { return k == LayerUserGlobal || k == LayerUserApp }

// Layer is one source of permissions.
type Layer struct {
	Kind LayerKind
	Path string // file it was read from; empty when not from a file
	// Exists is false when the file is absent (no override at this level).
	Exists bool
	// Data is the file as read, for writing it back.
	Data    []byte
	Context *Context // nil when absent or broken
	Err     error    // the file exists but flatpak could not use it
}

// Stack is everything flatpak combines when it runs an app
// (flatpak_dir_load_deployed + flatpak_context_load_for_deploy).
type Stack struct {
	AppID string
	// System is true for apps from a system installation (the default one
	// or one from installations.d); only those get system overrides.
	System bool
	Layers [6]Layer // indexed by LayerKind; [LayerNone] is unused
}

// OverridePaths says where override files live.
type OverridePaths struct {
	UserDir   string // user installation, overrides in UserDir/overrides
	SystemDir string // default system installation, overrides in SystemDir/overrides
}

func overrideFile(dir, appID string) string {
	name := appID
	if name == "" {
		name = "global"
	}
	return filepath.Join(dir, "overrides", name)
}

// UserAppOverridePath is where `flatpak override --user <app-id>` writes.
func (p OverridePaths) UserAppOverridePath(appID string) string {
	return overrideFile(p.UserDir, appID)
}

// readLayer reads an override or metadata file the way flatpak does: a
// missing file is "no layer", an unparsable one is an error flatpak would
// refuse to run the app with.
func readLayer(kind LayerKind, path string) Layer {
	l := Layer{Kind: kind, Path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			l.Exists = true
			l.Err = err
		}
		return l
	}
	l.Exists = true
	l.Data = data
	c, _, err := ParseMetadata(data)
	if err != nil {
		l.Err = fmt.Errorf("%s: %w", path, err)
		return l
	}
	l.Context = c
	return l
}

// LoadStack reads an app's manifest metadata and its overrides.
// flatpak_dir_load_deployed loads the system overrides (always from the
// default system installation) only for apps installed system-wide, and the
// user overrides for every app.
func LoadStack(appID, metadataPath string, system bool, paths OverridePaths) *Stack {
	s := &Stack{AppID: appID, System: system}
	s.Layers[LayerManifest] = readLayer(LayerManifest, metadataPath)
	if system && paths.SystemDir != "" {
		s.Layers[LayerSystemGlobal] = readLayer(LayerSystemGlobal, overrideFile(paths.SystemDir, ""))
		s.Layers[LayerSystemApp] = readLayer(LayerSystemApp, overrideFile(paths.SystemDir, appID))
	} else {
		s.Layers[LayerSystemGlobal] = Layer{Kind: LayerSystemGlobal}
		s.Layers[LayerSystemApp] = Layer{Kind: LayerSystemApp}
	}
	if paths.UserDir != "" {
		s.Layers[LayerUserGlobal] = readLayer(LayerUserGlobal, overrideFile(paths.UserDir, ""))
		s.Layers[LayerUserApp] = readLayer(LayerUserApp, overrideFile(paths.UserDir, appID))
	}
	for k := range s.Layers {
		s.Layers[k].Kind = LayerKind(k)
	}
	return s
}

// LoadGlobalStack is the stack for the global override page: the user's
// global override on its own (system overrides only apply to system apps,
// so they are shown separately by the caller).
func LoadGlobalStack(paths OverridePaths) *Stack {
	s := &Stack{}
	for k := range s.Layers {
		s.Layers[k].Kind = LayerKind(k)
	}
	s.Layers[LayerManifest] = Layer{Kind: LayerManifest, Context: NewContext()}
	s.Layers[LayerUserApp] = readLayer(LayerUserApp, overrideFile(paths.UserDir, ""))
	return s
}

// Errors returns the problems flatpak would fail on.
func (s *Stack) Errors() []error {
	var out []error
	for _, l := range s.Layers {
		if l.Err != nil {
			out = append(out, l.Err)
		}
	}
	return out
}

// HasUserOverride reports whether the app has a user-level override file
// that sets something (an empty one, e.g. left behind by `flatpak override`
// after every entry was taken out, does not count).
func (s *Stack) HasUserOverride() bool {
	l := s.Layers[LayerUserApp]
	return l.Exists && (l.Err != nil || !Blank(l.Data))
}

func (s *Stack) manifest() *Context {
	if c := s.Layers[LayerManifest].Context; c != nil {
		return c
	}
	return NewContext()
}

// effectiveWith computes the effective context using the given contexts for
// the override layers (nil entries are skipped), up to and including layer
// upTo. It is flatpak_deploy_get_overrides (merge the overrides into an
// empty context in order system-global, system-app, user-global, user-app)
// followed by flatpak_context_load_for_deploy (merge that into the
// manifest's context, from flatpak_app_compute_permissions without a
// runtime, as `flatpak info` does).
func (s *Stack) effectiveWith(over [6]*Context, upTo LayerKind) *Context {
	ctx := s.manifest().Clone()
	if upTo < LayerSystemGlobal {
		return ctx
	}
	ov := NewContext()
	for k := LayerSystemGlobal; k <= upTo; k++ {
		if over[k] != nil {
			ov.Merge(over[k])
		}
	}
	ctx.Merge(ov)
	return ctx
}

func (s *Stack) overrides() [6]*Context {
	var over [6]*Context
	for k := LayerSystemGlobal; k <= LayerUserApp; k++ {
		if k.IsSystem() && !s.System {
			continue
		}
		over[k] = s.Layers[k].Context
	}
	return over
}

// Effective is the permission set flatpak runs the app with.
func (s *Stack) Effective() *Context {
	return s.effectiveWith(s.overrides(), LayerUserApp)
}

// Origin classifies where an effective entry comes from, for the UI.
type Origin int

const (
	OriginNone        Origin = iota // never set
	OriginManifest                  // as the manifest says
	OriginSystem                    // set by a system override
	OriginUserAdded                 // a user override grants more than below
	OriginUserRevoked               // a user override takes access away
	OriginUserChanged               // a user override changes it otherwise
)

func (o Origin) String() string {
	return [...]string{"none", "manifest", "system", "user-added", "user-revoked", "user-changed"}[o]
}

// EntryState is one effective entry with its provenance.
type EntryState struct {
	Item     Item
	State    State     // effective state
	Manifest State     // state in the manifest alone
	Source   LayerKind // the last layer that changed it
	Origin   Origin
	// DiffersFromManifest marks entries the overrides changed.
	DiffersFromManifest bool
	// Conditional marks "if:" permissions; the editor keeps them read-only.
	Conditional bool
}

// Entries returns every item that is set in some layer, with its effective
// state and provenance: the source is the last layer whose inclusion
// changes the item's effective state (each prefix of the layer stack is
// merged exactly as flatpak merges the full stack).
func (s *Stack) Entries() []EntryState {
	over := s.overrides()
	var steps []*Context
	kinds := []LayerKind{LayerManifest}
	steps = append(steps, s.effectiveWith(over, LayerManifest))
	for k := LayerSystemGlobal; k <= LayerUserApp; k++ {
		if over[k] == nil {
			continue
		}
		steps = append(steps, s.effectiveWith(over, k))
		kinds = append(kinds, k)
	}

	seen := map[Item]bool{}
	var items []Item
	collect := func(c *Context) {
		for _, it := range c.Items() {
			if !seen[it] {
				seen[it] = true
				items = append(items, it)
			}
		}
	}
	collect(s.manifest())
	for _, c := range over {
		if c != nil {
			collect(c)
		}
	}
	for _, c := range steps {
		collect(c)
	}
	sortItems(items)

	final := steps[len(steps)-1]
	var out []EntryState
	for _, it := range items {
		e := EntryState{Item: it, State: final.StateOf(it), Manifest: steps[0].StateOf(it)}
		prev := State{}
		if it.Kind.IsToggle() {
			prev = State{Value: "off"}
		}
		src := LayerNone
		var before State
		for i, c := range steps {
			st := c.StateOf(it)
			if !st.Equal(prev, it.Kind) {
				src = kinds[i]
				before = prev
			}
			prev = st
		}
		e.Source = src
		e.DiffersFromManifest = !e.State.Equal(e.Manifest, it.Kind)
		e.Conditional = it.Kind.IsToggle() && len(e.State.Value) > 3 && e.State.Value[:3] == "if:"
		switch {
		case src == LayerNone:
			e.Origin = OriginNone
		case src == LayerManifest:
			e.Origin = OriginManifest
		case src.IsSystem():
			e.Origin = OriginSystem
		default:
			e.Origin = OriginUserChanged
			rb, ok1 := rank(it.Kind, before)
			ra, ok2 := rank(it.Kind, e.State)
			if ok1 && ok2 {
				if ra > rb {
					e.Origin = OriginUserAdded
				} else if ra < rb {
					e.Origin = OriginUserRevoked
				}
			}
		}
		out = append(out, e)
	}
	return out
}

// Lookup returns the entry for one item (a zero EntryState with
// OriginNone when nothing sets it).
func (s *Stack) Lookup(it Item) EntryState {
	for _, e := range s.Entries() {
		if e.Item == it {
			return e
		}
	}
	st := State{}
	if it.Kind.IsToggle() {
		st.Value = "off"
	}
	return EntryState{Item: it, State: st, Manifest: st}
}

// keyfileOrNew parses data, or returns an empty key file for nil.
func keyfileOrNew(data []byte) (*keyfile.File, error) {
	if data == nil {
		return keyfile.New(), nil
	}
	return keyfile.Parse(data)
}
