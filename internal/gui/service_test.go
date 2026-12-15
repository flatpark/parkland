package gui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/parkland/internal/core"
	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/spawnpayload"
)

var cjk = regexp.MustCompile(`[\p{Han}]`)

// enKeys are the keys of i18n.js's EN table.
func enKeys(t *testing.T) map[string]string {
	data, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	i := strings.Index(src, "export const EN = {")
	if i < 0 {
		t.Fatal("no EN table")
	}
	re := regexp.MustCompile(`(?s)\n\s*"((?:[^"\\]|\\.)*)":\s*\n?\s*"((?:[^"\\]|\\.)*)"`)
	out := map[string]string{}
	for _, m := range re.FindAllStringSubmatch(src[i:], -1) {
		out[m[1]] = m[2]
	}
	return out
}

// TestI18n: every Chinese string in app.js has its English, and no
// translation is left without a use.
func TestI18n(t *testing.T) {
	en := enKeys(t)
	if len(en) < 100 {
		t.Fatalf("only %d entries parsed", len(en))
	}
	data, err := os.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	// t("…") calls, and the values of the GROUPS and WARN tables that are
	// passed to t() by key.
	lit := regexp.MustCompile(`(?:\bt\(|:\s*)"((?:[^"\\\n]|\\.)*)"`)
	used := map[string]bool{}
	for _, m := range lit.FindAllStringSubmatch(src, -1) {
		s := m[1]
		if !cjk.MatchString(s) {
			continue
		}
		used[s] = true
		if _, ok := en[s]; !ok {
			t.Errorf("no English for %q", s)
		}
	}
	for k, v := range en {
		if !used[k] && cjk.MatchString(k) {
			t.Errorf("unused translation %q", k)
		}
		if strings.Count(k, "{") != strings.Count(v, "{") {
			t.Errorf("placeholders differ: %q → %q", k, v)
		}
	}
}

// TestNoEllipsis: button and menu labels never end in an ellipsis.
func TestNoEllipsis(t *testing.T) {
	data, _ := os.ReadFile("assets/app.js")
	re := regexp.MustCompile(`<button[^>]*>([^<]*)</button>`)
	for _, m := range re.FindAllStringSubmatch(string(data), -1) {
		if strings.Contains(m[1], "…") || strings.Contains(m[1], "...") {
			t.Errorf("button label with an ellipsis: %s", m[0])
		}
	}
	for k, v := range enKeys(t) {
		for _, s := range []string{k, v} {
			if strings.HasSuffix(s, "…") || strings.HasSuffix(s, "...") {
				t.Errorf("text ends in an ellipsis: %q", s)
			}
		}
	}
}

func TestLang(t *testing.T) {
	for env, want := range map[string]string{
		"LANG=zh_CN.UTF-8":                 "zh",
		"LANG=en_US.UTF-8":                 "en",
		"LANGUAGE=zh_TW:en":                "zh",
		"LC_ALL=de_DE.UTF-8 LANG=zh_CN":    "en",
		"":                                 "en",
		"FPM_LANG=zh LANG=en_US.UTF-8":     "zh",
		"LC_MESSAGES=zh_CN.UTF-8 LANG=C":   "zh",
		"LANGUAGE=C:zh_CN LANG=zh_CN.UTF8": "zh",
	} {
		m := map[string]string{}
		for _, kv := range strings.Fields(env) {
			k, v, _ := strings.Cut(kv, "=")
			m[k] = v
		}
		if got := Lang(func(k string) string { return m[k] }); got != want {
			t.Errorf("%q: %s, want %s", env, got, want)
		}
	}
}

func TestAppArg(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"org.flatpark.Parkland", "--app", "org.x.Y"}, "org.x.Y"},
		{[]string{"m", "--app=global"}, "global"},
		{[]string{"m", "--dump"}, ""},
		{[]string{"m", "--app"}, ""},
	} {
		if got := AppArg(c.args); got != c.want {
			t.Errorf("%q: %q", c.args, got)
		}
	}
}

func pngIcon(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for x := 0; x < 64; x++ {
		for y := 0; y < 64; y++ {
			img.Set(x, y, color.RGBA{30, 110, 90, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestServiceFlow(t *testing.T) {
	flatpaktest.Skip(t)
	fp := flatpaktest.New(t)
	fp.Install(t, flatpaktest.App{ID: "org.example.Icon", Metadata: "[Application]\nname=org.example.Icon\nruntime=org.freedesktop.Platform/x86_64/26.08\n\n[Context]\nsockets=wayland;\n",
		Desktop: "[Desktop Entry]\nType=Application\nName=Icon App\nIcon=org.example.Icon\n", Icon: pngIcon(t)}, false)
	env := map[string]string{}
	for _, kv := range fp.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	sp := spawnconf.PathsIn(filepath.Join(fp.Root, "spawn-root"))
	p := core.New(core.Options{Env: installs.Env{Getenv: func(k string) string { return env[k] }, Home: fp.Home},
		FlatpakVersion: "1.18.6", SpawnRoot: sp.Root, SpawnPayload: spawnpayload.Fake("0.4.0")})
	s := NewService(p, "test", "org.example.Icon")
	s.ConfigDir = filepath.Join(fp.Root, "cfg")

	e := s.Env()
	if e.Start != "user/org.example.Icon" || e.IntroSeen {
		t.Errorf("env %+v", e)
	}
	if err := s.IntroSeen(); err != nil || !s.Env().IntroSeen {
		t.Errorf("intro: %v", err)
	}
	if s.SetStart("org.example.Missing") != "" {
		t.Error("a missing app resolved")
	}
	if u := s.Icon("user/org.example.Icon"); !strings.HasPrefix(u, "data:image/png;base64,") {
		t.Errorf("icon %q", u)
	}
	d, err := s.Detail("user/org.example.Icon")
	if err != nil {
		t.Fatal(err)
	}
	r := s.Apply(d.Key, core.Edit{Op: "toggle", Entry: "share:network", On: true, Revision: d.Revision})
	if r.Error != "" || !r.Detail.HasOverride {
		t.Fatalf("apply: %+v", r)
	}
	// A stale page: refused, with the disk's page.
	r2 := s.Apply(d.Key, core.Edit{Op: "toggle", Entry: "device:kvm", On: true, Revision: d.Revision})
	if !r2.Conflict || r2.Detail == nil {
		t.Errorf("stale apply: %+v", r2)
	}
	if f := s.Focus(d.Key); len(f.Changed) != 0 || len(f.List) != 1 {
		t.Errorf("focus without changes: %+v", f)
	}
	fp.Override(t, false, "org.example.Icon", nil, "--socket=x11")
	if f := s.Focus(d.Key); len(f.Changed) == 0 || f.Detail == nil {
		t.Errorf("focus after an outside change: %+v", f)
	}
	if r := s.Reset(d.Key); r.Error != "" || r.Detail.HasOverride {
		t.Errorf("reset: %+v", r)
	}
	if p := s.SetPortal(d.Key, "camera", "yes"); p.Error == "" {
		t.Error("portal without a store succeeded")
	}
	if err := s.Open("http://example.com"); err == nil {
		t.Error("opened a non-https link")
	}
	if _, err := s.Route(d.Key, core.RouteQuery{Command: "git"}); err != nil {
		t.Error(err)
	}

	// The flatpark-spawn switch on an app's page: on, then off again.
	d, _ = s.Detail(d.Key)
	if d.Spawn == nil || d.Spawn.On || d.Spawn.Carried != "0.4.0" {
		t.Fatalf("spawn panel: %+v", d.Spawn)
	}
	if pv, err := s.PreviewSpawn(d.Key, core.SpawnEdit{Op: "on"}); err != nil || !pv.Talk || pv.Level != "fallback" {
		t.Errorf("preview on: %+v %v", pv, err)
	}
	sr := s.SetSpawn(d.Key, core.SpawnEdit{Op: "on", Stamp: d.Spawn.Stamp, Revision: d.Revision})
	if sr.Error != "" || !sr.Effect.SwitchedOn || !sr.Detail.Spawn.On || sr.Detail.Spawn.Version != "0.4.0" {
		t.Fatalf("on: %+v", sr)
	}
	if sr := s.SetSpawn(d.Key, core.SpawnEdit{Op: "off", Stamp: d.Spawn.Stamp, Revision: d.Revision}); sr.Code != "conflict" {
		t.Errorf("stale off: %+v", sr)
	}
	d = sr.Detail
	if sr := s.SetSpawn(d.Key, core.SpawnEdit{Op: "off", Stamp: d.Spawn.Stamp, Revision: d.Revision}); sr.Error != "" || sr.Detail.Spawn.On || sr.Detail.HasOverride {
		t.Errorf("off: %+v", sr)
	}

	// The flatpark-spawn settings on the global page (always there), and
	// the codes the page words its messages by.
	g, _ := s.Detail("global")
	if g.Spawn == nil || g.Spawn.Root != sp.Root {
		t.Fatalf("global spawn tab: %+v", g.Spawn)
	}
	sr = s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "listed", Stamp: g.Spawn.Stamp})
	if sr.Error != "" || sr.Effect == nil || !sr.Effect.Global || sr.Detail.Spawn.Default != "listed" {
		t.Errorf("default: %+v", sr)
	}
	if sr := s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "full", Stamp: g.Spawn.Stamp}); sr.Code != "conflict" || sr.Detail == nil {
		t.Errorf("stale: %+v", sr)
	}
	if sr := s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "off", Stamp: sr.Detail.Spawn.Stamp}); sr.Error == "" {
		t.Errorf("default off: %+v", sr)
	}
	os.WriteFile(sp.Config, []byte("default: !!str full\n"), 0o644)
	g, _ = s.Detail("global")
	if sr := s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "explicit", Stamp: g.Spawn.Stamp}); sr.Code != "layout" {
		t.Errorf("layout: %+v", sr)
	}
	os.WriteFile(sp.Config, []byte("default: [\n"), 0o644)
	g, _ = s.Detail("global")
	if sr := s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "explicit", Stamp: g.Spawn.Stamp}); sr.Code != "invalid" || g.Spawn.Editable {
		t.Errorf("invalid: %+v", sr)
	}
}

// TestServiceGlobalDeny: the global page's layer edits through the
// service: preview, apply, undo, clear, recover.
func TestServiceGlobalDeny(t *testing.T) {
	flatpaktest.Skip(t)
	fp := flatpaktest.New(t)
	fp.Install(t, flatpaktest.App{ID: "org.example.X", Metadata: "[Application]\nname=org.example.X\nruntime=org.freedesktop.Platform/x86_64/26.08\n\n[Context]\nsockets=x11;\n"}, false)
	env := map[string]string{}
	for _, kv := range fp.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	sp := spawnconf.PathsIn(filepath.Join(fp.Root, "spawn-root"))
	p := core.New(core.Options{Env: installs.Env{Getenv: func(k string) string { return env[k] }, Home: fp.Home},
		FlatpakVersion: "1.18.6", SpawnRoot: sp.Root, SpawnPayload: spawnpayload.Fake("0.4.0")})
	s := NewService(p, "test", "")
	g, _ := s.Detail(core.GlobalKey)
	e := core.Edit{Op: "layer", Entry: "socket:x11", Value: "deny", Revision: g.Revision}
	pv := s.PreviewGlobal(e)
	if pv.Error != "" || len(pv.Preview.Affected) != 1 || pv.Preview.Affected[0].Hints[0] != "no-display" {
		t.Fatalf("preview %+v", pv)
	}
	r := s.Apply(core.GlobalKey, e)
	if r.Error != "" || r.Detail.Summary.Denied != 1 || !r.Detail.Summary.CanUndo {
		t.Fatalf("apply %+v", r)
	}
	if r := s.UndoGlobal(); r.Error != "" || r.Detail.HasOverride {
		t.Errorf("undo %+v", r)
	}
	if r := s.UndoGlobal(); r.Error == "" || r.Detail == nil {
		t.Errorf("second undo %+v", r)
	}
	r = s.Apply(core.GlobalKey, e)
	if r := s.ClearGlobalDenies("stale"); !r.Conflict {
		t.Errorf("stale clear %+v", r)
	}
	if r := s.ClearGlobalDenies(r.Detail.Revision); r.Error != "" || r.Detail.Summary.Denied != 0 {
		t.Errorf("clear %+v", r)
	}
	path := p.Paths().UserAppOverridePath("")
	os.WriteFile(path, []byte("[Context\n"), 0o644)
	g, _ = s.Detail(core.GlobalKey)
	if pv := s.PreviewGlobal(core.Edit{Op: "layer", Entry: "socket:x11", Value: "deny", Revision: g.Revision}); !pv.Broken {
		t.Errorf("broken preview %+v", pv)
	}
	if r := s.RecoverGlobal(g.Revision); r.Error != "" || len(r.Detail.Errors) != 0 {
		t.Errorf("recover %+v", r)
	}
}

// TestServiceDiskAndUninstall: the Disk tab's calls, opening only data
// directories, and uninstall through an injected runner (nothing runs).
func TestServiceDiskAndUninstall(t *testing.T) {
	flatpaktest.Skip(t)
	fp := flatpaktest.New(t)
	fp.Install(t, flatpaktest.App{ID: "org.example.Disk", Metadata: "[Application]\nname=org.example.Disk\nruntime=org.freedesktop.Platform/x86_64/26.08\n"}, false)
	env := map[string]string{}
	for _, kv := range fp.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	data := filepath.Join(fp.Home, ".var", "app", "org.example.Disk")
	os.MkdirAll(filepath.Join(data, "config"), 0o755)
	os.WriteFile(filepath.Join(data, "config", "x"), []byte("hello"), 0o644)
	os.MkdirAll(filepath.Join(fp.Home, ".var", "app", "org.example.Gone"), 0o755)
	var ran [][]string
	sp := spawnconf.PathsIn(filepath.Join(fp.Root, "spawn-root"))
	p := core.New(core.Options{Env: installs.Env{Getenv: func(k string) string { return env[k] }, Home: fp.Home},
		FlatpakVersion: "1.18.6", SpawnRoot: sp.Root, SpawnPayload: spawnpayload.Fake("0.4.0"),
		Run: func(_ context.Context, argv []string) (string, int, error) {
			ran = append(ran, argv)
			return "done\n", 0, nil
		}})
	s := NewService(p, "test", "")
	var opened []string
	s.OpenDirectory = func(p string) error { opened = append(opened, p); return nil }

	key := "user/org.example.Disk"
	if _, err := s.AppDisk(key, true); err != nil {
		t.Fatal(err)
	}
	s.GlobalDisk(true)
	for i := 0; i < 200; i++ {
		d, _ := s.AppDisk(key, false)
		g := s.GlobalDisk(false)
		if !d.Running && !g.Running {
			if d.Data.Size.Bytes != 5 || len(g.Leftovers) != 1 || g.Leftovers[0].ID != "org.example.Gone" {
				t.Errorf("disk %+v leftovers %+v", d.Data, g.Leftovers)
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := s.DiskRefresh(core.GlobalKey); err != nil {
		t.Error(err)
	}
	if err := s.OpenDir(data); err != nil || len(opened) != 1 || opened[0] != data {
		t.Errorf("open %v %v", err, opened)
	}
	for _, bad := range []string{"/etc", fp.Home, filepath.Join(data, "config")} {
		if err := s.OpenDir(bad); err == nil {
			t.Errorf("opened %s", bad)
		}
	}
	if len(opened) != 1 {
		t.Errorf("opened %v", opened)
	}

	// Outside a sandbox the host's flatpak runs directly (here: the stub).
	u, err := s.UninstallInfo(key)
	if err != nil || !u.Management.Active || !u.DataExists {
		t.Fatalf("info %+v %v", u, err)
	}
	r := s.Uninstall(key, core.UninstallOptions{})
	if r.Error != "" || !r.OK || len(ran) != 1 || strings.Join(ran[0], " ") != "flatpak uninstall -y --noninteractive --user app/org.example.Disk/x86_64/stable" || len(r.List) != 1 {
		t.Errorf("uninstall %+v ran %v", r, ran)
	}
}

// TestPrefsAndRestart: the settings page's language and theme are kept
// and change Env's language; Restart starts the new Parkland on the shown
// page before it quits.
func TestPrefsAndRestart(t *testing.T) {
	home := t.TempDir()
	p := core.New(core.Options{Env: installs.Env{Getenv: func(string) string { return "" }, Home: home}, FlatpakVersion: "1.18.6"})
	s := NewService(p, "test", SettingsKey)
	s.ConfigDir = filepath.Join(home, "cfg")
	s.lang = "zh"

	if e := s.Env(); e.Start != SettingsKey || e.Lang != "zh" || e.Prefs != (Prefs{}) {
		t.Errorf("env %+v", e)
	}
	e, err := s.SetPrefs(Prefs{Lang: "en", Theme: "dark"})
	if err != nil || e.Lang != "en" || e.SystemLang != "zh" || e.Prefs.Theme != "dark" {
		t.Errorf("set: %v %+v", err, e)
	}
	if _, err := s.SetPrefs(Prefs{Theme: "blue"}); err == nil || s.Env().Prefs.Theme != "dark" {
		t.Errorf("an invalid theme was taken: %v", err)
	}
	os.WriteFile(s.prefsFile(), []byte("{broken"), 0o644)
	if e := s.Env(); e.Lang != "zh" || e.Prefs != (Prefs{}) {
		t.Errorf("a broken file: %+v", e)
	}

	s.Spawn, s.Quit = nil, nil
	if s.Restart("global") == nil {
		t.Error("restarted without a window")
	}
	var argv []string
	quit := make(chan bool, 1)
	s.Spawn = func(a []string) error { argv = a; return nil }
	s.Quit = func() { quit <- true }
	if err := s.Restart("user/org.x.Y"); err != nil {
		t.Fatal(err)
	}
	<-quit
	if len(argv) != 4 || argv[1] != "--restarted" || AppArg(argv) != "user/org.x.Y" {
		t.Errorf("argv %q", argv)
	}
	s.Spawn = func([]string) error { return os.ErrPermission }
	s.Quit = func() { t.Error("quit after a failed spawn") }
	if s.Restart("") == nil {
		t.Error("no error from a failed spawn")
	}
}
