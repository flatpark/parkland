package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/flatpark/parkland/internal/perms"
)

// Parked entries (parkland#36): a list entry of an app's user override
// that the user turned off. flatpak rewrites the whole override on every
// save, so it cannot hold a disabled line or a comment; Parkland keeps the
// entry in its own data directory instead, as the flags `flatpak override`
// takes, and turning it on again writes those flags back. The override
// stays the truth: a parked entry the override has again (same value) is
// not shown.
//
// One file per app id, <data>/parked/<id>.json. It goes when Parkland
// uninstalls the app (the last branch of it); an app uninstalled some
// other way leaves it, listed with the stale overrides.

type parkedFile struct {
	ID      string        `json:"id"`
	Entries []parkedEntry `json:"entries"`
}

type parkedEntry struct {
	Flags  []string `json:"flags"`
	Parked string   `json:"parked,omitempty"` // RFC 3339
}

// item is the entry's item and its state in the override, read back
// from its flags.
func (e parkedEntry) item() (perms.Item, perms.State, error) {
	c, err := perms.ParseFlags(e.Flags...)
	if err != nil {
		return perms.Item{}, perms.State{}, err
	}
	its := c.Items()
	if len(its) != 1 {
		return perms.Item{}, perms.State{}, fmt.Errorf("%s: not one entry", strings.Join(e.Flags, " "))
	}
	return its[0], c.StateOf(its[0]), nil
}

// parkedKinds are the list entries that can be parked.
var parkedKinds = map[perms.ItemKind]bool{perms.KindFilesystem: true, perms.KindPersistent: true,
	perms.KindEnv: true, perms.KindSessionBus: true, perms.KindSystemBus: true,
	perms.KindUSBEnumerable: true, perms.KindUSBHidden: true}

func (p *Parkland) parkedDir() string { return filepath.Join(p.ownData, "parked") }

func (p *Parkland) parkedPath(id string) string { return filepath.Join(p.parkedDir(), id+".json") }

// parked reads an app's parked entries; a missing or unreadable file has
// none.
func (p *Parkland) parked(id string) []parkedEntry {
	data, err := os.ReadFile(p.parkedPath(id))
	if err != nil {
		return nil
	}
	var f parkedFile
	if json.Unmarshal(data, &f) != nil {
		return nil
	}
	return f.Entries
}

// saveParked writes an app's parked entries; none deletes the file.
func (p *Parkland) saveParked(id string, es []parkedEntry) error {
	path := p.parkedPath(id)
	if len(es) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(p.parkedDir(), 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(parkedFile{ID: id, Entries: es}, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// findParked is the index of the entry parked for it, -1 none.
func findParked(es []parkedEntry, it perms.Item) int {
	for i, e := range es {
		if eit, _, err := e.item(); err == nil && eit == it {
			return i
		}
	}
	return -1
}

// parkedValues are the rows of an app page's parked entries of one list
// kind, leaving out those its override has again as they were.
func parkedValues(es []parkedEntry, user *perms.Context, kind perms.ItemKind) []Value {
	var out []Value
	for _, e := range es {
		it, st, err := e.item()
		if err != nil || it.Kind != kind {
			continue
		}
		if user != nil && user.StateOf(it).Equal(st, kind) {
			continue
		}
		v := Value{Name: it.Name, Display: display(it, st), State: st.Value, Parked: true,
			Flag: strings.Join(e.Flags, " ")}
		if v.State == "" {
			v.State = "present"
		}
		out = append(out, v)
	}
	return out
}

// addParked puts an app's parked entries into its page's lists.
func addParked(groups []Group, es []parkedEntry, st *perms.Stack) {
	if len(es) == 0 {
		return
	}
	user := st.Layers[perms.LayerUserApp].Context
	for gi := range groups {
		for ri := range groups[gi].Rows {
			r := &groups[gi].Rows[ri]
			ce, ok := perms.Lookup(r.Entry)
			if !ok || r.Type != "list" || !parkedKinds[ce.Kind] || !r.Add {
				continue
			}
			r.Values = append(r.Values, parkedValues(es, user, ce.Kind)...)
		}
	}
}

// park takes an app override's entry out of the override and keeps it
// in the parked file (an entry parked for the same item is replaced).
func (p *Parkland) park(id string, st *perms.Stack, path string, e Edit) error {
	ce, ok := perms.Lookup(e.Entry)
	if !ok || ce.Type != perms.List || !parkedKinds[ce.Kind] {
		return fmt.Errorf("%s entries cannot be turned off", e.Entry)
	}
	it, err := itemOf(ce, e.Name)
	if err != nil {
		return err
	}
	user := st.Layers[perms.LayerUserApp].Context
	var now perms.State
	if user != nil {
		now = user.StateOf(it)
	}
	if !now.Present {
		return fmt.Errorf("%s is not in the app's override", it.Name)
	}
	flags, err := perms.FlagsFor(it, now)
	if err != nil {
		return err
	}
	if len(flags) == 0 {
		return fmt.Errorf("%s: no flag writes it", it.Name)
	}
	old := p.parked(id)
	es := append([]parkedEntry(nil), old...)
	rec := parkedEntry{Flags: flags, Parked: time.Now().UTC().Format(time.RFC3339)}
	if i := findParked(es, it); i >= 0 {
		es[i] = rec
	} else {
		es = append(es, rec)
	}
	if err := p.saveParked(id, es); err != nil {
		return err
	}
	if err := p.writePlan(st, path, perms.Change{Item: it, State: below(st).StateOf(it)}); err != nil {
		p.saveParked(id, old)
		return err
	}
	return nil
}

// unpark writes a parked entry back into the override (in place of what
// the override has for the item now) and forgets it.
func (p *Parkland) unpark(id string, st *perms.Stack, path string, e Edit) error {
	es, i, err := p.parkedOf(id, e)
	if err != nil {
		return err
	}
	it, state, _ := es[i].item()
	if err := p.writePlan(st, path, perms.Change{Item: it, State: state}); err != nil {
		return err
	}
	return p.saveParked(id, append(es[:i:i], es[i+1:]...))
}

// forget deletes a parked entry; the override is not touched.
func (p *Parkland) forget(id string, e Edit) error {
	es, i, err := p.parkedOf(id, e)
	if err != nil {
		return err
	}
	return p.saveParked(id, append(es[:i:i], es[i+1:]...))
}

func (p *Parkland) parkedOf(id string, e Edit) ([]parkedEntry, int, error) {
	ce, ok := perms.Lookup(e.Entry)
	if !ok {
		return nil, -1, fmt.Errorf("unknown entry %q", e.Entry)
	}
	it, err := itemOf(ce, e.Name)
	if err != nil {
		return nil, -1, err
	}
	es := p.parked(id)
	i := findParked(es, it)
	if i < 0 {
		return nil, -1, fmt.Errorf("%s is not turned off", it.Name)
	}
	return es, i, nil
}

// writePlan makes one change to the app's user override.
func (p *Parkland) writePlan(st *perms.Stack, path string, ch perms.Change) error {
	plan, err := st.PlanUser(ch)
	if err != nil {
		return explain(err)
	}
	if plan.Empty() {
		return nil
	}
	data, err := st.ApplyUser(plan)
	if err != nil {
		return err
	}
	return p.writeFile(path, data)
}

// StaleParked are the parked entries of an app that is not installed.
type StaleParked struct {
	Path string `json:"path"`
	// Flags are the entries, one `flatpak override` line each.
	Flags []string `json:"flags"`
}

// staleParked lists the parked files of ids no visible installation has.
func (p *Parkland) staleParked(installed map[string]bool) map[string]StaleParked {
	out := map[string]StaleParked{}
	ents, err := os.ReadDir(p.parkedDir())
	if err != nil {
		return out
	}
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !e.Type().IsRegular() || installed[id] {
			continue
		}
		sp := StaleParked{Path: filepath.Join(p.parkedDir(), e.Name())}
		for _, pe := range p.parked(id) {
			sp.Flags = append(sp.Flags, strings.Join(pe.Flags, " "))
		}
		sort.Strings(sp.Flags)
		out[id] = sp
	}
	return out
}

// dropParked forgets an app's parked entries once no installation has
// the app any more (after Parkland uninstalled it).
func (p *Parkland) dropParked(id string) {
	p.mu.Lock()
	all := p.allApps
	p.mu.Unlock()
	for _, a := range all {
		if a.ID == id {
			return
		}
	}
	p.saveParked(id, nil)
}
