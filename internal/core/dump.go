package core

import (
	"encoding/json"
	"io"
	"os"
)

// Dump is what `--dump` prints: the data the window would show, for
// checking paths and permissions inside the Flatpak sandbox.
type Dump struct {
	InSandbox      bool               `json:"in_sandbox"`
	FlatpakVersion string             `json:"flatpak_version"`
	UserDir        string             `json:"user_dir"`
	SystemDir      string             `json:"system_dir"`
	SpawnConfig    string             `json:"spawn_config"`
	SpawnState     string             `json:"spawn_state"`
	Installations  []DumpInstallation `json:"installations"`
	Apps           []AppRow           `json:"apps,omitempty"`
	Problems       []string           `json:"problems,omitempty"`
	PortalError    string             `json:"portal_error,omitempty"`
	// App is the page of --app <id>; Global with --app global.
	App *Detail `json:"app,omitempty"`
}

// DumpInstallation is one installation looked in.
type DumpInstallation struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Readable bool   `json:"readable"`
}

// MakeDump collects the dump; app is "" (the list) or an app id, row key
// or GlobalKey (that page).
func (m *Manager) MakeDump(app string) (*Dump, error) {
	d := &Dump{InSandbox: m.env.InSandbox, FlatpakVersion: m.version, UserDir: m.paths.UserDir,
		SystemDir: m.paths.SystemDir, SpawnConfig: m.spawn.Config, SpawnState: m.spawn.State,
		Problems: m.Problems()}
	if m.portalErr != nil {
		d.PortalError = m.portalErr.Error()
	}
	for _, in := range m.Installations() {
		_, err := os.ReadDir(in.Path + "/app")
		d.Installations = append(d.Installations, DumpInstallation{Name: in.Name(), Path: in.Path, Readable: err == nil})
	}
	if app == "" {
		d.Apps = m.List()
		return d, nil
	}
	det, err := m.Detail(app)
	if err != nil {
		return nil, err
	}
	d.App = det
	return d, nil
}

// Write prints the dump as indented JSON.
func (d *Dump) Write(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(d)
}
