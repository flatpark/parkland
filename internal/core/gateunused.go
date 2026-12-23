package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/flatpark/gate/deploy"
	"github.com/flatpark/gate/gateconf"
)

// What gate keeps for an app that is no longer installed
// (DESIGN, gate 开关): its section in config.yaml (apps.<id>),
// its directory below ROOT (apps/<id>: policy, shims) and the host
// agent's status file (status/<id>.json). Nothing removes them when an
// app is uninstalled some other way; the global gate tab lists
// them, and the uninstall dialog offers to delete them with the app.

// GateUnused is what gate keeps for an app no visible
// installation has.
type GateUnused struct {
	ID string `json:"id"`
	// Config: config.yaml has apps.<id>. Dir, Status: the paths that are
	// there ("" not).
	Config bool   `json:"config,omitempty"`
	Dir    string `json:"dir,omitempty"`
	Status string `json:"status,omitempty"`
	// On: the app's user override still switches gate on;
	// deleting takes the switch's entries out of it too.
	On bool `json:"on,omitempty"`
}

// installedIDs are the app ids some visible installation has (any branch).
func (p *Parkland) installedIDs() map[string]bool {
	p.mu.Lock()
	all := p.allApps
	p.mu.Unlock()
	out := map[string]bool{}
	for _, a := range all {
		out[a.ID] = true
	}
	return out
}

// gateKept is what gate keeps for an app (cfg: config.yaml as
// read), whether or not it is installed; ok false: nothing.
func (p *Parkland) gateKept(cfg gateconf.Config, id string) (GateUnused, bool) {
	d := p.gateDeploy()
	u := GateUnused{ID: id}
	_, u.Config = cfg.Apps[id]
	if fi, err := os.Stat(d.AppDir(id)); err == nil && fi.IsDir() {
		u.Dir = d.AppDir(id)
	}
	if s := d.Paths().StatusFile(id); s != "" {
		if _, err := os.Stat(s); err == nil {
			u.Status = s
		}
	}
	u.On = p.gateOn(id)
	return u, u.Config || u.Dir != "" || u.Status != "" || u.On
}

// gateUnused lists what gate keeps for apps no visible
// installation has.
func (p *Parkland) gateUnused(cfg gateconf.Config) []GateUnused {
	d := p.gateDeploy()
	ids := map[string]bool{}
	for id := range cfg.Apps {
		ids[id] = true
	}
	if es, err := os.ReadDir(filepath.Join(d.Root, "apps")); err == nil {
		for _, e := range es {
			if e.IsDir() && gateconf.ValidAppID(e.Name()) {
				ids[e.Name()] = true
			}
		}
	}
	if es, err := os.ReadDir(filepath.Join(d.Paths().State, gateconf.StatusDir)); err == nil {
		for _, e := range es {
			if id, ok := strings.CutSuffix(e.Name(), ".json"); ok && e.Type().IsRegular() && gateconf.ValidAppID(id) {
				ids[id] = true
			}
		}
	}
	if apps, err := d.Enabled(); err == nil {
		for _, a := range apps {
			ids[a.App] = true
		}
	}
	installed := p.installedIDs()
	var out []GateUnused
	for id := range ids {
		if installed[id] || id == SelfID {
			continue
		}
		if u, ok := p.gateKept(cfg, id); ok {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b GateUnused) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// removeGateKept deletes what gate keeps for apps: the
// switch's entries in their overrides, their sections of config.yaml (in
// one edit; stamp, when not "", is the page's GatePanel.Stamp), their
// directories and status files. It returns what it removed, by app.
func (p *Parkland) removeGateKept(ids []string, stamp string) ([]string, error) {
	d := p.gateDeploy()
	s := p.loadGate()
	var ops []gateconf.Op
	for _, id := range ids {
		if _, ok := s.cfg.Apps[id]; ok {
			ops = append(ops, gateconf.DeleteApp(id))
		}
	}
	if len(ops) > 0 {
		// Checked before anything is removed.
		if _, err := p.editConfig("", GateEdit{Stamp: stamp}, true, ops...); err != nil {
			return nil, err
		}
	}
	var removed []string
	var errs []error
	for _, id := range ids {
		if p.gateOn(id) {
			if _, err := p.writeSwitch(id, nil, nil, true, func(d *deploy.Deploy) error { return d.RemoveOverride(id, p.metadataOf(id)) }); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", id, err))
				continue
			}
			removed = append(removed, p.paths.UserAppOverridePath(id))
		}
		if fi, err := os.Stat(d.AppDir(id)); err == nil && fi.IsDir() {
			if err := d.RemoveAppDir(id); err != nil {
				errs = append(errs, err)
			} else {
				removed = append(removed, d.AppDir(id))
			}
		}
		if st := d.Paths().StatusFile(id); st != "" {
			if err := os.Remove(st); err == nil {
				removed = append(removed, st)
			} else if !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	if len(ops) > 0 {
		if _, err := p.editConfig("", GateEdit{Stamp: stamp}, false, ops...); err != nil {
			errs = append(errs, err)
		} else {
			for _, op := range ops {
				removed = append(removed, d.Paths().Config+": apps."+op.App)
			}
		}
	}
	return removed, errors.Join(errs...)
}

// deleteGateUnused deletes what the global tab lists as unused, for the
// app id name ("*": all listed); an app that is installed is refused.
func (p *Parkland) deleteGateUnused(name, stamp string) (*GateEffect, error) {
	s := p.loadGate()
	if s.err != nil {
		return nil, s.err
	}
	var ids []string
	for _, u := range p.gateUnused(s.cfg) {
		if name == "*" || u.ID == name {
			ids = append(ids, u.ID)
		}
	}
	if len(ids) == 0 {
		if name == "*" {
			return &GateEffect{Global: true}, nil
		}
		return nil, fmt.Errorf("%s: %w", name, ErrNotListed)
	}
	removed, err := p.removeGateKept(ids, stamp)
	return &GateEffect{Global: true, Deleted: len(ids), Removed: removed}, err
}
