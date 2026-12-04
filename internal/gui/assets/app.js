// Parkland's page. All data and every change go through the Go
// service (internal/gui.Service → internal/core); this file only lays it
// out. Text is written in Chinese and translated by t() (i18n.js).
import { Call, Events, Clipboard, Window } from "/wails/runtime.js";
import { t, setLang, getLang, reason } from "./i18n.js";

const S = "github.com/flatpark/parkland/internal/gui.Service.";
const call = (m, ...a) => Call.ByName(S + m, ...a);
const $ = (s) => document.querySelector(s);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
// L picks a {en, zh} text from the backend.
const L = (x) => (x ? (getLang() === "en" ? x.en : x.zh) || x.en || "" : "");

const INTRO = "\u0000intro";
const DOCS = {
  override: { zh: "https://flatpark.org/zh-Hans/docs/users/override/", en: "https://flatpark.org/docs/users/override/" },
  store: { zh: "https://flatpark.org/zh-Hans/docs/users/permission-store/", en: "https://flatpark.org/docs/users/permission-store/" },
  trust: { zh: "https://flatpark.org/zh-Hans/docs/project/trust/", en: "https://flatpark.org/docs/project/trust/" },
  spawn: { zh: "https://github.com/flatpark/flatpark-spawn#levels", en: "https://github.com/flatpark/flatpark-spawn#levels" },
};

let env = {};
let apps = [];
let sel = null;      // row key, "global" or INTRO
let detail = null;   // the shown page
// The list's search and filters (kept for the session, not saved):
// within a group any selected value matches, the groups must all match.
let filter = { q: "", remote: new Set(), runtime: new Set(), status: new Set() };
let filterOpen = false;
// The tab of an app page and of the global page; kept when another app is
// opened.
let tab = "perm", gtab = "perm";
// The Disk tabs' data (loaded when the tab is shown; asked again while a
// measurement runs) and the management profile.
let disk = null, diskKey = null, diskTimer = 0;
let mgmt = null;
// Suggestions whose ? is open.
const openHelp = new Set();
// The page's own view state: groups folded away, and "only what differs".
const folded = new Set(["effective"]);
let onlyChanged = false;
const icons = new Map(); // key → data URL ("" none), loaded lazily
let busy = false;
const edited = new Set(); // pages changed in this session
// The spawn panel's "where would a command go" form.
let routeQ = { command: "", cwd: "", sandbox_has: "", host_has: "", level: "" }, routeRes = null;

// ---------- helpers ----------

let toastTimer;
function toast(msg, err = false) {
  const el = $("#toast");
  el.textContent = msg;
  el.className = "show" + (err ? " err" : "");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (el.className = ""), err ? 6000 : 2600);
}

function iconHTML(key, cls = "ico") {
  const u = icons.get(key);
  if (u) return `<img class="${cls}" src="${esc(u)}" alt="">`;
  return `<span class="${cls} blank" data-icon="${esc(key)}"></span>`;
}

async function loadIcons() {
  for (const el of document.querySelectorAll("[data-icon]")) {
    const key = el.dataset.icon;
    if (!icons.has(key)) {
      const row = apps.find((a) => a.key === key);
      icons.set(key, row && row.has_icon ? await call("Icon", key) : "");
    }
    const u = icons.get(key);
    if (u) {
      const img = document.createElement("img");
      img.className = el.className.replace(" blank", "");
      img.src = u;
      img.alt = "";
      el.replaceWith(img);
    } else {
      el.removeAttribute("data-icon");
    }
  }
}

const ORIGIN = {
  manifest: () => t("manifest"), system: () => t("系统"), "user-added": () => t("用户加的"),
  "user-revoked": () => t("用户收回的"), "user-changed": () => t("用户改的"), none: () => "",
};
// provBadges marks where a value comes from (one coloured badge per
// origin, the layer it was set in as a tooltip and, for the global
// override, a suffix), whether it differs from the manifest, and a
// conditional grant.
function provBadges(p, global) {
  if (!p) return "";
  let h = "";
  const o = ORIGIN[p.origin] ? ORIGIN[p.origin]() : p.origin;
  if (o) {
    let title = "";
    if (p.source === "user-global" && !global) title = t("来自全局 override");
    if (p.source === "system-app") title = t("来自系统级 override");
    if (p.source === "system-global") title = t("来自系统级全局 override");
    h += `<span class="badge o-${esc(p.origin)}" title="${esc(title)}">${esc(o)}${p.source === "user-global" && !global ? `<span class="src">· ${esc(t("全局"))}</span>` : ""}</span>`;
  }
  if (p.differs && !global) h += `<span class="badge differs" title="${esc(t("manifest 里是: {0}", p.manifest || t("没有")))}">${esc(t("和 manifest 不同"))}</span>`;
  if (p.conditional) h += `<span class="badge cond">${esc(t("条件"))}</span>`;
  return h;
}

// changed: a value the user's layers made different (on an app page: from
// the manifest; on the global page: anything set there).
const changed = (p, global) => !!p && (global ? String(p.origin || "").startsWith("user") : !!p.differs);
const rowChanged = (r, global) => changed(r.prov, global) || (r.values || []).some((v) => changed(v.prov, global));

function readOnlyNote(code, row) {
  switch (code) {
    case "conditional":
      return t("条件权限 (if:), 只读显示。上层只有条件授权时, flatpak 会把下层的无条件授权降级为有条件。");
    case "unsupported":
      return t("宿主的 flatpak {0} 不支持, 需要 {1} 或更新。", env.flatpak_version || "?", row ? row.min_version : "");
    case "union":
      return row && row.entry.startsWith("usb")
        ? t("来自 manifest, flatpak 只做并集, 收不回; 可以在「屏蔽的 USB 设备」里屏蔽。")
        : t("来自 manifest, flatpak 只做并集, 收不回。");
    case "no-editor":
      return t("这类权限没有编辑器, 只读显示; 可以用 flatpak override 修改。");
    case "global-system":
      return "";
  }
  return "";
}

const GROUPS = {
  share: "共享", socket: "套接字", device: "设备", allow: "允许", filesystem: "文件系统",
  persistent: "持久化", environment: "环境变量", "system-bus": "系统总线", "session-bus": "会话总线",
  usb: "USB", other: "其他 (只读)",
};

// ---------- the list ----------

// STATUS are the status filters: label and test.
const STATUS = {
  changed: { label: "改过权限", test: (a) => a.has_override },
  spawn: { label: "用了 flatpark-spawn", test: (a) => a.spawn },
  options: { label: "有 FlatPark 建议权限", test: (a) => a.has_options },
  warn: { label: "有 ⚠", test: (a) => (a.warnings || []).length > 0 },
  user: { label: "用户安装", test: (a) => a.install_kind === "user" },
  system: { label: "系统安装", test: (a) => a.install_kind === "system" },
};
const isFlatParkRemote = (r) => r === "flatpark" || /^flatpark-pr\d+$/.test(r);
// runtimeKey is an app's runtime as the filter groups it: id//branch.
function runtimeKey(a) {
  const p = (a.runtime || "").split("/");
  return p.length === 3 ? `${p[0]}//${p[2]}` : a.runtime || "";
}
const remoteOf = (a) => a.origin || t("本地");

function shown() {
  const q = filter.q.trim().toLowerCase();
  const st = [...filter.status];
  return apps.filter((a) =>
    (!filter.remote.size || filter.remote.has(remoteOf(a))) &&
    (!filter.runtime.size || filter.runtime.has(runtimeKey(a))) &&
    (!st.length || st.some((k) => STATUS[k] && STATUS[k].test(a))) &&
    (!q || a.name.toLowerCase().includes(q) || a.id.toLowerCase().includes(q) ||
      (a.developer || "").toLowerCase().includes(q) || (a.origin || "").toLowerCase().includes(q)));
}

// counts groups the apps by a key, in the order the popover lists them.
function counts(key, first) {
  const m = new Map();
  for (const a of apps) { const k = key(a); if (k) m.set(k, (m.get(k) || 0) + 1); }
  return [...m].sort((x, y) => (first ? (first(y[0]) - first(x[0])) : 0) || y[1] - x[1] || x[0].localeCompare(y[0]));
}

const WARN = {
  "spawn-talk-name": "flatpark-spawn 的级别和 talk-name 权限不一致",
  "spawn-config": "flatpark-spawn 的 config.yaml 有错误",
  "override-error": "override 文件有错误, flatpak 会拒绝运行这个应用",
};

// A list row is two lines: the name with its marks (FlatPark, changed,
// spawn level, ⚠), then id · remote (· installation when the id is in two).
function renderList() {
  const rows = shown();
  const dupe = (id) => apps.filter((a) => a.id === id).length > 1;
  $("#list").innerHTML = rows.length ? rows.map((a) => {
    const marks = [];
    if (a.running) marks.push(`<span class="dot" title="${esc(t("正在运行"))}"></span>`);
    if (a.warnings && a.warnings.length) marks.push(`<span class="badge warn" title="${esc(a.warnings.map((w) => t(WARN[w] || w)).join("\n"))}">⚠</span>`);
    if (a.spawn) marks.push(`<span class="badge spawn${a.spawn_active ? " live" : ""}" title="flatpark-spawn">${esc(a.spawn_active ? a.spawn_level : "off")}</span>`);
    if (a.has_override) marks.push(`<span class="badge mod" title="${esc(t("有用户 override"))}">${esc(t("已改"))}</span>`);
    if (a.flatpark) marks.push(`<span class="badge fp">FlatPark</span>`);
    const sub = [a.id, a.origin || t("本地")];
    if (dupe(a.id)) sub.push(a.installation);
    return `<div class="row${sel === a.key ? " sel" : ""}" data-key="${esc(a.key)}" role="button" tabindex="0" title="${esc(a.name)}">
      ${iconHTML(a.key)}
      <div class="txt"><div class="top"><span class="name">${esc(a.name)}</span><span class="marks">${marks.join("")}</span></div>
      <div class="sub" title="${esc(sub.join(" · "))}">${esc(sub.join(" · "))}</div></div></div>`;
  }).join("") : `<div class="empty">${esc(apps.length ? t("没有符合条件的应用") : t("没有找到已安装的应用"))}</div>`;
  $("#global-btn").className = "row" + (sel === "global" ? " sel" : "");
  const n = $("#filters .count");
  if (n) n.textContent = rows.length === apps.length ? String(apps.length) : `${rows.length}/${apps.length}`;
  loadIcons();
}

// renderFilters draws the filter button with its popover, and the chosen
// conditions as tags that can be taken off one by one.
function renderFilters() {
  const n = filter.remote.size + filter.runtime.size + filter.status.size;
  const group = (title, kind, items) => `<div class="fgroup"><div class="ftitle">${esc(title)}</div>${items.map(([v, label, c]) =>
    `<label class="fopt"><input type="checkbox" data-fk="${kind}" data-fv="${esc(v)}" ${filter[kind].has(v) ? "checked" : ""}><span>${esc(label)}</span><span class="fc">${c}</span></label>`).join("")}</div>`;
  let pop = "";
  if (filterOpen) {
    const remotes = counts(remoteOf, (r) => (isFlatParkRemote(r) ? 1 : 0)).map(([r, c]) => [r, r, c]);
    const runtimes = counts(runtimeKey).map(([r, c]) => [r, r, c]);
    const status = Object.entries(STATUS).map(([k, x]) => [k, t(x.label), apps.filter(x.test).length]);
    pop = `<div class="fpop" role="dialog">${group("Remote", "remote", remotes)}${group("Runtime", "runtime", runtimes)}${group(t("状态"), "status", status)}
      <div class="fnote note">${esc(t("组内任一项符合即可, 各组都要符合。"))}</div></div>`;
  }
  const tags = [];
  for (const kind of ["remote", "runtime", "status"]) {
    for (const v of filter[kind]) {
      const label = kind === "status" ? t(STATUS[v].label) : v;
      tags.push(`<span class="ftag">${esc(label)}<button data-unf="${kind}" data-fv="${esc(v)}" title="${esc(t("去掉这个条件"))}">×</button></span>`);
    }
  }
  $("#filters").innerHTML = `<div class="frow"><button class="chip" data-fopen aria-expanded="${filterOpen}" aria-pressed="${n > 0}">${esc(t("筛选"))}${n ? ` <b>${n}</b>` : ""}</button>
    <span class="count"></span>${n ? `<button class="linkbtn" data-fclear>${esc(t("清除"))}</button>` : ""}</div>${pop}${tags.length ? `<div class="ftags">${tags.join("")}</div>` : ""}`;
}

// ---------- pages ----------

async function select(key) {
  if (sel !== key) { disk = null; diskKey = null; openHelp.clear(); }
  sel = key;
  spawnMsg = null; routeRes = null;
  routeQ = { command: "", cwd: "", sandbox_has: "", host_has: "", level: "" };
  renderList();
  if (key === INTRO) { detail = null; renderIntro(); return; }
  try {
    detail = await call("Detail", key);
  } catch (e) {
    detail = null;
    $("#main").innerHTML = `<div class="page"><div class="banner err">${esc(String(e.message || e))}</div></div>`;
    return;
  }
  renderDetail();
  if (currentTab() === "disk") loadDisk(true);
}

const currentTab = () => (detail && detail.global ? gtab : tab);

function renderDetail() {
  const d = detail;
  if (!d) return;
  const main = $("#main");
  const scroll = main.scrollTop;
  main.innerHTML = d.global ? globalPage(d) : appPage(d);
  main.scrollTop = scroll;
  loadIcons();
}

// tabsBar is the row of tabs under a page's header.
function tabsBar(list, cur) {
  return `<div class="tabs" role="tablist">${list.map(([id, label]) =>
    `<button role="tab" data-tab="${id}" aria-selected="${id === cur}">${esc(label)}</button>`).join("")}</div>`;
}

// card is a section of a page: a heading that folds it away (the state is
// kept per section id while the window is open) and its body.
function card(id, title, body, extra = "", fold = true) {
  return `<section class="card${fold && folded.has(id) ? " folded" : ""}" id="sec-${esc(id)}">
    <h2${fold ? ` class="fold" data-fold="${esc(id)}"` : ""}><span class="grow">${title}</span>${extra}</h2><div class="body">${body}</div></section>`;
}

// secnav is the bar that jumps to a section; n is the number of changed
// items in it. It also holds the "only what was changed" switch.
function secnav(sections, global) {
  return `<nav class="secnav">${sections.map(([id, label, n]) =>
    `<button data-nav="${esc(id)}">${esc(label)}${n ? `<span class="n">${n}</span>` : ""}</button>`).join("")}</nav>`;
}

// legend explains the provenance badges (on an app page) and holds the
// "only what was changed" switch.
function legend(global) {
  const b = (o, label) => `<span class="badge o-${o}">${esc(label)}</span>`;
  const only = `<button class="chip" data-only aria-pressed="${onlyChanged}" title="${esc(global ? t("只显示全局 override 里设置了的项") : t("只显示和 manifest 不同的项"))}">${esc(t("只看改动"))}</button>`;
  if (global) return `<div class="legend">${only}</div>`;
  return `<div class="legend">${b("manifest", t("manifest"))}${esc(t("打包者给的"))}
    ${b("system", t("系统"))}${esc(t("管理员的系统级 override"))}
    ${b("user-added", t("用户加的"))}${b("user-revoked", t("用户收回的"))}${esc(t("你的 override"))}
    <span class="badge differs">${esc(t("和 manifest 不同"))}</span>${esc(t("左边带色条"))}${only}</div>`;
}

function permSections(d, global) {
  const s = (d.groups || []).map((g) => [g.id, t(GROUPS[g.id] || g.id), g.rows.filter((r) => rowChanged(r, global)).length]);
  return s;
}

// fmtBytes writes a size the way file managers do (powers of 1000).
function fmtBytes(n) {
  if (n == null) return "";
  const u = ["B", "kB", "MB", "GB", "TB"];
  let i = 0, x = n;
  while (x >= 1000 && i < u.length - 1) { x /= 1000; i++; }
  return (i ? x.toFixed(x < 10 ? 1 : 0) : String(x)) + " " + u[i];
}

const kindLabel = (k) => (k === "user" ? t("用户安装") : t("系统安装"));

function appHead(d) {
  const a = d.app;
  const self = a.id === "org.flatpark.Parkland";
  const ver = [a.version, a.branch].filter(Boolean).join(" · ");
  return `<div class="head">${iconHTML(a.key)}
    <div class="grow"><h1>${esc(a.name)}</h1>
    <div class="meta">${a.developer ? `<span>${esc(a.developer)}</span>` : ""}<code>${esc(a.id)}</code>${a.flatpark ? `<span class="badge fp">FlatPark</span>` : ""}
      ${ver ? `<span>${esc(ver)}</span>` : ""}<span>${esc(t("来源"))} ${esc(a.origin || t("本地"))}</span><span>${esc(kindLabel(a.install_kind))}${a.installation !== "user" && a.installation !== "system" ? ` (${esc(a.installation)})` : ""}</span>
      ${d.has_override ? `<span class="badge mod">${esc(t("已改"))}</span>` : ""}</div></div>
    <div class="actions">
      <button class="btn" data-act="reset" ${d.has_override ? "" : "disabled"} title="${esc(t("删除这个应用的用户 override"))}">${esc(t("恢复默认"))}</button>
      <button class="btn danger" data-act="uninstall" ${self ? "disabled" : ""} title="${esc(self ? t("Parkland 不能卸载自己; 请用软件中心或 flatpak uninstall。") : t("从这台电脑上卸载这个应用"))}">${esc(t("卸载"))}</button>
    </div></div>`;
}

function appPage(d) {
  const a = d.app;
  let h = `<div class="page">` + appHead(d);
  h += tabsBar([["perm", t("权限")], ["disk", t("磁盘")], ["about", t("关于")]], tab);
  if (tab === "disk") return h + diskTab(d) + `</div>`;
  if (tab === "about") return h + aboutTab(d) + `</div>`;
  if (a.running) h += `<div class="banner"><b>${esc(t("需要重启 {0} 才生效", a.name))}</b><div class="note">${esc(t("应用正在运行, 权限在它启动时就定了。"))}</div></div>`;
  else if (!d.running_known && edited.has(d.key)) h += `<div class="banner info">${esc(t("改动在 {0} 下次启动时生效; 如果它正在运行, 需要重启它。", a.name))} <span class="note">${esc(t("(在沙箱里看不到其他应用是否在运行)"))}</span></div>`;
  for (const e of d.errors || []) h += `<div class="banner err">${esc(t("flatpak 读不了这个文件, 应用会无法启动:"))} <code>${esc(e)}</code></div>`;
  if (d.system_override) h += `<div class="banner info">${esc(t("这个应用还有系统级 override (管理员设置, 这里只读); 用户级的设置排在它后面, 会盖过它。"))}</div>`;
  if (d.options && d.options.length && !onlyChanged) h += optionsCard(d);
  if (d.spawn && !onlyChanged) h += spawnCard(d.spawn, a);
  const sections = [...permSections(d, false), ["portals", t("门户"), 0], ["effective", t("生效权限"), 0]];
  h += `<h2 class="part" id="all-perms">${esc(t("全部权限"))}</h2>` + secnav(sections, false) + legend(false);
  h += groupsHTML(d.groups, false);
  if (!onlyChanged) h += portalsCard(d.portals);
  h += effectiveCard(d);
  return h + `</div>`;
}

function globalPage(d) {
  let h = `<div class="page"><div class="head"><div class="grow"><h1>${esc(t("全局"))}</h1>
    <div class="meta">${esc(t("用户级的全局 override, 作用于所有应用; 单个应用的设置排在它后面。"))} <code>${esc(d.override_path)}</code></div></div>
    <div class="actions"><button class="btn" data-act="reset" ${d.has_override ? "" : "disabled"}>${esc(t("恢复默认"))}</button></div></div>`;
  h += tabsBar([["perm", t("权限")], ["disk", t("磁盘")]], gtab);
  if (gtab === "disk") return h + globalDiskTab() + `</div>`;
  for (const e of d.errors || []) h += `<div class="banner err"><code>${esc(e)}</code></div>`;
  const sections = permSections(d, true);
  if (d.spawn) sections.push(["spawn", "flatpark-spawn", 0]);
  sections.push(["system", t("系统级"), 0], ["effective", t("生效权限"), 0]);
  h += secnav(sections, true) + legend(true);
  h += groupsHTML(d.groups, true);
  if (d.spawn && !onlyChanged) h += spawnGlobalCard(d.spawn);
  const s = d.system;
  let sys = `<div class="pad note">${esc(t("由管理员设置, 只作用于系统级安装的应用。"))} <code>${esc(s.path)}</code></div>`;
  if (s.error) sys += `<div class="pad note err">${esc(s.error)}</div>`;
  if (!s.exists) sys += `<div class="pad note">${esc(t("没有这个文件。"))}</div>`;
  else sys += `<pre class="effective">${esc(s.effective || t("文件是空的。"))}</pre>`;
  h += card("system", esc(t("系统级全局 override (只读)")), sys);
  h += effectiveCard(d);
  return h + `</div>`;
}

// ---------- FlatPark suggestions ----------

const SOURCE = {
  manifest: "manifest", "system-global": "系统级全局 override", "system-app": "系统级 override",
  "user-global": "全局 override", "user-app": "你的 override",
};
const sourceName = (s) => (s === "manifest" ? "manifest" : t(SOURCE[s] || s));

// optionsCard is the packager's suggested permissions, one switch each:
// on when every flag is in effect, half on when some are.
function optionsCard(d) {
  const rows = d.options.map((o) => {
    const title = L(o.title), help = L(o.help);
    const open = openHelp.has(o.slug);
    const missing = o.flags.filter((f) => !f.on).map((f) => f.flag);
    const below = o.flags.filter((f) => f.on && f.below);
    let state = "";
    if (o.state === "partial") state = `<div class="note warn">${esc(t("部分生效, 还缺: {0}", missing.join(" ")))}</div>`;
    if (o.state === "on" && !o.can_turn_off && below.length) state = `<div class="ro">${esc(t("由 {0} 提供, 这里关不掉。", [...new Set(below.map((f) => sourceName(f.source)))].join("、")))}</div>`;
    const detail = open ? `<div class="ohelp">${help ? `<p>${esc(help)}</p>` : ""}<div class="oflags">${o.flags.map((f) =>
      `<div><code>${esc(f.flag)}</code> ${o.valid ? (f.on ? `<span class="badge o-user-added">${esc(t("已生效"))}</span> <span class="note">${esc(sourceName(f.source))}</span>` : `<span class="badge">${esc(t("未生效"))}</span>`) : ""}</div>`).join("")}</div></div>` : "";
    const sw = o.valid
      ? `<label class="switch${o.state === "partial" ? " partial" : ""}" title="${esc(o.state === "partial" ? t("部分生效") : "")}"><input type="checkbox" data-option="${esc(o.slug)}" ${o.state === "on" ? "checked" : ""} ${busy ? "disabled" : ""}><span></span></label>`
      : "";
    return `<div class="item${o.valid ? "" : " off"}"><div class="txt">
      <div class="label">${esc(title)}<button class="qmark" data-help="${esc(o.slug)}" aria-expanded="${open}" title="${esc(help || o.flags.map((f) => f.flag).join(" "))}">?</button></div>
      ${o.valid ? "" : `<div class="why">${esc(t("这条建议写错了, 不能使用: {0}", o.error))}</div>`}${state}${detail}</div>${sw}</div>`;
  }).join("");
  return card("options", esc(t("FlatPark 建议")), `<div class="pad note">${esc(t("打包者建议的可选权限。打开会写进你的 override; 关闭会删掉这几条, 回到默认 (不写否定)。"))}</div>` + rows, "", false);
}

function groupsHTML(groups, global) {
  const out = [];
  for (const g of groups) {
    const rows = onlyChanged ? g.rows.filter((r) => rowChanged(r, global)) : g.rows;
    if (!rows.length) continue;
    const n = g.rows.filter((r) => rowChanged(r, global)).length;
    out.push(card(g.id, esc(t(GROUPS[g.id] || g.id)),
      rows.map((r) => (r.type === "toggle" ? toggleRow(r, global) : listRow(r, global))).join(""),
      n ? `<span class="badge mod n">${esc(t("{0} 项改动", n))}</span>` : ""));
  }
  if (!out.length && onlyChanged) {
    return `<section class="card"><div class="empty pad">${esc(global ? t("全局 override 里还没有设置任何项。") : t("没有和 manifest 不同的项。"))}</div></section>`;
  }
  return out.join("");
}

// why is what greys an item out: a flatpak too old for it.
const why = (r) => (r.supported ? "" : `<div class="why">${esc(readOnlyNote("unsupported", r))}</div>`);
// roNote says why an item cannot be changed here (not shown twice for an
// unsupported one).
function roNote(code, r) {
  if (!code || code === "unsupported" || code === "global-system") return "";
  const n = readOnlyNote(code, r);
  return n ? `<div class="ro">${esc(n)}</div>` : "";
}

function toggleRow(r, global) {
  const ro = !!r.read_only;
  let extra = "";
  if (r.on && r.entry.startsWith("filesystem:") && r.value && r.value !== "rw" && r.entry !== "filesystem:host-reset") extra = `<span class="badge mode">${esc(r.value)}</span>`;
  return `<div class="item${r.supported ? "" : " off"}${changed(r.prov, global) ? " differs" : ""}">
    <div class="txt"><div class="label">${esc(L(r.label))}${extra}${provBadges(r.prov, global)}${r.extra ? `<span class="badge" title="${esc(t("Flatseal 没有这一项"))}">+</span>` : ""}</div>
    <div class="desc">${esc(L(r.description))}</div>
    <div class="flag"><code>${esc(r.flag)}</code></div>${why(r)}${roNote(r.read_only, r)}</div>
    <label class="switch" title="${esc(ro ? readOnlyNote(r.read_only, r) : "")}"><input type="checkbox" data-toggle="${esc(r.entry)}" ${r.on ? "checked" : ""} ${ro || busy ? "disabled" : ""}><span></span></label></div>`;
}

const ACTION = { revert: () => t("撤销"), revoke: () => t("收回") };

function listRow(r, global) {
  const vals = (r.values || []).map((v) => {
    let ctl = "";
    if (v.editable && !v.revoked && r.entry === "filesystem:other") {
      ctl += `<select data-set="${esc(r.entry)}" data-name="${esc(v.name)}" ${busy ? "disabled" : ""}>${["ro", "rw", "create"].map((m) => `<option ${m === v.state ? "selected" : ""}>${m}</option>`).join("")}</select>`;
    }
    if (v.editable && !v.revoked && (r.entry === "session-bus" || r.entry === "system-bus") && ["talk", "own"].includes(v.state)) {
      ctl += `<select data-set="${esc(r.entry)}" data-name="${esc(v.name)}" ${busy ? "disabled" : ""}>${["talk", "own"].map((m) => `<option ${m === v.state ? "selected" : ""}>${m}</option>`).join("")}</select>`;
    }
    if (v.action) {
      const label = v.action === "revert" && v.revoked && v.prov.origin === "user-revoked" ? t("恢复") : ACTION[v.action]();
      const tip = v.action === "revert" ? t("删掉这一条用户 override, 回到下层的设置") : t("在用户 override 里收回这一条");
      ctl += `<button class="btn small" data-${v.action}="${esc(r.entry)}" data-name="${esc(v.name)}" title="${esc(tip)}" ${busy ? "disabled" : ""}>${esc(label)}</button>`;
    }
    const note = v.read_only ? readOnlyNote(v.read_only, r) : "";
    if (note && !ctl) ctl = `<span class="note" title="${esc(note)}">🔒</span>`;
    return `<div class="val${v.revoked ? " revoked" : ""}${changed(v.prov, global) ? " differs" : ""}" title="${esc(note)}"><code>${esc(v.display)}</code>${provBadges(v.prov, global)}<span class="ctl">${ctl}</span></div>`;
  }).join("");
  let add = "";
  if (r.add) {
    let sel = "";
    if (r.entry === "filesystem:other") sel = `<select data-mode>${(r.modes || []).map((m) => `<option value="${m}">${m === "none" ? t("收回 (!)") : m}</option>`).join("")}</select>`;
    if (r.policies && r.policies.length) {
      const names = { talk: "talk", own: "own", none: t("收回 (none)"), set: t("设置"), unset: t("去掉") };
      sel = `<select data-policy>${r.policies.map((p) => `<option value="${p}">${esc(names[p] || p)}</option>`).join("")}</select>`;
    }
    add = `<form class="add" data-add="${esc(r.entry)}"><input placeholder="${esc(t("例如 {0}", r.example || ""))}" spellcheck="false" ${busy ? "disabled" : ""}>${sel}<button class="btn small" ${busy ? "disabled" : ""}>${esc(t("添加"))}</button></form>`;
  }
  return `<div class="item${r.supported ? "" : " off"}"><div class="txt">
    <div class="label">${esc(L(r.label))}${r.extra ? `<span class="badge">+</span>` : ""}</div>
    <div class="desc">${esc(L(r.description))}</div>
    <div class="flag"><code>${esc(r.flag || "")}</code></div>${why(r)}${roNote(r.read_only, r)}
    ${vals ? `<div class="values">${vals}</div>` : ""}${add}</div></div>`;
}

function portalsCard(p) {
  const title = esc(t("门户 (Portals)"));
  const doc = `<a data-open="store">${esc(t("说明"))}</a>`;
  if (!p || p.error) {
    return card("portals", title, `<div class="pad note err">${esc(t("读不了 permission store:"))} ${esc(p ? p.error : "")}</div>`, doc);
  }
  let h = "";
  for (const r of p.rows) {
    const v = r.state.value;
    const btn = (val, label) => `<button data-portal="${esc(r.id)}" data-value="${val}" aria-pressed="${v === val}" ${busy ? "disabled" : ""}>${esc(label)}</button>`;
    let state = "";
    if (v === "ask") state = t("当前存的是「询问」");
    if (r.state.accuracy && v === "yes" && r.state.accuracy !== "EXACT") state = t("允许的精度: {0}", r.state.accuracy);
    if (r.state.raw && !v) state = t("存的值无法识别 ({0}), 门户按未设置处理", r.state.raw.join(","));
    h += `<div class="item${r.obsolete ? " off" : ""}"><div class="txt"><div class="label">${esc(L(r.label))}</div>
      <div class="desc">${esc(L(r.description))}</div>
      <div class="${r.obsolete ? "why" : "note"}">${esc(L(r.unset))}</div>${state ? `<div class="note warn">${esc(state)}</div>` : ""}</div>
      <div class="seg">${btn("yes", t("允许"))}${btn("no", t("拒绝"))}${btn("", t("未设置"))}</div></div>`;
  }
  return card("portals", title, h, doc);
}

function effectiveCard(d) {
  return card("effective", `${esc(t("生效权限"))} <span class="note">${esc(d.global ? t("全局 override 的内容") : t("和 flatpak info --show-permissions 的输出相同"))}</span>`,
    `<pre class="effective">${esc(d.effective || t("(没有)"))}</pre>`);
}

// ---------- flatpark-spawn ----------

const LOOKUP = { found: ["ok", "✓"], missing: ["no", "✗"], unknown: ["unk", "?"] };

// tags is a list of the panel, each name with what the host found for it;
// edit adds × (take it out: an inherited one is dropped with -name) and,
// on a dropped one, + (put it back).
function tags(list, kind, p, edit) {
  if (!list || !list.length) return `<span class="note">${esc(t("(空)"))}</span>`;
  return `<div class="tags">${list.map((n) => {
    const lk = n.lookup ? LOOKUP[n.lookup] : null;
    const tip = n.removed ? t("从全局名单里去掉了 (-{0})", n.name) : n.inherited ? t("继承自全局") :
      n.lookup === "found" ? t("宿主上: {0}", n.path) : n.lookup === "missing" ? t("宿主上没找到") : n.lookup === "unknown" ? t("还没运行过, 不知道宿主上有没有") : "";
    let btn = "";
    if (edit && n.removed) btn = `<button data-spawnop="add" data-list="${kind}" data-name="${esc(n.name)}" title="${esc(t("加回 {0}", n.name))}" ${busy ? "disabled" : ""}>+</button>`;
    else if (edit) btn = `<button data-spawnop="remove" data-list="${kind}" data-name="${esc(n.name)}" title="${esc(n.inherited ? t("在这个应用里去掉 (写 -{0})", n.name) : t("去掉 {0}", n.name))}" ${busy ? "disabled" : ""}>×</button>`;
    return `<span class="tag${n.inherited ? " inh" : ""}${n.removed ? " rm" : ""}" title="${esc(tip)}">${lk ? `<span class="${lk[0]}">${lk[1]}</span>` : ""}${esc(n.name)}${btn}</span>`;
  }).join("")}</div>`;
}

// spawnProblems: the file cannot be used (the panel is then read-only),
// or has warnings.
function spawnProblems(p) {
  let h = "";
  if (!p.editable) {
    h += `<div class="banner">${esc(p.newer ? t("config.yaml 里有本版本不认识的键, 可能是更新的 flatpark-spawn 写的; 请更新 Parkland 。")
      : t("config.yaml 有错误, 这里只读; 修正文件后切回窗口会重新读取。"))}
      ${(p.problems || []).map((x) => `<div class="note err">${esc(x)}</div>`).join("")}
      ${!p.newer && (p.problems || []).length ? `<div class="note">${esc(p.strict ? t("配置有错误, 宿主侧按 explicit 运行。") : t("配置有错误, 宿主侧按缺省设置运行。"))}</div>` : ""}</div>`;
  }
  for (const x of p.warnings || []) h += `<div class="note warn">${esc(x)}</div>`;
  return h;
}

// levelCards are the five levels to pick from; picking one makes the change.
function levelCards(p, current, edit) {
  return `<div class="levels" role="radiogroup">${p.levels.map((l) => `<div class="level${l.id === current ? " cur" : ""}${edit ? "" : " ro"}" ${edit && l.id !== current ? `data-spawnlevel="${l.id}"` : ""} role="radio" aria-checked="${l.id === current}" aria-disabled="${!edit}">
    <input type="radio" tabindex="-1" ${l.id === current ? "checked" : ""} ${edit ? "" : "disabled"}><div class="lname">${l.id}</div>
    <div class="lines"><div>${esc(t("正常操作会到宿主的部分:"))} ${esc(L(l.host))}</div><div class="m">${esc(t("应用里的恶意代码能做什么:"))} ${esc(L(l.malicious))}</div></div>
    ${p.suggested && p.suggested.level === l.id ? `<span class="badge sug" title="${esc(t("打包者建议的级别"))}">${esc(t("建议"))}</span>` : ""}
    ${l.id === current ? `<span class="badge fp">${esc(t("当前"))}</span>` : ""}</div>`).join("")}</div>`;
}

// spawnSuggestion is the packager's flatpark-spawn suggestion from the
// app's metainfo (flatpark::spawn::*), with a button that opens the
// confirmation prefilled with it while the app is off.
function spawnSuggestion(p, edit) {
  const s = p.suggested;
  if (!s) return "";
  const lists = [["forward", s.forward], ["local", s.local], ["shims", s.shims]].filter(([, v]) => v && v.length)
    .map(([k, v]) => `<b>${k}</b> ${v.map((n) => `<code>${esc(n)}</code>`).join(" ")}`).join(" · ");
  const note = L(s.note);
  return `<div class="suggest"><div><span class="badge sug">${esc(t("打包者建议"))}</span>${s.level ? ` ${esc(t("级别"))} <code><b>${esc(s.level)}</b></code>` : ""}${lists ? " · " + lists : ""}</div>
    ${note ? `<div class="note">${esc(note)}</div>` : ""}${(s.problems || []).map((x) => `<div class="note warn">${esc(x)}</div>`).join("")}
    ${edit && p.level === "off" && s.level && s.level !== "off" ? `<div class="btnrow"><button class="btn small" data-spawnsuggest>${esc(t("按建议开启"))}</button></div>` : ""}</div>`;
}

function spawnCard(p, a) {
  const edit = p.editable && !busy;
  const doc = `<a data-open="spawn">${esc(t("说明"))}</a>`;
  let h = `<div class="pad"><div class="kv">
    <span>${esc(t("生效级别"))}</span><span><code><b>${esc(p.level)}</b></code> ${p.source === "default" ? `<span class="note">${esc(t("没有单独配置, 用全局 default"))}</span>` : `<span class="badge o-user-changed">${esc(p.source)}</span>`}</span>
    <span>talk-name</span><span>${p.talk_name ? `<span class="badge warn">org.freedesktop.Flatpak</span> <span class="note">${esc(t("能在宿主上执行命令"))}</span>` : `<span class="note">${esc(t("没有: flatpark-spawn 什么都不做, 应用留在沙箱里"))}</span>`}</span>
    <span>${esc(t("宿主侧"))}</span><span class="note">${st(p.status)}</span></div>`;
  if (p.mismatch) {
    h += `<div class="banner fixrow"><span>⚠ ${esc(p.level === "off"
      ? t("级别是 off, 但应用仍有 talk-name, 仍然可以自己访问宿主。「修正」会收回 org.freedesktop.Flatpak。")
      : t("给这个应用配置了级别 {0}, 但它没有 talk-name, 所以实际等于 off。「修正」会授予 org.freedesktop.Flatpak (talk)。", p.level))}</span>
      <button class="btn small" data-spawnop="fix" ${edit ? "" : "disabled"}>${esc(t("修正"))}</button></div>`;
  }
  h += spawnMessage() + spawnProblems(p) + spawnSuggestion(p, edit) + `</div>`;

  h += `<div class="pad">${levelCards(p, p.level, edit)}
    ${p.own ? `<div class="btnrow"><button class="btn small" data-spawnop="follow-global" ${edit ? "" : "disabled"}>${esc(t("清除应用级设置, 跟随全局"))}</button>
      <span class="note">${esc(t("删掉 config.yaml 里这个应用的设置 (级别和名单), 改用全局的; talk-name 权限保持不变。"))}</span></div>` : ""}</div>`;

  h += `<div class="pad"><div class="lists">
    <b>forward</b><div><div class="note">${esc(t("总是去宿主 (宿主没有时退回沙箱)"))}</div>${p.forward_unused ? `<div class="note warn">${esc(t("级别 {0} 不使用这张名单。", p.level))}</div>` : ""}${tags(p.forward, "forward", p, edit)}${edit ? addSpawn("forward") : ""}</div>
    <b>local</b><div><div class="note">${esc(t("总是留在沙箱, 优先于 forward"))}</div>${tags(p.local, "local", p, edit)}${edit ? addSpawn("local") : ""}</div>
    <b>shims</b><div><div class="note">${esc(t("在沙箱里放一个同名入口, 任何进程调用都去宿主"))}</div>${tags(p.shims, "shims", p, edit)}${edit ? addSpawn("shims") : ""}</div></div>
    <div class="legend">${esc(t("✓ 宿主上找到 · ✗ 宿主上没找到 · ? 还没运行过 · 虚线: 继承自全局"))}</div></div>`;

  h += `<div class="pad"><b>${esc(t("命令会去哪"))}</b>
    <form class="route" data-route><input class="cmdline" name="command" placeholder="git status" value="${esc(routeQ.command)}" spellcheck="false">
    <select name="level"><option value="">${esc(t("按当前级别"))}</option>${p.levels.map((l) => `<option ${routeQ.level === l.id ? "selected" : ""}>${l.id}</option>`).join("")}</select>
    <input name="cwd" placeholder="${esc(t("工作目录 (默认主目录)"))}" value="${esc(routeQ.cwd)}" spellcheck="false">
    <select name="sandbox_has">${[["", t("沙箱里有: 猜")], ["yes", t("沙箱里有")], ["no", t("沙箱里没有")]].map(([v, l]) => `<option value="${v}" ${routeQ.sandbox_has === v ? "selected" : ""}>${esc(l)}</option>`).join("")}</select>
    <select name="host_has">${[["", t("宿主上有: 猜")], ["yes", t("宿主上有")], ["no", t("宿主上没有")]].map(([v, l]) => `<option value="${v}" ${routeQ.host_has === v ? "selected" : ""}>${esc(l)}</option>`).join("")}</select>
    <button class="btn small" style="grid-column: 3">${esc(t("预览"))}</button></form>`;
  if (routeRes) {
    const r = routeRes;
    h += `<div class="verdict">${r.error ? esc(r.error) : `→ <b class="${r.where}">${esc(r.where === "host" ? t("宿主") : t("沙箱"))}</b>${r.target ? ` <code>${esc(r.target)}</code>` : ""} · ${esc(reason(r.reason))}
      <div class="note">${esc(t("级别 {0}; 假定沙箱里{1}这个命令, 宿主上{2}。", r.level, r.sandbox_has ? t("有") : t("没有"), r.host_has ? t("有") : t("没有")))}${r.asked_host ? " " + esc(t("这一步会问宿主。")) : ""}</div>`}</div>`;
  }
  h += `</div>`;
  return card("spawn", "flatpark-spawn", h, doc);
}

// st is the host side's status file in a line.
function st(s) {
  if (s.error) return esc(s.error);
  const x = s.exists ? esc(t("宿主侧上次运行: {0} (flatpark-spawn {1}, 级别 {2})", s.updated, s.version, s.level))
    : esc(t("宿主侧还没有为这个应用运行过 (没有状态文件), 名单的查找结果未知。"));
  return x + (s.config_error ? ` · <span class="err">${esc(s.config_error)}</span>` : "");
}

function addSpawn(kind) {
  return `<form class="add" data-spawnadd="${kind}"><input placeholder="${esc(t("名字"))}" spellcheck="false" ${busy ? "disabled" : ""}><button class="btn small" ${busy ? "disabled" : ""}>${esc(t("添加"))}</button></form>`;
}

function spawnGlobalCard(p) {
  const edit = p.editable && !busy;
  let h = `<div class="pad"><code>${esc(p.config_path)}</code> ${p.config_exists ? "" : `<span class="note">(${esc(t("没有这个文件, 用缺省设置; 第一次修改时创建"))})</span>`}
    ${spawnMessage()}${spawnProblems(p)}</div>`;
  const none = `<span class="note">${esc(t("(空)"))}</span>`;
  h += `<div class="pad"><div class="note" style="margin-bottom:8px"><b>default</b> · ${esc(t("有权限但没有单独配置的应用用这一级"))}</div>${levelCards(p, p.default, edit)}</div>
    <div class="pad"><div class="lists">
    <b>shims</b><div><div class="note">${esc(t("在沙箱里放一个同名入口, 任何进程调用都去宿主"))}</div>${tags(p.shims, "shims", p, edit)}${edit ? addSpawn("shims") : ""}</div>
    <b>local</b><div><div class="note">${esc(t("总是留在沙箱, 优先于 forward"))}</div>${tags(p.local, "local", p, edit)}${edit ? addSpawn("local") : ""}</div></div></div>
    <div class="pad"><div class="kv">
    <span>use_login_shell_path</span><span><code>${p.use_login_shell_path}</code></span>
    <span>include_path</span><span>${(p.include_path || []).map((x) => `<code>${esc(x)}</code>`).join(" ") || none}</span>
    <span>exclude_path</span><span>${(p.exclude_path || []).map((x) => `<code>${esc(x)}</code>`).join(" ") || none}</span>
    <span>${esc(t("单独配置的应用:"))}</span><span>${(p.apps || []).map((x) => `<code>${esc(x)}</code>`).join(" ") || esc(t("(没有)"))}</span></div>
    <div class="note">${esc(t("查找路径在 config.yaml 里手动编辑。"))}</div></div>`;
  return card("spawn", esc(t("flatpark-spawn 全局设置")), h, `<a data-open="spawn">${esc(t("说明"))}</a>`);
}

// spawnMsg is what the last change of the panel said: when it takes
// effect, or why it was not made. It stays until another page is opened.
let spawnMsg = null;
function spawnMessage() {
  if (!spawnMsg) return "";
  return `<div class="banner${spawnMsg.err ? " err" : " info"}">${spawnMsg.lines.map((l, i) => i ? `<div class="note${l.warn ? " warn" : ""}">${esc(l.text)}</div>` : `<b>${esc(l.text)}</b>`).join("")}</div>`;
}

// effectLines words spawnconf's Effect (no backend text: the fields).
function effectLines(eff, name) {
  if (!eff.changed && !eff.permission) return [{ text: t("没有改动: config.yaml 里已经是这样了。") }];
  const who = eff.global ? t("跟随全局设置的应用") : name;
  const out = [];
  if (eff.switched_on) out.push({ text: t("flatpark-spawn 已为 {0} 打开, 重启后生效。", who) });
  else if (eff.switched_off) out.push({ text: t("flatpark-spawn 已为 {0} 关闭, 重启后生效。", who) });
  else if (eff.restart) out.push({ text: t("已保存; 需要重启 {0} 才生效。", who) });
  else if (eff.narrower) out.push({ text: t("已保存; 最长约 30 秒生效, 重启 {0} 立即生效。", who) });
  else if (eff.wider) out.push({ text: t("已保存; {0} 下一次调用时生效。", who) });
  else if (eff.changed) out.push({ text: t("已保存。") });
  if (eff.permission === "granted") out.push({ text: t("已授予 talk-name org.freedesktop.Flatpak。") });
  if (eff.permission === "revoked") out.push({ text: t("已收回 talk-name org.freedesktop.Flatpak。") });
  if (!eff.changed && eff.permission) out.unshift({ text: t("权限已与级别一致。") });
  if (eff.still_reaches) out.push({ text: t("{0} 仍然能访问 org.freedesktop.Flatpak (整个会话总线或通配名字), 仍能在宿主上执行命令。", name), warn: true });
  return out;
}

// ---------- about ----------

// blocks lays out a description (paragraphs and lists, plain text from the
// backend) in the page's language, English when there is no Chinese.
function blocks(desc) {
  if (!desc) return "";
  const b = (getLang() === "en" ? desc.en : desc.zh && desc.zh.length ? desc.zh : desc.en) || [];
  return b.map((x) => x.kind === "p" ? `<p>${esc(x.text)}</p>`
    : `<${x.kind === "ol" ? "ol" : "ul"}>${(x.items || []).map((li) => `<li>${esc(li)}</li>`).join("")}</${x.kind === "ol" ? "ol" : "ul"}>`).join("");
}

const URLS = {
  homepage: "官网", bugtracker: "问题反馈", help: "帮助", donation: "捐赠", translate: "翻译",
  "vcs-browser": "源码", faq: "常见问题", contact: "联系", contribute: "参与",
};

function fmtDate(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  return isNaN(d) ? iso : d.toLocaleString(getLang() === "en" ? "en" : "zh-CN", { dateStyle: "medium", timeStyle: "short" });
}

function releaseHTML(r, open, extra) {
  const body = blocks(r.description);
  return `<details class="rel"${open ? " open" : ""}><summary><b>${esc(r.version)}</b>${r.date ? `<span class="note">${esc(r.date)}</span>` : ""}
    ${r.type && r.type !== "stable" ? `<span class="badge">${esc(r.type)}</span>` : ""}${extra}</summary>
    <div class="desc">${body || `<p class="note">${esc(t("没有更新说明。"))}</p>`}</div></details>`;
}

function aboutTab(d) {
  const ab = d.about;
  if (!ab) return "";
  let h = "";
  if (ab.newer && ab.newer.length) {
    h += `<div class="banner info"><b>${esc(t("有新版本 {0}", ab.newer[0].version))}</b> <span class="note">${esc(t("remote {0} 上有比已安装的 {1} 更新的版本。", ab.origin, ab.version))}</span></div>`;
  }
  const summary = L(ab.summary);
  let desc = summary ? `<p class="summary">${esc(summary)}</p>` : "";
  desc += blocks(ab.description) || `<p class="note">${esc(ab.metainfo ? t("metainfo 里没有描述。") : t("这个应用没有 metainfo 文件。"))}</p>`;
  if (ab.metainfo_error) desc += `<p class="note err">${esc(ab.metainfo_error)}</p>`;
  const kv = [];
  if (ab.developer) kv.push([t("开发者"), esc(ab.developer)]);
  if (ab.project_license) kv.push([t("许可证"), `<code>${esc(ab.project_license)}</code>`]);
  if ((ab.categories || []).length) kv.push([t("分类"), ab.categories.map((c) => `<span class="badge">${esc(c)}</span>`).join(" ")]);
  if (kv.length) desc += `<div class="kv">${kv.map(([k, v]) => `<span>${esc(k)}</span><span>${v}</span>`).join("")}</div>`;
  h += card("about-desc", esc(t("描述")), `<div class="pad prose">${desc}</div>`, "", false);

  const links = (ab.urls || []).map((u) => `<button class="btn small" data-url="${esc(u.url)}" title="${esc(u.url)}">${esc(URLS[u.type] ? t(URLS[u.type]) : u.type)}</button>`);
  links.push(`<button class="btn small" data-act="appstream">${esc(t("在软件中心查看"))}</button>`);
  h += card("about-links", esc(t("链接")), `<div class="pad btnrow">${links.join("")}</div>`, "", false);

  const inst = [[t("ref"), `<code>${esc(ab.ref)}</code>`], [t("commit"), `<code>${esc(ab.commit || "")}</code>`],
    [t("来源"), esc(ab.origin || t("本地"))], [t("安装"), esc(ab.installation)], [t("安装时间"), esc(fmtDate(ab.installed))]];
  if (ab.runtime) inst.push(["runtime", `<code>${esc(ab.runtime)}</code>`]);
  inst.push([t("运行"), `<span class="cmdline"><code>${esc(ab.run_command)}</code><button class="btn small" data-copy="${esc(ab.run_command)}">${esc(t("复制"))}</button></span>`]);
  h += card("about-install", esc(t("安装信息")), `<div class="pad"><div class="kv">${inst.map(([k, v]) => `<span>${esc(k)}</span><span>${v}</span>`).join("")}</div></div>`, "", false);

  const rel = [];
  for (const r of ab.newer || []) rel.push(releaseHTML(r, false, `<span class="badge warn">${esc(t("未安装"))}</span>`));
  (ab.releases || []).forEach((r, i) => rel.push(releaseHTML(r, i === 0, i === 0 ? `<span class="badge fp">${esc(t("已安装"))}</span>` : "")));
  h += card("about-releases", esc(t("更新记录")), rel.length ? `<div class="pad rels">${rel.join("")}</div>` : `<div class="pad note">${esc(t("metainfo 里没有更新记录。"))}</div>`, "", false);
  return h;
}

// ---------- disk ----------

// loadDisk asks for the shown page's Disk tab (start: begin measuring)
// and asks again while something is being measured.
async function loadDisk(start) {
  clearTimeout(diskTimer);
  if (!detail) return;
  const key = detail.key;
  try {
    disk = detail.global ? await call("GlobalDisk", start) : await call("AppDisk", key, start);
    diskKey = key;
  } catch (e) {
    disk = { error: String(e.message || e) };
    diskKey = key;
  }
  if (!detail || detail.key !== key || currentTab() !== "disk") return;
  renderDetail();
  if (disk && disk.running) diskTimer = setTimeout(() => { if (detail && detail.key === key && currentTab() === "disk") loadDisk(false); }, 600);
}

// sizeOf is a measurement in a few words.
function sizeOf(m) {
  if (!m || !m.state) return `<span class="note">${esc(t("未统计"))}</span>`;
  if (m.state === "error") return `<span class="note err" title="${esc(m.error)}">${esc(t("统计失败"))}</span>`;
  if (m.state === "running") return `<span class="note"><span class="spin"></span>${esc(t("统计中 {0}", fmtBytes(m.size.bytes)))}</span>`;
  const u = m.size.unreadable ? ` <span class="note warn" title="${esc(t("有 {0} 个目录读不了, 没有算进去", m.size.unreadable))}">⚠</span>` : "";
  return `<b title="${esc(t("{0} 字节, {1} 个文件; 实际占用 {2}", m.size.bytes, m.size.files, fmtBytes(m.size.allocated)))}">${esc(fmtBytes(m.size.bytes))}</b>${u}`;
}

const MODE = { ro: "只读", rw: "读写", create: "可创建" };
// mgmtNote is what a Disk tab says by its delete actions while the
// management profile is not active ("" when it is).
function mgmtNote(m) {
  if (!m || m.active) return "";
  if (m.requested) return `<span class="note warn">${esc(t("管理档已开启, 重启 Parkland 后生效。"))}</span>`;
  return `<span class="note">${esc(t("需要管理档"))}</span> <button class="btn small" data-menu="mgmt-on">${esc(t("开启管理档"))}</button>`;
}
const offTitle = (m) => (m && m.active ? "" : ` title="${esc(t("需要管理档"))}"`);

function bars(items, total) {
  const max = Math.max(1, ...items.map((x) => x.bytes));
  return `<div class="bars">${items.map((x) => `<div class="bar"${x.key ? ` data-diskapp="${esc(x.key)}" role="button" tabindex="0"` : ""}>
    <span class="bl" title="${esc(x.title || x.label)}">${esc(x.label)}</span><span class="bt"><span style="width:${(100 * x.bytes / max).toFixed(1)}%"></span></span>
    <span class="bv">${esc(fmtBytes(x.bytes))}</span></div>`).join("")}</div>`;
}

function diskTab(d) {
  const x = disk && diskKey === d.key ? disk : null;
  if (!x) return `<div class="pad note">${esc(t("正在读取"))}</div>`;
  if (x.error) return `<div class="banner err">${esc(x.error)}</div>`;
  const refresh = `<button class="btn small" data-act="disk-refresh" ${x.running ? "disabled" : ""}>${esc(t("重新计算"))}</button>`;
  let h = `<div class="btnrow right">${x.running ? `<span class="note"><span class="spin"></span>${esc(t("正在后台统计"))}</span>` : ""}${refresh}</div>`;

  let app = `<div class="pad"><div class="kv"><span>${esc(t("部署目录"))}</span><span>${sizeOf(x.deploy)} <code class="path">${esc(x.deploy.path)}</code></span>`;
  if (x.runtime) {
    const r = x.runtime;
    app += `<span>runtime</span><span><code>${esc(r.ref)}</code> ${r.missing ? `<span class="note warn">${esc(t("没有安装在能看到的安装里"))}</span>` : sizeOf(r) +
      ` <span class="note">${esc(r.shared_with ? t("与另外 {0} 个应用共用", r.shared_with) : t("只有这个应用在用"))}</span>`}</span>`;
  }
  app += `</div><div class="note">${esc(t("按 inode 去重统计 (和 du -sb 一样), ostree 的硬链接不重复算。"))}</div></div>`;
  h += card("disk-app", esc(t("应用本身")), app, "", false);

  let data;
  if (!x.data_exists) data = `<div class="pad note">${esc(t("还没有数据目录 (应用没运行过, 或数据已删除)。"))} <code>${esc(x.data.path)}</code></div>`;
  else {
    data = `<div class="pad"><div class="kv"><span>${esc(t("总大小"))}</span><span>${sizeOf(x.data)} <code class="path">${esc(x.data.path)}</code></span></div>`;
    if (x.data.state === "done" && (x.data.children || []).length) data += bars(x.data.children.slice(0, 12).map((c) => ({ label: c.name, bytes: c.size.bytes })));
    const m = x.management, off = !m.active || x.self ? "disabled" : "";
    const cache = (x.data.children || []).find((c) => c.name === "cache");
    data += `<div class="btnrow"><button class="btn small" data-opendir="${esc(x.data.path)}">${esc(t("打开"))}</button>
      <button class="btn small" data-diskdel="${esc(x.data.path)}" data-cache="1" data-size="${cache ? cache.size.bytes : ""}" ${off}${offTitle(m)}>${esc(t("清空缓存"))}</button><button class="btn small danger" data-diskdel="${esc(x.data.path)}" data-size="${x.data.state === "done" ? x.data.size.bytes : ""}" ${off}${offTitle(m)}>${esc(t("删除数据"))}</button>${x.self ? `<span class="note">${esc(t("Parkland 不删除自己的数据"))}</span>` : mgmtNote(m)}</div></div>`;
  }
  h += card("disk-data", esc(t("数据目录")), data, "", false);

  let acc = "";
  if (x.user_dirs_guessed) acc += `<div class="pad note">${esc(t("读不到宿主的 user-dirs.dirs, xdg-download 等目录按默认名字推测。"))}</div>`;
  const access = x.access || [];
  if (!access.length) acc += `<div class="pad note">${esc(t("这个应用没有文件系统权限, 只能通过门户访问你选择的文件。"))}</div>`;
  acc += access.map((r) => {
    let size;
    if (r.host) size = `<span class="note">${esc(t("只列不算"))}</span>`;
    else if (r.unset) size = `<span class="note">${esc(t("这个目录没有设置, flatpak 不共享"))}</span>`;
    else if (r.measure) size = sizeOf(r.measure);
    else if (!r.readable && !x.management.active) size = `<span class="note" title="${esc(t("Parkland 自己读不到这个路径"))}">${esc(t("需要管理档才能统计"))}</span>`;
    else if (!r.readable) size = `<button class="btn small" data-measure="${esc(r.path)}" title="${esc(t("Parkland 自己读不到这个路径, 在宿主上用 du 统计"))}">${esc(t("计算"))}</button>`;
    else size = `<button class="btn small" data-measure="${esc(r.path)}">${esc(t("计算"))}</button>`;
    return `<div class="item"><div class="txt"><div class="label"><code>${esc(r.display)}</code><span class="badge mode">${esc(t(MODE[r.mode] || r.mode))}</span>${provBadges(r.prov, false)}</div>
      ${r.path ? `<div class="desc"><code class="path">${esc(r.path)}</code>${r.guessed ? ` <span class="badge warn">${esc(t("推测"))}</span>` : ""}</div>` : ""}</div><div class="sz">${size}</div></div>`;
  }).join("");
  h += card("disk-access", esc(t("能访问的目录")), acc, "", false);
  return h;
}

function globalDiskTab() {
  const x = disk && diskKey === "global" ? disk : null;
  if (!x) return `<div class="pad note">${esc(t("正在读取"))}</div>`;
  if (x.error) return `<div class="banner err">${esc(x.error)}</div>`;
  let h = `<div class="btnrow right">${x.running ? `<span class="note"><span class="spin"></span>${esc(t("正在后台统计"))}</span>` : ""}<button class="btn small" data-act="disk-refresh" ${x.running ? "disabled" : ""}>${esc(t("重新计算"))}</button></div>`;
  let va = `<div class="pad"><div class="kv"><span>${esc(t("总占用"))}</span><span>${sizeOf(x.var_app)} <code class="path">${esc(x.var_app.path)}</code></span></div>`;
  if (x.var_app_error) va += `<div class="note err">${esc(x.var_app_error)}</div>`;
  const sized = (x.apps || []).filter((a) => a.sized && a.installed);
  if (sized.length) va += bars(sized.slice(0, 20).map((a) => ({ label: a.name || a.id, title: a.id, bytes: a.size.bytes, key: a.key })));
  va += `<div class="note">${esc(t("点一行打开那个应用的磁盘页。"))}</div></div>`;
  h += card("gdisk-apps", esc(t("应用数据 (~/.var/app)")), va, "", false);

  let left = `<div class="pad note">${esc(t("~/.var/app 里没有对应已安装应用的目录 (所有能看到的安装里都没有这个 id)。"))}</div>`;
  if ((x.uncertain || []).length) left += `<div class="pad note warn">${esc(t("有些安装看不到 (installations.d), 这里列的应用可能装在那里。"))}</div>`;
  if (!x.leftovers.length) left += `<div class="pad note">${esc(t("没有残留数据。"))}</div>`;
  left += (x.leftovers || []).map((a) => `<div class="item"><div class="txt"><div class="label"><code>${esc(a.id)}</code></div>
    <div class="desc">${esc(t("最后修改: {0}", fmtDate(a.modified)))}</div></div>
    <div class="sz">${a.sized ? `<b>${esc(fmtBytes(a.size.bytes))}</b>` : sizeOf(x.var_app)}</div>
    <div class="ctl"><button class="btn small" data-opendir="${esc(a.path)}">${esc(t("打开"))}</button><button class="btn small danger" data-diskdel="${esc(a.path)}" data-size="${a.sized ? a.size.bytes : ""}" ${x.management.active ? "" : "disabled"}${offTitle(x.management)}>${esc(t("删除"))}</button></div></div>`).join("");
  if (x.leftovers.length && !x.management.active) left += `<div class="pad">${mgmtNote(x.management)}</div>`;
  h += card("gdisk-left", esc(t("残留数据")), left, x.leftovers.length ? `<span class="badge mod n">${x.leftovers.length}</span>` : "", false);

  const rts = (x.runtimes || []).map((r) => `<div class="item"><div class="txt"><div class="label"><code>${esc(r.ref)}</code>
    ${r.unused ? `<span class="badge warn">${esc(t("未使用"))}</span>` : ""}${r.extension_of ? `<span class="badge">${esc(t("扩展"))}</span>` : ""}</div>
    <div class="desc">${esc(r.installation)} · ${esc(r.extension_of ? t("扩展 {0}", r.extension_of) : r.used_by.length ? t("{0} 个应用在用", r.used_by.length) : t("没有应用在用"))}</div></div>
    <div class="sz">${sizeOf(r)}</div>${r.unused ? `<div class="ctl"><button class="btn small danger" data-rtdel="${esc(r.path)}" ${x.management.active ? "" : "disabled"}${offTitle(x.management)}>${esc(t("卸载"))}</button></div>` : ""}</div>`).join("");
  const unused = (x.runtimes || []).filter((r) => r.unused);
  let rtFoot = "";
  if (unused.length) rtFoot = `<div class="pad btnrow"><button class="btn small danger" data-rtdel="*" ${x.management.active ? "" : "disabled"}${offTitle(x.management)}>${esc(t("卸载全部未使用的 runtime ({0})", unused.length))}</button>${mgmtNote(x.management)}</div>`;
  h += card("gdisk-runtimes", esc(t("Runtime")), (rts || `<div class="pad note">${esc(t("没有找到 runtime。"))}</div>`) + rtFoot,
    unused.length ? `<span class="badge mod n">${unused.length}</span>` : "", false);
  return h;
}

// ---------- uninstall ----------

let uninst = null; // { info, deleteData, running, result }

async function openUninstall() {
  if (!detail || !detail.app) return;
  try {
    uninst = { info: await call("UninstallInfo", detail.key), deleteData: false, running: false, result: null };
  } catch (e) { toast(String(e.message || e), true); return; }
  renderUninstall();
  const d = $("#dlg");
  d.oncancel = (ev) => { if (uninst && uninst.running) ev.preventDefault(); else uninst = null; };
  if (!d.open) d.showModal();
  const c = d.querySelector('[data-ans="no"]');
  if (c) c.focus();
  pollUninstall();
}

// pollUninstall keeps the data size in the dialog current while it is
// being measured.
function pollUninstall() {
  const u = uninst;
  if (!u || !u.info.data_exists || u.info.data.state !== "running") return;
  setTimeout(async () => {
    if (uninst !== u || u.running || u.result) return;
    try { u.info = await call("UninstallInfo", u.info.key); } catch { return; }
    if (uninst === u) { renderUninstall(); pollUninstall(); }
  }, 600);
}

function renderUninstall() {
  const u = uninst;
  if (!u) return;
  const i = u.info, m = i.management;
  let h = `<h2>${esc(t("卸载 {0}?", i.name))}</h2><div class="kv">
    <span>ref</span><span><code>${esc(i.ref)}</code></span>
    <span>${esc(t("安装"))}</span><span>${esc(kindLabel(i.install_kind))} (${esc(i.installation)})</span></div>`;
  if (i.self) {
    h += `<p>${esc(t("Parkland 不能卸载自己; 请用软件中心或 flatpak uninstall。"))}</p><div class="row"><button class="btn" data-ans="no">${esc(t("关闭"))}</button></div>`;
    $("#dlg").innerHTML = h;
    return;
  }
  if (u.result) {
    const r = u.result;
    h += `<div class="banner ${r.ok ? "info" : "err"}"><b>${esc(r.ok ? t("已卸载。") : t("卸载失败 (退出码 {0})", r.code))}</b>${r.error && !r.ok ? `<div class="note">${esc(r.error)}</div>` : ""}</div>
      <pre class="output">${esc("$ " + (r.command || []).join(" ") + "\n" + (r.output || ""))}</pre>
      ${r.ok && i.running ? `<p class="note">${esc(t("{0} 正在运行, 要等它退出后才真正消失。", i.name))}</p>` : ""}
      <div class="row"><button class="btn primary" data-ans="done">${esc(t("关闭"))}</button></div>`;
    $("#dlg").innerHTML = h;
    return;
  }
  const size = i.data_exists ? (i.data.state === "done" ? fmtBytes(i.data.size.bytes) : i.data.state === "running" ? t("统计中 {0}", fmtBytes(i.data.size.bytes)) : "") : "";
  h += `<label class="check"><input type="checkbox" data-deldata ${u.deleteData ? "checked" : ""} ${i.data_exists ? "" : "disabled"} ${u.running ? "disabled" : ""}>
    <span>${esc(t("同时删除数据 ({0})", "~/.var/app/" + i.id))}${u.deleteData && i.data_exists ? ` <b class="err">${esc(size)}</b>` : ""}${i.data_exists ? "" : ` <span class="note">${esc(t("(没有数据目录)"))}</span>`}</span></label>`;
  if (u.deleteData) h += `<p class="note warn">${esc(t("数据删除后无法恢复: 设置、登录状态、本地文件都会丢失。"))}</p>`;
  if (i.install_kind === "system") h += `<p class="note">${esc(t("系统安装: 宿主会弹出管理员认证。"))}</p>`;
  if (i.running) h += `<p class="note">${esc(t("{0} 正在运行; flatpak 允许卸载, 它要退出后才真正消失。", i.name))}</p>`;
  if (!m.active) {
    h += `<div class="banner"><b>${esc(t("卸载需要管理档"))}</b>
      <div class="note">${esc(t("管理档给 Parkland 加上 --talk-name=org.freedesktop.Flatpak, 写在它自己的 override 里。开启后本应用能在宿主上执行命令。"))}</div>
      ${m.requested ? `<div class="note warn">${esc(t("已经开启, 重启 Parkland 后生效。"))}</div>`
        : `<div class="btnrow"><button class="btn small" data-mgmt="on">${esc(t("开启管理档"))}</button></div>`}</div>`;
  }
  h += `<div class="row"><button class="btn" data-ans="no" ${u.running ? "disabled" : ""}>${esc(t("取消"))}</button>
    <button class="btn danger-fill" data-ans="uninstall" ${m.active && !u.running ? "" : "disabled"}>${esc(u.running ? t("正在卸载") : t("卸载"))}</button></div>`;
  $("#dlg").innerHTML = h;
}

async function runUninstall() {
  const u = uninst;
  if (!u || u.running) return;
  u.running = true;
  renderUninstall();
  let r;
  try { r = await call("Uninstall", u.info.key, u.deleteData); } catch (e) { r = { error: String(e.message || e), code: -1 }; }
  u.running = false;
  u.result = { ok: !!r.ok, code: r.code ?? -1, output: r.output || "", command: r.command || [], error: r.error || "" };
  if (r.list) {
    apps = r.list;
    icons.delete(u.info.key);
    renderList();
    if (r.ok && r.next !== u.info.key) u.next = r.next || "global";
  }
  renderUninstall();
}

async function setMgmt(on) {
  const cur = mgmt || await call("Management");
  const r = await call("SetManagement", on, cur.revision);
  mgmt = r.management;
  if (r.error) toast(r.conflict ? t("文件已在外部修改, 已按磁盘重新读取, 这次修改没有写入。") : r.error, true);
  else toast(on ? t("管理档已开启, 重启 Parkland 后生效。") : t("管理档已关闭, 重启 Parkland 后生效。"));
  if (uninst) { uninst.info.management = mgmt; renderUninstall(); }
  else if (detail && currentTab() === "disk") loadDisk(false);
}

// ---------- delete (Disk tabs, management profile) ----------

// showResults shows what host commands printed when one failed.
function showResults(title, rep) {
  const d = $("#dlg");
  const out = (rep.results || []).map((r) => `<pre class="output">${esc("$ " + (r.command || []).join(" ") + "\n" + (r.output || ""))}</pre>`).join("");
  d.innerHTML = `<h2>${esc(title)}</h2><div class="banner err">${esc(rep.error || "")}</div>${out}<div class="row"><button class="btn primary" data-ans="ok">${esc(t("关闭"))}</button></div>`;
  d.querySelector('[data-ans="ok"]').onclick = () => d.close();
  d.oncancel = null;
  d.showModal();
}

async function deleteData(path, cacheOnly, size) {
  const id = path.split("/").pop();
  const sz = size !== "" && size !== undefined ? ` <b class="err">${esc(fmtBytes(Number(size)))}</b>` : "";
  const body = cacheOnly
    ? `<p><code class="path">${esc(path + "/cache")}</code>${sz}</p><p class="note">${esc(t("缓存删除后, 应用下次启动时会重新生成。如果它正在运行, 先退出它。"))}</p>`
    : `<p><code class="path">${esc(path)}</code>${sz}</p><p class="note warn">${esc(t("数据删除后无法恢复: 设置、登录状态、本地文件都会丢失。"))}</p><p class="note">${esc(t("如果它正在运行, 先退出它。"))}</p>`;
  if (!(await ask(cacheOnly ? t("清空 {0} 的缓存?", id) : t("删除 {0} 的数据?", id), body, cacheOnly ? t("清空缓存") : t("删除数据")))) return;
  let r;
  try { r = await call("DeleteData", path, cacheOnly); } catch (e) { r = { ok: false, error: String(e.message || e) }; }
  if (r.ok) toast(cacheOnly ? t("已清空缓存") : t("已删除数据"));
  else showResults(cacheOnly ? t("清空缓存失败") : t("删除数据失败"), r);
  loadDisk(true);
}

async function removeRuntimes(which) {
  const all = (disk && disk.runtimes) || [];
  const rows = which === "*" ? all.filter((r) => r.unused) : all.filter((r) => r.path === which);
  if (!rows.length) return;
  const sys = rows.some((r) => r.installation !== "user");
  const body = `${rows.map((r) => `<div><code>${esc(r.ref)}</code> <span class="note">${esc(r.installation)}${r.state === "done" ? " · " + esc(fmtBytes(r.size.bytes)) : ""}</span></div>`).join("")}
    <p class="note">${esc(t("没有应用在用这些 runtime; 卸载前还会问一次宿主的 flatpak, 确认看不到的安装里也没有应用在用。"))}</p>${sys ? `<p class="note">${esc(t("系统安装: 宿主会弹出管理员认证。"))}</p>` : ""}`;
  if (!(await ask(rows.length === 1 ? t("卸载 {0}?", rows[0].ref) : t("卸载 {0} 个未使用的 runtime?", rows.length), body, t("卸载")))) return;
  toast(t("正在卸载"));
  let r;
  try { r = await call("RemoveRuntimes", rows.map((x) => x.path)); } catch (e) { r = { ok: false, error: String(e.message || e) }; }
  if (r.ok) toast(t("已卸载。"));
  else showResults(t("卸载失败"), r);
  loadDisk(true);
}

// ---------- intro ----------

function renderIntro() {
  const zh = getLang() !== "en";
  $("#main").innerHTML = `<div class="page intro"><h1>${esc(t("欢迎使用 Parkland"))}</h1>
  <p>${esc(t("这里管所有已安装应用的权限, 不分来源 (Flathub、FlatPark、其他 remote、本地安装包)。改动立即写入你的用户级 override, 和 flatpak override 写出的完全一样; 应用下次启动时生效。"))}</p>
  <h2>${esc(t("权限的光谱"))}</h2>
  <div class="spectrum">
    <div><b>${esc(t("沙箱内"))}</b>${esc(t("应用自己的数据目录, 门户 (文件选择、打开链接) 让你逐次授权。"))}</div>
    <div><b>${esc(t("具体的资源"))}</b>${esc(t("网络、声音、GPU、某个文件夹 (如 下载)。范围清楚, 一般放心给。"))}</div>
    <div><b>${esc(t("宽的资源"))}</b>${esc(t("整个主目录、所有设备、X11。应用能读到很多东西, 但仍在沙箱里。"))}</div>
    <div class="out"><b>${esc(t("离开沙箱"))}</b>${esc(t("talk-name org.freedesktop.Flatpak、整个会话总线、写 override 的权限、主目录可写时改自己的启动脚本。"))}</div>
  </div>
  <h2>${esc(t("什么才是真正离开沙箱"))}</h2>
  <ul>
    <li>${esc(t("能在宿主上执行命令的权限: --talk-name=org.freedesktop.Flatpak (flatpark-spawn 用的就是它)、--socket=session-bus。有了它们, 应用里的任何代码 (包括插件) 都能以你的身份做任何事。"))}</li>
    <li>${esc(t("能改 override 的权限: 本应用 (和 Flatseal) 能写用户级 override, 所以它本身就能给任何应用、包括它自己, 打开所有权限。"))}</li>
    <li>${esc(t("flatpark-spawn 的级别 (explicit 到 full) 只决定应用正常操作有多少落到宿主上; 只有 off 加上收回 talk-name 才是边界。"))}</li>
  </ul>
  <h2>${esc(t("怎么用"))}</h2>
  <ul>
    <li>${esc(t("每一项都标出来源: manifest (打包者给的)、系统、用户加的、用户收回的; 「和 manifest 不同」表示你改过。"))}</li>
    <li>${esc(t("「恢复默认」删掉这个应用的用户 override。全局页面改的是所有应用共用的那一份。"))}</li>
    <li>${esc(t("用 flatpak override 或别的工具改了文件, 切回这个窗口时会重新读取, 以磁盘为准。"))}</li>
  </ul>
  <h2>${esc(t("文档"))}</h2>
  <ul>
    <li><a data-open="override">${esc(t("flatpak override 和常见情况"))}</a></li>
    <li><a data-open="store">${esc(t("门户权限 (permission store)"))}</a></li>
    <li><a data-open="spawn">${esc(t("flatpark-spawn 的级别"))}</a></li>
    <li><a data-open="trust">${esc(t("信任与安全"))}</a></li>
  </ul>
  <p><button class="btn primary" data-act="intro-done">${esc(t("开始"))}</button></p></div>`;
  void zh;
}

// ---------- actions ----------

async function apply(edit) {
  if (!detail || busy) return;
  busy = true;
  edit.revision = detail.revision;
  try {
    const r = await call("Apply", detail.key, edit);
    if (r.detail) detail = r.detail;
    if (!r.error) edited.add(detail.key);
    if (r.conflict) toast(t("文件已在外部修改, 已按磁盘重新读取, 这次修改没有写入。"), true);
    else if (r.error) toast(t("没有修改: {0}", r.error), true);
  } catch (e) {
    toast(String(e.message || e), true);
  } finally {
    busy = false;
  }
  patchRow();
  renderDetail();
}

// setOption turns a FlatPark suggestion on or off.
async function setOption(slug, on) {
  if (!detail || busy) return;
  const o = (detail.options || []).find((x) => x.slug === slug);
  // A half-on switch is turned on.
  if (o && o.state === "partial") on = true;
  busy = true;
  try {
    const r = await call("SetOption", detail.key, slug, on, detail.revision);
    if (r.detail) detail = r.detail;
    if (!r.error) edited.add(detail.key);
    if (r.conflict) toast(t("文件已在外部修改, 已按磁盘重新读取, 这次修改没有写入。"), true);
    else if (r.below) toast(t("这组权限由下层 (manifest、系统级或全局 override) 提供, 这里关不掉。"), true);
    else if (r.error) toast(t("没有修改: {0}", r.error), true);
  } catch (e) {
    toast(String(e.message || e), true);
  } finally {
    busy = false;
  }
  patchRow();
  renderDetail();
}

// patchRow updates the list row of the shown app from its page.
function patchRow() {
  if (detail && detail.app) {
    const i = apps.findIndex((a) => a.key === detail.app.key);
    if (i >= 0) apps[i] = detail.app;
    renderList();
  }
}

async function reset() {
  if (!detail) return;
  const r = await call("Reset", detail.key);
  if (r.detail) detail = r.detail;
  if (!r.error) edited.add(detail.key);
  if (r.error) toast(r.error, true);
  else toast(t("已恢复默认"));
  patchRow();
  renderDetail();
}

// ask shows a question in the page (WebKitGTK under Wails is not sure to
// show the native confirm()); resolves true for ok.
function ask(title, body, ok) {
  return new Promise((resolve) => {
    const d = $("#dlg");
    d.innerHTML = `<h2>${esc(title)}</h2>${body}<div class="row"><button class="btn" data-ans="no">${esc(t("取消"))}</button><button class="btn primary" data-ans="yes">${esc(ok)}</button></div>`;
    const done = (v) => { d.close(); resolve(v); };
    d.querySelector('[data-ans="no"]').onclick = () => done(false);
    d.querySelector('[data-ans="yes"]').onclick = () => done(true);
    d.oncancel = () => resolve(false);
    d.showModal();
    d.querySelector('[data-ans="no"]').focus();
  });
}

// askSpawn is the question before an app leaves the sandbox, prefilled
// with the packager's suggestion (level, and names to add) when the app's
// metainfo makes one. Resolves {level, add: [[list, name]…]} or null.
function askSpawn(name, level, p) {
  const s = p.suggested || {};
  const have = new Set([...(p.forward || []), ...(p.local || []), ...(p.shims || [])].filter((n) => !n.removed).map((n) => n.name));
  const names = [];
  for (const list of ["forward", "local", "shims"]) for (const n of s[list] || []) if (!have.has(n)) names.push([list, n]);
  return new Promise((resolve) => {
    const d = $("#dlg");
    const opts = p.levels.filter((l) => l.id !== "off").map((l) => `<option value="${l.id}" ${l.id === level ? "selected" : ""}>${l.id}${l.id === s.level ? " · " + t("建议") : ""}</option>`).join("");
    d.innerHTML = `<h2>${esc(t("让 {0} 离开沙箱?", name))}</h2>
      <p>${esc(t("这一步才是离开沙箱: 应用有了 talk-name 之后, 它 (包括它的插件) 能以你的身份在宿主上执行任意命令, 级别只决定它正常操作时有多少落到宿主上。"))}</p>
      <p>${esc(t("Parkland 会把级别设为所选的一级, 并在 {0} 的 override 里加上 --talk-name=org.freedesktop.Flatpak; 以后调回 off 会收回它。", name))}</p>
      <label class="check">${esc(t("级别"))} <select data-dlglevel>${opts}</select></label>
      ${s.note ? `<p class="note">${esc(t("打包者建议"))}: ${esc(L(s.note))}</p>` : ""}
      ${names.length ? `<label class="check"><input type="checkbox" data-dlgnames checked><span>${esc(t("同时加上建议的名单: {0}", names.map(([l, n]) => l + " " + n).join(", ")))}</span></label>` : ""}
      <div class="row"><button class="btn" data-ans="no">${esc(t("取消"))}</button><button class="btn primary" data-ans="yes">${esc(t("离开沙箱, 设为 {0}", level))}</button></div>`;
    const sel = d.querySelector("[data-dlglevel]"), yes = d.querySelector('[data-ans="yes"]');
    sel.onchange = () => { yes.textContent = t("离开沙箱, 设为 {0}", sel.value); };
    const done = (v) => { d.close(); resolve(v); };
    d.querySelector('[data-ans="no"]').onclick = () => done(null);
    yes.onclick = () => { const cb = d.querySelector("[data-dlgnames]"); done({ level: sel.value, add: cb && cb.checked ? names : [] }); };
    d.oncancel = () => resolve(null);
    d.showModal();
    d.querySelector('[data-ans="no"]').focus();
  });
}

const SPAWN_ERR = {
  conflict: () => t("config.yaml 或 override 在外部被修改, 已按磁盘重新读取, 这次修改没有写入。"),
  layout: () => t("这处写法无法自动修改, 请手动编辑 config.yaml。"),
  invalid: () => t("config.yaml 有错误, 无法修改; 请先修正文件。"),
};

// spawnSet makes a change of the flatpark-spawn panel. A change that would
// give the app the talk-name (the backend's preview says so) is asked
// about first: that step, not the level, is what leaves the sandbox.
async function spawnSet(e) {
  if (!detail || !detail.spawn || busy) return;
  e.stamp = detail.spawn.stamp;
  e.revision = detail.revision || "";
  const key = detail.key, name = detail.app ? detail.app.name : "";
  let extra = [];
  if (detail.app && e.op === "level") {
    let p;
    try { p = await call("PreviewSpawn", key, e); } catch (err) { toast(String(err.message || err), true); return; }
    if (p.grants) {
      const got = await askSpawn(name, e.level, detail.spawn);
      if (!got) return;
      e.level = got.level;
      extra = got.add;
    }
  }
  busy = true;
  renderDetail();
  let r;
  try {
    r = await call("SetSpawn", key, e);
  } catch (err) {
    r = { error: String(err.message || err) };
  } finally {
    busy = false;
  }
  if (r.detail && sel === key) detail = r.detail;
  if (r.code === "permission") {
    spawnMsg = { err: true, lines: [{ text: t("config.yaml 已修改, 但 talk-name 权限没有改。") }, { text: r.error }, { text: t("可以点「修正」重试。") }] };
  } else if (r.error) {
    const text = SPAWN_ERR[r.code] ? SPAWN_ERR[r.code]() : t("没有修改: {0}", r.error);
    spawnMsg = { err: true, lines: [{ text }] };
    toast(text, true);
  } else if (r.effect) {
    spawnMsg = { err: false, lines: effectLines(r.effect, name) };
  }
  // The packager's suggested names, when the confirmation asked for them.
  for (const [list, name] of r.error ? [] : extra) {
    try { r = await call("SetSpawn", key, { op: "add", list, name, stamp: r.detail.spawn.stamp, revision: r.detail.revision || "" }); } catch { break; }
    if (r.detail && sel === key) detail = r.detail;
    if (r.error) { toast(t("没有修改: {0}", r.error), true); break; }
  }
  if (!r.error && detail.app) edited.add(key);
  // The list's level tags and warnings: a change of the global settings
  // can change every row.
  try { apps = await call("List"); } catch { /* keep the old list */ }
  renderList();
  renderDetail();
}

async function setPortal(id, value) {
  if (!detail || busy) return;
  busy = true;
  try {
    const r = await call("SetPortal", detail.key, id, value);
    if (r.panel) detail.portals = r.panel;
    if (r.error) toast(r.error, true);
  } finally {
    busy = false;
  }
  renderDetail();
}

async function route(form) {
  const f = new FormData(form);
  routeQ = { command: f.get("command") || "", cwd: f.get("cwd") || "", sandbox_has: f.get("sandbox_has") || "", host_has: f.get("host_has") || "", level: f.get("level") || "" };
  if (!routeQ.command.trim()) { routeRes = null; renderDetail(); return; }
  try {
    routeRes = await call("Route", detail.key, routeQ);
  } catch (e) {
    routeRes = { error: String(e.message || e) };
  }
  renderDetail();
}

async function refocus() {
  if (busy) return;
  const key = sel && sel !== INTRO ? sel : "";
  let r;
  try { r = await call("Focus", key); } catch { return; }
  apps = r.list || [];
  if (r.detail) {
    detail = r.detail;
    renderDetail();
    toast(t("文件在外部被修改, 已重新读取"));
  }
  if (detail && currentTab() === "disk") loadDisk(true);
  if (key && key !== "global" && !apps.some((a) => a.key === key)) {
    toast(t("这个应用已被卸载"));
    sel = null;
    detail = null;
    $("#main").innerHTML = "";
  }
  renderList();
}

async function openMenu() {
  const m = $("#menu");
  const b = $("#menu-btn").getBoundingClientRect();
  try { mgmt = await call("Management"); } catch { /* keep */ }
  let prof = "";
  if (mgmt && mgmt.in_sandbox) {
    prof = mgmt.requested ? `<button data-menu="mgmt-off">${esc(t("关闭管理档"))}</button>` : `<button data-menu="mgmt-on">${esc(t("开启管理档"))}</button>`;
    if (mgmt.restart) prof += `<div class="note" style="padding:4px 10px">${esc(t("管理档的改动在重启 Parkland 后生效"))}</div>`;
    else if (mgmt.active) prof += `<div class="note" style="padding:4px 10px">${esc(t("管理档已开启: 本应用能在宿主上执行命令"))}</div>`;
  }
  m.innerHTML = `<button data-menu="intro">${esc(t("说明"))}</button><button data-menu="global">${esc(t("全局"))}</button>
    <button data-menu="rescan">${esc(t("重新读取"))}</button><hr>${prof}<div class="note" style="padding:4px 10px">${esc(t("版本 {0} · flatpak {1}", env.version, env.flatpak_version || "?"))}</div>`;
  m.style.left = b.left + "px";
  m.style.top = b.bottom + 4 + "px";
  m.hidden = false;
}

// ---------- events ----------

document.addEventListener("click", async (ev) => {
  const el = ev.target.closest("[data-key],[data-act],[data-open],[data-portal],[data-revert],[data-revoke],[data-spawnlevel],[data-spawnop],[data-menu],[data-fold],[data-nav],[data-only],[data-tab],[data-fopen],[data-fclear],[data-unf],[data-help],[data-measure],[data-opendir],[data-url],[data-copy],[data-diskapp],[data-mgmt],[data-spawnsuggest],[data-diskdel],[data-rtdel],[data-ans],#global-btn,#menu-btn");
  if (!$("#menu").hidden && !(el && el.id === "menu-btn")) $("#menu").hidden = true;
  if (filterOpen && !ev.target.closest("#filters")) { filterOpen = false; renderFilters(); renderList(); }
  if (!el) return;
  const d = el.dataset;
  if (d.ans !== undefined) {
    if (!uninst) return; // other dialogs set their own handlers
    if (d.ans === "uninstall") return runUninstall();
    const next = uninst.next;
    uninst = null;
    $("#dlg").close();
    if (d.ans === "done" && next) return select(next);
    return;
  }
  if (d.tab) {
    if (detail && detail.global) gtab = d.tab; else tab = d.tab;
    renderDetail();
    if (d.tab === "disk") loadDisk(true);
    return;
  }
  if (d.fopen !== undefined) { filterOpen = !filterOpen; renderFilters(); renderList(); return; }
  if (d.fclear !== undefined) { filter.remote.clear(); filter.runtime.clear(); filter.status.clear(); renderFilters(); renderList(); return; }
  if (d.unf) { filter[d.unf].delete(d.fv); renderFilters(); renderList(); return; }
  if (d.help) { openHelp.has(d.help) ? openHelp.delete(d.help) : openHelp.add(d.help); renderDetail(); return; }
  if (d.measure) {
    try { disk = await call("DiskMeasure", detail.key, d.measure); } catch (e) { toast(String(e.message || e), true); }
    return loadDisk(false);
  }
  if (d.opendir) return call("OpenDir", d.opendir).catch((e) => toast(t("打不开: {0}", String(e.message || e)), true));
  if (d.url) return call("Open", d.url).catch((e) => toast(String(e.message || e), true));
  if (d.copy) {
    try { await Clipboard.SetText(d.copy); toast(t("已复制")); } catch (e) { toast(String(e.message || e), true); }
    return;
  }
  if (d.diskapp) { tab = "disk"; return select(d.diskapp); }
  if (d.mgmt) return setMgmt(d.mgmt === "on");
  if (d.diskdel) return deleteData(d.diskdel, d.cache === "1", d.size);
  if (d.rtdel) return removeRuntimes(d.rtdel);
  if (d.spawnsuggest !== undefined && detail && detail.spawn && detail.spawn.suggested) return spawnSet({ op: "level", level: detail.spawn.suggested.level });
  if (el.id === "global-btn") return select("global");
  if (el.id === "menu-btn") return openMenu();
  if (d.menu === "intro") return select(INTRO);
  if (d.menu === "global") return select("global");
  if (d.menu === "mgmt-off") return setMgmt(false);
  if (d.menu === "mgmt-on") {
    if (await ask(t("开启管理档?"), `<p>${esc(t("管理档给 Parkland 加上 --talk-name=org.freedesktop.Flatpak, 写在它自己的 override 里。开启后本应用能在宿主上执行命令。"))}</p><p>${esc(t("用于卸载应用、删除数据和残留、卸载未使用的 runtime; 重启 Parkland 后生效, 随时可以在这个菜单里关掉。"))}</p>`, t("开启管理档"))) return setMgmt(true);
    return;
  }
  if (d.menu === "rescan") { await refocus(); if (sel && sel !== INTRO) select(sel); return; }
  if (d.key) return select(d.key);
  if (d.fold) { folded.has(d.fold) ? folded.delete(d.fold) : folded.add(d.fold); renderDetail(); return; }
  if (d.only !== undefined) { onlyChanged = !onlyChanged; renderDetail(); return; }
  if (d.nav) {
    if (folded.delete(d.nav)) renderDetail();
    const s = document.getElementById("sec-" + d.nav);
    if (s) s.scrollIntoView({ behavior: "smooth", block: "start" });
    return;
  }
  if (d.open) return call("Open", DOCS[d.open][getLang() === "en" ? "en" : "zh"]).catch((e) => toast(String(e.message || e), true));
  if (d.act === "reset") return reset();
  if (d.act === "uninstall") return openUninstall();
  if (d.act === "disk-refresh") {
    try { await call("DiskRefresh", detail.key); } catch (e) { toast(String(e.message || e), true); }
    return loadDisk(false);
  }
  if (d.act === "appstream" && detail && detail.app) return call("Open", "appstream:" + detail.app.id).catch((e) => toast(String(e.message || e), true));
  if (d.act === "intro-done") { await call("IntroSeen"); env.intro_seen = true; const first = shown()[0]; return first ? select(first.key) : select("global"); }
  if (d.portal !== undefined && el.tagName === "BUTTON") return setPortal(d.portal, d.value);
  if (d.revert) return apply({ op: "revert", entry: d.revert, name: d.name });
  if (d.revoke) return apply({ op: "revoke", entry: d.revoke, name: d.name });
  if (d.spawnlevel) return spawnSet({ op: "level", level: d.spawnlevel });
  if (d.spawnop && el.tagName === "BUTTON") return spawnSet({ op: d.spawnop, list: d.list || "", name: d.name || "" });
});

document.addEventListener("keydown", (ev) => {
  if ((ev.key === "Enter" || ev.key === " ") && ev.target.matches(".row")) { ev.preventDefault(); select(ev.target.id === "global-btn" ? "global" : ev.target.dataset.key); }
  if ((ev.key === "Enter" || ev.key === " ") && ev.target.matches("[data-diskapp]")) { ev.preventDefault(); tab = "disk"; select(ev.target.dataset.diskapp); }
  if (ev.key === "Escape") { $("#menu").hidden = true; if (filterOpen) { filterOpen = false; renderFilters(); renderList(); } }
});

document.addEventListener("change", (ev) => {
  const el = ev.target;
  if (el.dataset.fk) {
    const set = filter[el.dataset.fk];
    el.checked ? set.add(el.dataset.fv) : set.delete(el.dataset.fv);
    renderFilters(); renderList();
    return;
  }
  if (el.dataset.deldata !== undefined && uninst) { uninst.deleteData = el.checked; renderUninstall(); return; }
  if (el.dataset.option) return setOption(el.dataset.option, el.checked);
  if (el.dataset.toggle) return apply({ op: "toggle", entry: el.dataset.toggle, on: el.checked });
  if (el.dataset.set) return apply({ op: "set", entry: el.dataset.set, name: el.dataset.name, value: el.value });
});

document.addEventListener("submit", (ev) => {
  ev.preventDefault();
  const f = ev.target;
  if (f.dataset.route !== undefined) return route(f);
  const input = f.querySelector("input");
  const v = input.value;
  if (!v.trim()) return;
  if (f.dataset.spawnadd && detail && detail.spawn) {
    return spawnSet({ op: "add", list: f.dataset.spawnadd, name: v.trim() });
  }
  if (f.dataset.add) {
    const entry = f.dataset.add;
    let value = v, policy = "";
    const mode = f.querySelector("[data-mode]");
    if (mode) value = mode.value === "none" ? "!" + v.trim() : mode.value === "rw" ? v.trim() : v.trim() + ":" + mode.value;
    const pol = f.querySelector("[data-policy]");
    if (pol) policy = pol.value === "set" ? "" : pol.value;
    apply({ op: "add", entry, value, policy });
  }
});

// ---------- title bar ----------
// GTK's title bar is hidden (titlebar.go): the brand row and the bar over
// the content drag the window (--wails-draggable), a double click on them
// maximises it, as on a GNOME header bar (Wails does that only on macOS),
// and the bar has the close button. The bar gets a line once the page
// scrolls under it, and the page's name once its heading has scrolled away.
const draggable = (el) => getComputedStyle(el).getPropertyValue("--wails-draggable").trim() === "drag";
function topBar() {
  const main = $("#main"), top = $("#top"), h1 = main.querySelector("h1");
  top.classList.toggle("scrolled", main.scrollTop > 0);
  const gone = !!h1 && h1.getBoundingClientRect().bottom <= main.getBoundingClientRect().top;
  if (gone) $("#top-title").textContent = h1.textContent;
  top.classList.toggle("titled", gone);
}
$("#main").addEventListener("scroll", topBar, { passive: true });
new MutationObserver(topBar).observe($("#main"), { childList: true });
for (const bar of [$(".brand"), $("#top")]) {
  bar.addEventListener("dblclick", (ev) => { if (draggable(ev.target)) Window.ToggleMaximise(); });
}
$("#winclose").addEventListener("click", () => Window.Close());

$("#q").addEventListener("input", (ev) => { filter.q = ev.target.value; renderList(); });
window.addEventListener("focus", refocus);
Events.On("select", (ev) => { const key = ev.data; if (key) select(key); });

// ---------- start ----------

async function start() {
  env = await call("Env");
  setLang(env.lang);
  document.title = t("Parkland");
  $("#title").textContent = t("Parkland");
  $("#menu-btn").textContent = "⋯";
  $("#menu-btn").title = t("菜单");
  $("#winclose").title = t("关闭");
  $("#winclose").setAttribute("aria-label", t("关闭"));
  $("#q").placeholder = t("搜索应用");
  $("#global-btn").innerHTML = `<svg class="ico" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10"/><line x1="2" y1="12" x2="22" y2="12"/><path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/></svg><span>${esc(t("全局"))}</span>`;
  renderFilters();
  apps = await call("List");
  renderList();
  if (env.start) return select(env.start);
  if (!env.intro_seen) return select(INTRO);
  const first = shown()[0];
  select(first ? first.key : "global");
}

start().catch((e) => { $("#main").innerHTML = `<div class="page"><div class="banner err">${esc(String(e.message || e))}</div></div>`; });
