// Package diskuse measures how much disk space directories take: an app's
// deployment and runtime, its data in ~/.var/app, the directories it may
// reach; and finds data left behind by apps that are no longer installed.
//
// Sizes are counted like `du -sb` of coreutils 9 (the apparent size of
// every file and symbolic link, directories as zero, each inode once, so ostree's hard links are
// not counted twice), with the allocated size (`du -sB1`) next to it.
// Symbolic links are counted, never followed.
package diskuse

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
)

// Size is what a measurement counted.
type Size struct {
	Bytes     int64 `json:"bytes"`     // apparent size, as du -sb
	Allocated int64 `json:"allocated"` // st_blocks × 512, as du -sB1
	Files     int64 `json:"files"`     // inodes counted
	// Unreadable counts directories that could not be listed (their
	// contents are missing from the sum).
	Unreadable int64 `json:"unreadable,omitempty"`
}

func (s *Size) add(o Size) {
	s.Bytes += o.Bytes
	s.Allocated += o.Allocated
	s.Files += o.Files
	s.Unreadable += o.Unreadable
}

// Options tune Measure.
type Options struct {
	// OneFS stays on the file system of the root (du -x).
	OneFS bool
	// Workers is how many directories are read at once (default: the
	// number of CPUs, at most 8).
	Workers int
	// Split also returns the size of each entry directly in the root.
	Split bool
	// FollowRoot measures what a symbolic link at the root points to.
	FollowRoot bool
	// Exclude are paths below the root that are neither counted nor
	// gone into (mount points: see MountsUnder).
	Exclude []string
	// Progress, when set, receives the running total now and then (from
	// the measuring goroutines; keep it short).
	Progress func(Size)
	// Via, when set, measures instead of Measure (a Runner calls it): for a
	// path this process cannot read, measured on the host.
	Via func(ctx context.Context, path string, o Options) (Result, error)
}

// Result is a measurement.
type Result struct {
	Size
	// Children are the entries of the root by name (with Split).
	Children map[string]Size `json:"children,omitempty"`
}

type devIno struct{ dev, ino uint64 }

type walker struct {
	ctx      context.Context
	root     *os.Root
	path     string
	o        Options
	rootDev  uint64
	sem      chan struct{}
	wg       sync.WaitGroup
	seenMu   sync.Mutex
	seen     map[devIno]struct{}
	exclude  map[string]bool
	bytes    atomic.Int64
	alloc    atomic.Int64
	files    atomic.Int64
	bad      atomic.Int64
	childMu  sync.Mutex
	children map[string]*Size
	ticks    atomic.Int64
}

// Measure counts the size of path (a file or a directory). It stops with
// ctx.Err() when ctx is cancelled.
func Measure(ctx context.Context, path string, o Options) (Result, error) {
	if o.Workers <= 0 {
		o.Workers = min(runtime.NumCPU(), 8)
	}
	stat := os.Lstat
	if o.FollowRoot {
		stat = os.Stat
	}
	fi, err := stat(path)
	if err != nil {
		return Result{}, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return Result{}, errors.New("no stat data")
	}
	w := &walker{ctx: ctx, o: o, rootDev: uint64(st.Dev), sem: make(chan struct{}, o.Workers),
		seen: map[devIno]struct{}{}}
	if o.Split {
		w.children = map[string]*Size{}
	}
	if len(o.Exclude) > 0 {
		w.exclude = map[string]bool{}
		for _, x := range o.Exclude {
			w.exclude[filepath.Clean(x)] = true
		}
	}
	w.count(st, "")
	if fi.IsDir() {
		root, err := os.OpenRoot(path)
		if err != nil {
			w.unreadable("")
		} else {
			defer root.Close()
			w.root, w.path = root, filepath.Clean(path)
			w.dir(".", "", fi)
			w.wg.Wait()
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	r := Result{Size: w.total()}
	if o.Split {
		r.Children = map[string]Size{}
		for k, v := range w.children {
			r.Children[k] = *v
		}
	}
	return r, nil
}

func (w *walker) total() Size {
	return Size{Bytes: w.bytes.Load(), Allocated: w.alloc.Load(), Files: w.files.Load(), Unreadable: w.bad.Load()}
}

// count adds one inode (once, however many links it has); child is the
// entry of the root it is under ("" the root itself).
func (w *walker) count(st *syscall.Stat_t, child string) bool {
	if st.Nlink > 1 || st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		k := devIno{uint64(st.Dev), st.Ino}
		w.seenMu.Lock()
		_, dup := w.seen[k]
		if !dup {
			w.seen[k] = struct{}{}
		}
		w.seenMu.Unlock()
		if dup {
			return false
		}
	}
	s := Size{Bytes: st.Size, Allocated: st.Blocks * 512, Files: 1}
	if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		// du --apparent-size (coreutils 9) counts a directory as zero
		// bytes; its blocks still count as allocated.
		s.Bytes = 0
	}
	w.bytes.Add(s.Bytes)
	w.alloc.Add(s.Allocated)
	w.files.Add(1)
	if child != "" && w.children != nil {
		w.childMu.Lock()
		c := w.children[child]
		if c == nil {
			c = &Size{}
			w.children[child] = c
		}
		c.add(s)
		w.childMu.Unlock()
	}
	if w.o.Progress != nil && w.ticks.Add(1)%4096 == 0 {
		w.o.Progress(w.total())
	}
	return true
}

func (w *walker) unreadable(child string) {
	w.bad.Add(1)
	if child != "" && w.children != nil {
		w.childMu.Lock()
		c := w.children[child]
		if c == nil {
			c = &Size{}
			w.children[child] = c
		}
		c.Unreadable++
		w.childMu.Unlock()
	}
}

// dir counts a directory's entries and goes down into its directories,
// on another goroutine while there is a free worker.
func (w *walker) dir(path, child string, expected fs.FileInfo) {
	if w.ctx.Err() != nil {
		return
	}
	f, err := w.root.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		w.unreadable(child)
		return
	}
	// A directory may have been replaced between listing and opening it.
	// Use the original inode for both the size accounting and the walk.
	fi, err := f.Stat()
	if err != nil || !os.SameFile(fi, expected) {
		f.Close()
		w.unreadable(child)
		return
	}
	type subdir struct {
		path, child string
		info        fs.FileInfo
	}
	var subdirs []subdir
	for {
		ents, err := f.ReadDir(512)
		for _, e := range ents {
			c := child
			if c == "" {
				c = e.Name()
			}
			p := filepath.Join(path, e.Name())
			if w.exclude[filepath.Join(w.path, p)] {
				continue
			}
			info, err := e.Info()
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					w.unreadable(c)
				}
				continue
			}
			st, ok := info.Sys().(*syscall.Stat_t)
			if !ok {
				continue
			}
			if !w.count(st, c) {
				continue
			}
			if info.IsDir() && (!w.o.OneFS || uint64(st.Dev) == w.rootDev) {
				subdirs = append(subdirs, subdir{p, c, info})
			}
		}
		if err != nil || len(ents) == 0 {
			break
		}
		if w.ctx.Err() != nil {
			break
		}
	}
	f.Close()
	for _, dir := range subdirs {
		select {
		case w.sem <- struct{}{}:
			w.wg.Add(1)
			go func() {
				defer func() { <-w.sem; w.wg.Done() }()
				w.dir(dir.path, dir.child, dir.info)
			}()
		default:
			w.dir(dir.path, dir.child, dir.info)
		}
	}
}
