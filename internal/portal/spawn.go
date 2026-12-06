package portal

import (
	"fmt"

	"github.com/godbus/dbus/v5"
)

// The Flatpak portal (flatpak-portal, org.freedesktop.portal.Flatpak),
// which every sandbox may talk to. Its Spawn starts a command of the
// calling app in a new sandbox: flatpak run on the app's ref, so the new
// sandbox reads the app's overrides again. Parkland restarts itself this
// way after the management mode changes its own override.
const (
	FlatpakBusName = "org.freedesktop.portal.Flatpak"
	FlatpakPath    = dbus.ObjectPath("/org/freedesktop/portal/Flatpak")
	FlatpakIface   = "org.freedesktop.portal.Flatpak"

	// spawnLatestVersion runs the newest installed commit of the app
	// (FLATPAK_SPAWN_FLAGS_LATEST_VERSION), so a restart also picks up an
	// update installed while Parkland ran.
	spawnLatestVersion = 1 << 1
)

// bytestring is a D-Bus "ay" path or argument: NUL-terminated.
func bytestring(s string) []byte { return append([]byte(s), 0) }

// Spawn starts argv (argv[0] a path inside the sandbox) in a new sandbox
// of the calling app, on the bus at address (the session bus when ""). It
// returns once the portal has started it; the new process outlives the
// caller.
func Spawn(address string, argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("spawn: nothing to run")
	}
	var conn *dbus.Conn
	var err error
	if address == "" {
		conn, err = dbus.ConnectSessionBus()
	} else {
		conn, err = dbus.Connect(address)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	args := make([][]byte, len(argv))
	for i, a := range argv {
		args[i] = bytestring(a)
	}
	var pid uint32
	err = conn.Object(FlatpakBusName, FlatpakPath).Call(FlatpakIface+".Spawn", 0,
		bytestring("/"), args, map[uint32]dbus.UnixFD{}, map[string]string{},
		uint32(spawnLatestVersion), map[string]dbus.Variant{}).Store(&pid)
	if err != nil {
		return fmt.Errorf("flatpak portal: %w", err)
	}
	return nil
}

// WaitNameReleased waits until nobody owns name on the session bus, or
// until tries checks (one every interval) found it still owned; false
// then. A restarted Parkland waits so for the old window's single-instance
// name before it opens its own.
func WaitNameReleased(name string, tries int, interval func()) bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return true
	}
	defer conn.Close()
	for i := 0; i < tries; i++ {
		var has bool
		if conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, name).Store(&has) != nil || !has {
			return true
		}
		interval()
	}
	return false
}
