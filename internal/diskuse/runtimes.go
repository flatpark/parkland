package diskuse

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/flatpark/parkland/internal/keyfile"
)

// Runtime is one deployed runtime (or extension) of an installation.
type Runtime struct {
	ID, Arch, Branch string
	// Dir is the active deployment, resolved.
	Dir string
	// ExtensionOf is the [ExtensionOf] ref of an extension ("" a runtime).
	ExtensionOf string
	// Metadata is the deployment's metadata (nil when unreadable).
	Metadata *keyfile.File
}

// Ref is id/arch/branch, as an app's runtime= names it.
func (r Runtime) Ref() string { return r.ID + "/" + r.Arch + "/" + r.Branch }

// Runtimes lists <installation>/runtime/<id>/<arch>/<branch>/active.
func Runtimes(installation string) []Runtime {
	base := filepath.Join(installation, "runtime")
	ids, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var out []Runtime
	for _, id := range ids {
		arches, err := os.ReadDir(filepath.Join(base, id.Name()))
		if err != nil {
			continue
		}
		for _, arch := range arches {
			if !arch.IsDir() || arch.Name() == "data" {
				continue
			}
			branches, err := os.ReadDir(filepath.Join(base, id.Name(), arch.Name()))
			if err != nil {
				continue
			}
			for _, br := range branches {
				if !br.IsDir() {
					continue
				}
				active := filepath.Join(base, id.Name(), arch.Name(), br.Name(), "active")
				dir, err := filepath.EvalSymlinks(active)
				if err != nil {
					continue
				}
				if _, err := os.Stat(filepath.Join(dir, "deploy")); err != nil {
					continue
				}
				r := Runtime{ID: id.Name(), Arch: arch.Name(), Branch: br.Name(), Dir: dir}
				if data, err := os.ReadFile(filepath.Join(dir, "metadata")); err == nil {
					if kf, err := keyfile.Parse(data); err == nil {
						r.Metadata = kf
						r.ExtensionOf, _ = kf.String("ExtensionOf", "ref")
						r.ExtensionOf = strings.TrimSpace(r.ExtensionOf)
					}
				}
				out = append(out, r)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		return a.Arch+"/"+a.Branch < b.Arch+"/"+b.Branch
	})
	return out
}
