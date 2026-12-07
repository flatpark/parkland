package core

import (
	"errors"
	"fmt"
	"strings"

	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
)

// Detail returns the page of an app row (or app id), or of GlobalKey.
func (p *Parkland) Detail(key string) (*Detail, error) {
	if key == GlobalKey {
		return p.globalDetail(), nil
	}
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	st := p.stack(a)
	running, _ := p.runningApps()
	p.mu.Lock()
	remotes := p.remotes
	p.mu.Unlock()
	cfg := p.loadSpawn()
	row := p.row(a, remotes, running, cfg)
	d := &Detail{Key: row.Key, App: &row, FlatpakVersion: p.version,
		OverridePath: p.paths.UserAppOverridePath(a.ID), HasOverride: st.HasUserOverride(),
		Groups: buildGroups(st, p.version, editApp), Effective: string(st.Effective().InfoText())}
	addParked(d.Groups, p.parked(a.ID), st)
	p.fsSuggest(d.Groups)
	d.Revision = fingerprint(d.OverridePath)
	d.RunningKnown = p.RunningKnown()
	for _, err := range st.Errors() {
		d.Errors = append(d.Errors, err.Error())
	}
	d.SystemOverride = st.Layers[perms.LayerSystemApp].Exists || st.Layers[perms.LayerSystemGlobal].Exists
	if denied, without, with := globalDenied(st); len(denied) > 0 {
		for _, c := range denied {
			d.GlobalDenied = append(d.GlobalDenied, itemRef(c.Item))
		}
		d.GlobalHints = consequences(without, with, a.HasExtension(SpawnExtension))
	}
	d.Portals = p.portalPanel(a.ID)
	if a.HasExtension(SpawnExtension) {
		d.Spawn = p.spawnPanel(a, st, cfg)
	}
	d.About = p.about(a)
	if info, err := p.metainfo(a); err == nil {
		d.Options = optionRows(info, st)
		if d.Spawn != nil {
			d.Spawn.Suggested = info.Spawn
		}
	}
	p.remember(d)
	return d, nil
}

func (p *Parkland) globalDetail() *Detail {
	st := perms.LoadGlobalStack(p.paths)
	path := p.paths.UserAppOverridePath("")
	d := &Detail{Key: GlobalKey, Global: true, FlatpakVersion: p.version, OverridePath: path,
		HasOverride: st.HasUserOverride(), Revision: fingerprint(path),
		Groups: buildGroups(st, p.version, editGlobal), Effective: string(st.Effective().InfoText())}
	for _, err := range st.Errors() {
		d.Errors = append(d.Errors, err.Error())
	}
	p.fsSuggest(d.Groups)
	global := st.Layers[perms.LayerUserApp].Context
	markLayers(d.Groups, global)
	d.Summary = p.globalSummary(global)
	sys := &SystemGlobal{Path: perms.OverridePaths{UserDir: p.paths.SystemDir}.UserAppOverridePath("")}
	ss := perms.LoadGlobalStack(perms.OverridePaths{UserDir: p.paths.SystemDir})
	l := ss.Layers[perms.LayerUserApp]
	sys.Exists = l.Exists
	if l.Err != nil {
		sys.Error = l.Err.Error()
	}
	sys.Groups = buildGroups(ss, p.version, readOnly)
	sys.Effective = string(ss.Effective().InfoText())
	d.System = sys
	// Without the extension deployed the settings do nothing: no tab.
	if p.spawnInstalled() {
		d.Spawn = p.spawnGlobal()
	}
	p.remember(d)
	return d
}

// Edit is one change from the page.
type Edit struct {
	// Op: toggle (On), set (Name to Value: a filesystem mode, a bus
	// policy), revert (drop the override's entry for Name), revoke (take
	// a lower layer's grant of Name away), add (Value as typed, with
	// Policy for bus names and environment variables). On an app's page
	// also: park (turn the override's entry Name off, keeping it),
	// unpark (write it back), forget (delete the parked entry).
	//
	// layer (the global page only): Value allow, deny or unset puts the
	// entry (a switch, or the list item Name) in that state in the global
	// override itself; Policy is allow's mode (ro, rw, create; talk, own),
	// see layerEdit.
	Op     string `json:"op"`
	Entry  string `json:"entry"` // catalogue id
	Name   string `json:"name,omitempty"`
	On     bool   `json:"on,omitempty"`
	Value  string `json:"value,omitempty"`
	Policy string `json:"policy,omitempty"`
	// Revision is Detail.Revision of the page the edit was made on.
	Revision string `json:"revision"`
	// Keep (layer deny only) are app row keys to exempt: their own user
	// override keeps what the deny would take away.
	Keep []string `json:"keep,omitempty"`
}

// ErrConflict means the override changed on disk since the page was
// read; the edit was not made and the returned page is the disk's.
var ErrConflict = errors.New("the override was changed outside Parkland; reloaded from disk")

// EditError is an edit that could not be made, with the page as it is.
type EditError struct {
	Err    error
	Detail *Detail
}

func (e *EditError) Error() string { return e.Err.Error() }
func (e *EditError) Unwrap() error { return e.Err }

// target is the stack and file an edit of key goes to.
func (p *Parkland) target(key string) (*perms.Stack, string, error) {
	if key == GlobalKey {
		return perms.LoadGlobalStack(p.paths), p.paths.UserAppOverridePath(""), nil
	}
	a, err := p.find(key)
	if err != nil {
		return nil, "", err
	}
	return p.stack(a), p.paths.UserAppOverridePath(a.ID), nil
}

// Apply makes one edit, writes the user override at once (as Flatseal
// does) and returns the page read back from disk, so knock-on changes
// (x11 and fallback-x11, host:reset) show.
func (p *Parkland) Apply(key string, e Edit) (*Detail, error) {
	if e.Op == "layer" {
		if key != GlobalKey {
			return nil, errors.New("layer edits are for the global page")
		}
		return p.applyLayer(e)
	}
	st, path, err := p.target(key)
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
	if fingerprint(path) != e.Revision {
		return fail(ErrConflict)
	}
	switch e.Op {
	case "park", "unpark", "forget":
		if key == GlobalKey {
			return fail(errors.New("entries of the global override cannot be turned off"))
		}
		a, err := p.find(key)
		if err != nil {
			return nil, err
		}
		switch e.Op {
		case "park":
			err = p.park(a.ID, st, path, e)
		case "unpark":
			err = p.unpark(a.ID, st, path, e)
		default:
			err = p.forget(a.ID, e)
		}
		if err != nil {
			return fail(err)
		}
		return p.Detail(key)
	}
	ch, err := change(st, e)
	if err != nil {
		return fail(err)
	}
	plan, err := st.PlanUser(ch)
	if err != nil {
		return fail(explain(err))
	}
	if !plan.Empty() {
		data, err := st.ApplyUser(plan)
		if err != nil {
			return fail(err)
		}
		if err := p.writeFile(path, data); err != nil {
			return fail(err)
		}
	}
	return p.Detail(key)
}

// Reset is "restore defaults": the user override is deleted. On
// Parkland's own page, what the user global override takes away from it
// is then written back (Detail.SelfKept), so it cannot lock itself out.
func (p *Parkland) Reset(key string) (*Detail, error) {
	_, path, err := p.target(key)
	if err != nil {
		return nil, err
	}
	var self *installs.App
	if key != GlobalKey {
		if a, err := p.find(key); err == nil && a.ID == SelfID {
			self = a
		}
	}
	var snap fileSnap
	if self != nil {
		if snap, err = selfOverrideSnap(path); err != nil {
			return nil, err
		}
	}
	if err := perms.ResetOverride(path); err != nil {
		return nil, err
	}
	var kept []ItemRef
	if self != nil {
		if kept, err = p.keepSelf(self, snap); err != nil {
			return nil, err
		}
	}
	d, err := p.Detail(key)
	if d != nil {
		d.SelfKept = kept
	}
	return d, err
}

func explain(err error) error {
	switch {
	case errors.Is(err, perms.ErrConditional):
		return fmt.Errorf("conditional permissions are read-only: %w", err)
	case errors.Is(err, perms.ErrUnreachable):
		return fmt.Errorf("a user override cannot do this: %w", err)
	}
	return err
}

// change turns an edit into the wanted effective state of one item.
func change(st *perms.Stack, e Edit) (perms.Change, error) {
	ce, ok := perms.Lookup(e.Entry)
	if !ok {
		return perms.Change{}, fmt.Errorf("unknown entry %q", e.Entry)
	}
	base := below(st)
	switch e.Op {
	case "toggle":
		if ce.Type != perms.Toggle {
			return perms.Change{}, fmt.Errorf("%s is not a switch", e.Entry)
		}
		it := perms.Item{Kind: ce.Kind, Name: ce.Name}
		if ce.Kind != perms.KindFilesystem {
			return perms.ToggleChange(ce.Kind, ce.Name, e.On), nil
		}
		under := base.StateOf(it)
		if ce.Name == perms.HostReset {
			if e.On {
				return perms.Change{Item: it, State: perms.State{Present: true, Value: "none"}}, nil
			}
			return perms.Change{Item: it, State: under}, nil
		}
		granted := perms.Granted(perms.KindFilesystem, under)
		switch {
		case e.On && granted, !e.On && !granted:
			// What the layers below say already: drop the override's entry.
			return perms.Change{Item: it, State: under}, nil
		case e.On:
			return perms.Change{Item: it, State: perms.State{Present: true, Value: "rw"}}, nil
		}
		return perms.Change{Item: it, State: perms.State{Present: true, Value: "none"}}, nil
	case "revert":
		it, err := itemOf(ce, e.Name)
		if err != nil {
			return perms.Change{}, err
		}
		return perms.Change{Item: it, State: base.StateOf(it)}, nil
	case "revoke":
		it, err := itemOf(ce, e.Name)
		if err != nil {
			return perms.Change{}, err
		}
		v := map[perms.ItemKind]string{perms.KindFilesystem: "none", perms.KindEnv: "unset",
			perms.KindSessionBus: "none", perms.KindSystemBus: "none"}[it.Kind]
		if v == "" {
			return perms.Change{}, fmt.Errorf("%s: %w", e.Entry, perms.ErrUnreachable)
		}
		return perms.Change{Item: it, State: perms.State{Present: true, Value: v}}, nil
	case "set":
		it, err := itemOf(ce, e.Name)
		if err != nil {
			return perms.Change{}, err
		}
		return perms.Change{Item: it, State: perms.State{Present: true, Value: e.Value}}, nil
	case "add":
		return parseAdd(ce, e.Value, e.Policy)
	}
	return perms.Change{}, fmt.Errorf("unknown edit %q", e.Op)
}

// trimDirSlash drops the "/" a completed directory ends in ("~/Games/"
// is ~/Games), as long as a path is left: "~/", "/" and "xdg-run/" stay as
// typed.
func trimDirSlash(v string) string {
	if strings.Contains(v, ":") {
		return v
	}
	t := strings.TrimRight(v, "/")
	if strings.Contains(t, "/") {
		return t
	}
	return v
}

func itemOf(ce perms.Entry, name string) (perms.Item, error) {
	if ce.Type == perms.Toggle {
		return perms.Item{Kind: ce.Kind, Name: ce.Name}, nil
	}
	if name == "" {
		return perms.Item{}, errors.New("no item named")
	}
	return perms.Item{Kind: ce.Kind, Name: name}, nil
}

// AddFlag is the `flatpak override` flag a typed value of a list entry
// stands for; flatpak's own parser (perms.ParseFlags) then validates and
// canonicalises it.
func AddFlag(entry, value, policy string) (string, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", errors.New("empty value")
	}
	switch entry {
	case "filesystem:other":
		v = trimDirSlash(v)
		if rest, ok := strings.CutPrefix(v, "!"); ok {
			return "--nofilesystem=" + rest, nil
		}
		return "--filesystem=" + v, nil
	case "persistent":
		return "--persist=" + v, nil
	case "environment":
		if policy == "unset" {
			return "--unset-env=" + v, nil
		}
		if !strings.Contains(v, "=") {
			return "", errors.New("write VAR=VALUE")
		}
		return "--env=" + value, nil // the value keeps its blanks
	case "session-bus", "system-bus":
		prefix := ""
		if entry == "system-bus" {
			prefix = "system-"
		}
		switch policy {
		case "", "talk":
			return "--" + prefix + "talk-name=" + v, nil
		case "own":
			return "--" + prefix + "own-name=" + v, nil
		case "none":
			return "--" + prefix + "no-talk-name=" + v, nil
		}
		return "", fmt.Errorf("unknown policy %q", policy)
	case "usb:enumerable":
		return "--usb=" + v, nil
	case "usb:hidden":
		return "--nousb=" + v, nil
	}
	return "", fmt.Errorf("%s takes no values", entry)
}

func parseAdd(ce perms.Entry, value, policy string) (perms.Change, error) {
	flag, err := AddFlag(ce.ID, value, policy)
	if err != nil {
		return perms.Change{}, err
	}
	c, err := perms.ParseFlags(flag)
	if err != nil {
		return perms.Change{}, err
	}
	var its []perms.Item
	for _, it := range c.Items() {
		if it.Kind == ce.Kind {
			its = append(its, it)
		}
	}
	if len(its) != 1 {
		return perms.Change{}, fmt.Errorf("%s: not one %s entry", flag, ce.Kind)
	}
	return perms.Change{Item: its[0], State: c.StateOf(its[0])}, nil
}
