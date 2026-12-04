package portal

import (
	"context"
	"fmt"
	"os"
	"syscall"

	"github.com/godbus/dbus/v5"
)

// The OpenURI portal (org.freedesktop.portal.Desktop), for showing a
// directory in the file manager. OpenURI itself refuses file:// URIs
// (xdg-desktop-portal desktop-portal/open-uri.c,
// resolve_scheme_and_content_type: "Not handling file uri"), so the
// directory goes as an open file descriptor to OpenFile, which launches
// the default app for inode/directory on the directory itself. Not
// OpenDirectory: that one opens the directory *containing* what the
// descriptor names (FileManager1.ShowItems), so ~/.var/app/<id> would
// open ~/.var/app with <id> selected.

// Names of the desktop portal.
const (
	DesktopBusName = "org.freedesktop.portal.Desktop"
	DesktopPath    = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	OpenURIIface   = "org.freedesktop.portal.OpenURI"
)

// OpenDirectory opens dir itself in the file manager through the portal, on the
// bus at address (the session bus when ""). It returns once the portal
// has taken the request (the file manager opens on its own).
func OpenDirectory(address, dir string) error {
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
	if !conn.SupportsUnixFDs() {
		return fmt.Errorf("the session bus does not pass file descriptors")
	}
	// Read-only: the portal refuses a writable descriptor unless asked to
	// open for writing.
	fd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: dir, Err: err}
	}
	defer syscall.Close(fd)
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	var handle dbus.ObjectPath
	return conn.Object(DesktopBusName, DesktopPath).CallWithContext(ctx, OpenURIIface+".OpenFile", 0,
		"", dbus.UnixFD(fd), map[string]dbus.Variant{}).Store(&handle)
}
