package appinfo

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// A remote's AppStream catalogue, as flatpak keeps it:
// <installation>/appstream/<remote>/<arch>/active/appstream.xml(.gz). It
// can be tens of megabytes (Flathub's is about 50 MB unpacked), so it is
// read once as a stream and cut at </component>; for each component only
// its app id, branch and raw <releases> are kept (Flathub: about 7 MB),
// and those are parsed when an app's page asks. The index is kept per
// file, by path, modification time and size.

// CatalogPath is the catalogue file of a remote ("" when there is none);
// the uncompressed copy is preferred (flatpak keeps both).
func CatalogPath(installation, remote, arch string) string {
	if remote == "" || strings.ContainsAny(remote, "/\x00") || remote == "." || remote == ".." {
		return ""
	}
	dir := filepath.Join(installation, "appstream", remote, arch)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	defer root.Close()
	for _, name := range []string{"appstream.xml", "appstream.xml.gz"} {
		rel := filepath.Join("active", name)
		if fi, err := root.Stat(rel); err == nil && fi.Mode().IsRegular() {
			return filepath.Join(dir, rel)
		}
	}
	return ""
}

type catEntry struct {
	branch   string // from <bundle type="flatpak">app/<id>/<arch>/<branch>; "" unknown
	releases []byte // the <releases> element as written, nil none
}

// Catalog is the index of one catalogue file.
type Catalog struct {
	Path       string
	Components int
	apps       map[string][]catEntry
}

var (
	catMu    sync.Mutex
	catalogs = map[string]*catalogSlot{}
)

type catalogSlot struct {
	mu    sync.Mutex
	stamp string
	cat   *Catalog
	err   error
}

// OpenCatalog indexes the file selected by CatalogPath when new or changed.
// Concurrent callers of one file wait for one reading.
func OpenCatalog(path string) (*Catalog, error) {
	root, err := os.OpenRoot(filepath.Dir(filepath.Dir(path)))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, fi, err := openRegular(root, filepath.Join("active", filepath.Base(path)))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st := fileStamp(fi)
	catMu.Lock()
	slot := catalogs[path]
	if slot == nil {
		slot = &catalogSlot{}
		catalogs[path] = slot
	}
	catMu.Unlock()
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.stamp == st && (slot.cat != nil || slot.err != nil) {
		return slot.cat, slot.err
	}
	slot.cat, slot.err = readCatalog(path, f)
	slot.stamp = st
	return slot.cat, slot.err
}

func readCatalog(path string, f *os.File) (*Catalog, error) {
	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(bufio.NewReaderSize(f, 1<<16))
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		r = gz
	}
	c := &Catalog{Path: path, apps: map[string][]catEntry{}}
	err := splitComponents(r, func(comp []byte) {
		c.Components++
		c.add(comp)
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

var endComponent = []byte("</component>")

// splitComponents calls fn with each <component>…</component> of the
// stream (components do not nest). The slice is only valid during fn.
func splitComponents(r io.Reader, fn func([]byte)) error {
	buf := make([]byte, 0, 1<<20)
	chunk := make([]byte, 1<<18)
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for {
			end := bytes.Index(buf, endComponent)
			if end < 0 {
				break
			}
			comp := buf[:end+len(endComponent)]
			if start := lastComponentStart(comp); start >= 0 {
				fn(comp[start:])
			}
			buf = buf[:copy(buf, buf[end+len(endComponent):])]
		}
		if len(buf) > 64<<20 {
			return errors.New("catalogue component larger than 64 MB")
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// lastComponentStart finds "<component" followed by a blank or ">" (not
// "<components").
func lastComponentStart(b []byte) int {
	for i := len(b); i > 0; {
		k := bytes.LastIndex(b[:i], []byte("<component"))
		if k < 0 {
			return -1
		}
		if c := b[k+len("<component"):]; len(c) > 0 && (c[0] == '>' || c[0] == ' ' || c[0] == '\t' || c[0] == '\n' || c[0] == '\r') {
			return k
		}
		i = k
	}
	return -1
}

// between returns the text between the first open (an element start,
// possibly with attributes) and the next close.
func between(b []byte, open, close string) ([]byte, bool) {
	k := bytes.Index(b, []byte(open))
	if k < 0 {
		return nil, false
	}
	rest := b[k+len(open):]
	if open[len(open)-1] != '>' {
		gt := bytes.IndexByte(rest, '>')
		if gt < 0 {
			return nil, false
		}
		if gt > 0 && rest[gt-1] == '/' {
			return nil, true // empty element
		}
		rest = rest[gt+1:]
	}
	e := bytes.Index(rest, []byte(close))
	if e < 0 {
		return nil, false
	}
	return rest[:e], true
}

func (c *Catalog) add(comp []byte) {
	var appID, branch string
	if b, ok := between(comp, `<bundle type="flatpak"`, "</bundle>"); ok {
		ref := strings.Split(strings.TrimSpace(string(b)), "/")
		if len(ref) == 4 && ref[0] == "app" {
			appID, branch = ref[1], ref[3]
		}
	}
	if appID == "" {
		id, ok := between(comp, "<id>", "</id>")
		if !ok {
			return
		}
		appID = strings.TrimSuffix(strings.TrimSpace(string(id)), ".desktop")
	}
	e := catEntry{branch: branch}
	if k := bytes.Index(comp, []byte("<releases")); k >= 0 {
		if end := bytes.Index(comp[k:], []byte("</releases>")); end >= 0 {
			e.releases = append([]byte(nil), comp[k:k+end+len("</releases>")]...)
		}
	}
	c.apps[appID] = append(c.apps[appID], e)
}

// Has reports whether the catalogue lists the app.
func (c *Catalog) Has(appID string) bool { return len(c.apps[appID]) > 0 }

// Releases are the app's releases in the catalogue, newest first: the
// component of the branch when the catalogue says, else the first one.
func (c *Catalog) Releases(appID, branch string) []Release {
	es := c.apps[appID]
	if len(es) == 0 {
		return nil
	}
	e := es[0]
	for _, x := range es {
		if x.branch == branch {
			e = x
			break
		}
	}
	if e.releases == nil {
		return nil
	}
	root, err := parseBytes(e.releases)
	if err != nil {
		return nil
	}
	rs := root.child("releases")
	if rs == nil {
		return nil
	}
	return releases(rs)
}

// Newer are the releases of rs newer than version (all of them when the
// installed version is unknown is not useful: then none).
func Newer(rs []Release, version string) []Release {
	if version == "" {
		return nil
	}
	var out []Release
	for _, r := range rs {
		if Vercmp(r.Version, version) > 0 {
			out = append(out, r)
		}
	}
	return out
}
