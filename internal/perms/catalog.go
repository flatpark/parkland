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

// Text is a label in both UI languages.
type Text struct {
	En, Zh string
}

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
	Label       Text
	Description Text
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
		Label:       Text{"Network", "网络"},
		Description: Text{"Use the network, including connecting to services on this computer.", "使用网络, 包括连接本机上的网络服务。"},
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "share:ipc", Group: GroupShare, Type: Toggle, Kind: KindShare, Name: "ipc", Key: "[Context] shared", Flag: "--share=ipc",
		Label:       Text{"Inter-process communications", "进程间通信"},
		Description: Text{"Share the host's IPC namespace; X11 shared memory needs it.", "共享宿主的 IPC 命名空间; X11 共享内存需要它。"},
		MinVersion:  "0.4.0", VersionSource: predates},

	// Socket
	{ID: "socket:x11", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "x11", Key: "[Context] sockets", Flag: "--socket=x11",
		Label:       Text{"X11 windowing system", "X11 窗口系统"},
		Description: Text{"Show windows through X11. X11 lets an app read other windows and keystrokes.", "通过 X11 显示窗口。X11 下应用能读取其他窗口和按键。"},
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:wayland", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "wayland", Key: "[Context] sockets", Flag: "--socket=wayland",
		Label:       Text{"Wayland windowing system", "Wayland 窗口系统"},
		Description: Text{"Show windows through Wayland.", "通过 Wayland 显示窗口。"},
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:fallback-x11", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "fallback-x11", Key: "[Context] sockets", Flag: "--socket=fallback-x11",
		Label:       Text{"Fallback to X11 windowing system", "无 Wayland 时用 X11"},
		Description: Text{"Use X11 only when the session has no Wayland.", "仅在会话没有 Wayland 时使用 X11。"},
		MinVersion:  "0.11.1", VersionSource: "flatpak NEWS: Major changes in 0.11.1 (\"Add --socket=fallback-x11 permission\")"},
	{ID: "socket:pulseaudio", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "pulseaudio", Key: "[Context] sockets", Flag: "--socket=pulseaudio",
		Label:       Text{"PulseAudio sound server", "PulseAudio 声音服务"},
		Description: Text{"Play sound and, through the same socket, record from microphones.", "播放声音; 同一套接字也可用于录音。"},
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:session-bus", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "session-bus", Key: "[Context] sockets", Flag: "--socket=session-bus",
		Label:       Text{"D-Bus session bus", "D-Bus 会话总线"},
		Description: Text{"Talk to every service on the session bus without filtering. This can be used to leave the sandbox.", "不经过滤地访问会话总线上的所有服务, 可借此离开沙箱。"},
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:system-bus", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "system-bus", Key: "[Context] sockets", Flag: "--socket=system-bus",
		Label:       Text{"D-Bus system bus", "D-Bus 系统总线"},
		Description: Text{"Talk to every service on the system bus without filtering.", "不经过滤地访问系统总线上的所有服务。"},
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "socket:ssh-auth", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "ssh-auth", Key: "[Context] sockets", Flag: "--socket=ssh-auth",
		Label:       Text{"Secure Shell agent", "SSH 代理"},
		Description: Text{"Use the keys held by the host's ssh-agent.", "使用宿主 ssh-agent 中的密钥。"},
		MinVersion:  "0.99.1", VersionSource: "flatpak NEWS: Major changes in 0.99.1 (\"New ssh agent permissions\")"},
	{ID: "socket:pcsc", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "pcsc", Key: "[Context] sockets", Flag: "--socket=pcsc",
		Label:       Text{"Smart cards", "智能卡"},
		Description: Text{"Use smart cards through the host's PC/SC daemon.", "通过宿主的 PC/SC 服务使用智能卡。"},
		MinVersion:  "1.3.2", VersionSource: news("1.3.2")},
	{ID: "socket:cups", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "cups", Key: "[Context] sockets", Flag: "--socket=cups",
		Label:       Text{"Printing system", "打印系统"},
		Description: Text{"Talk to CUPS directly instead of through the print portal.", "直接访问 CUPS, 不经过打印门户。"},
		MinVersion:  "1.6.0", VersionSource: news("1.6.0")},
	{ID: "socket:gpg-agent", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "gpg-agent", Key: "[Context] sockets", Flag: "--socket=gpg-agent",
		Label:       Text{"GPG-Agent directories", "GPG 代理"},
		Description: Text{"Use the keys held by the host's gpg-agent.", "使用宿主 gpg-agent 中的密钥。"},
		MinVersion:  "1.14.0", VersionSource: news("1.14.0")},
	{ID: "socket:inherit-wayland-socket", Group: GroupSocket, Type: Toggle, Kind: KindSocket, Name: "inherit-wayland-socket", Key: "[Context] sockets", Flag: "--socket=inherit-wayland-socket",
		Label:       Text{"Inherit Wayland socket", "继承 Wayland 套接字"},
		Description: Text{"Use a Wayland connection passed in by the launcher (WAYLAND_SOCKET).", "使用启动器传入的 Wayland 连接 (WAYLAND_SOCKET)。"},
		MinVersion:  "1.15.7", VersionSource: news("1.15.7") + " (development series; first stable 1.16.0)"},

	// Device
	{ID: "device:dri", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "dri", Key: "[Context] devices", Flag: "--device=dri",
		Label:       Text{"GPU acceleration", "GPU 加速"},
		Description: Text{"Use the graphics card for rendering.", "使用显卡渲染。"},
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "device:input", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "input", Key: "[Context] devices", Flag: "--device=input",
		Label:       Text{"Input devices", "输入设备"},
		Description: Text{"Read game controllers and other devices in /dev/input.", "读取 /dev/input 中的手柄等输入设备。"},
		MinVersion:  "1.15.6", VersionSource: news("1.15.6")},
	{ID: "device:kvm", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "kvm", Key: "[Context] devices", Flag: "--device=kvm",
		Label:       Text{"Virtualization", "虚拟化"},
		Description: Text{"Use /dev/kvm to run virtual machines.", "使用 /dev/kvm 运行虚拟机。"},
		MinVersion:  "0.6.12", VersionSource: "flatpak NEWS: Major changes in 0.6.12"},
	{ID: "device:shm", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "shm", Key: "[Context] devices", Flag: "--device=shm",
		Label:       Text{"Shared memory", "共享内存"},
		Description: Text{"Share the host's /dev/shm (JACK needs it).", "共享宿主的 /dev/shm (JACK 需要)。"},
		MinVersion:  "1.6.1", VersionSource: news("1.6.1")},
	{ID: "device:usb", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "usb", Key: "[Context] devices", Flag: "--device=usb",
		Label:       Text{"USB devices", "USB 设备"},
		Description: Text{"Raw access to USB devices; which ones is set under USB.", "直接访问 USB 设备; 具体设备在「USB」中设置。"},
		MinVersion:  "1.15.11", VersionSource: news("1.15.11")},
	{ID: "device:all", Group: GroupDevice, Type: Toggle, Kind: KindDevice, Name: "all", Key: "[Context] devices", Flag: "--device=all",
		Label:       Text{"All devices", "所有设备"},
		Description: Text{"Everything in /dev, such as webcams and serial ports.", "/dev 下的所有设备, 如摄像头、串口。"},
		MinVersion:  "0.6.6", VersionSource: "flatpak NEWS: Major changes in 0.6.6"},

	// Allow
	{ID: "allow:devel", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "devel", Key: "[Context] features", Flag: "--allow=devel",
		Label:       Text{"Development syscalls", "开发用系统调用"},
		Description: Text{"Allow ptrace, perf and similar, for debuggers and profilers.", "允许 ptrace、perf 等, 供调试器和性能分析工具使用。"},
		MinVersion:  "0.6.10", VersionSource: "flatpak NEWS: Major changes in 0.6.10"},
	{ID: "allow:multiarch", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "multiarch", Key: "[Context] features", Flag: "--allow=multiarch",
		Label:       Text{"Programs from other architectures", "其他架构的程序"},
		Description: Text{"Run 32-bit or other non-native programs.", "运行 32 位或其他非本机架构的程序。"},
		MinVersion:  "0.6.12", VersionSource: "flatpak NEWS: Major changes in 0.6.12"},
	{ID: "allow:bluetooth", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "bluetooth", Key: "[Context] features", Flag: "--allow=bluetooth",
		Label:       Text{"Bluetooth", "蓝牙"},
		Description: Text{"Open Bluetooth sockets.", "打开蓝牙套接字。"},
		MinVersion:  "0.11.8", VersionSource: "flatpak NEWS: Major changes in 0.11.8"},
	{ID: "allow:canbus", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "canbus", Key: "[Context] features", Flag: "--allow=canbus",
		Label:       Text{"Controller Area Network bus", "CAN 总线"},
		Description: Text{"Open CAN bus sockets.", "打开 CAN 总线套接字。"},
		MinVersion:  "1.0.3", VersionSource: news("1.0.3")},
	{ID: "allow:per-app-dev-shm", Group: GroupAllow, Type: Toggle, Kind: KindFeature, Name: "per-app-dev-shm", Key: "[Context] features", Flag: "--allow=per-app-dev-shm",
		Label:       Text{"Application shared memory", "应用间共享内存"},
		Description: Text{"Share one /dev/shm among all instances of the app and its sub-sandboxes.", "同一应用的所有实例和子沙箱共用一个 /dev/shm。"},
		MinVersion:  "1.11.1", VersionSource: news("1.11.1")},

	// Filesystem
	{ID: "filesystem:host", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "host", Key: "[Context] filesystems", Flag: "--filesystem=host",
		Label:       Text{"All system files", "所有文件"},
		Description: Text{"Every file you can read on the host, except system directories such as /usr.", "宿主上当前用户可读的所有文件, 不含 /usr 等系统目录。"},
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "filesystem:host-os", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "host-os", Key: "[Context] filesystems", Flag: "--filesystem=host-os",
		Label:       Text{"All system libraries, executables and static data", "系统程序和库"},
		Description: Text{"The host's /usr and related directories, under /run/host.", "宿主的 /usr 等目录, 挂载于 /run/host。"},
		MinVersion:  "1.7.1", VersionSource: news("1.7.1")},
	{ID: "filesystem:host-etc", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "host-etc", Key: "[Context] filesystems", Flag: "--filesystem=host-etc",
		Label:       Text{"All system configurations", "系统配置"},
		Description: Text{"The host's /etc, under /run/host/etc.", "宿主的 /etc, 挂载于 /run/host/etc。"},
		MinVersion:  "1.7.1", VersionSource: news("1.7.1")},
	{ID: "filesystem:home", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "home", Key: "[Context] filesystems", Flag: "--filesystem=home",
		Label:       Text{"All user files", "主目录"},
		Description: Text{"Your whole home directory, except other apps' data.", "整个主目录, 不含其他应用的数据。"},
		MinVersion:  "0.4.0", VersionSource: predates},
	{ID: "filesystem:host-root", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: "host-root", Key: "[Context] filesystems", Flag: "--filesystem=host-root",
		Label:       Text{"Host root directory", "宿主根目录"},
		Description: Text{"The host's / under /run/host/root.", "宿主的 /, 挂载于 /run/host/root。"},
		MinVersion:  "1.17.0", VersionSource: news("1.17.0"), Extra: true},
	{ID: "filesystem:other", Group: GroupFilesystem, Type: List, Kind: KindFilesystem, Key: "[Context] filesystems", Flag: "--filesystem=PATH[:ro|:rw|:create] / --nofilesystem=PATH",
		Label:       Text{"Other files", "其他文件"},
		Description: Text{"Specific paths: ~/dir, /dir, xdg-download, xdg-config/dir…, with :ro, :rw or :create. A path the manifest grants can be revoked (!path).", "指定路径: ~/dir、/dir、xdg-download、xdg-config/dir 等, 可加 :ro、:rw、:create。manifest 授予的路径可收回 (!path)。"},
		Example:     "~/Games:ro",
		MinVersion:  "0.6.14", VersionSource: "flatpak NEWS: Major changes in 0.6.14 (:create, xdg-config/xdg-cache/xdg-data); revoking with !path works since 0.10.2"},
	{ID: "filesystem:host-reset", Group: GroupFilesystem, Type: Toggle, Kind: KindFilesystem, Name: HostReset, Key: "[Context] filesystems", Flag: "--nofilesystem=host:reset",
		Label:       Text{"Ignore the manifest's file access", "忽略 manifest 的文件权限"},
		Description: Text{"Drop every filesystem permission from the manifest and lower overrides (!host:reset).", "丢弃 manifest 及下层 override 授予的全部文件权限 (!host:reset)。"},
		MinVersion:  "1.12.4", VersionSource: news("1.12.4") + " (also backported to 1.10.7)", Extra: true},

	// Persistent
	{ID: "persistent", Group: GroupPersistent, Type: List, Kind: KindPersistent, Key: "[Context] persistent", Flag: "--persist=PATH",
		Label:       Text{"Persistent paths", "持久化路径"},
		Description: Text{"Home-relative paths kept in the app's own data directory, e.g. .myapp.", "相对主目录的路径, 实际存放于应用自身的数据目录, 例如 .myapp。"},
		Example:     ".myapp",
		MinVersion:  "0.4.0", VersionSource: predates},

	// Environment
	{ID: "environment", Group: GroupEnvironment, Type: List, Kind: KindEnv, Key: "[Environment]", Flag: "--env=VAR=VALUE / --unset-env=VAR",
		Label:       Text{"Variables", "环境变量"},
		Description: Text{"Environment variables for the app; a variable can also be removed.", "为应用设置或移除环境变量。"},
		Example:     "GTK_THEME=Adwaita:dark",
		MinVersion:  "0.4.0", VersionSource: predates + "; --unset-env: " + news("1.10.0")},

	// System Bus
	{ID: "system-bus", Group: GroupSystemBus, Type: List, Kind: KindSystemBus, Key: "[System Bus Policy]", Flag: "--system-talk-name=NAME / --system-own-name=NAME / --system-no-talk-name=NAME",
		Label:       Text{"System bus names", "系统总线名称"},
		Description: Text{"Services on the system bus the app may talk to or own.", "应用可访问或占用的系统总线服务。"},
		Example:     "org.freedesktop.UPower",
		MinVersion:  "0.4.8", VersionSource: "flatpak NEWS: Major changes in 0.4.8 (\"dbus filtering on the system bus\")"},

	// Session Bus
	{ID: "session-bus", Group: GroupSessionBus, Type: List, Kind: KindSessionBus, Key: "[Session Bus Policy]", Flag: "--talk-name=NAME / --own-name=NAME / --no-talk-name=NAME",
		Label:       Text{"Session bus names", "会话总线名称"},
		Description: Text{"Services on the session bus the app may talk to or own. org.freedesktop.Flatpak lets it run commands on the host.", "应用可访问或占用的会话总线服务。授予 org.freedesktop.Flatpak 后, 应用可在宿主上执行命令。"},
		Example:     "org.gnome.Shell.Screenshot",
		MinVersion:  "0.4.0", VersionSource: predates},

	// USB
	{ID: "usb:enumerable", Group: GroupUSB, Type: List, Kind: KindUSBEnumerable, Key: "[USB Devices] enumerable-devices", Flag: "--usb=QUERY",
		Label:       Text{"Allowed USB devices", "允许的 USB 设备"},
		Description: Text{"Devices the app may see, e.g. vnd:0123+dev:4567, cls:03:*, or all.", "应用可见的设备, 例如 vnd:0123+dev:4567、cls:03:*、all。"},
		Example:     "vnd:0123+dev:4567",
		MinVersion:  "1.15.11", VersionSource: news("1.15.11")},
	{ID: "usb:hidden", Group: GroupUSB, Type: List, Kind: KindUSBHidden, Key: "[USB Devices] hidden-devices", Flag: "--nousb=QUERY",
		Label:       Text{"Blocked USB devices", "屏蔽的 USB 设备"},
		Description: Text{"Devices hidden from the app even if an allow rule matches.", "即使匹配允许规则, 也对应用隐藏的设备。"},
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
