package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/flatpark/flatpark-spawn/deploy"
	"github.com/flatpark/flatpark-spawn/spawnconf"
)

// What flatpark-spawn keeps for an app that is no longer installed
// (DESIGN, flatpark-spawn 开关): its section in config.yaml (apps.<id>),
// its directory below ROOT (apps/<id>: policy, shims) and the host
// agent's status file (status/<id>.json). Nothing removes them when an
// app is uninstalled some other way; the global flatpark-spawn tab lists
// them, and the uninstall dialog offers to delete them with the app.

// SpawnUnused is what flatpark-spawn keeps for an app no visible
// installation has.
type SpawnUnused struct {
	ID string `json:"id"`
	// Config: config.yaml has apps.<id>. Dir, Status: the paths that are
	// there ("" not).
	Config bool   `json:"config,omitempty"`
	Dir    string `json:"dir,omitempty"`
	Status string `json:"status,omitempty"`
	// On: the app's user override still switches flatpark-spawn on;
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

// spawnKept is what flatpark-spawn keeps for an app (cfg: config.yaml as
// read), whether or not it is installed; ok false: nothing.
func (p *Parkland) spawnKept(cfg spawnconf.Config, id string) (SpawnUnused, bool) {
	d := p.spawnDeploy()
	u := SpawnUnused{ID: id}
	_, u.Config = cfg.Apps[id]
	if fi, err := os.Stat(d.AppDir(id)); err == nil && fi.IsDir() {
		u.Dir = d.AppDir(id)
	}
	if s := d.Paths().StatusFile(id); s != "" {
		if _, err := os.Stat(s); err == nil {
			u.Status = s
		}
	}
	u.On = p.spawnOn(id)
	return u, u.Config || u.Dir != "" || u.Status != "" || u.On
}

// spawnUnused lists what flatpark-spawn keeps for apps no visible
// installation has.
func (p *Parkland) spawnUnused(cfg spawnconf.Config) []SpawnUnused {
	d := p.spawnDeploy()
	ids := map[string]bool{}
	for id := range cfg.Apps {
		ids[id] = true
	}
	if es, err := os.ReadDir(filepath.Join(d.Root, "apps")); err == nil {
		for _, e := range es {
			if e.IsDir() && spawnconf.ValidAppID(e.Name()) {
				ids[e.Name()] = true
			}
		}
	}
	if es, err := os.ReadDir(filepath.Join(d.Paths().State, spawnconf.StatusDir)); err == nil {
		for _, e := range es {
			if id, ok := strings.CutSuffix(e.Name(), ".json"); ok && e.Type().IsRegular() && spawnconf.ValidAppID(id) {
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
	var out []SpawnUnused
	for id := range ids {
		if installed[id] || id == SelfID {
			continue
		}
		if u, ok := p.spawnKept(cfg, id); ok {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b SpawnUnused) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// removeSpawnKept deletes what flatpark-spawn keeps for apps: the
// switch's entries in their overrides, their sections of config.yaml (in
// one edit; stamp, when not "", is the page's SpawnPanel.Stamp), their
// directories and status files. It returns what it removed, by app.
func (p *Parkland) removeSpawnKept(ids []string, stamp string) ([]string, error) {
	d := p.spawnDeploy()
	s := p.loadSpawn()
	var ops []spawnconf.Op
	for _, id := range ids {
		if _, ok := s.cfg.Apps[id]; ok {
			ops = append(ops, spawnconf.DeleteApp(id))
		}
	}
	if len(ops) > 0 {
		// Checked before anything is removed.
		if _, err := p.editConfig("", SpawnEdit{Stamp: stamp}, true, ops...); err != nil {
			return nil, err
		}
	}
	var removed []string
	var errs []error
	for _, id := range ids {
		if p.spawnOn(id) {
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
		if _, err := p.editConfig("", SpawnEdit{Stamp: stamp}, false, ops...); err != nil {
			errs = append(errs, err)
		} else {
			for _, op := range ops {
				removed = append(removed, d.Paths().Config+": apps."+op.App)
			}
		}
	}
	return removed, errors.Join(errs...)
}

// deleteSpawnUnused deletes what the global tab lists as unused, for the
// app id name ("*": all listed); an app that is installed is refused.
func (p *Parkland) deleteSpawnUnused(name, stamp string) (*SpawnEffect, error) {
	s := p.loadSpawn()
	if s.err != nil {
		return nil, s.err
	}
	var ids []string
	for _, u := range p.spawnUnused(s.cfg) {
		if name == "*" || u.ID == name {
			ids = append(ids, u.ID)
		}
	}
	if len(ids) == 0 {
		if name == "*" {
			return &SpawnEffect{Global: true}, nil
		}
		return nil, fmt.Errorf("%s: %w", name, ErrNotListed)
	}
	removed, err := p.removeSpawnKept(ids, stamp)
	return &SpawnEffect{Global: true, Deleted: len(ids), Removed: removed}, err
}
