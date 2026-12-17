package perms

import (
	"strconv"
	"strings"
)

// The permission catalogue: every item of the design's "Flatseal 对等清单"
// (Portals excepted, they live in the permission store), with the override
// key it maps to, the UI group, labels and the first flatpak release that
// understands it.
//
// Versions come from flatpak's NEWS file (flatpak 1.18.6 tarball); each
// entry's VersionSource names the NEWS section. Overrides themselves exist
// since 0.4.0 ("You can now override application metadata on a system and
// per-user level", NEWS "Major changes in 0.4.0"); items older than that,
// or older than the start of NEWS, have MinVersion "0.4.0".

// GroupID is a UI group, in Flatseal's order.
type GroupID string

const (
	GroupShare       GroupID = "share"
	GroupSocket      GroupID = "socket"
	GroupDevice      GroupID = "device"
	GroupAllow       GroupID = "allow"
	GroupFilesystem  GroupID = "filesystem"
	GroupPersistent  GroupID = "persistent"
	GroupEnvironment GroupID = "environment"
	GroupSystemBus   GroupID = "system-bus"
	GroupSessionBus  GroupID = "session-bus"
	GroupUSB         GroupID = "usb"
)

// Groups lists the UI groups in display order.
var Groups = []GroupID{GroupShare, GroupSocket, GroupDevice, GroupAllow, GroupFilesystem,
	GroupPersistent, GroupEnvironment, GroupSystemBus, GroupSessionBus, GroupUSB}

// Type is how an entry is edited.
type Type int

const (
	Toggle Type = iota // on/off
	List               // a list of values
)

// Entry is one catalogue item.
type Entry struct {
	ID    string  // stable identifier, e.g. "socket:x11", "filesystem:other"
	Group GroupID // UI group
	Type  Type
	Kind  ItemKind // what it edits
	Name  string   // toggles: the permission name ("x11", "host")
	// Key is where it lives in an override file, "[Group] key" or "[Group]".
	Key         string
	Flag        string // flatpak override spelling, e.g. "--socket=x11", "--filesystem=PATH[:ro]"
	Label       string
	Description string
	// Example is a sample value for list entries.
	Example       string
	MinVersion    string
	VersionSource string // NEWS section the version comes from
	// Extra marks items beyond Flatseal's set.
	Extra bool
}

func news(v string) string { return "flatpak NEWS: Changes in " + v }

const predates = "predates overrides (NEWS: Major changes in 0.4.0 added overrides)"

// Catalog is the full list, in display order.
var Catalog = []Entry{
	// Share
	{ID: "share:network", Group: GroupShare, Type: Toggle, Kind: KindShare, Name: "network", Key: "[Context] shared", Flag: "--share=network",
		Label:       "Network",
		Description: "Use the network, including connecting to services on this computer.",
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "share:ipc", Group: GroupShare, Type: Toggle, Kind: KindShare, Name: "ipc", Key: "[Context] shared", Flag: "--share=ipc",
		Label:       "Inter-process communications",
		Description: "Share the host's IPC namespace; X11 shared memory needs it.",
		MinVersion:  "0.4.0", VersionSource: predates},

	// Socket
	{ID: "socket:x11", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "x11", Key: "[Context] sockets", Flag: "--socket=x11",
		Label:       "X11 windowing system",
		Description: "Show windows through X11. X11 lets an app read other windows and keystrokes.",
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:wayland", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "wayland", Key: "[Context] sockets", Flag: "--socket=wayland",
		Label:       "Wayland windowing system",
		Description: "Show windows through Wayland.",
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:fallback-x11", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "fallback-x11", Key: "[Context] sockets", Flag: "--socket=fallback-x11",
		Label:       "Fallback to X11 windowing system",
		Description: "Use X11 only when the session has no Wayland.",
		MinVersion:  "0.11.1", VersionSource: "flatpak NEWS: Major changes in 0.11.1 (\"Add --socket=fallback-x11 permission\")"},
	{ID: "socket:pulseaudio", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "pulseaudio", Key: "[Context] sockets", Flag: "--socket=pulseaudio",
		Label:       "PulseAudio sound server",
		Description: "Play sound and, through the same socket, record from microphones.",
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:session-bus", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "session-bus", Key: "[Context] sockets", Flag: "--socket=session-bus",
		Label:       "D-Bus session bus",
		Description: "Talk to every service on the session bus without filtering. This can be used to leave the sandbox.",
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:system-bus", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "system-bus", Key: "[Context] sockets", Flag: "--socket=system-bus",
		Label:       "D-Bus system bus",
		Description: "Talk to every service on the system bus without filtering.",
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:ssh-auth", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "ssh-auth", Key: "[Context] sockets", Flag: "--socket=ssh-auth",
		Label:       "Secure Shell agent",
		Description: "Use the keys held by the host's ssh-agent.",
		MinVersion:  "0.99.1", VersionSource: "flatpak NEWS: Major changes in 0.99.1 (\"New ssh agent permissions\")"},
	{ID: "socket:pcsc", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "pcsc", Key: "[Context] sockets", Flag: "--socket=pcsc",
		Label:       "Smart cards",
		Description: "Use smart cards through the host's PC/SC daemon.",
		MinVersion:  "1.3.2", VersionSource: news("1.3.2")},
	{ID: "socket:cups", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "cups", Key: "[Context] sockets", Flag: "--socket=cups",
		Label:       "Printing system",
		Description: "Talk to CUPS directly instead of through the print portal.",
		MinVersion:  "1.6.0", VersionSource: news("1.6.0")},
	{ID: "socket:gpg-agent", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "gpg-agent", Key: "[Context] sockets", Flag: "--socket=gpg-agent",
		Label:       "GPG-Agent directories",
		Description: "Use the keys held by the host's gpg-agent.",
		MinVersion:  "1.14.0", VersionSource: news("1.14.0")},
	{ID: "socket:inherit-wayland-socket", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "inherit-wayland-socket", Key: "[Context] sockets", Flag: "--socket=inherit-wayland-socket",
		Label:       "Inherit Wayland socket",
		Description: "Use a Wayland connection passed in by the launcher (WAYLAND_SOCKET).",
		MinVersion:  "1.15.7", VersionSource: news("1.15.7") + " (development series; first stable 1.16.0)"},

	// Device
	{ID: "device:dri", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "dri", Key: "[Context] devices", Flag: "--device=dri",
		Label:       "GPU acceleration",
		Description: "Use the graphics card for rendering.",
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "device:input", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "input", Key: "[Context] devices", Flag: "--device=input",
		Label:       "Input devices",
		Description: "Read game controllers and other devices in /dev/input.",
		MinVersion:  "1.15.6", VersionSource: news("1.15.6")},
	{ID: "device:kvm", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "kvm", Key: "[Context] devices", Flag: "--device=kvm",
		Label:       "Virtualization",
		Description: "Use /dev/kvm to run virtual machines.",
		MinVersion:  "0.6.12", VersionSource: "flatpak NEWS: Major changes in 0.6.12"},
	{ID: "device:shm", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "shm", Key: "[Context] devices", Flag: "--device=shm",
		Label:       "Shared memory",
		Description: "Share the host's /dev/shm (JACK needs it).",
		MinVersion:  "1.6.1", VersionSource: news("1.6.1")},
	{ID: "device:usb", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "usb", Key: "[Context] devices", Flag: "--device=usb",
		Label:       "USB devices",
		Description: "Raw access to USB devices; which ones is set under USB.",
		MinVersion:  "1.15.11", VersionSource: news("1.15.11")},
	{ID: "device:all", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "all", Key: "[Context] devices", Flag: "--device=all",
		Label:       "All devices",
		Description: "Everything in /dev, such as webcams and serial ports.",
		MinVersion:  "0.6.6", VersionSource: "flatpak NEWS: Major changes in 0.6.6"},

	// Allow
	{ID: "allow:devel", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "devel", Key: "[Context] features", Flag: "--allow=devel",
		Label:       "Development syscalls",
		Description: "Allow ptrace, perf and similar, for debuggers and profilers.",
		MinVersion:  "0.6.10", VersionSource: "flatpak NEWS: Major changes in 0.6.10"},
	{ID: "allow:multiarch", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "multiarch", Key: "[Context] features", Flag: "--allow=multiarch",
		Label:       "Programs from other architectures",
		Description: "Run 32-bit or other non-native programs.",
		MinVersion:  "0.6.12", VersionSource: "flatpak NEWS: Major changes in 0.6.12"},
	{ID: "allow:bluetooth", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "bluetooth", Key: "[Context] features", Flag: "--allow=bluetooth",
		Label:       "Bluetooth",
		Description: "Open Bluetooth sockets.",
		MinVersion:  "0.11.8", VersionSource: "flatpak NEWS: Major changes in 0.11.8"},
	{ID: "allow:canbus", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "canbus", Key: "[Context] features", Flag: "--allow=canbus",
		Label:       "Controller Area Network bus",
		Description: "Open CAN bus sockets.",
		MinVersion:  "1.0.3", VersionSource: news("1.0.3")},
	{ID: "allow:per-app-dev-shm", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "per-app-dev-shm", Key: "[Context] features", Flag: "--allow=per-app-dev-shm",
		Label:       "Application shared memory",
		Description: "Share one /dev/shm among all instances of the app and its sub-sandboxes.",
		MinVersion:  "1.11.1", VersionSource: news("1.11.1")},

	// Filesystem
	{ID: "filesystem:host", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "host", Key: "[Context] filesystems", Flag: "--filesystem=host",
		Label:       "All system files",
		Description: "Every file you can read on the host, except system directories such as /usr.",
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "filesystem:host-os", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "host-os", Key: "[Context] filesystems", Flag: "--filesystem=host-os",
		Label:       "All system libraries, executables and static data",
		Description: "The host's /usr and related directories, under /run/host.",
		MinVersion:  "1.7.1", VersionSource: news("1.7.1")},
	{ID: "filesystem:host-etc", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "host-etc", Key: "[Context] filesystems", Flag: "--filesystem=host-etc",
		Label:       "All system configurations",
		Description: "The host's /etc, under /run/host/etc.",
		MinVersion:  "1.7.1", VersionSource: news("1.7.1")},
	{ID: "filesystem:home", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "home", Key: "[Context] filesystems", Flag: "--filesystem=home",
		Label:       "All user files",
		Description: "Your whole home directory, except other apps' data.",
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "filesystem:host-root", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "host-root", Key: "[Context] filesystems", Flag: "--filesystem=host-root",
		Label:       "Host root directory",
		Description: "The host's / under /run/host/root.",
		MinVersion:  "1.17.0", VersionSource: news("1.17.0"), Extra: true},
	{ID: "filesystem:other", Group: GroupFilesystem, Type: List, Kind: KindFilesystem, Key: "[Context] filesystems", Flag: "--filesystem=PATH[:ro|:rw|:create] / --nofilesystem=PATH",
		Label:       "Other files",
		Description: "Specific paths: ~/dir, /dir, xdg-download, xdg-config/dir…, with :ro, :rw or :create. A path the manifest grants can be revoked (!path).",
		Example:     "~/Games:ro",
		MinVersion:  "0.6.14", VersionSource: "flatpak NEWS: Major changes in 0.6.14 (:create, xdg-config/xdg-cache/xdg-data); revoking with !path works since 0.10.2"},
	{ID: "filesystem:host-reset", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: HostReset, Key: "[Context] filesystems", Flag: "--nofilesystem=host:reset",
		Label:       "Ignore the manifest's file access",
		Description: "Drop every filesystem permission from the manifest and lower overrides (!host:reset).",
		MinVersion:  "1.12.4", VersionSource: news("1.12.4") + " (also backported to 1.10.7)", Extra: true},

	// Persistent
	{ID: "persistent", Group: GroupPersistent, Type: List, Kind: KindPersistent, Key: "[Context] persistent", Flag: "--persist=PATH",
		Label:       "Persistent paths",
		Description: "Home-relative paths kept in the app's own data directory, e.g. .myapp.",
		Example:     ".myapp",
		MinVersion:  "0.4.0", VersionSource: predates},

	// Environment
	{ID: "environment", Group: GroupEnvironment, Type: List, Kind: KindEnv, Key: "[Environment]", Flag: "--env=VAR=VALUE / --unset-env=VAR",
		Label:       "Variables",
		Description: "Environment variables for the app; a variable can also be removed.",
		Example:     "GTK_THEME=Adwaita:dark",
		MinVersion:  "0.4.0", VersionSource: predates + "; --unset-env: " + news("1.10.0")},

	// System Bus
	{ID: "system-bus", Group: GroupSystemBus, Type: List, Kind: KindSystemBus, Key: "[System Bus Policy]", Flag: "--system-talk-name=NAME / --system-own-name=NAME / --system-no-talk-name=NAME",
		Label:       "System bus names",
		Description: "Services on the system bus the app may talk to or own.",
		Example:     "org.freedesktop.UPower",
		MinVersion:  "0.4.8", VersionSource: "flatpak NEWS: Major changes in 0.4.8 (\"dbus filtering on the system bus\")"},

	// Session Bus
	{ID: "session-bus", Group: GroupSessionBus, Type: List, Kind: KindSessionBus, Key: "[Session Bus Policy]", Flag: "--talk-name=NAME / --own-name=NAME / --no-talk-name=NAME",
		Label:       "Session bus names",
		Description: "Services on the session bus the app may talk to or own. org.freedesktop.Flatpak lets it run commands on the host.",
		Example:     "org.gnome.Shell.Screenshot",
		MinVersion:  "0.4.0", VersionSource: predates},

	// USB
	{ID: "usb:enumerable", Group: GroupUSB, Type: List, Kind: KindUSBEnumerable, Key: "[USB Devices] enumerable-devices", Flag: "--usb=QUERY",
		Label:       "Allowed USB devices",
		Description: "Devices the app may see, e.g. vnd:0123+dev:4567, cls:03:*, or all.",
		Example:     "vnd:0123+dev:4567",
		MinVersion:  "1.15.11", VersionSource: news("1.15.11")},
	{ID: "usb:hidden", Group: GroupUSB, Type: List, Kind: KindUSBHidden, Key: "[USB Devices] hidden-devices", Flag: "--nousb=QUERY",
		Label:       "Blocked USB devices",
		Description: "Devices hidden from the app even if an allow rule matches.",
		Example:     "vnd:0123",
		MinVersion:  "1.15.11", VersionSource: news("1.15.11")},
}

// ConditionalMinVersion is when "if:" conditional permissions appeared
// (NEWS: Changes in 1.17.0, "Support for conditional permissions").
const ConditionalMinVersion = "1.17.0"

// Lookup returns the catalogue entry with the given ID.
func Lookup(id string) (Entry, bool) {
	for _, e := range Catalog {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// EntryFor returns the catalogue entry an item belongs to: the toggle for
// a named permission, otherwise the list entry of its kind.
func EntryFor(it Item) (Entry, bool) {
	for _, e := range Catalog {
		if e.Kind == it.Kind && e.Type == Toggle && e.Name == it.Name {
			return e, true
		}
	}
	for _, e := range Catalog {
		if e.Kind == it.Kind && e.Type == List {
			return e, true
		}
	}
	return Entry{}, false
}

// Supported reports whether a flatpak of the given version ("1.18.6")
// understands the entry. An unparsable version counts as supported.
func (e Entry) Supported(flatpakVersion string) bool {
	return CompareVersions(flatpakVersion, e.MinVersion) >= 0
}

// CompareVersions compares dotted numeric versions; unparsable parts
// compare as 0, and an empty or unparsable a is treated as newest.
func CompareVersions(a, b string) int {
	pa, okA := parseVersion(a)
	pb, _ := parseVersion(b)
	if !okA {
		return 1
	}
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parseVersion(v string) ([]int, bool) {
	if v == "" {
		return nil, false
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// UITexts lists the English label and description of every catalogue
// entry: what the page translates with t().
func UITexts() []string {
	var out []string
	for _, e := range Catalog {
		out = append(out, e.Label, e.Description)
	}
	return out
}
