package core

import (
	"errors"
	"fmt"

	"github.com/flatpark/parkland/internal/perms"
)

// Batch edits from the advanced filter: permissions denied, allowed or put
// back to the manifest's in the own user override of each chosen app, the
// same entries an app's page would write. Every file is written or none,
// and the last batch (or global edit) can be undone. A deny takes the
// app's own entry away; access through a wider entry (home for
// ~/Downloads) stays, and the preview says so.

// BatchChange is one permission (PermTerm.ID) and what to do with it:
// deny, allow, reset (drop the app override's entry, back to what the
// manifest and the other layers give).
type BatchChange struct {
	Term string `json:"term"`
	Op   string `json:"op"`
}

// Batch is a batch edit: the app rows and the changes for each of them.
type Batch struct {
	Apps    []string      `json:"apps"`
	Changes []BatchChange `json:"changes"`
	// Revisions are BatchApp.Revision of the preview (ApplyBatch refuses
	// to write an override that changed since).
	Revisions map[string]string `json:"revisions,omitempty"`
}

// BatchSkip is a change left out for an app. Reason: self (Parkland
// needs it to run), conditional (an if: permission), union (flatpak
// cannot take a lower layer's entry away: persistent, USB), unsupported
// (nothing to allow without a value: environment variables, persistent,
// USB), override-error (the app's override cannot be read), error.
type BatchSkip struct {
	Term   string `json:"term"`
	Reason string `json:"reason"`
	Error  string `json:"error,omitempty"`
}

// BatchStill is a denied permission the app still reaches through a wider
// entry.
type BatchStill struct {
	Term  string `json:"term"`
	Via   string `json:"via"`
	Value string `json:"value,omitempty"`
}

// BatchApp is what a batch does to one app.
type BatchApp struct {
	Key      string `json:"key"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision string `json:"revision"`
	// Changes are the effective changes (none: the app is left as it is),
	// Hints their consequence codes (see AppImpact).
	Changes []ImpactChange `json:"changes"`
	Hints   []string       `json:"hints,omitempty"`
	Still   []BatchStill   `json:"still,omitempty"`
	Skipped []BatchSkip    `json:"skipped,omitempty"`
}

// BatchPreview is what a batch would do; nothing is written.
type BatchPreview struct {
	Apps []BatchApp `json:"apps"`
	// Changed is the number of apps whose override would be written.
	Changed int `json:"changed"`
	// Global are the denied permissions that only the chosen apps have in
	// their own entries: a deny in the global settings would take them
	// away just the same, and from apps installed later too.
	Global []string `json:"global,omitempty"`
}

var batchOps = map[string]bool{"deny": true, "allow": true, "reset": true}

// batchTerm is a change's permission: its catalogue entry and item.
type batchTerm struct {
	ce perms.Entry
	it perms.Item
}

// batchChange is the wanted state of one item for op, or a skip reason.
func batchChange(st *perms.Stack, ce perms.Entry, it perms.Item, op string) (perms.Change, string, error) {
	edit := Edit{Entry: ce.ID, Name: it.Name}
	cur := st.Effective().StateOf(it)
	switch op {
	case "reset":
		edit.Op = "revert"
	case "deny":
		switch {
		case ce.Type == perms.Toggle:
			edit.Op, edit.On = "toggle", false
		case it.Kind == perms.KindPersistent || it.Kind == perms.KindUSBEnumerable || it.Kind == perms.KindUSBHidden:
			if perms.Granted(it.Kind, cur) {
				return perms.Change{}, "union", nil
			}
			return perms.Change{Item: it, State: cur}, "", nil
		default:
			if !perms.Granted(it.Kind, cur) {
				return perms.Change{Item: it, State: cur}, "", nil
			}
			edit.Op = "revoke"
		}
	case "allow":
		switch {
		case ce.Type == perms.Toggle:
			edit.Op, edit.On = "toggle", true
		case perms.Granted(it.Kind, cur):
			return perms.Change{Item: it, State: cur}, "", nil
		case it.Kind == perms.KindFilesystem:
			edit.Op, edit.Value = "set", "rw"
		case it.Kind == perms.KindSessionBus || it.Kind == perms.KindSystemBus:
			edit.Op, edit.Value = "set", "talk"
		default:
			return perms.Change{}, "unsupported", nil
		}
	default:
		return perms.Change{}, "", fmt.Errorf("unknown batch op %q", op)
	}
	ch, err := change(st, edit)
	return ch, "", err
}

func skipReason(err error) BatchSkip {
	switch {
	case errors.Is(err, perms.ErrConditional):
		return BatchSkip{Reason: "conditional"}
	case errors.Is(err, perms.ErrUnreachable):
		return BatchSkip{Reason: "union"}
	}
	return BatchSkip{Reason: "error", Error: err.Error()}
}

// planBatch works the batch out over the chosen apps: the preview, and
// the files to write.
func (p *Parkland) planBatch(b Batch) (*BatchPreview, []fileWrite, error) {
	if len(b.Changes) == 0 {
		return nil, nil, errors.New("no changes")
	}
	terms := make([]batchTerm, len(b.Changes))
	denied := map[string]perms.Item{}
	for i, c := range b.Changes {
		if !batchOps[c.Op] {
			return nil, nil, fmt.Errorf("unknown batch op %q", c.Op)
		}
		ce, it, err := termItem(c.Term)
		if err != nil {
			return nil, nil, err
		}
		terms[i] = batchTerm{ce, it}
		if c.Op == "deny" {
			denied[c.Term] = it
		}
	}
	resolve := resolver(p.host())
	pv := &BatchPreview{Apps: []BatchApp{}}
	var writes []fileWrite
	chosen := map[string]bool{}
	for _, key := range b.Apps {
		if chosen[key] {
			continue
		}
		chosen[key] = true
		a, err := p.find(key)
		if err != nil {
			return nil, nil, err
		}
		path := p.paths.UserAppOverridePath(a.ID)
		ba := BatchApp{Key: rowKey(a), ID: a.ID, Name: a.Name, Revision: fingerprint(path), Changes: []ImpactChange{}}
		st := p.stack(a)
		if len(st.Errors()) > 0 {
			for _, c := range b.Changes {
				ba.Skipped = append(ba.Skipped, BatchSkip{Term: c.Term, Reason: "override-error"})
			}
			pv.Apps = append(pv.Apps, ba)
			continue
		}
		manifest := st.Layers[perms.LayerManifest].Context
		var changes []perms.Change
		for i, c := range b.Changes {
			t := terms[i]
			if a.ID == SelfID && c.Op == "deny" && manifest != nil && perms.Granted(t.it.Kind, manifest.StateOf(t.it)) {
				ba.Skipped = append(ba.Skipped, BatchSkip{Term: c.Term, Reason: "self"})
				continue
			}
			ch, reason, err := batchChange(st, t.ce, t.it, c.Op)
			if err == nil && reason == "" {
				_, err = st.PlanUser(ch)
			}
			switch {
			case err != nil:
				s := skipReason(err)
				s.Term = c.Term
				ba.Skipped = append(ba.Skipped, s)
			case reason != "":
				ba.Skipped = append(ba.Skipped, BatchSkip{Term: c.Term, Reason: reason})
			default:
				changes = append(changes, ch)
			}
		}
		after := st
		if len(changes) > 0 {
			plan, err := st.PlanUser(changes...)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", a.ID, explain(err))
			}
			if !plan.Empty() {
				data, err := st.ApplyUser(plan)
				if err != nil {
					return nil, nil, fmt.Errorf("%s: %w", a.ID, err)
				}
				next := data
				if perms.Blank(data) {
					next = nil
				}
				if after, err = st.Replace(perms.LayerUserApp, next); err != nil {
					return nil, nil, fmt.Errorf("%s: %w", a.ID, err)
				}
				before, eff := st.Effective(), after.Effective()
				if diff := perms.Compare(before, eff); !diff.Empty() {
					ba.Changes = impactChanges(diff.Changes)
					ba.Hints = consequences(before, eff, a.HasExtension(SpawnExtension))
					writes = append(writes, fileWrite{path: path, data: data, remove: next == nil})
					pv.Changed++
				}
			}
		}
		ap := stackPerms(ba.Key, after, resolve)
		for i, c := range b.Changes {
			if c.Op != "deny" {
				continue
			}
			if h, ok := ap.hit(terms[i].it, resolve); ok && h.Granted && h.Via != "" {
				ba.Still = append(ba.Still, BatchStill{Term: c.Term, Via: h.Via, Value: h.Value})
			}
		}
		pv.Apps = append(pv.Apps, ba)
	}
	pv.Global = p.batchGlobal(b, chosen, denied)
	return pv, writes, nil
}

// batchGlobal are the denied terms whose own entries only chosen apps
// have.
func (p *Parkland) batchGlobal(b Batch, chosen map[string]bool, denied map[string]perms.Item) []string {
	if len(denied) == 0 {
		return nil
	}
	others := map[string]bool{}
	mine := map[string]bool{}
	for _, a := range p.appsSnapshot() {
		eff := p.stack(a).Effective()
		for term, it := range denied {
			if !perms.Granted(it.Kind, eff.StateOf(it)) {
				continue
			}
			if chosen[rowKey(a)] {
				mine[term] = true
			} else {
				others[term] = true
			}
		}
	}
	var out []string
	for _, c := range b.Changes {
		if c.Op == "deny" && mine[c.Term] && !others[c.Term] {
			out = append(out, c.Term)
		}
	}
	return out
}

// PreviewBatch says what a batch would do to each chosen app.
func (p *Parkland) PreviewBatch(b Batch) (*BatchPreview, error) {
	pv, _, err := p.planBatch(b)
	return pv, err
}

// ApplyBatch writes a batch: every changed app's override, all or none;
// UndoBatch takes it back. An override that changed since the preview
// (Batch.Revisions) stops it with ErrConflict before anything is written.
func (p *Parkland) ApplyBatch(b Batch) (*BatchPreview, error) {
	pv, writes, err := p.planBatch(b)
	if err != nil {
		return nil, err
	}
	for _, a := range pv.Apps {
		if rev, ok := b.Revisions[a.Key]; ok && rev != a.Revision {
			return nil, fmt.Errorf("%s: %w", a.ID, ErrConflict)
		}
	}
	if len(writes) == 0 {
		return pv, nil
	}
	if err := p.commit(writes, true); err != nil {
		return nil, err
	}
	return pv, nil
}

// UndoBatch puts back the files of the last batch or global edit.
func (p *Parkland) UndoBatch() error { return p.undoLast() }
