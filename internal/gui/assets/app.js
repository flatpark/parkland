// Parkland's page. All data and every change go through the Go
// service (internal/gui.Service → internal/core); this file only lays it
// out. Text is written in Chinese and translated by t() (i18n.js).
import { Call, Events, Window } from "/wails/runtime.js";
import { t, setLang, getLang, reason } from "./i18n.js";

const S = "github.com/flatpark/parkland/internal/gui.Service.";
const call = (m, ...a) => Call.ByName(S + m, ...a);
const $ = (s) => document.querySelector(s);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
// L picks a {en, zh} text from the backend.
const L = (x) => (x ? (getLang() === "en" ? x.en : x.zh) || x.en || "" : "");

const INTRO = "\u0000intro";
// SETTINGS is Parkland's own settings page (the gear by the reload
// button); the service takes "settings" as a start page too.
const SETTINGS = "settings";
const RELOAD_ICON = `<svg viewBox="0 0 24 24" width="17" height="17" aria-hidden="true"><path d="M19.5 12a7.5 7.5 0 1 1-2.2-5.3M19.5 4.5v4.6h-4.6" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>`;
const GEAR_ICON = `<svg viewBox="0 0 24 24" width="17" height="17" aria-hidden="true"><path d="M18.66 9.84L20.99 10.03L20.99 13.97L18.66 14.16L18.24 15.18L19.75 16.96L16.96 19.75L15.18 18.24L14.16 18.66L13.97 20.99L10.03 20.99L9.84 18.66L8.82 18.24L7.04 19.75L4.25 16.96L5.76 15.18L5.34 14.16L3.01 13.97L3.01 10.03L5.34 9.84L5.76 8.82L4.25 7.04L7.04 4.25L8.82 5.76L9.84 5.34L10.03 3.01L13.97 3.01L14.16 5.34L15.18 5.76L16.96 4.25L19.75 7.04L18.24 8.82Z" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"/><circle cx="12" cy="12" r="3" fill="none" stroke="currentColor" stroke-width="1.6"/></svg>`;
const SITE = { zh: "https://flatpark.org/zh-Hans/", en: "https://flatpark.org/" };
const REPO = "https://github.com/flatpark/parkland";
// GLOBAL_TILE is the global settings' icon: sliders on a tile the size of
// an app icon.
const GLOBAL_TILE = (cls = "gtile") => `<span class="${cls}" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="M4 6h9M17 6h3M4 12h3M11 12h9M4 18h11M19 18h1"/><circle cx="15" cy="6" r="2"/><circle cx="9" cy="12" r="2"/><circle cx="17" cy="18" r="2"/></svg></span>`;
const DOCS = {
  override: { zh: "https://flatpark.org/zh-Hans/docs/users/override/", en: "https://flatpark.org/docs/users/override/" },
  store: { zh: "https://flatpark.org/zh-Hans/docs/users/permission-store/", en: "https://flatpark.org/docs/users/permission-store/" },
  trust: { zh: "https://flatpark.org/zh-Hans/docs/project/trust/", en: "https://flatpark.org/docs/project/trust/" },
  spawn: { zh: "https://github.com/flatpark/flatpark-spawn#levels", en: "https://github.com/flatpark/flatpark-spawn#levels" },
};

let env = {};
let apps = [];
let sel = null;      // row key, "global", SETTINGS or INTRO
// The page the intro was opened from (settings), which its button goes
// back to; null on the first start, when the button starts instead.
let introBack = null;
let detail = null;   // the shown page
// The list's search and filters (kept for the session, not saved):
// within a group any selected value matches, the groups must all match.
let filter = { q: "", conds: [], any: false };
let filterOpen = false;
// The permission index (PermissionIndex: every permission, the apps that
// have it or asked for it), read when a permission condition or the global
// page needs it and again after the list changed.
let permIdx = null, permStale = true, permLoading = null;
// The tab of an app page and of the global page; kept when another app is
// opened.
let tab = "perm", gtab = "perm";
// The Disk tabs' data (loaded when the tab is shown; asked again while a
// measurement runs) and the management mode.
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
const restarted = new Set(); // apps restarted from their page (their running banner is gone until the next edit)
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
  manifest: () => t("manifest"), system: () => t("系统"), "user-added": () => t("用户添加"),
  "user-revoked": () => t("用户收回"), "user-changed": () => t("用户配置"), none: () => "",
};
// provBadges marks where a value comes from (one coloured badge per
// origin, the layer it was set in as a tooltip and, for the global
// override, a suffix), whether it differs from the manifest, and a
// conditional grant.
function provBadges(p, global) {
  if (!p) return "";
  let h = "";
  // On an app page, a grant the global override takes away is the global
  // deny, not something the user did to this app.
  const gdeny = !global && p.source === "user-global" && p.origin === "user-revoked";
  const o = gdeny ? t("全局拒绝") : ORIGIN[p.origin] ? ORIGIN[p.origin]() : p.origin;
  if (gdeny) {
    h += `<span class="badge o-user-revoked" title="${esc(t("全局设置拒绝了此项; 可在页面顶部为此应用放开"))}">${esc(o)}</span>`;
  } else if (o) {
    let title = "";
    if (p.source === "user-global" && !global) title = t("来自全局 override");
    if (p.source === "system-app") title = t("来自系统级 override");
    if (p.source === "system-global") title = t("来自系统级全局 override");
    h += `<span class="badge o-${esc(p.origin)}" title="${esc(title)}">${esc(o)}${p.source === "user-global" && !global ? `<span class="src">· ${esc(t("全局"))}</span>` : ""}</span>`;
  }
  if (p.differs && !global) h += `<span class="badge differs" title="${esc(t("manifest 中为: {0}", p.manifest || t("没有")))}">${esc(t("与 manifest 不同"))}</span>`;
  if (p.conditional) h += `<span class="badge cond">${esc(t("条件"))}</span>`;
  return h;
}

// changed: a value the user's layers made different (on an app page: from
// the manifest; on the global page: anything set there).
const changed = (p, global) => !!p && (global ? String(p.origin || "").startsWith("user") : !!p.differs);
const rowChanged = (r, global) => changed(r.prov, global) || (r.values || []).some((v) => v.parked || changed(v.prov, global));

function readOnlyNote(code, row) {
  switch (code) {
    case "conditional":
      return t("条件权限 (if:), 仅供查看。上层仅有条件授权时, flatpak 会将下层的无条件授权降级为条件授权。");
    case "unsupported":
      return t("宿主 flatpak {0} 不支持此项, 需要 {1} 或更高版本。", env.flatpak_version || "?", row ? row.min_version : "");
    case "union":
      return row && row.entry.startsWith("usb")
        ? t("来自 manifest。flatpak 仅合并授权, 无法收回; 可在「屏蔽的 USB 设备」中屏蔽。")
        : t("来自 manifest。flatpak 仅合并授权, 无法收回。");
    case "no-editor":
      return t("此类权限暂无编辑器, 仅供查看; 可使用 flatpak override 修改。");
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
  changed: { label: "已配置权限", test: (a) => a.has_override || a.has_parked },
  // flatpark-spawn switched on (the app's override has the switch).
  spawn: { label: "已开启 spawn", test: (a) => a.spawn },
  patch: { label: "rpak 补丁", test: (a) => !!a.patch },
  options: { label: "含 FlatPark 建议权限", test: (a) => a.has_options },
  warn: { label: "存在警告", test: (a) => (a.warnings || []).length > 0 },
  gdeny: { label: "受全局拒绝影响", test: (a) => a.global_denied },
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
  return apps.filter((a) => condsMatch(a, filter.conds, filter.any) &&
    (!q || a.name.toLowerCase().includes(q) || a.id.toLowerCase().includes(q) ||
      (a.developer || "").toLowerCase().includes(q) || (a.origin || "").toLowerCase().includes(q)));
}

// ---------- the permission index ----------

// loadPermIdx reads the index when it is stale; the list and the filter
// are drawn again once it is in.
function loadPermIdx() {
  if (!permStale && permIdx) return Promise.resolve(permIdx);
  if (permLoading) return permLoading;
  permStale = false;
  permLoading = call("PermissionIndex").then((x) => {
    const terms = (x && x.terms) || [];
    permIdx = { terms, byId: new Map(terms.map((tm) => [tm.id, tm])) };
    return permIdx;
  }).catch((e) => { permStale = true; toast(String(e.message || e), true); return permIdx; })
    .finally(() => { permLoading = null; });
  return permLoading;
}
const hasPermConds = (conds = filter.conds) => conds.some((c) => c.field === "perm" && c.values.length);
// listChanged marks the index stale after the list was read again or an
// app's permissions changed; a permission condition or the global page's
// counts read it again.
function listChanged() {
  permStale = true;
  if (hasPermConds() || sel === "global" || adv) {
    loadPermIdx().then(() => {
      renderFilters();
      renderList();
      if (adv) renderAdv();
      if (sel === "global" && detail && detail.global) renderDetail();
    });
  }
}

const PWANT = { has: "拥有", denied: "被拒", changed: "改过" };
const PWANT_TIP = {
  has: "此刻能用到: 自己声明的、override 加的, 或经更大的权限覆盖 (如经 home 访问 ~/Downloads)",
  denied: "manifest 申请了, 但被全局设置、系统或它自己的 override 拒绝",
  changed: "此项与 manifest 不同 (被加上或被拒绝)",
};
// permHit is an app's hit for a permission when it is what want asks.
function permHit(a, id, want) {
  const tm = permIdx && permIdx.byId.get(id);
  const h = tm && tm.apps[a.key];
  if (!h) return null;
  if (want === "has" ? h.granted : want === "denied" ? !h.granted : h.changed) return h;
  return null;
}
// termLabel names a permission: a switch by its label, a list value by
// its group and the value.
function termLabel(tm) {
  if (!tm) return "";
  if (tm.label) return L(tm.label);
  return `${t(GROUPS[tm.group] || tm.group)}: ${tm.name}`;
}
const termName = (id) => termLabel(permIdx && permIdx.byId.get(id)) || id;
// rowHitText is a list row's mark for a permission: its short name and
// what the app has of it (where it comes from is in the tooltip).
function rowHitText(id, h) {
  const tm = permIdx && permIdx.byId.get(id);
  const parts = [tm && tm.name ? tm.name : termName(id)];
  if (!h.granted) parts.push(t("被拒"));
  else {
    if (["ro", "create", "own", "see"].includes(h.value)) parts.push(h.value);
    else if (h.value && h.value.startsWith("if:")) parts.push(t("条件"));
    if (h.via) parts.push(t("经 {0}", h.via));
  }
  return parts.join(" · ");
}
function hitTitle(id, h) {
  const name = termName(id);
  if (!h.granted) return t("{0}: manifest 申请了 ({1}), 被{2}拒绝", name, h.value, sourceName(h.source));
  if (h.via) return t("{0}: 经 {1} 获得 ({2}), 来自{3}", name, h.via, h.value, sourceName(h.source));
  return t("{0}: {1}, 来自{2}", name, h.value, sourceName(h.source));
}
function termCounts(tm) {
  let has = 0, denied = 0;
  for (const h of Object.values(tm.apps)) h.granted ? has++ : denied++;
  return { has, denied };
}
// termHay is what the search looks in: both labels, the flag spelling,
// the value and where it points.
function termHay(tm) {
  const ce = tm.label ? `${tm.label.en} ${tm.label.zh}` : "";
  return `${ce} ${tm.id} ${tm.name || ""} ${tm.path || ""} ${t(GROUPS[tm.group] || tm.group)}`.toLowerCase();
}
// termsFor is the permissions a search finds; the common ones when it is
// empty.
function termsFor(q) {
  const terms = permIdx ? permIdx.terms : [];
  const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return terms.filter((tm) => tm.common).sort((x, y) => x.common - y.common);
  return terms.filter((tm) => { const h = termHay(tm); return words.every((w) => h.includes(w)); })
    .map((tm) => [tm, termCounts(tm)])
    .sort((x, y) => (y[1].has + y[1].denied) - (x[1].has + x[1].denied) || termLabel(x[0]).localeCompare(termLabel(y[0])))
    .slice(0, 80).map(([tm]) => tm);
}

// ---------- conditions ----------

// The list's filter is one list of conditions, which the quick popover and
// the advanced dialog both edit. A condition is a field, its values (any
// of them matches), whether it is negated and, for permissions, what an
// app must have of them (has, denied, changed). Conditions all match
// unless filter.any. The popover edits the plain ones: one per field,
// not negated, all to match; the rest are "advanced" and shown there as
// a count.
const FIELDS = { remote: "Remote", runtime: "Runtime", status: "状态", perm: "权限" };
const fieldName = (f) => (f === "remote" || f === "runtime" ? FIELDS[f] : t(FIELDS[f]));
function condMatch(a, c) {
  if (!c.values.length) return true;
  let m;
  switch (c.field) {
    case "remote": m = c.values.includes(remoteOf(a)); break;
    case "runtime": m = c.values.includes(runtimeKey(a)); break;
    case "status": m = c.values.some((k) => STATUS[k] && STATUS[k].test(a)); break;
    case "perm":
      if (!permIdx) return true;
      m = c.values.some((id) => permHit(a, id, c.want));
      break;
    default: return true;
  }
  return c.not ? !m : m;
}
function condsMatch(a, conds, any) {
  const cs = conds.filter((c) => c.values.length);
  if (!cs.length) return true;
  return any ? cs.some((c) => condMatch(a, c)) : cs.every((c) => condMatch(a, c));
}
// valueLabel is one value of a condition in words.
function valueLabel(field, v) {
  if (field === "status") return STATUS[v] ? t(STATUS[v].label) : v;
  if (field === "perm") return termName(v);
  return v;
}
function condText(c) {
  let txt = c.values.map((v) => valueLabel(c.field, v)).join(getLang() === "en" ? ", " : "、");
  if (c.field === "perm") txt += ` · ${t(PWANT[c.want])}`;
  else txt = `${fieldName(c.field)}: ${txt}`;
  return c.not ? t("非 {0}", txt) : txt;
}
// plainCond is the popover's condition for a field (-1 none; null: the
// popover cannot edit the field, the conditions match on any).
function plainCond(field) {
  if (filter.any && filter.conds.some((c) => c.values.length)) return null;
  return filter.conds.findIndex((c) => c.field === field && !c.not);
}
function advancedCount() {
  const live = filter.conds.filter((c) => c.values.length);
  if (filter.any && live.length) return live.length;
  const plain = new Set(["remote", "runtime", "status"].map((f) => filter.conds[plainCond(f)]).filter(Boolean));
  return live.filter((c) => !plain.has(c)).length;
}
// setPlain ticks or unticks a value of the popover's condition for field.
function setPlain(field, v, on) {
  let i = plainCond(field);
  if (i === null) return;
  if (i < 0) {
    if (!on) return;
    filter.conds.push({ field, values: [], not: false, want: "has" });
    i = filter.conds.length - 1;
  }
  const c = filter.conds[i];
  c.values = on ? [...new Set([...c.values, v])] : c.values.filter((x) => x !== v);
  if (!c.values.length) filter.conds.splice(i, 1);
}
const liveConds = () => filter.conds.filter((c) => c.values.length).length;

// permStates are a list row's marks for the permission conditions (not
// the negated ones: an app matches those by not having it).
function permStates(a, conds = filter.conds) {
  const cs = conds.filter((c) => c.field === "perm" && !c.not && c.values.length);
  if (!cs.length || !permIdx) return "";
  const ids = cs.flatMap((c) => c.values.map((id) => [id, c.want]));
  return ids.map(([id, want]) => {
    const h = permHit(a, id, want);
    if (!h) return "";
    const label = rowHitText(id, h);
    return `<span class="st ${h.granted ? "pgrant" : "pdeny"}" title="${esc(hitTitle(id, h))}"><i></i><span>${esc(label)}</span></span>`;
  }).join("");
}

// setPermFilter shows the apps with one permission (the global page's
// counts lead here).
async function setPermFilter(id, want = "has") {
  await loadPermIdx();
  filter.conds = [{ field: "perm", values: [id], not: false, want }];
  filter.any = false;
  renderFilters();
  renderList();
}

// ---------- the advanced filter ----------

// The dialog edits a copy of the conditions on the left and shows the apps
// they match in the middle as they change; OK puts the copy in the list's
// filter. adv is {conds, any, edit (the condition open for editing),
// q (its permission search), and the batch column's state (see
// batchCol)}, null when the dialog is closed.
let adv = null;

// advMatches are the apps the middle column shows: after a batch, the
// ones it was made on (so an app that no longer matches does not vanish)
// until the conditions change.
function advMatches() {
  if (adv.frozen) return adv.frozen.map((k) => apps.find((a) => a.key === k)).filter(Boolean);
  return apps.filter((a) => condsMatch(a, adv.conds, adv.any));
}
const advChosen = () => advMatches().filter((a) => !adv.off.has(a.key));
// thaw goes back to live matching once the conditions change.
function thaw() { adv.frozen = null; adv.done.clear(); adv.preview = null; }
// choices are a field's values with how many apps have each.
function choices(field) {
  if (field === "remote") return counts(remoteOf, (r) => (isFlatParkRemote(r) ? 1 : 0)).map(([r, c]) => [r, r, c]);
  if (field === "runtime") return counts(runtimeKey).map(([r, c]) => [r, r, c]);
  return Object.entries(STATUS).map(([k, x]) => [k, t(x.label), apps.filter(x.test).length])
    .filter(([k, , c]) => (k !== "spawn" && k !== "patch") || c > 0);
}
function advTerms(c, i) {
  const list = termsFor(adv.q);
  if (!list.length) return `<div class="empty pad">${esc(t("没有匹配的权限"))}</div>`;
  return list.map((tm) => {
    const { has, denied } = termCounts(tm);
    return `<label class="pterm${has + denied ? "" : " none"}"><input type="checkbox" data-av="${i}" data-v="${esc(tm.id)}" ${c.values.includes(tm.id) ? "checked" : ""}>
      <span class="pl">${esc(termLabel(tm))}${tm.path ? ` <span class="note">${esc(tm.path)}</span>` : ""}</span>
      <span class="fc" title="${esc(t("拥有 {0} · 被拒 {1}", has, denied))}">${has}${denied ? ` <s>${denied}</s>` : ""}</span></label>`;
  }).join("");
}
function advCond(c, i) {
  const seg = (attr, cur, opts) => `<div class="seg">${opts.map(([v, label, tip]) =>
    `<button ${attr}="${i}" data-value="${v}" aria-pressed="${cur === v}" ${tip ? `title="${esc(tip)}"` : ""}>${esc(label)}</button>`).join("")}</div>`;
  const head = `<div class="ahead"><b>${esc(fieldName(c.field))}</b>
    ${seg("data-anot", c.not ? "1" : "0", [["0", t("是")], ["1", t("不是")]])}
    ${c.field === "perm" ? seg("data-awant", c.want, Object.keys(PWANT).map((w) => [w, t(PWANT[w]), t(PWANT_TIP[w])])) : ""}
    <span class="sp"></span><button class="linkbtn" data-adel="${i}" title="${esc(t("移除此条件"))}">×</button></div>`;
  if (adv.edit !== i) {
    const txt = c.values.length ? c.values.map((v) => valueLabel(c.field, v)).join(getLang() === "en" ? ", " : "、") : t("未选择");
    return `<div class="acond">${head}<button class="avals${c.values.length ? "" : " none"}" data-aedit="${i}" title="${esc(t("修改"))}">${esc(txt)}</button></div>`;
  }
  let body;
  if (c.field === "perm") {
    body = `<input class="psearch" type="search" data-aq="${i}" placeholder="${esc(t("搜索权限、路径、总线名、环境变量"))}" value="${esc(adv.q)}" autocomplete="off" spellcheck="false">
      <div class="note phead">${esc(adv.q.trim() ? t("搜索结果") : t("常用权限; 输入以搜索全部"))}<span>${esc(t("拥有"))} <s>${esc(t("被拒"))}</s></span></div>
      <div class="pterms">${advTerms(c, i)}</div>
      <div class="note">${esc(t("同一条件中多选时满足任一即可; 要同时具备, 请再添加一个权限条件。"))}</div>`;
  } else {
    body = `<div class="aopts">${choices(c.field).map(([v, label, n]) =>
      `<label class="fopt"><input type="checkbox" data-av="${i}" data-v="${esc(v)}" ${c.values.includes(v) ? "checked" : ""}><span>${esc(label)}</span><span class="fc">${n}</span></label>`).join("")}</div>`;
  }
  return `<div class="acond open">${head}${body}<div class="aclose"><button class="linkbtn" data-aedit="-1">${esc(t("完成"))}</button></div></div>`;
}
function advLeft() {
  const cs = adv.conds;
  const any = cs.length > 1 ? `<div class="aany seg"><button data-aany="0" aria-pressed="${!adv.any}">${esc(t("全部满足"))}</button><button data-aany="1" aria-pressed="${adv.any}">${esc(t("任一满足"))}</button></div>` : "";
  const list = cs.length ? cs.map(advCond).join("") : `<div class="note pad">${esc(t("还没有条件, 显示全部应用。"))}</div>`;
  const add = `<div class="aadd"><span class="note">${esc(t("添加条件"))}</span>${Object.keys(FIELDS).map((f) =>
    `<button class="chip" data-aadd="${f}">+ ${esc(fieldName(f))}</button>`).join("")}</div>`;
  return any + list + add;
}
function advMid() {
  const rows = advMatches();
  const pick = adv.batch;
  const list = rows.length ? rows.map((a) => {
    const marks = permStates(a, adv.conds) + (adv.done.has(a.key) ? `<span class="st mod"><i></i><span>${esc(t("已修改"))}</span></span>` : "");
    const inner = `${iconHTML(a.key, "aico")}<div class="txt"><div class="top"><span class="name">${esc(a.name)}</span>${originBadge(a)}</div>
      ${marks ? `<div class="sub"><span class="states">${marks}</span></div>` : ""}</div>`;
    return pick
      ? `<label class="arow"><input type="checkbox" data-apick="${esc(a.key)}" ${adv.off.has(a.key) ? "" : "checked"}>${inner}</label>`
      : `<div class="arow">${inner}</div>`;
  }).join("") : `<div class="empty pad">${esc(t("无匹配的应用"))}</div>`;
  const n = rows.filter((a) => !adv.off.has(a.key)).length;
  const head = pick
    ? `<label class="aall"><input type="checkbox" data-apickall ${n === rows.length && rows.length ? "checked" : ""}>${esc(t("已选 {0} / {1}", n, rows.length))}</label>`
    : esc(t("{0} 个应用", rows.length));
  const frozen = adv.frozen ? `<div class="afrozen note">${esc(t("显示刚修改的这批应用; 修改条件后重新筛选。"))} <button class="linkbtn" data-athaw>${esc(t("重新筛选"))}</button></div>` : "";
  return `<div class="amhead">${head}<span class="note">${esc(t("共 {0}", apps.length))}</span></div>${frozen}<div class="alist">${list}</div>`;
}

// ---------- the batch column ----------

// The batch column changes permissions in the chosen apps' own overrides:
// adv.changes [{term, op: deny|allow|reset}], adv.off the matching apps
// not chosen, adv.pick (adding a permission, with adv.pq its search),
// adv.preview what the service says it would do (made again whenever the
// apps or changes change), adv.done the apps the last batch changed.
const BOPS = { deny: "拒绝", allow: "允许", reset: "恢复默认" };
const BOP_TIP = {
  deny: "写入应用自己的 override, 收回此项",
  allow: "写入应用自己的 override, 授予此项",
  reset: "删除应用自己 override 中的此项, 回到 manifest 和其他层的设置",
};
const SKIP = {
  self: "Parkland 自己需要, 已跳过",
  conditional: "条件权限, 无法修改",
  union: "来自下层, flatpak 无法收回",
  unsupported: "此类权限无法批量授予",
  "override-error": "override 文件有错误",
  error: "无法修改",
};
// batchSeed starts the changes from the permission conditions.
function batchSeed() {
  const ids = adv.conds.filter((c) => c.field === "perm" && c.values.length).flatMap((c) => c.values);
  return [...new Set(ids)].map((term) => ({ term, op: "deny" }));
}
function batchTerms() {
  const have = new Set(adv.changes.map((c) => c.term));
  const list = termsFor(adv.pq).filter((tm) => !have.has(tm.id));
  if (!list.length) return `<div class="empty pad">${esc(t("没有匹配的权限"))}</div>`;
  return list.map((tm) => `<button class="pterm" data-bterm="${esc(tm.id)}"><span class="pl">${esc(termLabel(tm))}${tm.path ? ` <span class="note">${esc(tm.path)}</span>` : ""}</span><span class="fc">+</span></button>`).join("");
}
function batchPreviewHTML() {
  const pv = adv.preview;
  if (!pv) return "";
  if (pv.error) return `<div class="banner err">${esc(pv.error)}</div>`;
  const changed = pv.apps.filter((a) => a.changes.length);
  let h = `<div class="bsum"><b>${esc(pv.changed ? t("{0} 个应用会被修改", pv.changed) : t("没有应用需要修改"))}</b></div>`;
  if ((pv.global || []).length) {
    h += `<div class="banner info"><div class="note">${esc(t("选中的应用就是拥有 {0} 的全部应用。在全局设置中拒绝效果相同, 而且以后安装的应用也会被拒绝。", pv.global.map(termName).join(", ")))}</div>
      <div class="btnrow"><button class="btn small" data-bglobal>${esc(t("打开全局设置"))}</button></div></div>`;
  }
  h += changed.map((a) => {
    const lost = a.changes.filter((c) => c.lost).map(changeText), got = a.changes.filter((c) => !c.lost).map(changeText);
    const hints = hintText(a.hints);
    return `<div class="bapp"><div class="bname">${iconHTML(a.key, "aico")}<b>${esc(a.name)}</b></div>
      ${lost.length ? `<div class="note err">${esc(t("失去: {0}", lost.join(", ")))}</div>` : ""}
      ${got.length ? `<div class="note ok">${esc(t("获得: {0}", got.join(", ")))}</div>` : ""}
      ${hints ? `<div class="note warn">${esc(t("可能的影响: {0}", hints))}</div>` : ""}</div>`;
  }).join("");
  const still = pv.apps.filter((a) => (a.still || []).length);
  if (still.length) {
    h += `<div class="bnote"><b>${esc(t("仍可访问"))}</b>${still.map((a) => `<div class="note">${esc(a.name)}: ${esc(a.still.map((x) => t("{0} 经 {1}", termName(x.term), x.via)).join(", "))}</div>`).join("")}
      <div class="note">${esc(t("拒绝只去掉应用自己的这一项; 经更大的权限 (如 home) 仍能访问, 要拦住请一并拒绝那一项。"))}</div></div>`;
  }
  const skipped = pv.apps.filter((a) => (a.skipped || []).length);
  if (skipped.length) {
    h += `<div class="bnote"><b>${esc(t("跳过"))}</b>${skipped.map((a) => `<div class="note">${esc(a.name)}: ${esc(a.skipped.map((x) => `${termName(x.term)} (${t(SKIP[x.reason] || x.reason)})`).join(", "))}</div>`).join("")}</div>`;
  }
  return h;
}
function batchCol() {
  const n = advChosen().length;
  const rows = adv.changes.map((c, i) => `<div class="bchg"><span class="pl">${esc(termName(c.term))}</span>
    <div class="seg">${Object.keys(BOPS).map((op) => `<button data-bop="${i}" data-value="${op}" aria-pressed="${c.op === op}" title="${esc(t(BOP_TIP[op]))}">${esc(t(BOPS[op]))}</button>`).join("")}</div>
    <button class="linkbtn" data-bdel="${i}" title="${esc(t("移除"))}">×</button></div>`).join("");
  const pick = adv.pick
    ? `<div class="bpick"><input class="psearch" type="search" data-bq placeholder="${esc(t("搜索权限、路径、总线名、环境变量"))}" value="${esc(adv.pq)}" autocomplete="off" spellcheck="false">
        <div class="pterms">${batchTerms()}</div><div class="aclose"><button class="linkbtn" data-bpick="0">${esc(t("完成"))}</button></div></div>`
    : `<button class="chip" data-bpick="1">+ ${esc(t("添加权限"))}</button>`;
  const can = n > 0 && adv.changes.length > 0 && !adv.busy;
  return `<div class="bhead"><b>${esc(t("批量修改"))}</b><span class="note">${esc(t("已选 {0} 个应用", n))}</span></div>
    <div class="bbody">${rows || `<div class="note">${esc(t("选择要修改的权限。"))}</div>`}${pick}
      <div class="note bwhere">${esc(t("写入各应用自己的 override, 与在应用页修改相同。"))}</div>
      <div class="bprev">${adv.busy === "preview" ? `<div class="note">${esc(t("计算中"))}</div>` : batchPreviewHTML()}</div></div>
    <div class="bfoot">${adv.undo ? `<button class="btn" data-bundo ${adv.busy ? "disabled" : ""}>${esc(t("撤销上次修改"))}</button>` : ""}<span class="sp"></span>
      <button class="btn primary" data-bapply ${can && adv.preview && !adv.preview.error && adv.preview.changed ? "" : "disabled"}>${esc(adv.busy === "apply" ? t("正在修改") : t("修改 {0} 个应用", adv.preview && !adv.preview.error ? adv.preview.changed : 0))}</button></div>`;
}
// batchPreview asks the service what the batch would do, when the column
// is open with apps and changes; an answer to an older question is
// dropped.
let batchSeq = 0;
async function batchPreview() {
  if (!adv || !adv.batch) return;
  adv.preview = null;
  const keys = advChosen().map((a) => a.key);
  if (!keys.length || !adv.changes.length) { renderAdv(); return; }
  const seq = ++batchSeq;
  adv.busy = "preview";
  renderAdv();
  let r;
  try { r = await call("PreviewBatch", { apps: keys, changes: adv.changes }); } catch (e) { r = { error: String(e.message || e) }; }
  if (!adv || seq !== batchSeq) return;
  adv.busy = false;
  adv.preview = r.error ? { error: r.error } : r.preview;
  if (adv.preview && !adv.preview.error) adv.preview.keys = keys;
  renderAdv();
}
async function batchApply() {
  const pv = adv.preview;
  if (!pv || pv.error || !pv.changed || adv.busy) return;
  const keys = pv.keys;
  const revisions = Object.fromEntries(pv.apps.map((a) => [a.key, a.revision]));
  adv.busy = "apply";
  renderAdv();
  let r;
  try { r = await call("ApplyBatch", { apps: keys, changes: adv.changes, revisions }); } catch (e) { r = { error: String(e.message || e) }; }
  if (!adv) return;
  adv.busy = false;
  if (r.list) { apps = r.list; }
  if (r.error) {
    toast(r.conflict ? t("有应用的 override 在预览后被修改过, 未做任何修改; 已重新预览。") : t("修改失败: {0}", r.error), true);
    listChanged();
    return batchPreview();
  }
  const done = (r.preview.apps || []).filter((a) => a.changes.length).map((a) => a.key);
  adv.frozen = advMatches().map((a) => a.key);
  adv.done = new Set(done);
  adv.undo = true;
  adv.preview = null;
  toast(t("已修改 {0} 个应用, 应用下次启动时生效", done.length));
  listChanged();
  if (sel && sel !== "global" && done.includes(sel)) select(sel);
  batchPreview();
}
async function batchUndo() {
  if (adv.busy) return;
  adv.busy = "undo";
  let r;
  try { r = await call("UndoBatch"); } catch (e) { r = { error: String(e.message || e) }; }
  if (!adv) return;
  adv.busy = false;
  if (r.list) apps = r.list;
  if (r.error) toast(r.conflict ? t("修改后有文件又被改动过, 无法撤销。") : t("修改失败: {0}", r.error), true);
  else { toast(t("已撤销")); adv.undo = false; adv.done.clear(); }
  listChanged();
  if (sel && sel !== "global" && sel !== SETTINGS && sel !== INTRO) select(sel);
  batchPreview();
}
// renderAdv draws the dialog; part "mid" only the matching apps (and the
// count on OK), "terms" also the permission search's results, so the
// search box keeps its focus.
function renderAdv(part) {
  if (!adv) return;
  const d = $("#dlg");
  const n = advMatches().length;
  if (part === "batch" && d.querySelector(".aright")) {
    d.querySelector(".aright").innerHTML = batchCol();
    d.querySelector(".amid").innerHTML = advMid();
    loadIcons();
    return;
  }
  if (part === "bterms") {
    const tl = d.querySelector(".bpick .pterms");
    if (tl) tl.innerHTML = batchTerms();
    return;
  }
  if (part && d.querySelector(".amid")) {
    if (part === "terms") {
      const c = adv.conds[adv.edit];
      const tl = d.querySelector(".pterms");
      if (c && tl) tl.innerHTML = advTerms(c, adv.edit);
      const ph = d.querySelector(".phead");
      if (ph) ph.firstChild.textContent = adv.q.trim() ? t("搜索结果") : t("常用权限; 输入以搜索全部");
    }
    d.querySelector(".amid").innerHTML = advMid();
    d.querySelector("[data-aok]").textContent = t("显示 {0} 个应用", n);
    loadIcons();
    return;
  }
  const scrolled = ".aleft, .pterms, .alist, .bbody";
  const keep = [...d.querySelectorAll(scrolled)].map((el) => el.scrollTop);
  d.className = "advdlg" + (adv.batch ? " batch" : "");
  d.innerHTML = `<h2>${esc(t("高级筛选和修改"))}</h2>
    <div class="acols"><div class="aleft">${advLeft()}</div><div class="amid">${advMid()}</div>${adv.batch ? `<div class="aright">${batchCol()}</div>` : ""}</div>
    <div class="row"><button class="linkbtn" data-aclear ${adv.conds.length ? "" : "disabled"}>${esc(t("清除全部条件"))}</button><span class="sp"></span>
      <button class="btn" data-abatch aria-pressed="${adv.batch}">${esc(adv.batch ? t("收起批量修改") : t("批量修改"))}</button>
      <button class="btn" data-acancel>${esc(t("关闭"))}</button>
      <button class="btn primary" data-aok>${esc(t("显示 {0} 个应用", n))}</button></div>`;
  [...d.querySelectorAll(scrolled)].forEach((el, i) => { if (keep[i] !== undefined) el.scrollTop = keep[i]; });
  loadIcons();
}
// openAdv opens the advanced dialog; batch opens it with the batch column
// shown (the list's "batch edit" button, there while a filter is on).
async function openAdv(batch = false) {
  filterOpen = false;
  renderFilters();
  adv = { conds: filter.conds.map((c) => ({ ...c, values: [...c.values] })), any: filter.any, edit: null, q: "",
    batch: false, off: new Set(), changes: [], pick: false, pq: "", preview: null, busy: false, frozen: null, done: new Set(), undo: false };
  const d = $("#dlg");
  d.className = "advdlg";
  d.onclose = () => { adv = null; d.className = ""; d.onclick = null; d.oninput = null; d.onchange = null; d.onclose = null; };
  d.oncancel = null;
  d.onclick = advClick;
  d.onchange = advChange;
  d.oninput = (ev) => {
    if (!adv) return;
    if (ev.target.dataset.aq !== undefined) { adv.q = ev.target.value; renderAdv("terms"); }
    if (ev.target.dataset.bq !== undefined) { adv.pq = ev.target.value; renderAdv("bterms"); }
  };
  if (batch) {
    await loadPermIdx();
    adv.batch = true;
    adv.changes = batchSeed();
  }
  renderAdv();
  if (!d.open) d.showModal();
  if (batch) return batchPreview();
  if (filter.conds.some((c) => c.field === "perm") || !permIdx) { await loadPermIdx(); renderAdv(); }
}
function advChange(ev) {
  const el = ev.target;
  if (!adv) return;
  if (el.dataset.apick !== undefined) {
    el.checked ? adv.off.delete(el.dataset.apick) : adv.off.add(el.dataset.apick);
    renderAdv("batch");
    return batchPreview();
  }
  if (el.dataset.apickall !== undefined) {
    for (const a of advMatches()) el.checked ? adv.off.delete(a.key) : adv.off.add(a.key);
    renderAdv("batch");
    return batchPreview();
  }
  if (el.dataset.av === undefined) return;
  const c = adv.conds[+el.dataset.av];
  const v = el.dataset.v;
  c.values = el.checked ? [...new Set([...c.values, v])] : c.values.filter((x) => x !== v);
  thaw();
  if (adv.batch) { renderAdv("batch"); return batchPreview(); }
  renderAdv("mid");
}
async function advClick(ev) {
  const el = ev.target.closest("[data-aadd],[data-adel],[data-aedit],[data-anot],[data-awant],[data-aany],[data-aclear],[data-acancel],[data-aok],[data-abatch],[data-athaw],[data-bop],[data-bdel],[data-bpick],[data-bterm],[data-bapply],[data-bundo],[data-bglobal]");
  if (!el || !adv) return;
  const ds = el.dataset;
  if (ds.abatch !== undefined) {
    adv.batch = !adv.batch;
    if (adv.batch) await loadPermIdx();
    if (adv.batch && !adv.changes.length) adv.changes = batchSeed();
    renderAdv();
    return batchPreview();
  }
  if (ds.athaw !== undefined) { thaw(); renderAdv(); return batchPreview(); }
  if (ds.bop !== undefined) { adv.changes[+ds.bop].op = ds.value; return batchPreview(); }
  if (ds.bdel !== undefined) { adv.changes.splice(+ds.bdel, 1); return batchPreview(); }
  if (ds.bpick !== undefined) {
    adv.pick = ds.bpick === "1";
    adv.pq = "";
    if (adv.pick) await loadPermIdx();
    renderAdv("batch");
    const q = $("#dlg").querySelector(".bpick .psearch");
    if (q) q.focus();
    return;
  }
  if (ds.bterm) { adv.changes.push({ term: ds.bterm, op: "deny" }); adv.pick = false; return batchPreview(); }
  if (ds.bapply !== undefined) return batchApply();
  if (ds.bundo !== undefined) return batchUndo();
  if (ds.bglobal !== undefined) { $("#dlg").close(); return select("global"); }
  if (ds.aadd) {
    adv.conds.push({ field: ds.aadd, values: [], not: false, want: "has" });
    adv.edit = adv.conds.length - 1;
    adv.q = "";
    if (ds.aadd === "perm") await loadPermIdx();
    renderAdv();
    const box = $("#dlg").querySelector(".acond.open");
    if (box) { box.scrollIntoView({ block: "nearest" }); const q = box.querySelector(".psearch"); if (q) q.focus(); }
    return;
  }
  if (ds.adel !== undefined) {
    const i = +ds.adel;
    adv.conds.splice(i, 1);
    if (adv.edit === i) adv.edit = null; else if (adv.edit > i) adv.edit--;
    thaw();
    renderAdv();
    return batchPreview();
  }
  if (ds.aedit !== undefined) { adv.edit = +ds.aedit < 0 ? null : +ds.aedit; adv.q = ""; return renderAdv(); }
  if (ds.anot !== undefined) { adv.conds[+ds.anot].not = ds.value === "1"; thaw(); renderAdv(); return batchPreview(); }
  if (ds.awant !== undefined) { adv.conds[+ds.awant].want = ds.value; thaw(); renderAdv(); return batchPreview(); }
  if (ds.aany !== undefined) { adv.any = ds.aany === "1"; thaw(); renderAdv(); return batchPreview(); }
  if (ds.aclear !== undefined) { adv.conds = []; adv.edit = null; thaw(); renderAdv(); return batchPreview(); }
  if (ds.acancel !== undefined) return $("#dlg").close();
  if (ds.aok !== undefined) {
    filter.conds = adv.conds.filter((c) => c.values.length);
    filter.any = adv.any;
    $("#dlg").close();
    renderFilters();
    renderList();
  }
}

// counts groups the apps by a key, in the order the popover lists them.
function counts(key, first) {
  const m = new Map();
  for (const a of apps) { const k = key(a); if (k) m.set(k, (m.get(k) || 0) + 1); }
  return [...m].sort((x, y) => (first ? (first(y[0]) - first(x[0])) : 0) || y[1] - x[1] || x[0].localeCompare(y[0]));
}

const WARN = {
  "spawn-blocked": "已开启 flatpark-spawn, 但该应用的 override 收回了 org.freedesktop.Flatpak, 不生效",
  "spawn-payload": "flatpark-spawn 的 payload 不存在, 应用的每个进程都会多输出一行 ld.so 错误",
  "spawn-config": "flatpark-spawn 的 config.yaml 存在错误",
  "override-error": "override 文件存在错误, flatpak 将拒绝运行该应用",
  "rpak-patch-lost": "rpak 补丁已失效 (可能被原版 flatpak 更新或重装), 运行 rpak update 重新应用",
};
// warnText is a warning code of an app in words; flatpark-spawn blocked
// by the global override says so, so it is not taken for this app's fault.
const warnText = (a, w) => (w === "spawn-blocked" && a.spawn_talk_reason === "global-denied-talk"
  ? t("flatpark-spawn 被全局设置拦下: 全局 override 拒绝了 org.freedesktop.Flatpak")
  : t(WARN[w] || w));
const warnTitle = (a) => a.warnings.map((w) => warnText(a, w)).join("\n");

// appMarks are an app's state marks as badges: running, ⚠, spawn level,
// configured; the pinned title uses them (a list row has listStates). The remote has its own badge
// (originBadge), styled the same for every remote.
const modTitle = (a) => a.has_override ? t("存在用户 override") : t("只有已停用的条目");
const originBadge = (a) => `<span class="badge origin">${esc(remoteOf(a))}</span>`;
function appMarks(a) {
  const marks = [];
  if (a.running) marks.push(`<span class="dot" title="${esc(t("正在运行"))}"></span>`);
  if (a.warnings && a.warnings.length) marks.push(`<span class="badge warn" title="${esc(warnTitle(a))}">⚠</span>`);
  if (a.spawn) marks.push(`<span class="badge spawn${a.spawn_active ? " live" : ""}" title="flatpark-spawn">${esc(a.spawn_active ? a.spawn_level : t("spawn 未生效"))}</span>`);
  if (a.has_override || a.has_parked) marks.push(`<span class="badge mod" title="${esc(modTitle(a))}">${esc(t("已配置"))}</span>`);
  if (a.patch) marks.push(`<span class="badge patch" title="${esc(patchTitle(a.patch))}">${esc(t("rpak 补丁"))}</span>`);
  return marks.join("");
}

// listStates are the same states for a list row: one coloured dot each,
// labelled while the row has room (fitStates drops the labels when not).
function listStates(a) {
  const st = (cls, label, title) => `<span class="st ${cls}" title="${esc(title || label)}"><i></i><span>${esc(label)}</span></span>`;
  const out = [permStates(a)];
  if (a.running) out.push(st("run", t("运行中"), t("正在运行")));
  if (a.warnings && a.warnings.length) out.push(st("warn", t("警告"), warnTitle(a)));
  if (a.global_denied) out.push(st("gdeny", t("全局拒绝"), t("全局设置拒绝了此应用的部分权限")));
  if (a.spawn) out.push(st(a.spawn_active ? "spawn" : "spawn off", a.spawn_active ? a.spawn_level : t("spawn 未生效"), "flatpark-spawn"));
  if (a.has_override || a.has_parked) out.push(st("mod", t("已配置"), modTitle(a)));
  if (a.patch) out.push(st("patch", t("rpak 补丁"), patchTitle(a.patch)));
  return out.join("");
}

// shortRuntime is a runtime ref as id branch (org.freedesktop.Platform 26.08).
const shortRuntime = (r) => { const p = (r || "").split("/"); return p.length === 3 ? `${p[0]} ${p[2]}` : r || ""; };
// patchTitle says in a line what rpak changed about an app.
function patchTitle(p) {
  const parts = [];
  if (p.runtime) parts.push(t("运行时 {0} → {1}", shortRuntime(p.original_runtime), (p.runtime || "").split("/")[2] || p.runtime));
  if ((p.sources || []).length) parts.push(t("替换了 {0} 个 extra-data 文件", p.sources.length));
  return `rpak patch: ${parts.join("; ") || (p.kinds || []).join(", ")}`;
}

// fitStates shows a row's states as bare dots when their labels do not fit.
function fitStates() {
  for (const el of document.querySelectorAll("#list .states")) {
    el.classList.remove("dots");
    if (el.scrollWidth > el.clientWidth) el.classList.add("dots");
  }
}

// A list row is the name with the remote at the right end and, below it when
// there is any, the states (running, ⚠, spawn level, configured) and, when
// the same id is installed twice, the installation; a row with no second
// line has its name centred beside the icon.
function renderList() {
  if (hasPermConds() && (permStale || !permIdx) && !permLoading) loadPermIdx().then(() => { renderFilters(); renderList(); });
  const rows = shown();
  const dupe = (id) => apps.filter((a) => a.id === id).length > 1;
  $("#list").innerHTML = rows.length ? rows.map((a) => {
    const inst = !dupe(a.id) ? "" : a.installation === "user" ? t("用户") : a.installation === "system" ? t("系统") : a.installation;
    const states = listStates(a);
    return `<div class="row${sel === a.key ? " sel" : ""}" data-key="${esc(a.key)}" role="button" tabindex="0" title="${esc(a.name)}">
      ${iconHTML(a.key)}
      <div class="txt"><div class="top"><span class="name">${esc(a.name)}</span>${originBadge(a)}</div>
      ${states || inst ? `<div class="sub"><span class="states">${states}</span>${inst ? `<span class="badge inst" title="${esc(kindLabel(a.install_kind))}">${esc(inst)}</span>` : ""}</div>` : ""}</div></div>`;
  }).join("") : `<div class="empty">${esc(apps.length ? t("无匹配的应用") : t("未找到已安装的应用"))}</div>`;
  $("#global-btn").className = "row global" + (sel === "global" ? " sel" : "");
  $("#settings-btn").setAttribute("aria-pressed", String(sel === SETTINGS || (sel === INTRO && introBack === SETTINGS)));
  const n = $("#filters .count");
  if (n) n.textContent = rows.length === apps.length ? String(apps.length) : `${rows.length}/${apps.length}`;
  fitStates();
  loadIcons();
}

// renderFilters draws the filter button with its popover (the plain
// conditions: any value of a group, every group), and every condition as a
// tag that can be taken off; the advanced dialog edits them all.
function renderFilters() {
  const n = liveConds();
  let pop = "";
  if (filterOpen) {
    const group = (title, field) => {
      const i = plainCond(field);
      const c = i === null || i < 0 ? null : filter.conds[i];
      const items = choices(field).filter(([v, , cnt]) => cnt > 0 || (c && c.values.includes(v)));
      return `<div class="fgroup"><div class="ftitle">${esc(title)}</div>${items.map(([v, label, cnt]) =>
        `<label class="fopt"><input type="checkbox" data-fk="${field}" data-fv="${esc(v)}" ${c && c.values.includes(v) ? "checked" : ""} ${i === null ? "disabled" : ""}><span>${esc(label)}</span><span class="fc">${cnt}</span></label>`).join("")}</div>`;
    };
    const na = advancedCount();
    const top = filter.any && n
      ? `<div class="fadv note">${esc(t("条件设为「任一满足」, 请在高级筛选和修改中调整。"))} <button class="linkbtn" data-adv>${esc(t("编辑"))}</button></div>`
      : na ? `<div class="fadv note">${esc(t("另有 {0} 项高级条件", na))} <button class="linkbtn" data-adv>${esc(t("编辑"))}</button></div>` : "";
    pop = `<div class="fpop" role="dialog">${top}${group("Remote", "remote")}${group("Runtime", "runtime")}${group(t("状态"), "status")}
      <div class="fnote note">${esc(t("组内满足任一项即可, 各组之间需同时满足。"))}</div>
      <button class="fmore" data-adv><b>${esc(t("高级筛选和修改"))}</b><span class="arr">›</span></button></div>`;
  }
  const tags = filter.conds.filter((c) => c.values.length).map((c, i) =>
    `<span class="ftag${c.field === "perm" ? " perm" : ""}">${i && filter.any ? `<i>${esc(t("或"))}</i>` : ""}${esc(condText(c))}<button data-uncond="${filter.conds.indexOf(c)}" title="${esc(t("移除此条件"))}">×</button></span>`);
  $("#filters").innerHTML = `<div class="frow"><button class="chip" data-fopen title="${esc(t("右键打开高级筛选和修改"))}" aria-expanded="${filterOpen}" aria-pressed="${n > 0}">${esc(t("筛选"))}${n ? ` <b>${n}</b>` : ""}</button>
    ${n ? `<button class="chip" data-fbatch title="${esc(t("在高级筛选和修改中批量修改筛出的应用"))}">${esc(t("批量修改"))}</button>` : ""}<span class="count"></span>${n ? `<button class="linkbtn" data-fclear>${esc(t("清除"))}</button>` : ""}</div>${pop}${tags.length ? `<div class="ftags">${tags.join("")}</div>` : ""}`;
}

// ---------- pages ----------

async function select(key) {
  if (key === INTRO && sel !== INTRO) introBack = env.intro_seen ? sel : null;
  if (sel !== key) { disk = null; diskKey = null; openHelp.clear(); }
  sel = key;
  spawnMsg = null; routeRes = null;
  routeQ = { command: "", cwd: "", sandbox_has: "", host_has: "", level: "" };
  renderList();
  const row = document.querySelector("#list .row.sel");
  if (row) row.scrollIntoView({ block: "nearest" });
  if (key === INTRO) { detail = null; renderIntro(); return; }
  if (key === SETTINGS) {
    detail = null;
    renderSettings();
    try { mgmt = await call("Management"); } catch { /* keep */ }
    if (sel === SETTINGS) renderSettings();
    return;
  }
  try {
    detail = await call("Detail", key);
  } catch (e) {
    detail = null;
    $("#main").innerHTML = `<div class="page"><div class="banner err">${esc(String(e.message || e))}</div></div>`;
    return;
  }
  renderDetail();
  if (diskShown()) loadDisk(true);
  if (currentTab() === "export") loadExport();
  if (currentTab() === "remote") loadRemotes();
  if (key === "global" && (permStale || !permIdx)) {
    loadPermIdx().then(() => { if (sel === "global" && detail && detail.global) renderDetail(); });
  }
}

const currentTab = () => (detail && detail.global ? gtab : tab);
// diskShown: the shown tab draws on the Disk data (an app's Disk tab, or
// the global Disk and Runtime tabs, which share one GlobalDisk answer).
const diskShown = () => ["disk", "runtime"].includes(currentTab());

function renderDetail() {
  const d = detail;
  if (!d) return;
  const main = $("#main");
  const scroll = main.scrollTop;
  main.innerHTML = d.global ? globalPage(d) : appPage(d);
  main.scrollTop = scroll;
  setTopTitle(d.global
    ? `${GLOBAL_TILE("gtile small")}<b>${esc(t("全局设置"))}</b>`
    : `${iconHTML(d.app.key, "ico small")}<b>${esc(d.app.name)}</b><span class="marks">${appMarks(d.app)}${originBadge(d.app)}</span>`);
  loadIcons();
}

// tabsBar is the row of tabs under a page's header.
function tabsBar(list, cur) {
  return `<div class="tabs" role="tablist">${list.map(([id, label]) =>
    `<button role="tab" data-tab="${id}" aria-selected="${id === cur}">${esc(label)}</button>`).join("")}</div>`;
}

// card is a section of a page: a heading that folds it away (the state is
// kept per section id while the window is open) and its body.
function card(id, title, body, extra = "") {
  return `<section class="card${folded.has(id) ? " folded" : ""}" id="sec-${esc(id)}">
    <h2 class="fold" data-fold="${esc(id)}"><span class="grow">${title}</span>${extra}</h2><div class="body">${body}</div></section>`;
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
  const only = `<button class="chip" data-only aria-pressed="${onlyChanged}" title="${esc(global ? t("仅显示全局 override 中已设置的项") : t("仅显示与 manifest 不同的项"))}">${esc(t("仅显示改动"))}</button>`;
  if (global) return `<div class="legend">${only}</div>`;
  return `<div class="legend">${b("manifest", t("manifest"))}${esc(t("打包者提供"))}
    ${b("system", t("系统"))}${esc(t("管理员的系统级 override"))}
    ${b("user-added", t("用户添加"))}${b("user-revoked", t("用户收回"))}${esc(t("用户 override"))}
    <span class="badge differs">${esc(t("与 manifest 不同"))}</span>${esc(t("左侧标有色条"))}${only}</div>`;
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
    <div class="meta">${a.developer ? `<span>${esc(a.developer)}</span>` : ""}<code>${esc(a.id)}</code>${originBadge(a)}
      ${ver ? `<span>${esc(ver)}</span>` : ""}<span>${esc(kindLabel(a.install_kind))}${a.installation !== "user" && a.installation !== "system" ? ` (${esc(a.installation)})` : ""}</span>
      ${d.has_override || a.has_parked ? `<span class="badge mod" title="${esc(modTitle({ has_override: d.has_override }))}">${esc(t("已配置"))}</span>` : ""}</div></div>
    <div class="actions">
      <button class="btn" data-act="launch" ${self || !(mgmt && mgmt.active) ? "disabled" : ""}${self ? "" : offTitle(mgmt)}>${esc(t("运行"))}</button>
      <button class="btn" data-act="reset" ${d.has_override ? "" : "disabled"} title="${esc(t("删除该应用的用户 override"))}">${esc(t("恢复默认"))}</button>
      <button class="btn danger" data-act="uninstall" ${self ? "disabled" : ""} title="${esc(self ? t("Parkland 无法卸载自身; 请使用软件中心或 flatpak uninstall。") : t("从本机卸载该应用"))}">${esc(t("卸载"))}</button>
    </div></div>`;
}

// restartAppBtn is the restart button of the "takes effect on restart"
// banner: Parkland's own page restarts Parkland, another app is forced
// closed and started again (management mode, like Run).
function restartAppBtn(a) {
  if (a.id === "org.flatpark.Parkland") return `<button class="btn small" data-act="restart">${esc(t("立即重启"))}</button>`;
  const off = !(mgmt && mgmt.active);
  return `<button class="btn small" data-act="restart-app" ${off || busy ? "disabled" : ""}${offTitle(mgmt)}>${esc(t("立即重启"))}</button>`;
}

// restartBanner says a change takes effect when the app starts again,
// with the restart button (the Permissions and flatpark-spawn tabs).
function restartBanner(d) {
  const a = d.app;
  if (a.running && (!restarted.has(d.key) || edited.has(d.key))) return `<div class="banner withbtn"><div class="grow"><b>${esc(t("重启 {0} 后生效", a.name))}</b><div class="note">${esc(t("应用正在运行, 权限在启动时确定。"))}</div></div>${restartAppBtn(a)}</div>`;
  if (!d.running_known && edited.has(d.key)) return `<div class="banner info withbtn"><div class="grow">${esc(t("改动将在 {0} 下次启动时生效; 若应用正在运行, 请重启。", a.name))} <span class="note">${esc(t("(沙箱内无法获知其他应用的运行状态)"))}</span></div>${restartAppBtn(a)}</div>`;
  return "";
}

function appPage(d) {
  const a = d.app;
  let h = `<div class="page">` + appHead(d);
  // flatpark-spawn has a tab of its own on every app but Parkland.
  const spawnTab = d.spawn && !d.spawn.self;
  if (tab === "spawn" && !spawnTab) tab = "perm";
  const tabs = [["perm", t("权限")]];
  if (spawnTab) tabs.push(["spawn", "flatpark-spawn"]);
  tabs.push(["disk", t("磁盘")], ["about", t("关于")]);
  h += tabsBar(tabs, tab);
  if (tab === "disk") return h + diskTab(d) + `</div>`;
  if (tab === "about") return h + aboutTab(d) + `</div>`;
  h += restartBanner(d);
  if (tab === "spawn") return h + spawnCard(d.spawn, a) + `</div>`;
  for (const e of d.errors || []) h += `<div class="banner err">${esc(t("flatpak 无法解析此文件, 应用将无法启动:"))} <code>${esc(e)}</code></div>`;
  if (d.system_override) h += `<div class="banner info">${esc(t("该应用存在系统级 override (由管理员设置, 此处只读); 用户级设置优先于它。"))}</div>`;
  h += globalDeniedBanner(d);
  if (d.options && d.options.length && !onlyChanged) h += optionsCard(d);
  const sections = [...permSections(d, false), ["portals", t("门户"), 0], ["effective", t("生效权限"), 0]];
  h += `<h2 class="part" id="all-perms">${esc(t("全部权限"))}</h2>` + secnav(sections, false) + legend(false);
  h += groupsHTML(d.groups, false);
  if (!onlyChanged) h += portalsCard(d.portals);
  h += effectiveCard(d);
  return h + `</div>`;
}

function globalPage(d) {
  let h = `<div class="page"><div class="head">${GLOBAL_TILE("gtile big")}<div class="grow"><h1>${esc(t("全局设置"))}</h1>
    <div class="meta">${esc(t("用户级全局 override, 作用于所有应用; 单个应用的设置优先于此。"))} <code>${esc(d.override_path)}</code></div></div>
    <div class="actions"><button class="btn" data-act="reset" ${d.has_override ? "" : "disabled"}>${esc(t("恢复默认"))}</button></div></div>`;
  const tabs = [["perm", t("权限")], ["disk", t("磁盘")], ["runtime", "Runtime"], ["remote", t("软件源")]];
  if (d.spawn) tabs.push(["spawn", "flatpark-spawn"]);
  tabs.push(["export", t("导出")]);

  h += tabsBar(tabs, gtab);
  if (gtab === "disk") return h + globalDiskTab() + `</div>`;
  if (gtab === "runtime") return h + runtimeTab() + `</div>`;
  if (gtab === "remote") return h + remoteTab() + `</div>`;
  if (gtab === "spawn") return h + spawnGlobalCard(d.spawn) + spawnUnusedCard(d.spawn) + `</div>`;
  if (gtab === "export") return h + exportTab() + `</div>`;
  for (const e of d.errors || []) {
    h += `<div class="banner err fixrow"><span><b>${esc(t("flatpak 无法解析全局 override, 所有应用都将无法启动。"))}</b>
      <div class="note"><code>${esc(e)}</code></div>
      <div class="note">${esc(t("「恢复」把损坏的文件改名备份 (不删除), 之后按没有全局 override 处理。"))}</div></span>
      <button class="btn small" data-act="recover-global" ${busy ? "disabled" : ""}>${esc(t("恢复"))}</button></div>`;
  }
  h += globalSummaryBanner(d.summary);
  const sections = permSections(d, true);
  sections.push(["system", t("系统级"), 0], ["effective", t("生效权限"), 0]);
  h += secnav(sections, true) + legend(true);
  h += groupsHTML(d.groups, true);
  const s = d.system;
  let sys = `<div class="pad note">${esc(t("由管理员设置, 仅作用于系统级安装的应用。"))} <code>${esc(s.path)}</code></div>`;
  if (s.error) sys += `<div class="pad note err">${esc(s.error)}</div>`;
  if (!s.exists) sys += `<div class="pad note">${esc(t("文件不存在。"))}</div>`;
  else sys += `<pre class="effective">${esc(s.effective || t("文件为空。"))}</pre>`;
  h += card("system", esc(t("系统级全局 override (只读)")), sys);
  h += effectiveCard(d);
  return h + `</div>`;
}

// ---------- export ----------
// The global page's Export tab (core.Export): a shell script that sets up
// this machine's apps and overrides on another one. A toolbar (what to
// export, in a dialog; flatpak or rpak; compact) over the script, which is
// made again on every change. The choices stay while the window is open;
// apps are chosen by leaving some out, so apps installed later are in.

let expOpts = { exclude: [], global: true, system: false, rpak: false, compact: false };
let expRes = null, expSeq = 0;
let expPick = null; // the dialog's draft: { off: Set, global, system }

async function loadExport() {
  const seq = ++expSeq;
  let r;
  try { r = await call("Export", expOpts); } catch (e) { r = { error: String(e.message || e) }; }
  if (seq !== expSeq) return;
  expRes = r;
  if (detail && detail.global && gtab === "export") renderDetail();
}

function exportTab() {
  const r = expRes, o = expOpts;
  if (!r) return `<div class="pad note">${esc(t("正在生成"))}</div>`;
  if (r.error) return `<div class="banner err">${esc(r.error)}</div>`;
  const parts = [t("{0} / {1} 个应用", r.selected, r.apps.filter((a) => !a.skip).length)];
  if (o.global && r.has_global) parts.push(t("全局 override"));
  if (o.system && r.has_system) parts.push(t("系统级 override"));
  const tip = r.rpak_forced ? t("{0} 个已选应用打过 rpak 补丁, 只能用 rpak 带着补丁重装。", r.patched) : "";
  let h = `<div class="exptools">
    <button class="btn" data-act="exp-pick">${esc(t("选择内容"))}</button><span class="note expsum">${esc(parts.join(" · "))}</span>
    <div class="seg" role="group" title="${esc(tip)}">
      <button data-exptool="flatpak" aria-pressed="${!r.rpak}" ${r.rpak_forced ? "disabled" : ""}>flatpak</button>
      <button data-exptool="rpak" aria-pressed="${r.rpak}" ${r.rpak_forced ? "disabled" : ""}>rpak</button></div>
    <label class="expsw"><span class="switch"><input type="checkbox" data-expopt="compact" ${o.compact ? "checked" : ""}><span></span></span>${esc(t("精简"))}</label>
    <span class="grow"></span>
    <button class="btn small" data-act="exp-copy">${esc(t("复制"))}</button><button class="btn small" data-act="exp-save">${esc(t("另存为"))}</button></div>`;
  const notes = [];
  if (r.rpak_forced) notes.push(`<div class="note warn">${esc(tip)}</div>`);
  else if (r.rpak) notes.push(`<div class="note">${esc(t("用 rpak 安装 (并发预取 extra-data); 目标机器需要先装好 rpak。"))}</div>`);
  if ((r.unresolved || []).length) notes.push(`<div class="note warn">${esc(t("Parkland 不认识这些 remote, 脚本无法自动添加, 请在运行前先手动添加: {0}", r.unresolved.join(", ")))}</div>`);
  notes.push(`<div class="note">${esc(t("在目标机器上以普通用户运行: sh parkland-export.sh。被覆盖的 override 文件会保留为 .parkland-bak。"))}</div>`);
  h += `<div class="expnotes">${notes.join("")}</div>`;
  h += `<pre class="exppre">${esc(r.script)}</pre>`;
  return h;
}

async function exportAct(act) {
  if (act === "exp-pick") return openExpPick();
  if (!expRes || !expRes.script) return;
  try {
    if (act === "exp-copy") { await call("Copy", expRes.script); toast(t("已复制")); return; }
    const path = await call("SaveScript", expRes.script);
    if (path) toast(t("已保存到 {0}", path));
  } catch (e) { toast(String(e.message || e), true); }
}

// The dialog: the apps (all chosen at first), the global override and, when
// there are any, the system-level overrides. An app's overrides go with it.
function openExpPick() {
  if (!expRes || !expRes.apps) return;
  expPick = { off: new Set(expOpts.exclude), global: expOpts.global, system: expOpts.system };
  const d = $("#dlg");
  d.className = "expdlg";
  d.onclose = () => { expPick = null; d.className = ""; d.onclick = null; d.onchange = null; d.onclose = null; };
  d.onclick = (ev) => {
    const el = ev.target.closest("[data-xans]");
    if (!el || !expPick) return;
    if (el.dataset.xans === "ok") {
      expOpts = { ...expOpts, exclude: [...expPick.off], global: expPick.global, system: expPick.system };
      d.close();
      loadExport();
      return;
    }
    d.close();
  };
  d.onchange = (ev) => {
    const el = ev.target, x = el.dataset;
    if (!expPick) return;
    if (x.xpick) el.checked ? expPick.off.delete(x.xpick) : expPick.off.add(x.xpick);
    else if (x.xall !== undefined) expPick.off = el.checked ? new Set() : new Set(expRes.apps.filter((a) => !a.skip).map((a) => a.key));
    else if (x.xglobal !== undefined) expPick.global = el.checked;
    else if (x.xsystem !== undefined) expPick.system = el.checked;
    renderExpPick();
  };
  renderExpPick(true);
  if (!d.open) d.showModal();
  const l = $(".expdlg .alist");
  if (l) l.scrollTop = 0;
}

function renderExpPick(fresh = false) {
  const d = $("#dlg"), p = expPick, r = expRes;
  if (!p) return;
  const list = $(".expdlg .alist");
  const scroll = list && !fresh ? list.scrollTop : 0;
  const many = {};
  for (const a of r.apps) many[a.id] = (many[a.id] || 0) + 1;
  // In the app list's order (by name), an app's branches together.
  const pos = new Map(apps.map((a, i) => [a.key, i]));
  const at = (a) => (pos.has(a.row) ? pos.get(a.row) : apps.length);
  const byName = [...r.apps].sort((a, b) => at(a) - at(b) || a.name.localeCompare(b.name) || a.key.localeCompare(b.key));
  const rows = byName.map((a) => {
    const marks = [];
    if (many[a.id] > 1) marks.push(`<span class="note">${esc(a.ref.split("/").slice(2).join("/"))} · ${esc(kindLabel(a.install_kind))}</span>`);
    else if (a.install_kind !== "user") marks.push(`<span class="note">${esc(kindLabel(a.install_kind))}</span>`);
    if (a.override) marks.push(`<span class="badge mod" title="${esc(t("该应用的用户 override 随应用一起导出"))}">override</span>`);
    if (a.patched) marks.push(`<span class="badge patch">${esc(t("rpak 补丁"))}</span>`);
    if (a.skip) marks.push(`<span class="note">${esc(a.skip === "local" ? t("来自本地仓库或 bundle, 无法导出") : t("带有不认识的 rpak 补丁, 无法导出"))}</span>`);
    return `<label class="arow${a.skip ? " off" : ""}"><input type="checkbox" data-xpick="${esc(a.key)}" ${a.skip ? "disabled" : p.off.has(a.key) ? "" : "checked"}>${iconHTML(a.row, "aico")}
      <div class="txt"><div class="top"><span class="name">${esc(a.name)}</span><span class="badge origin">${esc(a.origin)}</span></div>
      ${marks.length ? `<div class="sub"><span class="states">${marks.join("")}</span></div>` : ""}</div></label>`;
  }).join("");
  const can = r.apps.filter((a) => !a.skip);
  const n = can.filter((a) => !p.off.has(a.key)).length;
  const ov = (attr, on, label, note, dis) => `<label class="xopt"><input type="checkbox" ${attr} ${on && !dis ? "checked" : ""} ${dis ? "disabled" : ""}><span>${esc(label)}</span><span class="note">${esc(note)}</span></label>`;
  let h = `<h2>${esc(t("选择导出内容"))}</h2><div class="xopts">`;
  h += ov("data-xglobal", p.global, t("全局 override"), r.has_global ? t("用户级, 作用于所有应用") : t("没有全局 override"), !r.has_global);
  if (r.has_system) h += ov("data-xsystem", p.system, t("系统级 override"), t("全局及所选系统安装应用的, 脚本中用 sudo 写入"), false);
  h += `</div><div class="amhead"><label class="aall"><input type="checkbox" data-xall ${n === can.length && n ? "checked" : ""}>${esc(t("已选 {0} / {1}", n, can.length))}</label>
    <span class="note">${esc(t("应用的 override 随应用一起导出"))}</span></div>
    <div class="alist">${rows}</div>
    <div class="row"><button class="btn" data-xans="cancel">${esc(t("取消"))}</button><button class="btn primary" data-xans="ok">${esc(t("确定"))}</button></div>`;
  d.innerHTML = h;
  const nl = $(".expdlg .alist");
  if (nl) nl.scrollTop = scroll;
  loadIcons();
}

// ---------- global deny ----------

// HINTS are the likely consequences of losing a permission (codes from
// core.consequences); "may", since an app can cope without it.
const HINTS = {
  "no-display": "可能无法打开窗口 (没有可用的显示方式)",
  "x11-session-only": "在 X11 会话中可能无法打开窗口",
  "no-network": "无法联网",
  "no-sound": "可能没有声音",
  "no-gpu": "没有图形加速, 可能变慢或崩溃",
  "no-home": "无法访问主目录中的文件",
  "no-spawn": "flatpark-spawn 失效, 无法在宿主上执行命令",
};
const hintText = (hs) => (hs || []).map((h) => t(HINTS[h] || h)).join("; ");
const refName = (r) => r.name || r.entry;

// globalSummaryBanner heads the global page's permissions while it denies
// anything (or the last change can be undone).
function globalSummaryBanner(s) {
  if (!s || (!s.denied && !s.can_undo)) return "";
  let text = s.denied
    ? t("全局拒绝了 {0} 项, 影响 {1} 个应用。", s.denied, s.affected)
    : t("全局设置中没有拒绝项。");
  if (s.exempt) text += (getLang() === "en" ? " " : "") + t("其中 {0} 个应用在自己的设置中放开了部分项。", s.exempt);
  return `<div class="banner info fixrow"><span>${esc(text)}
    <div class="note">${esc(t("单个应用的设置优先于全局; 受影响的应用可在各自页面顶部一键放开。"))}</div></span>
    <span class="btnrow">${s.can_undo ? `<button class="btn small" data-act="undo-global" ${busy ? "disabled" : ""}>${esc(t("撤销上次修改"))}</button>` : ""}
    ${s.denied ? `<button class="btn small" data-act="clear-denies" ${busy ? "disabled" : ""}>${esc(t("清除所有全局拒绝"))}</button>` : ""}</span></div>`;
}

// globalDeniedBanner tops an app page the global override takes
// permissions from: what, what may break, and a way out for this app.
function globalDeniedBanner(d) {
  const g = d.global_denied || [];
  if (!g.length) return "";
  const btn = (r) => `<button class="btn small" data-exempt="${esc(r.entry)}" data-name="${esc(r.name || "")}" ${busy ? "disabled" : ""}>${esc(t("放开 {0}", refName(r)))}</button>`;
  const hints = hintText(d.global_hints);
  return `<div class="banner"><b>${esc(t("全局设置拒绝了此应用的 {0} 项: {1}", g.length, g.map(refName).join(", ")))}</b>
    ${hints ? `<div class="note warn">${esc(t("可能的影响: {0}", hints))}</div>` : ""}
    <div class="note">${esc(t("如果它运行不正常, 先为它放开这些项。放开只写入此应用自己的 override, 不影响全局设置。"))}</div>
    <div class="btnrow">${g.length > 1 ? `<button class="btn small primary" data-exempt="" ${busy ? "disabled" : ""}>${esc(t("全部放开"))}</button>` : ""}${g.map(btn).join("")}</div></div>`;
}

// layerSeg is a global item's three states: allow, deny, or nothing in
// the global override (the apps' own settings apply).
function layerSeg(entry, name, v, disabled) {
  const cur = v || "unset";
  const b = (val, label, tip) => `<button data-layer="${esc(entry)}" data-name="${esc(name || "")}" data-value="${val}" aria-pressed="${cur === val}" title="${esc(tip)}" ${disabled ? "disabled" : ""}>${esc(label)}</button>`;
  return `<div class="seg">${b("allow", t("允许"), t("所有应用都获得此项"))}${b("deny", t("拒绝"), t("所有应用都失去此项, 包括应用自带的; 单个应用可另行放开"))}${b("unset", t("不设置"), t("全局不管, 按各应用自己的设置"))}</div>`;
}

// layerEdit changes one item of the global override. A deny is shown
// first: which apps lose what, what may break, and which to keep as they
// are.
async function layerEdit(e) {
  if (!detail || !detail.global || busy) return;
  const edit = { op: "layer", entry: e.entry, name: e.name || "", value: e.value, policy: e.policy || "" };
  if (e.value === "deny") {
    let r;
    try { r = await call("PreviewGlobal", edit); } catch (err) { toast(String(err.message || err), true); return; }
    if (r.broken) { toast(t("全局 override 已损坏, 请先在页面顶部恢复。"), true); return; }
    if (r.error) { toast(t("修改失败: {0}", r.error), true); return; }
    const keep = await askDeny(e.label || refName(edit), r.preview);
    if (keep === null) return;
    edit.keep = keep;
  }
  await apply(edit, e.value === "deny" ? t("已在全局拒绝 {0}", e.label || refName(edit)) : t("全局设置已修改"));
}

// changeText is one lost permission of an app in a preview.
function changeText(c) {
  const toggle = ["on", "off"].includes(c.before) && ["on", "off", ""].includes(c.after);
  return toggle ? c.name : `${c.name} (${c.before || "—"} → ${c.after || "—"})`;
}

// askDeny is the question before a global deny. Resolves the row keys of
// the apps to keep as they are, or null.
function askDeny(what, pv) {
  return new Promise((resolve) => {
    const d = $("#dlg");
    const affected = pv.affected || [];
    let body = `<p><code>${esc((pv.flags || []).join(" "))}</code></p>`;
    if (!affected.length && !pv.self) {
      if (pv.related && pv.related.length) {
        body += `<div class="banner"><b>${esc(t("这一项目前拦不住任何应用。"))}</b>
          <div class="note">${esc(t("flatpak 的拒绝只匹配写法完全相同的条目; 下面的应用用别的写法访问同一位置, 要拦住它们, 请拒绝它们的写法:"))}</div>
          <div class="impacts">${pv.related.map((x) => `<div><b>${esc(x.name)}</b> <code>${esc(x.entry)}</code> <span class="note">${esc(x.resolved)}</span></div>`).join("")}</div></div>`;
      } else {
        body += `<p class="note">${esc(t("目前没有应用会因此失去权限; 写入后对以后安装的应用, 或更新后新增此项的应用生效。"))}</p>`;
      }
    } else {
      body += `<p>${esc(t("{0} 个应用会失去以下权限。勾选「保留」的应用不受影响 (写入它自己的 override)。", affected.length))}</p>
        <div class="impacts">${affected.map((a) => {
          const lost = a.changes.filter((c) => c.lost).map(changeText).join(", ");
          const hints = hintText(a.hints);
          return `<label class="impact"><input type="checkbox" data-keep="${esc(a.key)}"><span class="grow"><b>${esc(a.name)}</b> <span class="note">${esc(lost)}</span>
            ${hints ? `<div class="note warn">${esc(hints)}</div>` : ""}</span><span class="note">${esc(t("保留"))}</span></label>`;
        }).join("")}</div>`;
    }
    if (pv.self) {
      body += `<div class="banner info">${esc(t("Parkland 自己也需要 {0}; 将在 Parkland 自己的 override 中保留, 否则可能无法再打开 Parkland 撤销本次修改。", pv.self.changes.map(changeText).join(", ")))}</div>`;
    }
    if (pv.exempt && pv.exempt.length) {
      body += `<p class="note">${esc(t("{0} 个应用不受影响, 因为它们自己的设置放开了此项: {1}", pv.exempt.length, pv.exempt.map((a) => a.name).join(", ")))}</p>`;
    }
    if (affected.length) body += `<p class="note">${esc(t("改动在应用下次启动时生效。出了问题可在该应用页面顶部为它放开, 或在全局页撤销。"))}</p>`;
    d.innerHTML = `<h2>${esc(t("在所有应用中拒绝 {0}?", what))}</h2>${body}
      <div class="row"><button class="btn" data-ans="no">${esc(t("取消"))}</button><button class="btn primary" data-ans="yes">${esc(t("拒绝"))}</button></div>`;
    const done = (v) => { d.close(); resolve(v); };
    d.querySelector('[data-ans="no"]').onclick = () => done(null);
    d.querySelector('[data-ans="yes"]').onclick = () => done([...d.querySelectorAll("[data-keep]:checked")].map((x) => x.dataset.keep));
    d.oncancel = () => resolve(null);
    d.showModal();
    d.querySelector('[data-ans="no"]').focus();
  });
}

// globalCall runs a global-page action that returns a page (undo, clear,
// recover); undoable says the result can be undone.
async function globalCall(method, args, ok, undoable) {
  if (!detail || busy) return;
  busy = true;
  try {
    const r = await call(method, ...args);
    if (r.detail) detail = r.detail;
    if (r.conflict) toast(method === "UndoGlobal" ? t("全局设置或相关应用的 override 在那之后被修改过, 无法撤销。") : t("文件已被外部修改并重新加载, 本次修改未写入。"), true);
    else if (r.error) toast(t("修改失败: {0}", r.error), true);
    else if (undoable) toastUndo(ok);
    else toast(ok);
  } catch (e) {
    toast(String(e.message || e), true);
  } finally {
    busy = false;
  }
  await refocus();
  renderDetail();
}

// exempt gives the shown app back what the global override denies it
// (refs, or all of it).
async function exempt(refs) {
  if (!detail || !detail.app || busy) return;
  busy = true;
  try {
    const r = await call("ExemptFromGlobal", detail.key, refs, detail.revision);
    if (r.detail) detail = r.detail;
    if (!r.error) edited.add(detail.key);
    if (r.conflict) toast(t("文件已被外部修改并重新加载, 本次修改未写入。"), true);
    else if (r.error) toast(t("修改失败: {0}", r.error), true);
    else toast(t("已为 {0} 放开", detail.app.name));
  } catch (e) {
    toast(String(e.message || e), true);
  } finally {
    busy = false;
  }
  patchRow();
  renderDetail();
}

// ---------- FlatPark suggestions ----------

const SOURCE = {
  manifest: "manifest", "system-global": "系统级全局 override", "system-app": "系统级 override",
  "user-global": "全局 override", "user-app": "用户 override",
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
    if (o.state === "partial") state = `<div class="note warn">${esc(t("部分生效, 缺少: {0}", missing.join(" ")))}</div>`;
    if (o.state === "on" && !o.can_turn_off && below.length) state = `<div class="ro">${esc(t("由 {0} 提供, 无法在此关闭。", [...new Set(below.map((f) => sourceName(f.source)))].join("、")))}</div>`;
    const detail = open ? `<div class="ohelp">${help ? `<p>${esc(help)}</p>` : ""}<div class="oflags">${o.flags.map((f) =>
      `<div><code>${esc(f.flag)}</code> ${o.valid ? (f.on ? `<span class="badge o-user-added">${esc(t("已生效"))}</span> <span class="note">${esc(sourceName(f.source))}</span>` : `<span class="badge">${esc(t("未生效"))}</span>`) : ""}</div>`).join("")}</div></div>` : "";
    const sw = o.valid
      ? `<label class="switch${o.state === "partial" ? " partial" : ""}" title="${esc(o.state === "partial" ? t("部分生效") : "")}"><input type="checkbox" data-option="${esc(o.slug)}" ${o.state === "on" ? "checked" : ""} ${busy ? "disabled" : ""}><span></span></label>`
      : "";
    return `<div class="item${o.valid ? "" : " off"}"><div class="txt">
      <div class="label">${esc(title)}<button class="qmark" data-help="${esc(o.slug)}" aria-expanded="${open}" title="${esc(help || o.flags.map((f) => f.flag).join(" "))}">?</button></div>
      ${o.valid ? "" : `<div class="why">${esc(t("该建议格式有误, 无法使用: {0}", o.error))}</div>`}${state}${detail}</div>${sw}</div>`;
  }).join("");
  return card("options", esc(t("FlatPark 建议")), `<div class="pad note">${esc(t("打包者建议的可选权限。开启时写入用户 override; 关闭时删除相应条目并恢复默认 (不写入否定项)。"))}</div>` + rows);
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
    return `<section class="card"><div class="empty pad">${esc(global ? t("全局 override 尚未设置任何项。") : t("没有与 manifest 不同的项。"))}</div></section>`;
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
    <div class="txt"><div class="label">${esc(L(r.label))}${extra}${provBadges(r.prov, global)}${r.extra ? `<span class="badge" title="${esc(t("Flatseal 无此项"))}">+</span>` : ""}</div>
    <div class="desc">${esc(L(r.description))}</div>
    <div class="flag"><code>${esc(r.flag)}</code></div>${why(r)}${roNote(r.read_only, r)}${global ? globalRowNote(r) : ""}</div>
    ${global ? globalToggle(r, ro) : `<label class="switch" title="${esc(ro ? readOnlyNote(r.read_only, r) : "")}"><input type="checkbox" data-toggle="${esc(r.entry)}" ${r.on ? "checked" : ""} ${ro || busy ? "disabled" : ""}><span></span></label>`}</div>`;
}

// globalToggle is a switch of the global page: three states, except for
// host-reset, which the global override does not offer (it would clear
// every app's own filesystem access) but can take away again.
function globalToggle(r, ro) {
  if (r.layer === "conditional") return `<span class="note" title="${esc(readOnlyNote("conditional", r))}">🔒</span>`;
  if (r.entry === "filesystem:host-reset") {
    return r.layer ? `<button class="btn small" data-layer="${esc(r.entry)}" data-value="unset" ${busy ? "disabled" : ""}>${esc(t("移除"))}</button>` : "";
  }
  return layerSeg(r.entry, "", r.layer, ro || busy || !r.supported);
}

function globalRowNote(r) {
  if (r.entry === "filesystem:host-reset") return `<div class="ro">${esc(t("全局 override 不提供此项: 它会清空所有应用自带的文件访问。"))}</div>`;
  return permCount(r.entry);
}

// permCount is how many apps have a permission and how many are denied
// it, each a link that filters the list by it.
function permCount(id) {
  const tm = permIdx && permIdx.byId.get(id);
  if (!tm) return "";
  const { has, denied } = termCounts(tm);
  const link = (want, text) => `<button class="linkbtn" data-pfilter="${esc(id)}" data-want="${want}" title="${esc(t("在应用列表中筛选"))}">${esc(text)}</button>`;
  const parts = [has ? link("has", t("{0} 个应用拥有", has)) : `<span>${esc(t("没有应用拥有"))}</span>`];
  if (denied) parts.push(link("denied", t("{0} 个被拒", denied)));
  return `<div class="pcount">${parts.join(" · ")}</div>`;
}

const ACTION = { revert: () => t("撤销"), revoke: () => t("收回") };

// valOrder keeps each list's values where they were while the page is
// being edited: turning an entry off or on (or changing it) moves it
// between the override and Parkland's record, which would otherwise
// reorder the list under the pointer. New values go last; it starts over
// on another page.
let valOrder = { key: null, rows: new Map() };
function stableValues(r) {
  const key = detail ? detail.key : "";
  if (valOrder.key !== key) valOrder = { key, rows: new Map() };
  const vals = r.values || [];
  const prev = valOrder.rows.get(r.entry) || [];
  const at = (v) => { const i = prev.indexOf(v.name); return i < 0 ? prev.length : i; };
  const out = vals.map((v, i) => [v, i]).sort((a, b) => at(a[0]) - at(b[0]) || a[1] - b[1]).map((x) => x[0]);
  valOrder.rows.set(r.entry, [...new Set([...prev.filter((n) => out.some((v) => v.name === n)), ...out.map((v) => v.name)])]);
  return out;
}

function listRow(r, global) {
  const vals = stableValues(r).map((v) => {
    if (v.parked) {
      // Turned off: kept by Parkland, in no override (parkland#36).
      const ctl = `<button class="btn small" data-unpark="${esc(r.entry)}" data-name="${esc(v.name)}" title="${esc(t("写回 override"))}" ${busy ? "disabled" : ""}>${esc(t("启用"))}</button>` +
        `<button class="btn small" data-forget="${esc(r.entry)}" data-name="${esc(v.name)}" title="${esc(t("不再保留这条已停用的条目"))}" ${busy ? "disabled" : ""}>${esc(t("删除"))}</button>`;
      return `<div class="val parked" title="${esc(v.flag || "")}"><code>${esc(v.display)}</code><span class="badge">${esc(t("已停用"))}</span><span class="ctl">${ctl}</span></div>`;
    }
    let ctl = "";
    if (v.editable && !v.revoked && r.entry === "filesystem:other") {
      ctl += `<select data-set="${esc(r.entry)}" data-name="${esc(v.name)}" ${busy ? "disabled" : ""}>${["ro", "rw", "create"].map((m) => `<option ${m === v.state ? "selected" : ""}>${m}</option>`).join("")}</select>`;
    }
    if (v.editable && !v.revoked && (r.entry === "session-bus" || r.entry === "system-bus") && ["talk", "own"].includes(v.state)) {
      ctl += `<select data-set="${esc(r.entry)}" data-name="${esc(v.name)}" ${busy ? "disabled" : ""}>${["talk", "own"].map((m) => `<option ${m === v.state ? "selected" : ""}>${m}</option>`).join("")}</select>`;
    }
    if (global && v.layer === "deny") ctl = `<span class="badge o-user-revoked">${esc(t("拒绝"))}</span>` + ctl;
    if (global && v.action === "revert") {
      // On the global page an entry is taken out of the global override.
      ctl += `<button class="btn small" data-layer="${esc(r.entry)}" data-name="${esc(v.name)}" data-value="unset" title="${esc(t("从全局 override 中删除此条"))}" ${busy ? "disabled" : ""}>${esc(t("移除"))}</button>`;
    } else if (v.action) {
      if (v.parkable) ctl += `<button class="btn small" data-park="${esc(r.entry)}" data-name="${esc(v.name)}" title="${esc(t("从 override 中移除, 由 Parkland 保留, 之后可一键启用"))}" ${busy ? "disabled" : ""}>${esc(t("停用"))}</button>`;
      const label = v.action === "revert" && v.revoked && v.prov.origin === "user-revoked" ? t("恢复") : ACTION[v.action]();
      const tip = v.action === "revert" ? t("删除此条用户 override, 恢复为下层设置") : t("在用户 override 中收回此项");
      ctl += `<button class="btn small" data-${v.action}="${esc(r.entry)}" data-name="${esc(v.name)}" title="${esc(tip)}" ${busy ? "disabled" : ""}>${esc(label)}</button>`;
    }
    const note = v.read_only ? readOnlyNote(v.read_only, r) : "";
    if (note && !ctl) ctl = `<span class="note" title="${esc(note)}">🔒</span>`;
    return `<div class="val${v.revoked ? " revoked" : ""}${changed(v.prov, global) ? " differs" : ""}" title="${esc(note)}"><code>${esc(v.display)}</code>${provBadges(v.prov, global)}<span class="ctl">${ctl}</span></div>`;
  }).join("");
  let add = "";
  if (r.add) {
    let sel = "";
    if (r.entry === "filesystem:other") sel = `<select data-mode>${(r.modes || []).map((m) => `<option value="${m}">${m === "none" ? (global ? t("拒绝 (!)") : t("收回 (!)")) : m}</option>`).join("")}</select>`;
    if (r.policies && r.policies.length) {
      const names = { talk: "talk", own: "own", none: global ? t("拒绝 (none)") : t("收回 (none)"), set: t("设置"), unset: global ? t("拒绝 (移除)") : t("移除") };
      sel = `<select data-policy>${r.policies.map((p) => `<option value="${p}">${esc(names[p] || p)}</option>`).join("")}</select>`;
    }
    let input = `<input placeholder="${esc(t("例如 {0}", r.example || ""))}" spellcheck="false" ${busy ? "disabled" : ""}>`;
    if (r.suggest && r.suggest.length) {
      input = `<span class="combo">${input.replace("<input ", `<input data-suggest autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" `)}<div class="sugg" role="listbox" hidden></div></span>`;
    }
    add = `<form class="add" data-add="${esc(r.entry)}">${input}${sel}<button class="btn small" ${busy ? "disabled" : ""}>${esc(t("添加"))}</button></form>`;
  }
  return `<div class="item${r.supported ? "" : " off"}"><div class="txt">
    <div class="label">${esc(L(r.label))}${r.extra ? `<span class="badge">+</span>` : ""}</div>
    <div class="desc">${esc(L(r.description))}</div>
    <div class="flag"><code>${esc(r.flag || "")}</code></div>${why(r)}${roNote(r.read_only, r)}
    ${vals ? `<div class="values">${vals}</div>` : ""}${add}</div></div>`;
}

function portalsCard(p) {
  const title = esc(t("门户 (Portals)"));
  const doc = `<a data-open="store">${esc(t("文档"))}</a>`;
  if (!p || p.error) {
    return card("portals", title, `<div class="pad note err">${esc(t("无法读取 permission store:"))} ${esc(p ? p.error : "")}</div>`, doc);
  }
  let h = "";
  for (const r of p.rows) {
    const v = r.state.value;
    const btn = (val, label) => `<button data-portal="${esc(r.id)}" data-value="${val}" aria-pressed="${v === val}" ${busy ? "disabled" : ""}>${esc(label)}</button>`;
    let state = "";
    if (v === "ask") state = t("当前存储值为「询问」");
    if (r.state.accuracy && v === "yes" && r.state.accuracy !== "EXACT") state = t("允许精度: {0}", r.state.accuracy);
    if (r.state.raw && !v) state = t("存储值无法识别 ({0}), 门户按未设置处理", r.state.raw.join(","));
    h += `<div class="item${r.obsolete ? " off" : ""}"><div class="txt"><div class="label">${esc(L(r.label))}</div>
      <div class="desc">${esc(L(r.description))}</div>
      <div class="${r.obsolete ? "why" : "note"}">${esc(L(r.unset))}</div>${state ? `<div class="note warn">${esc(state)}</div>` : ""}</div>
      <div class="seg">${btn("yes", t("允许"))}${btn("no", t("拒绝"))}${btn("", t("未设置"))}</div></div>`;
  }
  return card("portals", title, h, doc);
}

function effectiveCard(d) {
  return card("effective", `${esc(t("生效权限"))} <span class="note">${esc(d.global ? t("全局 override 的内容") : t("与 flatpak info --show-permissions 输出一致"))}</span>`,
    `<pre class="effective">${esc(d.effective || t("(无)"))}</pre>`);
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
    const tip = n.removed ? t("已从全局名单移除 (-{0})", n.name) : n.inherited ? t("继承自全局") :
      n.lookup === "found" ? t("宿主上: {0}", n.path) : n.lookup === "missing" ? t("宿主上未找到") : n.lookup === "unknown" ? t("尚未运行, 宿主上是否存在未知") : "";
    let btn = "";
    if (edit && n.removed) btn = `<button data-spawnop="add" data-list="${kind}" data-name="${esc(n.name)}" title="${esc(t("恢复 {0}", n.name))}" ${busy ? "disabled" : ""}>+</button>`;
    else if (edit) btn = `<button data-spawnop="remove" data-list="${kind}" data-name="${esc(n.name)}" title="${esc(n.inherited ? t("对该应用移除 (写入 -{0})", n.name) : t("移除 {0}", n.name))}" ${busy ? "disabled" : ""}>×</button>`;
    return `<span class="tag${n.inherited ? " inh" : ""}${n.removed ? " rm" : ""}" title="${esc(tip)}">${lk ? `<span class="${lk[0]}">${lk[1]}</span>` : ""}${esc(n.name)}${btn}</span>`;
  }).join("")}</div>`;
}

// spawnProblems: the file cannot be used (the panel is then read-only),
// or has warnings.
function spawnProblems(p) {
  let h = "";
  if (!p.editable) {
    h += `<div class="banner">${esc(p.newer ? t("config.yaml 含有当前版本无法识别的键, 可能由更新版本的 flatpark-spawn 写入; 请更新 Parkland。")
      : t("config.yaml 存在错误, 此处只读; 修正后切回窗口将重新加载。"))}
      ${(p.problems || []).map((x) => `<div class="note err">${esc(x)}</div>`).join("")}
      ${!p.newer && (p.problems || []).length ? `<div class="note">${esc(p.strict ? t("配置存在错误, 宿主侧按 explicit 级别运行。") : t("配置存在错误, 宿主侧按默认设置运行。"))}</div>` : ""}</div>`;
  }
  for (const x of p.warnings || []) h += `<div class="note warn">${esc(x)}</div>`;
  return h;
}

// levelCards are the four levels to pick from (off is the switch, not a
// level), each with what it exposes; picking one makes the change.
function levelCards(p, current, edit) {
  return `<div class="levels" role="radiogroup">${p.levels.map((l) => `<div class="level${l.id === current ? " cur" : ""}${edit ? "" : " ro"}" ${edit && l.id !== current ? `data-spawnlevel="${l.id}"` : ""} role="radio" aria-checked="${l.id === current}" aria-disabled="${!edit}">
    <input type="radio" tabindex="-1" ${l.id === current ? "checked" : ""} ${edit ? "" : "disabled"}><div class="lname">${l.id}</div>
    <div class="lines"><div>${esc(t("暴露:"))} ${esc(L(l.exposes))}</div></div>
    ${p.suggested && p.suggested.level === l.id ? `<span class="badge sug" title="${esc(t("打包者建议的级别"))}">${esc(t("建议"))}</span>` : ""}
    ${l.id === current ? `<span class="badge fp">${esc(t("当前"))}</span>` : ""}</div>`).join("")}</div>`;
}

// spawnSuggestion is the packager's flatpark-spawn suggestion from the
// app's metainfo (flatpark::spawn::*); switching on starts from it.
function spawnSuggestion(p) {
  const s = p.suggested;
  if (!s) return "";
  const lists = [["forward", s.forward], ["local", s.local], ["shims", s.shims]].filter(([, v]) => v && v.length)
    .map(([k, v]) => `<b>${k}</b> ${v.map((n) => `<code>${esc(n)}</code>`).join(" ")}`).join(" · ");
  const note = L(s.note);
  return `<div class="suggest"><div><span class="badge sug">${esc(t("打包者建议"))}</span>${s.level ? ` ${esc(t("级别"))} <code><b>${esc(s.level)}</b></code>` : ""}${lists ? " · " + lists : ""}</div>
    ${note ? `<div class="note">${esc(note)}</div>` : ""}${(s.problems || []).map((x) => `<div class="note warn">${esc(x)}</div>`).join("")}</div>`;
}

const SPAWN_RISK = () => t("开启后, 应用内的任何代码 (包括插件) 都能以你的身份在宿主上执行任意命令; 级别只决定正常运行时有多少操作落到宿主上, 不是安全边界。");

// SPAWN_EXPERIMENTAL says flatpark-spawn is experimental, by the switch
// and in the question before switching on: switch it off to compare, and
// report to flatpark-spawn rather than to the app's upstream.
const SPAWN_ISSUES = "https://github.com/flatpark/flatpark-spawn/issues";
const SPAWN_EXPERIMENTAL = () => `${esc(t("flatpark-spawn 是实验性功能, 开启后应用可能出现奇怪的问题。遇到问题请先关闭 spawn 对比; 有任何问题请先报给 flatpark-spawn, 避免打扰应用上游。"))}
  <a data-url="${SPAWN_ISSUES}" title="${SPAWN_ISSUES}">${esc(t("报告 flatpark-spawn 问题"))}</a>`;

// spawnSwitch is the switch row of an app's card.
function spawnSwitch(p) {
  const can = !p.self && (p.on || p.newest) && !busy;
  const state = p.self ? t("Parkland 自身不提供此开关。")
    : p.on ? t("已开启 · 级别 {0} · payload {1}", p.level, p.version)
    : p.newest ? t("未开启") : t("未开启; 此 Parkland 未携带 flatpark-spawn, 本机也没有已部署的版本, 无法开启。");
  return `<div class="spawnsw"><label class="switch"><input type="checkbox" data-spawnsw ${p.on ? "checked" : ""} ${can ? "" : "disabled"}><span></span></label>
    <div class="grow"><b>${esc(state)}</b><div class="note">${esc(SPAWN_RISK())}</div>
    ${p.self ? "" : `<div class="note warn">${SPAWN_EXPERIMENTAL()}</div>`}</div></div>`;
}

// spawnBanners are what is wrong with an app switched on, each with its
// one-click repair where there is one.
function spawnBanners(p, edit) {
  let h = "";
  const b = (text, btn) => `<div class="banner fixrow"><span>⚠ ${esc(text)}</span>${btn || ""}</div>`;
  const op = (o, label) => `<button class="btn small" data-spawnop="${o}" ${edit ? "" : "disabled"}>${esc(label)}</button>`;
  if (p.blocked === "global") h += b(t("被全局设置拦下: 全局 override 拒绝了 org.freedesktop.Flatpak, flatpark-spawn 不生效。可在全局设置中改回, 或在下方「全部权限」中只为此应用授予。"));
  else if (p.blocked === "user") h += b(t("该应用的 override 收回了 org.freedesktop.Flatpak (开关不覆盖你自己的条目), flatpark-spawn 不生效。"));
  if (p.payload_missing) h += b(t("payload {0} 不存在: 应用的每个进程都会多输出一行 ld.so 错误。", p.version), op("repair", t("重新部署")));
  else if (p.outdated) h += `<div class="banner info fixrow"><span>${esc(t("有更新的 payload {0} (当前 {1})。", p.newest, p.version))}</span>${op("upgrade", t("升级"))}</div>`;
  if (p.level === "off") h += b(t("config.yaml 中该应用的级别为 off: 开关开着, 但不转发任何命令。请选择一个级别。"));
  if (p.no_policy) h += b(t("缺少 policy 文件 (宿主侧首次应答前按 explicit 运行); 重新打开 Parkland 会补写。"));
  return h;
}

// tabCard is a card that is the whole of a tab: no folding.
function tabCard(id, title, body, extra = "") {
  return `<section class="card" id="sec-${esc(id)}"><h2><span class="grow">${title}</span>${extra}</h2><div class="body">${body}</div></section>`;
}

function spawnCard(p, a) {
  const edit = p.editable && !busy;
  const doc = `<a data-open="spawn">${esc(t("文档"))}</a>`;
  let h = `<div class="pad">${spawnSwitch(p)}${spawnMessage()}`;
  if (!p.on) {
    h += spawnSuggestion(p) + `</div>`;
    return tabCard("spawn", "flatpark-spawn", h, doc);
  }
  h += spawnBanners(p, edit) + spawnProblems(p);
  const extra = [];
  if ((p.fs || []).length) extra.push(t("full 额外写入了 {0}", p.fs.map((x) => "--filesystem=" + x).join("、")));
  if (p.talk_added) extra.push(t("开关写入了 --talk-name=org.freedesktop.Flatpak"));
  h += `<div class="kv">
    <span>${esc(t("生效级别"))}</span><span><code><b>${esc(p.level)}</b></code> ${p.source === "default" ? `<span class="note">${esc(t("未单独配置, 使用全局 default"))}</span>` : `<span class="badge o-user-changed">${esc(p.source)}</span>`}</span>
    <span>${esc(t("宿主侧"))}</span><span class="note">${st(p.status)}</span>
    <span>${esc(t("自动 shim"))}</span><span class="note">${p.auto_shims >= 0 ? esc(t("{0} 个", p.auto_shims)) : esc(t("尚未生成 (fallback 与 full 在宿主侧首次应答后生成)"))}</span>
    ${extra.length ? `<span>override</span><span class="note">${esc(extra.join("; "))}</span>` : ""}</div>`;
  h += spawnSuggestion(p) + `</div>`;

  h += `<div class="pad">${levelCards(p, p.level, edit)}
    ${p.own ? `<div class="btnrow"><button class="btn small" data-spawnop="follow-global" ${edit ? "" : "disabled"}>${esc(t("清除应用级设置, 跟随全局"))}</button>
      <span class="note">${esc(t("删除 config.yaml 中该应用的设置 (级别与名单), 改用全局设置; 开关不变。"))}</span></div>` : ""}</div>`;

  h += `<div class="pad"><div class="lists">
    <b>forward</b><div><div class="note">${esc(t("始终在宿主执行 (宿主缺失时回退到沙箱)"))}</div>${p.forward_unused ? `<div class="note warn">${esc(t("级别 {0} 不使用此名单。", p.level))}</div>` : ""}${tags(p.forward, "forward", p, edit)}${edit ? addSpawn("forward") : ""}</div>
    <b>local</b><div><div class="note">${esc(t("始终在沙箱执行, 优先于 forward"))}</div>${tags(p.local, "local", p, edit)}${edit ? addSpawn("local") : ""}</div>
    <b>shims</b><div><div class="note">${esc(t("在沙箱内放置同名入口, 所有进程的调用均转发至宿主"))}</div>${tags(p.shims, "shims", p, edit)}${edit ? addSpawn("shims") : ""}</div></div>
    <div class="legend">${esc(t("✓ 宿主上已找到 · ✗ 宿主上未找到 · ? 尚未运行 · 虚线: 继承自全局"))}</div></div>`;

  h += `<div class="pad"><b>${esc(t("命令路由预览"))}</b>
    <form class="route" data-route><input class="cmdline" name="command" placeholder="git status" value="${esc(routeQ.command)}" spellcheck="false">
    <select name="level"><option value="">${esc(t("当前级别"))}</option>${p.levels.map((l) => `<option ${routeQ.level === l.id ? "selected" : ""}>${l.id}</option>`).join("")}</select>
    <input name="cwd" placeholder="${esc(t("工作目录 (默认主目录)"))}" value="${esc(routeQ.cwd)}" spellcheck="false">
    <select name="sandbox_has">${[["", t("沙箱中: 自动判断")], ["yes", t("沙箱中存在")], ["no", t("沙箱中不存在")]].map(([v, l]) => `<option value="${v}" ${routeQ.sandbox_has === v ? "selected" : ""}>${esc(l)}</option>`).join("")}</select>
    <select name="host_has">${[["", t("宿主上: 自动判断")], ["yes", t("宿主上存在")], ["no", t("宿主上不存在")]].map(([v, l]) => `<option value="${v}" ${routeQ.host_has === v ? "selected" : ""}>${esc(l)}</option>`).join("")}</select>
    <button class="btn small" style="grid-column: 3">${esc(t("预览"))}</button></form>`;
  if (routeRes) {
    const r = routeRes;
    h += `<div class="verdict">${r.error ? esc(r.error) : `→ <b class="${r.where}">${esc(r.where === "host" ? t("宿主") : t("沙箱"))}</b>${r.target ? ` <code>${esc(r.target)}</code>` : ""} · ${esc(reason(r.reason))}
      <div class="note">${esc(t("级别 {0}; 假定沙箱中{1}该命令, 宿主上{2}。", r.level, r.sandbox_has ? t("有") : t("没有"), r.host_has ? t("有") : t("没有")))}${r.asked_host ? " " + esc(t("此步骤需查询宿主。")) : ""}</div>`}</div>`;
  }
  h += `</div>`;
  return tabCard("spawn", "flatpark-spawn", h, doc);
}

// st is the host side's status file in a line.
function st(s) {
  if (s.error) return esc(s.error);
  const x = s.exists ? esc(t("宿主侧上次运行: {0} (flatpark-spawn {1}, 级别 {2})", s.updated, s.version, s.level))
    : esc(t("宿主侧尚未为该应用运行 (无状态文件), 名单查找结果未知。"));
  return x + (s.config_error ? ` · <span class="err">${esc(s.config_error)}</span>` : "");
}

function addSpawn(kind) {
  return `<form class="add" data-spawnadd="${kind}"><input placeholder="${esc(t("名称"))}" spellcheck="false" ${busy ? "disabled" : ""}><button class="btn small" ${busy ? "disabled" : ""}>${esc(t("添加"))}</button></form>`;
}

// LEFTOVER words a leftover deploy.Check found, with its repair.
const LEFTOVER = {
  "payload-missing": [() => t("指向的 payload 不存在, 应用的每个进程都会多输出一行 ld.so 错误"), () => t("重新部署")],
  uninstalled: [() => t("应用已卸载, override 中仍留有开关条目"), () => t("删除条目")],
  outdated: [() => t("使用的 payload 不是最新"), () => t("升级")],
  "no-policy": [() => t("缺少 policy 文件"), () => t("补写")],
};

// spawnGlobalCard is the global flatpark-spawn tab: the payloads, the apps
// switched on, what is left over, and config.yaml's global settings.
function spawnGlobalCard(p) {
  const edit = p.editable && !busy;
  const none = `<span class="note">${esc(t("(空)"))}</span>`;
  let h = `<div class="pad">${spawnMessage()}`;
  for (const l of p.leftovers || []) {
    const [what, fix] = LEFTOVER[l.kind] || [() => l.msg, () => t("修复")];
    const who = l.key ? `<a data-key="${esc(l.key)}" data-tabto="spawn">${esc(l.app)}</a>` : `<code>${esc(l.app)}</code>`;
    h += `<div class="banner fixrow"><span>⚠ ${who}: ${esc(what())}</span><button class="btn small" data-spawnop="repair" data-name="${esc(l.app)}" ${busy ? "disabled" : ""}>${esc(fix())}</button></div>`;
  }
  const en = p.enabled || [];
  h += `<div class="kv">
    <span>ROOT</span><span><code>${esc(p.root)}</code></span>
    <span>${esc(t("Parkland 携带"))}</span><span>${p.carried ? `<code>${esc(p.carried)}</code>` : `<span class="note">${esc(t("无 (此构建未携带 payload)"))}</span>`}</span>
    <span>${esc(t("已部署"))}</span><span>${(p.deployed || []).map((v) => `<code>${esc(v)}</code>`).join(" ") || none}
      <button class="btn small" data-spawnop="gc" ${busy || !(p.deployed || []).length ? "disabled" : ""}>${esc(t("清理旧版本"))}</button></span>
    <span>${esc(t("已开启的应用"))}</span><span>${en.length ? en.map((a) => `${a.key ? `<a data-key="${esc(a.key)}" data-tabto="spawn">${esc(a.name)}</a>` : `<code>${esc(a.id)}</code>`} <span class="note">${esc(a.level)} · ${esc(a.version)}</span>`).join("<br>") : none}</span></div>
    ${en.length ? `<div class="btnrow"><button class="btn small" data-spawnop="off-all" ${busy ? "disabled" : ""}>${esc(t("全部关闭"))}</button><span class="note">${esc(t("删除所有应用 override 中的开关条目; config.yaml 保留。"))}</span></div>` : ""}</div>`;
  h += `<div class="pad"><code>${esc(p.config_path)}</code> ${p.config_exists ? "" : `<span class="note">(${esc(t("文件不存在, 使用默认设置; 首次修改时创建"))})</span>`}${spawnProblems(p)}</div>`;
  h += `<div class="pad"><div class="note" style="margin-bottom:8px"><b>default</b> · ${esc(t("适用于已开启但未单独设置级别的应用"))}</div>
    ${p.default === "off" ? `<div class="note warn" style="margin-bottom:8px">${esc(t("config.yaml 中为 default: off —— 未单独设置级别的应用开启时会写入打包者建议的级别或 fallback。选择一个级别即修改 default。"))}</div>` : ""}
    ${levelCards(p, p.default, edit)}</div>
    <div class="pad"><div class="lists">
    <b>shims</b><div><div class="note">${esc(t("在沙箱内放置同名入口, 所有进程的调用均转发至宿主"))}</div>${tags(p.shims, "shims", p, edit)}${edit ? addSpawn("shims") : ""}</div>
    <b>local</b><div><div class="note">${esc(t("始终在沙箱执行, 优先于 forward"))}</div>${tags(p.local, "local", p, edit)}${edit ? addSpawn("local") : ""}</div></div></div>
    <div class="pad"><div class="kv">
    <span>use_login_shell_path</span><span><code>${p.use_login_shell_path}</code></span>
    <span>include_path</span><span>${(p.include_path || []).map((x) => `<code>${esc(x)}</code>`).join(" ") || none}</span>
    <span>exclude_path</span><span>${(p.exclude_path || []).map((x) => `<code>${esc(x)}</code>`).join(" ") || none}</span>
    <span>${esc(t("已单独配置的应用:"))}</span><span>${(p.apps || []).map((x) => `<code>${esc(x)}</code>`).join(" ") || esc(t("(无)"))}</span></div>
    <div class="note">${esc(t("查找路径需在 config.yaml 中手动编辑; 手动修改后重新打开 Parkland 即同步到已开启的应用。"))}</div></div>`;
  return card("gspawn", esc(t("flatpark-spawn 全局设置")), h, `<a data-open="spawn">${esc(t("文档"))}</a>`);
}

// spawnKeptDesc words what flatpark-spawn keeps for an app (SpawnUnused).
function spawnKeptDesc(u) {
  const out = [];
  if (u.config) out.push("config.yaml: apps." + u.id);
  if (u.dir) out.push(t("目录 {0}", u.dir));
  if (u.status) out.push(t("状态文件 {0}", u.status));
  if (u.on) out.push(t("override 中的开关条目"));
  return out;
}

// spawnUnusedCard lists what flatpark-spawn keeps for apps that are no
// longer installed, to delete.
function spawnUnusedCard(p) {
  const un = p.unused || [];
  let h = `<div class="pad note">${esc(t("已不在任何可见安装中的应用留下的 flatpark-spawn 配置: config.yaml 中的单独设置、ROOT 下的目录和状态文件; 删除不影响其他应用。"))}</div>`;
  if (!un.length) h += `<div class="pad note">${esc(t("无无用的 flatpark-spawn 配置。"))}</div>`;
  h += un.map((u) => `<div class="item"><div class="txt"><div class="label"><code>${esc(u.id)}</code></div>
    <div class="desc">${spawnKeptDesc(u).map((x) => esc(x)).join("<br>")}</div></div>
    <div class="ctl"><button class="btn small danger" data-spawnop="delete-unused" data-name="${esc(u.id)}" ${busy || !p.editable ? "disabled" : ""}>${esc(t("删除"))}</button></div></div>`).join("");
  if (un.length > 1) h += `<div class="btnrow right"><button class="btn small danger" data-spawnop="delete-unused" data-name="*" ${busy || !p.editable ? "disabled" : ""}>${esc(t("全部删除"))}</button></div>`;
  return card("gspawn-unused", esc(t("无用的 flatpark-spawn 配置")), h, un.length ? `<span class="badge mod n">${un.length}</span>` : "");
}

// spawnMsg is what the last change of the panel said: when it takes
// effect, or why it was not made. It stays until another page is opened.
let spawnMsg = null;
function spawnMessage() {
  if (!spawnMsg) return "";
  return `<div class="banner${spawnMsg.err ? " err" : " info"}">${spawnMsg.lines.map((l, i) => i ? `<div class="note${l.warn ? " warn" : ""}">${esc(l.text)}</div>` : `<b>${esc(l.text)}</b>`).join("")}</div>`;
}

// effectLines words a change's SpawnEffect (no backend text: the fields).
function effectLines(eff, name) {
  const out = [];
  if (eff.switched_on) out.push({ text: t("已为 {0} 开启 flatpark-spawn (级别 {1}, payload {2}), 重启后生效。", name, eff.level, eff.version) });
  else if (eff.switched_off && eff.global) out.push({ text: t("已为 {0} 个应用关闭 flatpark-spawn, 重启这些应用后生效; config.yaml 保留。", eff.apps || 0) });
  else if (eff.switched_off) out.push({ text: t("已为 {0} 关闭 flatpark-spawn, 重启后生效; config.yaml 中的设置保留。", name) });
  else if (eff.deleted) out.push({ text: t("已删除 {0} 个应用的 flatpark-spawn 配置。", eff.deleted) });
  else if (eff.removed) out.push({ text: eff.removed.length ? t("已清理 {0} 项。", eff.removed.length) : t("没有可清理的旧版本。") });
  else if (eff.rewrote && !eff.changed) out.push({ text: t("override 条目已更新 (payload {0}), 重启 {1} 后生效。", eff.version || "", name || t("这些应用")) });
  else if (eff.changed) {
    const who = eff.global ? t("跟随全局设置的应用") : name;
    if (eff.restart) out.push({ text: t("已保存; 重启 {0} 后生效。", who) });
    else if (eff.narrower) out.push({ text: t("已保存; 约 30 秒内生效, 重启 {0} 可立即生效。", who) });
    else if (eff.wider) out.push({ text: t("已保存; {0} 下次调用时生效。", who) });
    else out.push({ text: t("已保存。") });
    if (eff.rewrote) out.push({ text: t("级别进出 full, override 条目 (主目录与 /tmp) 已随之更新。") });
  } else if (eff.version && !eff.global) out.push({ text: t("已是最新: payload {0}。", eff.version) });
  else out.push({ text: t("无改动。") });
  if (eff.global && eff.apps && !eff.switched_off) out.push({ text: t("已同步 {0} 个开启的应用。", eff.apps) });
  for (const e of eff.errors || []) out.push({ text: e, warn: true });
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

// REGISTRY is where a FlatPark app's manifest lives (registry/<id>/).
const REGISTRY = "https://github.com/flatpark/flatpark/tree/main/registry/";
// RELEASES_SHOWN: the About tab lists the latest releases only.
const RELEASES_SHOWN = 5;

function fmtDate(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  return isNaN(d) ? iso : d.toLocaleString(getLang() === "en" ? "en" : "zh-CN", { dateStyle: "medium", timeStyle: "short" });
}

function releaseHTML(r, open, extra) {
  const body = blocks(r.description);
  return `<details class="rel"${open ? " open" : ""}><summary><b>${esc(r.version)}</b>${r.date ? `<span class="note">${esc(r.date)}</span>` : ""}
    ${r.type && r.type !== "stable" ? `<span class="badge">${esc(r.type)}</span>` : ""}${extra}</summary>
    <div class="desc">${body || `<p class="note">${esc(t("无更新说明。"))}</p>`}</div></details>`;
}

function aboutTab(d) {
  const ab = d.about;
  if (!ab) return "";
  let h = "";
  if (ab.newer && ab.newer.length) {
    h += `<div class="banner info"><b>${esc(t("有新版本 {0}", ab.newer[0].version))}</b> <span class="note">${esc(t("remote {0} 提供了比已安装版本 {1} 更新的版本。", ab.origin, ab.version))}</span></div>`;
  }
  const summary = L(ab.summary);
  let desc = summary ? `<p class="summary">${esc(summary)}</p>` : "";
  desc += blocks(ab.description) || `<p class="note">${esc(ab.metainfo ? t("metainfo 中没有描述。") : t("该应用没有 metainfo 文件。"))}</p>`;
  if (ab.metainfo_error) desc += `<p class="note err">${esc(ab.metainfo_error)}</p>`;
  const kv = [];
  if (ab.developer) kv.push([t("开发者"), esc(ab.developer)]);
  if (ab.project_license) kv.push([t("许可证"), `<code>${esc(ab.project_license)}</code>`]);
  if ((ab.categories || []).length) kv.push([t("分类"), ab.categories.map((c) => `<span class="badge">${esc(c)}</span>`).join(" ")]);
  if (kv.length) desc += `<div class="kv">${kv.map(([k, v]) => `<span>${esc(k)}</span><span>${v}</span>`).join("")}</div>`;
  h += card("about-desc", esc(t("描述")), `<div class="pad prose">${desc}</div>`);

  const links = (ab.urls || []).map((u) => `<button class="btn small" data-url="${esc(u.url)}" title="${esc(u.url)}">${esc(URLS[u.type] ? t(URLS[u.type]) : u.type)}</button>`);
  if (ab.origin === "flatpark") links.push(`<button class="btn small" data-url="${esc(REGISTRY + d.app.id)}" title="${esc(REGISTRY + d.app.id)}">manifest</button>`);
  links.push(`<button class="btn small" data-act="appstream">${esc(t("在软件中心查看"))}</button>`);
  h += card("about-links", esc(t("链接")), `<div class="pad btnrow">${links.join("")}</div>`);

  const inst = [[t("ref"), `<code>${esc(ab.ref)}</code>`], [t("commit"), `<code>${esc(ab.commit || "")}</code>`],
    [t("来源"), esc(ab.origin || t("本地"))], [t("安装"), esc(ab.installation)], [t("安装时间"), esc(fmtDate(ab.installed))]];
  if (ab.runtime) inst.push(["runtime", `<code>${esc(ab.runtime)}</code>`]);
  h += card("about-install", esc(t("安装信息")), `<div class="pad"><div class="kv">${inst.map(([k, v]) => `<span>${esc(k)}</span><span>${v}</span>`).join("")}</div></div>`);
  if (d.app.patch) h += patchCard(d.app);

  const rel = [];
  for (const r of ab.newer || []) rel.push(releaseHTML(r, false, `<span class="badge warn">${esc(t("未安装"))}</span>`));
  (ab.releases || []).forEach((r, i) => rel.push(releaseHTML(r, i === 0, i === 0 ? `<span class="badge fp">${esc(t("已安装"))}</span>` : "")));
  rel.splice(RELEASES_SHOWN);
  h += card("about-releases", esc(t("更新记录")), rel.length ? `<div class="pad rels">${rel.join("")}</div>` : `<div class="pad note">${esc(t("metainfo 中没有更新记录。"))}</div>`);
  return h;
}

// patchCard is the About tab's account of the app's rpak patches: what
// upstream built and what rpak changed, read from rpak's patches file.
function patchCard(a) {
  const p = a.patch;
  let h = "";
  if (p.lost) h += `<div class="banner"><b>${esc(t("补丁已失效"))}</b> <span class="note">${esc(t("部署的应用与 rpak 的记录不一致, 可能被原版 flatpak 更新或重装过。运行 rpak update 会重新应用补丁。"))}</span></div>`;
  const kv = [];
  if (p.remote) kv.push([t("上游 remote"), esc(p.remote)]);
  if (p.runtime) {
    kv.push([t("上游运行时"), `<code>${esc(p.original_runtime || "")}</code>`]);
    kv.push([t("补丁后运行时"), `<code>${esc(p.runtime)}</code>`]);
    if (p.method) kv.push([t("方式"), `<code>${esc(p.method)}</code> <span class="note">${esc(p.method === "reexport" ? t("经 rpak-local 重新导出") : t("原地改写 metadata"))}</span>`]);
  }
  for (const s of p.sources || []) {
    kv.push([`extra-data <code>${esc(s.name)}</code>`, `<code>${esc(s.url)}</code>${s.base ? `<div class="note">${esc(t("上游: {0}", s.base))}</div>` : ""}`]);
  }
  const other = (p.kinds || []).filter((k) => k !== "force-runtime" && k !== "extra-data");
  if (other.length) kv.push([t("其他补丁"), other.map((k) => `<code>${esc(k)}</code>`).join(" ")]);
  h += `<div class="kv">${kv.map(([k, v]) => `<span>${k}</span><span>${v}</span>`).join("")}</div>`;
  h += `<div class="note">${esc(t("实验性: 应用未以这种方式测试过, 可能出问题。撤销:"))} <code>rpak patch --reset ${esc(a.id)}</code></div>`;
  return card("about-patch", esc(t("rpak 补丁")), `<div class="pad">${h}</div>`);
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
  if (!detail || detail.key !== key || !diskShown()) return;
  renderDetail();
  if (disk && disk.running) diskTimer = setTimeout(() => { if (detail && detail.key === key && diskShown()) loadDisk(false); }, 600);
}

// sizeOf is a measurement in a few words.
function sizeOf(m) {
  if (!m || !m.state) return `<span class="note">${esc(t("未统计"))}</span>`;
  if (m.state === "error") return `<span class="note err" title="${esc(m.error)}">${esc(t("统计失败"))}</span>`;
  if (m.state === "running") return `<span class="note"><span class="spin"></span>${esc(t("统计中 {0}", fmtBytes(m.size.bytes)))}</span>`;
  const u = m.size.unreadable ? ` <span class="note warn" title="${esc(t("{0} 个目录无法读取, 未计入", m.size.unreadable))}">⚠</span>` : "";
  return `<b title="${esc(t("{0} 字节, {1} 个文件; 实际占用 {2}", m.size.bytes, m.size.files, fmtBytes(m.size.allocated)))}">${esc(fmtBytes(m.size.bytes))}</b>${u}`;
}

const MODE = { ro: "只读", rw: "读写", create: "可创建" };
// mgmtNote is what a Disk tab says by its delete actions while the
// management mode is not active ("" when it is).
function mgmtNote(m) {
  if (!m || m.active) return "";
  if (m.requested) return `<span class="note warn">${esc(t("管理模式已开启, 重启 Parkland 后生效。"))}</span> <button class="btn small" data-act="restart">${esc(t("立即重启"))}</button>`;
  return `<span class="note">${esc(t("需要管理模式"))}</span> <button class="btn small" data-mgmt="on">${esc(t("开启管理模式"))}</button>`;
}
const offTitle = (m) => (m && m.active ? "" : ` title="${esc(t("需要管理模式"))}"`);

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
    app += `<span>runtime</span><span><code>${esc(r.ref)}</code> ${r.missing ? `<span class="note warn">${esc(t("未安装在可见的安装中"))}</span>` : sizeOf(r) +
      ` <span class="note">${esc(r.shared_with ? t("与另外 {0} 个应用共用", r.shared_with) : t("仅该应用使用"))}</span>`}</span>`;
  }
  app += `</div><div class="note">${esc(t("按 inode 去重统计 (与 du -sb 一致), ostree 硬链接不重复计算。"))}</div></div>`;
  h += card("disk-app", esc(t("应用文件")), app);

  let data;
  if (!x.data_exists) data = `<div class="pad note">${esc(t("尚无数据目录 (应用未运行过, 或数据已删除)。"))} <code>${esc(x.data.path)}</code></div>`;
  else {
    data = `<div class="pad"><div class="kv"><span>${esc(t("总大小"))}</span><span>${sizeOf(x.data)} <code class="path">${esc(x.data.path)}</code></span></div>`;
    if (x.data.state === "done" && (x.data.children || []).length) data += bars(x.data.children.slice(0, 12).map((c) => ({ label: c.name, bytes: c.size.bytes })));
    const m = x.management, off = !m.active || x.self ? "disabled" : "";
    const cache = (x.data.children || []).find((c) => c.name === "cache");
    data += `<div class="btnrow"><button class="btn small" data-opendir="${esc(x.data.path)}">${esc(t("打开"))}</button>
      <button class="btn small" data-diskdel="${esc(x.data.path)}" data-cache="1" data-size="${cache ? cache.size.bytes : ""}" ${off}${offTitle(m)}>${esc(t("清空缓存"))}</button><button class="btn small danger" data-diskdel="${esc(x.data.path)}" data-size="${x.data.state === "done" ? x.data.size.bytes : ""}" ${off}${offTitle(m)}>${esc(t("删除数据"))}</button>${x.self ? `<span class="note">${esc(t("Parkland 不删除自身数据"))}</span>` : mgmtNote(m)}</div></div>`;
  }
  h += card("disk-data", esc(t("数据目录")), data);

  let acc = "";
  if (x.user_dirs_guessed) acc += `<div class="pad note">${esc(t("无法读取宿主的 user-dirs.dirs, xdg-download 等目录按默认名称推测。"))}</div>`;
  const access = x.access || [];
  if (!access.length) acc += `<div class="pad note">${esc(t("该应用没有文件系统权限, 仅能通过门户访问用户选择的文件。"))}</div>`;
  acc += access.map((r) => {
    let size;
    if (r.host) size = `<span class="note">${esc(t("不统计"))}</span>`;
    else if (r.unset) size = `<span class="note">${esc(t("目录未设置, flatpak 不共享"))}</span>`;
    else if (r.measure) size = sizeOf(r.measure);
    else if (!r.readable && !x.management.active) size = `<span class="note" title="${esc(t("Parkland 无法直接读取此路径"))}">${esc(t("需开启管理模式才能统计"))}</span>`;
    else if (!r.readable) size = `<button class="btn small" data-measure="${esc(r.path)}" title="${esc(t("Parkland 无法直接读取此路径, 将在宿主上用 du 统计"))}">${esc(t("计算"))}</button>`;
    else size = `<button class="btn small" data-measure="${esc(r.path)}">${esc(t("计算"))}</button>`;
    return `<div class="item"><div class="txt"><div class="label"><code>${esc(r.display)}</code><span class="badge mode">${esc(t(MODE[r.mode] || r.mode))}</span>${provBadges(r.prov, false)}</div>
      ${r.path ? `<div class="desc"><code class="path">${esc(r.path)}</code>${r.guessed ? ` <span class="badge warn">${esc(t("推测"))}</span>` : ""}</div>` : ""}</div><div class="sz">${size}</div></div>`;
  }).join("");
  h += card("disk-access", esc(t("可访问的目录")), acc);
  return h;
}

// globalDiskData is the GlobalDisk answer for the global Disk and Runtime
// tabs: [data, html to show instead (still loading or failed)].
function globalDiskData() {
  const x = disk && diskKey === "global" ? disk : null;
  if (!x) return [null, `<div class="pad note">${esc(t("正在读取"))}</div>`];
  if (x.error) return [null, `<div class="banner err">${esc(x.error)}</div>`];
  return [x, ""];
}

const refreshRow = (x) => `<div class="btnrow right">${x.running ? `<span class="note"><span class="spin"></span>${esc(t("正在后台统计"))}</span>` : ""}<button class="btn small" data-act="disk-refresh" ${x.running ? "disabled" : ""}>${esc(t("重新计算"))}</button></div>`;

function globalDiskTab() {
  const [x, wait] = globalDiskData();
  if (!x) return wait;
  let h = refreshRow(x);
  let va = `<div class="pad"><div class="kv"><span>${esc(t("总占用"))}</span><span>${sizeOf(x.var_app)} <code class="path">${esc(x.var_app.path)}</code></span></div>`;
  if (x.var_app_error) va += `<div class="note err">${esc(x.var_app_error)}</div>`;
  const sized = (x.apps || []).filter((a) => a.sized && a.installed);
  if (sized.length) va += bars(sized.map((a) => ({ label: a.name || a.id, title: a.id, bytes: a.size.bytes, key: a.key })));
  va += `<div class="note">${esc(t("点击条目查看对应应用的磁盘占用。"))}</div></div>`;
  h += card("gdisk-apps", esc(t("应用数据 (~/.var/app)")), va);

  let left = `<div class="pad note">${esc(t("~/.var/app 中没有对应已安装应用的目录 (所有可见安装中均不存在该 id)。"))}</div>`;
  if ((x.uncertain || []).length) left += `<div class="pad note warn">${esc(t("部分安装不可见 (installations.d), 此处列出的应用可能安装在其中。"))}</div>`;
  if (!x.leftovers.length) left += `<div class="pad note">${esc(t("无残留数据。"))}</div>`;
  left += (x.leftovers || []).map((a) => `<div class="item"><div class="txt"><div class="label"><code>${esc(a.id)}</code></div>
    <div class="desc">${esc(t("最后修改: {0}", fmtDate(a.modified)))}</div></div>
    <div class="sz">${a.sized ? `<b>${esc(fmtBytes(a.size.bytes))}</b>` : sizeOf(x.var_app)}</div>
    <div class="ctl"><button class="btn small" data-opendir="${esc(a.path)}">${esc(t("打开"))}</button><button class="btn small danger" data-diskdel="${esc(a.path)}" data-size="${a.sized ? a.size.bytes : ""}" ${x.management.active ? "" : "disabled"}${offTitle(x.management)}>${esc(t("删除"))}</button></div></div>`).join("");
  if (x.leftovers.length && !x.management.active) left += `<div class="pad">${mgmtNote(x.management)}</div>`;
  h += card("gdisk-left", esc(t("残留数据")), left, x.leftovers.length ? `<span class="badge mod n">${x.leftovers.length}</span>` : "");

  const so = x.stale_overrides || [];
  let ov = `<div class="pad note">${esc(t("用户 override 中对应应用已不在任何可见安装里的文件; 删除不影响其他应用。"))}</div>`;
  if (so.length && (x.uncertain || []).length) ov += `<div class="pad note warn">${esc(t("部分安装不可见 (installations.d), 此处列出的应用可能安装在其中。"))}</div>`;
  if (!so.length) ov += `<div class="pad note">${esc(t("无无用的 override。"))}</div>`;
  ov += so.map((o) => {
    const desc = [];
    if (o.path) desc.push(t("最后修改: {0}", fmtDate(o.modified)));
    if (o.parked) desc.push(t("{0} 条已停用的条目", o.parked.flags.length));
    return `<div class="item"><div class="txt"><div class="label"><code>${esc(o.id)}</code></div>
    <div class="desc">${esc(desc.join(" · "))}</div></div>
    <div class="ctl"><button class="btn small danger" data-ovdel="${esc(o.id)}">${esc(t("删除"))}</button></div></div>`;
  }).join("");
  if (so.length > 1) ov += `<div class="btnrow right"><button class="btn small danger" data-ovdel="*">${esc(t("全部删除"))}</button></div>`;
  h += card("gdisk-overrides", esc(t("无用的 override")), ov, so.length ? `<span class="badge mod n">${so.length}</span>` : "");
  return h;
}

// rtWhy says, in a line, what keeps a runtime installed (as
// `flatpak uninstall --unused` counts it); rtWhyAll lists it all.
const VIA = { pin: "固定", runtime: "运行于此", sdk: "SDK", extension: "扩展", "extra-data": "extra-data" };
function rtWhy(r) {
  if (r.unused) return t("无依赖");
  if (r.unverified) return t("无依赖; pin 设置未核对");
  const by = {};
  for (const n of r.needed || []) (by[n.via] = by[n.via] || []).push(n);
  const parts = [];
  if (r.used_by.length) parts.push(t("{0} 个应用使用", r.used_by.length));
  if (by.sdk) parts.push(t("{0} 项的 SDK", by.sdk.length));
  if (by.extension) parts.push(t("{0} 项的扩展", by.extension.length));
  if (by["extra-data"]) parts.push(t("{0} 项的 extra-data 依赖", by["extra-data"].length));
  if (!parts.length && (r.pins || []).length) parts.push(t("仅因固定而保留"));
  return parts.join(" · ");
}
const rtWhyAll = (r) => (r.needed || []).map((n) => n.via === "pin" ? t("固定: {0}", (r.pins || []).join(", ")) :
  `${t(VIA[n.via] || n.via)}: ${n.ref.replace(/^(app|runtime)\//, "")}${n.installation && n.installation !== r.installation ? ` (${n.installation})` : ""}`).join("\n");

// runtimeTab is the global Runtime tab: every runtime and extension, its
// size and what keeps it; in management mode the unused ones can be
// uninstalled and any can be pinned or unpinned (flatpak pin).
function runtimeTab() {
  const [x, wait] = globalDiskData();
  if (!x) return wait;
  let h = refreshRow(x);
  const act = x.management.active;
  const rts = (x.runtimes || []).map((r) => {
    const pinned = (r.pins || []).length > 0;
    const pinBtn = r.pins_unknown ? "" : `<button class="btn small" data-rtpin="${esc(r.path)}" data-on="${pinned ? "0" : "1"}" ${act ? "" : "disabled"}${offTitle(x.management)}>${esc(pinned ? t("取消固定") : t("固定"))}</button>`;
    const del = r.unused ? `<button class="btn small danger" data-rtdel="${esc(r.path)}" ${act ? "" : "disabled"}${offTitle(x.management)}>${esc(t("卸载"))}</button>` : "";
    return `<div class="item"><div class="txt"><div class="label"><code>${esc(r.ref)}</code>
    ${r.unused ? `<span class="badge warn">${esc(t("未使用"))}</span>` : ""}${r.unverified ? `<span class="badge">${esc(t("未核对"))}</span>` : ""}${pinned ? `<span class="badge" title="${esc((r.pins || []).join("\n"))}">${esc(t("已固定"))}</span>` : ""}${r.extension_of ? `<span class="badge">${esc(t("扩展"))}</span>` : ""}</div>
    <div class="desc" title="${esc(rtWhyAll(r))}">${esc(r.installation)} · ${esc(rtWhy(r))}</div></div>
    <div class="sz">${sizeOf(r)}</div><div class="ctl">${pinBtn}${del}</div></div>`;
  }).join("");
  const unused = (x.runtimes || []).filter((r) => r.unused);
  let rtFoot = "";
  if (unused.length) rtFoot = `<div class="pad btnrow"><button class="btn small danger" data-rtdel="*" ${act ? "" : "disabled"}${offTitle(x.management)}>${esc(t("卸载全部未使用的 runtime ({0})", unused.length))}</button>${mgmtNote(x.management)}</div>`;
  if ((x.runtimes || []).some((r) => r.pins_unknown)) rtFoot += `<div class="pad note">${esc(t("沙箱内读不到 pin 设置: 开启管理模式后向宿主 flatpak 查询, 之前无依赖的 runtime 只标「未核对」。"))}</div>`;
  rtFoot += `<div class="pad note">${esc(t("与 flatpak uninstall --unused 的判定一致: 应用、固定的 runtime 及它们的 runtime、SDK、扩展都算在用。"))}</div>`;
  h += card("gdisk-runtimes", esc(t("Runtime")), (rts || `<div class="pad note">${esc(t("未找到 runtime。"))}</div>`) + rtFoot,
    unused.length ? `<span class="badge mod n">${unused.length}</span>` : "");
  return h;
}

// ---------- remotes ----------
// The global Remotes tab (core.Remotes): every installation's remotes and
// what is installed from each, with a details dialog; in management mode
// remotes are added, deleted, enabled and disabled through the host's
// flatpak. Flathub and FlatPark are listed like the others but never
// deleted or disabled: Parkland needs them.

let rmts = null, rmtSeq = 0;
// What each preset is, in the page's language (by core's known names).
const PRESET_DESC = {
  flathub: { desc: "Flatpak 应用的主要来源, Parkland 的 runtime 也来自这里" },
  flatpark: { desc: "Parkland 的来源, 收录 Flathub 之外的应用" },
  "flathub-beta": { desc: "Flathub 应用的测试版本, 与 Flathub 并用" },
  "gnome-nightly": { desc: "GNOME 应用与 runtime 的每日构建, 不稳定, 面向开发和测试" },
  cosmic: { desc: "System76 的 COSMIC 桌面应用, 部分只在 COSMIC 下好用" },
  appcenter: { desc: "elementary 的应用商店, 收录为 elementary OS 设计的应用" },
  fedora: { desc: "Fedora 打包的应用 (OCI 仓库), 含一些 Flathub 没有的 KDE 应用" },
};
const protectedTip = () => t("Parkland 依赖此软件源 (自身来自 FlatPark, runtime 来自 Flathub), 不能删除或禁用");

async function loadRemotes() {
  const seq = ++rmtSeq;
  let r;
  try { r = await call("Remotes"); } catch (e) { r = { error: String(e.message || e) }; }
  if (seq !== rmtSeq) return;
  rmts = r;
  if (detail && detail.global && gtab === "remote") renderDetail();
}

// offBtn is a button that may be disabled, in a span carrying the reason:
// a disabled button shows no tooltip of its own.
const offBtn = (html, off, why) => (off ? `<span class="tipwrap" title="${esc(why)}">${html.replace("<button ", "<button disabled ")}</span>` : html);

function remoteTab() {
  const x = rmts;
  if (!x) return `<div class="pad note">${esc(t("正在读取"))}</div>`;
  if (x.error) return `<div class="banner err">${esc(x.error)}</div>`;
  const m = x.management, act = m.active, need = t("需要管理模式");
  let h = `<div class="btnrow right">${mgmtNote(m)}${offBtn(`<button class="btn small" data-act="remote-add">${esc(t("添加软件源"))}</button>`, !act, need)}</div>`;
  for (const e of x.errors || []) h += `<div class="banner err">${esc(e)}</div>`;
  for (const inst of x.installations) {
    const rows = x.remotes.map((r, i) => [r, i]).filter(([r]) => r.install_path === inst.path);
    const body = rows.map(([r, i]) => {
      const used = remoteUse(r);
      const lockWhy = r.protected ? protectedTip() : r.partial || !act ? need : "";
      const toggle = r.disabled
        ? offBtn(`<button class="btn small" data-rmon="${i}" data-on="1">${esc(t("启用"))}</button>`, !act || r.partial, need)
        : offBtn(`<button class="btn small" data-rmon="${i}" data-on="0">${esc(t("禁用"))}</button>`, !!lockWhy, lockWhy);
      const del = offBtn(`<button class="btn small danger" data-rmdel="${i}">${esc(t("删除"))}</button>`, !!lockWhy, lockWhy);
      return `<div class="item${r.disabled ? " off" : ""}"><div class="txt"><div class="label">${r.title ? `<b>${esc(r.title)}</b> ` : ""}<code>${esc(r.name)}</code>
        ${r.disabled ? `<span class="badge warn">${esc(t("已禁用"))}</span>` : ""}${r.partial ? `<span class="badge" title="${esc(t("沙箱内读不到这个安装的软件源配置, 只知道已安装内容来自它; 开启管理模式后可看到完整信息。"))}">${esc(t("信息不全"))}</span>` : ""}${r.protected ? `<span class="badge" title="${esc(protectedTip())}">${esc(t("必需"))}</span>` : ""}${(r.options || []).map((o) => `<span class="badge">${esc(o)}</span>`).join("")}</div>
        ${r.comment ? `<div class="desc">${esc(r.comment)}</div>` : ""}
        <div class="desc">${esc(used)}${r.url ? ` · <code class="path">${esc(r.url)}</code>` : ""}</div></div>
        <div class="ctl"><button class="btn small" data-rminfo="${i}">${esc(t("详情"))}</button>${toggle}${del}</div></div>`;
    }).join("");
    h += card("remote-" + inst.path, `${esc(kindLabel(inst.kind))} <span class="note">${esc(inst.name)}</span>`, body || `<div class="pad note">${esc(t("没有软件源。"))}</div>`);
  }
  if ((x.unread || []).length) h += `<div class="pad note">${esc(t("沙箱内读不到这些安装的软件源配置: {0}。这里只列出已安装内容的来源, 开启管理模式后向宿主 flatpak 查询完整列表。", x.unread.join(", ")))}</div>`;
  return h;
}

// remoteUse says what is installed from a remote.
function remoteUse(r) {
  const used = [];
  if (r.apps.length) used.push(t("{0} 个应用", r.apps.length));
  if (r.runtimes) used.push(t("{0} 个 runtime", r.runtimes));
  return used.length ? used.join(" · ") : t("未安装任何内容");
}

// remoteInfo shows everything known of a remote: what it says of itself,
// how flatpak keeps it, and the apps installed from it (each opens its page).
function remoteInfo(i) {
  const r = rmts && rmts.remotes[+i];
  if (!r) return;
  const d = $("#dlg");
  const kv = [];
  const row = (k, v) => { if (v) kv.push(`<span>${esc(k)}</span><span>${v}</span>`); };
  row(t("名称"), `<code>${esc(r.name)}</code>`);
  row("URL", r.url ? `<code class="path">${esc(r.url)}</code>` : "");
  row(t("官网"), r.homepage ? `<a data-rmurl="${esc(r.homepage)}">${esc(r.homepage)}</a>` : "");
  row(t("安装"), `${esc(kindLabel(r.install_kind))} (${esc(r.installation)})`);
  row(t("状态"), esc(r.disabled ? t("已禁用") : t("已启用")) + (r.protected ? ` · <span title="${esc(protectedTip())}">${esc(t("Parkland 依赖, 不能删除或禁用"))}</span>` : ""));
  row(t("优先级"), esc(r.priority || ""));
  row("Collection ID", r.collection ? `<code>${esc(r.collection)}</code>` : "");
  row(t("选项"), esc((r.options || []).join(", ")));
  row(t("已安装"), esc(remoteUse(r)));
  let h = `<h2>${esc(r.title || r.name)}</h2>`;
  if (r.description || r.comment) h += `<p>${esc(r.description || r.comment)}</p>`;
  h += `<div class="kv">${kv.join("")}</div>`;
  if (r.partial) h += `<p class="note">${esc(t("沙箱内读不到这个安装的软件源配置, 只知道已安装内容来自它; 开启管理模式后可看到完整信息。"))}</p>`;
  if (r.apps.length) h += `<div class="rmapps">${r.apps.map((a) => `<button class="chip" data-rmapp="${esc(a.key)}">${esc(a.name)}</button>`).join("")}</div>`;
  h += `<div class="row"><button class="btn primary" data-rmclose>${esc(t("关闭"))}</button></div>`;
  d.innerHTML = h;
  for (const el of d.querySelectorAll("[data-rmclose]")) el.onclick = () => d.close();
  for (const el of d.querySelectorAll("[data-rmurl]")) el.onclick = () => call("Open", el.dataset.rmurl).catch((e) => toast(String(e.message || e), true));
  for (const el of d.querySelectorAll("[data-rmapp]")) el.onclick = () => { d.close(); tab = "perm"; select(el.dataset.rmapp); };
  d.oncancel = null;
  if (!d.open) d.showModal();
}

// remoteAction reports a host command's reply and reads the remotes again.
async function remoteAction(call_, ok, fail) {
  let r;
  try { r = await call_(); } catch (e) { r = { ok: false, error: String(e.message || e) }; }
  if (r.ok) toast(ok);
  else showResults(fail, r);
  await loadRemotes();
  return r.ok;
}

async function deleteRemote(i) {
  const r = rmts && rmts.remotes[+i];
  if (!r || r.protected) return;
  const apps = r.apps.map((a) => a.name);
  let body = `<div class="kv"><span>URL</span><span><code class="path">${esc(r.url || "")}</code></span><span>${esc(t("安装"))}</span><span>${esc(kindLabel(r.install_kind))} (${esc(r.installation)})</span></div>`;
  if (apps.length || r.runtimes) {
    body += `<p class="note warn">${esc(t("从它安装的 {0} 个应用、{1} 个 runtime 会保留, 但不再收到更新; 重新添加同名软件源后恢复。", apps.length, r.runtimes))}</p>`;
    if (apps.length) body += `<pre class="output">${esc(apps.slice(0, 20).join("\n") + (apps.length > 20 ? "\n…" : ""))}</pre>`;
  }
  if (r.install_kind !== "user") body += `<p class="note">${esc(t("系统安装: 宿主将要求管理员认证。"))}</p>`;
  if (!(await ask(t("删除软件源 {0}?", r.title || r.name), body, t("删除")))) return;
  await remoteAction(() => call("DeleteRemote", r.install_path, r.name), t("已删除软件源"), t("删除软件源失败"));
}

async function toggleRemote(i, on) {
  const r = rmts && rmts.remotes[+i];
  if (!r || (!on && r.protected)) return;
  await remoteAction(() => call("SetRemoteEnabled", r.install_path, r.name, on),
    on ? t("已启用软件源") : t("已禁用软件源"), on ? t("启用软件源失败") : t("禁用软件源失败"));
}

// openAddRemote is the add dialog: the installation first (Parkland's own
// at first), then the presets it does not have yet (Flathub and FlatPark
// too: an installation without them cannot install from them) or any
// .flatpakrepo file.
function openAddRemote() {
  const x = rmts;
  if (!x || !x.management.active) return;
  const d = $("#dlg");
  const insts = x.installations;
  const first = insts.find((i) => i.path === x.self_install) || insts.find((i) => i.kind === "user") || insts[0];
  if (!first) return;
  const f = { install: first.path, pick: "", name: "", title: "", location: "" };
  const norm = (u) => (u || "").replace(/\/$/, "");
  const has = (path, p) => x.remotes.some((r) => r.install_path === path && !r.partial && (r.name === p.name || norm(r.url) === norm(p.url)));
  const draw = () => {
    const presets = (x.presets || []).filter((p) => !has(f.install, p)).map((p) => {
      const desc = PRESET_DESC[p.name] ? t(PRESET_DESC[p.name].desc) : "";
      const need = p.name === "flathub" || p.name === "flatpark";
      return `<button class="item preset" data-rpre="${esc(p.name)}" aria-pressed="${f.pick === p.name}">
        <span class="txt"><span class="label"><b>${esc(p.title)}</b> <code>${esc(p.name)}</code>${need ? `<span class="badge" title="${esc(protectedTip())}">${esc(t("必需"))}</span>` : ""}</span><span class="desc">${esc(desc)}</span></span></button>`;
    }).join("") + `<button class="item preset" data-rpre="" aria-pressed="${f.pick === "custom"}">
        <span class="txt"><span class="label"><b>${esc(t("自定义"))}</b></span><span class="desc">${esc(t("任意 .flatpakrepo 文件或仓库地址"))}</span></span></button>`;
    const sel = insts.map((i) => `<option value="${esc(i.path)}" ${i.path === f.install ? "selected" : ""}>${esc(kindLabel(i.kind))} (${esc(i.name)})</option>`).join("");
    const custom = f.pick === "custom";
    d.innerHTML = `<h2>${esc(t("添加软件源"))}</h2>
      <div class="form"><label>${esc(t("安装"))}</label><select data-rf="install">${sel}</select></div>
      <div class="presets">${presets}</div>
      <div class="form">
        ${f.pick ? `<label>${esc(t("名称"))}</label><input data-rf="name" value="${esc(f.name)}" placeholder="my-remote" spellcheck="false">
        <label>${esc(t("标题"))}</label><input data-rf="title" value="${esc(f.title)}" placeholder="${esc(t("可选"))}" spellcheck="false">
        <label>${esc(t("位置"))}</label><input data-rf="location" value="${esc(f.location)}" placeholder="https://…/name.flatpakrepo" spellcheck="false" ${custom ? "" : "readonly"}>` : ""}
      </div>
      ${custom ? `<p class="note">${esc(t("位置填 .flatpakrepo 文件的 URL 或宿主上的路径 (带 GPG 公钥); 也可以是仓库 URL, 但没有公钥时 flatpak 会拒绝。"))}</p>` : ""}
      ${insts.find((i) => i.path === f.install).kind !== "user" ? `<p class="note">${esc(t("系统安装: 宿主将要求管理员认证。"))}</p>` : ""}
      <div class="row"><button class="btn" data-rans="no">${esc(t("取消"))}</button><button class="btn primary" data-rans="yes" ${f.name.trim() && f.location.trim() ? "" : "disabled"}>${esc(t("添加"))}</button></div>`;
    for (const el of d.querySelectorAll("[data-rf]")) {
      el.oninput = el.onchange = () => {
        f[el.dataset.rf] = el.value;
        if (el.tagName === "SELECT") {
          const p = (x.presets || []).find((q) => q.name === f.pick);
          if (p && has(f.install, p)) Object.assign(f, { pick: "", name: "", title: "", location: "" });
          draw();
        } else d.querySelector('[data-rans="yes"]').disabled = !(f.name.trim() && f.location.trim());
      };
    }
    for (const el of d.querySelectorAll("[data-rpre]")) {
      el.onclick = () => {
        const p = x.presets.find((q) => q.name === el.dataset.rpre);
        if (p) Object.assign(f, { pick: p.name, name: p.name, title: p.title, location: p.repo });
        else Object.assign(f, { pick: "custom", name: "", title: "", location: "" });
        draw();
        const first = d.querySelector(p ? '[data-rans="yes"]' : '[data-rf="name"]');
        if (first) first.focus();
      };
    }
    for (const el of d.querySelectorAll('[data-rans="no"]')) el.onclick = () => d.close();
    for (const el of d.querySelectorAll('[data-rans="yes"]')) el.onclick = async () => {
      d.close();
      toast(t("正在添加"));
      await remoteAction(() => call("AddRemote", { install: f.install, name: f.name.trim(), title: f.title.trim(), location: f.location.trim() }),
        t("已添加软件源"), t("添加软件源失败"));
    };
  };
  draw();
  d.oncancel = null;
  if (!d.open) d.showModal();
}

// ---------- uninstall ----------

let uninst = null; // { info, deleteData, running, result }

async function openUninstall() {
  if (!detail || !detail.app) return;
  try {
    uninst = { info: await call("UninstallInfo", detail.key), deleteData: false, deleteOverride: false, deleteSpawn: false, running: false, result: null };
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
    h += `<p>${esc(t("Parkland 无法卸载自身; 请使用软件中心或 flatpak uninstall。"))}</p><div class="row"><button class="btn" data-ans="no">${esc(t("关闭"))}</button></div>`;
    $("#dlg").innerHTML = h;
    return;
  }
  if (u.result) {
    const r = u.result;
    h += `<div class="banner ${r.ok ? "info" : "err"}"><b>${esc(r.ok ? t("已卸载。") : t("卸载失败 (退出码 {0})", r.code))}</b>${r.error && !r.ok ? `<div class="note">${esc(r.error)}</div>` : ""}</div>
      <pre class="output">${esc("$ " + (r.command || []).join(" ") + "\n" + (r.output || ""))}</pre>
      ${r.removed.length ? `<p class="note">${esc(t("已删除:"))}</p><pre class="output">${esc(r.removed.join("\n"))}</pre>` : ""}
      ${r.kept ? `<p class="note">${esc(t("该应用仍在其他安装中, 权限 override 与 flatpark-spawn 配置保留。"))}</p>` : ""}
      ${r.cleanError ? `<p class="note warn">${esc(t("清理配置时出错: {0}", r.cleanError))}</p>` : ""}
      ${r.ok && i.running ? `<p class="note">${esc(t("{0} 仍在运行, 退出后才会完全移除。", i.name))}</p>` : ""}
      <div class="row"><button class="btn primary" data-ans="done">${esc(t("关闭"))}</button></div>`;
    $("#dlg").innerHTML = h;
    return;
  }
  const size = i.data_exists ? (i.data.state === "done" ? fmtBytes(i.data.size.bytes) : i.data.state === "running" ? t("统计中 {0}", fmtBytes(i.data.size.bytes)) : "") : "";
  h += `<label class="check"><input type="checkbox" data-deldata ${u.deleteData ? "checked" : ""} ${i.data_exists ? "" : "disabled"} ${u.running ? "disabled" : ""}>
    <span>${esc(t("删除数据 ({0})", "~/.var/app/" + i.id))}${u.deleteData && i.data_exists ? ` <b class="err">${esc(size)}</b>` : ""}${i.data_exists ? "" : ` <span class="note">${esc(t("(无数据目录)"))}</span>`}</span></label>`;
  if (u.deleteData) h += `<p class="note warn">${esc(t("数据删除后无法恢复, 设置、登录状态和本地文件将全部丢失。"))}</p>`;
  if (i.last) {
    if (i.override) h += `<label class="check"><input type="checkbox" data-delov ${u.deleteOverride ? "checked" : ""} ${u.running ? "disabled" : ""}>
      <span>${esc(t("删除权限 override"))} <span class="note"><code>${esc(i.override)}</code></span></span></label>`;
    if (i.spawn) h += `<label class="check"><input type="checkbox" data-delspawn ${u.deleteSpawn ? "checked" : ""} ${u.running ? "disabled" : ""}>
      <span>${esc(t("删除 flatpark-spawn 配置"))} <span class="note">${esc(spawnKeptDesc(i.spawn).join("; "))}</span></span></label>`;
  } else if (i.override || i.spawn) h += `<p class="note">${esc(t("其他安装或分支中仍有该应用, 权限 override 与 flatpark-spawn 配置保留。"))}</p>`;
  if (i.install_kind === "system") h += `<p class="note">${esc(t("系统安装: 宿主将要求管理员认证。"))}</p>`;
  if (i.running) h += `<p class="note">${esc(t("{0} 正在运行; 可以卸载, 应用退出后才会完全移除。", i.name))}</p>`;
  if (!m.active) {
    h += `<div class="banner"><b>${esc(t("卸载需开启管理模式"))}</b>
      <div class="note">${esc(t("管理模式在 Parkland 自身的 override 中添加 --talk-name=org.freedesktop.Flatpak。开启后, 本应用可在宿主上执行命令。"))}</div>
      ${m.requested ? `<div class="btnrow"><span class="note warn">${esc(t("已开启, 重启 Parkland 后生效。"))}</span><button class="btn small" data-act="restart">${esc(t("立即重启"))}</button></div>`
        : `<div class="btnrow"><button class="btn small" data-mgmt="on">${esc(t("开启管理模式"))}</button></div>`}</div>`;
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
  try { r = await call("Uninstall", u.info.key, { delete_data: u.deleteData, delete_override: u.deleteOverride, delete_spawn: u.deleteSpawn }); } catch (e) { r = { error: String(e.message || e), code: -1 }; }
  u.running = false;
  u.result = { ok: !!r.ok, code: r.code ?? -1, output: r.output || "", command: r.command || [], error: r.error || "",
    removed: r.removed || [], cleanError: r.clean_error || "", kept: !!r.kept };
  if (r.list) {
    apps = r.list;
    listChanged();
    icons.delete(u.info.key);
    renderList();
    if (r.ok && r.next !== u.info.key) u.next = r.next || "global";
  }
  renderUninstall();
}

// setMgmt turns the management mode on or off after asking, then
// restarts Parkland: the mode is a permission of Parkland's own sandbox,
// fixed when it starts.
async function setMgmt(on) {
  if (uninst) { uninst = null; $("#dlg").close(); }
  const body = on
    ? `<p>${esc(t("管理模式在 Parkland 自身的 override 中添加 --talk-name=org.freedesktop.Flatpak。开启后, 本应用可在宿主上执行命令。"))}</p><p>${esc(t("用于卸载应用、删除数据与残留、卸载未使用的 runtime。可随时在设置中关闭。"))}</p>`
    : `<p>${esc(t("关闭后 Parkland 不能再在宿主上执行命令, 卸载应用、删除数据与残留、卸载未使用的 runtime 都将不可用。"))}</p>`;
  const ok = await ask(on ? t("开启管理模式?") : t("关闭管理模式?"),
    body + `<p class="note">${esc(t("权限在启动时确定, 确认后 Parkland 将自动重启。"))}</p>`, on ? t("开启并重启") : t("关闭并重启"));
  if (!ok) return;
  let r;
  try { r = await call("SetManagement", on, (await call("Management")).revision); } catch (e) { toast(String(e.message || e), true); return; }
  mgmt = r.management;
  if (r.error) {
    toast(r.conflict ? t("文件已被外部修改并重新加载, 本次修改未写入。") : r.error, true);
    return mgmtChanged();
  }
  return restart();
}

// restart starts a new Parkland on the shown page and closes this one.
async function restart() {
  try {
    await call("Restart", sel === INTRO ? "" : sel || "");
    toast(t("正在重启 Parkland"));
  } catch (e) {
    toast(t("无法自动重启 ({0}), 请手动重启 Parkland。", String(e.message || e)), true);
    mgmtChanged();
  }
}

// mgmtChanged draws again what shows the management mode.
function mgmtChanged() {
  if (sel === SETTINGS) renderSettings();
  else if (detail && diskShown()) loadDisk(false);
  else if (detail && currentTab() === "remote") loadRemotes();
}

// ---------- delete (Disk tabs, management mode) ----------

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
    ? `<p><code class="path">${esc(path + "/cache")}</code>${sz}</p><p class="note">${esc(t("缓存将在应用下次启动时重新生成。若应用正在运行, 请先退出。"))}</p>`
    : `<p><code class="path">${esc(path)}</code>${sz}</p><p class="note warn">${esc(t("数据删除后无法恢复, 设置、登录状态和本地文件将全部丢失。"))}</p><p class="note">${esc(t("若应用正在运行, 请先退出。"))}</p>`;
  if (!(await ask(cacheOnly ? t("清空 {0} 的缓存?", id) : t("删除 {0} 的数据?", id), body, cacheOnly ? t("清空缓存") : t("删除数据")))) return;
  let r;
  try { r = await call("DeleteData", path, cacheOnly); } catch (e) { r = { ok: false, error: String(e.message || e) }; }
  if (r.ok) toast(cacheOnly ? t("已清空缓存") : t("已删除数据"));
  else showResults(cacheOnly ? t("清空缓存失败") : t("删除数据失败"), r);
  loadDisk(true);
}

// deleteOverrides deletes stale user overrides ("*": all listed),
// showing what each one held first.
async function deleteOverrides(which) {
  const all = (disk && disk.stale_overrides) || [];
  const rows = which === "*" ? all : all.filter((o) => o.id === which);
  if (!rows.length) return;
  const body = rows.map((o) => (o.path ? `<div><code class="path">${esc(o.path)}</code></div><pre class="output">${esc(o.content.trim() || t("(空文件)"))}</pre>` : "") +
    (o.parked ? `<div><code class="path">${esc(o.parked.path)}</code> ${esc(t("(已停用的条目)"))}</div><pre class="output">${esc(o.parked.flags.join("\n"))}</pre>` : "")).join("") +
    `<p class="note">${esc(t("重新安装这些应用时将使用默认权限。"))}</p>`;
  if (!(await ask(rows.length === 1 ? t("删除 {0} 的 override?", rows[0].id) : t("删除 {0} 个无用的 override?", rows.length), body, t("删除")))) return;
  let r;
  try { r = await call("DeleteStaleOverrides", rows.flatMap((o) => [o.path, o.parked && o.parked.path].filter(Boolean))); } catch (e) { r = { ok: false, error: String(e.message || e) }; }
  if (r.ok) toast(t("已删除 override"));
  else showResults(t("删除 override 失败"), r);
  loadDisk(false);
}

async function removeRuntimes(which) {
  const all = (disk && disk.runtimes) || [];
  const rows = which === "*" ? all.filter((r) => r.unused) : all.filter((r) => r.path === which);
  if (!rows.length) return;
  const sys = rows.some((r) => r.installation !== "user");
  const body = `${rows.map((r) => `<div><code>${esc(r.ref)}</code> <span class="note">${esc(r.installation)}${r.state === "done" ? " · " + esc(fmtBytes(r.size.bytes)) : ""}</span></div>`).join("")}
    <p class="note">${esc(t("flatpak uninstall --unused 同样会卸载这些 runtime; 卸载前还将向宿主 flatpak 确认它们未被固定, 不可见的安装中也无应用使用。"))}</p>${sys ? `<p class="note">${esc(t("系统安装: 宿主将要求管理员认证。"))}</p>` : ""}`;
  if (!(await ask(rows.length === 1 ? t("卸载 {0}?", rows[0].ref) : t("卸载 {0} 个未使用的 runtime?", rows.length), body, t("卸载")))) return;
  toast(t("正在卸载"));
  let r;
  try { r = await call("RemoveRuntimes", rows.map((x) => x.path)); } catch (e) { r = { ok: false, error: String(e.message || e) }; }
  if (r.ok) toast(t("已卸载。"));
  else showResults(t("卸载失败"), r);
  loadDisk(true);
}

// pinRuntime pins a runtime (flatpak pin) or removes the patterns that
// pin it; a glob that also pins other runtimes is confirmed first.
async function pinRuntime(path, on) {
  const all = (disk && disk.runtimes) || [];
  const r = all.find((x) => x.path === path);
  if (!r) return;
  if (!on) {
    const pats = r.pins || [];
    const others = all.filter((x) => x !== r && x.installation === r.installation && (x.pins || []).some((p) => pats.includes(p)));
    if (others.length) {
      const body = `<p>${esc(t("将删除这些固定规则:"))}</p>${pats.map((p) => `<div><code>${esc(p)}</code></div>`).join("")}
        <p>${esc(t("它们同时固定了:"))}</p>${others.map((x) => `<div><code>${esc(x.ref)}</code></div>`).join("")}`;
      if (!(await ask(t("取消固定 {0}?", r.ref), body, t("取消固定")))) return;
    }
  }
  let res;
  try { res = await call("PinRuntime", path, on); } catch (e) { res = { ok: false, error: String(e.message || e) }; }
  if (res.ok) toast(on ? t("已固定") : t("已取消固定"));
  else showResults(on ? t("固定失败") : t("取消固定失败"), res);
  loadDisk(true);
}

// ---------- intro ----------

function renderIntro() {
  const zh = getLang() !== "en";
  setTopTitle(`<b>${esc(t("欢迎使用 Parkland"))}</b>`);
  const btn = introBack ? `<button class="btn primary" data-act="intro-back">${esc(introBack === SETTINGS ? t("返回设置") : t("返回"))}</button>`
    : `<button class="btn primary" data-act="intro-done">${esc(t("开始使用"))}</button>`;
  $("#main").innerHTML = `<div class="page intro"><div class="ihead"><h1>${esc(t("欢迎使用 Parkland"))}</h1>${btn}</div>
  <p>${esc(t("Parkland 管理所有已安装应用的权限, 不限来源 (Flathub、FlatPark、其他 remote、本地安装包)。改动即时写入用户级 override, 格式与 flatpak override 完全一致, 应用下次启动时生效。"))}</p>
  <h2>${esc(t("权限分级"))}</h2>
  <div class="spectrum">
    <div><b>${esc(t("沙箱内"))}</b>${esc(t("仅访问自身数据目录; 通过门户 (文件选择、打开链接) 逐次授权。"))}</div>
    <div><b>${esc(t("特定资源"))}</b>${esc(t("网络、声音、GPU、指定文件夹 (如下载)。范围明确, 通常可放心授予。"))}</div>
    <div><b>${esc(t("广泛资源"))}</b>${esc(t("整个主目录、所有设备、X11。可读取大量数据, 但仍处于沙箱内。"))}</div>
    <div class="out"><b>${esc(t("离开沙箱"))}</b>${esc(t("talk-name org.freedesktop.Flatpak、整个会话总线、写入 override 的权限, 以及可写的主目录 (可篡改 shell 启动脚本)。"))}</div>
  </div>
  <h2>${esc(t("哪些权限会离开沙箱"))}</h2>
  <ul>
    <li>${esc(t("可在宿主上执行命令的权限: --talk-name=org.freedesktop.Flatpak (flatpark-spawn 的开关会写入它) 与 --socket=session-bus。获得这些权限后, 应用内的任何代码 (包括插件) 均可以你的身份执行任意操作。"))}</li>
    <li>${esc(t("修改 override 的权限: 本应用 (与 Flatseal 相同) 可写入用户级 override, 因此能为任何应用 (包括自身) 开放全部权限。"))}</li>
    <li>${esc(t("flatpark-spawn 的级别 (explicit 至 full) 仅决定正常运行时有多少操作落到宿主上; 只有关闭开关才构成安全边界。"))}</li>
  </ul>
  <h2>${esc(t("使用方式"))}</h2>
  <ul>
    <li>${esc(t("每项均标注来源: manifest (打包者提供)、系统、用户添加、用户收回; 「与 manifest 不同」表示存在用户配置。"))}</li>
    <li>${esc(t("「恢复默认」删除该应用的用户 override;「全局设置」修改所有应用共用的 override。"))}</li>
    <li>${esc(t("若通过 flatpak override 或其他工具修改了文件, 切回窗口时将重新加载, 以磁盘内容为准。"))}</li>
  </ul>
  <h2>${esc(t("文档"))}</h2>
  <ul>
    <li><a data-open="override">${esc(t("flatpak override 与常见场景"))}</a></li>
    <li><a data-open="store">${esc(t("门户权限 (permission store)"))}</a></li>
    <li><a data-open="spawn">${esc(t("flatpark-spawn 的级别"))}</a></li>
    <li><a data-open="trust">${esc(t("信任与安全"))}</a></li>
  </ul>
  </div>`;
  void zh;
}

// ---------- settings ----------
// Parkland's own settings: language, theme, the management mode, help and
// what Parkland is. Language and theme are kept in settings.json
// (gui.Prefs); the management mode in Parkland's own override.

function prefSeg(name, cur, opts) {
  return `<div class="seg" role="group">${opts.map(([v, label]) =>
    `<button data-pref="${name}" data-value="${v}" aria-pressed="${cur === v}">${esc(label)}</button>`).join("")}</div>`;
}
const setItem = (label, desc, ctl = "") => `<div class="item"><div class="txt"><div class="label">${esc(label)}</div>${desc ? `<div class="desc">${desc}</div>` : ""}</div>${ctl ? `<div class="ctl">${ctl}</div>` : ""}</div>`;
const setCard = (title, body) => `<section class="card"><h2>${esc(title)}</h2><div class="body">${body}</div></section>`;

function renderSettings() {
  setTopTitle(`<img class="ico small" src="logo.svg" alt=""><b>${esc(t("Parkland 设置"))}</b>`);
  const p = env.prefs || {}, en = getLang() === "en";
  let h = `<div class="page settings"><div class="head"><img class="ico" src="logo.svg" alt=""><div class="grow"><h1>${esc(t("Parkland 设置"))}</h1>
    <div class="meta">${esc(t("Parkland 自身的设置, 不影响任何应用的权限。"))}</div></div></div>`;

  h += setCard(t("外观"),
    setItem(t("语言"), "", `<select data-prefsel="lang">${[["", t("跟随系统")], ["zh", "中文"], ["en", "English"]].map(([v, label]) =>
      `<option value="${v}" ${(p.lang || "") === v ? "selected" : ""}>${esc(label)}</option>`).join("")}</select>`) +
    setItem(t("主题"), "", prefSeg("theme", p.theme || "", [["", t("跟随系统")], ["light", t("浅色")], ["dark", t("深色")]])));

  const m = mgmt;
  let mg;
  if (m && !m.in_sandbox) {
    mg = setItem(t("管理模式"), esc(t("Parkland 未在 Flatpak 沙箱中运行, 可直接在宿主上执行命令, 不需要管理模式。")));
  } else {
    const desc = esc(m && m.active ? t("已开启: Parkland 可在宿主上执行命令, 用于卸载应用、删除数据与残留、卸载未使用的 runtime。")
      : t("开启后 Parkland 可在宿主上执行命令, 用于卸载应用、删除数据与残留、卸载未使用的 runtime。")) +
      (m && m.restart ? `<div class="btnrow"><span class="note warn">${esc(m.requested ? t("已开启, 重启 Parkland 后生效。") : t("已关闭, 重启 Parkland 后生效。"))}</span><button class="btn small" data-act="restart">${esc(t("立即重启"))}</button></div>` : "");
    const sw = `<label class="switch"><input type="checkbox" data-mgmtsw ${m && m.requested ? "checked" : ""} ${m ? "" : "disabled"}><span></span></label>`;
    mg = setItem(t("管理模式"), desc, sw);
  }
  h += setCard(t("高级"), mg);

  const doc = (k, label) => `<button class="btn small" data-open="${k}">${esc(label)}</button>`;
  h += setCard(t("帮助"),
    setItem(t("使用说明"), esc(t("权限分级、哪些权限会离开沙箱, 以及 Parkland 的使用方式。")), `<button class="btn small" data-act="intro">${esc(t("打开"))}</button>`) +
    setItem(t("文档"), `<div class="btnrow">${doc("override", t("flatpak override 与常见场景"))}${doc("store", t("门户权限 (permission store)"))}${doc("spawn", t("flatpark-spawn 的级别"))}${doc("trust", t("信任与安全"))}</div>`));

  const kv = [[t("版本"), `<code>${esc(env.version)}</code>`], ["flatpak", `<code>${esc(env.flatpak_version || "?")}</code>`], [t("许可证"), "<code>MIT</code>"]];
  const site = SITE[en ? "en" : "zh"];
  h += setCard(t("关于"), `<div class="pad"><div class="kv">${kv.map(([k, v]) => `<span>${esc(k)}</span><span>${v}</span>`).join("")}</div>
    <div class="btnrow"><button class="btn small" data-url="${esc(site)}" title="${esc(site)}">${esc(t("官网"))}</button>
    <button class="btn small" data-url="${REPO}" title="${REPO}">${esc(t("源代码"))}</button>
    <button class="btn small" data-url="${REPO}/issues" title="${REPO}/issues">${esc(t("问题反馈"))}</button></div></div>`);
  const main = $("#main"), scroll = main.scrollTop;
  main.innerHTML = h + `</div>`;
  main.scrollTop = scroll;
}

// applyTheme puts the chosen theme on the page ("" follows the system).
function applyTheme() {
  const th = (env.prefs || {}).theme || "";
  if (th) document.documentElement.dataset.theme = th;
  else delete document.documentElement.dataset.theme;
}

// setPref saves one setting and redraws what it changes.
async function setPref(name, value) {
  const prefs = { ...(env.prefs || {}), [name]: value };
  let e;
  try { e = await call("SetPrefs", prefs); } catch (err) { toast(String(err.message || err), true); return; }
  env.prefs = e.prefs; env.lang = e.lang; env.system_lang = e.system_lang;
  applyTheme();
  if (getLang() !== env.lang) {
    setLang(env.lang);
    chrome();
    renderFilters();
    renderList();
  }
  if (sel === SETTINGS) renderSettings();
}

// reload reads the app list and the shown page again; the button turns
// while it does.
async function reload() {
  const b = $("#reload-btn");
  if (b.classList.contains("busy")) return;
  b.classList.add("busy");
  const at = Date.now();
  try {
    await refocus();
    if (sel === SETTINGS) await select(SETTINGS);
    else if (sel && sel !== INTRO) await select(sel);
  } finally {
    setTimeout(() => b.classList.remove("busy"), Math.max(0, 500 - (Date.now() - at)));
  }
}

// ---------- actions ----------

// apply makes one edit. undoMsg (a global layer edit) is shown with an
// "undo" once it is written, and the list is read again: a global change
// can change every app's row.
async function apply(edit, undoMsg) {
  if (!detail || busy) return;
  busy = true;
  edit.revision = detail.revision;
  let ok = false;
  try {
    const r = await call("Apply", detail.key, edit);
    if (r.detail) detail = r.detail;
    ok = !r.error;
    if (ok) edited.add(detail.key);
    if (r.conflict) toast(t("文件已被外部修改并重新加载, 本次修改未写入。"), true);
    else if (r.error) toast(t("修改失败: {0}", r.error), true);
  } catch (e) {
    toast(String(e.message || e), true);
  } finally {
    busy = false;
  }
  if (ok && undoMsg) {
    toastUndo(undoMsg);
    await refocus();
  }
  patchRow();
  renderDetail();
}

// toastUndo is a toast with an "undo" for the last global change; it stays
// longer and takes clicks.
function toastUndo(msg) {
  const el = $("#toast");
  el.innerHTML = `${esc(msg)} <button class="btn small" data-act="undo-global">${esc(t("撤销"))}</button>`;
  el.className = "show undo";
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (el.className = ""), 8000);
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
    if (r.conflict) toast(t("文件已被外部修改并重新加载, 本次修改未写入。"), true);
    else if (r.below) toast(t("该组权限由下层 (manifest、系统级或全局 override) 提供, 无法在此关闭。"), true);
    else if (r.error) toast(t("修改失败: {0}", r.error), true);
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
    listChanged();
    renderList();
  }
}

// launch starts the shown app on the host (management mode).
async function launch() {
  if (!detail || !detail.app) return;
  const name = detail.app.name;
  try { await call("Launch", detail.key); toast(t("已启动 {0}", name)); } catch (e) {
    let msg = String(e.message || e);
    const g = detail.global_denied || [];
    if (g.length) msg += "\n" + t("全局设置拒绝了此应用的 {0}, 可能是原因; 可在页面顶部为它放开。", g.map(refName).join(", "));
    toast(msg, true);
  }
}

// restartApp forces the shown app closed and starts it again, once the
// user confirms that unsaved work may be lost.
async function restartApp() {
  if (!detail || !detail.app) return;
  const key = detail.key, name = detail.app.name;
  const ok = await ask(t("重启 {0}?", name),
    `<p>${esc(t("将强制关闭 {0} 的所有窗口并重新启动, 未保存的数据可能丢失。", name))}</p><p class="note">${esc(t("更稳妥的做法是在应用内正常退出, 再重新打开。"))}</p>`,
    t("强制重启"));
  if (!ok) return;
  busy = true;
  if (detail && detail.key === key) renderDetail();
  try {
    await call("RestartApp", key);
    edited.delete(key);
    restarted.add(key);
    toast(t("已重启 {0}", name));
  } catch (e) {
    toast(String(e.message || e), true);
  } finally {
    busy = false;
  }
  if (sel === key) await select(key);
}

async function reset() {
  if (!detail) return;
  const r = await call("Reset", detail.key);
  if (r.detail) detail = r.detail;
  if (!r.error) edited.add(detail.key);
  const kept = (r.detail && r.detail.self_kept) || [];
  if (r.error) toast(r.error, true);
  else if (kept.length) toast(t("已恢复默认; 为了不把 Parkland 锁在外面, 保留了被全局拒绝的 {0}。", kept.map(refName).join(", ")));
  else toast(t("已恢复默认"));
  if (detail && detail.global) await refocus();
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

// askSpawn is the question before switching flatpark-spawn on, prefilled
// with the packager's suggestion (level, and names to add) when the app's
// metainfo makes one. pv is PreviewSpawn's answer for the level it starts
// at. Resolves {level, add: [[list, name]…]} or null.
function askSpawn(name, pv, p) {
  const s = p.suggested || {};
  const have = new Set([...(p.forward || []), ...(p.local || []), ...(p.shims || [])].filter((n) => !n.removed).map((n) => n.name));
  const names = [];
  for (const list of ["forward", "local", "shims"]) for (const n of s[list] || []) if (!have.has(n)) names.push([list, n]);
  return new Promise((resolve) => {
    const d = $("#dlg");
    const opts = p.levels.map((l) => `<option value="${l.id}" ${l.id === pv.level ? "selected" : ""}>${l.id}${l.id === s.level ? " · " + t("建议") : ""}</option>`).join("");
    const exposes = (id) => L((p.levels.find((l) => l.id === id) || {}).exposes || {});
    const writes = () => t("Parkland 将在 {0} 的用户 override 中写入一组条目 (payload 只读挂载、LD_PRELOAD 等环境变量{1}); 关闭开关即删除这些条目。", name,
      pv.talk ? t("、--talk-name=org.freedesktop.Flatpak") : "");
    const full = () => t("full 还会写入 --filesystem=home 与 --filesystem=/tmp (已有的不重复写): 应用能读写你主目录里的所有文件。");
    d.innerHTML = `<h2>${esc(t("为 {0} 开启 flatpark-spawn?", name))}</h2>
      <p class="note warn">${SPAWN_EXPERIMENTAL()}</p>
      <p>${esc(SPAWN_RISK())}</p>
      <p>${esc(writes())}</p>
      <label class="check">${esc(t("级别"))} <select data-dlglevel>${opts}</select></label>
      <p class="note" data-dlgexp>${esc(exposes(pv.level))}</p>
      <p class="note warn" data-dlgfull ${pv.level === "full" ? "" : "hidden"}>${esc(full())}</p>
      ${s.note ? `<p class="note">${esc(t("打包者建议"))}: ${esc(L(s.note))}</p>` : ""}
      ${names.length ? `<label class="check"><input type="checkbox" data-dlgnames checked><span>${esc(t("同时添加建议的名单: {0}", names.map(([l, n]) => l + " " + n).join(", ")))}</span></label>` : ""}
      <p class="note">${esc(t("重启 {0} 后生效。", name))}</p>
      <div class="row"><button class="btn" data-ans="no">${esc(t("取消"))}</button><button class="btn primary" data-ans="yes">${esc(t("开启, 级别 {0}", pv.level))}</button></div>`;
    const sel = d.querySelector("[data-dlglevel]"), yes = d.querySelector('[data-ans="yes"]');
    sel.onchange = () => {
      yes.textContent = t("开启, 级别 {0}", sel.value);
      d.querySelector("[data-dlgexp]").textContent = exposes(sel.value);
      d.querySelector("[data-dlgfull]").hidden = sel.value !== "full";
    };
    const done = (v) => { d.close(); resolve(v); };
    d.querySelector('[data-ans="no"]').onclick = () => done(null);
    yes.onclick = () => { const cb = d.querySelector("[data-dlgnames]"); done({ level: sel.value, add: cb && cb.checked ? names : [] }); };
    d.oncancel = () => resolve(null);
    d.showModal();
    d.querySelector('[data-ans="no"]').focus();
  });
}

const SPAWN_ERR = {
  conflict: () => t("config.yaml 或 override 已被外部修改并重新加载, 本次修改未写入。"),
  layout: () => t("此处写法无法自动修改, 请手动编辑 config.yaml。"),
  invalid: () => t("config.yaml 存在错误, 无法修改; 请先修正文件。"),
  "no-payload": () => t("此 Parkland 未携带 flatpark-spawn, 本机也没有已部署的版本, 无法开启。"),
};

// spawnConfirm asks before a change that exposes more than the switch
// already did: full's host files, default full, switching every app off.
async function spawnConfirm(e, key, name) {
  if (detail.app && e.op === "level" && e.level === "full") {
    let pv;
    try { pv = await call("PreviewSpawn", key, e); } catch (err) { toast(String(err.message || err), true); return false; }
    if (!(pv.fs || []).length) return true;
    return ask(t("将 {0} 调到 full?", name), `<p>${esc(t("full 让应用像装在宿主上一样: 宿主命令优先, 并写入 {0}, 应用能读写你主目录里的所有文件 (以及 /tmp)。", pv.fs.map((x) => "--filesystem=" + x).join("、")))}</p>
      <p class="note">${esc(t("调离 full 时这些条目会被删除。重启 {0} 后生效。", name))}</p>`, t("调到 full"));
  }
  if (!detail.app && e.op === "level" && e.level === "full") {
    return ask(t("将 default 设为 full?"), `<p>${esc(t("所有已开启且未单独设置级别的应用都会调到 full, 并写入 --filesystem=home 与 --filesystem=/tmp。"))}</p>`, t("设为 full"));
  }
  if (e.op === "delete-unused") {
    const rows = (detail.spawn.unused || []).filter((u) => e.name === "*" || u.id === e.name);
    if (!rows.length) return false;
    const body = rows.map((u) => `<div><code>${esc(u.id)}</code></div><ul>${spawnKeptDesc(u).map((x) => `<li>${esc(x)}</li>`).join("")}</ul>`).join("") +
      `<p class="note">${esc(t("重新安装并开启 flatpark-spawn 时将使用全局设置。"))}</p>`;
    return ask(rows.length === 1 ? t("删除 {0} 的 flatpark-spawn 配置?", rows[0].id) : t("删除 {0} 个应用的 flatpark-spawn 配置?", rows.length), body, t("删除"));
  }
  if (e.op === "off-all") {
    const n = (detail.spawn.enabled || []).length;
    return ask(t("为全部 {0} 个应用关闭 flatpark-spawn?", n), `<p>${esc(t("删除这些应用 override 中的开关条目及其在 ROOT 下的目录; config.yaml 中的设置保留, 再开启时仍在。重启这些应用后生效。"))}</p>`, t("全部关闭"));
  }
  return true;
}

// spawnSet makes a change of the flatpark-spawn panel. Switching on asks
// first (that, not the level, is what leaves the sandbox), and so do the
// changes spawnConfirm names.
async function spawnSet(e) {
  if (!detail || !detail.spawn || busy) return;
  e.stamp = detail.spawn.stamp;
  e.revision = detail.revision || "";
  const key = detail.key, name = detail.app ? detail.app.name : "";
  let extra = [];
  if (detail.app && e.op === "on") {
    let pv;
    try { pv = await call("PreviewSpawn", key, e); } catch (err) { toast(String(err.message || err), true); return; }
    const got = await askSpawn(name, pv, detail.spawn);
    if (!got) return;
    e.level = got.level;
    extra = got.add;
  } else if (!(await spawnConfirm(e, key, name))) return;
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
  if (r.error) {
    const text = SPAWN_ERR[r.code] ? SPAWN_ERR[r.code]() : t("修改失败: {0}", r.error);
    spawnMsg = { err: true, lines: [{ text }] };
    toast(text, true);
  } else if (r.effect) {
    spawnMsg = { err: false, lines: effectLines(r.effect, name) };
  }
  // The packager's suggested names, when the confirmation asked for them.
  for (const [list, n] of r.error ? [] : extra) {
    try { r = await call("SetSpawn", key, { op: "add", list, name: n, stamp: r.detail.spawn.stamp, revision: r.detail.revision || "" }); } catch { break; }
    if (r.detail && sel === key) detail = r.detail;
    if (r.error) { toast(t("修改失败: {0}", r.error), true); break; }
  }
  // The "takes effect on restart" banner and its restart button.
  if (!r.error && detail.app) edited.add(key);
  // The list's level tags and warnings: a change of the global settings
  // can change every row.
  try { apps = await call("List"); listChanged(); } catch { /* keep the old list */ }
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
  const key = sel && sel !== INTRO && sel !== SETTINGS ? sel : "";
  let r;
  try { r = await call("Focus", key); } catch { return; }
  apps = r.list || [];
  listChanged();
  if (r.detail) {
    detail = r.detail;
    renderDetail();
    toast(t("文件已被外部修改, 已重新加载"));
  }
  if (detail && diskShown()) loadDisk(true);
  if (key && key !== "global" && !apps.some((a) => a.key === key)) {
    toast(t("该应用已被卸载"));
    sel = null;
    detail = null;
    $("#main").innerHTML = "";
  }
  renderList();
}

// ---------- events ----------

document.addEventListener("click", async (ev) => {
  const el = ev.target.closest("[data-key],[data-act],[data-open],[data-portal],[data-revert],[data-revoke],[data-park],[data-unpark],[data-forget],[data-spawnlevel],[data-spawnop],[data-fold],[data-nav],[data-only],[data-tab],[data-fopen],[data-fclear],[data-uncond],[data-adv],[data-fbatch],[data-pfilter],[data-help],[data-measure],[data-opendir],[data-url],[data-diskapp],[data-mgmt],[data-diskdel],[data-ovdel],[data-rtdel],[data-rtpin],[data-rmdel],[data-rmon],[data-rminfo],[data-ans],[data-layer],[data-exempt],[data-pref],[data-exptool],#global-btn,#reload-btn,#settings-btn");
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
    if (diskShown()) loadDisk(true);
    if (currentTab() === "export") loadExport();
  if (currentTab() === "remote") loadRemotes();
    return;
  }
  if (d.exptool) {
    if (el.disabled) return;
    expOpts.rpak = d.exptool === "rpak";
    return loadExport();
  }
  if (d.act === "exp-copy" || d.act === "exp-save" || d.act === "exp-pick") return exportAct(d.act);
  if (d.fopen !== undefined) { filterOpen = !filterOpen; renderFilters(); renderList(); return; }
  if (d.fclear !== undefined) { filter.conds = []; filter.any = false; renderFilters(); renderList(); return; }
  if (d.uncond !== undefined) { filter.conds.splice(+d.uncond, 1); renderFilters(); renderList(); return; }
  if (d.adv !== undefined) return openAdv();
  if (d.fbatch !== undefined) return openAdv(true);
  if (d.pfilter) return setPermFilter(d.pfilter, d.want || "has");
  if (d.help) { openHelp.has(d.help) ? openHelp.delete(d.help) : openHelp.add(d.help); renderDetail(); return; }
  if (d.measure) {
    try { disk = await call("DiskMeasure", detail.key, d.measure); } catch (e) { toast(String(e.message || e), true); }
    return loadDisk(false);
  }
  if (d.opendir) return call("OpenDir", d.opendir).catch((e) => toast(t("无法打开: {0}", String(e.message || e)), true));
  if (d.url) return call("Open", d.url).catch((e) => toast(String(e.message || e), true));
  if (d.diskapp) { tab = "disk"; return select(d.diskapp); }
  if (d.mgmt) return setMgmt(d.mgmt === "on");
  if (d.diskdel) return deleteData(d.diskdel, d.cache === "1", d.size);
  if (d.ovdel) return deleteOverrides(d.ovdel);
  if (d.rtdel) return removeRuntimes(d.rtdel);
  if (d.rtpin) return pinRuntime(d.rtpin, d.on === "1");
  if (d.rmdel) return deleteRemote(d.rmdel);
  if (d.rminfo) return remoteInfo(d.rminfo);
  if (d.rmon) return toggleRemote(d.rmon, d.on === "1");
  if (d.act === "remote-add") return openAddRemote();
  if (el.id === "global-btn") return select("global");
  if (el.id === "reload-btn") return reload();
  if (el.id === "settings-btn") return select(SETTINGS);
  if (d.pref && el.getAttribute("aria-pressed") !== "true") return setPref(d.pref, d.value);
  if (d.act === "intro") return select(INTRO);
  if (d.act === "restart") return restart();
  if (d.key) { if (d.tabto) tab = d.tabto; return select(d.key); }
  if (d.fold) { folded.has(d.fold) ? folded.delete(d.fold) : folded.add(d.fold); renderDetail(); return; }
  if (d.only !== undefined) { onlyChanged = !onlyChanged; renderDetail(); return; }
  if (d.nav) {
    if (folded.delete(d.nav)) renderDetail();
    const s = document.getElementById("sec-" + d.nav);
    if (s) s.scrollIntoView({ behavior: "smooth", block: "start" });
    return;
  }
  if (d.open) return call("Open", DOCS[d.open][getLang() === "en" ? "en" : "zh"]).catch((e) => toast(String(e.message || e), true));
  if (d.act === "undo-global") {
    $("#toast").className = "";
    return globalCall("UndoGlobal", [], t("已撤销"), false);
  }
  if (d.act === "clear-denies" && detail && detail.global) {
    const s = detail.summary || {};
    if (!(await ask(t("清除所有全局拒绝?"), `<p>${esc(t("删除全局 override 中的 {0} 项拒绝, 受影响的 {1} 个应用恢复各自的权限; 全局中的其他设置保留。", s.denied, s.affected))}</p>`, t("清除")))) return;
    return globalCall("ClearGlobalDenies", [detail.revision], t("已清除所有全局拒绝"), true);
  }
  if (d.act === "recover-global" && detail && detail.global) return globalCall("RecoverGlobal", [detail.revision], t("已将损坏的全局 override 改名备份"), false);
  if (d.layer !== undefined && el.tagName === "BUTTON") {
    if (el.getAttribute("aria-pressed") === "true") return;
    const row = (detail.groups || []).flatMap((g) => g.rows).find((r) => r.entry === d.layer);
    const label = d.name || (row ? L(row.label) : d.layer);
    return layerEdit({ entry: d.layer, name: d.name, value: d.value, label });
  }
  if (d.exempt !== undefined && el.tagName === "BUTTON") return exempt(d.exempt ? [{ entry: d.exempt, name: d.name || "" }] : []);
  if (d.act === "reset") return reset();
  if (d.act === "uninstall") return openUninstall();
  if (d.act === "launch") return launch();
  if (d.act === "restart-app") return restartApp();
  if (d.act === "disk-refresh") {
    try { await call("DiskRefresh", detail.key); } catch (e) { toast(String(e.message || e), true); }
    return loadDisk(false);
  }
  if (d.act === "appstream" && detail && detail.app) return call("Open", "appstream:" + detail.app.id).catch((e) => toast(String(e.message || e), true));
  if (d.act === "intro-back") return select(introBack || SETTINGS);
  if (d.act === "intro-done") { await call("IntroSeen"); env.intro_seen = true; const first = shown()[0]; return first ? select(first.key) : select("global"); }
  if (d.portal !== undefined && el.tagName === "BUTTON") return setPortal(d.portal, d.value);
  if (d.revert) return apply({ op: "revert", entry: d.revert, name: d.name });
  if (d.revoke) return apply({ op: "revoke", entry: d.revoke, name: d.name });
  if (d.park) return apply({ op: "park", entry: d.park, name: d.name });
  if (d.unpark) return apply({ op: "unpark", entry: d.unpark, name: d.name });
  if (d.forget) return apply({ op: "forget", entry: d.forget, name: d.name });
  if (d.spawnlevel) return spawnSet({ op: "level", level: d.spawnlevel });
  if (d.spawnop && el.tagName === "BUTTON") return spawnSet({ op: d.spawnop, list: d.list || "", name: d.name || "" });
});

// ---------- completion ----------
// An add field with data-suggest completes what can be typed in it. Other
// files: without a "/" the names flatpak takes (the row's suggest list:
// xdg-*, home, host…, ~/, /, with where each points), filtered by prefix
// with or without "xdg-"; after a "/" the entries of that directory on
// the host (ListPath, kept a few seconds). ↑/↓ choose, Enter or Tab take
// one (a directory goes on to its entries), Esc closes.
let sugg = null; // { input, items, active }
const dirCache = new Map(); // typed directory → { at, list } (list: a promise until it comes)
const DIR_TTL = 10000;

function suggestList(input) {
  const entry = input.closest("form")?.dataset.add;
  for (const g of (detail && detail.groups) || []) {
    for (const r of g.rows || []) if (r.entry === entry) return r.suggest || [];
  }
  return [];
}
// listDir is the entries of a typed directory, or null while they are
// asked for (the field is filled in again when they come).
function listDir(dir, input) {
  const c = dirCache.get(dir);
  if (c && Date.now() - c.at < DIR_TTL) return c.list instanceof Promise ? null : c.list;
  const list = call("ListPath", dir).catch(() => ({ dir, reason: "error" }));
  dirCache.set(dir, { at: Date.now(), list });
  list.then((l) => {
    dirCache.set(dir, { at: Date.now(), list: l });
    if (document.activeElement === input) showSuggest(input, sugg && sugg.input === input ? sugg.active : -1);
  });
  return null;
}
// completions is what the field's text completes to: items to take, or a
// note.
function completions(input) {
  const v = input.value.replace(/^\s+/, "");
  // A mode (:ro) is past what completes.
  if (v.includes(":") || v.startsWith("!")) return { items: [] };
  const slash = v.lastIndexOf("/");
  if (slash < 0) {
    const q = v.toLowerCase();
    return { items: suggestList(input).filter((s) => s.name !== q && (s.name.startsWith(q) || (s.name.startsWith("xdg-") && s.name.slice(4).startsWith(q)))) };
  }
  const dir = v.slice(0, slash + 1), base = v.slice(slash + 1);
  const l = listDir(dir, input);
  if (!l) return { items: [] };
  if (l.reason === "management") return { items: [], note: t("开启管理模式后可补全宿主上的路径") };
  const b = base.toLowerCase();
  const items = (l.entries || [])
    .filter((n) => (b.startsWith(".") || !n.startsWith(".")) && n.toLowerCase().startsWith(b) && n !== base)
    .slice(0, 200)
    .map((n) => ({ name: dir + n, short: n }));
  return { items };
}
function showSuggest(input, active = -1) {
  const box = input.parentElement.querySelector(".sugg");
  const { items, note } = completions(input);
  if (!items.length && !note) return hideSuggest();
  sugg = { input, items, active: Math.min(active, items.length - 1) };
  box.innerHTML = items.map((s, i) => {
    const hint = s.path || L(s.label);
    const sub = s.path && s.label ? `<span>${esc(L(s.label))} · ${esc(s.path)}</span>` : hint ? `<span>${esc(hint)}</span>` : "";
    return `<div class="opt${i === sugg.active ? " on" : ""}" role="option" data-sug="${i}"><code>${esc(s.short || s.name)}</code>${sub}</div>`;
  }).join("") + (note ? `<div class="snote">${esc(note)}</div>` : "");
  box.hidden = false;
  input.setAttribute("aria-expanded", "true");
  box.querySelector(".on")?.scrollIntoView({ block: "nearest" });
}
function hideSuggest() {
  if (!sugg) return;
  const box = sugg.input.parentElement?.querySelector(".sugg");
  if (box) { box.hidden = true; box.innerHTML = ""; }
  sugg.input.setAttribute("aria-expanded", "false");
  sugg = null;
}
function pickSuggest(i) {
  const { input, items } = sugg;
  if (!items[i]) return;
  input.value = items[i].name;
  hideSuggest();
  // A directory (or xdg-run/, ~/, /) goes on: its entries next.
  if (input.value.endsWith("/")) showSuggest(input);
  input.focus();
  input.setSelectionRange(input.value.length, input.value.length);
}
// suggestKey handles a key in a completing field; true when it took it.
function suggestKey(ev) {
  const input = ev.target;
  if (sugg && sugg.input !== input) hideSuggest();
  if (!sugg || !sugg.items.length) {
    if (ev.key === "ArrowDown" && !sugg) { showSuggest(input, 0); ev.preventDefault(); return true; }
    if (ev.key === "Escape" && sugg) { hideSuggest(); ev.preventDefault(); return true; }
    return false;
  }
  const n = sugg.items.length;
  switch (ev.key) {
    case "ArrowDown": showSuggest(input, (sugg.active + 1) % n); break;
    case "ArrowUp": showSuggest(input, sugg.active <= 0 ? n - 1 : sugg.active - 1); break;
    case "Enter": if (sugg.active < 0) return false; pickSuggest(sugg.active); break;
    case "Tab": if (ev.shiftKey) return false; pickSuggest(Math.max(sugg.active, 0)); break;
    case "Escape": hideSuggest(); break;
    default: return false;
  }
  ev.preventDefault();
  return true;
}
const completing = (el) => el && el.matches && el.matches("input[data-suggest]");
document.addEventListener("focusin", (ev) => { if (completing(ev.target)) showSuggest(ev.target); });
document.addEventListener("focusout", (ev) => { if (sugg && ev.target === sugg.input) hideSuggest(); });
document.addEventListener("input", (ev) => { if (completing(ev.target)) showSuggest(ev.target); });
// A press anywhere outside the filter popover and its button (the blank
// part of the filter row too) closes it. It listens to the
// press, in the capture phase, because a press on a drag region (the title
// bars) starts a window drag and never becomes a click; it takes only the
// popover away, so the element pressed stays and still gets its click.
document.addEventListener("pointerdown", (ev) => {
  if (!filterOpen || ev.target.closest("#filters .fpop, #filters [data-fopen]")) return;
  filterOpen = false;
  const pop = $("#filters .fpop");
  if (pop) pop.remove();
  const b = $("#filters [data-fopen]");
  if (b) b.setAttribute("aria-expanded", "false");
}, true);

// A right click on the filter button goes straight to the advanced dialog.
document.addEventListener("contextmenu", (ev) => {
  if (!ev.target.closest("#filters [data-fopen]")) return;
  ev.preventDefault();
  openAdv();
});

// A click on a suggestion keeps the focus in the field.
document.addEventListener("mousedown", (ev) => {
  const o = ev.target.closest && ev.target.closest("[data-sug]");
  if (!o || !sugg) return;
  ev.preventDefault();
  pickSuggest(Number(o.dataset.sug));
});

document.addEventListener("keydown", (ev) => {
  if (completing(ev.target) && suggestKey(ev)) return;
  if ((ev.key === "Enter" || ev.key === " ") && ev.target.matches(".row")) { ev.preventDefault(); select(ev.target.id === "global-btn" ? "global" : ev.target.dataset.key); }
  if ((ev.key === "Enter" || ev.key === " ") && ev.target.matches("[data-diskapp]")) { ev.preventDefault(); tab = "disk"; select(ev.target.dataset.diskapp); }
  if (ev.key === "Escape" && filterOpen) { filterOpen = false; renderFilters(); renderList(); }
  if (ev.key === "F5" || ((ev.ctrlKey || ev.metaKey) && !ev.shiftKey && !ev.altKey && ev.key.toLowerCase() === "r")) { ev.preventDefault(); reload(); }
});

document.addEventListener("change", (ev) => {
  const el = ev.target;
  if (el.dataset.fk) {
    setPlain(el.dataset.fk, el.dataset.fv, el.checked);
    renderFilters(); renderList();
    return;
  }
  if (el.dataset.deldata !== undefined && uninst) { uninst.deleteData = el.checked; renderUninstall(); return; }
  if (el.dataset.delov !== undefined && uninst) { uninst.deleteOverride = el.checked; renderUninstall(); return; }
  if (el.dataset.delspawn !== undefined && uninst) { uninst.deleteSpawn = el.checked; renderUninstall(); return; }
  if (el.dataset.option) return setOption(el.dataset.option, el.checked);
  // The flatpark-spawn switch: back as it was until the change is made
  // (switching on asks first).
  if (el.dataset.spawnsw !== undefined) { const on = el.checked; el.checked = !on; return spawnSet({ op: on ? "on" : "off" }); }
  if (el.dataset.expopt) { expOpts[el.dataset.expopt] = el.checked; return loadExport(); }
  if (el.dataset.prefsel) return setPref(el.dataset.prefsel, el.value);
  if (el.dataset.mgmtsw !== undefined) { const on = el.checked; el.checked = !on; return setMgmt(on); }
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
  if (f.dataset.add && detail && detail.global) {
    // The global page writes its layer as is: an entry to allow, or a
    // deny (asked first, with which apps lose it).
    const entry = f.dataset.add;
    const mode = f.querySelector("[data-mode]"), pol = f.querySelector("[data-policy]");
    const name = v.trim();
    if (entry === "filesystem:other" && mode) {
      return mode.value === "none" ? layerEdit({ entry, name, value: "deny" }) : layerEdit({ entry, name, value: "allow", policy: mode.value });
    }
    if ((entry === "session-bus" || entry === "system-bus") && pol) {
      return pol.value === "none" ? layerEdit({ entry, name, value: "deny" }) : layerEdit({ entry, name, value: "allow", policy: pol.value });
    }
    if (entry === "environment" && pol && pol.value === "unset") return layerEdit({ entry, name: name.split("=")[0], value: "deny" });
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
// setTopTitle is what the bar shows once the page's heading has gone: the
// app's icon, name and marks, so the open app stays in sight while its
// page scrolls.
function setTopTitle(html) {
  $("#top-title").innerHTML = html;
  loadIcons();
}
function topBar() {
  const main = $("#main"), top = $("#top"), h1 = main.querySelector("h1");
  top.classList.toggle("scrolled", main.scrollTop > 0);
  const gone = !!h1 && h1.getBoundingClientRect().bottom <= main.getBoundingClientRect().top;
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

// chrome is the window's fixed text, again when the language changes.
function chrome() {
  document.title = t("Parkland");
  $("#title").textContent = t("Parkland");
  $("#reload-btn").innerHTML = RELOAD_ICON;
  $("#reload-btn").title = t("重新加载 (F5)");
  $("#reload-btn").setAttribute("aria-label", t("重新加载"));
  $("#settings-btn").innerHTML = GEAR_ICON;
  $("#settings-btn").title = t("Parkland 设置");
  $("#settings-btn").setAttribute("aria-label", t("Parkland 设置"));
  $("#winclose").title = t("关闭");
  $("#winclose").setAttribute("aria-label", t("关闭"));
  $("#q").placeholder = t("搜索应用");
  $("#global-btn").innerHTML = `${GLOBAL_TILE()}<div class="txt"><div class="name">${esc(t("全局设置"))}</div><div class="sub">${esc(t("所有应用共用的 override"))}</div></div>`;
}

async function start() {
  env = await call("Env");
  applyTheme();
  try { mgmt = await call("Management"); } catch { /* the Run button stays off */ }
  setLang(env.lang);
  chrome();
  renderFilters();
  apps = await call("List");
  renderList();
  if (env.start) return select(env.start);
  if (!env.intro_seen) return select(INTRO);
  const first = shown()[0];
  select(first ? first.key : "global");
}

start().catch((e) => { $("#main").innerHTML = `<div class="page"><div class="banner err">${esc(String(e.message || e))}</div></div>`; });

// The list's width changes with the window: refit the states.
new ResizeObserver(() => fitStates()).observe($("#list"));
