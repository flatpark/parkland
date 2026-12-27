package installs

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// encodeDeploy serialises "(ssasta{sv})" with an empty dictionary, in
// GVariant normal form, for test fixtures.
func encodeDeploy(origin, commit string, subpaths []string, size uint64) []byte {
	var b []byte
	b = append(append(b, origin...), 0)
	end0 := len(b)
	b = append(append(b, commit...), 0)
	end1 := len(b)
	b = append(b, encodeStringArray(subpaths)...)
	end2 := len(b)
	for len(b)%8 != 0 {
		b = append(b, 0)
	}
	b = binary.BigEndian.AppendUint64(b, size)
	osz := 1
	for offsetSize(len(b)+3*osz) != osz {
		osz *= 2
	}
	for _, off := range []int{end2, end1, end0} {
		b = appendOffset(b, off, osz)
	}
	return b
}

func encodeStringArray(items []string) []byte {
	if len(items) == 0 {
		return nil
	}
	var b []byte
	var ends []int
	for _, s := range items {
		b = append(append(b, s...), 0)
		ends = append(ends, len(b))
	}
	osz := 1
	for offsetSize(len(b)+len(ends)*osz) != osz {
		osz *= 2
	}
	for _, e := range ends {
		b = appendOffset(b, e, osz)
	}
	return b
}

func appendOffset(b []byte, v, size int) []byte {
	switch size {
	case 1:
		return append(b, byte(v))
	case 2:
		return binary.LittleEndian.AppendUint16(b, uint16(v))
	case 4:
		return binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	return binary.LittleEndian.AppendUint64(b, uint64(v))
}

func TestParseDeployData(t *testing.T) {
	long := strings.Repeat("x", 300) // forces 2-byte offsets
	for _, c := range []DeployData{
		{Origin: "flathub", Commit: strings.Repeat("ab", 32), InstalledSize: 123456},
		{Origin: "o", Commit: "c", Subpaths: []string{"/a", "/b/c"}, InstalledSize: 1},
		{Origin: long, Commit: long, Subpaths: []string{long}, InstalledSize: 1 << 40},
	} {
		got, err := ParseDeployData(encodeDeploy(c.Origin, c.Commit, c.Subpaths, c.InstalledSize))
		if err != nil || !reflect.DeepEqual(got, c) {
			t.Errorf("ParseDeployData = %+v, %v; want %+v", got, err, c)
		}
	}
	good := encodeDeploy("origin", "commit", nil, 5)
	for name, b := range map[string][]byte{
		"empty":     nil,
		"short":     {1, 2},
		"truncated": good[:len(good)-4],
		"garbage":   []byte("this is not a gvariant at all"),
	} {
		if d, err := ParseDeployData(b); err == nil {
			t.Errorf("%s: parsed as %+v", name, d)
		}
	}
}

type tree struct {
	t    *testing.T
	root string
}

func (tr tree) write(rel, content string) {
	tr.t.Helper()
	p := filepath.Join(tr.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		tr.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		tr.t.Fatal(err)
	}
}

func (tr tree) symlink(target, rel string) {
	tr.t.Helper()
	p := filepath.Join(tr.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		tr.t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		tr.t.Fatal(err)
	}
}

// deployApp lays out app/<id>/<arch>/<branch>/<commit> with active and
// (optionally) current links, like flatpak_dir_deploy.
func (tr tree) deployApp(id, arch, branch, origin, metadata string, current bool) string {
	commit := strings.Repeat("0", 63) + "1"
	dir := filepath.Join("app", id, arch, branch, commit)
	tr.write(filepath.Join(dir, "metadata"), metadata)
	tr.write(filepath.Join(dir, "deploy"), string(encodeDeploy(origin, commit, nil, 42)))
	tr.symlink(commit, filepath.Join("app", id, arch, branch, "active"))
	if current {
		tr.symlink(arch+"/"+branch, filepath.Join("app", id, "current"))
	}
	return dir
}

func md(id string, extra string) string {
	return "[Application]\nname=" + id + "\nruntime=org.example.Platform/x86_64/1\ncommand=app\n" + extra
}

func TestListAppsFakeTree(t *testing.T) {
	tr := tree{t, t.TempDir()}
	good := tr.deployApp("org.example.Good", "x86_64", "stable", "flathub", md("org.example.Good",
		"\n[Context]\nsockets=x11;\n"), true)
	tr.write(filepath.Join(good, "export/share/applications/org.example.Good.desktop"),
		"[Desktop Entry]\nType=Application\nName=Good App\nName[zh_CN]=好应用\nIcon=org.example.Good\n")
	tr.write(filepath.Join(good, "export/share/icons/hicolor/128x128/apps/org.example.Good.png"), "png")
	tr.write(filepath.Join(good, "export/share/icons/hicolor/scalable/apps/org.example.Good.svg"), "<svg/>")
	// Second branch of the same app, not current.
	tr.deployApp("org.example.Good", "x86_64", "beta", "flathub-beta", md("org.example.Good", ""), false)

	// Broken metadata: skipped and reported.
	tr.deployApp("org.example.BadMetadata", "x86_64", "stable", "flathub", "this is not a key file\n", true)
	// Metadata without [Application]: skipped and reported.
	tr.deployApp("org.example.NoApp", "x86_64", "stable", "flathub", "[Runtime]\nname=x\n", true)
	// Broken deploy file: listed without origin, reported.
	bd := tr.deployApp("org.example.BadDeploy", "x86_64", "stable", "flathub", md("org.example.BadDeploy", ""), true)
	tr.write(filepath.Join(bd, "deploy"), "garbage")
	// Broken desktop file: listed with the id as name, reported.
	bdesk := tr.deployApp("org.example.BadDesktop", "x86_64", "stable", "flathub", md("org.example.BadDesktop", ""), true)
	tr.write(filepath.Join(bdesk, "export/share/applications/org.example.BadDesktop.desktop"), "Name=no group\n")
	// Desktop file without Name or Icon: fine.
	nn := tr.deployApp("org.example.NoName", "x86_64", "stable", "flathub", md("org.example.NoName", ""), true)
	tr.write(filepath.Join(nn, "export/share/applications/org.example.NoName.desktop"), "[Desktop Entry]\nType=Application\n")
	// Desktop file with only a translated name for another language, and
	// an icon that does not exist.
	tl := tr.deployApp("org.example.Translated", "aarch64", "stable", "flathub", md("org.example.Translated", ""), true)
	tr.write(filepath.Join(tl, "export/share/applications/org.example.Translated.desktop"), "[Desktop Entry]\nName=Plain\nName[de]=Deutsch\nIcon=missing-icon\n")

	// Things flatpak ignores silently.
	tr.write("app/org.example.NotDeployed/x86_64/stable/.removed", "")     // no active/deploy
	tr.write("app/org.example.Old/data/stable/active/deploy", "")          // old "data" dir
	tr.write("app/not-a-valid-id/x86_64/stable/active/deploy", "")         // invalid id
	tr.write("app/org.example.File", "a file where a directory should be") // not a directory
	tr.write("app/org.example.BadArch/x86-64/stable/active/deploy", "")    // invalid arch
	tr.symlink("org.example.Good", "app/org.example.Link")                 // symlinked id dir
	tr.write("app/org.example.Good/x86_64/notdir", "")                     // file among branches

	inst := Installation{Kind: KindUser, ID: "user", Path: tr.root}
	apps, problems := ListApps(inst, Options{Languages: []string{"zh_CN", "zh"}})

	var refs []string
	for _, a := range apps {
		refs = append(refs, a.Ref())
	}
	wantRefs := []string{
		"app/org.example.BadDeploy/x86_64/stable",
		"app/org.example.BadDesktop/x86_64/stable",
		"app/org.example.Good/x86_64/beta",
		"app/org.example.Good/x86_64/stable",
		"app/org.example.NoName/x86_64/stable",
		"app/org.example.Translated/aarch64/stable",
	}
	if !reflect.DeepEqual(refs, wantRefs) {
		t.Fatalf("refs = %v\nwant %v", refs, wantRefs)
	}
	byRef := map[string]*App{}
	for _, a := range apps {
		byRef[a.Ref()] = a
	}
	g := byRef["app/org.example.Good/x86_64/stable"]
	if g.Name != "好应用" || g.Origin != "flathub" || !g.Current || g.Runtime != "org.example.Platform/x86_64/1" {
		t.Errorf("Good = %+v", g)
	}
	if !strings.HasSuffix(g.Icon, "scalable/apps/org.example.Good.svg") {
		t.Errorf("Good icon = %q", g.Icon)
	}
	if b := byRef["app/org.example.Good/x86_64/beta"]; b.Current || b.Origin != "flathub-beta" || b.Name != "org.example.Good" {
		t.Errorf("beta = %+v", b)
	}
	if b := byRef["app/org.example.BadDeploy/x86_64/stable"]; b.Origin != "" {
		t.Errorf("BadDeploy origin = %q", b.Origin)
	}
	if b := byRef["app/org.example.BadDesktop/x86_64/stable"]; b.Name != "org.example.BadDesktop" {
		t.Errorf("BadDesktop name = %q", b.Name)
	}
	if n := byRef["app/org.example.NoName/x86_64/stable"]; n.Name != "org.example.NoName" || n.Icon != "" {
		t.Errorf("NoName = %+v", n)
	}
	if tl := byRef["app/org.example.Translated/aarch64/stable"]; tl.Name != "Plain" || tl.Icon != "" {
		t.Errorf("Translated = %+v", tl)
	}

	var reported []string
	for _, p := range problems {
		rel, _ := filepath.Rel(tr.root, p.Path)
		reported = append(reported, strings.SplitN(rel, "/", 3)[1])
	}
	for _, want := range []string{"org.example.BadMetadata", "org.example.NoApp", "org.example.BadDeploy", "org.example.BadDesktop"} {
		found := false
		for _, r := range reported {
			found = found || r == want
		}
		if !found {
			t.Errorf("no problem reported for %s (got %v)", want, reported)
		}
	}
	if len(problems) != 4 {
		t.Errorf("problems = %v", problems)
	}

	// A missing installation is not an error.
	if apps, problems := ListApps(Installation{Path: filepath.Join(tr.root, "nope")}, Options{}); apps != nil || problems != nil {
		t.Errorf("missing installation: %v %v", apps, problems)
	}
}

func TestEnvPaths(t *testing.T) {
	env := func(vars map[string]string, sandbox bool) Env {
		return Env{Getenv: func(k string) string { return vars[k] }, Home: "/home/u", InSandbox: sandbox}
	}
	cases := []struct {
		vars           map[string]string
		sandbox        bool
		user, sys, cfg string
	}{
		{nil, false, "/home/u/.local/share/flatpak", "/var/lib/flatpak", "/etc/flatpak"},
		{map[string]string{"XDG_DATA_HOME": "/data"}, false, "/data/flatpak", "/var/lib/flatpak", "/etc/flatpak"},
		{map[string]string{"XDG_DATA_HOME": "relative"}, false, "/home/u/.local/share/flatpak", "/var/lib/flatpak", "/etc/flatpak"},
		// Inside a sandbox XDG_DATA_HOME is the app's own directory.
		{map[string]string{"XDG_DATA_HOME": "/home/u/.var/app/x/data"}, true, "/home/u/.local/share/flatpak", "/var/lib/flatpak", "/run/host/etc/flatpak"},
		{map[string]string{"XDG_DATA_HOME": "/home/u/.var/app/x/data", "HOST_XDG_DATA_HOME": "/hostdata"}, true, "/hostdata/flatpak", "/var/lib/flatpak", "/run/host/etc/flatpak"},
		{map[string]string{"FLATPAK_USER_DIR": "/u", "FLATPAK_SYSTEM_DIR": "/s", "FLATPAK_CONFIG_DIR": "/c", "HOST_XDG_DATA_HOME": "/h"}, true, "/u", "/s", "/c"},
	}
	for _, c := range cases {
		e := env(c.vars, c.sandbox)
		if e.UserDir() != c.user || e.SystemDir() != c.sys || e.ConfigDir() != c.cfg {
			t.Errorf("%v sandbox=%v: %s %s %s", c.vars, c.sandbox, e.UserDir(), e.SystemDir(), e.ConfigDir())
		}
	}
	if got := env(map[string]string{"XDG_RUNTIME_DIR": "/run/user/7"}, false).InstancesDir(); got != "/run/user/7/.flatpak" {
		t.Errorf("InstancesDir = %s", got)
	}
}

func TestDiscoverInstallationsD(t *testing.T) {
	cfg := t.TempDir()
	tr := tree{t, filepath.Join(cfg, "installations.d")}
	tr.write("good.conf", "[Installation \"extra\"]\nPath=/srv/flatpak\nDisplayName=Extra\nPriority=10\nStorageType=harddisk\n\n"+
		"[Installation \"low\"]\nPath=/srv/low\nPriority=-5\n\n[Something Else]\nk=v\n")
	tr.write("broken.conf", "not a key file\n")
	tr.write("ignored.txt", "[Installation \"txt\"]\nPath=/nope\n")
	tr.write("problems.conf", "[Installation noquotes]\nPath=/a\n\n[Installation \"open]\nPath=/b\n\n"+
		"[Installation \"user\"]\nPath=/c\n\n[Installation \"has space\"]\nPath=/d\n\n[Installation \"nopath\"]\nDisplayName=x\n\n"+
		"[Installation \"extra\"]\nPath=/dup\n\n[Installation \"badescape\"]\nPath=\\q\n")
	if err := os.Mkdir(filepath.Join(tr.root, "dir.conf"), 0o755); err != nil {
		t.Fatal(err)
	}
	e := Env{Getenv: func(k string) string {
		return map[string]string{"FLATPAK_CONFIG_DIR": cfg, "FLATPAK_USER_DIR": "/u", "FLATPAK_SYSTEM_DIR": "/s"}[k]
	}}
	insts, problems := Discover(e)
	var got []string
	for _, i := range insts {
		got = append(got, i.Name()+"="+i.Path)
	}
	want := []string{"user=/u", "system (extra)=/srv/flatpak", "system=/s", "system (low)=/srv/low"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("installations = %v, want %v", got, want)
	}
	if insts[1].DisplayName != "Extra" || insts[1].Priority != 10 || insts[1].StorageType != "harddisk" || insts[1].Kind != KindSystemExtra {
		t.Errorf("extra = %+v", insts[1])
	}
	// broken.conf, and in problems.conf: noquotes, open quote, "user", "has space", nopath, duplicate, bad escape.
	if len(problems) != 8 {
		for _, p := range problems {
			t.Log(p)
		}
		t.Errorf("%d problems, want 8", len(problems))
	}
	// No installations.d at all is fine.
	e2 := Env{Getenv: func(k string) string { return map[string]string{"FLATPAK_CONFIG_DIR": t.TempDir()}[k] }, Home: "/h"}
	if insts, problems := Discover(e2); len(insts) != 2 || problems != nil {
		t.Errorf("no installations.d: %v %v", insts, problems)
	}
}

func TestIsValidName(t *testing.T) {
	for _, n := range []string{"org.a.B", "org.example.App-Name", "com.x_y.Z9", "_a.b.c", "org.a.-x"} {
		if !IsValidName(n) {
			t.Errorf("%q rejected", n)
		}
	}
	for _, n := range []string{"", "a.b", "org.a-b.C", "org.1a.B", ".a.b.c", "a.b.c.", "a..b.c", "a.b.c d", strings.Repeat("a", 254) + ".b.c"} {
		if IsValidName(n) {
			t.Errorf("%q accepted", n)
		}
	}
}

func TestIconStaysInDeployment(t *testing.T) {
	deploy := t.TempDir()
	outside := filepath.Join(t.TempDir(), "icon.svg")
	if err := os.WriteFile(outside, []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := findIcon(deploy, outside); got != "" {
		t.Errorf("external absolute icon selected: %q", got)
	}
	const icon = "org.example.Icon"
	path := filepath.Join(deploy, "export/share/icons/hicolor/scalable/apps", icon+".svg")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if got := findIcon(deploy, icon); got != "" {
		t.Errorf("external icon link selected: %q", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{icon, path} {
		if got := findIcon(deploy, name); got != path {
			t.Errorf("deployment icon %q resolved to %q", name, got)
		}
	}
}
