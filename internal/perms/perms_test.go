package perms

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseFilesystem(t *testing.T) {
	ok := []struct {
		in      string
		negated bool
		fs      string
		mode    FsMode
	}{
		{"home", false, "home", FsReadWrite},
		{"~", false, "home", FsReadWrite},
		{"home/x", false, "~/x", FsReadWrite},
		{"host:ro", false, "host", FsReadOnly},
		{"host-os:rw", false, "host-os", FsReadWrite},
		{"xdg-config/foo:create", false, "xdg-config/foo", FsCreate},
		{"xdg-run/pipewire-0", false, "xdg-run/pipewire-0", FsReadWrite},
		{"~/a//b/./c/", false, "~/a/b/c", FsReadWrite},
		{"/srv/./x/.", false, "/srv/x", FsReadWrite},
		{`~/a\:b:ro`, false, "~/a:b", FsReadOnly},
		{`~/back\\slash`, false, `~/back\slash`, FsReadWrite},
		{"~/x:bogus", false, "~/x", FsReadWrite},
		{"home", true, "home", FsNone},
		{"home:ro", true, "home", FsNone},
		{"host:reset", true, HostReset, FsNone},
		{"host-reset", true, HostReset, FsNone},
	}
	for _, c := range ok {
		fs, mode, err := ParseFilesystem(c.in, c.negated)
		if err != nil || fs != c.fs || mode != c.mode {
			t.Errorf("ParseFilesystem(%q, %v) = %q, %v, %v; want %q, %v", c.in, c.negated, fs, mode, err, c.fs, c.mode)
		}
	}
	bad := []struct {
		in      string
		negated bool
	}{
		{"/", false}, {"//", false}, {"relative", false}, {"~/../x", false}, {"/a/..", false},
		{"host:reset", false}, {"host-reset", false}, {"home:reset", true}, {"host-reset:ro", true},
		{"xdg-run", false}, {"xdg-run/", false}, {"xdg-unknown", false}, {"~/\x01", false}, {"~/\xff", false},
	}
	for _, c := range bad {
		if fs, _, err := ParseFilesystem(c.in, c.negated); err == nil {
			t.Errorf("ParseFilesystem(%q, %v) = %q, want error", c.in, c.negated, fs)
		}
	}
	if _, _, err := ParseFilesystem("~/\x01", false); !errors.Is(err, errInvalidPathChars) {
		t.Errorf("control character: %v", err)
	}
	unparse := map[string]string{
		UnparseFilesystem("~/a:b", FsReadOnly):    `~/a\:b:ro`,
		UnparseFilesystem(`a\b`, FsReadWrite):     `a\\b`,
		UnparseFilesystem("home", FsNone):         "!home",
		UnparseFilesystem(HostReset, FsNone):      "!host:reset",
		UnparseFilesystem("xdg-data/x", FsCreate): "xdg-data/x:create",
	}
	for got, want := range unparse {
		if got != want {
			t.Errorf("UnparseFilesystem = %q, want %q", got, want)
		}
	}
}

func TestUSBQueries(t *testing.T) {
	canonical := map[string]string{
		"all":               "all",
		"vnd:ABCD":          "vnd:abcd",
		"dev:0001+vnd:0002": "dev:0001+vnd:0002",
		"cls:03:*":          "cls:03:*",
		"cls:0E:01":         "cls:0e:01",
		"vnd:0x12":          "vnd:0012",
		"vnd: fff":          "vnd:0fff",
	}
	for in, want := range canonical {
		q, err := ParseUSBQuery(in)
		if err != nil || q.String() != want {
			t.Errorf("ParseUSBQuery(%q) = %q, %v; want %q", in, q.String(), err, want)
		}
	}
	for _, in := range []string{"", "all:x", "vnd:123", "vnd:12345", "vnd:-001", "dev:1234", "cls:03", "cls:3:*", "cls:03:xx",
		"vnd:0001+vnd:0002", "all+vnd:0001", "usb:1", "vnd:0001:2:3", "vnd:0x1", "vnd:+fff"} {
		if q, err := ParseUSBQuery(in); err == nil {
			t.Errorf("ParseUSBQuery(%q) = %q, want error", in, q.String())
		}
	}
}

func TestDBusNames(t *testing.T) {
	for _, n := range []string{"org.a", "org.a.B", "org.a.*", "org.freedesktop.Flatpak", "_a.b", "a-b.c-d", "org.a.b_c1"} {
		if err := VerifyDBusName(n); err != nil {
			t.Errorf("%q: %v", n, err)
		}
	}
	for _, n := range []string{"", "a", ".a.b", "a..b", "a.b.", "1a.b", "a.1b", ":1.2", "a.b.*.*x", "a.b/c", "*", strings.Repeat("a.", 128) + "b"} {
		if err := VerifyDBusName(n); err == nil {
			t.Errorf("%q accepted", n)
		}
	}
}

// Ports of flatpak's own internal tests in common/flatpak-context.c
// (flatpak_permissions_test_basic, _backwards_compat, _fallback_x11).
func TestPermissionsLikeFlatpak(t *testing.T) {
	strv := []string{"allowed", "cond1", "if:cond1:check1", "if:cond1:check2", "cond2", "if:cond2:check3",
		"!cond3", "cond3", "if:cond3:check3", "!disallowed"}
	perms := PermTable{}
	if err := perms.fromStrv(strv); err != nil {
		t.Fatal(err)
	}
	want := map[string]Permission{
		"allowed":    {Allowed: true, Reset: true},
		"disallowed": {Allowed: false, Reset: true},
		"cond1":      {Conditionals: []string{"check1", "check2"}},
		"cond2":      {Conditionals: []string{"check3"}},
		"cond3":      {Reset: true, Conditionals: []string{"check3"}},
	}
	for n, w := range want {
		p := perms[n]
		if p == nil || p.Allowed != w.Allowed || p.Reset != w.Reset || !reflect.DeepEqual(append([]string(nil), p.Conditionals...), append([]string(nil), w.Conditionals...)) {
			t.Errorf("%s = %+v, want %+v", n, p, w)
		}
	}
	if got := perms.toStrv(false); !reflect.DeepEqual(got, strv) {
		t.Errorf("round trip = %q", got)
	}
	var args []string
	for _, n := range perms.sortedNames() {
		args = append(args, perms[n].toArgs("socket", "nosocket", n)...)
	}
	wantArgs := []string{"--socket=allowed", "--socket-if=cond1:check1", "--socket-if=cond1:check2", "--socket-if=cond2:check3",
		"--nosocket=cond3", "--socket-if=cond3:check3", "--nosocket=disallowed"}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Errorf("args = %q", args)
	}

	// Merges.
	m := func(base, other string) *Permission {
		p := perms[base].clone()
		p.merge(perms[other])
		return p
	}
	if p := m("cond1", "allowed"); !p.Allowed || !p.Reset || len(p.Conditionals) != 0 {
		t.Errorf("cond1+allowed = %+v", p)
	}
	if p := m("cond1", "disallowed"); p.Allowed || !p.Reset || len(p.Conditionals) != 0 {
		t.Errorf("cond1+disallowed = %+v", p)
	}
	if p := m("cond1", "cond2"); p.Allowed || p.Reset || len(p.Conditionals) != 3 {
		t.Errorf("cond1+cond2 = %+v", p)
	}
	if p := m("cond1", "cond3"); p.Allowed || !p.Reset || len(p.Conditionals) != 1 {
		t.Errorf("cond1+cond3 = %+v", p)
	}

	// Backwards compatibility entries.
	deser := func(entries ...string) *Permission {
		t := PermTable{}
		_ = t.fromStrv(entries)
		for _, p := range t {
			return p
		}
		return nil
	}
	if p := deser("if:wayland:foo", "wayland"); !p.Allowed || !p.Reset || len(p.Conditionals) != 0 {
		t.Errorf("if:foo;wayland = %+v", p)
	}
	if p := deser("wayland", "if:wayland:foo", "wayland"); !p.Allowed || !p.Reset || len(p.Conditionals) != 0 {
		t.Errorf("wayland;if:foo;wayland = %+v", p)
	}
	if p := deser("if:wayland:foo", "wayland", "if:wayland:bar"); p.Allowed || p.Reset || !reflect.DeepEqual(p.Conditionals, []string{"bar", "foo"}) {
		t.Errorf("if:foo;wayland;if:bar = %+v", p)
	}

	// fallback-x11 goes when a higher layer resets x11, not when it only
	// adds a conditional.
	base := func() PermTable {
		p := PermTable{}
		_ = p.fromStrv([]string{"fallback-x11", "wayland"})
		return p
	}
	cases := []struct {
		other        []string
		fallbackKept bool
	}{{[]string{"if:x11:foo"}, true}, {[]string{"x11"}, false}, {[]string{"!x11"}, false}}
	for _, c := range cases {
		res := base()
		o := PermTable{}
		_ = o.fromStrv(c.other)
		res.merge(o)
		if _, kept := res["fallback-x11"]; kept != c.fallbackKept {
			t.Errorf("merge %v: fallback-x11 kept = %v", c.other, kept)
		}
	}
	res := base()
	o := PermTable{}
	_ = o.fromStrv([]string{"if:x11:foo", "!fallback-x11"})
	res.merge(o)
	if p := res["fallback-x11"]; p == nil || p.Allowed {
		t.Errorf("explicit !fallback-x11: %+v", p)
	}
}

func TestPermissionEvaluation(t *testing.T) {
	p := &Permission{Conditionals: []string{"has-wayland", "unknown-cond"}}
	if p.AllowedWith(nil) {
		t.Error("has-wayland needs the evaluator")
	}
	if !p.AllowedWith(func(c string) bool { return c == "has-wayland" }) {
		t.Error("has-wayland true")
	}
	if !(&Permission{Conditionals: []string{"has-input-device"}}).AllowedWith(nil) {
		t.Error("has-input-device is always true in 1.18.6")
	}
	if (&Permission{Conditionals: []string{"!has-input-device"}}).AllowedWith(nil) {
		t.Error("!has-input-device is always false")
	}
}

func TestApplyFlagsForms(t *testing.T) {
	a, err := ParseFlags("--socket", "x11", "--filesystem=~/a:ro", "--env", "A=b", "--no-desktop")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := ParseFlags("--socket=x11", "--filesystem=~/a:ro", "--env=A=b")
	if string(a.Format()) != string(b.Format()) {
		t.Errorf("separate and joined values differ:\n%s\n%s", a.Format(), b.Format())
	}
	for _, bad := range [][]string{{"socket=x11"}, {"--socket"}, {"--no-desktop=1"}, {"--unknown"}} {
		if _, err := ParseFlags(bad...); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	var fe *FlagError
	if _, err := ParseFlags("--socket=nope"); !errors.As(err, &fe) || fe.Flag != "--socket=nope" {
		t.Errorf("FlagError = %v", err)
	}
	if got := SplitFlags(" --socket=x11  --share=network "); !reflect.DeepEqual(got, []string{"--socket=x11", "--share=network"}) {
		t.Errorf("SplitFlags = %q", got)
	}
}

// Beyond flatpak: comments and blank lines in [Context] survive an edit
// (flatpak itself drops all comments when it rewrites an override).
func TestOverrideKeepsComments(t *testing.T) {
	in := "# my notes\n[Context]\n# why x11\nsockets=x11;\nx-mine=1\n\n[X-Notes]\n# keep me\nk=v\n"
	out, err := ApplyOverride([]byte(in), "--socket=wayland")
	if err != nil {
		t.Fatal(err)
	}
	want := "# my notes\n[Context]\n# why x11\nsockets=wayland;x11;\nx-mine=1\n\n[X-Notes]\n# keep me\nk=v\n"
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestLoadErrors(t *testing.T) {
	bad := []string{
		"[Context]\nsockets=if:x11;\n",               // bad conditional syntax
		"[Context]\nsockets=a:b;\n",                  // ':' without if
		"[Context]\nfilesystems=~/\x01;\n",           // invalid characters fail hard
		"[Context]\npersistent=\x02;\n",              // same for persistent
		"[Session Bus Policy]\nnot-a-name=talk\n",    // invalid bus name
		"[USB Devices]\nenumerable-devices=vnd:1;\n", // invalid USB query
		"[Context]\nsockets=bad\\escape;\n",          // invalid escape in a list
		"key-before-group=1\n",                       // key file syntax
	}
	for _, in := range bad {
		if _, _, err := ParseMetadata([]byte(in)); err == nil {
			t.Errorf("ParseMetadata(%q) succeeded", in)
		}
	}
	// Skipped like flatpak does.
	c, _, err := ParseMetadata([]byte("[Context]\nfilesystems=nowhere;~/ok;\n\n[Session Bus Policy]\norg.a.B=bogus\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Filesystems.Keys(); !reflect.DeepEqual(got, []string{"~/ok"}) || c.SessionBus.Len() != 0 {
		t.Errorf("filesystems %v, bus %d", got, c.SessionBus.Len())
	}
}

func TestCatalog(t *testing.T) {
	ids := map[string]bool{}
	perGroup := map[GroupID]int{}
	for _, e := range Catalog {
		if ids[e.ID] {
			t.Errorf("duplicate id %s", e.ID)
		}
		ids[e.ID] = true
		perGroup[e.Group]++
		if e.Label.En == "" || e.Label.Zh == "" || e.Description.En == "" || e.Description.Zh == "" {
			t.Errorf("%s: missing label or description", e.ID)
		}
		if e.Key == "" || e.Flag == "" || e.VersionSource == "" {
			t.Errorf("%s: missing key, flag or version source", e.ID)
		}
		if _, ok := parseVersion(e.MinVersion); !ok {
			t.Errorf("%s: bad version %q", e.ID, e.MinVersion)
		}
		if !e.Supported("1.18.6") {
			t.Errorf("%s: not supported by 1.18.6", e.ID)
		}
		if e.Type == Toggle {
			on, off := toggleFlags(e)
			if _, err := ParseFlags(on); err != nil {
				t.Errorf("%s: %v", e.ID, err)
			}
			if _, err := ParseFlags(off); err != nil {
				t.Errorf("%s: %v", e.ID, err)
			}
		} else if e.Example == "" {
			t.Errorf("%s: list entry without example", e.ID)
		}
	}
	for _, g := range Groups {
		if perGroup[g] == 0 {
			t.Errorf("group %s has no entries", g)
		}
	}
	// Every name flatpak 1.18.6 accepts has a toggle.
	for kind, names := range map[ItemKind][]string{KindShare: ShareNames, KindSocket: SocketNames, KindDevice: DeviceNames, KindFeature: FeatureNames} {
		for _, n := range names {
			if e, ok := EntryFor(Item{kind, n}); !ok || e.Type != Toggle {
				t.Errorf("no toggle for %v:%s", kind, n)
			}
		}
	}
	if e, _ := EntryFor(Item{KindFilesystem, "~/x"}); e.ID != "filesystem:other" {
		t.Errorf("EntryFor(~/x) = %s", e.ID)
	}
	if e, _ := Lookup("device:usb"); e.Supported("1.14.6") {
		t.Error("device:usb on 1.14.6")
	}
	for _, c := range []struct {
		a, b string
		want int
	}{{"1.18.6", "1.18.6", 0}, {"1.18.6", "1.15.11", 1}, {"0.99.1", "1.0", -1}, {"1.10", "1.9.9", 1}, {"", "9.9", 1}, {"1.0", "1.0.0", 0}} {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%s, %s) = %d", c.a, c.b, got)
		}
	}
}

func TestInfoTextEscapes(t *testing.T) {
	c, _ := ParseFlags(`--env=A=back\slash`, "--env=B=tab\there", "--env=C=文档")
	got := string(c.InfoText())
	for _, want := range []string{`A=back\\\\slash` + "\n", `B=tab\x09here` + "\n", "C=文档\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("InfoText = %q, missing %q", got, want)
		}
	}
}
