package core

import (
	"testing"
)

func termOf(t *testing.T, idx *PermIndex, id string) *PermTerm {
	t.Helper()
	for i := range idx.Terms {
		if idx.Terms[i].ID == id {
			return &idx.Terms[i]
		}
	}
	t.Fatalf("no term %s", id)
	return nil
}

func TestPermissionIndex(t *testing.T) {
	f := newFixture(t)
	const plain, spawned, sys = "user/org.example.Plain", "user/org.example.Spawned", "system/org.example.Sys"

	idx := f.p.PermissionIndex()
	net := termOf(t, idx, "share:network")
	if h, ok := net.Apps[plain]; !ok || !h.Granted || h.Source != "manifest" || h.Value != "on" {
		t.Errorf("network: Plain = %+v", h)
	}
	if len(net.Apps) != 1 {
		t.Errorf("network: %v", net.Apps)
	}
	if net.Common != 1 || net.Label == nil || net.Label.En != "Network" {
		t.Errorf("network term: %+v", net)
	}
	// ~/Downloads: Plain names it, Spawned reaches it through home.
	dl := termOf(t, idx, "filesystem:other=xdg-download")
	if h := dl.Apps[plain]; !h.Granted || h.Via != "" || h.Value != "rw" {
		t.Errorf("download: Plain = %+v", h)
	}
	if h := dl.Apps[spawned]; !h.Granted || h.Via != "home" {
		t.Errorf("download: Spawned = %+v", h)
	}
	if dl.Path != "~/Downloads" {
		t.Errorf("download path = %q", dl.Path)
	}
	// ~/.ssh is listed though no app names it.
	if ssh := termOf(t, idx, "filesystem:other=~/.ssh"); len(ssh.Apps) != 1 || ssh.Apps[spawned].Via != "home" {
		t.Errorf("ssh: %v", ssh.Apps)
	}
	if h := termOf(t, idx, "filesystem:other=~/Games").Apps[plain]; h.Value != "ro" {
		t.Errorf("games: %+v", h)
	}
	if h := termOf(t, idx, "session-bus=org.freedesktop.Flatpak").Apps[spawned]; !h.Granted || h.Value != "talk" {
		t.Errorf("flatpak bus: %+v", h)
	}
	if h := termOf(t, idx, "environment=PLAIN").Apps[plain]; !h.Granted {
		t.Errorf("env: %+v", h)
	}
	if h := termOf(t, idx, "socket:x11").Apps[sys]; !h.Granted {
		t.Errorf("x11: Sys = %+v", h)
	}

	// The global override denies the network, Plain's own override revokes
	// ~/Downloads and gives Sys the whole session bus and host.
	f.fp.Override(t, false, "", nil, "--unshare=network")
	f.fp.Override(t, false, "org.example.Plain", nil, "--nofilesystem=xdg-download")
	f.fp.Override(t, false, "org.example.Sys", nil, "--socket=session-bus", "--filesystem=host")
	idx = f.p.PermissionIndex()
	if h := termOf(t, idx, "share:network").Apps[plain]; h.Granted || h.Source != "user-global" || !h.Changed {
		t.Errorf("denied network: %+v", h)
	}
	if h := termOf(t, idx, "filesystem:other=xdg-download").Apps[plain]; h.Granted || h.Source != "user-app" || h.Value != "rw" {
		t.Errorf("revoked download: %+v", h)
	}
	if h := termOf(t, idx, "filesystem:other=xdg-download").Apps[sys]; !h.Granted || h.Via != "host" || h.Source != "user-app" {
		t.Errorf("download via host: %+v", h)
	}
	if h := termOf(t, idx, "filesystem:home").Apps[sys]; !h.Granted || h.Via != "host" {
		t.Errorf("home via host: %+v", h)
	}
	if h := termOf(t, idx, "session-bus=org.freedesktop.Flatpak").Apps[sys]; !h.Granted || h.Via != "session-bus" {
		t.Errorf("bus via socket: %+v", h)
	}
	if h := termOf(t, idx, "socket:session-bus").Apps[sys]; !h.Granted || !h.Changed || h.Source != "user-app" {
		t.Errorf("session bus: %+v", h)
	}
}

func TestHostCovers(t *testing.T) {
	for _, c := range []struct {
		entry, path string
		want        bool
	}{
		{"host", "/home/u/x", true},
		{"host", "/usr/share", false},
		{"host", "/mnt/data", true},
		{"host-os", "/usr/share", true},
		{"host-etc", "/etc/hosts", true},
		{"host-etc", "/home/u", false},
		{"host-root", "/usr", true},
	} {
		if got := hostCovers(c.entry, c.path); got != c.want {
			t.Errorf("hostCovers(%s, %s) = %v", c.entry, c.path, got)
		}
	}
}
