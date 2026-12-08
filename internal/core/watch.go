package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/flatpark/rpak/patches"
)

// The window reloads a page when it regains focus and a file the page was
// built from changed on disk (flatpak override, flatpark-spawn set, an
// editor): Changed compares modification times and sizes with what the
// last Detail of that page saw.

// stamp is a file's modification time and size, "" when missing.
func stamp(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", fi.ModTime().UnixNano(), fi.Size())
}

// files are the files a page depends on.
func (p *Parkland) files(d *Detail) []string {
	sysOver := filepath.Join(p.paths.SystemDir, "overrides")
	spawn := p.spawnPaths()
	fs := []string{p.paths.UserAppOverridePath(""), filepath.Join(sysOver, "global"), spawn.Config}
	if d.App != nil {
		fs = append(fs, d.OverridePath, filepath.Join(sysOver, d.App.ID), spawn.StatusFile(d.App.ID))
		if a, err := p.find(d.Key); err == nil {
			fs = append(fs, a.MetadataPath, patches.Path(a.Installation.Path))
		}
	}
	sort.Strings(fs)
	return fs
}

func (p *Parkland) remember(d *Detail) {
	files := p.files(d) // before locking: files looks the app up
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seen == nil {
		p.seen = map[string]string{}
	}
	for _, f := range files {
		if f != "" {
			p.seen[d.Key+"\x00"+f] = stamp(f)
		}
	}
}

// Changed lists the files of a page that changed since it was last read
// (none for a page never read).
func (p *Parkland) Changed(key string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	prefix := key + "\x00"
	for k, old := range p.seen {
		if len(k) > len(prefix) && k[:len(prefix)] == prefix {
			f := k[len(prefix):]
			if stamp(f) != old {
				out = append(out, f)
			}
		}
	}
	sort.Strings(out)
	return out
}
