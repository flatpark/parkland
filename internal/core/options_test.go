package core

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/flatpark/manager/internal/flatpaktest"
)

const optID = "org.example.Options"
const optKey = "user/" + optID

const optMeta = `[Application]
name=org.example.Options
runtime=org.freedesktop.Platform/x86_64/26.08

[Context]
sockets=wayland;
`

// optMetainfo is the fixture app's metainfo: suggestions of every kind
// the tests need, and the spawn suggestion.
const optMetainfo = `<?xml version="1.0" encoding="UTF-8"?>
<component type="desktop-application">
  <id>org.example.Options</id>
  <name>Options Fixture</name>
  <name xml:lang="zh_CN">建议权限夹具</name>
  <summary>An app with FlatPark suggestions</summary>
  <developer><name>FlatPark Tests</name></developer>
  <project_license>MIT</project_license>
  <url type="homepage">https://example.org/options</url>
  <url type="bugtracker">https://example.org/options/issues</url>
  <url type="donation">https://example.org/donate</url>
  <description>
    <p>A fixture app that suggests optional permissions.</p>
    <p xml:lang="zh_CN">一个带可选权限建议的夹具应用。</p>
    <ul><li>Speech</li><li>Games</li></ul>
  </description>
  <categories><category>Utility</category></categories>
  <releases>
    <release version="1.2.0" date="2026-11-20"><description><p>Games folder support.</p><p xml:lang="zh_CN">支持游戏目录。</p></description></release>
    <release version="1.1.0" date="2026-10-01"><description><p>Speech playback.</p></description></release>
    <release version="1.0.0" date="2026-09-01"/>
  </releases>
  <custom>
    <value key="flatpark::option::speech">--socket=pulseaudio</value>
    <value key="flatpark::option::speech::title">Speech playback</value>
    <value key="flatpark::option::speech::title::zh_CN">朗读</value>
    <value key="flatpark::option::speech::help">Reads translations aloud through the system's sound server.</value>
    <value key="flatpark::option::speech::help::zh_CN">用系统的声音服务朗读译文。</value>
    <value key="flatpark::option::games">--filesystem=~/Games:ro --device=input</value>
    <value key="flatpark::option::games::title">Games folder and controllers</value>
    <value key="flatpark::option::net">--share=network</value>
    <value key="flatpark::option::net::title">Network</value>
    <value key="flatpark::option::net::title::zh_CN">网络</value>
    <value key="flatpark::option::print">--share=network --socket=cups</value>
    <value key="flatpark::option::print::title">Network printers</value>
    <value key="flatpark::option::broken">--socket=telepathy</value>
    <value key="flatpark::option::broken::title">Broken</value>
    <value key="flatpark::unknown::key">ignored</value>
    <value key="flatpark::spawn::level">listed</value>
    <value key="flatpark::spawn::forward">git gh</value>
    <value key="flatpark::spawn::note">Extensions run git through the host.</value>
  </custom>
</component>
`

func optFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.fp.Install(t, flatpaktest.App{ID: optID, Metadata: optMeta,
		Desktop: "[Desktop Entry]\nType=Application\nName=Options Fixture\nIcon=" + optID + "\n",
		Files:   map[string]string{"files/share/metainfo/" + optID + ".metainfo.xml": optMetainfo}}, false)
	// The network comes from the user's global override, a layer below.
	f.fp.Override(t, false, "", nil, "--share=network")
	f.m.Rescan()
	return f
}

func states(d *Detail) map[string]string {
	out := map[string]string{}
	for _, o := range d.Options {
		out[o.Slug] = o.State
	}
	return out
}

func option(d *Detail, slug string) OptionRow {
	for _, o := range d.Options {
		if o.Slug == slug {
			return o
		}
	}
	return OptionRow{}
}

func TestOptions(t *testing.T) {
	f := optFixture(t)
	over := f.fp.OverridePath(optID, false)
	d, err := f.m.Detail(optKey)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"speech": "off", "games": "off", "net": "on", "print": "partial", "broken": ""}
	if got := states(d); !mapsEqual(got, want) {
		t.Fatalf("states %v, want %v", got, want)
	}
	if b := option(d, "broken"); b.Valid || !strings.Contains(b.Error, "telepathy") {
		t.Errorf("broken %+v", b)
	}
	if n := option(d, "net"); n.Flags[0].Source != "user-global" || !n.Flags[0].Below || n.CanTurnOff {
		t.Errorf("net %+v", n)
	}
	if p := option(d, "print"); p.Flags[1].Flag != "--socket=cups" || p.Flags[1].On || !p.Flags[0].On {
		t.Errorf("print flags %+v", p.Flags)
	}
	if !d.App.HasOptions || d.App.Developer != "FlatPark Tests" || d.App.Version != "1.2.0" {
		t.Errorf("row %+v", d.App)
	}
	if d.Spawn != nil {
		t.Error("no spawn extension, no panel")
	}

	// On: the flag goes into the user override, as flatpak override writes it.
	d, err = f.m.SetOption(optKey, "speech", true, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, d, false)
	if s := option(d, "speech"); s.State != "on" || s.Flags[0].Source != "user-app" || !s.CanTurnOff {
		t.Errorf("speech on: %+v", s)
	}
	data, _ := os.ReadFile(over)
	if wantFile := f.fp.Override(t, false, optID, nil, "--socket=pulseaudio"); string(data) != string(wantFile) {
		t.Errorf("override\n%s\nflatpak writes\n%s", data, wantFile)
	}
	d, _ = f.m.Detail(optKey)

	// Off: the entry is deleted again (no --nosocket).
	d, err = f.m.SetOption(optKey, "speech", false, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, d, false)
	data, _ = os.ReadFile(over)
	if option(d, "speech").State != "off" || strings.Contains(string(data), "pulseaudio") {
		t.Errorf("speech off: %s", data)
	}

	// Two flags at once; a wider grant made by hand still counts as on.
	d, err = f.m.SetOption(optKey, "games", true, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, d, false)
	data, _ = os.ReadFile(over)
	if option(d, "games").State != "on" || !strings.Contains(string(data), "filesystems=~/Games:ro;") || !strings.Contains(string(data), "devices=input;") {
		t.Errorf("games on: %s", data)
	}
	f.fp.Override(t, false, optID, data, "--filesystem=~/Games")
	d, _ = f.m.Detail(optKey)
	if option(d, "games").State != "on" {
		t.Errorf("rw covers ro: %+v", option(d, "games"))
	}
	d, err = f.m.SetOption(optKey, "games", false, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, d, false)
	if option(d, "games").State != "off" {
		t.Errorf("games off: %+v", option(d, "games"))
	}

	// Partial: on adds only what is missing; off deletes only that, and the
	// global override's network stays.
	d, err = f.m.SetOption(optKey, "print", true, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, d, false)
	data, _ = os.ReadFile(over)
	if option(d, "print").State != "on" || strings.Contains(string(data), "network") || !strings.Contains(string(data), "cups") {
		t.Errorf("print on: %s", data)
	}
	d, err = f.m.SetOption(optKey, "print", false, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, d, false)
	if option(d, "print").State != "partial" {
		t.Errorf("print off: %+v", option(d, "print"))
	}

	// Given below: cannot be turned off here, nothing is written.
	before, _ := os.ReadFile(over)
	d2, err := f.m.SetOption(optKey, "net", false, d.Revision)
	if !errors.Is(err, ErrProvidedBelow) || d2 == nil || option(d2, "net").State != "on" {
		t.Errorf("net off: %v", err)
	}
	if after, _ := os.ReadFile(over); string(after) != string(before) {
		t.Error("net off wrote the override")
	}

	// Stale page, invalid suggestion, unknown slug.
	f.fp.Override(t, false, optID, before, "--socket=x11")
	if _, err := f.m.SetOption(optKey, "speech", true, d.Revision); !errors.Is(err, ErrConflict) {
		t.Errorf("stale page: %v", err)
	}
	d, _ = f.m.Detail(optKey)
	if _, err := f.m.SetOption(optKey, "broken", true, d.Revision); err == nil || !strings.Contains(err.Error(), "telepathy") {
		t.Errorf("broken: %v", err)
	}
	if _, err := f.m.SetOption(optKey, "nope", true, d.Revision); err == nil {
		t.Error("unknown slug")
	}
	writeDumps(t, f.m, optKey, GlobalKey)
}

func TestAbout(t *testing.T) {
	f := optFixture(t)
	d, err := f.m.Detail(optKey)
	if err != nil {
		t.Fatal(err)
	}
	a := d.About
	if a == nil || a.Name.Zh != "建议权限夹具" || a.Version != "1.2.0" || len(a.Releases) != 3 || len(a.URLs) != 3 ||
		a.Ref != "app/"+optID+"/x86_64/stable" || a.Origin != "test" || a.Installation != "user" ||
		a.RunCommand != "flatpak run "+optID || len(a.Commit) != 12 || a.Installed == "" {
		t.Errorf("about %+v", a)
	}
	// No catalogue for the test remote; one with a newer release shows it.
	if a.Catalog != "" || a.Newer != nil {
		t.Errorf("catalogue %q %v", a.Catalog, a.Newer)
	}
	dir := f.fp.UserDir + "/appstream/test/x86_64/active"
	os.MkdirAll(dir, 0o755)
	os.WriteFile(dir+"/appstream.xml", []byte(`<components><component><id>`+optID+`</id><releases>
<release version="1.3.0" timestamp="1796169600"><description><p>Printers.</p></description></release>
<release version="1.2.0" timestamp="1795651200"/></releases>
<bundle type="flatpak">app/`+optID+`/x86_64/stable</bundle></component></components>`), 0o644)
	d, _ = f.m.Detail(optKey)
	if a := d.About; len(a.Newer) != 1 || a.Newer[0].Version != "1.3.0" || a.Newer[0].Description.En[0].Text != "Printers." {
		t.Errorf("newer %+v", a.Newer)
	}
	writeDumps(t, f.m, optKey)
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}
