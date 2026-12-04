package main

import (
	"strings"
	"testing"
)

func TestWarnNoDisplay(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	var b strings.Builder
	warnNoDisplay(&b, env(nil))
	out := b.String()
	for _, want := range []string{"flatpak override --user --reset", "flatpak override --user --socket=wayland org.flatpark.Parkland"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, m := range []map[string]string{{"WAYLAND_DISPLAY": "wayland-0"}, {"DISPLAY": ":0"}} {
		b.Reset()
		warnNoDisplay(&b, env(m))
		if b.Len() != 0 {
			t.Errorf("%v: %s", m, b.String())
		}
	}
}
