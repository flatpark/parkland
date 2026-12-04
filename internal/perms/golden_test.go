package perms

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
)

// Golden tests: every case runs the real `/usr/bin/flatpak override --user`
// in an isolated installation and compares the file it writes, byte for
// byte, with ApplyOverride. Multi-step cases feed each step's output into
// the next, so loading and re-saving an existing file is covered too.

type goldenCase struct {
	name   string
	app    string     // "" = global override
	start  string     // initial file content ("" = no file)
	steps  [][]string // flags per `flatpak override` call
	groups []GroupID  // catalogue groups the case exercises
}

const testApp = "org.example.Golden"

func goldenCases() []goldenCase {
	var cases []goldenCase
	add := func(name string, groups []GroupID, steps ...[]string) {
		cases = append(cases, goldenCase{name: name, app: testApp, steps: steps, groups: groups})
	}
	f := func(flags ...string) []string { return flags }

	// Every toggle of the catalogue, on and off, alone and after the other.
	for _, e := range Catalog {
		if e.Type != Toggle {
			continue
		}
		on, off := toggleFlags(e)
		add("toggle/"+e.ID+"/on", []GroupID{e.Group}, f(on))
		add("toggle/"+e.ID+"/off", []GroupID{e.Group}, f(off))
		add("toggle/"+e.ID+"/on-then-off", []GroupID{e.Group}, f(on), f(off))
	}

	// Share
	add("share/both", []GroupID{GroupShare}, f("--share=network", "--unshare=ipc"))
	add("share/if", []GroupID{GroupShare}, f("--share-if=network:has-wayland"))

	// Socket
	add("socket/all-on", []GroupID{GroupSocket}, f(flagsOf("--socket=", SocketNames)...))
	add("socket/all-off", []GroupID{GroupSocket}, f(flagsOf("--nosocket=", SocketNames)...))
	add("socket/x11-resets-fallback", []GroupID{GroupSocket}, f("--socket=fallback-x11", "--socket=wayland"), f("--nosocket=x11"))
	add("socket/conditional", []GroupID{GroupSocket}, f("--socket-if=x11:!has-wayland", "--socket-if=x11:has-wayland"), f("--socket=pulseaudio"))
	add("socket/conditional-after-reset", []GroupID{GroupSocket}, f("--nosocket=x11", "--socket-if=x11:has-wayland"))
	add("socket/conditional-then-unconditional", []GroupID{GroupSocket}, f("--socket-if=x11:has-wayland"), f("--socket=x11"))

	// Device
	add("device/all-on", []GroupID{GroupDevice}, f(flagsOf("--device=", DeviceNames)...))
	add("device/if-input", []GroupID{GroupDevice}, f("--device-if=all:!has-input-device", "--device=input"))
	add("device/mixed", []GroupID{GroupDevice}, f("--device=dri", "--nodevice=all"), f("--device=kvm", "--nodevice=dri"))

	// Allow
	add("allow/all-on", []GroupID{GroupAllow}, f(flagsOf("--allow=", FeatureNames)...))
	add("allow/mixed", []GroupID{GroupAllow}, f("--allow=devel", "--disallow=multiarch"), f("--allow-if=bluetooth:has-usb-device"))

	// Filesystem
	add("fs/specials", []GroupID{GroupFilesystem}, f("--filesystem=host", "--filesystem=host-os:ro", "--filesystem=host-etc", "--filesystem=home:ro", "--filesystem=host-root"))
	add("fs/paths", []GroupID{GroupFilesystem}, f("--filesystem=~/Games:ro", "--filesystem=/opt/data:create", "--filesystem=xdg-download", "--filesystem=xdg-config/foo:ro", "--filesystem=xdg-run/pipewire-0", "--filesystem=xdg-documents/sub/dir:rw"))
	add("fs/normalise", []GroupID{GroupFilesystem}, f("--filesystem=~/a//b/./c/", "--filesystem=home/x", "--filesystem=~", "--filesystem=/srv/./x/.", "--filesystem=xdg-music/"))
	add("fs/escapes", []GroupID{GroupFilesystem}, f(`--filesystem=~/with\:colon:ro`, `--filesystem=~/back\\slash`, "--filesystem=~/spaced name", "--filesystem=~/文档:create", "--filesystem=~/semi;colon"))
	add("fs/revoke", []GroupID{GroupFilesystem}, f("--nofilesystem=home", "--nofilesystem=~/.ssh", "--nofilesystem=xdg-download:ro", "--nofilesystem=/media"))
	add("fs/reset", []GroupID{GroupFilesystem}, f("--filesystem=~/a", "--filesystem=xdg-pictures"), f("--nofilesystem=host:reset", "--filesystem=~/b"))
	add("fs/reset-host-reset-token", []GroupID{GroupFilesystem}, f("--nofilesystem=host-reset"))
	add("fs/reset-then-grant", []GroupID{GroupFilesystem}, f("--nofilesystem=host:reset"), f("--filesystem=host"), f("--filesystem=~/c:ro"))
	add("fs/mode-changes", []GroupID{GroupFilesystem}, f("--filesystem=~/m:ro"), f("--filesystem=~/m:create"), f("--nofilesystem=~/m"), f("--filesystem=~/m"))
	var many []string
	for i := 0; i < 60; i++ {
		many = append(many, fmt.Sprintf("--filesystem=~/dir%02d", i))
	}
	add("fs/many-resize", []GroupID{GroupFilesystem}, f(many[:30]...), f(many[30:]...), f("--nofilesystem=~/dir07", "--filesystem=xdg-videos:ro"))

	// Persistent
	add("persistent/list", []GroupID{GroupPersistent}, f("--persist=.foo", "--persist=.config/bar", "--persist=.mozilla"), f("--persist=.foo", "--persist=.zz"))

	// Environment
	add("env/set", []GroupID{GroupEnvironment}, f("--env=FOO=bar", "--env=EMPTY=", "--env=GTK_THEME=Adwaita:dark"))
	add("env/escapes", []GroupID{GroupEnvironment}, f("--env=LEAD=  two spaces", "--env=TAB=\tx", "--env=SEMI=a;b", `--env=BACK=a\b`, "--env=NL=a\nb", "--env=EQ=a=b"))
	add("env/unset", []GroupID{GroupEnvironment}, f("--unset-env=XDG_STATE_HOME", "--env=A=1"), f("--unset-env=A", "--env=B=2"), f("--env=XDG_STATE_HOME=/x"))
	var envs []string
	for i := 0; i < 25; i++ {
		envs = append(envs, fmt.Sprintf("--env=VAR_%d=%d", i, i))
	}
	add("env/many", []GroupID{GroupEnvironment}, f(envs...))

	// Bus policies
	add("session-bus/policies", []GroupID{GroupSessionBus}, f("--talk-name=org.freedesktop.Flatpak", "--own-name=org.example.Golden.Sub", "--no-talk-name=org.gnome.Shell", "--talk-name=org.mpris.MediaPlayer2.*"), f("--no-talk-name=org.freedesktop.Flatpak"))
	add("system-bus/policies", []GroupID{GroupSystemBus}, f("--system-talk-name=org.freedesktop.UPower", "--system-own-name=org.example.Sys", "--system-no-talk-name=org.freedesktop.login1"), f("--system-talk-name=org.freedesktop.login1"))
	var names []string
	for i := 0; i < 20; i++ {
		names = append(names, fmt.Sprintf("--talk-name=org.example.N%d", i))
	}
	add("session-bus/many", []GroupID{GroupSessionBus}, f(names...))

	// USB
	add("usb/queries", []GroupID{GroupUSB}, f("--usb=vnd:0123+dev:4567", "--usb=cls:03:*", "--usb=cls:0e:01", "--nousb=vnd:ABCD", "--nousb=all"))
	add("usb/all-and-list", []GroupID{GroupUSB}, f("--usb=all"), f("--usb-list=vnd:0001;!vnd:0002+dev:0003;bogus"))
	add("usb/canonical", []GroupID{GroupUSB}, f("--usb=dev:00ff+vnd:0x12", "--usb=vnd:FFFF", "--usb=vnd: fff", "--nousb=cls:0E:*"))

	// Extras that share the same files.
	add("policy/generic", nil, f("--add-policy=subsystem.key=v1", "--add-policy=subsystem.key=v2", "--add-policy=other.k=x"), f("--remove-policy=subsystem.key=v1"))
	add("a11y/own", nil, f("--a11y-own-name=org.example.Golden.A11y"), f("--socket=x11"))
	add("mixed/everything", Groups, f("--share=network", "--socket=wayland", "--nosocket=x11", "--device=dri", "--allow=devel",
		"--filesystem=xdg-download", "--nofilesystem=home", "--persist=.x", "--env=A=b", "--unset-env=C",
		"--talk-name=org.a.B", "--system-talk-name=org.c.D", "--usb=vnd:1234"))

	// Global overrides.
	cases = append(cases, goldenCase{name: "global/mixed", steps: [][]string{
		{"--nosocket=x11", "--filesystem=xdg-download:ro", "--env=GLOBAL=1"}, {"--nofilesystem=host:reset"},
	}, groups: []GroupID{GroupSocket, GroupFilesystem, GroupEnvironment}})

	// Existing files (in GLib layout) with things flatpak keeps or drops.
	start := func(name, content string, groups []GroupID, steps ...[]string) {
		cases = append(cases, goldenCase{name: name, app: testApp, start: content, steps: steps, groups: groups})
	}
	start("existing/unknown-keys-and-groups",
		"[Context]\nsockets=x11;\nx-custom=1\nfilesystems=home;\n\n[X-Custom Group]\nfoo=bar\nlist=a;b;\n\n[Environment]\nA=1\n",
		[]GroupID{GroupSocket, GroupFilesystem, GroupEnvironment}, f("--nosocket=x11", "--env=B=2"))
	start("existing/unknown-socket-and-filesystem",
		"[Context]\nsockets=x11;teleport;!future;\nfilesystems=bogus-location;~/ok;\n",
		[]GroupID{GroupSocket, GroupFilesystem}, f("--socket=wayland"))
	start("existing/conditionals-kept",
		"[Context]\nsockets=x11;if:x11:has-wayland;wayland;\ndevices=!all;all;if:all:!has-input-device;input;\n",
		[]GroupID{GroupSocket, GroupDevice}, f("--socket=pulseaudio"))
	start("existing/conditional-without-compat-entry",
		"[Context]\nsockets=if:x11:!has-wayland;\n",
		[]GroupID{GroupSocket}, f("--socket=pulseaudio"))
	start("existing/groups-out-of-order",
		"[Environment]\nZ=1\n\n[Context]\nshared=network;\n\n[Session Bus Policy]\norg.x.Y=talk\n",
		[]GroupID{GroupEnvironment, GroupSessionBus}, f("--talk-name=org.x.Z"))
	start("existing/only-unknown-group",
		"[X-Other]\nk=v\n",
		[]GroupID{GroupSocket}, f("--socket=x11"))
	start("existing/a11y-dropped-on-resave",
		"[Context]\nsockets=x11;\n\n[Accessibility Bus Policy]\norg.a11y.X=own\n",
		[]GroupID{GroupSocket}, f("--socket=wayland"))
	start("existing/policy-none-and-see",
		"[Session Bus Policy]\norg.a.B=see\norg.c.D=none\norg.e.F=bogus\n",
		[]GroupID{GroupSessionBus}, f("--talk-name=org.g.H"))
	start("existing/empty-file", "", []GroupID{GroupShare}, f("--share=ipc"))
	return cases
}

func toggleFlags(e Entry) (on, off string) {
	switch e.Kind {
	case KindShare:
		return "--share=" + e.Name, "--unshare=" + e.Name
	case KindSocket:
		return "--socket=" + e.Name, "--nosocket=" + e.Name
	case KindDevice:
		return "--device=" + e.Name, "--nodevice=" + e.Name
	case KindFeature:
		return "--allow=" + e.Name, "--disallow=" + e.Name
	case KindFilesystem:
		if e.Name == HostReset {
			return "--nofilesystem=host:reset", "--nofilesystem=host"
		}
		return "--filesystem=" + e.Name, "--nofilesystem=" + e.Name
	}
	panic(e.ID)
}

func flagsOf(prefix string, names []string) []string {
	var out []string
	for _, n := range names {
		out = append(out, prefix+n)
	}
	return out
}

func TestOverrideMatchesFlatpak(t *testing.T) {
	flatpaktest.Skip(t)
	env := flatpaktest.New(t)
	cases := goldenCases()
	compared := 0
	covered := map[GroupID]int{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var want, got []byte
			if tc.start != "" || strings.HasPrefix(tc.name, "existing/") {
				want = []byte(tc.start)
				got = []byte(tc.start)
			}
			for i, flags := range tc.steps {
				want = env.Override(t, false, tc.app, want, flags...)
				var err error
				got, err = ApplyOverride(got, flags...)
				if err != nil {
					t.Fatalf("step %d %v: %v", i, flags, err)
				}
				compared++
				if string(got) != string(want) {
					t.Fatalf("step %d %v differs from flatpak override\n--- flatpak\n%s--- ours\n%s", i, flags, want, got)
				}
			}
			for _, g := range tc.groups {
				covered[g]++
			}
		})
	}
	for _, g := range Groups {
		if covered[g] == 0 {
			t.Errorf("no golden case covers group %s", g)
		}
	}
	t.Logf("compared %d override files from %d cases with %s", compared, len(cases), flatpaktest.Binary)
}

// Flags flatpak rejects must be rejected here too.
func TestOverrideRejectsLikeFlatpak(t *testing.T) {
	env := flatpaktest.New(t)
	bad := [][]string{
		{"--socket=teleport"}, {"--share=everything"}, {"--device=gpu"}, {"--allow=root"},
		{"--socket-if=fallback-x11:has-wayland"}, {"--socket-if=x11"},
		{"--filesystem=/"}, {"--filesystem=relative/path"}, {"--filesystem=~/../etc"}, {"--filesystem=host:reset"},
		{"--filesystem=host-reset"}, {"--nofilesystem=home:reset"}, {"--nofilesystem=host-reset:ro"},
		{"--filesystem=~/bad\x01char"},
		{"--env=NOVALUE"}, {"--env==x"}, {"--unset-env=A=B"},
		{"--talk-name=nodots"}, {"--talk-name=:1.23"}, {"--own-name=org..x"}, {"--system-talk-name=1org.x"},
		{"--usb=vnd:12"}, {"--usb=vnd:+fff"}, {"--usb=dev:1234"}, {"--usb=all+vnd:1234"}, {"--usb=vnd:1234+vnd:5678"}, {"--nousb=cls:3:*"}, {"--usb="},
		{"--add-policy=nodot=v"}, {"--add-policy=a.b=!v"}, {"--remove-policy=a.b"},
		{"--persist=bad\x7f"},
		{"--no-such-flag=1"},
	}
	for _, flags := range bad {
		_, errFlatpak := env.Run(append([]string{"override", "--user"}, append(flags, testApp)...)...)
		_, errOurs := ApplyOverride(nil, flags...)
		if (errFlatpak == nil) != (errOurs == nil) {
			t.Errorf("%q: flatpak error %v, ours %v", flags, errFlatpak, errOurs)
		}
	}
}
