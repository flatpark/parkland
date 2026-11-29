// FlatPark Manager's page. All data and every change go through the Go
// service (internal/gui.Service → internal/core); this file only lays it
// out. Text is written in Chinese and translated by t() (i18n.js).
import { Call, Events } from "/wails/runtime.js";
import { t, setLang, getLang, reason } from "./i18n.js";

const S = "github.com/flatpark/manager/internal/gui.Service.";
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
let filter = { q: "", flatpark: false, changed: false };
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

function shown() {
  const q = filter.q.trim().toLowerCase();
  return apps.filter((a) =>
    (!filter.flatpark || a.flatpark) &&
    (!filter.changed || a.has_override) &&
    (!q || a.name.toLowerCase().includes(q) || a.id.toLowerCase().includes(q) || (a.origin || "").toLowerCase().includes(q)));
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

function renderFilters() {
  $("#filters").innerHTML = `<button class="chip" data-f="flatpark" aria-pressed="${filter.flatpark}">FlatPark</button>
    <button class="chip" data-f="changed" aria-pressed="${filter.changed}">${esc(t("改过权限"))}</button><span class="count"></span>`;
}

// ---------- pages ----------

async function select(key) {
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
}

function renderDetail() {
  const d = detail;
  if (!d) return;
  const main = $("#main");
  const scroll = main.scrollTop;
  main.innerHTML = d.global ? globalPage(d) : appPage(d);
  main.scrollTop = scroll;
  loadIcons();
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

function appPage(d) {
  const a = d.app;
  let h = `<div class="page"><div class="head">${iconHTML(a.key)}
    <div class="grow"><h1>${esc(a.name)}</h1>
    <div class="meta"><code>${esc(a.id)}</code>${a.flatpark ? `<span class="badge fp">FlatPark</span>` : ""}
      <span>${esc(t("来源"))} ${esc(a.origin || t("本地"))}</span><span>${esc(a.installation)}</span><span>${esc(a.branch)}</span>
      ${d.has_override ? `<span class="badge mod">${esc(t("已改"))}</span>` : ""}</div></div>
    <div class="actions">
      <button class="btn" data-act="appstream">${esc(t("在软件中心查看"))}</button>
      <button class="btn" data-act="reset" ${d.has_override ? "" : "disabled"} title="${esc(t("删除这个应用的用户 override"))}">${esc(t("恢复默认"))}</button>
    </div></div>`;
  if (a.running) h += `<div class="banner"><b>${esc(t("需要重启 {0} 才生效", a.name))}</b><div class="note">${esc(t("应用正在运行, 权限在它启动时就定了。"))}</div></div>`;
  else if (!d.running_known && edited.has(d.key)) h += `<div class="banner info">${esc(t("改动在 {0} 下次启动时生效; 如果它正在运行, 需要重启它。", a.name))} <span class="note">${esc(t("(在沙箱里看不到其他应用是否在运行)"))}</span></div>`;
  for (const e of d.errors || []) h += `<div class="banner err">${esc(t("flatpak 读不了这个文件, 应用会无法启动:"))} <code>${esc(e)}</code></div>`;
  if (d.system_override) h += `<div class="banner info">${esc(t("这个应用还有系统级 override (管理员设置, 这里只读); 用户级的设置排在它后面, 会盖过它。"))}</div>`;
  const sections = [];
  if (d.spawn) sections.push(["spawn", "flatpark-spawn", d.spawn.mismatch ? "⚠" : 0]);
  sections.push(...permSections(d, false), ["portals", t("门户"), 0], ["effective", t("生效权限"), 0]);
  h += secnav(sections, false) + legend(false);
  if (d.spawn && !onlyChanged) h += spawnCard(d.spawn, a);
  h += groupsHTML(d.groups, false);
  if (!onlyChanged) h += portalsCard(d.portals);
  h += effectiveCard(d);
  return h + `</div>`;
}

function globalPage(d) {
  let h = `<div class="page"><div class="head"><div class="grow"><h1>${esc(t("全局"))}</h1>
    <div class="meta">${esc(t("用户级的全局 override, 作用于所有应用; 单个应用的设置排在它后面。"))} <code>${esc(d.override_path)}</code></div></div>
    <div class="actions"><button class="btn" data-act="reset" ${d.has_override ? "" : "disabled"}>${esc(t("恢复默认"))}</button></div></div>`;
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
    h += `<div class="banner">${esc(p.newer ? t("config.yaml 里有本版本不认识的键, 可能是更新的 flatpark-spawn 写的; 请更新 FlatPark 管家。")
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
    ${l.id === current ? `<span class="badge fp">${esc(t("当前"))}</span>` : ""}</div>`).join("")}</div>`;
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
  h += spawnMessage() + spawnProblems(p) + `</div>`;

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

// ---------- intro ----------

function renderIntro() {
  const zh = getLang() !== "en";
  $("#main").innerHTML = `<div class="page intro"><h1>${esc(t("欢迎使用 FlatPark 管家"))}</h1>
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
  if (detail.app && e.op === "level") {
    let p;
    try { p = await call("PreviewSpawn", key, e); } catch (err) { toast(String(err.message || err), true); return; }
    if (p.grants && !await ask(t("让 {0} 离开沙箱?", name),
      `<p>${esc(t("这一步才是离开沙箱: 应用有了 talk-name 之后, 它 (包括它的插件) 能以你的身份在宿主上执行任意命令, 级别只决定它正常操作时有多少落到宿主上。"))}</p>
       <p>${esc(t("FlatPark 管家会把级别设为 {0}, 并在 {1} 的 override 里加上 --talk-name=org.freedesktop.Flatpak; 以后调回 off 会收回它。", e.level, name))}</p>`,
      t("离开沙箱, 设为 {0}", e.level))) return;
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
  if (key && key !== "global" && !apps.some((a) => a.key === key)) {
    toast(t("这个应用已被卸载"));
    sel = null;
    detail = null;
    $("#main").innerHTML = "";
  }
  renderList();
}

function openMenu() {
  const m = $("#menu");
  const b = $("#menu-btn").getBoundingClientRect();
  m.innerHTML = `<button data-menu="intro">${esc(t("说明"))}</button><button data-menu="global">${esc(t("全局"))}</button>
    <button data-menu="rescan">${esc(t("重新读取"))}</button><div class="note" style="padding:4px 10px">${esc(t("版本 {0} · flatpak {1}", env.version, env.flatpak_version || "?"))}</div>`;
  m.style.left = b.left + "px";
  m.style.top = b.bottom + 4 + "px";
  m.hidden = false;
}

// ---------- events ----------

document.addEventListener("click", async (ev) => {
  const el = ev.target.closest("[data-key],[data-act],[data-open],[data-f],[data-portal],[data-revert],[data-revoke],[data-spawnlevel],[data-spawnop],[data-menu],[data-fold],[data-nav],[data-only],#global-btn,#menu-btn");
  if (!$("#menu").hidden && !(el && el.id === "menu-btn")) $("#menu").hidden = true;
  if (!el) return;
  const d = el.dataset;
  if (el.id === "global-btn") return select("global");
  if (el.id === "menu-btn") return openMenu();
  if (d.menu === "intro") return select(INTRO);
  if (d.menu === "global") return select("global");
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
  if (d.f) { filter[d.f] = !filter[d.f]; renderFilters(); renderList(); return; }
  if (d.open) return call("Open", DOCS[d.open][getLang() === "en" ? "en" : "zh"]).catch((e) => toast(String(e.message || e), true));
  if (d.act === "reset") return reset();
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
  if (ev.key === "Escape") $("#menu").hidden = true;
});

document.addEventListener("change", (ev) => {
  const el = ev.target;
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

$("#q").addEventListener("input", (ev) => { filter.q = ev.target.value; renderList(); });
window.addEventListener("focus", refocus);
Events.On("select", (ev) => { const key = ev.data; if (key) select(key); });

// ---------- start ----------

async function start() {
  env = await call("Env");
  setLang(env.lang);
  document.title = t("FlatPark 管家");
  $("#title").textContent = t("FlatPark 管家");
  $("#menu-btn").textContent = "⋯";
  $("#menu-btn").title = t("菜单");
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
