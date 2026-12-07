package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
)

// The global page's three-way edits (allow, deny, unset in the user's
// global override), their preview over every installed app, exceptions
// written into apps' own overrides, and undo. flatpak merges the user
// global override after the manifest and the system overrides and before
// the app's own user override (flatpak_deploy_get_overrides), so a deny
// written there takes a grant away from every app whose own user override
// does not give it back; that own override is where exceptions go.

// ItemRef names one permission: the catalogue entry and the item's name
// (the toggle's name, or a list value's: a path, a bus name, a variable).
type ItemRef struct {
	Entry string `json:"entry"`
	Name  string `json:"name"`
}

func itemRef(it perms.Item) ItemRef {
	ce, _ := perms.EntryFor(it)
	return ItemRef{Entry: ce.ID, Name: it.Name}
}

// ImpactChange is one item whose effective state an edit changes, as
// stateText spells states (on/off; ro/rw/create/none; talk/own/see/none;
// =value/unset; present/"").
type ImpactChange struct {
	Entry  string `json:"entry"`
	Name   string `json:"name"`
	Before string `json:"before"`
	After  string `json:"after"`
	// Lost: the change takes access away (otherwise it gives some).
	Lost bool `json:"lost,omitempty"`
}

// AppImpact is what an edit does to one app. Hints are consequence codes
// for the page to put into words: no-display, x11-session-only,
// no-network, no-sound, no-gpu, no-home, no-spawn.
type AppImpact struct {
	Key     string         `json:"key"`
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Changes []ImpactChange `json:"changes"`
	Hints   []string       `json:"hints,omitempty"`
}

// RelatedEntry is a filesystem entry of an app's manifest that resolves to
// the denied path, above it or below it (an app with home still reaches a
// denied ~/Downloads through home).
type RelatedEntry struct {
	Key      string `json:"key"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Entry    string `json:"entry"`    // as the manifest writes it: xdg-download:ro, home
	Resolved string `json:"resolved"` // host path it resolves to ("/" for host)
}

// GlobalPreview is what a layer edit of the global page would do; nothing
// is written.
type GlobalPreview struct {
	// Revision is the global override's fingerprint the preview was made
	// from (pass it back as Edit.Revision).
	Revision string `json:"revision"`
	// Flags are the `flatpak override --user` flags that will be applied;
	// Drops the global's own entries that will be removed instead (unset:
	// flatpak has no flag for that). Command is the flatpak command line
	// when there are no drops.
	Flags   []string `json:"flags"`
	Drops   []string `json:"drops,omitempty"`
	Command string   `json:"command,omitempty"`
	// Affected are the apps whose effective permissions change, by name;
	// Parkland itself is not among them but in Self.
	Affected []AppImpact `json:"affected"`
	// Exempt are the apps that would be affected without their own user
	// override, which keeps them as they are.
	Exempt []AppImpact `json:"exempt"`
	// Self: Parkland loses something; Apply then keeps it in Parkland's
	// own override, Keep or not.
	Self *AppImpact `json:"self,omitempty"`
	// Related: for a denied path that affects no app, the manifests'
	// filesystem entries that resolve to the same path, above or below.
	Related []RelatedEntry `json:"related,omitempty"`
}

// GlobalSummary is the global page's overview of the current global
// override, against no global override at all.
type GlobalSummary struct {
	// Denied is the number of deny entries in the global override (what
	// ClearGlobalDenies removes).
	Denied int `json:"denied"`
	// Affected is the number of apps the global override takes something
	// away from; Exempt the number of apps whose own user override gives
	// back at least one thing it would take away.
	Affected int  `json:"affected"`
	Exempt   int  `json:"exempt"`
	CanUndo  bool `json:"can_undo"`
}

// ErrNothingToUndo: no global layer edit to undo (only the last one is
// kept, for the session).
var ErrNothingToUndo = errors.New("nothing to undo")

// ErrGlobalBroken: the global override cannot be read; RecoverGlobal
// moves it aside.
var ErrGlobalBroken = errors.New("the global override cannot be read by flatpak; recover it first")

// fileSnap is one file before a write (Existed false: there was no file)
// and its fingerprint after.
type fileSnap struct {
	path    string
	before  []byte
	existed bool
	after   string
}

// fileWrite is one file to write; remove deletes it instead.
type fileWrite struct {
	path   string
	data   []byte
	remove bool
}

func (p *Parkland) globalPath() string { return p.paths.UserAppOverridePath("") }

// readGlobal is the user global override's content (nil: no file).
func (p *Parkland) readGlobal() ([]byte, error) {
	data, err := os.ReadFile(p.globalPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrGlobalBroken, err)
	}
	if _, _, err := perms.ParseMetadata(data); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrGlobalBroken, err)
	}
	return data, nil
}

// layerEdit reads a layer edit: the item, the value and allow's mode.
//
// Toggles name their catalogue entry. List items give Name: a filesystem
// location as typed (normalised by flatpak's parser; a typed ":ro" or
// ":create" is allow's mode unless Policy gives one), a bus name, a
// variable, a USB query. Policy is allow's mode: ro, rw or create for
// filesystems (rw by default), talk or own for bus names (talk).
func layerEdit(e Edit) (perms.Item, perms.LayerValue, string, error) {
	ce, ok := perms.Lookup(e.Entry)
	if !ok {
		return perms.Item{}, "", "", fmt.Errorf("unknown entry %q", e.Entry)
	}
	v, err := perms.ParseLayerValue(e.Value)
	if err != nil {
		return perms.Item{}, "", "", err
	}
	mode := e.Policy
	if ce.Type == perms.Toggle {
		return perms.Item{Kind: ce.Kind, Name: ce.Name}, v, mode, nil
	}
	name := strings.TrimSpace(e.Name)
	if name == "" {
		return perms.Item{}, "", "", errors.New("no item named")
	}
	switch ce.Kind {
	case perms.KindFilesystem:
		name = strings.TrimPrefix(name, "!")
		fsName, m, err := perms.ParseFilesystem(name, false)
		if err != nil {
			return perms.Item{}, "", "", err
		}
		if mode == "" && v == perms.LayerAllow && m != perms.FsReadWrite {
			mode = m.String()
		}
		if fsName == perms.HostReset {
			return perms.Item{}, "", "", errors.New("host-reset is a switch")
		}
		name = fsName
	case perms.KindEnv:
		if strings.Contains(name, "=") {
			return perms.Item{}, "", "", errors.New("name the variable only")
		}
	case perms.KindUSBEnumerable, perms.KindUSBHidden:
		q, err := perms.ParseUSBQuery(name)
		if err != nil {
			return perms.Item{}, "", "", err
		}
		name = q.String()
	}
	return perms.Item{Kind: ce.Kind, Name: name}, v, mode, nil
}

// planGlobal is a layer edit's plan and the global override after it.
func (p *Parkland) planGlobal(e Edit) (perms.Item, perms.LayerValue, perms.Plan, []byte, []byte, error) {
	it, v, mode, err := layerEdit(e)
	if err != nil {
		return it, v, perms.Plan{}, nil, nil, err
	}
	data, err := p.readGlobal()
	if err != nil {
		return it, v, perms.Plan{}, nil, nil, err
	}
	plan, err := perms.PlanLayerMode(data, it, v, mode)
	if err != nil {
		return it, v, perms.Plan{}, nil, nil, explain(err)
	}
	next := data
	if !plan.Empty() {
		if next, err = perms.ApplyPlan(data, plan); err != nil {
			return it, v, perms.Plan{}, nil, nil, err
		}
	}
	return it, v, plan, data, next, nil
}

func (p *Parkland) appsSnapshot() []*installs.App {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.apps
}

// stateText spells an effective state for the preview.
func stateText(it perms.Item, s perms.State) string {
	switch {
	case it.Kind.IsToggle():
		return s.Value
	case it.Kind == perms.KindFilesystem || it.Kind == perms.KindSessionBus || it.Kind == perms.KindSystemBus:
		if !s.Present {
			return "none"
		}
		return s.Value
	case !s.Present:
		return ""
	case s.Value == "":
		return "present"
	}
	return s.Value
}

func impactChanges(cs []perms.ItemChange) []ImpactChange {
	out := []ImpactChange{}
	for _, c := range cs {
		r := itemRef(c.Item)
		out = append(out, ImpactChange{Entry: r.Entry, Name: r.Name, Before: stateText(c.Item, c.Before),
			After: stateText(c.Item, c.After), Lost: c.Lost()})
	}
	return out
}

func impact(a *installs.App, cs []perms.ItemChange, before, after *perms.Context) AppImpact {
	return AppImpact{Key: rowKey(a), ID: a.ID, Name: a.Name, Changes: impactChanges(cs), Hints: consequences(before, after, a.HasExtension(SpawnExtension))}
}

// consequences are the hint codes for going from effective permissions
// before to after; spawn: the app declares flatpark-spawn's extension
// point (no-spawn means nothing to an app without it).
func consequences(before, after *perms.Context, spawn bool) []string {
	on := func(c *perms.Context, k perms.ItemKind, name string) bool {
		return c.StateOf(perms.Item{Kind: k, Name: name}).Value == "on"
	}
	x11 := func(c *perms.Context) bool {
		return on(c, perms.KindSocket, "x11") || on(c, perms.KindSocket, "fallback-x11")
	}
	display := func(c *perms.Context) bool { return x11(c) || on(c, perms.KindSocket, "wayland") }
	gpu := func(c *perms.Context) bool { return on(c, perms.KindDevice, "dri") || on(c, perms.KindDevice, "all") }
	home := func(c *perms.Context) bool {
		return perms.Granted(perms.KindFilesystem, c.StateOf(perms.Item{Kind: perms.KindFilesystem, Name: "home"})) ||
			perms.Granted(perms.KindFilesystem, c.StateOf(perms.Item{Kind: perms.KindFilesystem, Name: "host"}))
	}
	var out []string
	lost := func(code string, f func(*perms.Context) bool) {
		if f(before) && !f(after) {
			out = append(out, code)
		}
	}
	switch {
	case display(before) && !display(after):
		out = append(out, "no-display")
	case x11(before) && !x11(after) && on(after, perms.KindSocket, "wayland"):
		// Without x11 the app still opens on Wayland, but not in an X11
		// session (fallback-x11 is what gives it X11 there).
		out = append(out, "x11-session-only")
	}
	lost("no-network", func(c *perms.Context) bool { return on(c, perms.KindShare, "network") })
	lost("no-sound", func(c *perms.Context) bool { return on(c, perms.KindSocket, "pulseaudio") })
	lost("no-gpu", gpu)
	lost("no-home", home)
	if spawn {
		lost("no-spawn", hasTalkName)
	}
	return out
}

// PreviewGlobal says what a layer edit of the global page would do to
// every installed app (all visible installations; system overrides apply
// to system apps as usual), writing nothing.
func (p *Parkland) PreviewGlobal(e Edit) (*GlobalPreview, error) {
	it, v, plan, _, next, err := p.planGlobal(e)
	if err != nil {
		return nil, err
	}
	pv := &GlobalPreview{Revision: fingerprint(p.globalPath()), Flags: append([]string{}, plan.Flags...),
		Affected: []AppImpact{}, Exempt: []AppImpact{}}
	for _, d := range plan.Drops {
		pv.Drops = append(pv.Drops, d.String())
	}
	if len(plan.Drops) == 0 && len(plan.Flags) > 0 {
		pv.Command = plan.Command("")
	}
	apps := p.appsSnapshot()
	for _, a := range apps {
		st := p.stack(a)
		d, err := st.SimulateUserGlobal(next)
		if err != nil {
			return nil, err
		}
		if a.ID == SelfID {
			if lost := d.Lost(); len(lost) > 0 && pv.Self == nil {
				x := impact(a, lost, d.Before, d.After)
				pv.Self = &x
			}
			continue
		}
		if !d.Empty() {
			pv.Affected = append(pv.Affected, impact(a, d.Changes, d.Before, d.After))
			continue
		}
		if !st.HasUserOverride() {
			continue
		}
		bare, err := st.Replace(perms.LayerUserApp, nil)
		if err != nil {
			return nil, err
		}
		if d2, err := bare.SimulateUserGlobal(next); err == nil && !d2.Empty() {
			pv.Exempt = append(pv.Exempt, impact(a, d2.Changes, d2.Before, d2.After))
		}
	}
	byName := func(xs []AppImpact) {
		sort.SliceStable(xs, func(i, j int) bool {
			a, b := strings.ToLower(xs[i].Name), strings.ToLower(xs[j].Name)
			if a != b {
				return a < b
			}
			return xs[i].Key < xs[j].Key
		})
	}
	byName(pv.Affected)
	byName(pv.Exempt)
	if it.Kind == perms.KindFilesystem && v == perms.LayerDeny && len(pv.Affected) == 0 && pv.Self == nil {
		pv.Related = p.related(apps, it)
	}
	return pv, nil
}

// related lists the manifests' filesystem entries that resolve to the
// path of it, above it or below it, resolved as the Disk tab does.
func (p *Parkland) related(apps []*installs.App, it perms.Item) []RelatedEntry {
	h := p.host()
	target := h.Resolve(it.Name)
	if target.Path == "" {
		return nil
	}
	var out []RelatedEntry
	for _, a := range apps {
		m := p.stack(a).Layers[perms.LayerManifest].Context
		if m == nil {
			continue
		}
		for _, mi := range m.Items() {
			if mi.Kind != perms.KindFilesystem || mi.Name == it.Name {
				continue
			}
			st := m.StateOf(mi)
			if !perms.Granted(perms.KindFilesystem, st) {
				continue
			}
			resolved := ""
			if mi.Name == "host" {
				// Every file but the system directories.
				resolved = "/"
			} else if r := h.Resolve(mi.Name); r.Path != "" {
				if !isAncestor(r.Path, target.Path) && !isAncestor(target.Path, r.Path) {
					continue
				}
				resolved = r.Path
			}
			if resolved == "" {
				continue
			}
			out = append(out, RelatedEntry{Key: rowKey(a), ID: a.ID, Name: a.Name, Entry: display(mi, st), Resolved: resolved})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a != b {
			return a < b
		}
		return out[i].Entry < out[j].Entry
	})
	return out
}

// applyLayer is Apply's layer edit on the global page: the exceptions
// first (Keep, and Parkland itself when it loses something), each in the
// app's own user override, then the global override; all or nothing.
func (p *Parkland) applyLayer(e Edit) (*Detail, error) {
	path := p.globalPath()
	fail := func(err error) (*Detail, error) {
		d, derr := p.Detail(GlobalKey)
		if derr != nil {
			return nil, err
		}
		return d, &EditError{Err: err, Detail: d}
	}
	if fingerprint(path) != e.Revision {
		return fail(ErrConflict)
	}
	_, v, plan, _, next, err := p.planGlobal(e)
	if err != nil {
		return fail(err)
	}
	if len(e.Keep) > 0 && v != perms.LayerDeny {
		return fail(errors.New("exceptions go with deny only"))
	}
	if plan.Empty() {
		return p.Detail(GlobalKey)
	}
	keep := map[string]bool{}
	for _, k := range e.Keep {
		a, err := p.find(k)
		if err != nil {
			return fail(err)
		}
		keep[rowKey(a)] = true
	}
	var writes []fileWrite
	pending := map[string]int{} // override path → index in writes
	for _, a := range p.appsSnapshot() {
		self := a.ID == SelfID
		if !keep[rowKey(a)] && !self {
			continue
		}
		upath := p.paths.UserAppOverridePath(a.ID)
		st := p.stack(a)
		if i, ok := pending[upath]; ok {
			// Another installation of the same id: one override file.
			if st, err = st.Replace(perms.LayerUserApp, writes[i].data); err != nil {
				return fail(err)
			}
		}
		d, err := st.SimulateUserGlobal(next)
		if err != nil {
			return fail(err)
		}
		changes := d.Changes
		if self && !keep[rowKey(a)] {
			changes = d.Lost()
		}
		data, err := keepAsBefore(st, next, changes)
		if err != nil {
			return fail(fmt.Errorf("%s: %w", a.ID, explain(err)))
		}
		if data == nil {
			continue
		}
		if i, ok := pending[upath]; ok {
			writes[i].data = data
		} else {
			pending[upath] = len(writes)
			writes = append(writes, fileWrite{path: upath, data: data})
		}
	}
	writes = append(writes, fileWrite{path: path, data: next})
	if err := p.commit(writes, true); err != nil {
		return fail(err)
	}
	return p.Detail(GlobalKey)
}

// keepAsBefore is the app's user override that keeps the changed items at
// their state before, with the user global override replaced by global
// (nil: nothing to write). PlanUser writes wanted effective states, so the
// exception is exactly what the app had.
func keepAsBefore(st *perms.Stack, global []byte, changes []perms.ItemChange) ([]byte, error) {
	if len(changes) == 0 {
		return nil, nil
	}
	after, err := st.Replace(perms.LayerUserGlobal, global)
	if err != nil {
		return nil, err
	}
	var want []perms.Change
	for _, c := range changes {
		want = append(want, perms.Change{Item: c.Item, State: c.Before})
	}
	plan, err := after.PlanUser(want...)
	if err != nil {
		return nil, err
	}
	if plan.Empty() {
		return nil, nil
	}
	return after.ApplyUser(plan)
}

// commit writes the files in order. When one fails, every file is put
// back as it was before (content, or no file), so nothing is left half
// done. With record, what they were is kept for UndoGlobal (the last
// commit only).
func (p *Parkland) commit(writes []fileWrite, record bool) error {
	snaps := make([]fileSnap, len(writes))
	for i, w := range writes {
		snaps[i].path = w.path
		data, err := os.ReadFile(w.path)
		switch {
		case err == nil:
			snaps[i].before, snaps[i].existed = data, true
		case !errors.Is(err, fs.ErrNotExist):
			return err
		}
	}
	for i, w := range writes {
		var err error
		if w.remove {
			err = perms.ResetOverride(w.path)
		} else {
			err = p.writeFile(w.path, w.data)
		}
		if err != nil {
			if rerr := restore(snaps[:i+1]); rerr != nil {
				return fmt.Errorf("%w (and putting the files back failed: %v)", err, rerr)
			}
			return err
		}
		snaps[i].after = fingerprint(w.path)
	}
	if record {
		p.mu.Lock()
		p.undo = snaps
		p.mu.Unlock()
	}
	return nil
}

// restore puts files back as the snapshots say, last first.
func restore(snaps []fileSnap) error {
	var errs []error
	for i := len(snaps) - 1; i >= 0; i-- {
		s := snaps[i]
		var err error
		if s.existed {
			err = perms.WriteOverride(s.path, s.before)
		} else {
			err = perms.ResetOverride(s.path)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// canUndo: there is a recorded edit and its files are as it left them.
func (p *Parkland) canUndo() bool {
	p.mu.Lock()
	snaps := p.undo
	p.mu.Unlock()
	if snaps == nil {
		return false
	}
	for _, s := range snaps {
		if fingerprint(s.path) != s.after {
			return false
		}
	}
	return true
}

// UndoGlobal puts the files the last global layer edit (or
// ClearGlobalDenies) wrote back as they were: the global override and the
// apps' overrides it wrote exceptions into. When any of them has changed
// since, nothing is touched and the error is ErrConflict.
func (p *Parkland) UndoGlobal() (*Detail, error) {
	fail := func(err error) (*Detail, error) {
		d, derr := p.Detail(GlobalKey)
		if derr != nil {
			return nil, err
		}
		return d, &EditError{Err: err, Detail: d}
	}
	if err := p.undoLast(); err != nil {
		return fail(err)
	}
	return p.Detail(GlobalKey)
}

// undoLast puts the files of the last recorded commit (a global edit or
// a batch) back as they were, unless any changed since (ErrConflict).
func (p *Parkland) undoLast() error {
	p.mu.Lock()
	snaps := p.undo
	p.mu.Unlock()
	if snaps == nil {
		return ErrNothingToUndo
	}
	for _, s := range snaps {
		if fingerprint(s.path) != s.after {
			return fmt.Errorf("%s: %w", s.path, ErrConflict)
		}
	}
	// Last written first: for a global edit the global override, so no
	// moment has the deny without the exceptions.
	var writes []fileWrite
	for i := len(snaps) - 1; i >= 0; i-- {
		s := snaps[i]
		writes = append(writes, fileWrite{path: s.path, data: s.before, remove: !s.existed})
	}
	if err := p.commit(writes, false); err != nil {
		return err
	}
	p.mu.Lock()
	p.undo = nil
	p.mu.Unlock()
	return nil
}

// ClearGlobalDenies removes every deny entry from the global override
// (negated switches and filesystems, host:reset included, bus names with
// policy none, unset-environment), keeping the rest; it can be undone.
func (p *Parkland) ClearGlobalDenies(revision string) (*Detail, error) {
	path := p.globalPath()
	fail := func(err error) (*Detail, error) {
		d, derr := p.Detail(GlobalKey)
		if derr != nil {
			return nil, err
		}
		return d, &EditError{Err: err, Detail: d}
	}
	if fingerprint(path) != revision {
		return fail(ErrConflict)
	}
	data, err := p.readGlobal()
	if err != nil {
		return fail(err)
	}
	if data == nil {
		return p.Detail(GlobalKey)
	}
	c, _, _ := perms.ParseMetadata(data)
	denies := c.Denies()
	if len(denies) == 0 {
		return p.Detail(GlobalKey)
	}
	next, err := perms.ApplyPlan(data, perms.Plan{Drops: denies})
	if err != nil {
		return fail(err)
	}
	if err := p.commit([]fileWrite{{path: path, data: next}}, true); err != nil {
		return fail(err)
	}
	return p.Detail(GlobalKey)
}

// RecoverGlobal moves a global override flatpak cannot read aside, to
// global.broken-<UTC time> next to it (nothing is deleted); every app then
// starts without a user global override again.
func (p *Parkland) RecoverGlobal(revision string) (*Detail, error) {
	path := p.globalPath()
	fail := func(err error) (*Detail, error) {
		d, derr := p.Detail(GlobalKey)
		if derr != nil {
			return nil, err
		}
		return d, &EditError{Err: err, Detail: d}
	}
	if fingerprint(path) != revision {
		return fail(ErrConflict)
	}
	if _, err := os.Lstat(path); err != nil {
		return fail(errors.New("there is no global override"))
	}
	if _, err := p.readGlobal(); err == nil {
		return fail(errors.New("the global override is not broken"))
	}
	base := path + ".broken-" + time.Now().UTC().Format("20060102T150405Z")
	dest := base
	for i := 1; ; i++ {
		if _, err := os.Lstat(dest); errors.Is(err, fs.ErrNotExist) {
			break
		}
		dest = fmt.Sprintf("%s-%d", base, i)
	}
	if err := os.Rename(path, dest); err != nil {
		return fail(err)
	}
	return p.Detail(GlobalKey)
}

// globalDenied are the items the user global override takes away from an
// app: in effect without it, not with it. Before is the state without the
// global override, After with it.
func globalDenied(st *perms.Stack) ([]perms.ItemChange, *perms.Context, *perms.Context) {
	if st.Layers[perms.LayerUserGlobal].Context == nil {
		return nil, nil, nil
	}
	d, err := st.SimulateUserGlobal(nil)
	if err != nil {
		return nil, nil, nil
	}
	var out []perms.ItemChange
	for _, c := range d.Changes {
		if perms.Granted(c.Item.Kind, c.After) && !perms.Granted(c.Item.Kind, c.Before) {
			out = append(out, perms.ItemChange{Item: c.Item, Before: c.After, After: c.Before})
		}
	}
	return out, d.After, d.Before
}

// globalLost: the changes the user global override makes that take
// access away, and those the app's own user override undoes (exempt).
func globalLost(st *perms.Stack) (lost, exempt int) {
	if st.Layers[perms.LayerUserGlobal].Context == nil {
		return 0, 0
	}
	count := func(s *perms.Stack) map[perms.Item]bool {
		d, err := s.SimulateUserGlobal(nil)
		if err != nil {
			return nil
		}
		out := map[perms.Item]bool{}
		for _, c := range d.Changes {
			// Without the global is "before" here: lost is the reverse.
			if (perms.ItemChange{Item: c.Item, Before: c.After, After: c.Before}).Lost() {
				out[c.Item] = true
			}
		}
		return out
	}
	now := count(st)
	lost = len(now)
	if st.HasUserOverride() {
		if bare, err := st.Replace(perms.LayerUserApp, nil); err == nil {
			for it := range count(bare) {
				if !now[it] {
					exempt++
				}
			}
		}
	}
	return lost, exempt
}

// globalSummary is GlobalSummary for the current global override.
func (p *Parkland) globalSummary(global *perms.Context) *GlobalSummary {
	s := &GlobalSummary{CanUndo: p.canUndo()}
	if global == nil {
		return s
	}
	s.Denied = len(global.Denies())
	if global.Empty() {
		return s
	}
	for _, a := range p.appsSnapshot() {
		lost, exempt := globalLost(p.stack(a))
		if lost > 0 {
			s.Affected++
		}
		if exempt > 0 {
			s.Exempt++
		}
	}
	return s
}

// keepSelf writes back, into Parkland's own (just deleted) user override,
// what the user global override takes away from it, so "restore
// defaults" on its own page cannot lock it out.
func (p *Parkland) keepSelf(a *installs.App, snap fileSnap) ([]ItemRef, error) {
	st := p.stack(a)
	denied, _, _ := globalDenied(st)
	if len(denied) == 0 {
		return nil, nil
	}
	global := st.Layers[perms.LayerUserGlobal].Data
	var keep []perms.ItemChange
	var refs []ItemRef
	for _, c := range denied {
		keep = append(keep, perms.ItemChange{Item: c.Item, Before: c.Before, After: c.After})
		refs = append(refs, itemRef(c.Item))
	}
	data, err := keepAsBefore(st, global, keep)
	if err == nil && data != nil {
		err = p.writeFile(snap.path, data)
	}
	if err != nil {
		if rerr := restore([]fileSnap{snap}); rerr != nil {
			return nil, fmt.Errorf("%w (and putting the override back failed: %v)", err, rerr)
		}
		return nil, err
	}
	return refs, nil
}

func layerText(v perms.LayerValue) string {
	if v == perms.LayerUnset {
		return ""
	}
	return string(v)
}

// markLayers sets Row.Layer and Value.Layer on the global page: what the
// global override file itself says about each entry.
func markLayers(groups []Group, c *perms.Context) {
	for gi := range groups {
		for ri := range groups[gi].Rows {
			r := &groups[gi].Rows[ri]
			ce, ok := perms.Lookup(r.Entry)
			if !ok {
				continue
			}
			if ce.Type == perms.Toggle {
				r.Layer = layerText(perms.LayerValueOf(c, perms.Item{Kind: ce.Kind, Name: ce.Name}))
				continue
			}
			for vi := range r.Values {
				r.Values[vi].Layer = layerText(perms.LayerValueOf(c, perms.Item{Kind: ce.Kind, Name: r.Values[vi].Name}))
			}
		}
	}
}

// spawnTalkReason says why an app lacks the talk-name flatpark-spawn
// needs: global-denied-talk when the user global override takes it away,
// "" otherwise.
func spawnTalkReason(st *perms.Stack, talk bool) string {
	if talk || st.Layers[perms.LayerUserGlobal].Context == nil {
		return ""
	}
	if c, err := st.EffectiveWithUserGlobal(nil); err == nil && hasTalkName(c) {
		return "global-denied-talk"
	}
	return ""
}

// selfOverrideSnap reads Parkland's own user override before Reset.
func selfOverrideSnap(path string) (fileSnap, error) {
	s := fileSnap{path: path}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		s.before, s.existed = data, true
	case !errors.Is(err, fs.ErrNotExist):
		return s, err
	}
	return s, nil
}

// ExemptFromGlobal gives an app back, in its own user override, what the
// user global override takes away from it: the items in refs, or all of
// them when refs is empty. Each comes back as the app had it without the
// global override (keepAsBefore), so a denied x11 returns as x11 and a
// denied path with the mode the manifest gave it.
func (p *Parkland) ExemptFromGlobal(key string, refs []ItemRef, revision string) (*Detail, error) {
	if key == GlobalKey {
		return nil, errors.New("exceptions are made on an app's page")
	}
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	path := p.paths.UserAppOverridePath(a.ID)
	fail := func(err error) (*Detail, error) {
		d, derr := p.Detail(key)
		if derr != nil {
			return nil, err
		}
		return d, &EditError{Err: err, Detail: d}
	}
	if fingerprint(path) != revision {
		return fail(ErrConflict)
	}
	st := p.stack(a)
	denied, _, _ := globalDenied(st)
	want := map[ItemRef]bool{}
	for _, r := range refs {
		want[r] = true
	}
	var keep []perms.ItemChange
	for _, c := range denied {
		if len(want) == 0 || want[itemRef(c.Item)] {
			keep = append(keep, c)
		}
	}
	if len(keep) == 0 {
		return p.Detail(key)
	}
	data, err := keepAsBefore(st, st.Layers[perms.LayerUserGlobal].Data, keep)
	if err != nil {
		return fail(explain(err))
	}
	if data != nil {
		if err := p.writeFile(path, data); err != nil {
			return fail(err)
		}
	}
	return p.Detail(key)
}
