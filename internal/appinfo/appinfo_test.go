package appinfo

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/flatpark/parkland/locales"
)

const fixtureMeta = `<?xml version="1.0" encoding="UTF-8"?>
<component type="desktop-application">
  <id>org.example.Fixture</id>
  <name>Fixture</name>
  <name xml:lang="zh_CN">夹具</name>
  <summary>Reads aloud</summary>
  <summary xml:lang="zh-Hans">朗读</summary>
  <developer id="org.example">
    <name>Example Devs</name>
    <name xml:lang="zh_CN">示例开发者</name>
  </developer>
  <project_license>MIT</project_license>
  <url type="homepage">https://example.org</url>
  <url type="bugtracker">https://example.org/issues</url>
  <url type="vcs-browser">https://example.org/src</url>
  <description>
    <p>First <em>paragraph</em> &amp; more.</p>
    <p xml:lang="zh_CN">第一段。</p>
    <ul>
      <li>One</li>
      <li xml:lang="zh_CN">一</li>
      <li>Two</li>
    </ul>
    <p>Run <code>flatpak override --user --socket=pulseaudio org.example.Fixture</code> to <script>alert(1)</script>hear it.</p>
  </description>
  <categories><category>Utility</category><category>Audio</category></categories>
  <releases>
    <release version="1.2" date="2026-10-01"><description><p>Older.</p></description></release>
    <release version="1.10" date="2026-11-01" type="stable">
      <description><p>Newest.</p><p xml:lang="zh_CN">最新。</p></description>
    </release>
  </releases>
  <custom>
    <value key="flathub::verification::verified">true</value>
    <value key="flatpark::option::speech">--socket=pulseaudio</value>
    <value key="flatpark::option::speech::title">Speech playback</value>
    <value key="flatpark::option::speech::title::zh_CN">朗读</value>
    <value key="flatpark::option::speech::help">Reads translations aloud.</value>
    <value key="flatpark::option::games">--filesystem=~/Games:ro --device=input</value>
    <value key="flatpark::option::games::title">Games folder</value>
    <value key="flatpark::option::bad">--socket=telepathy</value>
    <value key="flatpark::option::bad::title">Bad socket</value>
    <value key="flatpark::option::neg">--nosocket=x11</value>
    <value key="flatpark::option::neg::title">Negative</value>
    <value key="flatpark::option::notitle">--share=network</value>
    <value key="flatpark::option::Upper">--share=network</value>
    <value key="flatpark::option::Upper::title">Upper</value>
    <value key="flatpark::option::speech::icon">speaker</value>
    <value key="flatpark::future::thing">whatever</value>
    <value key="flatpark::gate::level">listed</value>
    <value key="flatpark::gate::forward">git gh</value>
    <value key="flatpark::gate::shims">a/b nvim</value>
    <value key="flatpark::gate::note">Extensions run git on the host.</value>
    <value key="flatpark::gate::note::zh_CN">扩展在宿主上运行 git。</value>
  </custom>
</component>
`

func writeMeta(t *testing.T, dir, rel, content string) string {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMetainfo(t *testing.T) {
	dir := t.TempDir()
	writeMeta(t, dir, "files/share/metainfo/org.example.Fixture.metainfo.xml", fixtureMeta)
	info, err := Load(dir, "org.example.Fixture")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(info.Name, Text{"en": "Fixture", "zh": "夹具"}) || !reflect.DeepEqual(info.Summary, Text{"en": "Reads aloud", "zh": "朗读"}) {
		t.Errorf("name/summary: %+v %+v", info.Name, info.Summary)
	}
	if info.Developer != "Example Devs" || info.ProjectLicense != "MIT" ||
		!reflect.DeepEqual(info.Categories, []string{"Utility", "Audio"}) {
		t.Errorf("developer/license/categories: %q %q %v", info.Developer, info.ProjectLicense, info.Categories)
	}
	wantEn := []Block{{Kind: "p", Text: "First paragraph & more."}, {Kind: "ul", Items: []string{"One", "Two"}},
		{Kind: "p", Text: "Run flatpak override --user --socket=pulseaudio org.example.Fixture to hear it."}}
	if !reflect.DeepEqual(info.Description["en"], wantEn) {
		t.Errorf("description en:\n%#v", info.Description["en"])
	}
	wantZh := []Block{{Kind: "p", Text: "第一段。"}, {Kind: "ul", Items: []string{"一"}}}
	if !reflect.DeepEqual(info.Description["zh"], wantZh) {
		t.Errorf("description zh:\n%#v", info.Description["zh"])
	}
	if len(info.URLs) != 3 || info.URLs[2] != (URL{"vcs-browser", "https://example.org/src"}) {
		t.Errorf("urls %v", info.URLs)
	}
	// Newest first, by date; 1.10 > 1.2.
	if len(info.Releases) != 2 || info.Version() != "1.10" || info.Releases[0].Date != "2026-11-01" ||
		info.Releases[0].Description["zh"][0].Text != "最新。" || info.Releases[1].Description["zh"] != nil {
		t.Errorf("releases %+v", info.Releases)
	}

	byslug := map[string]Option{}
	var slugs []string
	for _, o := range info.Options {
		byslug[o.Slug] = o
		slugs = append(slugs, o.Slug)
	}
	if !reflect.DeepEqual(slugs, []string{"speech", "games", "bad", "neg", "notitle", "Upper"}) {
		t.Errorf("options %v", slugs)
	}
	sp := byslug["speech"]
	if !sp.Valid || !reflect.DeepEqual(sp.Title, Text{"en": "Speech playback", "zh": "朗读"}) || !reflect.DeepEqual(sp.Help, Text{"en": "Reads translations aloud."}) ||
		!reflect.DeepEqual(sp.Flags, []string{"--socket=pulseaudio"}) {
		t.Errorf("speech %+v", sp)
	}
	// No ::title::zh_CN: there is no zh title (the page falls back to en).
	if g := byslug["games"]; !g.Valid || !reflect.DeepEqual(g.Title, Text{"en": "Games folder"}) || len(g.Flags) != 2 {
		t.Errorf("games %+v", g)
	}
	for slug, want := range map[string]string{"bad": "unknown socket type telepathy", "neg": "only flags that grant",
		"notitle": "no ::title", "Upper": "slug"} {
		if o := byslug[slug]; o.Valid || !strings.Contains(o.Error, want) {
			t.Errorf("%s: valid=%v error %q, want %q", slug, o.Valid, o.Error, want)
		}
	}
	s := info.Gate
	if s == nil || s.Level != "listed" || !reflect.DeepEqual(s.Forward, []string{"git", "gh"}) ||
		!reflect.DeepEqual(s.Shims, []string{"nvim"}) || len(s.Problems) != 1 ||
		!reflect.DeepEqual(s.Note, Text{"en": "Extensions run git on the host.", "zh": "扩展在宿主上运行 git。"}) {
		t.Errorf("gate %+v", s)
	}

	// Cached until the file changes.
	again, _ := Load(dir, "org.example.Fixture")
	if again != info {
		t.Error("not cached")
	}
	p := filepath.Join(dir, "files/share/metainfo/org.example.Fixture.metainfo.xml")
	os.WriteFile(p, []byte(strings.Replace(fixtureMeta, "<name>Fixture</name>", "<name>Fixture 2</name>", 1)), 0o644)
	future := time.Now().Add(time.Minute)
	os.Chtimes(p, future, future)
	if again, _ := Load(dir, "org.example.Fixture"); again.Name["en"] != "Fixture 2" {
		t.Errorf("not reread: %q", again.Name["en"])
	}
}

func TestFindOrder(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(dir, "org.example.None"); err != ErrNoMetainfo {
		t.Errorf("missing: %v", err)
	}
	min := func(name string) string {
		return `<component><id>org.example.Old</id><name>` + name + `</name><developer_name>Old Dev</developer_name></component>`
	}
	writeMeta(t, dir, "files/share/appdata/org.example.Old.appdata.xml", min("appdata"))
	if info, err := Load(dir, "org.example.Old"); err != nil || info.Name["en"] != "appdata" || info.Developer != "Old Dev" {
		t.Fatalf("old path: %+v %v", info, err)
	}
	writeMeta(t, dir, "files/share/metainfo/org.example.Old.metainfo.xml", min("files"))
	writeMeta(t, dir, "export/share/metainfo/org.example.Old.metainfo.xml", min("export"))
	if info, _ := Load(dir, "org.example.Old"); info.Name["en"] != "export" {
		t.Errorf("export first: %q", info.Name["en"])
	}
}

func TestCompiledDescription(t *testing.T) {
	// A catalogue gives one <description> per language.
	root, err := parseBytes([]byte(`<component><description><p>Hello</p></description>
<description xml:lang="de"><p>Hallo</p></description><description xml:lang="zh-Hans"><p>你好</p><ol><li>一</li></ol></description></component>`))
	if err != nil {
		t.Fatal(err)
	}
	d := desc(root.child("component"))
	if len(d["en"]) != 1 || d["en"][0].Text != "Hello" || len(d["zh"]) != 2 || d["zh"][0].Text != "你好" || d["zh"][1].Kind != "ol" {
		t.Errorf("%+v", d)
	}
}

func TestVercmp(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.0", "1.0", 0},
		{"1.0", "1.0.1", -1},
		{"1.10", "1.9", 1},
		{"001", "1", 0},
		{"1.0~rc1", "1.0", -1},
		{"1.0~rc1", "1.0~rc2", -1},
		{"1.0~~", "1.0~", -1},
		{"1.0^git1", "1.0", 1},
		{"1.0^git1", "1.0.1", -1},
		{"1.0a", "1.0", 1},
		{"1.0a", "1.0b", -1},
		{"1.0", "1.a", 1}, // a digit run is newer than a letter run
		{"2026.11.28", "2026.11.3", 1},
		{"0.6.77", "0.6.76", 1},
		{"1.0-2", "1.0-10", -1},
		{"v1.2", "v1.10", -1},
		{"1.0", "1_0", 0},
		{"", "1", -1},
	} {
		if got := Vercmp(c.a, c.b); got != c.want {
			t.Errorf("Vercmp(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := Vercmp(c.b, c.a); got != -c.want {
			t.Errorf("Vercmp(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

const catalogXML = `<?xml version="1.0" encoding="UTF-8"?>
<components version="0.8" origin="flatpak">
  <component type="desktop-application">
    <id>org.example.Other</id>
    <releases><release version="9" timestamp="1700000000"/></releases>
    <bundle type="flatpak">app/org.example.Other/x86_64/stable</bundle>
  </component>
  <component type="desktop-application">
    <id>org.example.Fixture.desktop</id>
    <description><p>has &lt;component&gt; text</p></description>
    <releases>
      <release type="stable" version="1.11" timestamp="1796169600">
        <description><p>Faster.</p><p xml:lang="zh_CN">更快。</p></description>
      </release>
      <release type="development" version="1.11~beta1" timestamp="1795824000"/>
      <release type="stable" version="1.10" timestamp="1795651200"/>
    </releases>
    <bundle type="flatpak" runtime="org.gnome.Platform/x86_64/51">app/org.example.Fixture/x86_64/stable</bundle>
  </component>
  <component type="runtime"><id>org.example.Platform</id><releases/></component>
</components>
`

func TestCatalog(t *testing.T) {
	inst := t.TempDir()
	dir := filepath.Join(inst, "appstream", "test", "x86_64", "active")
	os.MkdirAll(dir, 0o755)
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write([]byte(catalogXML))
	w.Close()
	os.WriteFile(filepath.Join(dir, "appstream.xml.gz"), gz.Bytes(), 0o644)
	p := CatalogPath(inst, "test", "x86_64")
	if !strings.HasSuffix(p, ".xml.gz") || CatalogPath(inst, "../x", "x86_64") != "" || CatalogPath(inst, "none", "x86_64") != "" {
		t.Fatalf("path %q", p)
	}
	check := func(c *Catalog) {
		t.Helper()
		if c.Components != 3 || !c.Has("org.example.Fixture") || !c.Has("org.example.Platform") {
			t.Fatalf("components %d", c.Components)
		}
		rs := c.Releases("org.example.Fixture", "stable")
		if len(rs) != 3 || rs[0].Version != "1.11" || rs[0].Description["zh"][0].Text != "更快。" || rs[1].Type != "development" {
			t.Fatalf("releases %+v", rs)
		}
		n := Newer(rs, "1.10")
		if len(n) != 2 || n[0].Version != "1.11" || n[1].Version != "1.11~beta1" {
			t.Errorf("newer %+v", n)
		}
		if Newer(rs, "1.11") != nil || Newer(rs, "") != nil {
			t.Error("nothing is newer")
		}
	}
	c, err := OpenCatalog(p)
	if err != nil {
		t.Fatal(err)
	}
	check(c)
	if c2, _ := OpenCatalog(p); c2 != c {
		t.Error("index not cached")
	}
	// The uncompressed copy is preferred, and a new file is a new index.
	os.WriteFile(filepath.Join(dir, "appstream.xml"), []byte(catalogXML), 0o644)
	p = CatalogPath(inst, "test", "x86_64")
	c3, err := OpenCatalog(p)
	if err != nil || c3 == c {
		t.Fatalf("xml: %v", err)
	}
	check(c3)
}

// TestHostCatalogs reads this machine's catalogues (read-only), to keep
// the stream reader honest on real files.
func TestHostCatalogs(t *testing.T) {
	if testing.Short() || os.Getenv("FPM_SKIP_HOST") != "" {
		t.Skip("host check skipped")
	}
	home, _ := os.UserHomeDir()
	ps, _ := filepath.Glob(filepath.Join(home, ".local/share/flatpak/appstream/*/*/active/appstream.xml*"))
	for _, p := range ps {
		start := time.Now()
		c, err := OpenCatalog(p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		t.Logf("%s: %d components in %v", p, c.Components, time.Since(start))
		if c.Components == 0 {
			t.Errorf("%s: no components", p)
		}
	}
}

// TestTextVariants: each supported UI language picks its own variant of a
// translated element by its fallback chain (pt-BR → pt_BR, pt-BR, pt); a
// new language file is all it takes.
func TestTextVariants(t *testing.T) {
	old := locales.Files
	defer func() { locales.Files = old }()
	locales.Files = fstest.MapFS{
		"pt-BR.js": &fstest.MapFile{Data: []byte("export const meta = { name: \"Português (Brasil)\" };\n")},
	}
	if got := pickText(map[string]string{"en": "Portable", "pt_BR": "Portátil", "pt": "Portátil (pt)"}); got["pt-BR"] != "Portátil" || got["en"] != "Portable" {
		t.Errorf("pt_BR variant: %+v", got)
	}
	if got := pickText(map[string]string{"en": "Portable", "pt": "Portátil (pt)"}); got["pt-BR"] != "Portátil (pt)" {
		t.Errorf("pt fallback: %+v", got)
	}
	if got := pickText(map[string]string{"en": "Portable"}); len(got) != 1 || got["pt-BR"] != "" {
		t.Errorf("missing translation: %+v", got)
	}
}

func TestMetainfoStaysInDeployment(t *testing.T) {
	deploy, outside := t.TempDir(), t.TempDir()
	const id = "org.example.Fixture"
	const content = "<component><id>" + id + "</id><name>Fixture</name></component>"
	name := "files/share/metainfo/" + id + ".metainfo.xml"
	writeMeta(t, outside, name, content)
	link := filepath.Join(deploy, name)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, name), link); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(deploy, id); err != ErrNoMetainfo {
		t.Fatalf("external metainfo: %v", err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	writeMeta(t, deploy, "files/share/local.xml", content)
	if err := os.Symlink("../local.xml", link); err != nil {
		t.Fatal(err)
	}
	if info, err := Load(deploy, id); err != nil || info.Name["en"] != "Fixture" {
		t.Fatalf("deployment-local metainfo: %+v, %v", info, err)
	}
}

func TestCatalogStaysInCheckout(t *testing.T) {
	inst, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(inst, "appstream", "test", "x86_64")
	writeMeta(t, dir, "checkout/unused.xml", catalogXML)
	writeMeta(t, outside, "appstream.xml", catalogXML)
	if err := os.Symlink("checkout", filepath.Join(dir, "active")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "appstream.xml"), filepath.Join(dir, "checkout", "appstream.xml")); err != nil {
		t.Fatal(err)
	}
	if path := CatalogPath(inst, "test", "x86_64"); path != "" {
		t.Errorf("external catalogue selected: %q", path)
	}
	path := filepath.Join(dir, "active", "appstream.xml")
	if _, err := OpenCatalog(path); err == nil {
		t.Error("external catalogue opened")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "checkout", "unused.xml"), path); err != nil {
		t.Fatal(err)
	}
	if got := CatalogPath(inst, "test", "x86_64"); got != path {
		t.Errorf("active catalogue: %q, want %q", got, path)
	}
	if cat, err := OpenCatalog(path); err != nil || cat.Components != 3 {
		t.Fatalf("active catalogue: %+v, %v", cat, err)
	}
}
