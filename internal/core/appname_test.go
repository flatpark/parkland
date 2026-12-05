package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/flatpark/parkland/internal/installs"
)

func TestUseMetainfoName(t *testing.T) {
	write := func(path, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	wine := filepath.Join(dir, "wine")
	write(filepath.Join(wine, "files/share/metainfo/org.example.Wine.metainfo.xml"),
		`<component type="desktop-application"><id>org.example.Wine</id><name>Wine</name><name xml:lang="zh_CN">葡萄酒</name>`+
			`<developer><name>Wine Project</name></developer></component>`)
	en := filepath.Join(dir, "en")
	write(filepath.Join(en, "files/share/metainfo/org.example.En.metainfo.xml"), `<component><id>org.example.En</id><name>Builder</name></component>`)
	fb := filepath.Join(dir, "fb")
	write(filepath.Join(fb, "files/share/metainfo/org.flatpak.Builder.metainfo.xml"), `<component><id>org.flatpak.Builder</id><name>Flatpak Builder Flatpak</name></component>`)
	broken := filepath.Join(dir, "broken")
	write(filepath.Join(broken, "files/share/metainfo/org.example.Broken.metainfo.xml"), "<component><name>")
	none := filepath.Join(dir, "none")

	zh := []string{"zh_CN.UTF-8", "zh_CN", "zh", "C"}
	for _, c := range []struct {
		id, deploy string
		langs      []string
		want       string
	}{
		{"org.example.Wine", wine, zh, "葡萄酒"},
		{"org.example.Wine", wine, []string{"en_US.UTF-8", "en_US", "en", "zh_CN", "C"}, "Wine"},
		{"org.example.Wine", wine, []string{"de_DE", "de", "C"}, "Wine"},
		{"org.example.Wine", wine, nil, "Wine"},
		{"org.example.En", en, zh, "Builder"},
		{"org.flatpak.Builder", fb, zh, "Flatpak Builder"},
		{"org.example.Broken", broken, zh, "From Desktop"},
		{"org.example.None", none, zh, "From Desktop"},
	} {
		a := &installs.App{ID: c.id, DeployDir: c.deploy, Name: "From Desktop"}
		useMetainfoName(a, c.langs)
		if a.Name != c.want {
			t.Errorf("%s %v: name = %q, want %q", c.id, c.langs, a.Name, c.want)
		}
	}
}
