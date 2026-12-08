// Package spawnpayload is the flatpark-spawn payload Parkland carries: the
// release tarball of the version pin.mk names, fetched by `make payload`
// into data/ and embedded. Parkland installs it below flatpark-spawn's
// ROOT (deploy.Install) when an app is switched on. A build without the
// tarball (go build without make payload, the tests) carries none.
package spawnpayload

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"testing/fstest"
	"time"
)

//go:embed data
var data embed.FS

// File is the tarball's name in data/.
const File = "flatpark-spawn.tar.gz"

// ErrNone: this build carries no payload.
var ErrNone = errors.New("this build of Parkland carries no flatpark-spawn payload")

// Embedded is the carried payload as a file tree (bin/, lib/, share/,
// VERSION), or ErrNone.
func Embedded() (fs.FS, error) {
	b, err := data.ReadFile("data/" + File)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNone
	}
	if err != nil {
		return nil, err
	}
	return FromTarball(bytes.NewReader(b))
}

// FromTarball reads a release tarball (gzip'd tar of regular files and
// directories) into memory.
func FromTarball(r io.Reader) (fs.FS, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("payload: %w", err)
	}
	out := fstest.MapFS{}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("payload: %w", err)
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "./"))
		if name == "." {
			continue
		}
		if !fs.ValidPath(name) {
			return nil, fmt.Errorf("payload: bad path %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			out[name] = &fstest.MapFile{Mode: fs.ModeDir | 0o755, ModTime: h.ModTime}
		case tar.TypeReg:
			b, err := io.ReadAll(tr)
			if err != nil {
				return nil, fmt.Errorf("payload: %w", err)
			}
			out[name] = &fstest.MapFile{Data: b, Mode: fs.FileMode(h.Mode) & 0o777, ModTime: h.ModTime}
		}
	}
	if _, ok := out["VERSION"]; !ok {
		return nil, errors.New("payload: no VERSION")
	}
	return out, nil
}

// Version is a payload's VERSION.
func Version(p fs.FS) string {
	b, _ := fs.ReadFile(p, "VERSION")
	return strings.TrimSpace(string(b))
}

// Fake is a payload for tests: the files deploy.Install wants, with
// placeholder contents.
func Fake(version string) fs.FS {
	now := time.Unix(0, 0)
	return fstest.MapFS{
		"VERSION":                  {Data: []byte(version + "\n"), Mode: 0o644, ModTime: now},
		"bin/flatpark-spawn":       {Data: []byte("#!/bin/sh\n# " + version + "\n"), Mode: 0o755, ModTime: now},
		"lib/libflatpark-spawn.so": {Data: []byte("not a library " + version), Mode: 0o755, ModTime: now},
		"share/fish/vendor_functions.d/fish_command_not_found.fish": {Data: []byte("# fish\n"), Mode: 0o644, ModTime: now},
	}
}
