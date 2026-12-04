package installs

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"syscall"
	"time"

	"github.com/flatpark/parkland/internal/keyfile"
)

// Instance is a sandbox listed in $XDG_RUNTIME_DIR/.flatpak/<id>/.
type Instance struct {
	ID      string
	AppID   string // [Application] name of the instance's info file
	Runtime string // [Application] runtime
}

// InstancesDir is where flatpak keeps instance directories
// (flatpak_instance_get_instances_directory).
func (e Env) InstancesDir() string { return filepath.Join(e.RuntimeDir(), ".flatpak") }

// RunningInstances lists the instances whose sandbox still exists. It
// mirrors flatpak_instance_iterate_all_and_gc without removing anything:
// numeric directory names only, and an instance whose .ref file is older
// than three seconds and not locked by any process is stale and skipped.
func RunningInstances(e Env) ([]Instance, []Problem) {
	dir := e.InstancesDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []Problem{{dir, err}}
	}
	var out []Instance
	var problems []Problem
	for _, de := range entries {
		name := de.Name()
		if !isInteger(name) || !de.IsDir() {
			continue
		}
		idir := filepath.Join(dir, name)
		if stale(filepath.Join(idir, ".ref")) {
			continue
		}
		infoPath := filepath.Join(idir, "info")
		data, err := os.ReadFile(infoPath)
		if err != nil {
			problems = append(problems, Problem{infoPath, err})
			continue
		}
		kf, err := keyfile.Parse(data)
		if err != nil {
			problems = append(problems, Problem{infoPath, err})
			continue
		}
		inst := Instance{ID: name}
		inst.AppID, _ = kf.String("Application", "name")
		inst.Runtime, _ = kf.String("Application", "runtime")
		out = append(out, inst)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, problems
}

// RunningApps returns the set of app ids with a running instance.
func RunningApps(e Env) (map[string]bool, []Problem) {
	insts, problems := RunningInstances(e)
	m := map[string]bool{}
	for _, i := range insts {
		if i.AppID != "" {
			m[i.AppID] = true
		}
	}
	return m, problems
}

// isInteger is flatpak_str_is_integer: one or more ASCII digits.
func isInteger(s string) bool {
	if s == "" {
		return false
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

// stale reports whether flatpak would garbage-collect the instance: the
// .ref file opens, is older than 3 s, and F_GETLK finds no lock on it (a
// running sandbox holds a read lock). The file is opened read-only, which is
// enough for F_GETLK and works through a read-only bind mount.
func stale(refPath string) bool {
	f, err := os.Open(refPath)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	if !(fi.ModTime().Unix()+3 < time.Now().Unix()) {
		return false
	}
	lk := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: 0, Start: 0, Len: 0}
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_GETLK, &lk); err != nil {
		return false
	}
	return lk.Type == syscall.F_UNLCK
}
