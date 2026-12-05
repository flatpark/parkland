package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestFixtureDumps writes the --dump output of one rich isolated fixture
// to $FPM_DUMP_DIR (scripts/shots/dumps.sh, scripts/smoke-page.mjs): an
// app with FlatPark suggestions and a newer release in its remote's
// catalogue, an app with a flatpark-spawn panel and the packager's
// suggestion, left-over data, runtimes. Without the variable it only
// builds the fixture.
func TestFixtureDumps(t *testing.T) {
	f := optFixture(t)
	va := filepath.Join(f.fp.Home, ".var", "app")
	put(t, va, map[string]string{
		"org.example.Plain/config/plain.ini":   "p",
		"org.example.Plain/cache/blob":         string(make([]byte, 300000)),
		optID + "/config/options.json":         string(make([]byte, 42000)),
		optID + "/cache/speech/voice.bin":      string(make([]byte, 900000)),
		optID + "/data/history.db":             string(make([]byte, 120000)),
		"org.example.Gone/data/left.db":        string(make([]byte, 7000000)),
		"com.example.LongGone/config/settings": "s",
		"io.example.OldGame/data/saves/slot1":  string(make([]byte, 2500000)),
	})
	put(t, f.fp.Home, map[string]string{"Games/save.dat": string(make([]byte, 1234))})
	fakePlatform(t, f.fp.UserDir, "org.freedesktop.Platform/x86_64/26.08")
	fakeRuntime(t, f.fp.UserDir, "org.freedesktop.Platform.GL.default/x86_64/26.08", "runtime/org.freedesktop.Platform/x86_64/26.08")
	fakeRuntime(t, f.fp.UserDir, "org.gnome.Platform/x86_64/49", "")
	dir := filepath.Join(f.fp.UserDir, "appstream", "test", "x86_64", "active")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "appstream.xml"), []byte(`<components><component><id>`+optID+`</id><releases>
<release version="1.3.0" timestamp="1796169600"><description><p>Network printers.</p><p xml:lang="zh_CN">支持网络打印机。</p></description></release>
<release version="1.2.0" timestamp="1795651200"/></releases>
<bundle type="flatpak">app/`+optID+`/x86_64/stable</bundle></component></components>`), 0o644)
	f.deploySpawn(t) // the global page's flatpark-spawn tab
	os.MkdirAll(filepath.Dir(f.spawn.Config), 0o755)
	os.WriteFile(f.spawn.Config, []byte("# my settings\ndefault: explicit\nshims: [nvim, rg]\nlocal: [python3]\napps:\n  org.example.Spawned:\n    level: listed\n    forward: [git]\n"), 0o644)
	// One suggestion on (speech, in the user override), one half on.
	f.fp.Override(t, false, optID, nil, "--socket=pulseaudio")
	f.p.Rescan()
	d, err := f.p.Detail(optKey)
	if err != nil {
		t.Fatal(err)
	}
	if d.About == nil || len(d.About.Newer) != 1 || len(d.Options) != 5 {
		t.Fatalf("fixture page %+v", d.About)
	}
	writeDumps(t, f.p, optKey, "user/org.example.Spawned", "user/org.example.Plain", "system/org.example.Sys", GlobalKey)
}

// TestGlobalDenyDumps writes the global deny data set to
// $FPM_DUMP_DIR_GDENY (scripts/shots/dumps.sh): a global override that
// denies x11 and the network, an app whose own override allows x11 again,
// Parkland itself, and the question before denying wayland (preview.json).
func TestGlobalDenyDumps(t *testing.T) {
	dir := os.Getenv("FPM_DUMP_DIR_GDENY")
	f := globalFixture(t)
	f.fp.Override(t, false, "", nil, "--nosocket=x11", "--unshare=network", "--filesystem=xdg-download")
	f.fp.Override(t, false, "org.example.Plain", nil, "--socket=x11")
	f.p.Rescan()
	pv, err := f.p.PreviewGlobal(layer("socket:wayland", "deny", ""))
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Affected) == 0 {
		t.Fatalf("nothing affected: %+v", pv)
	}
	if dir == "" {
		return
	}
	t.Setenv("FPM_DUMP_DIR", dir)
	writeDumps(t, f.p, "user/org.example.Plain", "user/org.example.Spawned", "system/org.example.Sys", GlobalKey)
	data, err := json.MarshalIndent(pv, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "preview.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}
