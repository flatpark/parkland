package portal

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

// busConfig is the session bus configuration (/usr/share/dbus-1/session.conf)
// without service directories: nothing is ever activated on the private
// bus, so the real xdg-permission-store (and its database in the user's
// data directory) cannot be started by a test by accident.
const busConfig = `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:path=%s</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`

// privateBus starts a dbus-daemon of its own in a temporary directory and
// returns its address. DBUS_SESSION_BUS_ADDRESS points at it for the test,
// so even a stray session-bus connection lands there.
func privateBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed")
	}
	dir := t.TempDir()
	sock := filepath.Join(dir, "bus")
	conf := filepath.Join(dir, "bus.conf")
	if err := os.WriteFile(conf, []byte(fmt.Sprintf(busConfig, sock)), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(daemon, "--config-file="+conf, "--nofork", "--print-address=1")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "XDG_DATA_HOME=" + filepath.Join(dir, "data"),
		"XDG_RUNTIME_DIR=" + dir}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon: %v", err)
	}
	addr := strings.TrimSpace(line)
	if !strings.Contains(addr, dir) {
		t.Fatalf("private bus address %q is not below %s", addr, dir)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	return addr
}

// fakeStore is an in-memory PermissionStore with the behaviour of
// document-portal/xdg-permission-store.c that the client relies on.
type fakeStore struct {
	mu     sync.Mutex
	tables map[string]map[string]fakeEntry
	calls  []string
}

type fakeEntry struct {
	perms map[string][]string
	data  dbus.Variant
}

func notFound(msg string) *dbus.Error {
	return dbus.NewError(ErrNotFound, []any{msg})
}

func (f *fakeStore) log(s string) { f.calls = append(f.calls, s) }

func (f *fakeStore) Lookup(table, id string) (map[string][]string, dbus.Variant, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("Lookup " + table + " " + id)
	e, ok := f.tables[table][id]
	if !ok {
		return nil, dbus.MakeVariant(byte(0)), notFound("No entry for " + id)
	}
	cp := map[string][]string{}
	for k, v := range e.perms {
		cp[k] = append([]string(nil), v...)
	}
	data := e.data
	if data.Signature().Empty() {
		data = dbus.MakeVariant(byte(0))
	}
	return cp, data, nil
}

func (f *fakeStore) entry(table, id string, create bool) (fakeEntry, *dbus.Error) {
	if f.tables[table] == nil {
		f.tables[table] = map[string]fakeEntry{}
	}
	e, ok := f.tables[table][id]
	if !ok {
		if !create {
			return e, notFound("Id " + id + " not found")
		}
		e = fakeEntry{perms: map[string][]string{}, data: dbus.MakeVariant(byte(0))}
	}
	return e, nil
}

func (f *fakeStore) SetPermission(table string, create bool, id, app string, perms []string) *dbus.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log(fmt.Sprintf("SetPermission %s %s %s %v", table, id, app, perms))
	e, err := f.entry(table, id, create)
	if err != nil {
		return err
	}
	e.perms[app] = append([]string(nil), perms...)
	f.tables[table][id] = e
	return nil
}

func (f *fakeStore) DeletePermission(table, id, app string) *dbus.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("DeletePermission " + table + " " + id + " " + app)
	e, ok := f.tables[table][id]
	if !ok {
		return notFound("No entry for " + id)
	}
	delete(e.perms, app)
	return nil
}

func (f *fakeStore) Set(table string, create bool, id string, perms map[string][]string, data dbus.Variant) *dbus.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log(fmt.Sprintf("Set %s %s %d apps", table, id, len(perms)))
	if _, err := f.entry(table, id, create); err != nil {
		return err
	}
	f.tables[table][id] = fakeEntry{perms: perms, data: data}
	return nil
}

func (f *fakeStore) get(table, id, app string) ([]string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.tables[table][id].perms[app]
	return v, ok
}

// serveFake exports a fake store on the bus at addr; version is its
// interface version (1 lacks DeletePermission).
func serveFake(t *testing.T, addr string, version uint32) *fakeStore {
	t.Helper()
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	f := &fakeStore{tables: map[string]map[string]fakeEntry{}}
	methods := map[string]any{
		"Lookup":        f.Lookup,
		"SetPermission": f.SetPermission,
		"Set":           f.Set,
	}
	if version >= 2 {
		methods["DeletePermission"] = f.DeletePermission
	}
	if err := conn.ExportMethodTable(methods, ObjectPath, Interface); err != nil {
		t.Fatal(err)
	}
	props := prop.Map{Interface: {"version": {Value: version, Writable: false, Emit: prop.EmitFalse}}}
	p, err := prop.Export(conn, ObjectPath, props)
	if err != nil {
		t.Fatal(err)
	}
	node := &introspect.Node{Interfaces: []introspect.Interface{introspect.IntrospectData,
		prop.IntrospectData, {Name: Interface, Properties: p.Introspection(Interface)}}}
	conn.Export(introspect.NewIntrospectable(node), ObjectPath, "org.freedesktop.DBus.Introspectable")
	reply, err := conn.RequestName(BusName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("own %s: %v %v", BusName, reply, err)
	}
	return f
}

// realStore runs the system's xdg-permission-store on the private bus with
// its database in a temporary XDG_DATA_HOME; it is skipped when the binary
// is not installed.
func realStore(t *testing.T, addr string) string {
	t.Helper()
	bin := ""
	for _, p := range []string{"/usr/libexec/xdg-permission-store", "/usr/lib/xdg-permission-store"} {
		if _, err := os.Stat(p); err == nil {
			bin = p
		}
	}
	if bin == "" {
		t.Skip("xdg-permission-store not installed")
	}
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	cmd := exec.Command(bin)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "XDG_DATA_HOME=" + data,
		"XDG_CONFIG_HOME=" + filepath.Join(dir, "config"), "XDG_RUNTIME_DIR=" + dir,
		"DBUS_SESSION_BUS_ADDRESS=" + addr}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for i := 0; ; i++ {
		var has bool
		if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, BusName).Store(&has); err == nil && has {
			break
		}
		if i == 100 {
			t.Fatal("xdg-permission-store did not appear on the private bus")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return data
}

// fakeOpenURI records OpenFile calls: the directory the descriptor
// names, whether it was opened read-only, and the activation token. It
// has no OpenDirectory, which would show the parent directory instead.
type fakeOpenURI struct {
	mu     sync.Mutex
	dirs   []string
	ro     []bool
	tokens []string
}

func (f *fakeOpenURI) OpenFile(parent string, fd dbus.UnixFD, opts map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	path, _ := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", fd))
	fl, _, _ := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFL, 0)
	syscall.Close(int(fd))
	tok := "<none>"
	if v, ok := opts["activation_token"]; ok {
		tok, _ = v.Value().(string)
	}
	f.mu.Lock()
	f.dirs = append(f.dirs, path)
	f.ro = append(f.ro, int(fl)&syscall.O_ACCMODE == syscall.O_RDONLY)
	f.tokens = append(f.tokens, tok)
	f.mu.Unlock()
	return "/org/freedesktop/portal/desktop/request/1_1/t", nil
}

// fakeFileManager records ShowFolders calls; fail makes them fail.
type fakeFileManager struct {
	mu    sync.Mutex
	calls [][2]string // uri, startup id
	fail  bool
}

func (f *fakeFileManager) ShowFolders(uris []string, startup string) *dbus.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range uris {
		f.calls = append(f.calls, [2]string{u, startup})
	}
	if f.fail {
		return dbus.MakeFailedError(fmt.Errorf("no window"))
	}
	return nil
}

// openBus is a private bus with the fake portal on it, and the fake file
// manager when fm is not nil.
func openBus(t *testing.T, fm *fakeFileManager) (string, *fakeOpenURI) {
	t.Helper()
	addr := privateBus(t)
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	f := &fakeOpenURI{}
	if err := conn.Export(f, DesktopPath, OpenURIIface); err != nil {
		t.Fatal(err)
	}
	names := []string{DesktopBusName}
	if fm != nil {
		if err := conn.Export(fm, FileManagerPath, FileManagerBusName); err != nil {
			t.Fatal(err)
		}
		names = append(names, FileManagerBusName)
	}
	for _, n := range names {
		if r, err := conn.RequestName(n, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("name %s: %v %v", n, r, err)
		}
	}
	return addr, f
}

// Without a file manager on the bus: the portal's OpenFile, read-only,
// with the token when there is one and no activation_token without.
func TestOpenDirectoryPortal(t *testing.T) {
	addr, f := openBus(t, nil)
	dir := t.TempDir()
	if err := OpenDirectory(addr, dir, "tok-1"); err != nil {
		t.Fatal(err)
	}
	if err := OpenDirectory(addr, dir, ""); err != nil {
		t.Fatal(err)
	}
	if len(f.dirs) != 2 || f.dirs[0] != dir || !f.ro[0] || f.tokens[0] != "tok-1" || f.tokens[1] != "<none>" {
		t.Errorf("calls %v read-only %v tokens %v", f.dirs, f.ro, f.tokens)
	}
	if err := OpenDirectory(addr, filepath.Join(dir, "none"), ""); err == nil {
		t.Error("missing directory")
	}
}

// With a file manager: ShowFolders on the directory itself with the
// token, and the portal untouched; when ShowFolders fails, the portal.
func TestOpenDirectoryFileManager(t *testing.T) {
	fm := &fakeFileManager{}
	addr, f := openBus(t, fm)
	dir := filepath.Join(t.TempDir(), "org.example.A b")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := OpenDirectory(addr, dir, "tok-2"); err != nil {
		t.Fatal(err)
	}
	want := [2]string{"file://" + strings.ReplaceAll(dir, " ", "%20"), "tok-2"}
	if len(fm.calls) != 1 || fm.calls[0] != want || len(f.dirs) != 0 {
		t.Errorf("file manager %v (want %v), portal %v", fm.calls, want, f.dirs)
	}
	if err := OpenDirectory(addr, filepath.Join(dir, "none"), ""); err == nil || len(fm.calls) != 1 {
		t.Errorf("missing directory: %v, file manager %v", err, fm.calls)
	}
	fm.fail = true
	if err := OpenDirectory(addr, dir, "tok-3"); err != nil {
		t.Fatal(err)
	}
	if len(f.dirs) != 1 || f.dirs[0] != dir || f.tokens[0] != "tok-3" {
		t.Errorf("fallback: portal %v tokens %v", f.dirs, f.tokens)
	}
}
