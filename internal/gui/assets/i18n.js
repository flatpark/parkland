// The page is written in Chinese; t() returns the English of a text when
// the page speaks English. {0}, {1}… are filled from the arguments, so a
// sentence stays one key. Texts from the backend come in both languages
// already ({en, zh}); spawnconf's route reasons are English and reason()
// gives their Chinese. internal/gui's tests check every t("…") in app.js
// has an entry here.

let lang = "zh";

export function setLang(l) {
  lang = l === "en" ? "en" : "zh";
  document.documentElement.lang = lang === "en" ? "en" : "zh-CN";
}

export const getLang = () => lang;

const fill = (s, args) => (args.length ? s.replace(/\{(\d+)\}/g, (m, i) => (i < args.length ? String(args[i]) : m)) : s);

export function t(s, ...args) {
  let out = s;
  if (lang === "en") {
    if (Object.hasOwn(EN, s)) out = EN[s];
    else if (/[\u3400-\u9fff]/.test(s)) console.warn("i18n: no English for", JSON.stringify(s));
  }
  return fill(out, args);
}

// reason is a spawnconf.Reason in the page's language.
export function reason(r) {
  if (lang === "en") return r;
  return REASONS[r] || r;
}

const REASONS = {
  "nothing to run": "没有要执行的命令",
  "level off: nothing runs on the host": "级别 off: 什么都不在宿主上执行",
  "a relative path: it depends on the sandbox's directory": "相对路径: 取决于沙箱里的目录",
  "not a command name": "不是命令名",
  "listed under local (or FLATPARK_SPAWN_LOCAL)": "列在 local 里 (或 FLATPARK_SPAWN_LOCAL)",
  "level explicit: only shims and explicit calls run on the host": "级别 explicit: 只有 shim 和显式调用在宿主上执行",
  "level listed: not under forward": "级别 listed: 不在 forward 里",
  "level fallback: the sandbox has it": "级别 fallback: 沙箱里有",
  "the sandbox has it, and an argument or the directory is a sandbox-private path": "沙箱里有, 并且参数或工作目录是沙箱私有路径",
  "the host has it": "宿主上有",
  "the host does not have it": "宿主上没有",
  "the file exists in the sandbox": "这个文件在沙箱里存在",
  "missing, below a sandbox-only location": "不存在, 而且在只有沙箱才有的位置下",
  "missing in the sandbox: the host's file": "沙箱里没有: 用宿主上的文件",
};

export const EN = {
  "FlatPark 管家": "FlatPark Manager",
  "菜单": "Menu",
  "搜索应用": "Search apps",
  "全局": "Global",
  "改过权限": "Changed",
  "说明": "About permissions",
  "重新读取": "Reload",
  "版本 {0} · flatpak {1}": "Version {0} · flatpak {1}",

  // list
  "有用户 override": "Has a user override",
  "已改": "changed",
  "本地": "local",
  "正在运行": "Running",
  "没有符合条件的应用": "No matching apps",
  "没有找到已安装的应用": "No installed apps found",
  "flatpark-spawn 的级别和 talk-name 权限不一致": "flatpark-spawn's level and the talk-name permission disagree",
  "flatpark-spawn 的 config.yaml 有错误": "flatpark-spawn's config.yaml has an error",
  "override 文件有错误, flatpak 会拒绝运行这个应用": "The override file has an error; flatpak will refuse to run the app",

  // groups
  "共享": "Share",
  "套接字": "Socket",
  "设备": "Device",
  "允许": "Allow",
  "文件系统": "Filesystem",
  "持久化": "Persistent",
  "环境变量": "Environment",
  "系统总线": "System Bus",
  "会话总线": "Session Bus",
  "其他 (只读)": "Other (read-only)",

  // provenance
  "manifest": "manifest",
  "系统": "system",
  "用户加的": "added by you",
  "用户收回的": "revoked by you",
  "用户改的": "changed by you",
  "来自全局 override": "From the global override",
  "来自系统级 override": "From the system override",
  "来自系统级全局 override": "From the system global override",
  "manifest 里是: {0}": "The manifest says: {0}",
  "没有": "nothing",
  "和 manifest 不同": "differs from manifest",
  "条件": "conditional",
  "Flatseal 没有这一项": "Not in Flatseal",

  // read-only reasons
  "条件权限 (if:), 只读显示。上层只有条件授权时, flatpak 会把下层的无条件授权降级为有条件。":
    "A conditional permission (if:), shown read-only. When an upper layer only grants it conditionally, flatpak turns a lower layer's unconditional grant into a conditional one.",
  "宿主的 flatpak {0} 不支持, 需要 {1} 或更新。": "The host's flatpak {0} does not support this; it needs {1} or newer.",
  "来自 manifest, flatpak 只做并集, 收不回; 可以在「屏蔽的 USB 设备」里屏蔽。":
    "From the manifest: flatpak only adds these up, so it cannot be taken back; block the device under Blocked USB devices instead.",
  "来自 manifest, flatpak 只做并集, 收不回。": "From the manifest: flatpak only adds these up, so it cannot be taken back.",
  "这类权限没有编辑器, 只读显示; 可以用 flatpak override 修改。": "No editor for these; shown read-only. flatpak override can change them.",

  // app page
  "来源": "from",
  "在软件中心查看": "Show in Software",
  "删除这个应用的用户 override": "Delete this app's user override",
  "恢复默认": "Restore defaults",
  "需要重启 {0} 才生效": "Restart {0} for changes to take effect",
  "应用正在运行, 权限在它启动时就定了。": "The app is running; its permissions were fixed when it started.",
  "改动在 {0} 下次启动时生效; 如果它正在运行, 需要重启它。": "Changes apply the next time {0} starts; restart it if it is running.",
  "(在沙箱里看不到其他应用是否在运行)": "(from inside the sandbox, other apps' running state cannot be seen)",
  "flatpak 读不了这个文件, 应用会无法启动:": "flatpak cannot read this file, and the app will not start:",
  "这个应用还有系统级 override (管理员设置, 这里只读); 用户级的设置排在它后面, 会盖过它。":
    "This app also has a system-level override (set by an administrator, read-only here); your settings come after it and win.",
  "撤销": "Undo",
  "收回": "Revoke",
  "恢复": "Restore",
  "删掉这一条用户 override, 回到下层的设置": "Remove this entry from your override, back to what the layers below say",
  "在用户 override 里收回这一条": "Take this away in your override",
  "收回 (!)": "revoke (!)",
  "收回 (none)": "revoke (none)",
  "设置": "set",
  "去掉": "unset",
  "例如 {0}": "e.g. {0}",
  "添加": "Add",
  "门户 (Portals)": "Portals",
  "读不了 permission store:": "Cannot read the permission store:",
  "当前存的是「询问」": "Stored as “ask”",
  "允许的精度: {0}": "Allowed accuracy: {0}",
  "存的值无法识别 ({0}), 门户按未设置处理": "The stored value is not recognised ({0}); the portal treats it as not set",
  "拒绝": "Deny",
  "未设置": "Not set",
  "生效权限": "Effective permissions",
  "全局 override 的内容": "The global override's content",
  "和 flatpak info --show-permissions 的输出相同": "the same as flatpak info --show-permissions prints",
  "(没有)": "(none)",

  // global page
  "用户级的全局 override, 作用于所有应用; 单个应用的设置排在它后面。":
    "Your global override, for every app; an app's own settings come after it.",
  "系统级全局 override (只读)": "System global override (read-only)",
  "由管理员设置, 只作用于系统级安装的应用。": "Set by an administrator; applies only to apps installed system-wide.",
  "没有这个文件。": "There is no such file.",
  "文件是空的。": "The file is empty.",

  // spawn
  "生效级别": "Level in force",
  "没有单独配置, 用全局 default": "not configured for this app: the global default",
  "config.yaml 里有本版本不认识的键, 可能是更新的 flatpark-spawn 写的; 请更新 FlatPark 管家。":
    "config.yaml has keys this version does not know, probably written by a newer flatpark-spawn; please update FlatPark Manager.",
  "配置有错误, 宿主侧按 explicit 运行。": "The file has an error; the host side runs at level explicit.",
  "配置有错误, 宿主侧按缺省设置运行。": "The file has an error; the host side runs with the defaults.",
  "宿主侧上次运行: {0} (flatpark-spawn {1}, 级别 {2})": "Host side last ran: {0} (flatpark-spawn {1}, level {2})",
  "宿主侧还没有为这个应用运行过 (没有状态文件), 名单的查找结果未知。":
    "The host side has not run for this app yet (no status file), so the lists' lookups are unknown.",
  "正常操作会到宿主的部分:": "On the host in normal operation:",
  "应用里的恶意代码能做什么:": "What malicious code in the app can do:",
  "这一步才是离开沙箱: 应用有了 talk-name 之后, 它 (包括它的插件) 能以你的身份在宿主上执行任意命令, 级别只决定它正常操作时有多少落到宿主上。":
    "This is the step that leaves the sandbox: with the talk-name, the app (and its plugins) can run any command on the host as you; the level only decides how much of its normal operation lands there.",
  "总是去宿主 (宿主没有时退回沙箱)": "always to the host (the sandbox's when the host lacks it)",
  "级别 {0} 不使用这张名单。": "Level {0} does not use this list.",
  "总是留在沙箱, 优先于 forward": "always in the sandbox, over forward",
  "在沙箱里放一个同名入口, 任何进程调用都去宿主": "an entry of that name in the sandbox that any process reaches the host through",
  "✓ 宿主上找到 · ✗ 宿主上没找到 · ? 还没运行过 · 虚线: 继承自全局": "✓ found on the host · ✗ not found on the host · ? not run yet · dashed: inherited from the global list",
  "从全局名单里去掉了 (-{0})": "Removed from the global list (-{0})",
  "继承自全局": "Inherited from the global list",
  "宿主上: {0}": "On the host: {0}",
  "宿主上没找到": "Not found on the host",
  "还没运行过, 不知道宿主上有没有": "Not run yet: unknown whether the host has it",
  "(空)": "(empty)",
  "名字": "name",
  "命令会去哪": "Where a command goes",
  "按当前级别": "at the level in force",
  "工作目录 (默认主目录)": "working directory (default: home)",
  "沙箱里有: 猜": "sandbox has it: guess",
  "沙箱里有": "sandbox has it",
  "沙箱里没有": "sandbox lacks it",
  "宿主上有: 猜": "host has it: guess",
  "宿主上有": "host has it",
  "宿主上没有": "host lacks it",
  "预览": "Preview",
  "宿主": "host",
  "沙箱": "sandbox",
  "级别 {0}; 假定沙箱里{1}这个命令, 宿主上{2}。": "Level {0}; assuming the sandbox {1} the command and the host {2}.",
  "有": "has",
  "这一步会问宿主。": "This step asks the host.",
  "有权限但没有单独配置的应用用这一级": "the level of apps with the permission and no entry of their own",
  "单独配置的应用:": "Apps with an entry:",

  // intro
  "欢迎使用 FlatPark 管家": "Welcome to FlatPark Manager",
  "这里管所有已安装应用的权限, 不分来源 (Flathub、FlatPark、其他 remote、本地安装包)。改动立即写入你的用户级 override, 和 flatpak override 写出的完全一样; 应用下次启动时生效。":
    "This manages the permissions of every installed app, from any source (Flathub, FlatPark, other remotes, local bundles). Changes go straight into your user override, exactly as flatpak override writes it, and apply the next time the app starts.",
  "权限的光谱": "The spectrum of permissions",
  "沙箱内": "Inside the sandbox",
  "应用自己的数据目录, 门户 (文件选择、打开链接) 让你逐次授权。": "The app's own data directory; portals (file chooser, opening links) ask you each time.",
  "具体的资源": "Specific resources",
  "网络、声音、GPU、某个文件夹 (如 下载)。范围清楚, 一般放心给。": "Network, sound, GPU, one folder (such as Downloads). Clear in scope, usually fine to grant.",
  "宽的资源": "Broad resources",
  "整个主目录、所有设备、X11。应用能读到很多东西, 但仍在沙箱里。": "Your whole home, all devices, X11. The app can read a lot, but is still in its sandbox.",
  "离开沙箱": "Leaving the sandbox",
  "talk-name org.freedesktop.Flatpak、整个会话总线、写 override 的权限、主目录可写时改自己的启动脚本。":
    "The talk-name org.freedesktop.Flatpak, the whole session bus, access to write overrides, a writable home (where it can change your shell's start-up files).",
  "什么才是真正离开沙箱": "What really leaves the sandbox",
  "能在宿主上执行命令的权限: --talk-name=org.freedesktop.Flatpak (flatpark-spawn 用的就是它)、--socket=session-bus。有了它们, 应用里的任何代码 (包括插件) 都能以你的身份做任何事。":
    "Permissions that run commands on the host: --talk-name=org.freedesktop.Flatpak (what flatpark-spawn uses) and --socket=session-bus. With them, any code in the app (plugins included) can do anything as you.",
  "能改 override 的权限: 本应用 (和 Flatseal) 能写用户级 override, 所以它本身就能给任何应用、包括它自己, 打开所有权限。":
    "Access to overrides: this app (like Flatseal) writes user overrides, so it can itself give any app, itself included, every permission.",
  "flatpark-spawn 的级别 (explicit 到 full) 只决定应用正常操作有多少落到宿主上; 只有 off 加上收回 talk-name 才是边界。":
    "flatpark-spawn's levels (explicit to full) only decide how much of an app's normal operation lands on the host; only off together with revoking the talk-name is a boundary.",
  "怎么用": "How to use it",
  "每一项都标出来源: manifest (打包者给的)、系统、用户加的、用户收回的; 「和 manifest 不同」表示你改过。":
    "Every entry says where it comes from: manifest (the packager's), system, added by you, revoked by you; “differs from manifest” marks your changes.",
  "「恢复默认」删掉这个应用的用户 override。全局页面改的是所有应用共用的那一份。":
    "“Restore defaults” deletes the app's user override. The global page edits the one all apps share.",
  "用 flatpak override 或别的工具改了文件, 切回这个窗口时会重新读取, 以磁盘为准。":
    "If flatpak override or another tool changes a file, this window reads it again when you come back to it; the disk wins.",
  "文档": "Documentation",
  "flatpak override 和常见情况": "flatpak override and common cases",
  "门户权限 (permission store)": "Portal permissions (permission store)",
  "flatpark-spawn 的级别": "flatpark-spawn's levels",
  "信任与安全": "Trust and security",
  "开始": "Start",

  // toasts
  "文件已在外部修改, 已按磁盘重新读取, 这次修改没有写入。": "The file was changed outside; reloaded from disk, and this change was not written.",
  "没有修改: {0}": "Not changed: {0}",
  "已恢复默认": "Defaults restored",
  "文件在外部被修改, 已重新读取": "Changed outside; reloaded",
  "这个应用已被卸载": "This app was uninstalled",
  // The page's layout (sections, legend, filters).
  "只看改动": "Changes only",
  "只显示和 manifest 不同的项": "Show only what differs from the manifest",
  "只显示全局 override 里设置了的项": "Show only what the global override sets",
  "打包者给的": "from the packager",
  "管理员的系统级 override": "the administrator's system override",
  "你的 override": "your override",
  "左边带色条": "marked by a bar on the left",
  "门户": "Portals",
  "系统级": "System",
  "{0} 项改动": "{0} changed",
  "全局 override 里还没有设置任何项。": "The global override sets nothing yet.",
  "没有和 manifest 不同的项。": "Nothing differs from the manifest.",
  "能在宿主上执行命令": "can run commands on the host",
  "没有: flatpark-spawn 什么都不做, 应用留在沙箱里": "none: flatpark-spawn does nothing, the app stays in its sandbox",
  "宿主侧": "Host side",
  "当前": "current",
  // The flatpark-spawn panel, changed in place.
  "加回 {0}": "Put {0} back",
  "在这个应用里去掉 (写 -{0})": "Drop it for this app (writes -{0})",
  "去掉 {0}": "Remove {0}",
  "config.yaml 有错误, 这里只读; 修正文件后切回窗口会重新读取。": "config.yaml has errors, so this is read-only; fix the file and come back to the window to read it again.",
  "级别是 off, 但应用仍有 talk-name, 仍然可以自己访问宿主。「修正」会收回 org.freedesktop.Flatpak。": "The level is off, but the app still has the talk-name and can still reach the host itself. Fix takes org.freedesktop.Flatpak away.",
  "给这个应用配置了级别 {0}, 但它没有 talk-name, 所以实际等于 off。「修正」会授予 org.freedesktop.Flatpak (talk)。": "The app has level {0} of its own but no talk-name, so it is off in effect. Fix grants org.freedesktop.Flatpak (talk).",
  "修正": "Fix",
  "清除应用级设置, 跟随全局": "Clear the app's settings, follow the global ones",
  "删掉 config.yaml 里这个应用的设置 (级别和名单), 改用全局的; talk-name 权限保持不变。": "Deletes this app's settings (level and lists) from config.yaml, so the global ones apply; the talk-name permission stays as it is.",
  "没有这个文件, 用缺省设置; 第一次修改时创建": "no such file, the defaults apply; created on the first change",
  "查找路径在 config.yaml 里手动编辑。": "Edit the lookup paths in config.yaml by hand.",
  "flatpark-spawn 全局设置": "flatpark-spawn global settings",
  "没有改动: config.yaml 里已经是这样了。": "Nothing changed: config.yaml says so already.",
  "跟随全局设置的应用": "apps that follow the global settings",
  "flatpark-spawn 已为 {0} 打开, 重启后生效。": "flatpark-spawn is on for {0}; it takes effect after a restart.",
  "flatpark-spawn 已为 {0} 关闭, 重启后生效。": "flatpark-spawn is off for {0}; it takes effect after a restart.",
  "已保存; 需要重启 {0} 才生效。": "Saved; restart {0} for it to take effect.",
  "已保存; 最长约 30 秒生效, 重启 {0} 立即生效。": "Saved; it takes effect within about 30 seconds, or at once when {0} restarts.",
  "已保存; {0} 下一次调用时生效。": "Saved; it takes effect at the next request of {0}.",
  "已保存。": "Saved.",
  "已授予 talk-name org.freedesktop.Flatpak。": "Granted the talk-name org.freedesktop.Flatpak.",
  "已收回 talk-name org.freedesktop.Flatpak。": "Took the talk-name org.freedesktop.Flatpak away.",
  "权限已与级别一致。": "The permission matches the level now.",
  "{0} 仍然能访问 org.freedesktop.Flatpak (整个会话总线或通配名字), 仍能在宿主上执行命令。": "{0} still reaches org.freedesktop.Flatpak (the whole session bus, or a wildcard name): it can still run commands on the host.",
  "取消": "Cancel",
  "config.yaml 或 override 在外部被修改, 已按磁盘重新读取, 这次修改没有写入。": "config.yaml or the override changed outside; reloaded from disk, and this change was not made.",
  "这处写法无法自动修改, 请手动编辑 config.yaml。": "This part of config.yaml is written in a way that cannot be changed automatically; please edit config.yaml by hand.",
  "config.yaml 有错误, 无法修改; 请先修正文件。": "config.yaml has errors and cannot be changed; fix the file first.",
  "让 {0} 离开沙箱?": "Let {0} out of its sandbox?",
  "FlatPark 管家会把级别设为 {0}, 并在 {1} 的 override 里加上 --talk-name=org.freedesktop.Flatpak; 以后调回 off 会收回它。": "FlatPark Manager sets the level to {0} and adds --talk-name=org.freedesktop.Flatpak to the override of {1}; setting it back to off takes that away again.",
  "离开沙箱, 设为 {0}": "Leave the sandbox, set {0}",
  "config.yaml 已修改, 但 talk-name 权限没有改。": "config.yaml was changed, but the talk-name permission was not.",
  "可以点「修正」重试。": "Fix tries again.",
};
