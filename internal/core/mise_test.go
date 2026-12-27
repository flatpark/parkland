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
	"time"

	"github.com/flatpark/parkland/internal/flatpaktest"
)

const miseID = "org.example.Mise"
const miseKey = "user/" + miseID

const miseMeta = `[Application]
name=org.example.Mise
runtime=org.freedesktop.Platform/x86_64/26.08

[Context]
shared=network;

[Extension org.flatpark.Mise]
directory=lib/flatpark-mise
version=1
`

// miseFixture adds an app that declares org.flatpark.Mise and suggests
// uv, with mise files as a user would have them: node and github-cli
// installed (with mise's alias links), the global config asking for node
// and jq (jq missing), the package's suggestion copied into conf.d.
func miseFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.fp.Install(t, flatpaktest.App{ID: miseID, Metadata: miseMeta,
		Files: map[string]string{"files/share/flatpark/mise/config.toml": "[tools]\nuv = \"latest\"\n"}}, false)
	app := filepath.Join(f.fp.Home, ".var", "app", miseID)
	files := map[string]string{
		"data/mise/installs/.mise-installs.toml": `[node]
short = "node"
full = "core:node"

[github-cli]
short = "github-cli"
full = "aqua:cli/cli"
`,
		"data/mise/installs/node/24.1.0/bin/node":                   "",
		"data/mise/installs/node/22.9.0/bin/node":                   "",
		"data/mise/installs/node/.mise.backend.toml":                "short = \"node\"\nfull = \"core:node\"\n",
		"data/mise/installs/github-cli/2.106.1/bin/gh":              "",
		"data/mise/installs/aqua-loft-sh-devpod/0.7.0/dp":           "",
		"data/mise/installs/aqua-loft-sh-devpod/.mise.backend.toml": "short = \"aqua:loft-sh/devpod\"\nfull = \"aqua:loft-sh/devpod\"\n",
		"data/mise/.flatpark-seeded":                                "",
		"config/mise/config.toml":                                   "[tools]\nnode = \"24\"\njq = [\"1\", \"1.6\"]\n\n[settings]\nexperimental = true\n",
		"config/mise/conf.d/flatpark.toml":                          "[tools]\nuv = { version = \"latest\" }\n",
	}
	for rel, content := range files {
		p := filepath.Join(app, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"node/latest": "./24.1.0", "node/24": "./24.1.0", "github-cli/latest": "./2.106.1"} {
		if err := os.Symlink(to, filepath.Join(app, "data/mise/installs", link)); err != nil {
			t.Fatal(err)
		}
	}
	f.p.Rescan()
	return f
}

func TestMisePanel(t *testing.T) {
	f := miseFixture(t)
	d, err := f.p.Detail(miseKey)
	if err != nil {
		t.Fatal(err)
	}
	m := d.Mise
	if m == nil {
		t.Fatal("no mise panel")
	}
	if !m.On || !m.DataExists || !m.ConfigExists || m.Value != "" || m.Extension || !m.Seeded || len(m.Errors) > 0 {
		t.Errorf("panel %+v", m)
	}
	if !reflect.DeepEqual(m.Suggested, []string{"uv"}) {
		t.Errorf("suggested %v", m.Suggested)
	}
	app := filepath.Join(f.fp.Home, ".var", "app", miseID)
	if m.DataDir != filepath.Join(app, "data", "mise") || m.ConfigDir != filepath.Join(app, "config", "mise") {
		t.Errorf("dirs %s %s", m.DataDir, m.ConfigDir)
	}
	type row struct{ name, full, req, conf, vers string }
	var got []row
	for _, x := range m.Tools {
		var vs []string
		for _, v := range x.Versions {
			slices.Sort(v.Aliases)
			vs = append(vs, v.Version+"("+strings.Join(v.Aliases, ",")+")")
		}
		got = append(got, row{x.Name, x.Full, x.Requested, x.Config, strings.Join(vs, " ")})
	}
	want := []row{
		{"jq", "", "1, 1.6", "config.toml", ""},
		{"node", "core:node", "24", "config.toml", "24.1.0(24,latest) 22.9.0()"},
		{"uv", "", "latest", "conf.d/flatpark.toml", ""},
	}
	// uv is asked for but not installed either: two missing.
	if m.Missing != 2 {
		t.Errorf("missing %d", m.Missing)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tools\n%v\nwant\n%v", got, want)
	}
	// devpod and github-cli are installed, for no config of the app's.
	if m.Others != 2 {
		t.Errorf("others %d", m.Others)
	}

	// The configs mise tracked: the project's that asks for github-cli
	// is listed; one asking for nothing installed and a gone one are not.
	proj := filepath.Join(app, "proj")
	other := filepath.Join(app, "other")
	tracked := filepath.Join(app, ".local", "state", "mise", "tracked-configs")
	for _, x := range []struct{ dir, content string }{
		{proj, "[tools]\n\"aqua:cli/cli\" = \"2\"\n"},
		{other, "[tools]\nruby = \"3\"\n"},
	} {
		if err := os.MkdirAll(x.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(x.dir, "mise.toml"), []byte(x.content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(tracked, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]string{"a": filepath.Join(proj, "mise.toml"), "b": filepath.Join(other, "mise.toml"),
		"c": filepath.Join(app, "gone", "mise.toml"), "d": filepath.Join(app, "config", "mise", "config.toml")} {
		if err := os.Symlink(to, filepath.Join(tracked, name)); err != nil {
			t.Fatal(err)
		}
	}
	d, _ = f.p.Detail(miseKey)
	if got := d.Mise.OtherConfigs; !reflect.DeepEqual(got, []string{filepath.Join(proj, "mise.toml")}) {
		t.Errorf("other configs %v", got)
	}
	if c, err := f.p.MiseConfigFile(miseKey, filepath.Join(other, "mise.toml")); err != nil || !strings.Contains(c, "ruby") {
		t.Errorf("tracked file: %q %v", c, err)
	}
	if c, err := f.p.MiseConfigFile(miseKey, filepath.Join(app, "config", "mise", "conf.d", "flatpark.toml")); err != nil || !strings.Contains(c, "uv") {
		t.Errorf("own file: %q %v", c, err)
	}
	for _, bad := range []string{"/etc/passwd", filepath.Join(app, "data", "mise", ".flatpark-seeded")} {
		if _, err := f.p.MiseConfigFile(miseKey, bad); !errors.Is(err, ErrMiseConfig) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if len(d.Mise.Configs) != 2 || d.Mise.Configs[1].Name != "conf.d/flatpark.toml" || !strings.Contains(d.Mise.Configs[1].Content, "uv") {
		t.Errorf("configs %+v", d.Mise.Configs)
	}

	// A tracked path outside the app is a reference in either mode.
	outside := filepath.Join(f.fp.Home, "external", "mise.toml")
	put(t, f.fp.Home, map[string]string{"external/mise.toml": "[tools]\nruby = \"3\"\n"})
	if err := os.Symlink(outside, filepath.Join(tracked, "external")); err != nil {
		t.Fatal(err)
	}
	for _, info := range []string{infoWithout, infoWith} {
		ps, ran := sandboxed(t, f, info, 0)
		d, err := ps.Detail(miseKey)
		want := []string{outside, filepath.Join(proj, "mise.toml")}
		slices.Sort(want)
		if err != nil || !reflect.DeepEqual(d.Mise.OtherConfigs, want) {
			t.Fatalf("tracked configs: %+v, %v", d, err)
		}
		if _, err := ps.MiseConfigFile(miseKey, outside); !errors.Is(err, ErrMiseConfig) {
			t.Errorf("external preview: %v", err)
		}
		if len(*ran) != 0 {
			t.Errorf("tracked paths ran host commands: %q", *ran)
		}
	}

	// The tab's folders open; a link out of ~/.var/app does not.
	for _, dir := range []string{d.Mise.DataDir, d.Mise.ConfigDir} {
		if _, err := f.p.OpenablePath(dir); err != nil {
			t.Errorf("open %s: %v", dir, err)
		}
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(app, "out")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.OpenablePath(filepath.Join(app, "out")); err == nil {
		t.Error("opened a link out of ~/.var/app")
	}

	// The extension installed.
	f.fp.InstallRuntime(t, MiseExtension+"/"+d.App.Arch+"/1", "[Runtime]\nname="+MiseExtension+"\n")
	f.p.Rescan()
	if d, _ = f.p.Detail(miseKey); !d.Mise.Extension {
		t.Error("extension not seen")
	}

	// Other apps have no tab; the list marks the app.
	if d, _ := f.p.Detail("user/org.example.Plain"); d.Mise != nil {
		t.Error("plain app has a mise panel")
	}
	for _, r := range f.p.List() {
		if r.Mise != (r.ID == miseID) {
			t.Errorf("row %s: mise %v", r.ID, r.Mise)
		}
	}
}

func TestMisePanelEmpty(t *testing.T) {
	f := newFixture(t)
	f.fp.Install(t, flatpaktest.App{ID: miseID, Metadata: miseMeta}, false)
	f.p.Rescan()
	d, err := f.p.Detail(miseKey)
	if err != nil {
		t.Fatal(err)
	}
	if m := d.Mise; m == nil || m.DataExists || m.ConfigExists || len(m.Tools) != 0 || m.Seeded || m.Missing != 0 || len(m.Errors) > 0 || m.Suggested != nil {
		t.Errorf("panel %+v", d.Mise)
	}
}

func TestSetMise(t *testing.T) {
	f := miseFixture(t)
	path := f.fp.OverridePath(miseID, false)
	d, _ := f.p.Detail(miseKey)

	if _, err := f.p.SetMise(miseKey, false, "stale"); !errors.Is(err, ErrConflict) {
		t.Errorf("stale: %v", err)
	}
	d, err := f.p.SetMise(miseKey, false, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if d.Mise.On || d.Mise.Value != "off" || d.Mise.Source != "user-app" {
		t.Errorf("off: %+v", d.Mise)
	}
	got, _ := os.ReadFile(path)
	if want := f.fp.Override(t, false, miseID, nil, "--env=FLATPARK_MISE=off"); string(got) != string(want) {
		t.Errorf("override\n%s\nflatpak writes\n%s", got, want)
	}
	f.check(t, d, false)

	// On again: the entry is dropped, and with it the file.
	d, err = f.p.SetMise(miseKey, true, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Mise.On {
		t.Errorf("on: %+v", d.Mise)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("override left: %v", err)
	}

	// Off from the global override: on unsets it in the app's override.
	f.fp.Override(t, false, "", nil, "--env=FLATPARK_MISE=0")
	d, _ = f.p.Detail(miseKey)
	if d.Mise.On || d.Mise.Value != "0" || d.Mise.Source != "user-global" {
		t.Errorf("global off: %+v", d.Mise)
	}
	d, err = f.p.SetMise(miseKey, true, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if want := f.fp.Override(t, false, miseID, nil, "--unset-env=FLATPARK_MISE"); string(got) != string(want) {
		t.Errorf("override\n%s\nflatpak writes\n%s", got, want)
	}
	if !d.Mise.On {
		t.Errorf("unset: %+v", d.Mise)
	}
	f.check(t, d, false)

	if _, err := f.p.SetMise("user/org.example.Plain", false, ""); err == nil {
		t.Error("an app without mise was switched")
	}
}

// miseRun starts op and waits until it is done.
func miseRun(t *testing.T, p *Parkland, key string, op MiseOp) (*HostResult, error) {
	t.Helper()
	j, err := p.MiseStart(key, op)
	if err != nil {
		return nil, err
	}
	// A fast job can finish before MiseStart returns its snapshot.
	if !j.Running {
		return j.Result, nil
	}
	for range 500 {
		if j = p.MiseJobOf(key); !j.Running {
			return j.Result, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%+v still running", op)
	return nil, nil
}

func TestMiseRun(t *testing.T) {
	f := miseFixture(t)
	off, _ := sandboxed(t, f, infoWithout, 0)
	if _, err := off.MiseStart(miseKey, MiseOp{Op: "install"}); !errors.Is(err, ErrNoManagement) {
		t.Errorf("no mode: %v", err)
	}
	p, ran := sandboxed(t, f, infoWith, 0)
	a, _ := p.find(miseKey)
	base := []string{"flatpak-spawn", "--host", "flatpak", "run", "--user", "--branch=" + a.Branch, "--arch=" + a.Arch, "--command=mise", "--cwd=/", miseID}
	for _, c := range []struct {
		op   MiseOp
		args []string
	}{
		{MiseOp{Op: "install"}, []string{"install", "--yes"}},
		{MiseOp{Op: "use", Tool: "aqua:cli/cli@2"}, []string{"use", "--global", "--yes", "aqua:cli/cli@2"}},
		{MiseOp{Op: "uninstall", Tool: "node", Version: "22.9.0"}, []string{"uninstall", "--yes", "node@22.9.0"}},
		{MiseOp{Op: "unuse", Tool: "jq"}, []string{"unuse", "--global", "--yes", "jq"}},
		{MiseOp{Op: "prune"}, []string{"prune", "--yes"}},
	} {
		*ran = nil
		r, err := miseRun(t, p, miseKey, c.op)
		if err != nil || !r.OK {
			t.Errorf("%+v: %v %+v", c.op, err, r)
			continue
		}
		if want := append(slices.Clone(base), c.args...); len(*ran) != 1 || !reflect.DeepEqual((*ran)[0], want) {
			t.Errorf("%+v ran %q, want %q", c.op, *ran, want)
		}
	}

	// Specs a shell or flag parser would read otherwise, and ops that
	// need a tool.
	*ran = nil
	for _, op := range []MiseOp{{Op: "use", Tool: "--global"}, {Op: "use", Tool: "a b"}, {Op: "use"},
		{Op: "uninstall", Tool: "node"}, {Op: "uninstall", Tool: "node", Version: "-1"}, {Op: "nope"}} {
		if _, err := p.MiseStart(miseKey, op); err == nil {
			t.Errorf("%+v accepted", op)
		}
	}
	if len(*ran) != 0 {
		t.Errorf("ran %q", *ran)
	}

	// Switched off: mise would refuse; deleting still works.
	d, _ := p.Detail(miseKey)
	if _, err := p.SetMise(miseKey, false, d.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := p.MiseStart(miseKey, MiseOp{Op: "install"}); !errors.Is(err, ErrMiseOff) {
		t.Errorf("off: %v", err)
	}
	if _, err := miseRun(t, p, miseKey, MiseOp{Op: "delete"}); err != nil {
		t.Fatal(err)
	}
	if len(*ran) != 1 || !slices.Equal((*ran)[0][:3], []string{"flatpak-spawn", "--host", "sh"}) ||
		!slices.Equal((*ran)[0][5:], []string{"sh", p.varApp(), miseID, "mise"}) {
		t.Errorf("delete ran %q", *ran)
	}

	if _, err := p.MiseStart("user/org.example.Plain", MiseOp{Op: "install"}); err == nil {
		t.Error("an app without mise")
	}
}

// TestMiseJob: the output comes while the command runs, the page carries
// the job, and a second change waits for the first.
func TestMiseJob(t *testing.T) {
	f := miseFixture(t)
	release := make(chan struct{})
	p := sandboxedRun(t, f, infoWith, func(ctx context.Context, argv []string) (string, int, error) {
		<-release
		return "mise uv@0.14.0 ✓ installed\n", 1, nil
	})
	if _, err := p.MiseStart(miseKey, MiseOp{Op: "install"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.MiseStart(miseKey, MiseOp{Op: "prune"}); !errors.Is(err, ErrMiseBusy) {
		t.Errorf("second: %v", err)
	}
	if d, _ := p.Detail(miseKey); d.Mise.Job == nil || !d.Mise.Job.Running || d.Mise.Job.Op != "install" {
		t.Errorf("page job %+v", d.Mise.Job)
	}
	close(release)
	for range 500 {
		if j := p.MiseJobOf(miseKey); !j.Running {
			if j.Output != "mise uv@0.14.0 ✓ installed\n" || j.Result == nil || j.Result.OK || j.Result.Code != 1 {
				t.Errorf("done %+v %+v", j, j.Result)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("still running")
}

func TestTailBuffer(t *testing.T) {
	var b tailBuffer
	b.Write([]byte(strings.Repeat("a", miseOutputMax)))
	b.Write([]byte("bc"))
	if s := b.String(); len(s) != miseOutputMax || !strings.HasSuffix(s, "abc") {
		t.Errorf("len %d suffix %q", len(s), s[len(s)-3:])
	}
}

func TestMiseConfigStaysInApp(t *testing.T) {
	f := miseFixture(t)
	app := filepath.Join(f.p.varApp(), miseID)
	outside := t.TempDir()
	put(t, outside, map[string]string{"project.toml": "[tools]\nexternal = \"1\"\n"})
	link := filepath.Join(app, "config", "mise", "conf.d", "external.toml")
	if err := os.Symlink(filepath.Join(outside, "project.toml"), link); err != nil {
		t.Fatal(err)
	}
	d, err := f.p.Detail(miseKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range d.Mise.Configs {
		if c.Path == link {
			t.Errorf("external config appeared in preview: %q", c.Path)
		}
	}
	if _, err := f.p.MiseConfigFile(miseKey, link); err == nil {
		t.Error("external config was read")
	}
}

func TestMisePreviewThroughAbsoluteAppLinks(t *testing.T) {
	f := miseFixture(t)
	app := filepath.Join(f.p.varApp(), miseID)
	if err := os.Rename(filepath.Join(app, "config"), filepath.Join(app, "local-config")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(app, "local-config"), filepath.Join(app, "config")); err != nil {
		t.Fatal(err)
	}
	put(t, app, map[string]string{"project.toml": "[tools]\nuv = \"latest\"\n"})
	link := filepath.Join(app, "config/mise/conf.d/project.toml")
	if err := os.Symlink(filepath.Join(app, "project.toml"), link); err != nil {
		t.Fatal(err)
	}
	d, err := f.p.Detail(miseKey)
	if err != nil || !d.Mise.ConfigExists {
		t.Fatalf("app-local config: %+v, %v", d, err)
	}
	if !slices.ContainsFunc(d.Mise.Configs, func(c MiseConfig) bool {
		return c.Path == link && strings.Contains(c.Content, "uv")
	}) {
		t.Errorf("app-local preview missing: %+v", d.Mise.Configs)
	}
	if content, err := f.p.MiseConfigFile(miseKey, link); err != nil || !strings.Contains(content, "uv") {
		t.Errorf("app-local preview: %q, %v", content, err)
	}
	outside := t.TempDir()
	put(t, outside, map[string]string{"project.toml": "[tools]\nexternal = \"1\"\n"})
	target := filepath.Join(app, "project.toml")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "project.toml"), target); err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.MiseConfigFile(miseKey, link); err == nil {
		t.Error("app-local alias to an external config was accepted")
	}
}

func TestMiseRootStaysInAppDataTree(t *testing.T) {
	f := miseFixture(t)
	app := filepath.Join(f.p.varApp(), miseID)
	outside := filepath.Join(t.TempDir(), "relocated")
	if err := os.Rename(app, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, app); err != nil {
		t.Fatal(err)
	}
	d, err := f.p.Detail(miseKey)
	if err != nil {
		t.Fatal(err)
	}
	if d.Mise.ConfigExists || len(d.Mise.Configs) != 0 {
		t.Errorf("config found through external app directory link: %+v", d.Mise)
	}
	if _, err := f.p.MiseConfigFile(miseKey, filepath.Join(app, "config/mise/config.toml")); err == nil {
		t.Error("preview opened a file through an external app directory link")
	}
}
