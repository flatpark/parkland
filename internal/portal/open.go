package portal

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"syscall"

	"github.com/godbus/dbus/v5"
)

// Opening a directory in the file manager, the directory itself and not
// its parent with it selected.
//
// First the desktop's file manager, org.freedesktop.FileManager1.ShowFolders
// (Nautilus, Dolphin, Nemo, Thunar, Caja, ...): the file manager the
// desktop registers, whatever the default app for inode/directory is (an
// editor such as VS Code often claims that type). The path is the same
// inside the sandbox and on the host: Parkland opens only directories of
// ~/.var/app, which it sees at the host's path.
//
// Then the OpenURI portal (org.freedesktop.portal.Desktop), when no file
// manager owns that name or the sandbox may not talk to it. OpenURI itself
// refuses file:// URIs (xdg-desktop-portal desktop-portal/open-uri.c,
// resolve_scheme_and_content_type: "Not handling file uri"), so the
// directory goes as an open file descriptor to OpenFile, which launches
// the default app for inode/directory on the directory itself without an
// app chooser (should_use_default_app). Not OpenDirectory: that one shows
// the directory *containing* what the descriptor names
// (FileManager1.ShowItems), so ~/.var/app/<id> would open ~/.var/app with
// <id> selected.
//
// Both take an activation token (xdg-activation on Wayland, a startup id
// on X11) from the window the user clicked in: without one GNOME and KDE
// keep the file manager behind Parkland and only notify that it is ready
// (parkland#3).

// Names of the desktop portal and the file manager interface.
const (
	DesktopBusName = "org.freedesktop.portal.Desktop"
	DesktopPath    = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	OpenURIIface   = "org.freedesktop.portal.OpenURI"

	FileManagerBusName = "org.freedesktop.FileManager1"
	FileManagerPath    = dbus.ObjectPath("/org/freedesktop/FileManager1")
)

// OpenDirectory opens dir itself in the file manager, on the bus at
// address (the session bus when ""); token is the activation token that
// brings the file manager to the front ("" for none). It returns once the
// file manager or the portal has taken the request.
func OpenDirectory(address, dir, token string) error {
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
	// Read-only: the portal refuses a writable descriptor unless asked to
	// open for writing. Opened first either way, so a missing directory is
	// an error before any file manager window opens.
	fd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: dir, Err: err}
	}
	defer syscall.Close(fd)
	if showFolder(conn, dir, token) == nil {
		return nil
	}
	if !conn.SupportsUnixFDs() {
		return fmt.Errorf("the session bus does not pass file descriptors")
	}
	opts := map[string]dbus.Variant{}
	if token != "" {
		opts["activation_token"] = dbus.MakeVariant(token)
	}
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	var handle dbus.ObjectPath
	return conn.Object(DesktopBusName, DesktopPath).CallWithContext(ctx, OpenURIIface+".OpenFile", 0,
		"", dbus.UnixFD(fd), opts).Store(&handle)
}

// showFolder asks FileManager1 to show dir. Any error means the portal
// next: nobody owns the name (ServiceUnknown, also what the sandbox's bus
// proxy answers without --talk-name), or the file manager failed.
func showFolder(conn *dbus.Conn, dir, token string) error {
	uri := (&url.URL{Scheme: "file", Path: dir}).String()
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	return conn.Object(FileManagerBusName, FileManagerPath).CallWithContext(ctx, FileManagerBusName+".ShowFolders", 0,
		[]string{uri}, token).Err
}
