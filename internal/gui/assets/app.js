// FlatPark Manager's page. All data and every change go through the Go
// service (internal/gui.Service → internal/core); this file only lays it
// out. Text is written in Chinese and translated by t() (i18n.js).
import { Call, Events, Clipboard } from "/wails/runtime.js";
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
const icons = new Map(); // key → data URL ("" none), loaded lazily
let busy = false;
const edited = new Set(); // pages changed in this session
// The spawn panel's local state: the level picked for the command preview
// and the last command shown.
let spawnPick = null, spawnCmd = "", routeQ = { command: "", cwd: "", sandbox_has: "", host_has: "", level: "" }, routeRes = null;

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
function provBadges(p, global) {
  if (!p) return "";
  let h = "";
  const o = ORIGIN[p.origin] ? ORIGIN[p.origin]() : p.origin;
  if (o) {
    const cls = p.origin === "user-revoked" ? "revoked" : p.origin.startsWith("user") ? "user" : "";
    let title = "";
    if (p.source === "user-global" && !global) title = t("来自全局 override");
    if (p.source === "system-app") title = t("来自系统级 override");
    if (p.source === "system-global") title = t("来自系统级全局 override");
    h += `<span class="badge ${cls}" title="${esc(title)}">${esc(o)}${p.source === "user-global" && !global ? " · " + esc(t("全局")) : ""}</span>`;
  }
  if (p.differs && !global) h += `<span class="badge differs" title="${esc(t("manifest 里是: {0}", p.manifest || t("没有")))}">${esc(t("和 manifest 不同"))}</span>`;
  if (p.conditional) h += `<span class="badge warn">${esc(t("条件"))}</span>`;
  return h;
}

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

function renderList() {
  const rows = shown();
  const dupe = (id) => apps.filter((a) => a.id === id).length > 1;
  $("#list").innerHTML = rows.length ? rows.map((a) => {
    const badges = [];
    if (a.flatpark) badges.push(`<span class="badge fp">FlatPark</span>`);
    if (a.has_override) badges.push(`<span class="badge mod" title="${esc(t("有用户 override"))}">${esc(t("已改"))}</span>`);
    if (a.spawn) badges.push(`<span class="badge spawn" title="flatpark-spawn">${esc(a.spawn_active ? a.spawn_level : "off")}</span>`);
    if (a.warnings && a.warnings.length) badges.push(`<span class="badge warn" title="${esc(a.warnings.map((w) => t(WARN[w] || w)).join("\n"))}">⚠</span>`);
    const sub = [a.id, a.origin || t("本地")];
    if (dupe(a.id)) sub.push(a.installation);
    return `<div class="row${sel === a.key ? " sel" : ""}" data-key="${esc(a.key)}" role="button" tabindex="0">
      ${iconHTML(a.key)}
      <div class="txt"><div class="name"><span>${esc(a.name)}</span>${a.running ? `<span class="dot" title="${esc(t("正在运行"))}"></span>` : ""}</div>
      <div class="sub">${esc(sub.join(" · "))}</div>
      <div class="name">${badges.join("")}</div></div></div>`;
  }).join("") : `<div class="empty">${esc(apps.length ? t("没有符合条件的应用") : t("没有找到已安装的应用"))}</div>`;
  $("#global-btn").className = "global-entry" + (sel === "global" ? " sel" : "");
  loadIcons();
}

function renderFilters() {
  $("#filters").innerHTML = `<button class="chip" data-f="flatpark" aria-pressed="${filter.flatpark}">FlatPark</button>
    <button class="chip" data-f="changed" aria-pressed="${filter.changed}">${esc(t("改过权限"))}</button>`;
}

// ---------- pages ----------

async function select(key) {
  sel = key;
  spawnPick = null; spawnCmd = ""; routeRes = null;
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

function appPage(d) {
  const a = d.app;
  let h = `<div class="page"><div class="head">${iconHTML(a.key)}
    <div class="grow"><h1>${esc(a.name)}</h1>
    <div class="meta"><code>${esc(a.id)}</code> · ${esc(t("来源"))} ${esc(a.origin || t("本地"))}${a.flatpark ? " (FlatPark)" : ""} · ${esc(a.installation)} · ${esc(a.branch)}</div></div>
    <div class="actions">
      <button class="btn" data-act="appstream">${esc(t("在软件中心查看"))}</button>
      <button class="btn" data-act="reset" ${d.has_override ? "" : "disabled"} title="${esc(t("删除这个应用的用户 override"))}">${esc(t("恢复默认"))}</button>
    </div></div>`;
  if (a.running) h += `<div class="banner"><b>${esc(t("需要重启 {0} 才生效", a.name))}</b> · ${esc(t("应用正在运行, 权限在它启动时就定了。"))}</div>`;
  else if (!d.running_known && edited.has(d.key)) h += `<div class="banner info">${esc(t("改动在 {0} 下次启动时生效; 如果它正在运行, 需要重启它。", a.name))} <span class="note">${esc(t("(在沙箱里看不到其他应用是否在运行)"))}</span></div>`;
  for (const e of d.errors || []) h += `<div class="banner err">${esc(t("flatpak 读不了这个文件, 应用会无法启动:"))} <code>${esc(e)}</code></div>`;
  if (d.system_override) h += `<div class="banner info">${esc(t("这个应用还有系统级 override (管理员设置, 这里只读); 用户级的设置排在它后面, 会盖过它。"))}</div>`;
  if (d.spawn) h += spawnCard(d.spawn, a);
  h += groupsHTML(d.groups, false);
  h += portalsCard(d.portals);
  h += effectiveCard(d);
  return h + `</div>`;
}

function globalPage(d) {
  let h = `<div class="page"><div class="head"><div class="grow"><h1>${esc(t("全局"))}</h1>
    <div class="meta">${esc(t("用户级的全局 override, 作用于所有应用; 单个应用的设置排在它后面。"))} <code>${esc(d.override_path)}</code></div></div>
    <div class="actions"><button class="btn" data-act="reset" ${d.has_override ? "" : "disabled"}>${esc(t("恢复默认"))}</button></div></div>`;
  for (const e of d.errors || []) h += `<div class="banner err"><code>${esc(e)}</code></div>`;
  h += groupsHTML(d.groups, true);
  if (d.spawn) h += spawnGlobalCard(d.spawn);
  const s = d.system;
  h += `<section class="card"><h2><span class="grow">${esc(t("系统级全局 override (只读)"))}</span></h2>
    <div class="pad note">${esc(t("由管理员设置, 只作用于系统级安装的应用。"))} <code>${esc(s.path)}</code></div>`;
  if (s.error) h += `<div class="pad note err">${esc(s.error)}</div>`;
  if (!s.exists) h += `<div class="pad note">${esc(t("没有这个文件。"))}</div>`;
  else h += `<pre class="effective">${esc(s.effective || t("文件是空的。"))}</pre>`;
  h += `</section>`;
  h += effectiveCard(d);
  return h + `</div>`;
}

function groupsHTML(groups, global) {
  return groups.map((g) => `<section class="card"><h2>${esc(t(GROUPS[g.id] || g.id))}</h2>
    ${g.rows.map((r) => (r.type === "toggle" ? toggleRow(r, global) : listRow(r, global))).join("")}</section>`).join("");
}

function toggleRow(r, global) {
  const ro = !!r.read_only;
  let extra = "";
  if (r.on && r.entry.startsWith("filesystem:") && r.value && r.value !== "rw" && r.entry !== "filesystem:host-reset") extra = `<span class="badge">${esc(r.value)}</span>`;
  const note = r.read_only ? readOnlyNote(r.read_only, r) : "";
  return `<div class="item${r.supported ? "" : " off"}">
    <div class="txt"><div class="label">${esc(L(r.label))}${extra}${provBadges(r.prov, global)}${r.extra ? `<span class="badge" title="${esc(t("Flatseal 没有这一项"))}">+</span>` : ""}</div>
    <div class="desc">${esc(L(r.description))}</div>
    <div class="flag"><code>${esc(r.flag)}</code>${r.supported ? "" : " · " + esc(t("需要 flatpak {0}", r.min_version))}</div>
    ${note ? `<div class="note warn">${esc(note)}</div>` : ""}</div>
    <label class="switch"><input type="checkbox" data-toggle="${esc(r.entry)}" ${r.on ? "checked" : ""} ${ro || busy ? "disabled" : ""}><span></span></label></div>`;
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
    return `<div class="val${v.revoked ? " revoked" : ""}" title="${esc(note)}"><code>${esc(v.display)}</code>${provBadges(v.prov, global)}${ctl}</div>`;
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
  const note = r.read_only && r.read_only !== "global-system" ? readOnlyNote(r.read_only, r) : "";
  return `<div class="item${r.supported ? "" : " off"}"><div class="txt">
    <div class="label">${esc(L(r.label))}${r.extra ? `<span class="badge">+</span>` : ""}</div>
    <div class="desc">${esc(L(r.description))}</div>
    <div class="flag"><code>${esc(r.flag || "")}</code>${r.supported ? "" : " · " + esc(t("需要 flatpak {0}", r.min_version))}</div>
    ${note ? `<div class="note">${esc(note)}</div>` : ""}
    ${vals ? `<div class="values">${vals}</div>` : ""}${add}</div></div>`;
}

function portalsCard(p) {
  let h = `<section class="card"><h2><span class="grow">${esc(t("门户 (Portals)"))}</span><a data-open="store">${esc(t("说明"))}</a></h2>`;
  if (!p || p.error) {
    return h + `<div class="pad note err">${esc(t("读不了 permission store:"))} ${esc(p ? p.error : "")}</div></section>`;
  }
  for (const r of p.rows) {
    const v = r.state.value;
    const btn = (val, label) => `<button data-portal="${esc(r.id)}" data-value="${val}" aria-pressed="${v === val}" ${busy ? "disabled" : ""}>${esc(label)}</button>`;
    let state = "";
    if (v === "ask") state = t("当前存的是「询问」");
    if (r.state.accuracy && v === "yes" && r.state.accuracy !== "EXACT") state = t("允许的精度: {0}", r.state.accuracy);
    if (r.state.raw && !v) state = t("存的值无法识别 ({0}), 门户按未设置处理", r.state.raw.join(","));
    h += `<div class="item${r.obsolete ? " off" : ""}"><div class="txt"><div class="label">${esc(L(r.label))}</div>
      <div class="desc">${esc(L(r.description))}</div>
      <div class="note">${esc(L(r.unset))}</div>${state ? `<div class="note warn">${esc(state)}</div>` : ""}</div>
      <div class="seg">${btn("yes", t("允许"))}${btn("no", t("拒绝"))}${btn("", t("未设置"))}</div></div>`;
  }
  return h + `</section>`;
}

function effectiveCard(d) {
  return `<section class="card"><details><summary class="pad"><b>${esc(t("生效权限"))}</b> <span class="note">${esc(d.global ? t("全局 override 的内容") : t("和 flatpak info --show-permissions 的输出相同"))}</span></summary>
    <pre class="effective">${esc(d.effective || t("(没有)"))}</pre></details></section>`;
}

// ---------- flatpark-spawn ----------

const LOOKUP = { found: ["ok", "✓"], missing: ["no", "✗"], unknown: ["unk", "?"] };

function tags(list, kind, p) {
  if (!list || !list.length) return `<span class="note">${esc(t("(空)"))}</span>`;
  return `<div class="tags">${list.map((n) => {
    const lk = n.lookup ? LOOKUP[n.lookup] : null;
    const tip = n.removed ? t("从全局名单里去掉了 (-{0})", n.name) : n.inherited ? t("继承自全局") :
      n.lookup === "found" ? t("宿主上: {0}", n.path) : n.lookup === "missing" ? t("宿主上没找到") : n.lookup === "unknown" ? t("还没运行过, 不知道宿主上有没有") : "";
    const op = n.removed ? "" : n.inherited ? `${kind}+=-${n.name}` : `${kind}-=${n.name}`;
    return `<span class="tag${n.inherited ? " inh" : ""}${n.removed ? " rm" : ""}" title="${esc(tip)}">${lk ? `<span class="${lk[0]}">${lk[1]}</span>` : ""}${esc(n.name)}${p.app && op ? `<button data-spawncmd="${esc(op)}" title="${esc(t("生成命令"))}">×</button>` : ""}</span>`;
  }).join("")}</div>`;
}

function spawnCard(p, a) {
  const picked = spawnPick || p.level;
  let h = `<section class="card"><h2><span class="grow">flatpark-spawn</span><a data-open="spawn">${esc(t("说明"))}</a></h2>`;
  h += `<div class="pad">${esc(t("生效级别"))} <code><b>${esc(p.level)}</b></code> · ${esc(t("来源"))} <code>${esc(p.source)}</code>${p.source === "default" ? ` <span class="note">(${esc(t("没有单独配置, 用全局 default"))})</span>` : ""}
    <div class="note">${p.talk_name ? esc(t("应用有 talk-name (org.freedesktop.Flatpak): 能在宿主上执行命令。")) : esc(t("应用没有 talk-name: flatpark-spawn 什么都不做, 应用留在沙箱里。"))}</div>`;
  if (p.mismatch) {
    h += `<div class="note warn">⚠ ${esc(p.level === "off"
      ? t("级别是 off, 但应用仍有 talk-name, 仍然可以自己访问宿主。要真正关闭, 在下面「会话总线」里收回 org.freedesktop.Flatpak。")
      : t("给这个应用配置了级别 {0}, 但它没有 talk-name, 所以实际等于 off。要启用, 在「会话总线」里加上 org.freedesktop.Flatpak (talk)。", p.level))}</div>`;
  }
  for (const x of p.problems || []) h += `<div class="note err">${esc(x)}</div>`;
  if (p.newer) h += `<div class="note warn">${esc(t("config.yaml 里有本版本不认识的键, 可能是更新的 flatpark-spawn 写的; 请更新 FlatPark 管家。"))}</div>`;
  else if ((p.problems || []).length) h += `<div class="note warn">${esc(p.strict ? t("配置有错误, 宿主侧按 explicit 运行。") : t("配置有错误, 宿主侧按缺省设置运行。"))}</div>`;
  for (const x of p.warnings || []) h += `<div class="note warn">${esc(x)}</div>`;
  const st = p.status;
  h += `<div class="note">${st.exists ? esc(t("宿主侧上次运行: {0} (flatpark-spawn {1}, 级别 {2})", st.updated, st.version, st.level)) : esc(t("宿主侧还没有为这个应用运行过 (没有状态文件), 名单的查找结果未知。"))}${st.config_error ? " · " + esc(st.config_error) : ""}</div></div>`;

  h += `<div class="levels">${p.levels.map((l) => `<div class="level${l.id === p.level ? " cur" : ""}${l.id === picked && picked !== p.level ? " pick" : ""}" data-level="${l.id}">
    <div class="lname">${l.id}</div><div class="lines"><div>${esc(t("正常操作会到宿主的部分:"))} ${esc(L(l.host))}</div><div>${esc(t("应用里的恶意代码能做什么:"))} ${esc(L(l.malicious))}</div></div></div>`).join("")}</div>`;
  if (picked !== p.level) {
    const order = ["off", "explicit", "listed", "fallback", "full"];
    const up = p.level === "off" || !p.active;
    h += `<div class="pad">`;
    if (up && picked !== "off") h += `<div class="banner">${esc(t("这一步才是离开沙箱: 应用有了 talk-name 之后, 它 (包括它的插件) 能以你的身份在宿主上执行任意命令, 级别只决定它正常操作时有多少落到宿主上。"))}</div>`;
    if (order.indexOf(picked) < order.indexOf(p.level)) h += `<div class="note">${esc(t("收紧: 最长约 30 秒生效, 重启应用立即生效。"))}</div>`;
    if ((picked === "off") !== (p.level === "off")) h += `<div class="note">${esc(t("在 off 和其他级别之间切换要重启应用; flatpark-spawn set 会同时改 talk-name 权限。"))}</div>`;
    h += `</div>`;
  }
  const cmd = spawnCmd || (picked !== p.level ? `${p.command} level=${picked}` : "");
  h += `<div class="pad"><div class="note">${esc(t("本版本不直接写 config.yaml (要等 flatpark-spawn 提供保留注释的写入); 在宿主终端里运行等效命令:"))}</div></div>`;
  h += `<div class="cmd"><code>${esc(cmd || p.command + " level=" + p.level)}</code><button class="btn small" data-copy="${esc(cmd || p.command + " level=" + p.level)}">${esc(t("复制"))}</button></div>`;

  h += `<div class="pad"><b>forward</b> <span class="note">${esc(t("总是去宿主 (宿主没有时退回沙箱)"))}</span>
    ${p.forward_unused ? `<div class="note warn">${esc(t("级别 {0} 不使用这张名单。", p.level))}</div>` : ""}${tags(p.forward, "forward", p)}${addSpawn("forward")}
    <div style="height:8px"></div><b>local</b> <span class="note">${esc(t("总是留在沙箱, 优先于 forward"))}</span>${tags(p.local, "local", p)}${addSpawn("local")}
    <div style="height:8px"></div><b>shims</b> <span class="note">${esc(t("在沙箱里放一个同名入口, 任何进程调用都去宿主"))}</span>${tags(p.shims, "shims", p)}${addSpawn("shims")}
    <div class="note">${esc(t("✓ 宿主上找到 · ✗ 宿主上没找到 · ? 还没运行过 · 虚线: 继承自全局"))}</div></div>`;

  h += `<div class="pad"><b>${esc(t("命令会去哪"))}</b>
    <form class="route" data-route><input class="cmdline" name="command" placeholder="git status" value="${esc(routeQ.command)}" spellcheck="false">
    <select name="level"><option value="">${esc(t("按当前级别"))}</option>${p.levels.map((l) => `<option ${routeQ.level === l.id ? "selected" : ""}>${l.id}</option>`).join("")}</select>
    <input name="cwd" placeholder="${esc(t("工作目录 (默认主目录)"))}" value="${esc(routeQ.cwd)}" spellcheck="false">
    <span></span>
    <select name="sandbox_has">${[["", t("沙箱里有: 猜")], ["yes", t("沙箱里有")], ["no", t("沙箱里没有")]].map(([v, l]) => `<option value="${v}" ${routeQ.sandbox_has === v ? "selected" : ""}>${esc(l)}</option>`).join("")}</select>
    <select name="host_has">${[["", t("宿主上有: 猜")], ["yes", t("宿主上有")], ["no", t("宿主上没有")]].map(([v, l]) => `<option value="${v}" ${routeQ.host_has === v ? "selected" : ""}>${esc(l)}</option>`).join("")}</select>
    <button class="btn small" style="grid-column: span 2">${esc(t("预览"))}</button></form>`;
  if (routeRes) {
    const r = routeRes;
    h += `<div class="verdict">${r.error ? esc(r.error) : `→ <b class="${r.where}">${esc(r.where === "host" ? t("宿主") : t("沙箱"))}</b>${r.target ? ` <code>${esc(r.target)}</code>` : ""} · ${esc(reason(r.reason))}
      <div class="note">${esc(t("级别 {0}; 假定沙箱里{1}这个命令, 宿主上{2}。", r.level, r.sandbox_has ? t("有") : t("没有"), r.host_has ? t("有") : t("没有")))}${r.asked_host ? " " + esc(t("这一步会问宿主。")) : ""}</div>`}</div>`;
  }
  return h + `</div></section>`;
}

function addSpawn(kind) {
  return `<form class="add" data-spawnadd="${kind}"><input placeholder="${esc(t("名字"))}" spellcheck="false"><button class="btn small">${esc(t("生成命令"))}</button></form>`;
}

function spawnGlobalCard(p) {
  let h = `<section class="card"><h2><span class="grow">${esc(t("flatpark-spawn 全局设置 (只读)"))}</span><a data-open="spawn">${esc(t("说明"))}</a></h2>
    <div class="pad"><code>${esc(p.config_path)}</code> ${p.config_exists ? "" : `<span class="note">(${esc(t("没有这个文件, 用缺省设置"))})</span>`}`;
  for (const x of p.problems || []) h += `<div class="note err">${esc(x)}</div>`;
  if (p.newer) h += `<div class="note warn">${esc(t("config.yaml 里有本版本不认识的键, 可能是更新的 flatpark-spawn 写的; 请更新 FlatPark 管家。"))}</div>`;
  h += `<div>default: <code><b>${esc(p.default)}</b></code> <span class="note">${esc(t("有权限但没有单独配置的应用用这一级"))}</span></div>
    <div>use_login_shell_path: <code>${p.use_login_shell_path}</code></div>
    <div>include_path: ${(p.include_path || []).map((x) => `<code>${esc(x)}</code>`).join(" ") || `<span class="note">${esc(t("(空)"))}</span>`}</div>
    <div>exclude_path: ${(p.exclude_path || []).map((x) => `<code>${esc(x)}</code>`).join(" ") || `<span class="note">${esc(t("(空)"))}</span>`}</div>
    <div>shims:</div>${tags(p.shims, "shims", p)}<div>local:</div>${tags(p.local, "local", p)}
    <div>${esc(t("单独配置的应用:"))} ${(p.apps || []).map((x) => `<code>${esc(x)}</code>`).join(" ") || esc(t("(没有)"))}</div></div>
    <div class="cmd"><code>${esc(p.command)} level=${esc(p.default)}</code><button class="btn small" data-copy="${esc(p.command + " level=" + p.default)}">${esc(t("复制"))}</button></div></section>`;
  return h;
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
  const el = ev.target.closest("[data-key],[data-act],[data-open],[data-f],[data-portal],[data-revert],[data-revoke],[data-level],[data-copy],[data-spawncmd],[data-menu],#global-btn,#menu-btn");
  if (!$("#menu").hidden && !(el && el.id === "menu-btn")) $("#menu").hidden = true;
  if (!el) return;
  const d = el.dataset;
  if (el.id === "global-btn") return select("global");
  if (el.id === "menu-btn") return openMenu();
  if (d.menu === "intro") return select(INTRO);
  if (d.menu === "global") return select("global");
  if (d.menu === "rescan") { await refocus(); if (sel && sel !== INTRO) select(sel); return; }
  if (d.key) return select(d.key);
  if (d.f) { filter[d.f] = !filter[d.f]; renderFilters(); renderList(); return; }
  if (d.open) return call("Open", DOCS[d.open][getLang() === "en" ? "en" : "zh"]).catch((e) => toast(String(e.message || e), true));
  if (d.act === "reset") return reset();
  if (d.act === "appstream" && detail && detail.app) return call("Open", "appstream:" + detail.app.id).catch((e) => toast(String(e.message || e), true));
  if (d.act === "intro-done") { await call("IntroSeen"); env.intro_seen = true; const first = shown()[0]; return first ? select(first.key) : select("global"); }
  if (d.portal !== undefined && el.tagName === "BUTTON") return setPortal(d.portal, d.value);
  if (d.revert) return apply({ op: "revert", entry: d.revert, name: d.name });
  if (d.revoke) return apply({ op: "revoke", entry: d.revoke, name: d.name });
  if (d.level && detail && detail.spawn) { spawnPick = d.level; spawnCmd = ""; renderDetail(); return; }
  if (d.spawncmd && detail && detail.spawn) { spawnCmd = `${detail.spawn.command} ${d.spawncmd}`; renderDetail(); return; }
  if (d.copy !== undefined) {
    try { await Clipboard.SetText(d.copy); toast(t("已复制")); } catch (e) { toast(String(e.message || e), true); }
  }
});

document.addEventListener("keydown", (ev) => {
  if ((ev.key === "Enter" || ev.key === " ") && ev.target.matches(".row")) { ev.preventDefault(); select(ev.target.dataset.key); }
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
    spawnCmd = `${detail.spawn.command} ${f.dataset.spawnadd}+=${v.trim()}`;
    renderDetail();
    return;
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
  $("#global-btn").textContent = t("全局");
  renderFilters();
  apps = await call("List");
  renderList();
  if (env.start) return select(env.start);
  if (!env.intro_seen) return select(INTRO);
  const first = shown()[0];
  select(first ? first.key : "global");
}

start().catch((e) => { $("#main").innerHTML = `<div class="page"><div class="banner err">${esc(String(e.message || e))}</div></div>`; });
