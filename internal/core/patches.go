package core

import (
	"fmt"
	"sort"

	"github.com/flatpark/rpak/patches"

	"github.com/flatpark/parkland/internal/installs"
)

// rpak patches (DESIGN.md, rpak 补丁): `rpak patch` changes installed
// apps of the user installation (a newer runtime, other extra-data
// files) and records it in <installation>/rpak/patches.json, which
// Parkland reads (read-only, rpak's package patches) to mark the apps.
// What a record says and what is deployed can differ: an app patched in
// place is updated with the original flatpak, which deploys upstream's
// metadata again; Parkland then warns (rpak-patch-lost), since the next
// `rpak update` patches it again.

// PatchInfo is what rpak changed about an app.
type PatchInfo struct {
	// Kinds are the kinds of patch: force-runtime, extra-data, and kinds a
	// newer rpak knows.
	Kinds []string `json:"kinds"`
	// Remote is the upstream remote the app comes from (its origin is
	// rpak-local when rpak reexported it).
	Remote string `json:"remote,omitempty"`
	// Force-runtime: the runtime upstream built the app for, the one rpak
	// made it run on, and how (patch, reexport).
	Original string `json:"original_runtime,omitempty"`
	Runtime  string `json:"runtime,omitempty"`
	Method   string `json:"method,omitempty"`
	// Sources are the replaced extra-data files.
	Sources []PatchSource `json:"sources,omitempty"`
	// Lost: the deployed app is not as the record says (updated or
	// reinstalled without rpak); `rpak update` patches it again.
	Lost bool `json:"lost,omitempty"`
}

// PatchSource is a replaced extra-data file: the URL it is downloaded
// from now, and upstream's.
type PatchSource struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Base string `json:"base,omitempty"`
}

// loadPatches reads the patches of every installation, by installation
// path and ref; a file that cannot be read is a problem.
func loadPatches(insts []installs.Installation) (map[string]map[string]patches.App, []string) {
	out := map[string]map[string]patches.App{}
	var probs []string
	for _, in := range insts {
		apps, err := patches.Load(in.Path)
		if err != nil {
			probs = append(probs, fmt.Sprintf("rpak: %v", err))
			continue
		}
		for _, a := range apps {
			if out[in.Path] == nil {
				out[in.Path] = map[string]patches.App{}
			}
			out[in.Path][a.Ref] = a
		}
	}
	return out, probs
}

// patchInfo is what the record pa says about the deployed app a.
func patchInfo(a *installs.App, pa patches.App) *PatchInfo {
	pi := &PatchInfo{Remote: pa.Remote()}
	reexported := false
	if r := pa.ForceRuntime; r != nil {
		pi.Kinds = append(pi.Kinds, patches.KindForceRuntime)
		pi.Original, pi.Runtime, pi.Method = r.Original, r.Runtime, r.Method
		reexported = r.Method == patches.MethodReexport
		if r.Runtime != "" && a.Runtime != r.Runtime {
			pi.Lost = true
		}
	}
	if x := pa.ExtraData; x != nil {
		pi.Kinds = append(pi.Kinds, patches.KindExtraData)
		reexported = true
		for _, s := range x.Sources {
			pi.Sources = append(pi.Sources, PatchSource{Name: s.Name, URL: s.URL, Base: s.Base.URL})
		}
		sort.Slice(pi.Sources, func(i, j int) bool { return pi.Sources[i].Name < pi.Sources[j].Name })
	}
	if reexported && a.Origin != patches.LocalRemote {
		pi.Lost = true
	}
	pi.Kinds = append(pi.Kinds, pa.Other...)
	return pi
}

// patchOf is the rpak patch of app a, nil when it has none.
func (p *Parkland) patchOf(a *installs.App) *PatchInfo {
	p.mu.Lock()
	pa, ok := p.patches[a.Installation.Path][a.Ref()]
	p.mu.Unlock()
	if !ok {
		return nil
	}
	return patchInfo(a, pa)
}
