package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/perms"
	"github.com/flatpark/parkland/internal/portal"
	"github.com/flatpark/parkland/internal/spawnpayload"
)

const plainMeta = `[Application]
name=org.example.Plain
runtime=org.freedesktop.Platform/x86_64/26.08

[Context]
shared=network;ipc;
sockets=x11;wayland;fallback-x11;pulseaudio;
devices=dri;
filesystems=xdg-download;~/Games:ro;
persistent=.plain;

[Session Bus Policy]
org.kde.StatusNotifierWatcher=talk

[Environment]
PLAIN=1
`

const spawnMeta = `[Application]
name=org.example.Spawned
runtime=org.freedesktop.Platform/x86_64/26.08

[Context]
sockets=wayland;
filesystems=home;

[Session Bus Policy]
org.freedesktop.Flatpak=talk
`

// spawnMetainfo carries the packager's flatpark-spawn suggestion.
const spawnMetainfo = `<component type="desktop-application"><id>org.example.Spawned</id><name>Spawned</name>
<summary>An editor that runs tools on the host</summary>
<custom>
  <value key="flatpark::spawn::level">listed</value>
  <value key="flatpark::spawn::forward">git gh node</value>
  <value key="flatpark::spawn::shims">nvim</value>
  <value key="flatpark::spawn::note">Extensions run git through the host so credential helpers work.</value>
  <value key="flatpark::spawn::note::zh_CN">扩展经宿主运行 git, 凭据助手才能用。</value>
</custom></component>`

const sysMeta = `[Application]
name=org.example.Sys
runtime=org.freedesktop.Platform/x86_64/26.08

[Context]
sockets=x11;
`

type mapStore struct {
	m map[string]map[string][]string
}

func (s *mapStore) All() (map[string]map[string][]string, error) { return s.m, nil }
func (s *mapStore) Set(app, id, v string) error {
	p, _ := portal.Lookup(id)
	if s.m[id] == nil {
		s.m[id] = map[string][]string{}
	}
	switch {
	case v == portal.Unset:
		delete(s.m[id], app)
	case p.Location && v == portal.Yes:
		s.m[id][app] = []string{"EXACT", "0"}
	default:
		s.m[id][app] = []string{v}
	}
	return nil
}

// testPayload is the version of the fixture's payload.
const testPayload = "0.4.0"

type fixture struct {
	fp    *flatpaktest.Env
	p     *Parkland
	spawn spawnconf.Paths
	store *mapStore
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	flatpaktest.Skip(t)
	fp := flatpaktest.New(t)
	fp.Install(t, flatpaktest.App{ID: "org.example.Plain", Metadata: plainMeta,
		Desktop: "[Desktop Entry]\nType=Application\nName=Plain App\nName[zh_CN]=普通应用\nIcon=org.example.Plain\n"}, false)
	fp.Install(t, flatpaktest.App{ID: "org.example.Spawned", Metadata: spawnMeta,
		Files: map[string]string{"files/share/metainfo/org.example.Spawned.metainfo.xml": spawnMetainfo}}, false)
	fp.Install(t, flatpaktest.App{ID: "org.example.Sys", Metadata: sysMeta}, true)
	env := map[string]string{}
	for _, kv := range fp.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	// flatpark-spawn's ROOT of the test, never the user's.
	spawn := spawnconf.PathsIn(filepath.Join(fp.Root, "spawn-root"))
	store := &mapStore{m: map[string]map[string][]string{}}
	p := New(Options{
		Env:            installs.Env{Getenv: func(k string) string { return env[k] }, Home: fp.Home},
		FlatpakVersion: "1.18.6", Portals: store, SpawnRoot: spawn.Root, SpawnPayload: spawnpayload.Fake(testPayload),
		Languages: []string{"zh_CN", "zh", "C"},
	})
	return &fixture{fp: fp, p: p, spawn: spawn, store: store}
}

// check compares a page's effective permissions with flatpak's.
func (f *fixture) check(t *testing.T, d *Detail, system bool) {
	t.Helper()
	want := string(f.fp.ShowPermissions(t, system, d.App.ID))
	if d.Effective != want {
		t.Errorf("%s: effective permissions differ from flatpak info\n--- ours\n%s--- flatpak\n%s", d.Key, d.Effective, want)
	}
}

func findRow(d *Detail, entry string) *Row {
	for gi := range d.Groups {
		for ri := range d.Groups[gi].Rows {
			if d.Groups[gi].Rows[ri].Entry == entry {
				return &d.Groups[gi].Rows[ri]
			}
		}
	}
	return nil
}

func findValue(d *Detail, entry, name string) *Value {
	r := findRow(d, entry)
	if r == nil {
		return nil
	}
	for i := range r.Values {
		if r.Values[i].Name == name {
			return &r.Values[i]
		}
	}
	return nil
}

func TestList(t *testing.T) {
	f := newFixture(t)
	rows := f.p.List()
	var keys []string
	for _, r := range rows {
		keys = append(keys, r.Key)
	}
	want := []string{"user/org.example.Plain", "user/org.example.Spawned", "system/org.example.Sys", "user/org.example.Sys"}
	slices.Sort(keys)
	slices.Sort(want)
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("rows %v, want %v", keys, want)
	}
	for _, r := range rows {
		switch r.Key {
		case "user/org.example.Plain":
			if r.Name != "普通应用" {
				t.Errorf("name %q", r.Name)
			}
			if r.Spawn || r.HasOverride {
				t.Errorf("plain: %+v", r)
			}
		case "user/org.example.Spawned":
			// Switched off until the user switches it on.
			if r.Spawn || r.SpawnLevel != "" || r.SpawnActive {
				t.Errorf("spawned: %+v", r)
			}
		}
		if r.Origin == "" {
			t.Errorf("%s: no origin", r.Key)
		}
	}
	if f.p.Resolve("org.example.Sys") != "user/org.example.Sys" {
		t.Errorf("an app id resolves to %q, want the user installation first", f.p.Resolve("org.example.Sys"))
	}
}

func TestIsFlatPark(t *testing.T) {
	for _, c := range []struct {
		origin, url string
		want        bool
	}{
		{"flatpark", "", true},
		{"flatpark-pr12", "", true},
		{"fp", "https://dl.flatpark.org/", true},
		{"mine", "https://test.flatpark.org/pr/3/", true},
		{"flathub", "https://dl.flathub.org/repo/", false},
		{"evil", "https://flatpark.org.example.com/", false},
		{"flatparkish", "", false},
	} {
		if got := IsFlatPark(c.origin, c.url); got != c.want {
			t.Errorf("IsFlatPark(%q, %q) = %v", c.origin, c.url, got)
		}
	}
}

func TestEditsMatchFlatpak(t *testing.T) {
	f := newFixture(t)
	key := "user/org.example.Plain"
	d, err := f.p.Detail(key)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, d, false)
	if r := findRow(d, "socket:x11"); r == nil || !r.On || r.Prov.Origin != "manifest" {
		t.Fatalf("x11 row: %+v", r)
	}
	if r := findRow(d, "socket:inherit-wayland-socket"); r.Supported != true {
		t.Errorf("inherit-wayland-socket unsupported on 1.18.6")
	}

	apply := func(e Edit) *Detail {
		t.Helper()
		e.Revision = d.Revision
		nd, err := f.p.Apply(key, e)
		if err != nil {
			t.Fatalf("%+v: %v", e, err)
		}
		f.check(t, nd, false)
		d = nd
		return nd
	}

	// x11 off: fallback-x11 goes with it (flatpak resets it with x11).
	apply(Edit{Op: "toggle", Entry: "socket:x11", On: false})
	if r := findRow(d, "socket:x11"); r.On || r.Prov.Origin != "user-revoked" || !r.Prov.Differs {
		t.Errorf("x11 after off: %+v", r.Prov)
	}
	if !d.HasOverride {
		t.Error("no override after an edit")
	}
	// Back on: the override's entry is dropped, the manifest shows again.
	apply(Edit{Op: "toggle", Entry: "socket:x11", On: true})
	if r := findRow(d, "socket:x11"); !r.On || r.Prov.Origin != "manifest" {
		t.Errorf("x11 back on: %+v", r.Prov)
	}

	apply(Edit{Op: "toggle", Entry: "filesystem:home", On: true})
	if r := findRow(d, "filesystem:home"); !r.On || r.Prov.Origin != "user-added" {
		t.Errorf("home: %+v", r)
	}
	apply(Edit{Op: "add", Entry: "filesystem:other", Value: "~/Music:ro"})
	if v := findValue(d, "filesystem:other", "~/Music"); v == nil || v.State != "ro" || v.Action != "revert" {
		t.Errorf("~/Music: %+v", v)
	}
	apply(Edit{Op: "set", Entry: "filesystem:other", Name: "~/Music", Value: "create"})
	if v := findValue(d, "filesystem:other", "~/Music"); v.State != "create" {
		t.Errorf("~/Music mode: %+v", v)
	}
	// Revoke what the manifest grants, then restore it.
	if v := findValue(d, "filesystem:other", "xdg-download"); v == nil || v.Action != "revoke" {
		t.Fatalf("xdg-download: %+v", v)
	}
	apply(Edit{Op: "revoke", Entry: "filesystem:other", Name: "xdg-download"})
	if v := findValue(d, "filesystem:other", "xdg-download"); !v.Revoked || v.Display != "!xdg-download" || v.Action != "revert" {
		t.Errorf("revoked xdg-download: %+v", v)
	}
	apply(Edit{Op: "revert", Entry: "filesystem:other", Name: "xdg-download"})
	if v := findValue(d, "filesystem:other", "xdg-download"); v.Revoked || v.Prov.Origin != "manifest" {
		t.Errorf("restored xdg-download: %+v", v)
	}
	apply(Edit{Op: "add", Entry: "environment", Value: "FOO=bar baz"})
	apply(Edit{Op: "revoke", Entry: "environment", Name: "PLAIN"})
	if v := findValue(d, "environment", "PLAIN"); !v.Revoked {
		t.Errorf("PLAIN: %+v", v)
	}
	apply(Edit{Op: "add", Entry: "session-bus", Value: "org.example.Svc", Policy: "own"})
	apply(Edit{Op: "revoke", Entry: "session-bus", Name: "org.kde.StatusNotifierWatcher"})
	apply(Edit{Op: "add", Entry: "system-bus", Value: "org.freedesktop.UPower"})
	apply(Edit{Op: "add", Entry: "usb:enumerable", Value: "vnd:12AB"})
	if v := findValue(d, "usb:enumerable", "vnd:12ab"); v == nil {
		t.Errorf("USB query not canonical: %+v", findRow(d, "usb:enumerable").Values)
	}
	apply(Edit{Op: "add", Entry: "persistent", Value: ".more"})
	if v := findValue(d, "persistent", ".plain"); v == nil || v.ReadOnly != "union" || v.Action != "" {
		t.Errorf("manifest persistent path not read-only: %+v", v)
	}
	apply(Edit{Op: "toggle", Entry: "filesystem:host-reset", On: true})
	if v := findValue(d, "filesystem:other", "xdg-download"); v != nil && !v.Revoked {
		t.Errorf("host:reset kept xdg-download: %+v", v)
	}
	apply(Edit{Op: "toggle", Entry: "filesystem:host-reset", On: false})
	apply(Edit{Op: "toggle", Entry: "device:kvm", On: true})
	apply(Edit{Op: "toggle", Entry: "share:network", On: false})

	// Refused: the page shows the disk's state with the error.
	if _, err := f.p.Apply(key, Edit{Op: "revoke", Entry: "persistent", Name: ".plain", Revision: d.Revision}); err == nil {
		t.Error("revoking a manifest persistent path succeeded")
	} else {
		var ee *EditError
		if !errors.As(err, &ee) || ee.Detail == nil {
			t.Errorf("error without a page: %v", err)
		}
	}
	if _, err := f.p.Apply(key, Edit{Op: "add", Entry: "filesystem:other", Value: "../x", Revision: d.Revision}); err == nil {
		t.Error("invalid path accepted")
	}

	d, err = f.p.Reset(key)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, d, false)
	if d.HasOverride {
		t.Error("override left after reset")
	}
}

func TestSystemAppAndGlobal(t *testing.T) {
	f := newFixture(t)
	f.fp.Override(t, true, "org.example.Sys", nil, "--socket=cups")
	f.fp.Override(t, true, "", nil, "--filesystem=xdg-documents")
	f.p.Rescan()
	d, err := f.p.Detail("system/org.example.Sys")
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, d, true)
	if r := findRow(d, "socket:cups"); !r.On || r.Prov.Origin != "system" {
		t.Errorf("cups from the system override: %+v", r.Prov)
	}
	if !d.SystemOverride {
		t.Error("system override not flagged")
	}
	nd, err := f.p.Apply(d.Key, Edit{Op: "toggle", Entry: "socket:cups", On: false, Revision: d.Revision})
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, nd, true)
	if data, _ := os.ReadFile(f.fp.OverridePath("org.example.Sys", true)); !strings.Contains(string(data), "cups") {
		t.Error("the system override was touched")
	}

	g, err := f.p.Detail(GlobalKey)
	if err != nil {
		t.Fatal(err)
	}
	if !g.System.Exists || findValue(&Detail{Groups: g.System.Groups}, "filesystem:other", "xdg-documents") == nil {
		t.Errorf("system global not shown: %+v", g.System)
	}
	g, err = f.p.Apply(GlobalKey, Edit{Op: "toggle", Entry: "device:dri", On: true, Revision: g.Revision})
	if err != nil {
		t.Fatal(err)
	}
	want := f.fp.Override(t, false, "", nil, "--device=dri")
	got, _ := os.ReadFile(f.p.Paths().UserAppOverridePath(""))
	if string(got) != string(want) {
		t.Errorf("global override\n%s\nflatpak writes\n%s", got, want)
	}
	// The user's global override reaches every app.
	pd, _ := f.p.Detail("user/org.example.Plain")
	if r := findRow(pd, "device:dri"); r.Prov.Source != "manifest" {
		t.Logf("dri source %q", r.Prov.Source)
	}
	f.check(t, pd, false)
}

// The other-files row completes flatpak's xdg-* names with where they
// point on the host; a user directory that is not set is left out.
func TestFsSuggest(t *testing.T) {
	f := newFixture(t)
	suggest := func(d *Detail) map[string]string {
		out := map[string]string{}
		for _, s := range findRow(d, "filesystem:other").Suggest {
			out[s.Name] = s.Path
		}
		return out
	}
	d, _ := f.p.Detail("user/org.example.Plain")
	got := suggest(d)
	// No user-dirs.dirs: the default names.
	want := map[string]string{
		"xdg-desktop": "~/Desktop", "xdg-documents": "~/Documents", "xdg-download": "~/Downloads",
		"xdg-music": "~/Music", "xdg-pictures": "~/Pictures", "xdg-public-share": "~/Public",
		"xdg-templates": "~/Templates", "xdg-videos": "~/Videos",
		"xdg-data": "~/.local/share", "xdg-cache": "~/.cache", "xdg-config": "~/.config",
		"xdg-run/": f.fp.RunDir + "/…",
		"home":     "~", "host": "/", "host-os": "/usr", "host-etc": "/etc", "host-root": "/",
		"~/": f.fp.Home, "/": "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("suggest %v, want %v", got, want)
	}
	r := findRow(d, "filesystem:other")
	var names []string
	for _, s := range r.Suggest {
		names = append(names, s.Name)
	}
	if strings.Join(names, " ") != "xdg-desktop xdg-documents xdg-download xdg-music xdg-pictures xdg-public-share xdg-templates xdg-videos xdg-data xdg-cache xdg-config xdg-run/ home host host-os host-etc host-root ~/ /" {
		t.Errorf("order %v", names)
	}
	if s := r.Suggest[len(r.Suggest)-7]; s.Name != "home" || s.Label == nil || *s.Label != "All user files" {
		t.Errorf("home %+v", s)
	}
	// Each flatpak takes as an override ("/" only starts a path: flatpak
	// wants host for it).
	for _, n := range names[:len(names)-1] {
		v := n
		if strings.HasSuffix(v, "/") && v != "~/" && v != "/" {
			v += "sub"
		}
		f.fp.Override(t, false, "org.example.Plain", nil, "--filesystem="+v+":ro")
	}
	// A flatpak older than host-root (1.17) is not offered it.
	f.p.version = "1.16.0"
	if got := suggest(f.detail(t, "user/org.example.Plain")); got["host-os"] != "/usr" || got["host-root"] != "" {
		t.Errorf("1.16 %v", got)
	} else if _, ok := got["host-root"]; ok {
		t.Errorf("1.16 offers host-root")
	}
	f.p.version = "1.18.6"

	put(t, f.fp.Home, map[string]string{".config/user-dirs.dirs": "XDG_DOWNLOAD_DIR=\"$HOME/下载\"\nXDG_MUSIC_DIR=\"$HOME\"\n"})
	d, _ = f.p.Detail("user/org.example.Plain")
	got = suggest(d)
	if got["xdg-download"] != "~/下载" {
		t.Errorf("xdg-download %q", got["xdg-download"])
	}
	if _, ok := got["xdg-music"]; ok {
		t.Errorf("xdg-music is the home directory, still suggested")
	}
	if got["xdg-config"] != "~/.config" {
		t.Errorf("xdg-config %q", got["xdg-config"])
	}

	// The global page completes too; the system's (read only) does not.
	g, _ := f.p.Detail(GlobalKey)
	if got := suggest(g); got["xdg-download"] != "~/下载" {
		t.Errorf("global suggest %v", got)
	}
	for _, grp := range g.System.Groups {
		for _, r := range grp.Rows {
			if len(r.Suggest) > 0 {
				t.Errorf("system row %s suggests %v", r.Entry, r.Suggest)
			}
		}
	}
}

// The bus rows complete common names, leaving out those already listed;
// every one is a name flatpak takes.
func TestBusSuggest(t *testing.T) {
	f := newFixture(t)
	f.fp.Override(t, false, "org.example.Plain", nil, "--talk-name=org.freedesktop.Notifications")
	d := f.detail(t, "user/org.example.Plain")
	for entry, common := range busCommon {
		r := findRow(d, entry)
		var names, want []string
		for _, s := range r.Suggest {
			names = append(names, s.Name)
			if err := perms.VerifyDBusName(s.Name); err != nil {
				t.Errorf("%s: %v", s.Name, err)
			}
		}
		for _, n := range common {
			if !slices.ContainsFunc(r.Values, func(v Value) bool { return v.Name == n }) {
				want = append(want, n)
			}
		}
		if !reflect.DeepEqual(names, want) || len(want) == 0 {
			t.Errorf("%s %v, want %v", entry, names, want)
		}
	}
	if slices.ContainsFunc(findRow(d, "session-bus").Suggest, func(s Suggestion) bool { return s.Name == "org.freedesktop.Notifications" }) {
		t.Errorf("Notifications, already granted, still suggested")
	}
}

// In a sandbox the app's own user-dirs.dirs is flatpak's partial copy
// (only DOWNLOAD here): the directories it leaves out are guessed, not
// dropped; the host's own file wins when it can be read.
func TestSandboxUserDirs(t *testing.T) {
	f := newFixture(t)
	appCfg := filepath.Join(f.fp.Root, "appcfg")
	put(t, appCfg, map[string]string{"user-dirs.dirs": "XDG_DOWNLOAD_DIR=\"" + f.fp.Home + "/下载\"\n"})
	hostCfg := filepath.Join(f.fp.Root, "hostcfg")
	env := map[string]string{"XDG_CONFIG_HOME": appCfg, "HOST_XDG_CONFIG_HOME": hostCfg}
	p := New(Options{Env: installs.Env{Getenv: func(k string) string { return env[k] }, Home: f.fp.Home, InSandbox: true},
		FlatpakVersion: "1.18.6", Portals: f.store, SpawnRoot: f.spawn.Root, SpawnPayload: spawnpayload.Fake(testPayload)})
	h := p.host()
	if !h.UserDirsPartial {
		t.Fatalf("app copy not partial: %+v", h)
	}
	if r := h.Resolve("xdg-download"); r.Path != filepath.Join(f.fp.Home, "下载") || r.Guessed {
		t.Errorf("download %+v", r)
	}
	if r := h.Resolve("xdg-pictures/x"); r.Path != filepath.Join(f.fp.Home, "Pictures", "x") || !r.Guessed || r.Unset {
		t.Errorf("pictures %+v", r)
	}
	g, _ := p.Detail(GlobalKey)
	var names []string
	for _, s := range findRow(g, "filesystem:other").Suggest {
		names = append(names, s.Name)
	}
	if !slices.Contains(names, "xdg-pictures") || !slices.Contains(names, "xdg-music") {
		t.Errorf("suggest %v", names)
	}
	// The host's file, when readable, is the whole truth.
	put(t, hostCfg, map[string]string{"user-dirs.dirs": "XDG_PICTURES_DIR=\"$HOME/图片\"\n"})
	h = p.host()
	if h.UserDirsPartial || h.Resolve("xdg-pictures").Path != filepath.Join(f.fp.Home, "图片") || !h.Resolve("xdg-music").Unset {
		t.Errorf("host file %+v", h)
	}
}

func (f *fixture) detail(t *testing.T, key string) *Detail {
	t.Helper()
	d, err := f.p.Detail(key)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// A typed path completes with the entries of its directory on the host.
func TestListPath(t *testing.T) {
	f := newFixture(t)
	put(t, f.fp.Home, map[string]string{
		"Games/save.dat": "s", "Games/b/x": "x", "Games/A/x": "x", "Games/.hidden/x": "x",
		".config/MyApp/c": "c", "Downloads/sub/x": "x",
	})
	os.Symlink(filepath.Join(f.fp.Home, "Games", "A"), filepath.Join(f.fp.Home, "Games", "link"))
	games := []string{".hidden/", "A/", "b/", "link/", "save.dat"}
	for _, dir := range []string{"~/Games/", "home/Games/", f.fp.Home + "/Games/", "~/Games//"} {
		if l := f.p.ListPath(dir); !reflect.DeepEqual(l.Entries, games) || l.Reason != "" {
			t.Errorf("%s: %+v", dir, l)
		}
	}
	if l := f.p.ListPath("xdg-config/"); !slices.Contains(l.Entries, "MyApp/") {
		t.Errorf("xdg-config: %+v", l)
	}
	if l := f.p.ListPath("xdg-download/"); !reflect.DeepEqual(l.Entries, []string{"sub/"}) {
		t.Errorf("xdg-download (the default name): %+v", l)
	}
	for _, dir := range []string{"~/Nope/", "host/", "xdg-nope/", "~/Games", "~/Games/save.dat/"} {
		if l := f.p.ListPath(dir); l.Entries != nil || l.Reason == "" {
			t.Errorf("%s: %+v", dir, l)
		}
	}

	// In a sandbox the host's directories come through the management
	// mode, with find on the host.
	p, ran := sandboxed(t, f, infoWithout, 0)
	if l := p.ListPath("~/Games/"); l.Reason != "management" || len(*ran) != 0 {
		t.Errorf("no management: %+v %v", l, *ran)
	}
	p, ran = sandboxed(t, f, infoWith, 0)
	p.run = func(ctx context.Context, argv []string) (string, int, error) {
		*ran = append(*ran, argv)
		return "d/Music\x00f/a.txt\x00l/broken\x00d/.cfg\x00", 0, nil
	}
	l := p.ListPath("~/")
	if !reflect.DeepEqual(l.Entries, []string{".cfg/", "Music/", "a.txt", "broken"}) {
		t.Errorf("host list %+v", l)
	}
	if len(*ran) != 1 || (*ran)[0][0] != "flatpak-spawn" || (*ran)[0][len((*ran)[0])-1] != f.fp.Home {
		t.Errorf("ran %v", *ran)
	}
	p.run = func(ctx context.Context, argv []string) (string, int, error) { return "", 3, nil }
	if l := p.ListPath("/nope/"); l.Reason != "missing" {
		t.Errorf("host missing %+v", l)
	}
}

func TestAddDirSlash(t *testing.T) {
	for in, want := range map[string]string{
		"~/Games/": "--filesystem=~/Games", "xdg-config/MyApp//": "--filesystem=xdg-config/MyApp",
		"~/": "--filesystem=~/", "/": "--filesystem=/", "xdg-run/": "--filesystem=xdg-run/",
		"!/mnt/x/": "--nofilesystem=/mnt/x", "~/a/:ro": "--filesystem=~/a/:ro",
	} {
		if got, _ := AddFlag("filesystem:other", in, ""); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestConflict(t *testing.T) {
	f := newFixture(t)
	key := "user/org.example.Plain"
	d, _ := f.p.Detail(key)
	if ch := f.p.Changed(key); len(ch) != 0 {
		t.Errorf("changed before anything happened: %v", ch)
	}
	// Someone runs flatpak override meanwhile.
	f.fp.Override(t, false, "org.example.Plain", nil, "--nosocket=wayland")
	if ch := f.p.Changed(key); !slices.Contains(ch, d.OverridePath) {
		t.Errorf("Changed = %v", ch)
	}
	before, _ := os.ReadFile(d.OverridePath)
	nd, err := f.p.Apply(key, Edit{Op: "toggle", Entry: "device:kvm", On: true, Revision: d.Revision})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	after, _ := os.ReadFile(d.OverridePath)
	if string(before) != string(after) {
		t.Error("a stale edit was written")
	}
	if nd == nil || findRow(nd, "socket:wayland").On {
		t.Error("the page returned is not the disk's")
	}
	if ch := f.p.Changed(key); len(ch) != 0 {
		t.Errorf("still changed after reload: %v", ch)
	}
}

func TestPortalPanel(t *testing.T) {
	f := newFixture(t)
	f.store.m["camera"] = map[string][]string{"org.example.Plain": {"no"}}
	d, _ := f.p.Detail("user/org.example.Plain")
	if d.Portals == nil || len(d.Portals.Rows) != 6 || d.Portals.Rows[4].State.Value != portal.No {
		t.Fatalf("portals: %+v", d.Portals)
	}
	panel, err := f.p.SetPortal(d.Key, "location", portal.Yes)
	if err != nil || panel.Rows[5].State.Value != portal.Yes {
		t.Errorf("location: %+v %v", panel, err)
	}
	p := New(Options{Env: f.p.env, FlatpakVersion: "1.18.6", SpawnRoot: f.spawn.Root, SpawnPayload: spawnpayload.Fake(testPayload), PortalError: errors.New("down")})
	d, _ = p.Detail("user/org.example.Plain")
	if d.Portals.Error != "down" {
		t.Errorf("portal error: %+v", d.Portals)
	}
}

func TestSplitCommand(t *testing.T) {
	for in, want := range map[string][]string{
		"git status":            {"git", "status"},
		`sh -c 'cat /app/x'`:    {"sh", "-c", "cat /app/x"},
		`echo "a \"b\" c" d\ e`: {"echo", `a "b" c`, "d e"},
		"  ":                    nil,
		`x ""`:                  {"x", ""},
	} {
		if got := SplitCommand(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestDump(t *testing.T) {
	f := newFixture(t)
	d, err := f.p.MakeDump("")
	if err != nil || len(d.Apps) != 4 || len(d.Installations) < 2 {
		t.Fatalf("dump: %+v %v", d, err)
	}
	d, err = f.p.MakeDump("org.example.Plain")
	if err != nil || d.App == nil || d.App.Key != "user/org.example.Plain" {
		t.Fatalf("dump --app: %+v %v", d, err)
	}
	if _, err := f.p.MakeDump("org.example.Missing"); err == nil {
		t.Error("dump of a missing app succeeded")
	}
	var sb strings.Builder
	if err := d.Write(&sb); err != nil || !strings.Contains(sb.String(), `"effective"`) {
		t.Errorf("json: %v", err)
	}
}

// writeDumps writes --dump output of the fixture to $FPM_DUMP_DIR, for
// scripts/smoke-page.mjs (pages the host may not have, such as a spawn
// panel).
func writeDumps(t *testing.T, p *Parkland, keys ...string) {
	dir := os.Getenv("FPM_DUMP_DIR")
	if dir == "" {
		return
	}
	write := func(name, app string) {
		d, err := p.MakeDumpWith(app, DumpOptions{Disk: app != ""})
		if err != nil {
			t.Fatal(err)
		}
		if d.App != nil {
			name = strings.ReplaceAll(d.App.Key, "/", "_") // the file a page's key names
		}
		f, err := os.Create(filepath.Join(dir, name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		d.Write(f)
	}
	write("list", "")
	for _, k := range keys {
		write(strings.ReplaceAll(k, "/", "_"), k)
	}
}
