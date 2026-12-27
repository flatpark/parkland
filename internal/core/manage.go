package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/flatpark/parkland/internal/diskuse"
)

// What the Disk tabs do in management mode: delete an app's
// data or cache, delete left-over data, uninstall unused runtimes, and
// measure a directory Parkland cannot read. All of it runs on the host
// (flatpak-spawn --host, the talk-name the mode grants), like
// uninstalling: the default mode reads ~/.var/app read-only, and the
// mode stays one permission.

// HostResult is what a host command did.
type HostResult struct {
	Command []string `json:"command"`
	Output  string   `json:"output"`
	Code    int      `json:"code"`
	OK      bool     `json:"ok"`
	Error   string   `json:"error,omitempty"`
}

// hostCommand is argv as Parkland runs it: through flatpak-spawn --host
// in a sandbox, as it is outside.
func (p *Parkland) hostCommand(argv ...string) []string {
	if !p.env.InSandbox {
		return argv
	}
	return append([]string{"flatpak-spawn", "--host"}, argv...)
}

// runHost runs a host command (argv as hostCommand made it).
func (p *Parkland) runHost(ctx context.Context, argv []string) HostResult {
	run := p.run
	if run == nil {
		run = ExecRunner
	}
	out, code, err := run(ctx, argv)
	r := HostResult{Command: argv, Output: out, Code: code, OK: err == nil && code == 0}
	if err != nil {
		r.Error = err.Error()
	} else if code != 0 {
		r.Error = fmt.Sprintf("exit status %d", code)
	}
	return r
}

// Errors of the delete actions.
var (
	// ErrSelfData: Parkland does not delete its own data while it runs.
	ErrSelfData = errors.New("Parkland does not delete its own data while it runs")
	// ErrInUse: a runtime something needs (or whose pins are unknown).
	ErrInUse = errors.New("the runtime is in use")
	// ErrPinned: a runtime the host's flatpak lists as pinned.
	ErrPinned = errors.New("the runtime is pinned")
)

// dataDir checks a directory of ~/.var/app the page offers to delete: a
// real directory directly in it (not a link), not Parkland's own.
func (p *Parkland) dataDir(path string) (string, error) {
	clean := filepath.Clean(path)
	if filepath.Dir(clean) != p.varApp() || strings.HasPrefix(filepath.Base(clean), ".") {
		return "", ErrNotListed
	}
	fi, err := os.Lstat(clean)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", ErrNotListed
	}
	if filepath.Base(clean) == SelfID {
		return "", ErrSelfData
	}
	return clean, nil
}

// removeAppChildrenCommand enters and verifies each parent on the host.
// Relative rm operands keep using the checked directory even if its name
// is replaced after cd. rm removes symlink operands themselves.
func (p *Parkland) removeAppChildrenCommand(id, kind string) []string {
	const script = `
refuse() {
    printf 'Cannot enter cleanup directory: %s\n' "$expected" >&2
    exit 1
}
enter() {
    expected=${PWD%/}/$1
    if [ ! -e "./$1" ] && [ ! -L "./$1" ]; then
        exit 0
    fi
    cd -P "./$1" || refuse
}
cd -P "$1" || exit 1
enter "$2"
[ "$PWD" = "$expected" ] || refuse
if [ "$3" = cache ]; then
    exec rm -rf --one-file-system -- cache
fi
app=$PWD
status=0
for parent in data config; do
    (
        enter "$parent"
        case "$PWD" in
            "$app"/*) exec rm -rf --one-file-system -- mise ;;
            *) refuse ;;
        esac
    ) || status=1
done
exit "$status"`
	return p.hostCommand("sh", "-c", script, "sh", p.varApp(), id, kind)
}

// DeleteData deletes an app's data directory in ~/.var/app (installed or
// left over), or with cacheOnly only its cache directory, which flatpak
// makes again when the app next starts.
func (p *Parkland) DeleteData(ctx context.Context, path string, cacheOnly bool) (*HostResult, error) {
	dir, err := p.dataDir(path)
	if err != nil {
		return nil, err
	}
	if !p.Management().Active {
		return nil, ErrNoManagement
	}
	argv := p.hostCommand("rm", "-rf", "--one-file-system", "--", dir)
	if cacheOnly {
		target := filepath.Join(dir, "cache")
		if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
			return &HostResult{OK: true}, nil
		}
		argv = p.removeAppChildrenCommand(filepath.Base(dir), "cache")
	}
	// rm does not follow links inside; --one-file-system leaves alone what
	// is mounted below.
	r := p.runHost(ctx, argv)
	p.disk.Forget(dir, p.varApp())
	return &r, nil
}

// RuntimesResult is what uninstalling runtimes did: one command for each
// installation.
type RuntimesResult struct {
	Results []HostResult `json:"results"`
	OK      bool         `json:"ok"`
}

// RemoveRuntimes uninstalls unused runtimes, named by their directory
// (RuntimeRow.Path, unique across installations). Each must be listed as
// unused (what `flatpak uninstall --unused` would take, extensions
// included); then the host's flatpak is asked again: no app it lists may
// run on one (an installation Parkland cannot see could have one), and
// none may be pinned (`flatpak uninstall` of a named ref ignores pins).
func (p *Parkland) RemoveRuntimes(ctx context.Context, paths []string) (*RuntimesResult, error) {
	if len(paths) == 0 {
		return &RuntimesResult{OK: true, Results: []HostResult{}}, nil
	}
	if !p.Management().Active {
		return nil, ErrNoManagement
	}
	rows := map[string]RuntimeRow{}
	for _, r := range p.runtimes() {
		rows[r.Path] = r
	}
	var picked []RuntimeRow
	for _, path := range paths {
		r, ok := rows[path]
		if !ok {
			return nil, ErrNotListed
		}
		if !r.Unused {
			return nil, fmt.Errorf("%s: %w", r.Ref, ErrInUse)
		}
		picked = append(picked, r)
	}
	used, err := p.hostRuntimesInUse(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range picked {
		if used[r.Ref] {
			return nil, fmt.Errorf("%s: %w (in an installation Parkland cannot see)", r.Ref, ErrInUse)
		}
	}
	// One command for each installation, in the order first named.
	var flags []string
	refs := map[string][]string{}
	insts := map[string]RuntimeRow{}
	for _, r := range picked {
		f := InstallationFlag(r.inst)
		if _, ok := refs[f]; !ok {
			flags = append(flags, f)
			insts[f] = r
		}
		refs[f] = append(refs[f], "runtime/"+r.Ref)
	}
	for _, f := range flags {
		pins, err := p.hostPins(ctx, insts[f].inst)
		if err != nil {
			return nil, err
		}
		for _, ref := range refs[f] {
			if m := pins.Match(ref); len(m) > 0 {
				p.forgetPins()
				return nil, fmt.Errorf("%s: %w (%s)", strings.TrimPrefix(ref, "runtime/"), ErrPinned, strings.Join(m, ", "))
			}
		}
	}
	res := &RuntimesResult{OK: true}
	for _, f := range flags {
		argv := append([]string{"flatpak", "uninstall", "-y", "--noninteractive", f}, refs[f]...)
		r := p.runHost(ctx, p.hostCommand(argv...))
		res.Results = append(res.Results, r)
		res.OK = res.OK && r.OK
	}
	p.Rescan()
	p.disk.Forget(paths...)
	return res, nil
}

// PinRuntime pins a listed runtime (`flatpak pin` with its full ref, as
// flatpak pins one installed explicitly), or unpins it: every pattern
// that matches it is removed (`flatpak pin --remove`), which also unpins
// the other runtimes a glob matches (the page says which).
func (p *Parkland) PinRuntime(ctx context.Context, path string, pin bool) (*HostResult, error) {
	if !p.Management().Active {
		return nil, ErrNoManagement
	}
	var row *RuntimeRow
	rts := p.runtimes()
	for i := range rts {
		if rts[i].Path == path {
			row = &rts[i]
		}
	}
	if row == nil {
		return nil, ErrNotListed
	}
	argv := []string{"flatpak", "pin", InstallationFlag(row.inst)}
	if pin {
		argv = append(argv, "runtime/"+row.Ref)
	} else {
		pins, err := p.hostPins(ctx, row.inst)
		if err != nil {
			return nil, err
		}
		m := pins.Match("runtime/" + row.Ref)
		if len(m) == 0 {
			p.forgetPins()
			return &HostResult{OK: true}, nil
		}
		argv = append(append(argv, "--remove"), m...)
	}
	r := p.runHost(ctx, p.hostCommand(argv...))
	p.forgetPins()
	return &r, nil
}

// hostRuntimesInUse asks the host's flatpak which runtimes its apps run
// on, across every installation it knows.
func (p *Parkland) hostRuntimesInUse(ctx context.Context) (map[string]bool, error) {
	r := p.runHost(ctx, p.hostCommand("flatpak", "list", "--app", "--columns=runtime"))
	if !r.OK {
		return nil, fmt.Errorf("flatpak list on the host: %s: %s", r.Error, strings.TrimSpace(r.Output))
	}
	used := map[string]bool{}
	for _, line := range strings.Split(r.Output, "\n") {
		if ref := strings.TrimSpace(line); ref != "" {
			used[ref] = true
		}
	}
	return used, nil
}

// hostDu measures path with the host's du (a diskuse.Options.Via): the
// apparent size, the allocated size and the inodes, as Measure counts
// them (hard links once). Directories du cannot read are counted as
// unreadable, as Measure does.
func (p *Parkland) hostDu(ctx context.Context, path string, o diskuse.Options) (diskuse.Result, error) {
	var res diskuse.Result
	for i, flag := range []string{"-b", "-B1", "--inodes"} {
		argv := []string{"du", "-s", flag}
		if o.FollowRoot {
			argv = append(argv, "-D")
		}
		r := p.runHost(ctx, p.hostCommand(append(argv, "--", path)...))
		n, unreadable, ok := parseDu(r.Output, path)
		if !ok {
			msg := strings.TrimSpace(r.Output)
			if msg == "" {
				msg = r.Error
			}
			return diskuse.Result{}, fmt.Errorf("du on the host: %s", msg)
		}
		switch i {
		case 0:
			res.Bytes, res.Unreadable = n, unreadable
		case 1:
			res.Allocated = n
		case 2:
			res.Files = n
		}
	}
	return res, nil
}

// parseDu reads du -s output (stdout and stderr together): the total for
// path, and how many "cannot read directory" errors it reported.
func parseDu(out, path string) (n int64, unreadable int64, ok bool) {
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "du: ") {
			if strings.Contains(line, "cannot read directory") || strings.Contains(line, "cannot open directory") {
				unreadable++
			}
			continue
		}
		num, p, found := strings.Cut(line, "\t")
		if !found || p != path {
			continue
		}
		v, err := strconv.ParseInt(num, 10, 64)
		if err == nil {
			n, ok = v, true
		}
	}
	return n, unreadable, ok
}
