package core

import (
	"errors"
	"os"
	"time"

	"github.com/flatpark/parkland/internal/appinfo"
	"github.com/flatpark/parkland/internal/installs"
)

// About is the About tab: what the app's metainfo says, how it is
// installed, and what the remote's catalogue has that is newer.
type About struct {
	// Metainfo is the file read ("" none); MetainfoError why it could not
	// be read (a missing file is not an error).
	Metainfo      string `json:"metainfo,omitempty"`
	MetainfoError string `json:"metainfo_error,omitempty"`

	Name           appinfo.Text      `json:"name"`
	Summary        appinfo.Text      `json:"summary"`
	Description    appinfo.Desc      `json:"description"`
	Developer      string            `json:"developer,omitempty"`
	ProjectLicense string            `json:"project_license,omitempty"`
	Categories     []string          `json:"categories,omitempty"`
	URLs           []appinfo.URL     `json:"urls,omitempty"`
	Releases       []appinfo.Release `json:"releases,omitempty"`
	// Version is the installed version (the metainfo's newest release).
	Version string `json:"version,omitempty"`

	// Newer are the remote catalogue's releases newer than Version, newest
	// first (not installed). Catalog is the catalogue read ("" none:
	// a local install, or the remote has no catalogue here).
	Newer        []appinfo.Release `json:"newer,omitempty"`
	Catalog      string            `json:"catalog,omitempty"`
	CatalogError string            `json:"catalog_error,omitempty"`

	Ref          string `json:"ref"`
	Commit       string `json:"commit,omitempty"` // short
	Origin       string `json:"origin,omitempty"`
	Installation string `json:"installation"`
	// Installed is when the deployment was made (its directory's mtime),
	// RFC 3339.
	Installed  string `json:"installed,omitempty"`
	Runtime    string `json:"runtime,omitempty"`
	RunCommand string `json:"run_command"`
}

func (p *Parkland) metainfo(a *installs.App) (*appinfo.Info, error) {
	return appinfo.Load(a.DeployDir, a.ID)
}

func (p *Parkland) about(a *installs.App) *About {
	ab := &About{Ref: a.Ref(), Origin: a.Origin, Installation: a.Installation.Name(), Runtime: a.Runtime,
		RunCommand: "flatpak run " + a.ID}
	if a.Branch != "stable" && a.Branch != "master" {
		ab.RunCommand = "flatpak run --branch=" + a.Branch + " " + a.ID
	}
	if len(a.Commit) >= 12 {
		ab.Commit = a.Commit[:12]
	} else {
		ab.Commit = a.Commit
	}
	if fi, err := os.Stat(a.DeployDir); err == nil {
		ab.Installed = fi.ModTime().UTC().Format(time.RFC3339)
	}
	info, err := p.metainfo(a)
	switch {
	case errors.Is(err, appinfo.ErrNoMetainfo):
	case err != nil:
		ab.MetainfoError = err.Error()
	default:
		ab.Metainfo = info.Path
		ab.Name, ab.Summary, ab.Description = info.Name, info.Summary, info.Description
		ab.Developer, ab.ProjectLicense, ab.Categories, ab.URLs = info.Developer, info.ProjectLicense, info.Categories, info.URLs
		ab.Releases = info.Releases
		ab.Version = info.Version()
	}
	if p := appinfo.CatalogPath(a.Installation.Path, a.Origin, a.Arch); p != "" {
		ab.Catalog = p
		if cat, err := appinfo.OpenCatalog(p); err != nil {
			ab.CatalogError = err.Error()
		} else {
			ab.Newer = appinfo.Newer(cat.Releases(a.ID, a.Branch), ab.Version)
		}
	}
	return ab
}
