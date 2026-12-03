package diskuse

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DataDir is one directory in ~/.var/app.
type DataDir struct {
	ID       string    `json:"id"`
	Path     string    `json:"path"`
	Modified time.Time `json:"modified"`
	// Installed: an app of that id is installed in a visible installation.
	Installed bool `json:"installed"`
}

// DataDirs lists ~/.var/app (varApp), marking which ids are installed.
// An entry that is not a directory (a stray file) is not app data and is
// left out. A directory is left behind when no visible installation has
// an app of its id, whatever the branch or architecture.
func DataDirs(varApp string, installed map[string]bool) ([]DataDir, error) {
	ents, err := os.ReadDir(varApp)
	if err != nil {
		return nil, err
	}
	var out []DataDir
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		d := DataDir{ID: e.Name(), Path: filepath.Join(varApp, e.Name()), Installed: installed[e.Name()]}
		if fi, err := e.Info(); err == nil {
			d.Modified = fi.ModTime()
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Leftovers are the data directories of apps that are not installed.
func Leftovers(dirs []DataDir) []DataDir {
	var out []DataDir
	for _, d := range dirs {
		if !d.Installed {
			out = append(out, d)
		}
	}
	return out
}
