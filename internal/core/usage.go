package core

import (
	"os"
	"sort"
	"strings"

	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/keyfile"
)

// Which runtimes are in use, the way `flatpak uninstall --unused` decides
// it (flatpak 1.18: flatpak_dir_list_unused_refs and find_used_refs in
// common/flatpak-dir.c). For each installation:
//
//   - the roots are all its apps (every deployed branch) and its pinned
//     runtimes (flatpak-pin(1));
//   - from each ref reached, flatpak follows: an app's runtime=; the sdk=
//     of an app or a runtime (so a used org.gnome.Platform keeps
//     org.gnome.Sdk, whose sdk= it names); for an extension with extra
//     data (not NoRuntime), the runtime its [ExtensionOf] names; and the
//     [Extension …] points of its metadata that are deployed in this
//     installation (versions=, else version=, else the ref's branch;
//     with subdirectories=true any id below it), unless
//     autoprune-unless= says the extension is not wanted here;
//   - a system installation also takes the user installation's apps and
//     runtimes as roots (a user app may run on a system runtime), finding
//     a ref in the user installation before its own.
//
// A runtime of the installation that is not reached is unused.
// Extensions are runtimes like any other: one no metadata points at is
// unused too.

// Need is why something is in use: what reaches it, and how.
type Need struct {
	// Ref is the full ref that needs it ("app/…", "runtime/…"); "" for a
	// pin.
	Ref string `json:"ref,omitempty"`
	// Via: runtime (an app runs on it), sdk, extension, extra-data, pin.
	Via          string `json:"via"`
	Installation string `json:"installation,omitempty"`
}

// usageInst is one installation as the analysis sees it.
type usageInst struct {
	inst installs.Installation
	// refs: every deployed app and runtime, full ref → metadata (nil when
	// unreadable).
	refs     map[string]*keyfile.File
	apps     []string
	runtimes []string
	// pins: nil when they could not be read.
	pins *installs.Pins
}

func newUsageInst(in installs.Installation, pins *installs.Pins) *usageInst {
	return &usageInst{inst: in, refs: map[string]*keyfile.File{}, pins: pins}
}

func (u *usageInst) addApp(ref string, md *keyfile.File) {
	if _, ok := u.refs[ref]; !ok {
		u.apps = append(u.apps, ref)
	}
	u.refs[ref] = md
}

func (u *usageInst) addRuntime(ref string, md *keyfile.File) {
	if _, ok := u.refs[ref]; !ok {
		u.runtimes = append(u.runtimes, ref)
	}
	u.refs[ref] = md
}

// usageResult is what reaches each runtime of one installation; a runtime
// missing from it is unused.
type usageResult map[string][]Need

// usageOf analyses every installation; user is the user installation
// (nil when there is none).
func usageOf(insts []*usageInst, user *usageInst, rs reasons) map[*usageInst]usageResult {
	out := map[*usageInst]usageResult{}
	for _, d := range insts {
		res := usageResult{}
		findUsed(d, nil, rs, res)
		if !d.inst.IsUser() && user != nil {
			findUsed(d, user, rs, res)
		}
		out[d] = res
	}
	return out
}

// findUsed is find_used_refs: it adds to res what the roots reach in d.
func findUsed(d, shadow *usageInst, rs reasons, res usageResult) {
	analyzed := map[string]bool{}
	var queue []string
	// needs are kept for every ref reached (also those queued twice), so
	// the page can say everything that holds a runtime.
	needs := map[string][]Need{}
	add := func(ref string, n Need) {
		if n.Via != "" {
			needs[ref] = appendNeed(needs[ref], n)
		}
		if !analyzed[ref] {
			analyzed[ref] = true
			queue = append(queue, ref)
		}
	}
	root := d
	if shadow != nil {
		root = shadow
	}
	for _, a := range root.apps {
		add(a, Need{})
	}
	for _, r := range root.runtimes {
		if shadow != nil {
			add(r, Need{})
		} else if d.pins != nil && len(d.pins.Match(r)) > 0 {
			add(r, Need{Via: "pin"})
		}
	}
	inD := map[string]bool{}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		var md *keyfile.File
		from := d
		if shadow != nil {
			if m, ok := shadow.refs[ref]; ok {
				md, from = m, shadow
			}
		}
		if from == d {
			m, ok := d.refs[ref]
			if !ok {
				continue // something needs a ref that is not here (an sdk, often)
			}
			md = m
			inD[ref] = true
		}
		if md == nil {
			// Unreadable metadata: flatpak would skip the ref and could
			// call it unused; Parkland keeps it (in use, nothing followed).
			continue
		}
		need := func(via string) Need { return Need{Ref: ref, Via: via, Installation: from.inst.Name()} }
		isApp := strings.HasPrefix(ref, "app/")
		group := "Runtime"
		if isApp {
			group = "Application"
			if rt, err := md.String("Application", "runtime"); err == nil {
				if r := runtimeRef(rt); r != "" && r != ref {
					add(r, need("runtime"))
				}
			}
		}
		if sdk, err := md.String(group, "sdk"); err == nil {
			if r := runtimeRef(sdk); r != "" && r != ref {
				add(r, need("sdk"))
			}
		}
		if !isApp && md.HasGroup("Extra Data") && !keyBool(md, "Extra Data", "NoRuntime") {
			if er, err := md.String("ExtensionOf", "runtime"); err == nil && validRef(er) {
				add(er, need("extra-data"))
			}
		}
		for _, rel := range related(d, ref, md, rs) {
			add(rel, need("extension"))
		}
	}
	for ref := range inD {
		if strings.HasPrefix(ref, "runtime/") {
			res[ref] = mergeNeeds(res[ref], needs[ref])
		}
	}
}

// related is flatpak_dir_find_local_related_for_metadata without a
// remote, minus what is auto-pruned: the extensions of md's [Extension …]
// points deployed in d.
func related(d *usageInst, ref string, md *keyfile.File, rs reasons) []string {
	parts := strings.Split(ref, "/")
	if len(parts) != 4 {
		return nil
	}
	arch, refBranch := parts[2], parts[3]
	var out []string
	for _, g := range md.Groups() {
		tagged, ok := strings.CutPrefix(g, "Extension ")
		if !ok || tagged == "" {
			continue
		}
		name, _, _ := strings.Cut(tagged, "@")
		var branches []string
		if md.HasKey(g, "versions") {
			branches, _ = md.StringList(g, "versions")
		} else if v, err := md.String(g, "version"); err == nil {
			branches = []string{v}
		} else {
			branches = []string{refBranch}
		}
		subdirs := keyBool(md, g, "subdirectories")
		prune, _ := md.String(g, "autoprune-unless")
		keep := func(id string) bool { return prune == "" || rs.match(id, prune) }
		for _, br := range branches {
			ext := "runtime/" + name + "/" + arch + "/" + br
			if !validRef(ext) {
				continue
			}
			if _, ok := d.refs[ext]; ok {
				if keep(name) {
					out = append(out, ext)
				}
				continue
			}
			if !subdirs {
				continue
			}
			prefix := "runtime/" + name + "."
			suffix := "/" + arch + "/" + br
			for _, r := range d.runtimes {
				if !strings.HasPrefix(r, prefix) || !strings.HasSuffix(r, suffix) {
					continue
				}
				id := strings.TrimSuffix(strings.TrimPrefix(r, "runtime/"), suffix)
				if strings.Contains(id, "/") {
					continue
				}
				if keep(id) {
					out = append(out, r)
				}
			}
		}
	}
	return out
}

// runtimeRef is flatpak_decomposed_new_from_pref for a runtime:
// "id/arch/branch" → "runtime/id/arch/branch" ("" when malformed).
func runtimeRef(pref string) string {
	r := "runtime/" + strings.TrimSpace(pref)
	if !validRef(r) {
		return ""
	}
	return r
}

func validRef(ref string) bool {
	p := strings.Split(ref, "/")
	return len(p) == 4 && (p[0] == "app" || p[0] == "runtime") && p[1] != "" && p[2] != "" && p[3] != ""
}

// keyBool is g_key_file_get_boolean: true or 1 (false when missing).
func keyBool(md *keyfile.File, group, key string) bool {
	v, err := md.Value(group, key)
	if err != nil {
		return false
	}
	v = strings.TrimSpace(v)
	return v == "true" || v == "1"
}

func appendNeed(ns []Need, n Need) []Need {
	for _, o := range ns {
		if o == n {
			return ns
		}
	}
	return append(ns, n)
}

func mergeNeeds(a, b []Need) []Need {
	if a == nil {
		a = []Need{}
	}
	for _, n := range b {
		a = appendNeed(a, n)
	}
	sort.SliceStable(a, func(i, j int) bool {
		if a[i].Via != a[j].Via {
			return viaOrder(a[i].Via) < viaOrder(a[j].Via)
		}
		return a[i].Ref < a[j].Ref
	})
	return a
}

var viaRank = map[string]int{"pin": 0, "runtime": 1, "sdk": 2, "extension": 3, "extra-data": 4}

func viaOrder(v string) int { return viaRank[v] }

// reasons answers autoprune-unless (flatpak_extension_matches_reason) for
// the host. What Parkland cannot know for sure counts as met, so an
// extension flatpak keeps is never called unused (Parkland may keep one
// flatpak would not).
type reasons struct {
	// intelGPU: /sys/module/i915 or /sys/module/xe; nil unknown.
	intelGPU *bool
	// modules: the loaded kernel modules (/proc/modules); nil unknown.
	modules map[string]bool
	// desktops: XDG_CURRENT_DESKTOP; nil unknown.
	desktops []string
}

// hostReasons reads the reasons. Inside the sandbox /sys and /proc are
// the host's kernel's; XDG_CURRENT_DESKTOP is the session's.
// active-gl-driver (FLATPAK_GL_DRIVERS may be set where flatpak runs) and
// active-gtk-theme (the host's GSettings) stay unknown.
func hostReasons(getenv func(string) string) reasons {
	var rs reasons
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if exists("/sys/module") {
		b := exists("/sys/module/i915") || exists("/sys/module/xe")
		rs.intelGPU = &b
	}
	if data, err := os.ReadFile("/proc/modules"); err == nil {
		rs.modules = map[string]bool{}
		for _, line := range strings.Split(string(data), "\n") {
			if name, _, ok := strings.Cut(line, " "); ok {
				rs.modules[name] = true
			}
		}
	}
	if v := getenv("XDG_CURRENT_DESKTOP"); v != "" {
		rs.desktops = strings.Split(v, ":")
	}
	return rs
}

// match is flatpak_extension_matches_reason with a non-empty list.
func (rs reasons) match(id, list string) bool {
	dot := strings.LastIndex(id, ".")
	if dot < 0 {
		return false
	}
	for _, r := range strings.Split(list, ";") {
		switch {
		case r == "active-gl-driver", r == "active-gtk-theme":
			return true
		case r == "have-intel-gpu":
			if rs.intelGPU == nil || *rs.intelGPU {
				return true
			}
		case strings.HasPrefix(r, "have-kernel-module-"):
			if rs.modules == nil || rs.modules[strings.TrimPrefix(r, "have-kernel-module-")] {
				return true
			}
		case strings.HasPrefix(r, "on-xdg-desktop-"):
			if rs.desktops == nil {
				return true
			}
			for _, d := range rs.desktops {
				if strings.EqualFold(d, strings.TrimPrefix(r, "on-xdg-desktop-")) {
					return true
				}
			}
		}
	}
	return false
}
