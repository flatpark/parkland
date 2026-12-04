package core

import (
	"errors"
	"fmt"
	"strings"

	"github.com/flatpark/parkland/internal/appinfo"
	"github.com/flatpark/parkland/internal/perms"
)

// FlatPark's suggested permissions (flatpark::option::<slug> in the app's
// metainfo): one switch per suggestion. On means every permission of the
// suggestion is in effect, whichever layer gives it; turning it on writes
// the missing ones into the user override, turning it off deletes the
// user override's entries for them (back to the defaults; nothing is
// revoked). What a lower layer gives cannot be turned off here.

// OptionRow is one suggestion with its state.
type OptionRow struct {
	Slug  string       `json:"slug"`
	Title appinfo.Text `json:"title"`
	Help  appinfo.Text `json:"help"`
	Value string       `json:"value"`
	// Valid: offered as a switch; otherwise Error says why.
	Valid bool   `json:"valid"`
	Error string `json:"error,omitempty"`
	// State: on, off or partial ("" when not valid).
	State string       `json:"state,omitempty"`
	Flags []OptionFlag `json:"flags"`
	// CanTurnOff: turning off would change the user override (some flag
	// is given by it alone).
	CanTurnOff bool `json:"can_turn_off,omitempty"`
}

// OptionFlag is one permission of a suggestion.
type OptionFlag struct {
	// Flag is how `flatpak override` writes it.
	Flag string `json:"flag"`
	On   bool   `json:"on"`
	// Source is the layer that gives it (when On): manifest,
	// system-global, system-app, user-global, user-app.
	Source string `json:"source,omitempty"`
	// Below: a layer under the app's user override gives it, so turning the
	// suggestion off leaves it on.
	Below bool `json:"below,omitempty"`
}

type optionItem struct {
	item perms.Item
	want perms.State
	flag string
}

func optionItems(o appinfo.Option) ([]optionItem, error) {
	_, c, err := appinfo.ParseOptionFlags(o.Value)
	if err != nil {
		return nil, err
	}
	var out []optionItem
	for _, it := range c.Items() {
		st := c.StateOf(it)
		flag := it.String()
		if fs, err := perms.FlagsFor(it, st); err == nil && len(fs) > 0 {
			flag = strings.Join(fs, " ")
		}
		out = append(out, optionItem{it, st, flag})
	}
	return out, nil
}

// covers reports whether an effective state gives at least what a
// suggestion asks for.
func covers(k perms.ItemKind, have, want perms.State) bool {
	switch {
	case k.IsToggle():
		return have.Value == "on"
	case k == perms.KindFilesystem:
		rank := map[string]int{"ro": 1, "rw": 2, "create": 3}
		if want.Value == "create" {
			return have.Value == "create"
		}
		return rank[have.Value] >= rank[want.Value] && rank[have.Value] > 0
	case k == perms.KindSessionBus || k == perms.KindSystemBus:
		rank := map[string]int{"see": 1, "talk": 2, "own": 3}
		return rank[have.Value] >= rank[want.Value]
	case k == perms.KindEnv:
		return have.Present && have.Value == want.Value
	}
	return have.Present
}

// options lays out an app's suggestions against its stack.
func optionRows(info *appinfo.Info, st *perms.Stack) []OptionRow {
	if info == nil || len(info.Options) == 0 {
		return nil
	}
	eff := st.Effective()
	under := below(st)
	sources := map[perms.Item]perms.LayerKind{}
	for _, e := range st.Entries() {
		sources[e.Item] = e.Source
	}
	b := *st
	b.Layers[perms.LayerUserApp] = perms.Layer{Kind: perms.LayerUserApp}
	belowSources := map[perms.Item]perms.LayerKind{}
	for _, e := range b.Entries() {
		belowSources[e.Item] = e.Source
	}
	user := st.Layers[perms.LayerUserApp].Context
	var rows []OptionRow
	for _, o := range info.Options {
		r := OptionRow{Slug: o.Slug, Title: o.Title, Help: o.Help, Value: o.Value, Valid: o.Valid, Error: o.Error,
			Flags: []OptionFlag{}}
		items, err := optionItems(o)
		if !o.Valid || err != nil {
			for _, f := range o.Flags {
				r.Flags = append(r.Flags, OptionFlag{Flag: f})
			}
			r.Valid = false
			rows = append(rows, r)
			continue
		}
		on := 0
		for _, oi := range items {
			f := OptionFlag{Flag: oi.flag, On: covers(oi.item.Kind, eff.StateOf(oi.item), oi.want)}
			f.Below = covers(oi.item.Kind, under.StateOf(oi.item), oi.want)
			if f.On {
				on++
				src := sources[oi.item]
				if f.Below {
					src = belowSources[oi.item]
				}
				f.Source = layerName(src)
			}
			if user != nil && user.StateOf(oi.item).Present && perms.Granted(oi.item.Kind, user.StateOf(oi.item)) && !f.Below {
				r.CanTurnOff = true
			}
			r.Flags = append(r.Flags, f)
		}
		switch on {
		case len(items):
			r.State = "on"
		case 0:
			r.State = "off"
		default:
			r.State = "partial"
		}
		rows = append(rows, r)
	}
	return rows
}

// ErrProvidedBelow: the suggestion is on through a layer under the user
// override (the manifest, a system or the global override), which this
// page does not change.
var ErrProvidedBelow = errors.New("given by a layer below the app's user override; it cannot be turned off here")

// SetOption turns a suggestion on or off (revision: the page's
// Detail.Revision, as with Apply) and returns the page read back.
func (p *Parkland) SetOption(key, slug string, on bool, revision string) (*Detail, error) {
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Detail, error) {
		d, derr := p.Detail(key)
		if derr != nil {
			return nil, err
		}
		return d, &EditError{Err: err, Detail: d}
	}
	path := p.paths.UserAppOverridePath(a.ID)
	if fingerprint(path) != revision {
		return fail(ErrConflict)
	}
	info, err := p.metainfo(a)
	if err != nil {
		return fail(err)
	}
	var opt *appinfo.Option
	for i := range info.Options {
		if info.Options[i].Slug == slug {
			opt = &info.Options[i]
		}
	}
	if opt == nil {
		return fail(fmt.Errorf("%s: no suggestion %q", a.ID, slug))
	}
	if !opt.Valid {
		return fail(fmt.Errorf("suggestion %q: %s", slug, opt.Error))
	}
	items, err := optionItems(*opt)
	if err != nil {
		return fail(err)
	}
	st := p.stack(a)
	var plan perms.Plan
	if on {
		eff := st.Effective()
		var changes []perms.Change
		for _, oi := range items {
			if !covers(oi.item.Kind, eff.StateOf(oi.item), oi.want) {
				changes = append(changes, perms.Change{Item: oi.item, State: oi.want})
			}
		}
		if len(changes) > 0 {
			if plan, err = st.PlanUser(changes...); err != nil {
				return fail(explain(err))
			}
		}
	} else {
		plan, err = optionOffPlan(st, items)
		if err != nil {
			return fail(err)
		}
	}
	if !plan.Empty() {
		data, err := st.ApplyUser(plan)
		if err != nil {
			return fail(err)
		}
		if err := perms.WriteOverride(path, data); err != nil {
			return fail(err)
		}
	}
	return p.Detail(key)
}

// optionOffPlan deletes the user override's grants of the suggestion's
// permissions. With nothing to delete while the suggestion is on, a lower
// layer gives it: ErrProvidedBelow.
func optionOffPlan(st *perms.Stack, items []optionItem) (perms.Plan, error) {
	user := st.Layers[perms.LayerUserApp]
	if user.Err != nil {
		return perms.Plan{}, user.Err
	}
	var plan perms.Plan
	for _, oi := range items {
		if user.Context == nil {
			break
		}
		s := user.Context.StateOf(oi.item)
		if s.Present && perms.Granted(oi.item.Kind, s) {
			plan.Drops = append(plan.Drops, oi.item)
		}
	}
	if plan.Empty() {
		eff := st.Effective()
		for _, oi := range items {
			if covers(oi.item.Kind, eff.StateOf(oi.item), oi.want) {
				return plan, ErrProvidedBelow
			}
		}
	}
	return plan, nil
}
