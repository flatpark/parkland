package portal

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

// fakeFlatpak records Spawn calls.
type fakeFlatpak struct {
	cwd   []byte
	argv  [][]byte
	flags uint32
}

func (f *fakeFlatpak) Spawn(cwd []byte, argv [][]byte, fds map[uint32]dbus.UnixFD, envs map[string]string, flags uint32, opts map[string]dbus.Variant) (uint32, *dbus.Error) {
	f.cwd, f.argv, f.flags = cwd, argv, flags
	return 42, nil
}

// TestSpawn: the argv goes as NUL-terminated byte strings, with the
// latest-version flag; without the portal Spawn fails.
func TestSpawn(t *testing.T) {
	addr := privateBus(t)
	if err := Spawn(addr, []string{"/app/bin/x"}); err == nil {
		t.Error("no error without the portal")
	}
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	f := &fakeFlatpak{}
	if err := conn.Export(f, FlatpakPath, FlatpakIface); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.RequestName(FlatpakBusName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	if err := Spawn(addr, []string{"/app/bin/x", "--restarted", "--app", "global"}); err != nil {
		t.Fatal(err)
	}
	if string(f.cwd) != "/\x00" || len(f.argv) != 4 || string(f.argv[0]) != "/app/bin/x\x00" || string(f.argv[3]) != "global\x00" || f.flags != spawnLatestVersion {
		t.Errorf("cwd %q argv %q flags %d", f.cwd, f.argv, f.flags)
	}
	if Spawn(addr, nil) == nil {
		t.Error("spawned nothing")
	}
}
