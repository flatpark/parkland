package installs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/flatpark/parkland/internal/keyfile"
)

// App is one deployed application branch.
type App struct {
	ID, Arch, Branch string
	Installation     Installation
	// DeployDir is the active deployment (…/<arch>/<branch>/active,
	// resolved), holding metadata, files/ and export/.
	DeployDir    string
	MetadataPath string
	Metadata     *keyfile.File
	Origin       string // remote it was installed from
	Commit       string
	// Current marks the branch app/<id>/current points to (what
	// `flatpak run <id>` picks).
	Current bool
	Runtime string // [Application] runtime
	// Name and Icon come from export/share/applications/<id>.desktop;
	// Name falls back to the id, Icon is a file path or empty.
	Name        string
	Icon        string
	DesktopFile string
	// Extensions lists the [Extension <name>] groups of the metadata.
	Extensions []string
}

// Ref is the full ref, "app/<id>/<arch>/<branch>".
func (a *App) Ref() string { return "app/" + a.ID + "/" + a.Arch + "/" + a.Branch }

// HasExtension reports whether the metadata declares an extension point,
// e.g. "org.flatpark.Spawn".
func (a *App) HasExtension(name string) bool {
	for _, e := range a.Extensions {
		if e == name {
			return true
		}
	}
	return false
}

// Options tune ListApps.
type Options struct {
	// Languages is the translation lookup order for desktop file names
	// (keyfile.LanguageNames); nil uses only untranslated names.
	Languages []string
}

func isDir(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.IsDir()
}

// ListApps lists the applications of one installation like
// _flatpak_dir_list_refs_for_name: app/<id>/<arch>/<branch> directories
// (not symlinks such as "current", not the old "data" arch dir) whose
// active/deploy exists. Entries flatpak would also skip are skipped
// silently; broken metadata, deploy or desktop files are reported.
func ListApps(inst Installation, opts Options) ([]*App, []Problem) {
	base := filepath.Join(inst.Path, "app")
	ids, err := os.ReadDir(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []Problem{{base, err}}
	}
	var apps []*App
	var problems []Problem
	for _, idEnt := range ids {
		id := idEnt.Name()
		idDir := filepath.Join(base, id)
		if !isDir(idDir) {
			continue
		}
		current, _ := os.Readlink(filepath.Join(idDir, "current"))
		arches, err := os.ReadDir(idDir)
		if err != nil {
			problems = append(problems, Problem{idDir, err})
			continue
		}
		for _, archEnt := range arches {
			arch := archEnt.Name()
			archDir := filepath.Join(idDir, arch)
			if arch == "data" || !isDir(archDir) {
				continue
			}
			branches, err := os.ReadDir(archDir)
			if err != nil {
				problems = append(problems, Problem{archDir, err})
				continue
			}
			for _, brEnt := range branches {
				branch := brEnt.Name()
				brDir := filepath.Join(archDir, branch)
				if !isDir(brDir) {
					continue
				}
				if _, err := os.Stat(filepath.Join(brDir, "active", "deploy")); err != nil {
					continue
				}
				if !validRefParts(id, arch, branch) {
					continue
				}
				app, probs := loadApp(inst, id, arch, branch, brDir, opts)
				problems = append(problems, probs...)
				if app != nil {
					app.Current = current == arch+"/"+branch
					apps = append(apps, app)
				}
			}
		}
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Ref() < apps[j].Ref() })
	return apps, problems
}

func loadApp(inst Installation, id, arch, branch, brDir string, opts Options) (*App, []Problem) {
	var problems []Problem
	active := filepath.Join(brDir, "active")
	deployDir, err := filepath.EvalSymlinks(active)
	if err != nil {
		return nil, []Problem{{active, err}}
	}
	app := &App{ID: id, Arch: arch, Branch: branch, Installation: inst, DeployDir: deployDir, Name: id}

	deployPath := filepath.Join(deployDir, "deploy")
	if data, err := os.ReadFile(deployPath); err != nil {
		problems = append(problems, Problem{deployPath, err})
	} else if d, err := ParseDeployData(data); err != nil {
		problems = append(problems, Problem{deployPath, err})
	} else {
		app.Origin, app.Commit = d.Origin, d.Commit
	}

	app.MetadataPath = filepath.Join(deployDir, "metadata")
	data, err := os.ReadFile(app.MetadataPath)
	if err != nil {
		return nil, append(problems, Problem{app.MetadataPath, err})
	}
	md, err := keyfile.Parse(data)
	if err != nil {
		return nil, append(problems, Problem{app.MetadataPath, err})
	}
	if !md.HasGroup("Application") {
		return nil, append(problems, Problem{app.MetadataPath, errors.New("no [Application] group")})
	}
	app.Metadata = md
	app.Runtime, _ = md.String("Application", "runtime")
	for _, g := range md.Groups() {
		if strings.HasPrefix(g, "Extension ") {
			app.Extensions = append(app.Extensions, strings.TrimPrefix(g, "Extension "))
		}
	}

	if p := readDesktop(app, opts); p != nil {
		problems = append(problems, *p)
	}
	return app, problems
}

// readDesktop fills Name and Icon from the exported desktop file. A
// missing file is normal (apps without a launcher); an unreadable one is a
// problem but the app is still listed.
func readDesktop(app *App, opts Options) *Problem {
	path := filepath.Join(app.DeployDir, "export", "share", "applications", app.ID+".desktop")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return &Problem{path, err}
	}
	app.DesktopFile = path
	kf, err := keyfile.Parse(data)
	if err != nil {
		return &Problem{path, err}
	}
	const group = "Desktop Entry"
	if !kf.HasGroup(group) {
		return &Problem{path, errors.New("no [Desktop Entry] group")}
	}
	if name, err := kf.LocaleString(group, "Name", opts.Languages); err == nil && name != "" {
		app.Name = name
	}
	if icon, err := kf.String(group, "Icon"); err == nil && icon != "" {
		app.Icon = findIcon(app.DeployDir, icon)
	}
	return nil
}

var iconSizes = []string{"scalable", "512x512", "256x256", "192x192", "128x128", "96x96", "64x64", "48x48", "32x32", "24x24", "16x16"}

// findIcon resolves an Icon= value to a file in the app's exported hicolor
// theme (export/share/icons), largest first. Absolute paths are used as
// they are when they exist.
func findIcon(deployDir, icon string) string {
	if filepath.IsAbs(icon) {
		if _, err := os.Stat(icon); err == nil {
			return icon
		}
		return ""
	}
	base := filepath.Join(deployDir, "export", "share", "icons", "hicolor")
	for _, size := range iconSizes {
		for _, ext := range []string{".svg", ".png"} {
			p := filepath.Join(base, size, "apps", icon+ext)
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// validRefParts mirrors the checks of flatpak_decomposed_new_from_parts
// (common/flatpak-ref-utils.c): flatpak_is_valid_name for the id,
// flatpak_is_valid_arch ([A-Za-z0-9_]+) and flatpak_is_valid_branch
// ([A-Za-z0-9_-] then [A-Za-z0-9_.-]*).
func validRefParts(id, arch, branch string) bool {
	return IsValidName(id) && validArch(arch) && validBranch(branch)
}

func alnumUnderscore(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

func validArch(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !alnumUnderscore(s[i]) {
			return false
		}
	}
	return true
}

func validBranch(s string) bool {
	if s == "" || s[0] == '.' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !alnumUnderscore(c) && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

// IsValidName is flatpak_is_valid_name: 1–255 bytes, at least three
// dot-separated elements of [A-Za-z0-9_], none starting with a digit; the
// last element may also contain (and start with) '-'.
func IsValidName(s string) bool {
	if len(s) == 0 || len(s) > 255 || s[0] == '.' {
		return false
	}
	elems := strings.Split(s, ".")
	if len(elems) < 3 {
		return false
	}
	for i, e := range elems {
		last := i == len(elems)-1
		if e == "" {
			return false
		}
		if c := e[0]; c >= '0' && c <= '9' {
			return false
		}
		for j := 0; j < len(e); j++ {
			if c := e[j]; !alnumUnderscore(c) && !(last && c == '-') {
				return false
			}
		}
	}
	return true
}

// ListAll lists the apps of every installation.
func ListAll(insts []Installation, opts Options) ([]*App, []Problem) {
	var apps []*App
	var problems []Problem
	for _, inst := range insts {
		a, p := ListApps(inst, opts)
		apps = append(apps, a...)
		problems = append(problems, p...)
	}
	return apps, problems
}

// String is a short description for logs.
func (a *App) String() string {
	return fmt.Sprintf("%s (%s, %s)", a.Ref(), a.Origin, a.Installation.Name())
}
