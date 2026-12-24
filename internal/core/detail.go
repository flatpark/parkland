package core

import (
	"github.com/flatpark/parkland/internal/perms"
)

// Detail is the permission page of an app, or of the global override.
type Detail struct {
	Key    string  `json:"key"` // row key, or GlobalKey
	App    *AppRow `json:"app,omitempty"`
	Global bool    `json:"global,omitempty"`
	// OverridePath is the user override edits go to; Revision identifies
	// its content as shown ("" no file), so an edit made on a stale page is
	// refused (the disk wins).
	OverridePath   string  `json:"override_path"`
	Revision       string  `json:"revision"`
	HasOverride    bool    `json:"has_override"`
	FlatpakVersion string  `json:"flatpak_version"`
	Groups         []Group `json:"groups"`
	// Errors are files flatpak would refuse (the app would not start).
	Errors []string `json:"errors,omitempty"`
	// Effective is what `flatpak info --show-permissions` prints.
	Effective string `json:"effective"`
	// RunningKnown: App.Running says whether the app runs; otherwise it
	// cannot be told (inside the sandbox).
	RunningKnown bool `json:"running_known"`
	// SystemOverride: a system-level override applies to the app.
	SystemOverride bool         `json:"system_override,omitempty"`
	Portals        *PortalPanel `json:"portals,omitempty"`
	Gate           *GatePanel   `json:"gate,omitempty"`
	// Mise is the mise tab (apps that declare org.flatpark.Mise).
	Mise *MisePanel `json:"mise,omitempty"`
	// About is the app's About tab; Options its FlatPark suggestions
	// (flatpark::option::*, none for most apps).
	About   *About      `json:"about,omitempty"`
	Options []OptionRow `json:"options,omitempty"`
	// System is the global page's read-only system-level global override
	// (it applies to system-wide installed apps only).
	System *SystemGlobal `json:"system,omitempty"`
	// Summary is the global page's overview of its deny entries.
	Summary *GlobalSummary `json:"summary,omitempty"`
	// GlobalDenied (an app's page) are the items the user global override
	// takes away from the app (in effect without it, not with it), with
	// GlobalHints, the consequence codes of AppImpact.Hints.
	GlobalDenied []ItemRef `json:"global_denied,omitempty"`
	GlobalHints  []string  `json:"global_hints,omitempty"`
	// SelfKept (Parkland's own page, after Reset) are the items written
	// back into its override because the global override takes them away.
	SelfKept []ItemRef `json:"self_kept,omitempty"`
}

// SystemGlobal is the system-level global override, read-only.
type SystemGlobal struct {
	Path   string  `json:"path"`
	Exists bool    `json:"exists"`
	Error  string  `json:"error,omitempty"`
	Groups []Group `json:"groups"`
	// Effective is the file's content as flatpak reads it.
	Effective string `json:"effective"`
}

// Group is one section of the page, in Flatseal's order; "other" holds
// entries the catalogue does not edit (accessibility bus, [Policy]).
type Group struct {
	ID   string `json:"id"`
	Rows []Row  `json:"rows"`
}

// Row is one catalogue entry: a switch, or a list of values.
type Row struct {
	Entry       string `json:"entry"` // catalogue id
	Type        string `json:"type"`  // toggle, list
	Label       string `json:"label"`
	Description string `json:"description"`
	Example     string `json:"example,omitempty"`
	Flag        string `json:"flag"`
	MinVersion  string `json:"min_version"`
	// Supported: the host flatpak understands it; otherwise the row is
	// greyed out.
	Supported bool `json:"supported"`
	Extra     bool `json:"extra,omitempty"` // beyond Flatseal's set
	// Toggles.
	On    bool   `json:"on,omitempty"`
	Value string `json:"value,omitempty"` // on, off, if:…; filesystems: ro, rw, create, none
	Prov  Prov   `json:"prov"`
	// ReadOnly with the reason's code: conditional, global-system,
	// unsupported.
	ReadOnly string `json:"read_only,omitempty"`
	// Layer (the global page) is what the global override file itself
	// says: allow, deny, conditional, or "" (no entry).
	Layer string `json:"layer,omitempty"`
	// Lists.
	Values []Value `json:"values,omitempty"`
	// Add: the list takes new values (with Modes or Policies to choose).
	Add      bool     `json:"add,omitempty"`
	Modes    []string `json:"modes,omitempty"`
	Policies []string `json:"policies,omitempty"`
	// Suggest completes the add field (filesystem:other: the names
	// flatpak takes, see Parkland.fsSuggest; paths go on with ListPath;
	// the bus rows: common names, see busSuggest).
	Suggest []Suggestion `json:"suggest,omitempty"`
}

// Suggestion is one completion of a list's add field.
type Suggestion struct {
	Name string `json:"name"`
	// Path is where it points on this host (~ for the home directory), ""
	// unknown; Label says what it is, when the name does not.
	Path  string  `json:"path,omitempty"`
	Label *string `json:"label,omitempty"`
}

// Prov is where an effective entry comes from.
type Prov struct {
	// Origin: none, manifest, system, user-added, user-revoked, user-changed.
	Origin string `json:"origin"`
	// Source is the layer: manifest, system-global, system-app,
	// user-global, user-app ("" none).
	Source  string `json:"source,omitempty"`
	Differs bool   `json:"differs,omitempty"` // differs from the manifest
	// Manifest is the manifest's own state (for "the manifest says …").
	Manifest string `json:"manifest,omitempty"`
	// Conditional: an "if:" permission, shown read-only.
	Conditional bool `json:"conditional,omitempty"`
}

// Value is one entry of a list.
type Value struct {
	Name    string `json:"name"`    // item name: path, variable, bus name, USB query
	Display string `json:"display"` // as flatpak override would write it
	State   string `json:"state"`   // ro/rw/create/none; =value/unset; talk/own/see/none; present
	Revoked bool   `json:"revoked,omitempty"`
	Prov    Prov   `json:"prov"`
	// Action is what the row's button does: revert (drop the app
	// override's entry), revoke (take a lower layer's grant away), or ""
	// (read-only, with ReadOnly's reason: manifest-union, global-system,
	// unsupported).
	Action   string `json:"action,omitempty"`
	ReadOnly string `json:"read_only,omitempty"`
	// Mode is editable (filesystem modes, bus policies).
	Editable bool `json:"editable,omitempty"`
	// Layer: as Row.Layer.
	Layer string `json:"layer,omitempty"`
	// Parked: an entry the user turned off, kept by Parkland, not in any
	// override (parked.go); Flag is it as `flatpak override` writes it.
	// Parkable: an entry of the app's override that can be turned off.
	Parked   bool   `json:"parked,omitempty"`
	Flag     string `json:"flag,omitempty"`
	Parkable bool   `json:"parkable,omitempty"`
}

// fsToggles are the filesystem entries shown as switches.
var fsToggles = map[string]bool{"host": true, "host-os": true, "host-etc": true, "home": true,
	"host-root": true, perms.HostReset: true}

func layerName(k perms.LayerKind) string {
	switch k {
	case perms.LayerManifest:
		return "manifest"
	case perms.LayerSystemGlobal:
		return "system-global"
	case perms.LayerSystemApp:
		return "system-app"
	case perms.LayerUserGlobal:
		return "user-global"
	case perms.LayerUserApp:
		return "user-app"
	}
	return ""
}

func originName(o perms.Origin) string {
	switch o {
	case perms.OriginManifest:
		return "manifest"
	case perms.OriginSystem:
		return "system"
	case perms.OriginUserAdded:
		return "user-added"
	case perms.OriginUserRevoked:
		return "user-revoked"
	case perms.OriginUserChanged:
		return "user-changed"
	}
	return "none"
}

func prov(e perms.EntryState) Prov {
	return Prov{Origin: originName(e.Origin), Source: layerName(e.Source), Differs: e.DiffersFromManifest,
		Manifest: e.Manifest.Value, Conditional: e.Conditional}
}

// supported is Entry.Supported with the 1.10.7 backport of !host:reset.
func supported(e perms.Entry, version string) bool {
	if e.Supported(version) {
		return true
	}
	return e.ID == "filesystem:host-reset" &&
		perms.CompareVersions(version, "1.10.7") >= 0 && perms.CompareVersions(version, "1.11.0") < 0
}

// below is the stack without the app's user override: what "revert"
// falls back to.
func below(s *perms.Stack) *perms.Context {
	b := *s
	b.Layers[perms.LayerUserApp] = perms.Layer{Kind: perms.LayerUserApp}
	return b.Effective()
}

// pageMode says how a page is edited.
type pageMode int

const (
	editApp    pageMode = iota // an app: its user override
	editGlobal                 // the user's global override
	readOnly                   // the system's global override
)

// Labels of the rows the catalogue has no entry for (UITexts).
const (
	labelA11yBus = "Accessibility bus names"
	labelPolicy  = "Generic policies"
)

// buildGroups lays the stack's entries out along the catalogue.
func buildGroups(s *perms.Stack, version string, mode pageMode) []Group {
	entries := s.Entries()
	byItem := map[perms.Item]perms.EntryState{}
	for _, e := range entries {
		byItem[e.Item] = e
	}
	lookup := func(it perms.Item) perms.EntryState {
		if e, ok := byItem[it]; ok {
			return e
		}
		st := perms.State{}
		if it.Kind.IsToggle() {
			st.Value = "off"
		}
		return perms.EntryState{Item: it, State: st, Manifest: st}
	}
	revokeOK := perms.CompareVersions(version, "0.10.2") >= 0 // !path
	unsetOK := perms.CompareVersions(version, "1.10.0") >= 0  // --unset-env

	var groups []Group
	for _, g := range perms.Groups {
		grp := Group{ID: string(g)}
		for _, ce := range perms.Catalog {
			if ce.Group != g {
				continue
			}
			row := Row{Entry: ce.ID, Label: ce.Label, Description: ce.Description, Example: ce.Example,
				Flag: ce.Flag, MinVersion: ce.MinVersion, Supported: supported(ce, version), Extra: ce.Extra}
			if ce.Type == perms.Toggle {
				row.Type = "toggle"
				e := lookup(perms.Item{Kind: ce.Kind, Name: ce.Name})
				row.Value = e.State.Value
				if ce.Kind == perms.KindFilesystem {
					if ce.Name == perms.HostReset {
						row.On = e.State.Present
					} else {
						row.On = perms.Granted(ce.Kind, e.State)
					}
				} else {
					row.On = e.State.Value == "on"
				}
				row.Prov = prov(e)
				switch {
				case mode == readOnly:
					row.ReadOnly = "global-system"
				case e.Conditional:
					row.ReadOnly = "conditional"
				case !row.Supported:
					row.ReadOnly = "unsupported"
				}
				grp.Rows = append(grp.Rows, row)
				continue
			}
			row.Type = "list"
			kind := ce.Kind
			for _, e := range entries {
				if e.Item.Kind != kind || kind == perms.KindFilesystem && fsToggles[e.Item.Name] {
					continue
				}
				row.Values = append(row.Values, listValue(e, mode, row.Supported, revokeOK, unsetOK))
			}
			if mode != readOnly && row.Supported {
				row.Add = true
			}
			switch kind {
			case perms.KindFilesystem:
				row.Modes = []string{"rw", "ro", "create"}
				if revokeOK {
					row.Modes = append(row.Modes, "none")
				}
			case perms.KindSessionBus, perms.KindSystemBus:
				row.Policies = []string{"talk", "own", "none"}
			case perms.KindEnv:
				if unsetOK {
					row.Policies = []string{"set", "unset"}
				}
			}
			if mode == readOnly {
				row.ReadOnly = "global-system"
			}
			grp.Rows = append(grp.Rows, row)
		}
		groups = append(groups, grp)
	}
	// What the catalogue has no editor for, so nothing set is hidden.
	other := Group{ID: "other"}
	for _, kind := range []perms.ItemKind{perms.KindA11yBus, perms.KindPolicy} {
		var vals []Value
		for _, e := range entries {
			if e.Item.Kind == kind {
				v := Value{Name: e.Item.Name, Display: display(e.Item, e.State), State: e.State.Value, Prov: prov(e),
					ReadOnly: "no-editor"}
				vals = append(vals, v)
			}
		}
		if len(vals) == 0 {
			continue
		}
		id, label := "a11y-bus", labelA11yBus
		if kind == perms.KindPolicy {
			id, label = "policy", labelPolicy
		}
		other.Rows = append(other.Rows, Row{Entry: id, Type: "list", Label: label, Supported: true, Values: vals,
			ReadOnly: "no-editor"})
	}
	if len(other.Rows) > 0 {
		groups = append(groups, other)
	}
	return groups
}

// revokedState says whether a list item's state takes access away.
func revokedState(k perms.ItemKind, s perms.State) bool {
	switch k {
	case perms.KindFilesystem, perms.KindSessionBus, perms.KindSystemBus:
		return s.Value == "none"
	case perms.KindEnv:
		return s.Value == "unset"
	}
	return false
}

func listValue(e perms.EntryState, mode pageMode, supported, revokeOK, unsetOK bool) Value {
	k := e.Item.Kind
	v := Value{Name: e.Item.Name, Display: display(e.Item, e.State), State: e.State.Value, Prov: prov(e),
		Revoked: revokedState(k, e.State) || !e.State.Present}
	if v.State == "" && e.State.Present {
		v.State = "present"
	}
	switch {
	case mode == readOnly:
		v.ReadOnly = "global-system"
		return v
	case !supported:
		v.ReadOnly = "unsupported"
		return v
	}
	if e.Source == perms.LayerUserApp {
		// The app's own override set it: dropping the entry falls back to
		// the layers below.
		v.Action = "revert"
		v.Editable = k == perms.KindFilesystem || k == perms.KindSessionBus || k == perms.KindSystemBus
		v.Parkable = mode == editApp && parkedKinds[k]
		return v
	}
	if !e.State.Present {
		return v
	}
	switch k {
	case perms.KindFilesystem:
		v.Editable = true
		if !v.Revoked && revokeOK {
			v.Action = "revoke"
		}
	case perms.KindSessionBus, perms.KindSystemBus:
		v.Editable = true
		if !v.Revoked {
			v.Action = "revoke"
		}
	case perms.KindEnv:
		if !v.Revoked && unsetOK {
			v.Action = "revoke"
		}
	case perms.KindPersistent, perms.KindUSBEnumerable, perms.KindUSBHidden:
		// flatpak merges these as a union: a lower layer's entry cannot
		// be taken back (USB devices can be blocked instead).
		v.ReadOnly = "union"
	}
	return v
}

// display is an item as `flatpak override` (or the metadata) spells it.
func display(it perms.Item, s perms.State) string {
	if !s.Present {
		// Set in some layer, gone from the result (a host:reset above it).
		if it.Kind == perms.KindFilesystem {
			return perms.UnparseFilesystem(it.Name, perms.FsReadWrite)
		}
		return it.Name
	}
	switch it.Kind {
	case perms.KindFilesystem:
		mode := map[string]perms.FsMode{"none": perms.FsNone, "ro": perms.FsReadOnly, "rw": perms.FsReadWrite,
			"create": perms.FsCreate}[s.Value]
		return perms.UnparseFilesystem(it.Name, mode)
	case perms.KindEnv:
		if s.Value == "unset" {
			return it.Name + " (unset)"
		}
		return it.Name + s.Value
	case perms.KindSessionBus, perms.KindSystemBus, perms.KindA11yBus:
		return it.Name + "=" + s.Value
	case perms.KindPolicy:
		return it.Name + "=" + s.Value
	}
	return it.Name
}
