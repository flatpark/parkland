package core

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"time"
)

// Dump is what `--dump` prints: the data the window would show, for
// checking paths and permissions inside the Flatpak sandbox.
type Dump struct {
	InSandbox      bool               `json:"in_sandbox"`
	FlatpakVersion string             `json:"flatpak_version"`
	UserDir        string             `json:"user_dir"`
	SystemDir      string             `json:"system_dir"`
	SpawnRoot      string             `json:"spawn_root"`
	SpawnConfig    string             `json:"spawn_config"`
	SpawnCarried   string             `json:"spawn_carried,omitempty"`
	Installations  []DumpInstallation `json:"installations"`
	Apps           []AppRow           `json:"apps,omitempty"`
	// PermIndex is the list's permission filter data (with the list).
	PermIndex   *PermIndex `json:"perm_index,omitempty"`
	Problems    []string   `json:"problems,omitempty"`
	PortalError string     `json:"portal_error,omitempty"`
	// App is the page of --app <id>; Global with --app global.
	App *Detail `json:"app,omitempty"`
	// Disk is the page's Disk tab (an AppDisk, or GlobalDisk for the
	// global page), measured before printing; DiskError when it could not
	// be finished.
	Disk      any    `json:"disk,omitempty"`
	DiskError string `json:"disk_error,omitempty"`
}

// DumpOptions say what else --dump collects.
type DumpOptions struct {
	// Disk measures the page's Disk tab and waits for it (with --app).
	Disk    bool
	Timeout time.Duration // for Disk; 0 means 30 minutes
}

// DumpInstallation is one installation looked in.
type DumpInstallation struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Readable bool   `json:"readable"`
}

// MakeDump collects the dump; app is "" (the list) or an app id, row key
// or GlobalKey (that page).
func (p *Parkland) MakeDump(app string) (*Dump, error) { return p.MakeDumpWith(app, DumpOptions{}) }

// MakeDumpWith is MakeDump with options.
func (p *Parkland) MakeDumpWith(app string, o DumpOptions) (*Dump, error) {
	d := &Dump{InSandbox: p.env.InSandbox, FlatpakVersion: p.version, UserDir: p.paths.UserDir,
		SystemDir: p.paths.SystemDir, SpawnRoot: p.spawnDeploy().Root, SpawnConfig: p.spawnPaths().Config, SpawnCarried: p.Carried(),
		Problems: p.Problems()}
	if p.portalErr != nil {
		d.PortalError = p.portalErr.Error()
	}
	for _, in := range p.Installations() {
		_, err := os.ReadDir(in.Path + "/app")
		d.Installations = append(d.Installations, DumpInstallation{Name: in.Name(), Path: in.Path, Readable: err == nil})
	}
	if app == "" {
		d.Apps = p.List()
		d.PermIndex = p.PermissionIndex()
		return d, nil
	}
	det, err := p.Detail(app)
	if err != nil {
		return nil, err
	}
	d.App = det
	if o.Disk {
		if o.Timeout == 0 {
			o.Timeout = 30 * time.Minute
		}
		ctx, cancel := context.WithTimeout(context.Background(), o.Timeout)
		defer cancel()
		d.Disk, err = p.DiskNow(ctx, det.Key)
		if err != nil {
			d.DiskError = err.Error()
		}
	}
	return d, nil
}

// Write prints the dump as indented JSON.
func (d *Dump) Write(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(d)
}
