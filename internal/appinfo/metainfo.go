// Package appinfo reads what an installed app says about itself — its
// AppStream metainfo: name, description, developer, links, releases, and
// FlatPark's flatpark:: keys (suggested permissions, gate
// suggestions) — and what the remote's AppStream catalogue knows of newer
// releases.
//
// Text comes out in each UI language Parkland supports, as a map keyed by
// the language code ({"en": …, "zh": …}, missing when there is no
// translation), as plain text cut into paragraphs and lists: the page lays
// it out and never takes markup from a metainfo file.
package appinfo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/flatpark/parkland/locales"
)

// Text is a string in each UI language Parkland supports, keyed by the
// language code; a missing language means no translation (the page then
// shows "en").
type Text map[string]string

// Block is a paragraph (Kind "p", Text) or a list ("ul"/"ol", Items).
type Block struct {
	Kind  string   `json:"kind"`
	Text  string   `json:"text,omitempty"`
	Items []string `json:"items,omitempty"`
}

// Desc is a description in each UI language, keyed by the language code.
type Desc map[string][]Block

// Empty reports whether there is no text at all.
func (d Desc) Empty() bool { return len(d) == 0 }

// URL is one <url type=…>.
type URL struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// Release is one <release>.
type Release struct {
	Version string `json:"version"`
	// Date is YYYY-MM-DD, from date= or timestamp= ("" unknown).
	Date        string `json:"date,omitempty"`
	Timestamp   int64  `json:"timestamp,omitempty"`
	Type        string `json:"type,omitempty"` // stable (default), development, snapshot
	Description Desc   `json:"description"`
}

// Info is an app's metainfo.
type Info struct {
	Path           string    `json:"path"`
	ID             string    `json:"id"`
	Name           Text      `json:"name"`
	Summary        Text      `json:"summary"`
	Description    Desc      `json:"description"`
	Developer      string    `json:"developer,omitempty"`
	ProjectLicense string    `json:"project_license,omitempty"`
	Categories     []string  `json:"categories,omitempty"`
	URLs           []URL     `json:"urls,omitempty"`
	Releases       []Release `json:"releases,omitempty"`
	// Options are the flatpark::option::<slug> suggestions, in file order.
	Options []Option `json:"options,omitempty"`
	// Gate is the flatpark::gate::* suggestion (nil: none).
	Gate *GateHint `json:"gate,omitempty"`
}

// Version is the newest release's version ("" none).
func (i *Info) Version() string {
	if i == nil || len(i.Releases) == 0 {
		return ""
	}
	return i.Releases[0].Version
}

// Candidates are the files Find looks at, in order: the exported copy
// first, then the app's own, the current name before the old ones.
func Candidates(deployDir, id string) []string {
	var out []string
	for _, base := range []string{"export/share", "files/share"} {
		out = append(out,
			filepath.Join(deployDir, base, "metainfo", id+".metainfo.xml"),
			filepath.Join(deployDir, base, "metainfo", id+".appdata.xml"),
			filepath.Join(deployDir, base, "appdata", id+".appdata.xml"),
			filepath.Join(deployDir, base, "appdata", id+".metainfo.xml"))
	}
	return out
}

// ErrNoMetainfo: the app ships no metainfo file.
var ErrNoMetainfo = errors.New("no metainfo file")

type cached struct {
	stamp string
	info  *Info
	err   error
}

var (
	cacheMu sync.Mutex
	cache   = map[string]cached{}
)

func fileStamp(fi os.FileInfo) string {
	return fmt.Sprintf("%d:%d", fi.ModTime().UnixNano(), fi.Size())
}

// Load reads the metainfo of the app deployed in deployDir, cached by
// path, modification time and size. The result is shared: do not change it.
func Load(deployDir, id string) (*Info, error) {
	root, err := os.OpenRoot(deployDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoMetainfo
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, name := range Candidates(".", id) {
		if fi, err := root.Stat(name); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		f, fi, err := openRegular(root, name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return loadMetainfo(filepath.Join(deployDir, name), f, fi)
	}
	return nil, ErrNoMetainfo
}

func loadMetainfo(p string, f *os.File, fi os.FileInfo) (*Info, error) {
	st := fileStamp(fi)
	cacheMu.Lock()
	c, ok := cache[p]
	cacheMu.Unlock()
	if ok && c.stamp == st {
		return c.info, c.err
	}
	info, err := parseMetainfo(p, f, fi)
	cacheMu.Lock()
	cache[p] = cached{st, info, err}
	cacheMu.Unlock()
	return info, err
}

func openRegular(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err == nil && fi.Mode().IsRegular() {
		return f, fi, nil
	}
	f.Close()
	if err == nil {
		err = fmt.Errorf("%s: expected a regular file", name)
	}
	return nil, nil, err
}

func parseMetainfo(path string, f *os.File, fi os.FileInfo) (*Info, error) {
	if fi.Size() > 8<<20 {
		return nil, fmt.Errorf("%s: too large", path)
	}
	root, err := parseTree(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	comp := root.child("component")
	if comp == nil {
		// A catalogue with one component.
		if cs := root.child("components"); cs != nil {
			comp = cs.child("component")
		}
	}
	if comp == nil {
		return nil, fmt.Errorf("%s: no <component>", path)
	}
	info := fromComponent(comp)
	info.Path = path
	return info, nil
}

// Fallback chains for two languages that take more than the plain
// language tag: Chinese keeps its old order (simplified first, then "zh",
// then traditional); English also takes the untagged text ("" and "C").
var (
	zhLangs = []string{"zh_CN", "zh-CN", "zh_Hans", "zh-Hans", "zh_SG", "zh-SG", "zh", "zh_TW", "zh-TW", "zh_Hant", "zh-Hant", "zh_HK", "zh-HK"}
	enLangs = []string{"", "C", "en", "en_US", "en-US", "en_GB", "en-GB"}
)

func pick(m map[string]string, langs []string) string {
	for _, l := range langs {
		if v, ok := m[l]; ok && v != "" {
			return v
		}
	}
	return ""
}

// variants is the lookup order of one UI language code: zh and en keep
// their own lists; others try the region with an underscore, then the code
// itself, then shorter prefixes ("pt-BR" → pt_BR, pt-BR, pt).
func variants(code string) []string {
	switch code {
	case locales.Source:
		return enLangs
	case "zh":
		return zhLangs
	}
	parts := strings.Split(code, "-")
	var out []string
	for i := len(parts); i >= 1; i-- {
		c := strings.Join(parts[:i], "-")
		if i > 1 {
			out = append(out, strings.ReplaceAll(c, "-", "_"))
		}
		out = append(out, c)
	}
	return out
}

// pickText picks one variant per supported UI language into a Text.
func pickText(m map[string]string) Text {
	out := Text{}
	for _, code := range locales.Codes() {
		if v := pick(m, variants(code)); v != "" {
			out[code] = v
		}
	}
	return out
}

// texts picks the variants of a translated element (all siblings named
// name) into every supported UI language.
func texts(parent *node, name string) Text {
	m := map[string]string{}
	for _, n := range parent.all(name) {
		if _, ok := m[n.lang]; !ok {
			m[n.lang] = n.Text()
		}
	}
	return pickText(m)
}

// desc cuts a <description> (or several, one per language, as in a
// compiled catalogue) into blocks per language. Translations may sit on
// the description or on each paragraph and list item (as itstool writes
// them into a metainfo file).
func desc(parent *node) Desc {
	by := map[string][]Block{}
	add := func(lang string, b Block) { by[lang] = append(by[lang], b) }
	for _, d := range parent.all("description") {
		for _, c := range d.children {
			lang := c.lang
			if lang == "" {
				lang = d.lang
			}
			switch c.name {
			case "p":
				if t := c.Text(); t != "" {
					add(lang, Block{Kind: "p", Text: t})
				}
			case "ul", "ol":
				items := map[string][]string{}
				var langs []string
				for _, li := range c.all("li") {
					l := li.lang
					if l == "" {
						l = lang
					}
					if t := li.Text(); t != "" {
						if _, ok := items[l]; !ok {
							langs = append(langs, l)
						}
						items[l] = append(items[l], t)
					}
				}
				for _, l := range langs {
					add(l, Block{Kind: c.name, Items: items[l]})
				}
			}
		}
	}
	pickBlocks := func(langs []string) []Block {
		for _, l := range langs {
			if b := by[l]; len(b) > 0 {
				return b
			}
		}
		return nil
	}
	out := Desc{}
	for _, code := range locales.Codes() {
		if b := pickBlocks(variants(code)); len(b) > 0 {
			out[code] = b
		}
	}
	return out
}

func fromComponent(c *node) *Info {
	info := &Info{}
	if id := c.child("id"); id != nil {
		info.ID = id.Text()
	}
	info.Name = texts(c, "name")
	info.Summary = texts(c, "summary")
	info.Description = desc(c)
	if d := c.child("developer"); d != nil {
		info.Developer = texts(d, "name")[locales.Source]
	}
	if info.Developer == "" {
		info.Developer = texts(c, "developer_name")[locales.Source]
	}
	if l := c.child("project_license"); l != nil {
		info.ProjectLicense = l.Text()
	}
	if cats := c.child("categories"); cats != nil {
		for _, cat := range cats.all("category") {
			if t := cat.Text(); t != "" {
				info.Categories = append(info.Categories, t)
			}
		}
	}
	for _, u := range c.all("url") {
		if t := u.Text(); t != "" {
			typ := u.attr["type"]
			if typ == "" {
				typ = "homepage"
			}
			info.URLs = append(info.URLs, URL{Type: typ, URL: t})
		}
	}
	if rs := c.child("releases"); rs != nil {
		info.Releases = releases(rs)
	}
	var values []keyValue
	for _, group := range []string{"custom", "metadata"} {
		for _, g := range c.all(group) {
			for _, v := range g.all("value") {
				values = append(values, keyValue{v.attr["key"], v.Text()})
			}
		}
	}
	info.Options, info.Gate = flatparkKeys(values)
	return info
}

// releases reads a <releases> list, newest first (AppStream: by timestamp,
// then by version).
func releases(rs *node) []Release {
	var out []Release
	for _, r := range rs.all("release") {
		rel := Release{Version: r.attr["version"], Type: r.attr["type"], Description: desc(r)}
		if ts, err := strconv.ParseInt(r.attr["timestamp"], 10, 64); err == nil && ts > 0 {
			rel.Timestamp = ts
		}
		if d := r.attr["date"]; d != "" {
			if t, ok := parseDate(d); ok {
				if rel.Timestamp == 0 {
					rel.Timestamp = t.Unix()
				}
			}
		}
		if rel.Timestamp > 0 {
			rel.Date = time.Unix(rel.Timestamp, 0).UTC().Format("2006-01-02")
		}
		if rel.Version == "" {
			continue
		}
		out = append(out, rel)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Timestamp != out[j].Timestamp && out[i].Timestamp != 0 && out[j].Timestamp != 0 {
			return out[i].Timestamp > out[j].Timestamp
		}
		return Vercmp(out[i].Version, out[j].Version) > 0
	})
	return out
}

func parseDate(s string) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
