// Parkland's page. All data and every change go through the Go
// service (internal/gui.Service → internal/core); this file only lays it
// out. Text is written in English; t() (i18n.js + locales/) translates it.
import { Call, Events, Window } from "/wails/runtime.js";
import { t, setLang, getLang, reason, localeTag, listSeparator, sentenceSpace } from "./i18n.js";

const S = "github.com/flatpark/parkland/internal/gui.Service.";
const call = (m, ...a) => Call.ByName(S + m, ...a);
const $ = (s) => document.querySelector(s);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
// L picks the current language's text from a backend map keyed by UI
// language code ({"en": …, "zh": …}), falling back to English.
const L = (x) => (x ? x[getLang()] || x.en || "" : "");
// bt translates a backend text (Parkland's own English string from Go).
const bt = (s) => (s ? t(s) : "");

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
  gate: { zh: "https://github.com/flatpark/gate#levels", en: "https://github.com/flatpark/gate#levels" },
  mise: { zh: "https://flatpark.org/zh-Hans/docs/users/mise/", en: "https://flatpark.org/docs/users/mise/" },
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
// The gate panel's "where would a command go" form.
let routeQ = { command: "", cwd: "", sandbox_has: "", host_has: "", level: "" }, routeRes = null;
// gateOpen: the folded parts of the Gate tab that are open ("route").
let gateOpen = new Set();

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
  manifest: () => t("manifest"), system: () => t("system"), "user-added": () => t("added by you"),
  "user-revoked": () => t("revoked by you"), "user-changed": () => t("configured by you"), none: () => "",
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
  const o = gdeny ? t("denied globally") : ORIGIN[p.origin] ? ORIGIN[p.origin]() : p.origin;
  if (gdeny) {
    h += `<span class="badge o-user-revoked" title="${esc(t("The global settings deny this; you can allow it for this app at the top of the page"))}">${esc(o)}</span>`;
  } else if (o) {
    let title = "";
    if (p.source === "user-global" && !global) title = t("From the global override");
    if (p.source === "system-app") title = t("From the system override");
    if (p.source === "system-global") title = t("From the system global override");
    h += `<span class="badge o-${esc(p.origin)}" title="${esc(title)}">${esc(o)}${p.source === "user-global" && !global ? `<span class="src">· ${esc(t("Global"))}</span>` : ""}</span>`;
  }
  if (p.differs && !global) h += `<span class="badge differs" title="${esc(t("The manifest says: {0}", p.manifest || t("nothing")))}">${esc(t("differs from manifest"))}</span>`;
  if (p.conditional) h += `<span class="badge cond">${esc(t("conditional"))}</span>`;
  return h;
}

// changed: a value the user's layers made different (on an app page: from
// the manifest; on the global page: anything set there).
const changed = (p, global) => !!p && (global ? String(p.origin || "").startsWith("user") : !!p.differs);
const rowChanged = (r, global) => changed(r.prov, global) || (r.values || []).some((v) => v.parked || changed(v.prov, global));

function readOnlyNote(code, row) {
  switch (code) {
    case "conditional":
      return t("A conditional permission (if:), read-only. When an upper layer grants it only conditionally, flatpak turns a lower layer's unconditional grant into a conditional one.");
    case "unsupported":
      return t("The host's flatpak {0} does not support this; it needs {1} or newer.", env.flatpak_version || "?", row ? row.min_version : "");
    case "union":
      return row && row.entry.startsWith("usb")
        ? t("From the manifest: flatpak only adds grants up, so it cannot be revoked; block the device under Blocked USB devices instead.")
        : t("From the manifest: flatpak only adds grants up, so it cannot be revoked.");
    case "no-editor":
      return t("No editor for these; shown read-only. flatpak override can change them.");
    case "global-system":
      return "";
  }
  return "";
}

const GROUPS = {
  share: "Share", socket: "Socket", device: "Device", allow: "Allow", filesystem: "Filesystem",
  persistent: "Persistent", environment: "Environment", "system-bus": "System Bus", "session-bus": "Session Bus",
  usb: "USB", other: "Other (read-only)",
};

// ---------- the list ----------

// STATUS are the status filters: label and test.
const STATUS = {
  changed: { label: "Configured", test: (a) => a.has_override || a.has_parked },
  // gate switched on (the app's override has the switch).
  gate: { label: "gate on", test: (a) => a.gate },
  patch: { label: "rpak patch", test: (a) => !!a.patch },
  // apps that declare org.flatpark.Mise.
  mise: { label: "uses mise", test: (a) => a.mise },
  options: { label: "has FlatPark suggestions", test: (a) => a.has_options },
  warn: { label: "has ⚠", test: (a) => (a.warnings || []).length > 0 },
  gdeny: { label: "affected by a global deny", test: (a) => a.global_denied },
  user: { label: "user installation", test: (a) => a.install_kind === "user" },
  system: { label: "system installation", test: (a) => a.install_kind === "system" },
};
const isFlatParkRemote = (r) => r === "flatpark" || /^flatpark-pr\d+$/.test(r);
// runtimeKey is an app's runtime as the filter groups it: id//branch.
function runtimeKey(a) {
  const p = (a.runtime || "").split("/");
  return p.length === 3 ? `${p[0]}//${p[2]}` : a.runtime || "";
}
const remoteOf = (a) => a.origin || t("local");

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

const PWANT = { has: "Has", denied: "Denied", changed: "Changed" };
const PWANT_TIP = {
  has: "Has it now: declared by the app, added by an override, or reached through a wider permission (~/Downloads through home)",
  denied: "The manifest asks for it, but the global settings, the system or the app's own override deny it",
  changed: "Differs from the manifest (added or denied)",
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
  if (tm.label) return bt(tm.label);
  return `${t(GROUPS[tm.group] || tm.group)}: ${tm.name}`;
}
const termName = (id) => termLabel(permIdx && permIdx.byId.get(id)) || id;
// rowHitText is a list row's mark for a permission: its short name and
// what the app has of it (where it comes from is in the tooltip).
function rowHitText(id, h) {
  const tm = permIdx && permIdx.byId.get(id);
  const parts = [tm && tm.name ? tm.name : termName(id)];
  if (!h.granted) parts.push(t("Denied"));
  else {
    if (["ro", "create", "own", "see"].includes(h.value)) parts.push(h.value);
    else if (h.value && h.value.startsWith("if:")) parts.push(t("conditional"));
    if (h.via) parts.push(t("through {0}", h.via));
  }
  return parts.join(" · ");
}
function hitTitle(id, h) {
  const name = termName(id);
  if (!h.granted) return t("{0}: the manifest asks for it ({1}); denied by {2}", name, h.value, sourceName(h.source));
  if (h.via) return t("{0}: through {1} ({2}), from {3}", name, h.via, h.value, sourceName(h.source));
  return t("{0}: {1}, from {2}", name, h.value, sourceName(h.source));
}
function termCounts(tm) {
  let has = 0, denied = 0;
  for (const h of Object.values(tm.apps)) h.granted ? has++ : denied++;
  return { has, denied };
}
// termHay is what the search looks in: the labels in every language, the
// flag spelling, the value and where it points.
function termHay(tm) {
  const ce = tm.label ? `${tm.label} ${t(tm.label)}` : "";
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
const FIELDS = { remote: "Remote", runtime: "Runtime", status: "Status", perm: "Permissions" };
const fieldName = (f) => t(FIELDS[f]);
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
  let txt = c.values.map((v) => valueLabel(c.field, v)).join(listSeparator());
  if (c.field === "perm") txt += ` · ${t(PWANT[c.want])}`;
  else txt = `${fieldName(c.field)}: ${txt}`;
  return c.not ? t("not {0}", txt) : txt;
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
    .filter(([k, , c]) => !["gate", "patch", "mise"].includes(k) || c > 0);
}
function advTerms(c, i) {
  const list = termsFor(adv.q);
  if (!list.length) return `<div class="empty pad">${esc(t("No matching permission"))}</div>`;
  return list.map((tm) => {
    const { has, denied } = termCounts(tm);
    return `<label class="pterm${has + denied ? "" : " none"}"><input type="checkbox" data-av="${i}" data-v="${esc(tm.id)}" ${c.values.includes(tm.id) ? "checked" : ""}>
      <span class="pl">${esc(termLabel(tm))}${tm.path ? ` <span class="note">${esc(tm.path)}</span>` : ""}</span>
      <span class="fc" title="${esc(t("{0} have it · {1} denied", has, denied))}">${has}${denied ? ` <s>${denied}</s>` : ""}</span></label>`;
  }).join("");
}
function advCond(c, i) {
  const seg = (attr, cur, opts) => `<div class="seg">${opts.map(([v, label, tip]) =>
    `<button ${attr}="${i}" data-value="${v}" aria-pressed="${cur === v}" ${tip ? `title="${esc(tip)}"` : ""}>${esc(label)}</button>`).join("")}</div>`;
  const head = `<div class="ahead"><b>${esc(fieldName(c.field))}</b>
    ${seg("data-anot", c.not ? "1" : "0", [["0", t("is")], ["1", t("is not")]])}
    ${c.field === "perm" ? seg("data-awant", c.want, Object.keys(PWANT).map((w) => [w, t(PWANT[w]), t(PWANT_TIP[w])])) : ""}
    <span class="sp"></span><button class="linkbtn" data-adel="${i}" title="${esc(t("Remove this condition"))}">×</button></div>`;
  if (adv.edit !== i) {
    const txt = c.values.length ? c.values.map((v) => valueLabel(c.field, v)).join(listSeparator()) : t("nothing chosen");
    return `<div class="acond">${head}<button class="avals${c.values.length ? "" : " none"}" data-aedit="${i}" title="${esc(t("Change"))}">${esc(txt)}</button></div>`;
  }
  let body;
  if (c.field === "perm") {
    body = `<input class="psearch" type="search" data-aq="${i}" placeholder="${esc(t("Search permissions, paths, bus names, variables"))}" value="${esc(adv.q)}" autocomplete="off" spellcheck="false">
      <div class="note phead">${esc(adv.q.trim() ? t("Search results") : t("Common permissions; type to search them all"))}<span>${esc(t("Has"))} <s>${esc(t("Denied"))}</s></span></div>
      <div class="pterms">${advTerms(c, i)}</div>
      <div class="note">${esc(t("Several picked in one condition match any of them; to require them all, add another permission condition."))}</div>`;
  } else {
    body = `<div class="aopts">${choices(c.field).map(([v, label, n]) =>
      `<label class="fopt"><input type="checkbox" data-av="${i}" data-v="${esc(v)}" ${c.values.includes(v) ? "checked" : ""}><span>${esc(label)}</span><span class="fc">${n}</span></label>`).join("")}</div>`;
  }
  return `<div class="acond open">${head}${body}<div class="aclose"><button class="linkbtn" data-aedit="-1">${esc(t("Done"))}</button></div></div>`;
}
function advLeft() {
  const cs = adv.conds;
  const any = cs.length > 1 ? `<div class="aany seg"><button data-aany="0" aria-pressed="${!adv.any}">${esc(t("Match all"))}</button><button data-aany="1" aria-pressed="${adv.any}">${esc(t("Match any"))}</button></div>` : "";
  const list = cs.length ? cs.map(advCond).join("") : `<div class="note pad">${esc(t("No conditions yet: every app is shown."))}</div>`;
  const add = `<div class="aadd"><span class="note">${esc(t("Add a condition"))}</span>${Object.keys(FIELDS).map((f) =>
    `<button class="chip" data-aadd="${f}">+ ${esc(fieldName(f))}</button>`).join("")}</div>`;
  return any + list + add;
}
function advMid() {
  const rows = advMatches();
  const pick = adv.batch;
  const list = rows.length ? rows.map((a) => {
    const marks = permStates(a, adv.conds) + (adv.done.has(a.key) ? `<span class="st mod"><i></i><span>${esc(t("Modified"))}</span></span>` : "");
    const inner = `${iconHTML(a.key, "aico")}<div class="txt"><div class="top"><span class="name">${esc(a.name)}</span>${originBadge(a)}</div>
      ${marks ? `<div class="sub"><span class="states">${marks}</span></div>` : ""}</div>`;
    return pick
      ? `<label class="arow"><input type="checkbox" data-apick="${esc(a.key)}" ${adv.off.has(a.key) ? "" : "checked"}>${inner}</label>`
      : `<div class="arow">${inner}</div>`;
  }).join("") : `<div class="empty pad">${esc(t("No matching apps"))}</div>`;
  const n = rows.filter((a) => !adv.off.has(a.key)).length;
  const head = pick
    ? `<label class="aall"><input type="checkbox" data-apickall ${n === rows.length && rows.length ? "checked" : ""}>${esc(t("{0} of {1} chosen", n, rows.length))}</label>`
    : esc(t("{0} apps", rows.length));
  const frozen = adv.frozen ? `<div class="afrozen note">${esc(t("Showing the apps just changed; changing the conditions filters again."))} <button class="linkbtn" data-athaw>${esc(t("Filter again"))}</button></div>` : "";
  return `<div class="amhead">${head}<span class="note">${esc(t("of {0}", apps.length))}</span></div>${frozen}<div class="alist">${list}</div>`;
}

// ---------- the batch column ----------

// The batch column changes permissions in the chosen apps' own overrides:
// adv.changes [{term, op: deny|allow|reset}], adv.off the matching apps
// not chosen, adv.pick (adding a permission, with adv.pq its search),
// adv.preview what the service says it would do (made again whenever the
// apps or changes change), adv.done the apps the last batch changed.
const BOPS = { deny: "Deny", allow: "Allow", reset: "Restore defaults" };
const BOP_TIP = {
  deny: "Written to the app's own override: takes this away",
  allow: "Written to the app's own override: grants this",
  reset: "Takes the entry out of the app's own override, back to the manifest and the other layers",
};
const SKIP = {
  self: "Parkland needs it itself; skipped",
  conditional: "a conditional permission, cannot be changed",
  union: "from a lower layer, which flatpak cannot take back",
  unsupported: "cannot be granted in a batch",
  "override-error": "the override file has errors",
  error: "cannot be changed",
};
// batchSeed starts the changes from the permission conditions.
function batchSeed() {
  const ids = adv.conds.filter((c) => c.field === "perm" && c.values.length).flatMap((c) => c.values);
  return [...new Set(ids)].map((term) => ({ term, op: "deny" }));
}
function batchTerms() {
  const have = new Set(adv.changes.map((c) => c.term));
  const list = termsFor(adv.pq).filter((tm) => !have.has(tm.id));
  if (!list.length) return `<div class="empty pad">${esc(t("No matching permission"))}</div>`;
  return list.map((tm) => `<button class="pterm" data-bterm="${esc(tm.id)}"><span class="pl">${esc(termLabel(tm))}${tm.path ? ` <span class="note">${esc(tm.path)}</span>` : ""}</span><span class="fc">+</span></button>`).join("");
}
function batchPreviewHTML() {
  const pv = adv.preview;
  if (!pv) return "";
  if (pv.error) return `<div class="banner err">${esc(pv.error)}</div>`;
  const changed = pv.apps.filter((a) => a.changes.length);
  let h = `<div class="bsum"><b>${esc(pv.changed ? t("{0} apps will change", pv.changed) : t("No app needs a change"))}</b></div>`;
  if ((pv.global || []).length) {
    h += `<div class="banner info"><div class="note">${esc(t("The chosen apps are all the apps that have {0}. Denying it in the global settings does the same, and also covers apps installed later.", pv.global.map(termName).join(", ")))}</div>
      <div class="btnrow"><button class="btn small" data-bglobal>${esc(t("Open global settings"))}</button></div></div>`;
  }
  h += changed.map((a) => {
    const lost = a.changes.filter((c) => c.lost).map(changeText), got = a.changes.filter((c) => !c.lost).map(changeText);
    const hints = hintText(a.hints);
    return `<div class="bapp"><div class="bname">${iconHTML(a.key, "aico")}<b>${esc(a.name)}</b></div>
      ${lost.length ? `<div class="note err">${esc(t("Loses: {0}", lost.join(", ")))}</div>` : ""}
      ${got.length ? `<div class="note ok">${esc(t("Gets: {0}", got.join(", ")))}</div>` : ""}
      ${hints ? `<div class="note warn">${esc(t("Possible effects: {0}", hints))}</div>` : ""}</div>`;
  }).join("");
  const still = pv.apps.filter((a) => (a.still || []).length);
  if (still.length) {
    h += `<div class="bnote"><b>${esc(t("Still reached"))}</b>${still.map((a) => `<div class="note">${esc(a.name)}: ${esc(a.still.map((x) => t("{0} through {1}", termName(x.term), x.via)).join(", "))}</div>`).join("")}
      <div class="note">${esc(t("A deny only takes the app's own entry away; a wider permission (such as home) still reaches it. Deny that one too to stop it."))}</div></div>`;
  }
  const skipped = pv.apps.filter((a) => (a.skipped || []).length);
  if (skipped.length) {
    h += `<div class="bnote"><b>${esc(t("Skipped"))}</b>${skipped.map((a) => `<div class="note">${esc(a.name)}: ${esc(a.skipped.map((x) => `${termName(x.term)} (${t(SKIP[x.reason] || x.reason)})`).join(", "))}</div>`).join("")}</div>`;
  }
  return h;
}
function batchCol() {
  const n = advChosen().length;
  const rows = adv.changes.map((c, i) => `<div class="bchg"><span class="pl">${esc(termName(c.term))}</span>
    <div class="seg">${Object.keys(BOPS).map((op) => `<button data-bop="${i}" data-value="${op}" aria-pressed="${c.op === op}" title="${esc(t(BOP_TIP[op]))}">${esc(t(BOPS[op]))}</button>`).join("")}</div>
    <button class="linkbtn" data-bdel="${i}" title="${esc(t("unset"))}">×</button></div>`).join("");
  const pick = adv.pick
    ? `<div class="bpick"><input class="psearch" type="search" data-bq placeholder="${esc(t("Search permissions, paths, bus names, variables"))}" value="${esc(adv.pq)}" autocomplete="off" spellcheck="false">
        <div class="pterms">${batchTerms()}</div><div class="aclose"><button class="linkbtn" data-bpick="0">${esc(t("Done"))}</button></div></div>`
    : `<button class="chip" data-bpick="1">+ ${esc(t("Add a permission"))}</button>`;
  const can = n > 0 && adv.changes.length > 0 && !adv.busy;
  return `<div class="bhead"><b>${esc(t("Batch edit"))}</b><span class="note">${esc(t("{0} apps chosen", n))}</span></div>
    <div class="bbody">${rows || `<div class="note">${esc(t("Choose the permissions to change."))}</div>`}${pick}
      <div class="note bwhere">${esc(t("Written to each app's own override, as on the app's page."))}</div>
      <div class="bprev">${adv.busy === "preview" ? `<div class="note">${esc(t("Working it out"))}</div>` : batchPreviewHTML()}</div></div>
    <div class="bfoot">${adv.undo ? `<button class="btn" data-bundo ${adv.busy ? "disabled" : ""}>${esc(t("Undo the last change"))}</button>` : ""}<span class="sp"></span>
      <button class="btn primary" data-bapply ${can && adv.preview && !adv.preview.error && adv.preview.changed ? "" : "disabled"}>${esc(adv.busy === "apply" ? t("Changing") : t("Change {0} apps", adv.preview && !adv.preview.error ? adv.preview.changed : 0))}</button></div>`;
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
    toast(r.conflict ? t("An app's override changed after the preview, so nothing was changed; previewed again.") : t("Not changed: {0}", r.error), true);
    listChanged();
    return batchPreview();
  }
  const done = (r.preview.apps || []).filter((a) => a.changes.length).map((a) => a.key);
  adv.frozen = advMatches().map((a) => a.key);
  adv.done = new Set(done);
  adv.undo = true;
  adv.preview = null;
  toast(t("{0} apps modified; takes effect when they next start", done.length));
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
  if (r.error) toast(r.conflict ? t("A file has changed again since, so it cannot be undone.") : t("Not changed: {0}", r.error), true);
  else { toast(t("Undone")); adv.undo = false; adv.done.clear(); }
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
      if (ph) ph.firstChild.textContent = adv.q.trim() ? t("Search results") : t("Common permissions; type to search them all");
    }
    d.querySelector(".amid").innerHTML = advMid();
    d.querySelector("[data-aok]").textContent = t("Show {0} apps", n);
    loadIcons();
    return;
  }
  const scrolled = ".aleft, .pterms, .alist, .bbody";
  const keep = [...d.querySelectorAll(scrolled)].map((el) => el.scrollTop);
  d.className = "advdlg" + (adv.batch ? " batch" : "");
  d.innerHTML = `<h2>${esc(t("Advanced filter & edit"))}</h2>
    <div class="acols"><div class="aleft">${advLeft()}</div><div class="amid">${advMid()}</div>${adv.batch ? `<div class="aright">${batchCol()}</div>` : ""}</div>
    <div class="row"><button class="linkbtn" data-aclear ${adv.conds.length ? "" : "disabled"}>${esc(t("Clear all conditions"))}</button><span class="sp"></span>
      <button class="btn" data-abatch aria-pressed="${adv.batch}">${esc(adv.batch ? t("Hide batch edit") : t("Batch edit"))}</button>
      <button class="btn" data-acancel>${esc(t("Close"))}</button>
      <button class="btn primary" data-aok>${esc(t("Show {0} apps", n))}</button></div>`;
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
  "gate-blocked": "gate is on, but the app's override takes org.freedesktop.Flatpak away: it does nothing",
  "gate-payload": "gate's payload is gone: every process of the app prints an ld.so error line",
  "gate-config": "gate's config.yaml has an error",
  "override-error": "The override file has an error; flatpak will refuse to run the app",
  "rpak-patch-lost": "The rpak patch is gone (updated or reinstalled with plain flatpak?); run rpak update to apply it again",
};
// warnText is a warning code of an app in words; gate blocked
// by the global override says so, so it is not taken for this app's fault.
const warnText = (a, w) => (w === "gate-blocked" && a.gate_talk_reason === "global-denied-talk"
  ? t("gate is blocked by the global settings: the global override denies org.freedesktop.Flatpak")
  : t(WARN[w] || w));
const warnTitle = (a) => a.warnings.map((w) => warnText(a, w)).join("\n");

// appMarks are an app's state marks as badges: running, ⚠, gate,
// configured; the pinned title uses them (a list row has listStates). The remote has its own badge
// (originBadge), styled the same for every remote.
const modTitle = (a) => a.has_override ? t("Has a user override") : t("Only turned-off entries");
const originBadge = (a) => `<span class="badge origin">${esc(remoteOf(a))}</span>`;
// gateTitle: the mark itself only says gate; a level's name means nothing there.
const gateTitle = (a) => (a.gate_active ? t("gate is on: {0}", levelName(a.gate_level)) : t("gate blocked"));
function appMarks(a) {
  const marks = [];
  if (a.running) marks.push(`<span class="dot" title="${esc(t("Running"))}"></span>`);
  if (a.warnings && a.warnings.length) marks.push(`<span class="badge warn" title="${esc(warnTitle(a))}">⚠</span>`);
  if (a.gate) marks.push(`<span class="badge gate${a.gate_active ? " live" : ""}" title="${esc(gateTitle(a))}">${esc(a.gate_active ? "gate" : t("gate blocked"))}</span>`);
  if (a.has_override || a.has_parked) marks.push(`<span class="badge mod" title="${esc(modTitle(a))}">${esc(t("configured"))}</span>`);
  if (a.patch) marks.push(`<span class="badge patch" title="${esc(patchTitle(a.patch))}">${esc(t("rpak patch"))}</span>`);
  return marks.join("");
}

// listStates are the same states for a list row: one coloured dot each,
// labelled while the row has room (fitStates drops the labels when not).
function listStates(a) {
  const st = (cls, label, title) => `<span class="st ${cls}" title="${esc(title || label)}"><i></i><span>${esc(label)}</span></span>`;
  const out = [permStates(a)];
  if (a.running) out.push(st("run", t("running"), t("Running")));
  if (a.warnings && a.warnings.length) out.push(st("warn", t("warning"), warnTitle(a)));
  if (a.global_denied) out.push(st("gdeny", t("denied globally"), t("The global settings take some of this app's permissions away")));
  if (a.gate) out.push(st(a.gate_active ? "gate" : "gate off", a.gate_active ? "gate" : t("gate blocked"), gateTitle(a)));
  if (a.has_override || a.has_parked) out.push(st("mod", t("configured"), modTitle(a)));
  if (a.patch) out.push(st("patch", t("rpak patch"), patchTitle(a.patch)));
  return out.join("");
}

// shortRuntime is a runtime ref as id branch (org.freedesktop.Platform 26.08).
const shortRuntime = (r) => { const p = (r || "").split("/"); return p.length === 3 ? `${p[0]} ${p[2]}` : r || ""; };
// patchTitle says in a line what rpak changed about an app.
function patchTitle(p) {
  const parts = [];
  if (p.runtime) parts.push(t("runtime {0} → {1}", shortRuntime(p.original_runtime), (p.runtime || "").split("/")[2] || p.runtime));
  if ((p.sources || []).length) parts.push(t("{0} extra-data files replaced", p.sources.length));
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
// there is any, the states (running, ⚠, gate, configured) and, when
// the same id is installed twice, the installation; a row with no second
// line has its name centred beside the icon.
function renderList() {
  if (hasPermConds() && (permStale || !permIdx) && !permLoading) loadPermIdx().then(() => { renderFilters(); renderList(); });
  const rows = shown();
  const dupe = (id) => apps.filter((a) => a.id === id).length > 1;
  $("#list").innerHTML = rows.length ? rows.map((a) => {
    const inst = !dupe(a.id) ? "" : a.installation === "user" ? t("user") : a.installation === "system" ? t("system") : a.installation;
    const states = listStates(a);
    return `<div class="row${sel === a.key ? " sel" : ""}" data-key="${esc(a.key)}" role="button" tabindex="0" title="${esc(a.name)}">
      ${iconHTML(a.key)}
      <div class="txt"><div class="top"><span class="name">${esc(a.name)}</span>${originBadge(a)}</div>
      ${states || inst ? `<div class="sub"><span class="states">${states}</span>${inst ? `<span class="badge inst" title="${esc(kindLabel(a.install_kind))}">${esc(inst)}</span>` : ""}</div>` : ""}</div></div>`;
  }).join("") : `<div class="empty">${esc(apps.length ? t("No matching apps") : t("No installed apps found"))}</div>`;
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
      ? `<div class="fadv note">${esc(t("The conditions are set to match any; change them in Advanced filter & edit."))} <button class="linkbtn" data-adv>${esc(t("Edit"))}</button></div>`
      : na ? `<div class="fadv note">${esc(t("{0} more advanced conditions", na))} <button class="linkbtn" data-adv>${esc(t("Edit"))}</button></div>` : "";
    pop = `<div class="fpop" role="dialog">${top}${group(t("Remote"), "remote")}${group(t("Runtime"), "runtime")}${group(t("Status"), "status")}
      <div class="fnote note">${esc(t("Any choice within a group matches; every group must match."))}</div>
      <button class="fmore" data-adv><b>${esc(t("Advanced filter & edit"))}</b><span class="arr">›</span></button></div>`;
  }
  const tags = filter.conds.filter((c) => c.values.length).map((c, i) =>
    `<span class="ftag${c.field === "perm" ? " perm" : ""}">${i && filter.any ? `<i>${esc(t("or"))}</i>` : ""}${esc(condText(c))}<button data-uncond="${filter.conds.indexOf(c)}" title="${esc(t("Remove this condition"))}">×</button></span>`);
  $("#filters").innerHTML = `<div class="frow"><button class="chip" data-fopen title="${esc(t("Right-click for Advanced filter & edit"))}" aria-expanded="${filterOpen}" aria-pressed="${n > 0}">${esc(t("Filter"))}${n ? ` <b>${n}</b>` : ""}</button>
    ${n ? `<button class="chip" data-fbatch title="${esc(t("Batch edit the filtered apps in Advanced filter & edit"))}">${esc(t("Batch edit"))}</button>` : ""}<span class="count"></span>${n ? `<button class="linkbtn" data-fclear>${esc(t("Clear"))}</button>` : ""}</div>${pop}${tags.length ? `<div class="ftags">${tags.join("")}</div>` : ""}`;
}

// ---------- pages ----------

async function select(key) {
  if (key === INTRO && sel !== INTRO) introBack = env.intro_seen ? sel : null;
  if (sel !== key) { disk = null; diskKey = null; openHelp.clear(); }
  sel = key;
  gateMsg = null; routeRes = null; gateOpen = new Set();
  routeQ = { command: "", cwd: "", sandbox_has: "", host_has: "", level: "" };
  renderList();
  const row = document.querySelector("#list .row.sel");
  if (row) row.scrollIntoView({ block: "nearest" });
  if (key === INTRO) { detail = null; renderIntro(); return; }
  if (key === SETTINGS) {
    detail = null;
    renderSettings();
    [mgmt, about] = await Promise.all([call("Management").catch(() => mgmt), call("About").catch(() => about)]);
    if (sel === SETTINGS) renderSettings();
    return;
  }
  try {
    detail = await call("Detail", key);
  } catch (e) {
    detail = null;
    setTop("", "");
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
  if (d.global) {
    setTop(GLOBAL_TILE(), t("Global settings"), "", `<button class="btn small" data-act="reset" ${d.has_override ? "" : "disabled"}>${esc(t("Restore defaults"))}</button>`);
  } else appTop(d);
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
  const only = `<button class="chip" data-only aria-pressed="${onlyChanged}" title="${esc(global ? t("Show only what the global override sets") : t("Show only what differs from the manifest"))}">${esc(t("Changes only"))}</button>`;
  if (global) return `<div class="legend">${only}</div>`;
  return `<div class="legend">${b("manifest", t("manifest"))}${esc(t("from the packager"))}
    ${b("system", t("system"))}${esc(t("the administrator's system override"))}
    ${b("user-added", t("added by you"))}${b("user-revoked", t("revoked by you"))}${esc(t("your override"))}
    <span class="badge differs">${esc(t("differs from manifest"))}</span>${esc(t("marked by a bar on the left"))}${only}</div>`;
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

const kindLabel = (k) => (k === "user" ? t("user installation") : t("system installation"));

// setTop fills the bar over the content: the page's icon and name, its
// marks and its buttons. The bar does not scroll, so they stay in reach.
function setTop(icon, title, marks = "", actions = "") {
  $("#top-page").innerHTML = title ? `${icon}<h1 title="${esc(title)}">${esc(title)}</h1><span class="marks">${marks}</span>${actions ? `<div class="actions">${actions}</div>` : ""}` : "";
}

function appTop(d) {
  const a = d.app;
  const self = a.id === "org.flatpark.Parkland";
  setTop(iconHTML(a.key), a.name, appMarks(a), `
      <button class="btn small" data-act="launch" ${self || !(mgmt && mgmt.active) ? "disabled" : ""}${self ? "" : offTitle(mgmt)}>${esc(t("Run"))}</button>
      <button class="btn small" data-act="reset" ${d.has_override ? "" : "disabled"} title="${esc(t("Delete this app's user override"))}">${esc(t("Restore defaults"))}</button>
      <button class="btn small danger" data-act="uninstall" ${self ? "disabled" : ""} title="${esc(self ? t("Parkland does not uninstall itself; use a software centre or flatpak uninstall.") : t("Remove this app from this computer"))}">${esc(t("Uninstall"))}</button>`);
}

// appFacts is the first line under the bar.
function appFacts(d) {
  const a = d.app;
  const ver = [a.version, a.branch].filter(Boolean).join(" · ");
  return `<div class="meta facts">${a.developer ? `<span>${esc(a.developer)}</span>` : ""}<code>${esc(a.id)}</code>${originBadge(a)}
      ${ver ? `<span>${esc(ver)}</span>` : ""}<span>${esc(kindLabel(a.install_kind))}${a.installation !== "user" && a.installation !== "system" ? ` (${esc(a.installation)})` : ""}</span></div>`;
}

// restartAppBtn is the restart button of the "takes effect on restart"
// banner: Parkland's own page restarts Parkland, another app is forced
// closed and started again (management mode, like Run).
function restartAppBtn(a) {
  if (a.id === "org.flatpark.Parkland") return `<button class="btn small" data-act="restart">${esc(t("Restart now"))}</button>`;
  const off = !(mgmt && mgmt.active);
  return `<button class="btn small" data-act="restart-app" ${off || busy ? "disabled" : ""}${offTitle(mgmt)}>${esc(t("Restart now"))}</button>`;
}

// restartBanner says a change takes effect when the app starts again,
// with the restart button (the Permissions and gate tabs).
function restartBanner(d) {
  const a = d.app;
  if (a.running && (!restarted.has(d.key) || edited.has(d.key))) return `<div class="banner withbtn"><div class="grow"><b>${esc(t("Restart {0} for changes to take effect", a.name))}</b><div class="note">${esc(t("The app is running; its permissions were fixed at start-up."))}</div></div>${restartAppBtn(a)}</div>`;
  if (!d.running_known && edited.has(d.key)) return `<div class="banner info withbtn"><div class="grow">${esc(t("Changes apply the next time {0} starts; restart it if it is running.", a.name))} <span class="note">${esc(t("(inside the sandbox, other apps' running state is not visible)"))}</span></div>${restartAppBtn(a)}</div>`;
  return "";
}

function appPage(d) {
  const a = d.app;
  let h = `<div class="page">` + appFacts(d);
  // gate has a tab of its own on every app but Parkland.
  const gateTab = d.gate && !d.gate.self;
  if (tab === "gate" && !gateTab) tab = "perm";
  if (tab === "mise" && !d.mise) tab = "perm";
  const tabs = [["perm", t("Permissions")], ["disk", t("Disk")], ...(gateTab ? [["gate", "Gate"]] : []), ...(d.mise ? [["mise", "mise"]] : []), ["about", t("About")]];
  h += tabsBar(tabs, tab);
  if (tab === "disk") return h + diskTab(d) + `</div>`;
  if (tab === "about") return h + aboutTab(d) + `</div>`;
  h += restartBanner(d);
  if (tab === "gate") return h + gateCard(d.gate, a) + `</div>`;
  if (tab === "mise") return h + miseCard(d.mise, a) + `</div>`;
  for (const e of d.errors || []) h += `<div class="banner err">${esc(t("flatpak cannot read this file, and the app will not start:"))} <code>${esc(e)}</code></div>`;
  if (d.system_override) h += `<div class="banner info">${esc(t("This app also has a system override (set by an administrator, read-only here); your settings win over it."))}</div>`;
  h += globalDeniedBanner(d);
  if (d.options && d.options.length && !onlyChanged) h += optionsCard(d);
  const sections = [...permSections(d, false), ["portals", t("Portals"), 0], ["effective", t("Effective permissions"), 0]];
  h += `<h2 class="part" id="all-perms">${esc(t("All permissions"))}</h2>` + secnav(sections, false) + legend(false);
  h += groupsHTML(d.groups, false);
  if (!onlyChanged) h += portalsCard(d.portals);
  h += effectiveCard(d);
  return h + `</div>`;
}

function globalPage(d) {
  let h = `<div class="page"><div class="meta facts">${esc(t("Your global override, for every app; an app's own settings win over it."))} <code>${esc(d.override_path)}</code></div>`;
  const tabs = [["perm", t("Permissions")], ["disk", t("Disk")], ["runtime", t("Runtime")], ["remote", t("Remotes")]];
  if (d.gate) tabs.push(["gate", "Gate"]);
  tabs.push(["export", t("Export")]);

  h += tabsBar(tabs, gtab);
  if (gtab === "disk") return h + globalDiskTab() + `</div>`;
  if (gtab === "runtime") return h + runtimeTab() + `</div>`;
  if (gtab === "remote") return h + remoteTab() + `</div>`;
  if (gtab === "gate") return h + gateGlobalCard(d.gate) + gateUnusedCard(d.gate) + `</div>`;
  if (gtab === "export") return h + exportTab() + `</div>`;
  for (const e of d.errors || []) {
    h += `<div class="banner err fixrow"><span><b>${esc(t("flatpak cannot read the global override: no app will start."))}</b>
      <div class="note"><code>${esc(e)}</code></div>
      <div class="note">${esc(t("Recover renames the broken file as a backup (nothing is deleted); after that there is no global override."))}</div></span>
      <button class="btn small" data-act="recover-global" ${busy ? "disabled" : ""}>${esc(t("Restore"))}</button></div>`;
  }
  h += globalSummaryBanner(d.summary);
  const sections = permSections(d, true);
  sections.push(["system", t("System"), 0], ["effective", t("Effective permissions"), 0]);
  h += secnav(sections, true) + legend(true);
  h += groupsHTML(d.groups, true);
  const s = d.system;
  let sys = `<div class="pad note">${esc(t("Set by an administrator; applies only to apps installed system-wide."))} <code>${esc(s.path)}</code></div>`;
  if (s.error) sys += `<div class="pad note err">${esc(s.error)}</div>`;
  if (!s.exists) sys += `<div class="pad note">${esc(t("No such file."))}</div>`;
  else sys += `<pre class="effective">${esc(s.effective || t("The file is empty."))}</pre>`;
  h += card("system", esc(t("System global override (read-only)")), sys);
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
  if (!r) return `<div class="pad note">${esc(t("Generating"))}</div>`;
  if (r.error) return `<div class="banner err">${esc(r.error)}</div>`;
  const parts = [t("{0} / {1} apps", r.selected, r.apps.filter((a) => !a.skip).length)];
  if (o.global && r.has_global) parts.push(t("the global override"));
  if (o.system && r.has_system) parts.push(t("a system override"));
  const tip = r.rpak_forced ? t("{0} of the chosen apps have rpak patches: only rpak installs them patched again.", r.patched) : "";
  let h = `<div class="exptools">
    <button class="btn" data-act="exp-pick">${esc(t("Choose"))}</button><span class="note expsum">${esc(parts.join(" · "))}</span>
    <div class="seg" role="group" title="${esc(tip)}">
      <button data-exptool="flatpak" aria-pressed="${!r.rpak}" ${r.rpak_forced ? "disabled" : ""}>flatpak</button>
      <button data-exptool="rpak" aria-pressed="${r.rpak}" ${r.rpak_forced ? "disabled" : ""}>rpak</button></div>
    <label class="expsw"><span class="switch"><input type="checkbox" data-expopt="compact" ${o.compact ? "checked" : ""}><span></span></span>${esc(t("Compact"))}</label>
    <span class="grow"></span>
    <button class="btn small" data-act="exp-copy">${esc(t("Copy"))}</button><button class="btn small" data-act="exp-save">${esc(t("Save as"))}</button></div>`;
  const notes = [];
  if (r.rpak_forced) notes.push(`<div class="note warn">${esc(tip)}</div>`);
  else if (r.rpak) notes.push(`<div class="note">${esc(t("rpak installs them (fetching extra data in parallel); the other machine needs rpak installed first."))}</div>`);
  if ((r.unresolved || []).length) notes.push(`<div class="note warn">${esc(t("Parkland does not know these remotes, so the script cannot add them; add them before running it: {0}", r.unresolved.join(", ")))}</div>`);
  notes.push(`<div class="note">${esc(t("Run it on the other machine as your user: sh parkland-export.sh. An override file it replaces is kept as .parkland-bak."))}</div>`);
  h += `<div class="expnotes">${notes.join("")}</div>`;
  h += `<pre class="exppre">${esc(r.script)}</pre>`;
  return h;
}

async function exportAct(act) {
  if (act === "exp-pick") return openExpPick();
  if (!expRes || !expRes.script) return;
  try {
    if (act === "exp-copy") { await call("Copy", expRes.script); toast(t("Copied")); return; }
    const path = await call("SaveScript", expRes.script);
    if (path) toast(t("Saved to {0}", path));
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
    if (a.override) marks.push(`<span class="badge mod" title="${esc(t("The app's user override is exported with it"))}">override</span>`);
    if (a.patched) marks.push(`<span class="badge patch">${esc(t("rpak patch"))}</span>`);
    if (a.skip) marks.push(`<span class="note">${esc(a.skip === "local" ? t("From a local repository or bundle: cannot be exported") : t("Has an rpak patch Parkland does not know: cannot be exported"))}</span>`);
    return `<label class="arow${a.skip ? " off" : ""}"><input type="checkbox" data-xpick="${esc(a.key)}" ${a.skip ? "disabled" : p.off.has(a.key) ? "" : "checked"}>${iconHTML(a.row, "aico")}
      <div class="txt"><div class="top"><span class="name">${esc(a.name)}</span><span class="badge origin">${esc(a.origin)}</span></div>
      ${marks.length ? `<div class="sub"><span class="states">${marks.join("")}</span></div>` : ""}</div></label>`;
  }).join("");
  const can = r.apps.filter((a) => !a.skip);
  const n = can.filter((a) => !p.off.has(a.key)).length;
  const ov = (attr, on, label, note, dis) => `<label class="xopt"><input type="checkbox" ${attr} ${on && !dis ? "checked" : ""} ${dis ? "disabled" : ""}><span>${esc(label)}</span><span class="note">${esc(note)}</span></label>`;
  let h = `<h2>${esc(t("What to export"))}</h2><div class="xopts">`;
  h += ov("data-xglobal", p.global, t("the global override"), r.has_global ? t("Yours, applies to all apps") : t("There is no global override"), !r.has_global);
  if (r.has_system) h += ov("data-xsystem", p.system, t("a system override"), t("The global one and the chosen system apps', written with sudo"), false);
  h += `</div><div class="amhead"><label class="aall"><input type="checkbox" data-xall ${n === can.length && n ? "checked" : ""}>${esc(t("{0} of {1} chosen", n, can.length))}</label>
    <span class="note">${esc(t("An app's overrides go with it"))}</span></div>
    <div class="alist">${rows}</div>
    <div class="row"><button class="btn" data-xans="cancel">${esc(t("Cancel"))}</button><button class="btn primary" data-xans="ok">${esc(t("OK"))}</button></div>`;
  d.innerHTML = h;
  const nl = $(".expdlg .alist");
  if (nl) nl.scrollTop = scroll;
  loadIcons();
}

// ---------- global deny ----------

// HINTS are the likely consequences of losing a permission (codes from
// core.consequences); "may", since an app can cope without it.
const HINTS = {
  "no-display": "may not open a window (no way left to show one)",
  "x11-session-only": "may not open a window in an X11 session",
  "no-network": "no network",
  "no-sound": "may have no sound",
  "no-gpu": "no graphics acceleration: may be slow or crash",
  "no-home": "cannot reach the files in your home folder",
  "no-gate": "gate stops working: no commands run on the host",
};
const hintText = (hs) => (hs || []).map((h) => t(HINTS[h] || h)).join("; ");
const refName = (r) => r.name || r.entry;

// globalSummaryBanner heads the global page's permissions while it denies
// anything (or the last change can be undone).
function globalSummaryBanner(s) {
  if (!s || (!s.denied && !s.can_undo)) return "";
  let text = s.denied
    ? t("The global settings deny {0} items, which affects {1} apps.", s.denied, s.affected)
    : t("The global settings deny nothing.");
  if (s.exempt) text += sentenceSpace() + t("{0} apps allow some of them again in their own settings.", s.exempt);
  return `<div class="banner info fixrow"><span>${esc(text)}
    <div class="note">${esc(t("An app's own settings come before the global ones; an affected app can get its permissions back at the top of its page."))}</div></span>
    <span class="btnrow">${s.can_undo ? `<button class="btn small" data-act="undo-global" ${busy ? "disabled" : ""}>${esc(t("Undo the last change"))}</button>` : ""}
    ${s.denied ? `<button class="btn small" data-act="clear-denies" ${busy ? "disabled" : ""}>${esc(t("Clear all global denies"))}</button>` : ""}</span></div>`;
}

// globalDeniedBanner tops an app page the global override takes
// permissions from: what, what may break, and a way out for this app.
function globalDeniedBanner(d) {
  const g = d.global_denied || [];
  if (!g.length) return "";
  const btn = (r) => `<button class="btn small" data-exempt="${esc(r.entry)}" data-name="${esc(r.name || "")}" ${busy ? "disabled" : ""}>${esc(t("Allow {0}", refName(r)))}</button>`;
  const hints = hintText(d.global_hints);
  return `<div class="banner"><b>${esc(t("The global settings take {0} of this app's permissions away: {1}", g.length, g.map(refName).join(", ")))}</b>
    ${hints ? `<div class="note warn">${esc(t("Possible effects: {0}", hints))}</div>` : ""}
    <div class="note">${esc(t("If it misbehaves, allow these for it first. This writes only to the app's own override; the global settings stay."))}</div>
    <div class="btnrow">${g.length > 1 ? `<button class="btn small primary" data-exempt="" ${busy ? "disabled" : ""}>${esc(t("Allow all"))}</button>` : ""}${g.map(btn).join("")}</div></div>`;
}

// layerSeg is a global item's three states: allow, deny, or nothing in
// the global override (the apps' own settings apply).
function layerSeg(entry, name, v, disabled) {
  const cur = v || "unset";
  const b = (val, label, tip) => `<button data-layer="${esc(entry)}" data-name="${esc(name || "")}" data-value="${val}" aria-pressed="${cur === val}" title="${esc(tip)}" ${disabled ? "disabled" : ""}>${esc(label)}</button>`;
  return `<div class="seg">${b("allow", t("Allow"), t("Every app gets this"))}${b("deny", t("Deny"), t("Every app loses this, even apps that come with it; you can allow it again for single apps"))}${b("unset", t("Leave unset"), t("The global settings leave it to each app's own settings"))}</div>`;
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
    if (r.broken) { toast(t("The global override is broken: recover it at the top of the page first."), true); return; }
    if (r.error) { toast(t("Not changed: {0}", r.error), true); return; }
    const keep = await askDeny(e.label || refName(edit), r.preview);
    if (keep === null) return;
    edit.keep = keep;
  }
  await apply(edit, e.value === "deny" ? t("{0} is now denied for all apps", e.label || refName(edit)) : t("Global settings changed"));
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
        body += `<div class="banner"><b>${esc(t("This does not stop any app now."))}</b>
          <div class="note">${esc(t("A flatpak deny only matches an entry written exactly the same way. These apps reach the same place written differently; to stop them, deny what they write:"))}</div>
          <div class="impacts">${pv.related.map((x) => `<div><b>${esc(x.name)}</b> <code>${esc(x.entry)}</code> <span class="note">${esc(x.resolved)}</span></div>`).join("")}</div></div>`;
      } else {
        body += `<p class="note">${esc(t("No app loses anything now; the deny applies to apps installed later, or apps that add this in an update."))}</p>`;
      }
    } else {
      body += `<p>${esc(t("{0} apps lose these permissions. Apps you tick Keep for stay as they are (written to their own override).", affected.length))}</p>
        <div class="impacts">${affected.map((a) => {
          const lost = a.changes.filter((c) => c.lost).map(changeText).join(", ");
          const hints = hintText(a.hints);
          return `<label class="impact"><input type="checkbox" data-keep="${esc(a.key)}"><span class="grow"><b>${esc(a.name)}</b> <span class="note">${esc(lost)}</span>
            ${hints ? `<div class="note warn">${esc(hints)}</div>` : ""}</span><span class="note">${esc(t("Keep"))}</span></label>`;
        }).join("")}</div>`;
    }
    if (pv.self) {
      body += `<div class="banner info">${esc(t("Parkland itself needs {0}. It is kept in Parkland's own override; otherwise Parkland might not open again to undo this.", pv.self.changes.map(changeText).join(", ")))}</div>`;
    }
    if (pv.exempt && pv.exempt.length) {
      body += `<p class="note">${esc(t("{0} apps are not affected because their own settings allow it: {1}", pv.exempt.length, pv.exempt.map((a) => a.name).join(", ")))}</p>`;
    }
    if (affected.length) body += `<p class="note">${esc(t("Apps get the change when they next start. If one breaks, allow it again at the top of its page, or undo on the global page."))}</p>`;
    d.innerHTML = `<h2>${esc(t("Deny {0} for all apps?", what))}</h2>${body}
      <div class="row"><button class="btn" data-ans="no">${esc(t("Cancel"))}</button><button class="btn primary" data-ans="yes">${esc(t("Deny"))}</button></div>`;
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
    if (r.conflict) toast(method === "UndoGlobal" ? t("The global override or an app override it wrote has changed since, so it cannot be undone.") : t("The file changed outside; reloaded from disk, this change was not written."), true);
    else if (r.error) toast(t("Not changed: {0}", r.error), true);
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
    if (r.conflict) toast(t("The file changed outside; reloaded from disk, this change was not written."), true);
    else if (r.error) toast(t("Not changed: {0}", r.error), true);
    else toast(t("Allowed again for {0}", detail.app.name));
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
  manifest: "manifest", "system-global": "the system's global override", "system-app": "a system override",
  "user-global": "the global override", "user-app": "your override",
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
    if (o.state === "partial") state = `<div class="note warn">${esc(t("Partly in effect; missing: {0}", missing.join(" ")))}</div>`;
    if (o.state === "on" && !o.can_turn_off && below.length) state = `<div class="ro">${esc(t("Given by {0}; it cannot be turned off here.", [...new Set(below.map((f) => sourceName(f.source)))].join(listSeparator())))}</div>`;
    const detail = open ? `<div class="ohelp">${help ? `<p>${esc(help)}</p>` : ""}<div class="oflags">${o.flags.map((f) =>
      `<div><code>${esc(f.flag)}</code> ${o.valid ? (f.on ? `<span class="badge o-user-added">${esc(t("in effect"))}</span> <span class="note">${esc(sourceName(f.source))}</span>` : `<span class="badge">${esc(t("not in effect"))}</span>`) : ""}</div>`).join("")}</div></div>` : "";
    const sw = o.valid
      ? `<label class="switch${o.state === "partial" ? " partial" : ""}" title="${esc(o.state === "partial" ? t("partly in effect") : "")}"><input type="checkbox" data-option="${esc(o.slug)}" ${o.state === "on" ? "checked" : ""} ${busy ? "disabled" : ""}><span></span></label>`
      : "";
    return `<div class="item${o.valid ? "" : " off"}"><div class="txt">
      <div class="label">${esc(title)}<button class="qmark" data-help="${esc(o.slug)}" aria-expanded="${open}" title="${esc(help || o.flags.map((f) => f.flag).join(" "))}">?</button></div>
      ${o.valid ? "" : `<div class="why">${esc(t("This suggestion is broken: {0}", o.error))}</div>`}${state}${detail}</div>${sw}</div>`;
  }).join("");
  return card("options", esc(t("Suggested by FlatPark")), `<div class="pad note">${esc(t("Optional permissions from the packager. On writes them into your override; off deletes them again, back to the defaults (nothing is revoked)."))}</div>` + rows);
}

function groupsHTML(groups, global) {
  const out = [];
  for (const g of groups) {
    const rows = onlyChanged ? g.rows.filter((r) => rowChanged(r, global)) : g.rows;
    if (!rows.length) continue;
    const n = g.rows.filter((r) => rowChanged(r, global)).length;
    out.push(card(g.id, esc(t(GROUPS[g.id] || g.id)),
      rows.map((r) => (r.type === "toggle" ? toggleRow(r, global) : listRow(r, global))).join(""),
      n ? `<span class="badge mod n">${esc(t("{0} changed", n))}</span>` : ""));
  }
  if (!out.length && onlyChanged) {
    return `<section class="card"><div class="empty pad">${esc(global ? t("The global override sets nothing yet.") : t("Nothing differs from the manifest."))}</div></section>`;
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
    <div class="txt"><div class="label">${esc(bt(r.label))}${extra}${provBadges(r.prov, global)}${r.extra ? `<span class="badge" title="${esc(t("Not in Flatseal"))}">+</span>` : ""}</div>
    <div class="desc">${esc(bt(r.description))}</div>
    <div class="flag"><code>${esc(r.flag)}</code></div>${why(r)}${roNote(r.read_only, r)}${global ? globalRowNote(r) : ""}</div>
    ${global ? globalToggle(r, ro) : `<label class="switch" title="${esc(ro ? readOnlyNote(r.read_only, r) : "")}"><input type="checkbox" data-toggle="${esc(r.entry)}" ${r.on ? "checked" : ""} ${ro || busy ? "disabled" : ""}><span></span></label>`}</div>`;
}

// globalToggle is a switch of the global page: three states, except for
// host-reset, which the global override does not offer (it would clear
// every app's own filesystem access) but can take away again.
function globalToggle(r, ro) {
  if (r.layer === "conditional") return `<span class="note" title="${esc(readOnlyNote("conditional", r))}">🔒</span>`;
  if (r.entry === "filesystem:host-reset") {
    return r.layer ? `<button class="btn small" data-layer="${esc(r.entry)}" data-value="unset" ${busy ? "disabled" : ""}>${esc(t("unset"))}</button>` : "";
  }
  return layerSeg(r.entry, "", r.layer, ro || busy || !r.supported);
}

function globalRowNote(r) {
  if (r.entry === "filesystem:host-reset") return `<div class="ro">${esc(t("Not offered in the global override: it would clear every app's own file access."))}</div>`;
  return permCount(r.entry);
}

// permCount is how many apps have a permission and how many are denied
// it, each a link that filters the list by it.
function permCount(id) {
  const tm = permIdx && permIdx.byId.get(id);
  if (!tm) return "";
  const { has, denied } = termCounts(tm);
  const link = (want, text) => `<button class="linkbtn" data-pfilter="${esc(id)}" data-want="${want}" title="${esc(t("Filter the app list by it"))}">${esc(text)}</button>`;
  const parts = [has ? link("has", t("{0} apps have it", has)) : `<span>${esc(t("No app has it"))}</span>`];
  if (denied) parts.push(link("denied", t("{0} denied", denied)));
  return `<div class="pcount">${parts.join(" · ")}</div>`;
}

const ACTION = { revert: () => t("Undo"), revoke: () => t("Revoke") };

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
      const ctl = `<button class="btn small" data-unpark="${esc(r.entry)}" data-name="${esc(v.name)}" title="${esc(t("Put it back in the override"))}" ${busy ? "disabled" : ""}>${esc(t("Turn on"))}</button>` +
        `<button class="btn small" data-forget="${esc(r.entry)}" data-name="${esc(v.name)}" title="${esc(t("Stop keeping this turned-off entry"))}" ${busy ? "disabled" : ""}>${esc(t("Delete"))}</button>`;
      return `<div class="val parked" title="${esc(v.flag || "")}"><code>${esc(v.display)}</code><span class="badge">${esc(t("Turned off"))}</span><span class="ctl">${ctl}</span></div>`;
    }
    let ctl = "";
    if (v.editable && !v.revoked && r.entry === "filesystem:other") {
      ctl += `<select data-set="${esc(r.entry)}" data-name="${esc(v.name)}" ${busy ? "disabled" : ""}>${["ro", "rw", "create"].map((m) => `<option ${m === v.state ? "selected" : ""}>${m}</option>`).join("")}</select>`;
    }
    if (v.editable && !v.revoked && (r.entry === "session-bus" || r.entry === "system-bus") && ["talk", "own"].includes(v.state)) {
      ctl += `<select data-set="${esc(r.entry)}" data-name="${esc(v.name)}" ${busy ? "disabled" : ""}>${["talk", "own"].map((m) => `<option ${m === v.state ? "selected" : ""}>${m}</option>`).join("")}</select>`;
    }
    if (global && v.layer === "deny") ctl = `<span class="badge o-user-revoked">${esc(t("Deny"))}</span>` + ctl;
    if (global && v.action === "revert") {
      // On the global page an entry is taken out of the global override.
      ctl += `<button class="btn small" data-layer="${esc(r.entry)}" data-name="${esc(v.name)}" data-value="unset" title="${esc(t("Take this entry out of the global override"))}" ${busy ? "disabled" : ""}>${esc(t("unset"))}</button>`;
    } else if (v.action) {
      if (v.parkable) ctl += `<button class="btn small" data-park="${esc(r.entry)}" data-name="${esc(v.name)}" title="${esc(t("Take it out of the override; Parkland keeps it so it can be turned on again"))}" ${busy ? "disabled" : ""}>${esc(t("Turn off"))}</button>`;
      const label = v.action === "revert" && v.revoked && v.prov.origin === "user-revoked" ? t("Restore") : ACTION[v.action]();
      const tip = v.action === "revert" ? t("Remove this entry from your override, back to what the layers below say") : t("Take this away in your override");
      ctl += `<button class="btn small" data-${v.action}="${esc(r.entry)}" data-name="${esc(v.name)}" title="${esc(tip)}" ${busy ? "disabled" : ""}>${esc(label)}</button>`;
    }
    const note = v.read_only ? readOnlyNote(v.read_only, r) : "";
    if (note && !ctl) ctl = `<span class="note" title="${esc(note)}">🔒</span>`;
    return `<div class="val${v.revoked ? " revoked" : ""}${changed(v.prov, global) ? " differs" : ""}" title="${esc(note)}"><code>${esc(v.display)}</code>${provBadges(v.prov, global)}<span class="ctl">${ctl}</span></div>`;
  }).join("");
  let add = "";
  if (r.add) {
    let sel = "";
    if (r.entry === "filesystem:other") sel = `<select data-mode>${(r.modes || []).map((m) => `<option value="${m}">${m === "none" ? (global ? t("deny (!)") : t("revoke (!)")) : m}</option>`).join("")}</select>`;
    if (r.policies && r.policies.length) {
      const names = { talk: "talk", own: "own", none: global ? t("deny (none)") : t("revoke (none)"), set: t("set"), unset: global ? t("deny (unset)") : t("unset") };
      sel = `<select data-policy>${r.policies.map((p) => `<option value="${p}">${esc(names[p] || p)}</option>`).join("")}</select>`;
    }
    let input = `<input placeholder="${esc(t("e.g. {0}", r.example || ""))}" spellcheck="false" ${busy ? "disabled" : ""}>`;
    if (r.suggest && r.suggest.length) {
      input = `<span class="combo">${input.replace("<input ", `<input data-suggest autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" `)}<div class="sugg" role="listbox" hidden></div></span>`;
    }
    add = `<form class="add" data-add="${esc(r.entry)}">${input}${sel}<button class="btn small" ${busy ? "disabled" : ""}>${esc(t("Add"))}</button></form>`;
  }
  return `<div class="item${r.supported ? "" : " off"}"><div class="txt">
    <div class="label">${esc(bt(r.label))}${r.extra ? `<span class="badge">+</span>` : ""}</div>
    <div class="desc">${esc(bt(r.description))}</div>
    <div class="flag"><code>${esc(r.flag || "")}</code></div>${why(r)}${roNote(r.read_only, r)}
    ${vals ? `<div class="values">${vals}</div>` : ""}${add}</div></div>`;
}

function portalsCard(p) {
  const title = esc(t("Portals"));
  const doc = `<a data-open="store">${esc(t("Documentation"))}</a>`;
  if (!p || p.error) {
    return card("portals", title, `<div class="pad note err">${esc(t("Cannot read the permission store:"))} ${esc(p ? p.error : "")}</div>`, doc);
  }
  let h = "";
  for (const r of p.rows) {
    const v = r.state.value;
    const btn = (val, label) => `<button data-portal="${esc(r.id)}" data-value="${val}" aria-pressed="${v === val}" ${busy ? "disabled" : ""}>${esc(label)}</button>`;
    let state = "";
    if (v === "ask") state = t("Stored as “ask”");
    if (r.state.accuracy && v === "yes" && r.state.accuracy !== "EXACT") state = t("Allowed accuracy: {0}", r.state.accuracy);
    if (r.state.raw && !v) state = t("The stored value is not recognised ({0}); the portal treats it as not set", r.state.raw.join(","));
    h += `<div class="item${r.obsolete ? " off" : ""}"><div class="txt"><div class="label">${esc(bt(r.label))}</div>
      <div class="desc">${esc(bt(r.description))}</div>
      <div class="${r.obsolete ? "why" : "note"}">${esc(bt(r.unset))}</div>${state ? `<div class="note warn">${esc(state)}</div>` : ""}</div>
      <div class="seg">${btn("yes", t("Allow"))}${btn("no", t("Deny"))}${btn("", t("Not set"))}</div></div>`;
  }
  return card("portals", title, h, doc);
}

function effectiveCard(d) {
  return card("effective", `${esc(t("Effective permissions"))} <span class="note">${esc(d.global ? t("The global override's content") : t("the same as flatpak info --show-permissions prints"))}</span>`,
    `<pre class="effective">${esc(d.effective || t("(none)"))}</pre>`);
}

// ---------- mise ----------

// miseCard is an app's mise tab: the switch (FLATPARK_MISE in the
// override), the tools the app's own global config asks for, and what the
// app's own mise does to them in management mode, with its output while
// it runs.
function miseCard(m, a) {
  const doc = `<a data-open="mise">${esc(t("Documentation"))}</a>`;
  const job = m.job, running = !!(job && job.running);
  const act = mgmt && mgmt.active, run = act && m.on && !busy && !running;
  const dis = (ok) => (ok ? "" : `disabled${act ? "" : offTitle(mgmt)}`);
  const below = !m.on && m.source && m.source !== "user-app";
  // A config file, by its name in the config directory or its path; paths
  // in the home directory are written with ~.
  const home = m.data_dir.split("/.var/app/")[0];
  const conf = (name, path) => `<a data-miseconf="${esc(path || m.config_dir + "/" + name)}" title="${esc(t("Show the file"))}">${esc(name || (path.startsWith(home + "/") ? "~" + path.slice(home.length) : path))}</a>`;
  let h = `<div class="pad"><div class="gatesw"><label class="switch"><input type="checkbox" data-misesw ${m.on ? "checked" : ""} ${busy ? "disabled" : ""}><span></span></label>
    <div class="grow"><b>${esc(m.on ? t("On") : t("Off"))}</b>
    <div class="note">${esc(m.on ? t("Tools installed with mise come first in the app's PATH.") : t("The app runs as if mise were not there; the installed tools are kept."))}</div>
    ${below ? `<div class="note">${esc(t("FLATPARK_MISE={0} comes from {1}; switching on unsets it in this app's override.", m.value, srcName(m.source)))}</div>` : ""}
    <div class="note">${esc(t("Each app has its own tools, in its own folder; other apps do not see them."))}</div></div></div>`;
  if (!m.extension) h += `<div class="banner">${esc(t("org.flatpark.Mise is not installed: flatpak installs it with the app; update or reinstall {0} to get it.", a.name))}</div>`;
  for (const e of m.errors || []) h += `<div class="banner err"><code>${esc(e)}</code></div>`;
  if (!m.seeded && (m.suggested || []).length) h += `<div class="banner info">${esc(t("The package suggests {0}; they are added to the app's mise config the first time mise runs in it. Install them with Install missing tools.", m.suggested.join(listSeparator())))}</div>`;
  h += `</div>`;
  const tools = m.tools || [];
  if (!tools.length) h += `<div class="pad note">${esc(t("The app's global mise config has no tools."))}</div>`;
  h += tools.map((x) => {
    const vs = x.versions.map((v) => `<span class="mver"><code>${esc(v.version)}</code>${(v.aliases || []).length ? ` <span class="note">${esc(v.aliases.join(", "))}</span>` : ""}
      <button class="gx" data-miseop="uninstall" data-tool="${esc(x.name)}" data-ver="${esc(v.version)}" title="${esc(t("Uninstall {0}", x.name + "@" + v.version))}" aria-label="${esc(t("Uninstall {0}", x.name + "@" + v.version))}" ${dis(run)}>×</button></span>`).join(" ");
    return `<div class="item"><div class="txt"><div class="label"><code>${esc(x.name)}</code>${x.full && x.full !== x.name ? ` <span class="note">${esc(x.full)}</span>` : ""}
      ${x.versions.length ? "" : ` <span class="badge warn">${esc(t("not installed"))}</span>`}</div>
      <div class="desc">${esc(t("Global config asks for {0}", x.requested || "latest"))} <span class="note">(${conf(x.config)})</span></div>${vs ? `<div class="desc">${vs}</div>` : ""}</div>
      <div class="ctl"><button class="btn small" data-miseop="unuse" data-tool="${esc(x.name)}" ${dis(run)}>${esc(t("Remove"))}</button></div></div>`;
  }).join("");
  if (m.others) h += `<div class="pad note">${esc(t("{0} more tools come from other mise configs:", m.others))} ${(m.other_configs || []).map((p) => conf("", p)).join(" · ") || esc(t("(none found)"))}</div>`;
  h += `<div class="pad"><form class="add" data-miseuse><input placeholder="${esc(t("Tool, such as node@24 or aqua:cli/cli"))}" spellcheck="false" ${dis(run)}><button class="btn small" ${dis(run)}>${esc(t("Install"))}</button></form>
    <div class="note">${esc(t("Runs mise use -g in the app: installs the tool and adds it to the app's global config."))} <a data-url="${MISE_REGISTRY}" title="${MISE_REGISTRY}">${esc(t("Tools you can install"))}</a></div></div>`;
  h += `<div class="pad btnrow"><button class="btn small" data-miseop="install" ${dis(run && m.missing > 0)}>${esc(m.missing ? t("Install missing tools ({0})", m.missing) : t("Install missing tools"))}</button>
    <button class="btn small" data-miseop="prune" ${dis(run)}>${esc(t("Remove unused versions"))}</button>
    <button class="btn small danger" data-miseop="delete" ${dis(act && !busy && !running)}>${esc(t("Delete all mise data"))}</button>${act ? "" : mgmtNote(mgmt)}</div>`;
  if (act && !m.on) h += `<div class="pad note">${esc(t("mise is off for this app: switch it on to install or remove tools."))}</div>`;
  h += `<div class="pad" id="misejob">${miseJobHTML(job)}</div>`;
  // A folder mise has not made yet cannot be opened.
  const opn = (p, ok) => `<button class="btn small" data-opendir="${esc(p)}" ${ok ? "" : `disabled title="${esc(t("Not created yet"))}"`}>${esc(t("Open"))}</button>`;
  const none = (ok) => (ok ? "" : ` <span class="note">(${esc(t("not created yet"))})</span>`);
  h += `<div class="pad mdirs"><span>${esc(t("Data"))}</span><span><code class="path">${esc(m.data_dir)}</code>${none(m.data_exists)}</span>${opn(m.data_dir, m.data_exists)}
    <span>${esc(t("Config"))}</span><span><code class="path">${esc(m.config_dir)}</code>${none(m.config_exists)}${(m.configs || []).length ? `<div class="note">${m.configs.map((c) => conf(c.name)).join(" · ")}</div>` : ""}</span>${opn(m.config_dir, m.config_exists)}</div>`;
  if (running) misePoll(detail.key);
  return tabCard("mise", "mise", h, doc);
}

const MISE_REGISTRY = "https://mise.jdx.dev/registry.html";

// miseHidden are the apps whose finished job the user closed.
const miseHidden = new Set();
// misePolling are the apps whose job is being followed.
const misePolling = new Set();

// miseLog is mise's output as a terminal would leave it: escape codes
// out, a line rewritten after \r shows its last state.
function miseLog(s) {
  return (s || "").replace(/\x1b\[[0-9;?]*[A-Za-z]/g, "").split("\n").map((l) => l.split("\r").filter((x) => x !== "").pop() || "").join("\n");
}

// miseJobHTML is the job's state: while it runs a progress bar and the
// output as it comes; when done, how it ended with the output.
function miseJobHTML(j) {
  if (!j || (!j.running && miseHidden.has(detail && detail.key))) return "";
  // The command as the user would type it in the app: mise and its
  // arguments (they follow --cwd=/ and the app id); delete's rm as it is.
  const c = j.command || [], i = c.indexOf("--cwd=/");
  const shown = i >= 0 ? "mise " + c.slice(i + 2).join(" ") : c.filter((x) => x !== "flatpak-spawn" && x !== "--host").join(" ");
  const r = j.result || {};
  const head = j.running ? `<span class="spin"></span>${esc(t("Running"))}: <code>${esc(shown)}</code>`
    : `<b class="${r.ok ? "" : "err"}">${esc(r.ok ? t("Done") : t("mise failed"))}</b> <code>${esc(shown)}</code>${r.ok ? "" : ` <span class="note">${esc(r.error || "")}</span>`}
      <button class="btn small" data-act="mise-job-close">${esc(t("Close"))}</button>`;
  const log = miseLog(j.output).trim();
  return `<div class="mjob">${head}${j.running ? `<div class="mprog"><span></span></div>` : ""}${log ? `<pre class="output">${esc(log)}</pre>` : ""}</div>`;
}

// misePoll follows an app's job until it is done, drawing its part of
// the tab in place (the rest of the page is left as it is); then reads
// the page again.
async function misePoll(key) {
  if (misePolling.has(key)) return;
  misePolling.add(key);
  try {
    for (;;) {
      await new Promise((r) => setTimeout(r, 400));
      let j;
      try { j = await call("MiseJob", key); } catch (e) { break; }
      if (detail && detail.key === key && detail.mise) {
        detail.mise.job = j;
        const el = document.getElementById("misejob");
        if (el && j && j.running) {
          const pre = el.querySelector("pre");
          const atEnd = !pre || pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 4;
          el.innerHTML = miseJobHTML(j);
          const np = el.querySelector("pre");
          if (np && atEnd) np.scrollTop = np.scrollHeight;
        }
      }
      if (!j || !j.running) {
        if (j && j.result) j.result.ok ? toast(t("Done")) : toast(t("mise failed"), true);
        break;
      }
    }
  } finally {
    misePolling.delete(key);
  }
  if (detail && detail.key === key) {
    try { detail = await call("Detail", key); } catch (e) { /* keep the page */ }
    patchRow();
    renderDetail();
    const pre = document.querySelector("#misejob pre");
    if (pre) pre.scrollTop = pre.scrollHeight;
  }
}

// miseConf shows one of the app's mise config files: its own are in
// the page; a tracked one is read when asked (on the host in management
// mode, when the sandbox cannot see it).
async function miseConf(path) {
  if (!detail || !detail.mise) return;
  const m = detail.mise, key = detail.key;
  const own = (m.configs || []).find((x) => x.path === path);
  let content = own ? own.content : null, err = "";
  if (!own) {
    try {
      const r = await call("MiseConfigFile", key, path);
      if (r.error) err = r.code === "management" ? t("The sandbox cannot read this file; with management mode Parkland reads it on the host.") : r.error;
      else content = r.content;
    } catch (e) { err = String(e.message || e); }
  }
  const d = $("#dlg");
  d.innerHTML = `<h2>${esc(path.split("/").pop())}</h2><div><code class="path">${esc(path)}</code></div>
    ${err ? `<div class="banner">${esc(err)}</div>` : `<pre class="output tall">${esc(content || t("(empty file)"))}</pre>`}
    <div class="row">${own ? `<button class="btn" data-opendir="${esc(m.config_dir)}">${esc(t("Open folder"))}</button>` : ""}<button class="btn primary" data-ans="ok">${esc(t("Close"))}</button></div>`;
  d.querySelector('[data-ans="ok"]').onclick = () => d.close();
  d.oncancel = null;
  d.showModal();
}

// srcName is a layer's name in words.
function srcName(s) {
  return ({ manifest: t("the manifest"), "system-global": t("the system global override"), "system-app": t("the system override"),
    "user-global": t("the global override"), "user-app": t("the app's override") })[s] || s;
}

// setMise switches mise on or off for the shown app.
async function setMise(on) {
  if (!detail || busy) return;
  busy = true;
  try {
    const r = await call("SetMise", detail.key, on, detail.revision);
    if (r.detail) detail = r.detail;
    if (!r.error) edited.add(detail.key);
    if (r.conflict) toast(t("The file changed outside; reloaded from disk, this change was not written."), true);
    else if (r.error) toast(t("Not changed: {0}", r.error), true);
  } catch (e) {
    toast(String(e.message || e), true);
  } finally {
    busy = false;
  }
  patchRow();
  renderDetail();
}

// miseRun starts a change of the app's tools in its own mise (management
// mode), after asking for what cannot be undone; the tab then shows its
// output until it is done.
async function miseRun(op, tool, version) {
  if (!detail || !detail.mise || busy) return;
  const m = detail.mise, name = detail.app.name, key = detail.key;
  const spec = version ? `${tool}@${version}` : tool;
  const confirm = {
    uninstall: [t("Uninstall {0}?", spec), t("The version is deleted from {0}; the global config is left as it is.", name), t("Uninstall")],
    unuse: [t("Remove {0}?", tool), t("{0} is taken out of the app's global config, and its versions that no config uses any more are uninstalled.", tool), t("Remove")],
    prune: [t("Remove unused versions?"), t("mise uninstalls the versions that no config it knows of uses (the global config and the projects it has seen)."), t("Remove")],
    delete: [t("Delete all mise data of {0}?", name), `${t("Everything mise installed and configured in the app is deleted, the package's suggested tools included; they come back the next time mise runs in it.")} ${t("If it is running, quit it first.")}`, t("Delete")],
  }[op];
  if (confirm) {
    const paths = op === "delete" ? `<p><code class="path">${esc(m.data_dir)}</code><br><code class="path">${esc(m.config_dir)}</code></p>` : "";
    if (!(await ask(confirm[0], `${paths}<p class="note">${esc(confirm[1])}</p>`, confirm[2]))) return;
  }
  let r;
  try { r = await call("MiseStart", key, { op, tool: tool || "", version: version || "" }); } catch (e) { r = { error: String(e.message || e) }; }
  if (r.error) {
    toast(r.code === "management" ? t("needs management mode") : r.code === "busy" ? t("mise is still running for this app") : r.error, true);
    return;
  }
  miseHidden.delete(key);
  if (detail && detail.key === key && detail.mise) detail.mise.job = r.job;
  renderDetail();
  const el = document.getElementById("misejob");
  if (el) el.scrollIntoView({ behavior: "smooth", block: "nearest" });
}

// ---------- gate ----------

// PLACES: where a command always runs, by the list of config.yaml that
// says so.
const PLACES = { forward: () => t("Run on the host"), local: () => t("Stay in the sandbox"), shims: () => t("Add a shim") };

// gateNames is the lists of the panel as one: each name once, with the
// list that decides (local wins; a shim goes to the host at every level,
// forward not), then the global names the app dropped.
function gateNames(p) {
  const m = new Map();
  for (const list of ["local", "shims", "forward"]) for (const n of p[list] || []) if (!n.removed && !m.has(n.name)) m.set(n.name, { ...n, list });
  for (const list of ["local", "shims"]) for (const n of p[list] || []) if (n.removed && !m.has(n.name)) m.set(n.name, { ...n, list });
  return [...m.values()].sort((a, b) => (a.name < b.name ? -1 : 1));
}

// gateCommands is that list, a row for each command: its place to pick,
// and × (a global one is dropped for the app) or, dropped, putting it back.
function gateCommands(p, edit) {
  const lists = p.app ? ["forward", "local", "shims"] : ["local", "shims"]; // forward is per app
  const dis = edit ? "" : "disabled";
  const rows = gateNames(p).map((n) => {
    const place = (list, inner, attr) => `<button data-gateop="place" data-list="${list}" data-name="${esc(n.name)}" ${attr} ${dis}>${inner}</button>`;
    const notes = [];
    if (n.removed) notes.push(esc(t("Not used for this app")));
    else {
      if (n.inherited) notes.push(esc(t("From the global settings")));
      if (n.list === "forward" && p.forward_unused) notes.push(`<span class="note warn">${esc(t("Not used with \"{0}\"", levelName(p.level)))}</span>`);
      if (n.lookup === "found" && n.path !== n.name) notes.push(`<code>${esc(n.path)}</code>`);
      if (n.lookup === "missing") notes.push(`<span class="err">${esc(t("Not found on the host"))}</span>`);
    }
    const path = n.name.includes("/"); // only forward takes paths
    const ctl = n.removed ? place(n.list, esc(t("Put back")), `class="btn small"`)
      : `<select data-gateplace="${esc(n.name)}" aria-label="${esc(n.name)}" ${dis}>${lists.map((l) => `<option value="${l}" ${l === n.list ? "selected" : ""} ${path && l !== "forward" ? "disabled" : ""}>${esc(PLACES[l]())}</option>`).join("")}</select>
      ${place("", "×", `class="gx" title="${esc(t("Remove {0}", n.name))}" aria-label="${esc(t("Remove {0}", n.name))}"`)}`;
    return `<div class="gcmd${n.removed ? " rm" : ""}"><code>${esc(n.name)}</code><span class="note">${notes.join(" · ")}</span>${ctl}</div>`;
  }).join("");
  return `<div class="pad"><div class="ghead"><b>${esc(t("Command rules"))}</b></div>
    <div class="note">${esc(t("Set where single commands run. Shims also work in processes gate cannot follow, such as VS Code extensions."))}</div>
    ${rows ? `<div class="gcmds">${rows}</div>` : ""}
    ${edit ? `<form class="add" data-gateadd><input placeholder="${esc(t("Command name"))}" spellcheck="false"><button class="btn small">${esc(t("Add"))}</button></form>` : ""}</div>`;
}

// addCommand adds a name where it goes to the host: forward, or shims where
// forward has no effect (the global page, level explicit).
function addCommand(name) {
  const p = detail.gate;
  if (gateNames(p).some((n) => n.name === name && !n.removed)) return toast(t("{0} is in the list already", name), true);
  const host = p.app && (!p.forward_unused || name.includes("/"));
  return gateSet({ op: "place", list: host ? "forward" : "shims", name });
}

// gateProblems: the file cannot be used (the panel is then read-only),
// or has warnings.
function gateProblems(p) {
  let h = "";
  if (!p.editable) {
    h += `<div class="banner">${esc(p.newer ? t("config.yaml has keys this version does not know, probably from a newer gate; update Parkland.")
      : t("config.yaml has errors, so this is read-only; fix the file and come back to reload it."))}
      ${(p.problems || []).map((x) => `<div class="note err">${esc(x)}</div>`).join("")}
      ${!p.newer && (p.problems || []).length ? `<div class="note">${esc(p.strict ? t("The file has an error; the host side runs at level explicit.") : t("The file has an error; the host side runs with the defaults."))}</div>` : ""}</div>`;
  }
  for (const x of p.warnings || []) h += `<div class="note warn">${esc(x)}</div>`;
  return h;
}

// LEVEL_NAMES say what a level sends to the host; its id is config.yaml's.
const LEVEL_NAMES = {
  explicit: () => t("Explicit calls"),
  listed: () => t("Chosen commands"),
  fallback: () => t("Missing commands"),
  full: () => t("Host first"),
};
const levelName = (id) => (LEVEL_NAMES[id] ? LEVEL_NAMES[id]() : id || "");

// levelCards are the four levels to pick from (off is the switch, not a
// level), each with what it exposes; picking one makes the change.
function levelCards(p, current, edit) {
  return `<div class="levels" role="radiogroup">${p.levels.map((l) => `<div class="level${l.id === current ? " cur" : ""}${edit ? "" : " ro"}" ${edit && l.id !== current ? `data-gatelevel="${l.id}"` : ""} role="radio" aria-checked="${l.id === current}" aria-disabled="${!edit}">
    <input type="radio" tabindex="-1" ${l.id === current ? "checked" : ""} ${edit ? "" : "disabled"}>
    <div class="lines"><div><b>${esc(levelName(l.id))}</b> <code>${l.id}</code></div><div class="m">${esc(bt(l.exposes))}</div></div>
    ${p.suggested && p.suggested.level === l.id ? `<span class="badge sug" title="${esc(t("The level the packager suggests"))}">${esc(t("suggested"))}</span>` : ""}</div>`).join("")}</div>`;
}

// gateSuggestion is the packager's gate suggestion from the
// app's metainfo (flatpark::gate::*); switching on starts from it.
function gateSuggestion(p) {
  const s = p.suggested;
  if (!s) return "";
  const lists = [["local", s.local], ["forward", s.forward], ["shims", s.shims]].filter(([, v]) => v && v.length)
    .map(([k, v]) => `<b>${esc(PLACES[k]())}</b> ${v.map((n) => `<code>${esc(n)}</code>`).join(" ")}`).join(" · ");
  const note = L(s.note);
  return `<div class="suggest"><div><span class="badge sug">${esc(t("Packager's suggestion"))}</span>${s.level ? ` ${esc(t("Level"))} <b>${esc(levelName(s.level))}</b>` : ""}${lists ? " · " + lists : ""}</div>
    ${note ? `<div class="note">${esc(note)}</div>` : ""}${(s.problems || []).map((x) => `<div class="note warn">${esc(x)}</div>`).join("")}</div>`;
}

const GATE_RISK = () => t("Grants talk to org.freedesktop.Flatpak: processes in the sandbox can run commands on the host through flatpak-spawn.");

// GATE_EXPERIMENTAL says gate is experimental, by the switch
// and in the question before switching on: switch it off to compare, and
// report to gate rather than to the app's upstream.
const GATE_ISSUES = "https://github.com/flatpark/gate/issues";
const GATE_EXPERIMENTAL = () => `${esc(t("Experimental: if the app misbehaves, report it to gate first; we will rule gate out before anything else."))}
  <a data-url="${GATE_ISSUES}" title="${GATE_ISSUES}">${esc(t("Report a gate problem"))}</a>`;

// gateSwitch is the switch row of an app's card.
function gateSwitch(p) {
  const can = !p.self && (p.on || p.newest) && !busy;
  const state = p.self ? t("Parkland itself has no switch.")
    : p.on ? t("On")
    : p.newest ? t("Off") : t("Off; this Parkland carries no gate and none is deployed on this machine, so it cannot be switched on.");
  return `<div class="gatesw"><label class="switch"><input type="checkbox" data-gatesw ${p.on ? "checked" : ""} ${can ? "" : "disabled"}><span></span></label>
    <div class="grow"><b>${esc(state)}</b>${p.on ? gateStatus(p) : ""}<div class="note">${esc(GATE_RISK())}</div>
    ${p.self ? "" : `<div class="note warn">${GATE_EXPERIMENTAL()}</div>`}</div></div>`;
}

// gateBanners are what is wrong with an app switched on, each with its
// one-click repair where there is one.
function gateBanners(p, edit) {
  let h = "";
  const b = (text, btn) => `<div class="banner fixrow"><span>⚠ ${esc(text)}</span>${btn || ""}</div>`;
  const op = (o, label) => `<button class="btn small" data-gateop="${o}" ${edit ? "" : "disabled"}>${esc(label)}</button>`;
  if (p.blocked === "global") h += b(t("Blocked by the global settings: the global override denies org.freedesktop.Flatpak, so gate does nothing. Change it back in the global settings, or grant it to this app alone on the Permissions tab."));
  else if (p.blocked === "user") h += b(t("The app's override takes org.freedesktop.Flatpak away (the switch leaves your own entries alone), so gate does nothing."));
  if (p.payload_missing) h += b(t("Payload {0} is gone: every process of the app prints an ld.so error line.", p.version), op("repair", t("Deploy again")));
  else if (p.outdated) h += `<div class="banner info fixrow"><span>${esc(t("A newer payload is available: {0} (now {1}).", p.newest, p.version))}</span>${op("upgrade", t("Upgrade"))}</div>`;
  if (p.level === "off") h += b(t("config.yaml gives the app level off: the switch is on, but nothing goes to the host. Pick a level."));
  if (p.no_policy) h += b(t("No policy file (the app runs at explicit until the host side first answers); opening Parkland again writes it."));
  return h;
}

// tabCard is a card that is the whole of a tab: no folding.
function tabCard(id, title, body, extra = "") {
  return `<section class="card" id="sec-${esc(id)}"><h2><span class="grow">${title}</span>${extra}</h2><div class="body">${body}</div></section>`;
}

function gateCard(p, a) {
  const edit = p.editable && !busy;
  const doc = `<a data-open="gate">${esc(t("Documentation"))}</a>`;
  let h = `<div class="pad">${gateSwitch(p)}${gateMessage()}`;
  if (!p.on) {
    h += gateSuggestion(p) + `</div>`;
    return tabCard("gate", "Gate", h, doc);
  }
  h += gateBanners(p, edit) + gateProblems(p) + gateSuggestion(p) + `</div>`;

  h += `<div class="pad"><div class="ghead"><b>${esc(t("Forwarding level"))}</b></div>
    ${levelCards(p, p.level, edit)}</div>`;

  h += gateCommands(p, edit);

  const sel = (name, opts) => `<select name="${name}">${opts.map(([v, l]) => `<option value="${v}" ${routeQ[name] === v ? "selected" : ""}>${esc(l)}</option>`).join("")}</select>`;
  let route = `<form class="route" data-route><input class="cmdline" name="command" placeholder="git status" value="${esc(routeQ.command)}" spellcheck="false"><button class="btn small">${esc(t("Preview"))}</button>
    <div class="assume">${sel("level", [["", t("current level")], ...p.levels.map((l) => [l.id, levelName(l.id)])])}
    ${sel("sandbox_has", [["", t("sandbox has it: guess")], ["yes", t("sandbox has it")], ["no", t("sandbox lacks it")]])}
    ${sel("host_has", [["", t("host has it: guess")], ["yes", t("host has it")], ["no", t("host lacks it")]])}
    <input name="cwd" placeholder="${esc(t("working directory (default: home)"))}" value="${esc(routeQ.cwd)}" spellcheck="false"></div></form>`;
  if (routeRes) {
    const r = routeRes;
    route += `<div class="verdict">${r.error ? esc(r.error) : `→ <b class="${r.where}">${esc(r.where === "host" ? t("host") : t("sandbox"))}</b>${r.target ? ` <code>${esc(r.target)}</code>` : ""} · ${esc(reason(r.reason))}
      <div class="note">${esc(t("Level {0}; assuming the sandbox {1} it and the host {2} it.", levelName(r.level), r.sandbox_has ? t("has") : t("lacks"), r.host_has ? t("has") : t("lacks")))}${r.asked_host ? " " + esc(t("This step asks the host.")) : ""}</div>`}</div>`;
  }
  h += gateFold("route", t("Where a command goes"), route, !!routeRes);

  return tabCard("gate", "Gate", h, doc);
}

// gateFold is a part of the tab that is folded until opened (or open: it
// has something to show).
function gateFold(id, title, body, open) {
  return `<details class="pad gfold" data-gfold="${id}" ${open || gateOpen.has(id) ? "open" : ""}><summary>${esc(title)}</summary>${body}</details>`;
}

// gateStatus is the state of a switched-on app, below its switch.
function gateStatus(p) {
  const s = p.status;
  const parts = [`payload ${esc(p.version)}`];
  if (!s.error) parts.push(esc(s.exists ? t("last ran {0}", s.updated) : t("not run yet")));
  if (p.auto_shims >= 0) parts.push(esc(t("{0} automatic shims", p.auto_shims)));
  const added = (p.fs || []).map((x) => "--filesystem=" + x);
  if (p.talk_added) added.push("--talk-name=org.freedesktop.Flatpak");
  return `<div class="note">${parts.join(" · ")}</div>
    ${added.length ? `<div class="note">${esc(t("Permissions added"))}: ${added.map((x) => `<code>${esc(x)}</code>`).join(" ")}</div>` : ""}
    ${[s.error, s.config_error].filter(Boolean).map((x) => `<div class="note err">${esc(x)}</div>`).join("")}`;
}

// LEFTOVER words a leftover deploy.Check found, with its repair.
const LEFTOVER = {
  "payload-missing": [() => t("its payload is gone; every process of the app prints an ld.so error line"), () => t("Deploy again")],
  uninstalled: [() => t("the app is uninstalled, its override still has the switch's entries"), () => t("Remove the entries")],
  outdated: [() => t("uses an older payload"), () => t("Upgrade")],
  "no-policy": [() => t("no policy file"), () => t("Write it")],
  "old-name": [() => t("still switched on under the old name, flatpark-spawn"), () => t("Upgrade")],
};

// gateGlobalCard is the global gate tab: the payloads, the apps
// switched on, what is left over, and config.yaml's global settings.
function gateGlobalCard(p) {
  const edit = p.editable && !busy;
  const none = `<span class="note">${esc(t("(empty)"))}</span>`;
  let h = `<div class="pad">${gateMessage()}`;
  for (const l of p.leftovers || []) {
    const [what, fix] = LEFTOVER[l.kind] || [() => l.msg, () => t("Repair")];
    const who = l.key ? `<a data-key="${esc(l.key)}" data-tabto="gate">${esc(l.app)}</a>` : `<code>${esc(l.app)}</code>`;
    h += `<div class="banner fixrow"><span>⚠ ${who}: ${esc(what())}</span><button class="btn small" data-gateop="repair" data-name="${esc(l.app)}" ${busy ? "disabled" : ""}>${esc(fix())}</button></div>`;
  }
  const en = p.enabled || [];
  h += `<div class="kv">
    <span>ROOT</span><span><code>${esc(p.root)}</code></span>
    <span>${esc(t("Carried by Parkland"))}</span><span>${p.carried ? `<code>${esc(p.carried)}</code>` : `<span class="note">${esc(t("None (this build carries no payload)"))}</span>`}</span>
    <span>${esc(t("Deployed"))}</span><span>${(p.deployed || []).map((v) => `<code>${esc(v)}</code>${en.some((a) => a.version === v) ? "" : ` ${deployedNote(p, v)}`}`).join(" ") || none}
      <button class="btn small" data-gateop="gc" ${busy || !(p.deployed || []).length ? "disabled" : ""}>${esc(t("Remove old versions"))}</button></span>
    <span>${esc(t("Apps switched on"))}</span><span>${en.length ? en.map((a) => `${a.key ? `<a data-key="${esc(a.key)}" data-tabto="gate">${esc(a.name)}</a>` : `<code>${esc(a.id)}</code>`} <span class="note">${esc(levelName(a.level))} · ${esc(a.version)}</span>${(a.running || []).length ? ` <span class="note warn">${esc(t("still running on {0}; moves to {1} when it restarts", a.running.join(listSeparator()), a.version))}</span>` : ""}`).join("<br>") : none}</span></div>
    ${en.length ? `<div class="btnrow"><button class="btn small" data-gateop="off-all" ${busy ? "disabled" : ""}>${esc(t("Switch all off"))}</button><span class="note">${esc(t("Command rules are kept."))}</span></div>` : ""}</div>`;
  h += `<div class="pad"><code>${esc(p.config_path)}</code> ${p.config_exists ? "" : `<span class="note">(${esc(t("no such file, the defaults apply; created on the first change"))})</span>`}${gateProblems(p)}</div>`;
  h += `
    ${gateCommands(p, edit)}
    ${gateSearch(p, edit)}`;
  return card("ggate", esc(t("Gate global settings")), h, `<a data-open="gate">${esc(t("Documentation"))}</a>`);
}

// deployedNote says what keeps a deployed payload no override names, as
// "Remove old versions" decides: running apps still use it, it is kept
// (the newest, or the newest two while running apps cannot be seen), or
// it is unused and goes.
function deployedNote(p, v) {
  const b = (p.busy || []).find((x) => x.version === v);
  if (b) return `<span class="note warn">${esc(t("used by {0} until it restarts", b.apps.join(listSeparator())))}</span>`;
  if ((p.removable || []).includes(v)) return `<span class="note">${esc(t("unused"))}</span>`;
  const why = p.running_unknown ? t("Parkland cannot see which apps are running (the management mode is off), so the newest two versions are kept.") : t("The newest version is kept.");
  return `<span class="note" title="${esc(why)}">${esc(t("unused, kept"))}</span>`;
}

// DIRS: what a directory of the search path is there for.
const DIRS = { include_path: () => t("Look here"), exclude_path: () => t("Skip") };

// gateSearch is where the host side looks for a command: the login shell's
// PATH, then the directories to look in, never in those to skip.
function gateSearch(p, edit) {
  const dis = edit ? "" : "disabled";
  const dirs = new Map();
  for (const list of ["exclude_path", "include_path"]) for (const d of p[list] || []) if (!dirs.has(d)) dirs.set(d, list); // skipping wins
  const rows = [...dirs].sort((a, b) => (a[1] === b[1] ? 0 : a[1] === "include_path" ? -1 : 1)).map(([d, list]) => `<div class="gcmd"><code>${esc(d)}</code><span class="note"></span>
      <select data-gateplace="${esc(d)}" aria-label="${esc(d)}" ${dis}>${Object.keys(DIRS).map((l) => `<option value="${l}" ${l === list ? "selected" : ""}>${esc(DIRS[l]())}</option>`).join("")}</select>
      <button data-gateop="place" data-list="" data-name="${esc(d)}" class="gx" title="${esc(t("Remove {0}", d))}" aria-label="${esc(t("Remove {0}", d))}" ${dis}>×</button></div>`).join("");
  return `<div class="pad"><div class="ghead"><b>${esc(t("Search path"))}</b></div>
    <div class="gcmds"><div class="gcmd"><span>${esc(t("The login shell's PATH"))}</span><span class="note">${esc(t("Looked in first"))}</span>
      <label class="switch"><input type="checkbox" data-gatelogin aria-label="${esc(t("The login shell's PATH"))}" ${p.use_login_shell_path ? "checked" : ""} ${dis}><span></span></label></div>${rows}</div>
    ${edit ? `<form class="add" data-gatedir><input placeholder="${esc(t("Directory, such as /opt/tools/bin or ~/bin"))}" spellcheck="false"><button class="btn small">${esc(t("Add"))}</button></form>` : ""}</div>`;
}

// gateKeptDesc words what gate keeps for an app (GateUnused).
function gateKeptDesc(u) {
  const out = [];
  if (u.config) out.push("config.yaml: " + (u.settings || "apps." + u.id));
  if (u.dir) out.push(t("directory {0}", u.dir));
  if (u.status) out.push(t("status file {0}", u.status));
  if (u.on) out.push(t("the switch's entries in its override"));
  return out;
}

// gateUnusedCard lists what gate keeps for apps that are no longer
// installed or are switched off, to delete.
function gateUnusedCard(p) {
  const un = p.unused || [];
  let h = `<div class="pad note">${esc(t("Left by apps that are uninstalled or have gate off. No longer in effect."))}</div>`;
  if (!un.length) h += `<div class="pad note">${esc(t("No unused gate settings."))}</div>`;
  h += un.map((u) => `<div class="item"><div class="txt"><div class="label">${u.key ? `<a data-key="${esc(u.key)}" data-tabto="gate" title="${esc(u.id)}">${esc(u.name)}</a>` : `<code>${esc(u.id)}</code>`} <span class="badge">${esc(u.name ? t("switched off") : t("uninstalled"))}</span></div>
    <div class="desc">${gateKeptDesc(u).map((x) => esc(x)).join("<br>")}</div></div>
    <div class="ctl"><button class="btn small danger" data-gateop="delete-unused" data-name="${esc(u.id)}" ${busy || !p.editable ? "disabled" : ""}>${esc(t("Delete"))}</button></div></div>`).join("");
  if (un.length > 1) h += `<div class="pad btnrow right"><button class="btn small danger" data-gateop="delete-unused" data-name="*" ${busy || !p.editable ? "disabled" : ""}>${esc(t("Delete all"))}</button></div>`;
  return card("ggate-unused", esc(t("Unused gate settings")), h, un.length ? `<span class="badge mod n">${un.length}</span>` : "");
}

// gateMsg is what the last change of the panel said: when it takes
// effect, or why it was not made. It stays until another page is opened.
let gateMsg = null;
function gateMessage() {
  if (!gateMsg) return "";
  return `<div class="banner${gateMsg.err ? " err" : " info"}">${gateMsg.lines.map((l, i) => i ? `<div class="note${l.warn ? " warn" : ""}">${esc(l.text)}</div>` : `<b>${esc(l.text)}</b>`).join("")}</div>`;
}

// effectLines words a change's GateEffect (no backend text: the fields).
function effectLines(eff, name) {
  const out = [];
  if (eff.switched_on) out.push({ text: t("gate is on for {0}: {1}. Takes effect on restart.", name, levelName(eff.level)) });
  else if (eff.switched_off && eff.global) out.push({ text: t("gate is off for {0} apps; takes effect when they restart.", eff.apps || 0) });
  else if (eff.switched_off) {
    out.push({ text: t("gate is off for {0}; takes effect on restart.", name) });
    if (eff.kept) out.push({ text: t("Its command rules are kept.") });
  }
  else if (eff.deleted) out.push({ text: t("Deleted the gate settings of {0} apps.", eff.deleted) });
  else if (eff.tidied) {
    out.push({ text: (eff.removed || []).length ? t("Removed {0} items.", eff.removed.length) : t("No old versions to remove.") });
    for (const b of eff.busy || []) out.push({ text: t("{0} is kept: {1} still runs on it. Remove it after restarting them.", b.version, b.apps.join(listSeparator())) });
  }
  else if (eff.rewrote && !eff.changed) out.push({ text: t("The override's entries were updated (payload {0}); takes effect when {1} restarts.", eff.version || "", name || t("these apps")) });
  else if (eff.changed) {
    const who = eff.global ? t("the apps switched on") : name;
    if (eff.restart) out.push({ text: t("Saved; restart {0} for it to take effect.", who) });
    else if (eff.narrower) out.push({ text: t("Saved; takes effect within about 30 seconds, or at once when {0} restarts.", who) });
    else if (eff.wider) out.push({ text: t("Saved; takes effect on {0}'s next request.", who) });
    else out.push({ text: t("Saved.") });
    if (eff.rewrote) out.push({ text: t("Access to your home directory and /tmp changed with it.") });
  } else if (eff.version && !eff.global) out.push({ text: t("Up to date: payload {0}.", eff.version) });
  else out.push({ text: t("No change.") });
  if (eff.global && eff.apps && !eff.switched_off) out.push({ text: t("Synced {0} apps switched on.", eff.apps) });
  for (const e of eff.errors || []) out.push({ text: e, warn: true });
  return out;
}

// ---------- about ----------

// blocks lays out a description (paragraphs and lists, plain text from the
// backend, keyed by UI language code), English when there is no
// translation.
function blocks(desc) {
  if (!desc) return "";
  const cur = desc[getLang()];
  const b = (cur && cur.length ? cur : desc.en) || [];
  return b.map((x) => x.kind === "p" ? `<p>${esc(x.text)}</p>`
    : `<${x.kind === "ol" ? "ol" : "ul"}>${(x.items || []).map((li) => `<li>${esc(li)}</li>`).join("")}</${x.kind === "ol" ? "ol" : "ul"}>`).join("");
}

const URLS = {
  homepage: "Website", bugtracker: "Report a problem", help: "Help", donation: "Donate", translate: "Translate",
  "vcs-browser": "Source code", faq: "FAQ", contact: "Contact", contribute: "Contribute",
};

// REGISTRY is where a FlatPark app's manifest lives (registry/<id>/).
const REGISTRY = "https://github.com/flatpark/flatpark/tree/main/registry/";
// RELEASES_SHOWN: the About tab lists the latest releases only.
const RELEASES_SHOWN = 5;

function fmtDate(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  return isNaN(d) ? iso : d.toLocaleString(localeTag(), { dateStyle: "medium", timeStyle: "short" });
}

function releaseHTML(r, open, extra) {
  const body = blocks(r.description);
  return `<details class="rel"${open ? " open" : ""}><summary><b>${esc(r.version)}</b>${r.date ? `<span class="note">${esc(r.date)}</span>` : ""}
    ${r.type && r.type !== "stable" ? `<span class="badge">${esc(r.type)}</span>` : ""}${extra}</summary>
    <div class="desc">${body || `<p class="note">${esc(t("No release notes."))}</p>`}</div></details>`;
}

function aboutTab(d) {
  const ab = d.about;
  if (!ab) return "";
  let h = "";
  if (ab.newer && ab.newer.length) {
    h += `<div class="banner info"><b>${esc(t("Version {0} is available", ab.newer[0].version))}</b> <span class="note">${esc(t("The remote {0} has a newer version than the installed {1}.", ab.origin, ab.version))}</span></div>`;
  }
  const summary = L(ab.summary);
  let desc = summary ? `<p class="summary">${esc(summary)}</p>` : "";
  desc += blocks(ab.description) || `<p class="note">${esc(ab.metainfo ? t("The metainfo has no description.") : t("This app has no metainfo file."))}</p>`;
  if (ab.metainfo_error) desc += `<p class="note err">${esc(ab.metainfo_error)}</p>`;
  const kv = [];
  if (ab.developer) kv.push([t("Developer"), esc(ab.developer)]);
  if (ab.project_license) kv.push([t("License"), `<code>${esc(ab.project_license)}</code>`]);
  if ((ab.categories || []).length) kv.push([t("Categories"), ab.categories.map((c) => `<span class="badge">${esc(c)}</span>`).join(" ")]);
  if (kv.length) desc += `<div class="kv">${kv.map(([k, v]) => `<span>${esc(k)}</span><span>${v}</span>`).join("")}</div>`;
  h += card("about-desc", esc(t("Description")), `<div class="pad prose">${desc}</div>`);

  const links = (ab.urls || []).map((u) => `<button class="btn small" data-url="${esc(u.url)}" title="${esc(u.url)}">${esc(URLS[u.type] ? t(URLS[u.type]) : u.type)}</button>`);
  if (ab.origin === "flatpark") links.push(`<button class="btn small" data-url="${esc(REGISTRY + d.app.id)}" title="${esc(REGISTRY + d.app.id)}">manifest</button>`);
  links.push(`<button class="btn small" data-act="appstream">${esc(t("Show in Software"))}</button>`);
  h += card("about-links", esc(t("Links")), `<div class="pad btnrow">${links.join("")}</div>`);

  const inst = [[t("ref"), `<code>${esc(ab.ref)}</code>`], [t("commit"), `<code>${esc(ab.commit || "")}</code>`],
    [t("from"), esc(ab.origin || t("local"))], [t("Installation"), esc(ab.installation)], [t("Installed"), esc(fmtDate(ab.installed))]];
  if (ab.runtime) inst.push(["runtime", `<code>${esc(ab.runtime)}</code>`]);
  h += card("about-install", esc(t("Installation info")), `<div class="pad"><div class="kv">${inst.map(([k, v]) => `<span>${esc(k)}</span><span>${v}</span>`).join("")}</div></div>`);
  if (d.app.patch) h += patchCard(d.app);

  const rel = [];
  for (const r of ab.newer || []) rel.push(releaseHTML(r, false, `<span class="badge warn">${esc(t("not installed"))}</span>`));
  (ab.releases || []).forEach((r, i) => rel.push(releaseHTML(r, i === 0, i === 0 ? `<span class="badge fp">${esc(t("installed"))}</span>` : "")));
  rel.splice(RELEASES_SHOWN);
  h += card("about-releases", esc(t("Releases")), rel.length ? `<div class="pad rels">${rel.join("")}</div>` : `<div class="pad note">${esc(t("The metainfo lists no releases."))}</div>`);
  return h;
}

// patchCard is the About tab's account of the app's rpak patches: what
// upstream built and what rpak changed, read from rpak's patches file.
function patchCard(a) {
  const p = a.patch;
  let h = "";
  if (p.lost) h += `<div class="banner"><b>${esc(t("Patch gone"))}</b> <span class="note">${esc(t("The deployed app does not match rpak's record: it was probably updated or reinstalled with plain flatpak. rpak update applies the patch again."))}</span></div>`;
  const kv = [];
  if (p.remote) kv.push([t("Upstream remote"), esc(p.remote)]);
  if (p.runtime) {
    kv.push([t("Upstream runtime"), `<code>${esc(p.original_runtime || "")}</code>`]);
    kv.push([t("Patched runtime"), `<code>${esc(p.runtime)}</code>`]);
    if (p.method) kv.push([t("Method"), `<code>${esc(p.method)}</code> <span class="note">${esc(p.method === "reexport" ? t("reexported through rpak-local") : t("metadata rewritten in place"))}</span>`]);
  }
  for (const s of p.sources || []) {
    kv.push([`extra-data <code>${esc(s.name)}</code>`, `<code>${esc(s.url)}</code>${s.base ? `<div class="note">${esc(t("upstream: {0}", s.base))}</div>` : ""}`]);
  }
  const other = (p.kinds || []).filter((k) => k !== "force-runtime" && k !== "extra-data");
  if (other.length) kv.push([t("Other patches"), other.map((k) => `<code>${esc(k)}</code>`).join(" ")]);
  h += `<div class="kv">${kv.map(([k, v]) => `<span>${k}</span><span>${v}</span>`).join("")}</div>`;
  h += `<div class="note">${esc(t("Experimental: the app was not tested this way and may break. Undo:"))} <code>rpak patch --reset ${esc(a.id)}</code></div>`;
  return card("about-patch", esc(t("rpak patch")), `<div class="pad">${h}</div>`);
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
  if (!m || !m.state) return `<span class="note">${esc(t("not measured"))}</span>`;
  if (m.state === "error") return `<span class="note err" title="${esc(m.error)}">${esc(t("could not be measured"))}</span>`;
  if (m.state === "running") return `<span class="note"><span class="spin"></span>${esc(t("measuring, {0} so far", fmtBytes(m.size.bytes)))}</span>`;
  const u = m.size.unreadable ? ` <span class="note warn" title="${esc(t("{0} directories unreadable, not counted", m.size.unreadable))}">⚠</span>` : "";
  return `<b title="${esc(t("{0} bytes, {1} files; {2} on disk", m.size.bytes, m.size.files, fmtBytes(m.size.allocated)))}">${esc(fmtBytes(m.size.bytes))}</b>${u}`;
}

const MODE = { ro: "read-only", rw: "read-write", create: "create" };
// mgmtNote is what a Disk tab says by its delete actions while the
// management mode is not active ("" when it is).
function mgmtNote(m) {
  if (!m || m.active) return "";
  if (m.requested) return `<span class="note warn">${esc(t("Management mode turned on; it takes effect when Parkland restarts."))}</span> <button class="btn small" data-act="restart">${esc(t("Restart now"))}</button>`;
  return `<span class="note">${esc(t("needs management mode"))}</span> <button class="btn small" data-mgmt="on">${esc(t("Turn on management mode"))}</button>`;
}
const offTitle = (m) => (m && m.active ? "" : ` title="${esc(t("needs management mode"))}"`);

function bars(items, total) {
  const max = Math.max(1, ...items.map((x) => x.bytes));
  return `<div class="bars">${items.map((x) => `<div class="bar"${x.key ? ` data-diskapp="${esc(x.key)}" role="button" tabindex="0"` : ""}>
    <span class="bl" title="${esc(x.title || x.label)}">${esc(x.label)}</span><span class="bt"><span style="width:${(100 * x.bytes / max).toFixed(1)}%"></span></span>
    <span class="bv">${esc(fmtBytes(x.bytes))}</span></div>`).join("")}</div>`;
}

function diskTab(d) {
  const x = disk && diskKey === d.key ? disk : null;
  if (!x) return `<div class="pad note">${esc(t("Reading"))}</div>`;
  if (x.error) return `<div class="banner err">${esc(x.error)}</div>`;
  const refresh = `<button class="btn small" data-act="disk-refresh" ${x.running ? "disabled" : ""}>${esc(t("Measure again"))}</button>`;
  let h = `<div class="btnrow right">${x.running ? `<span class="note"><span class="spin"></span>${esc(t("Measuring in the background"))}</span>` : ""}${refresh}</div>`;

  let app = `<div class="pad"><div class="kv"><span>${esc(t("Deployment"))}</span><span>${sizeOf(x.deploy)} <code class="path">${esc(x.deploy.path)}</code></span>`;
  if (x.runtime) {
    const r = x.runtime;
    app += `<span>runtime</span><span><code>${esc(r.ref)}</code> ${r.missing ? `<span class="note warn">${esc(t("not installed in a visible installation"))}</span>` : sizeOf(r) +
      ` <span class="note">${esc(r.shared_with ? t("shared with {0} other apps", r.shared_with) : t("used by this app only"))}</span>`}</span>`;
  }
  app += `</div><div class="note">${esc(t("Each inode counted once (as du -sb does): ostree's hard links are not counted twice."))}</div></div>`;
  h += card("disk-app", esc(t("The app")), app);

  let data;
  if (!x.data_exists) data = `<div class="pad note">${esc(t("No data directory yet (the app has not run, or its data was deleted)."))} <code>${esc(x.data.path)}</code></div>`;
  else {
    data = `<div class="pad"><div class="kv"><span>${esc(t("Total"))}</span><span>${sizeOf(x.data)} <code class="path">${esc(x.data.path)}</code></span></div>`;
    if (x.data.state === "done" && (x.data.children || []).length) data += bars(x.data.children.slice(0, 12).map((c) => ({ label: c.name, bytes: c.size.bytes })));
    const m = x.management, off = !m.active || x.self ? "disabled" : "";
    const cache = (x.data.children || []).find((c) => c.name === "cache");
    data += `<div class="btnrow"><button class="btn small" data-opendir="${esc(x.data.path)}">${esc(t("Open"))}</button>
      <button class="btn small" data-diskdel="${esc(x.data.path)}" data-cache="1" data-size="${cache ? cache.size.bytes : ""}" ${off}${offTitle(m)}>${esc(t("Clear cache"))}</button><button class="btn small danger" data-diskdel="${esc(x.data.path)}" data-size="${x.data.state === "done" ? x.data.size.bytes : ""}" ${off}${offTitle(m)}>${esc(t("Delete data"))}</button>${x.self ? `<span class="note">${esc(t("Parkland does not delete its own data"))}</span>` : mgmtNote(m)}</div></div>`;
  }
  h += card("disk-data", esc(t("Data directory")), data);

  let acc = "";
  if (x.user_dirs_guessed) acc += `<div class="pad note">${esc(t("The host's user-dirs.dirs cannot be read, so xdg-download and the like are guessed from their default names."))}</div>`;
  const access = x.access || [];
  if (!access.length) acc += `<div class="pad note">${esc(t("This app has no filesystem permissions; it reaches only the files you pick through portals."))}</div>`;
  acc += access.map((r) => {
    let size;
    if (r.host) size = `<span class="note">${esc(t("listed, not measured"))}</span>`;
    else if (r.unset) size = `<span class="note">${esc(t("not set; flatpak does not share it"))}</span>`;
    else if (r.measure) size = sizeOf(r.measure);
    else if (!r.readable && !x.management.active) size = `<span class="note" title="${esc(t("Parkland cannot read this path itself"))}">${esc(t("needs management mode to measure"))}</span>`;
    else if (!r.readable) size = `<button class="btn small" data-measure="${esc(r.path)}" title="${esc(t("Parkland cannot read this path itself; du measures it on the host"))}">${esc(t("Measure"))}</button>`;
    else size = `<button class="btn small" data-measure="${esc(r.path)}">${esc(t("Measure"))}</button>`;
    return `<div class="item"><div class="txt"><div class="label"><code>${esc(r.display)}</code><span class="badge mode">${esc(t(MODE[r.mode] || r.mode))}</span>${provBadges(r.prov, false)}</div>
      ${r.path ? `<div class="desc"><code class="path">${esc(r.path)}</code>${r.guessed ? ` <span class="badge warn">${esc(t("guessed"))}</span>` : ""}</div>` : ""}</div><div class="sz">${size}</div></div>`;
  }).join("");
  h += card("disk-access", esc(t("Directories it can reach")), acc);
  return h;
}

// globalDiskData is the GlobalDisk answer for the global Disk and Runtime
// tabs: [data, html to show instead (still loading or failed)].
function globalDiskData() {
  const x = disk && diskKey === "global" ? disk : null;
  if (!x) return [null, `<div class="pad note">${esc(t("Reading"))}</div>`];
  if (x.error) return [null, `<div class="banner err">${esc(x.error)}</div>`];
  return [x, ""];
}

const refreshRow = (x) => `<div class="btnrow right">${x.running ? `<span class="note"><span class="spin"></span>${esc(t("Measuring in the background"))}</span>` : ""}<button class="btn small" data-act="disk-refresh" ${x.running ? "disabled" : ""}>${esc(t("Measure again"))}</button></div>`;

function globalDiskTab() {
  const [x, wait] = globalDiskData();
  if (!x) return wait;
  let h = refreshRow(x);
  let va = `<div class="pad"><div class="kv"><span>${esc(t("Total"))}</span><span>${sizeOf(x.var_app)} <code class="path">${esc(x.var_app.path)}</code></span></div>`;
  if (x.var_app_error) va += `<div class="note err">${esc(x.var_app_error)}</div>`;
  const sized = (x.apps || []).filter((a) => a.sized && a.installed);
  if (sized.length) va += bars(sized.map((a) => ({ label: a.name || a.id, title: a.id, bytes: a.size.bytes, key: a.key })));
  va += `<div class="note">${esc(t("Click a row to open that app's Disk tab."))}</div></div>`;
  h += card("gdisk-apps", esc(t("App data (~/.var/app)")), va);

  let left = `<div class="pad note">${esc(t("Directories in ~/.var/app with no installed app (no visible installation has that id)."))}</div>`;
  if ((x.uncertain || []).length) left += `<div class="pad note warn">${esc(t("Some installations are not visible (installations.d); an app listed here may be installed there."))}</div>`;
  if (!x.leftovers.length) left += `<div class="pad note">${esc(t("No left-over data."))}</div>`;
  left += (x.leftovers || []).map((a) => `<div class="item"><div class="txt"><div class="label"><code>${esc(a.id)}</code></div>
    <div class="desc">${esc(t("Last changed: {0}", fmtDate(a.modified)))}</div></div>
    <div class="sz">${a.sized ? `<b>${esc(fmtBytes(a.size.bytes))}</b>` : sizeOf(x.var_app)}</div>
    <div class="ctl"><button class="btn small" data-opendir="${esc(a.path)}">${esc(t("Open"))}</button><button class="btn small danger" data-diskdel="${esc(a.path)}" data-size="${a.sized ? a.size.bytes : ""}" ${x.management.active ? "" : "disabled"}${offTitle(x.management)}>${esc(t("Delete"))}</button></div></div>`).join("");
  if (x.leftovers.length && !x.management.active) left += `<div class="pad">${mgmtNote(x.management)}</div>`;
  h += card("gdisk-left", esc(t("Left-over data")), left, x.leftovers.length ? `<span class="badge mod n">${x.leftovers.length}</span>` : "");

  const so = x.stale_overrides || [];
  let ov = `<div class="pad note">${esc(t("User overrides of apps no visible installation has; deleting them affects no other app."))}</div>`;
  if (so.length && (x.uncertain || []).length) ov += `<div class="pad note warn">${esc(t("Some installations are not visible (installations.d); an app listed here may be installed there."))}</div>`;
  if (!so.length) ov += `<div class="pad note">${esc(t("No unused overrides."))}</div>`;
  ov += so.map((o) => {
    const desc = [];
    if (o.path) desc.push(t("Last changed: {0}", fmtDate(o.modified)));
    if (o.parked) desc.push(t("{0} turned-off entries", o.parked.flags.length));
    return `<div class="item"><div class="txt"><div class="label"><code>${esc(o.id)}</code></div>
    <div class="desc">${esc(desc.join(" · "))}</div></div>
    <div class="ctl"><button class="btn small danger" data-ovdel="${esc(o.id)}">${esc(t("Delete"))}</button></div></div>`;
  }).join("");
  if (so.length > 1) ov += `<div class="btnrow right"><button class="btn small danger" data-ovdel="*">${esc(t("Delete all"))}</button></div>`;
  h += card("gdisk-overrides", esc(t("Unused overrides")), ov, so.length ? `<span class="badge mod n">${so.length}</span>` : "");
  return h;
}

// rtWhy says, in a line, what keeps a runtime installed (as
// `flatpak uninstall --unused` counts it); rtWhyAll lists it all.
const VIA = { pin: "Pin", runtime: "runs on it", sdk: "SDK", extension: "extension", "extra-data": "extra-data" };
function rtWhy(r) {
  if (r.unused) return t("nothing needs it");
  if (r.unverified) return t("nothing needs it; pins not checked");
  const by = {};
  for (const n of r.needed || []) (by[n.via] = by[n.via] || []).push(n);
  const parts = [];
  if (r.used_by.length) parts.push(t("used by {0} apps", r.used_by.length));
  if (by.sdk) parts.push(t("SDK of {0}", by.sdk.length));
  if (by.extension) parts.push(t("extension of {0}", by.extension.length));
  if (by["extra-data"]) parts.push(t("extra data of {0} needs it", by["extra-data"].length));
  if (!parts.length && (r.pins || []).length) parts.push(t("kept only because it is pinned"));
  return parts.join(" · ");
}
const rtWhyAll = (r) => (r.needed || []).map((n) => n.via === "pin" ? t("pinned: {0}", (r.pins || []).join(", ")) :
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
    const pinBtn = r.pins_unknown ? "" : `<button class="btn small" data-rtpin="${esc(r.path)}" data-on="${pinned ? "0" : "1"}" ${act ? "" : "disabled"}${offTitle(x.management)}>${esc(pinned ? t("Unpin") : t("Pin"))}</button>`;
    const del = r.unused ? `<button class="btn small danger" data-rtdel="${esc(r.path)}" ${act ? "" : "disabled"}${offTitle(x.management)}>${esc(t("Uninstall"))}</button>` : "";
    return `<div class="item"><div class="txt"><div class="label"><code>${esc(r.ref)}</code>
    ${r.unused ? `<span class="badge warn">${esc(t("unused"))}</span>` : ""}${r.unverified ? `<span class="badge">${esc(t("unchecked"))}</span>` : ""}${pinned ? `<span class="badge" title="${esc((r.pins || []).join("\n"))}">${esc(t("pinned"))}</span>` : ""}${r.extension_of ? `<span class="badge">${esc(t("extension"))}</span>` : ""}</div>
    <div class="desc" title="${esc(rtWhyAll(r))}">${esc(r.installation)} · ${esc(rtWhy(r))}</div></div>
    <div class="sz">${sizeOf(r)}</div><div class="ctl">${pinBtn}${del}</div></div>`;
  }).join("");
  const unused = (x.runtimes || []).filter((r) => r.unused);
  let rtFoot = "";
  if (unused.length) rtFoot = `<div class="pad btnrow"><button class="btn small danger" data-rtdel="*" ${act ? "" : "disabled"}${offTitle(x.management)}>${esc(t("Uninstall all unused runtimes ({0})", unused.length))}</button>${mgmtNote(x.management)}</div>`;
  if ((x.runtimes || []).some((r) => r.pins_unknown)) rtFoot += `<div class="pad note">${esc(t("The sandbox cannot read the pins: with management mode Parkland asks the host's flatpak; until then a runtime nothing needs is only marked unchecked."))}</div>`;
  rtFoot += `<div class="pad note">${esc(t("As flatpak uninstall --unused decides: apps and pinned runtimes are in use, and so are their runtimes, SDKs and extensions."))}</div>`;
  h += card("gdisk-runtimes", esc(t("Runtime")), (rts || `<div class="pad note">${esc(t("No runtimes found."))}</div>`) + rtFoot,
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
  flathub: { desc: "The main source of Flatpak apps; Parkland's runtime comes from it too" },
  flatpark: { desc: "Where Parkland comes from, with apps Flathub does not have" },
  "flathub-beta": { desc: "Beta builds of Flathub apps, used alongside Flathub" },
  "gnome-nightly": { desc: "Nightly builds of GNOME apps and runtimes: unstable, for development and testing" },
  cosmic: { desc: "System76's COSMIC desktop apps; some work well only on COSMIC" },
  appcenter: { desc: "elementary's app store, with apps made for elementary OS" },
  fedora: { desc: "Apps packaged by Fedora (an OCI registry), with some KDE apps Flathub does not have" },
};
const protectedTip = () => t("Parkland needs this remote (it comes from FlatPark, its runtime from Flathub): it cannot be deleted or disabled");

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
  if (!x) return `<div class="pad note">${esc(t("Reading"))}</div>`;
  if (x.error) return `<div class="banner err">${esc(x.error)}</div>`;
  const m = x.management, act = m.active, need = t("needs management mode");
  let h = `<div class="btnrow right">${mgmtNote(m)}${offBtn(`<button class="btn small" data-act="remote-add">${esc(t("Add remote"))}</button>`, !act, need)}</div>`;
  for (const e of x.errors || []) h += `<div class="banner err">${esc(e)}</div>`;
  for (const inst of x.installations) {
    const rows = x.remotes.map((r, i) => [r, i]).filter(([r]) => r.install_path === inst.path);
    const body = rows.map(([r, i]) => {
      const used = remoteUse(r);
      const lockWhy = r.protected ? protectedTip() : r.partial || !act ? need : "";
      const toggle = r.disabled
        ? offBtn(`<button class="btn small" data-rmon="${i}" data-on="1">${esc(t("Turn on"))}</button>`, !act || r.partial, need)
        : offBtn(`<button class="btn small" data-rmon="${i}" data-on="0">${esc(t("Disable"))}</button>`, !!lockWhy, lockWhy);
      const del = offBtn(`<button class="btn small danger" data-rmdel="${i}">${esc(t("Delete"))}</button>`, !!lockWhy, lockWhy);
      return `<div class="item${r.disabled ? " off" : ""}"><div class="txt"><div class="label">${r.title ? `<b>${esc(r.title)}</b> ` : ""}<code>${esc(r.name)}</code>
        ${r.disabled ? `<span class="badge warn">${esc(t("disabled"))}</span>` : ""}${r.partial ? `<span class="badge" title="${esc(t("The sandbox cannot read this installation's remote configuration: only that something was installed from it is known. Management mode shows the rest."))}">${esc(t("incomplete"))}</span>` : ""}${r.protected ? `<span class="badge" title="${esc(protectedTip())}">${esc(t("required"))}</span>` : ""}${(r.options || []).map((o) => `<span class="badge">${esc(o)}</span>`).join("")}</div>
        ${r.comment ? `<div class="desc">${esc(r.comment)}</div>` : ""}
        <div class="desc">${esc(used)}${r.url ? ` · <code class="path">${esc(r.url)}</code>` : ""}</div></div>
        <div class="ctl"><button class="btn small" data-rminfo="${i}">${esc(t("Details"))}</button>${toggle}${del}</div></div>`;
    }).join("");
    h += card("remote-" + inst.path, `${esc(kindLabel(inst.kind))} <span class="note">${esc(inst.name)}</span>`, body || `<div class="pad note">${esc(t("No remotes."))}</div>`);
  }
  if ((x.unread || []).length) h += `<div class="pad note">${esc(t("The sandbox cannot read the remote configuration of: {0}. Only remotes something was installed from are listed here; in management mode the host's flatpak gives the full list.", x.unread.join(", ")))}</div>`;
  return h;
}

// remoteUse says what is installed from a remote.
function remoteUse(r) {
  const used = [];
  if (r.apps.length) used.push(t("{0} apps", r.apps.length));
  if (r.runtimes) used.push(t("{0} runtimes", r.runtimes));
  return used.length ? used.join(" · ") : t("Nothing installed from it");
}

// remoteInfo shows everything known of a remote: what it says of itself,
// how flatpak keeps it, and the apps installed from it (each opens its page).
function remoteInfo(i) {
  const r = rmts && rmts.remotes[+i];
  if (!r) return;
  const d = $("#dlg");
  const kv = [];
  const row = (k, v) => { if (v) kv.push(`<span>${esc(k)}</span><span>${v}</span>`); };
  row(t("name"), `<code>${esc(r.name)}</code>`);
  row("URL", r.url ? `<code class="path">${esc(r.url)}</code>` : "");
  row(t("Website"), r.homepage ? `<a data-rmurl="${esc(r.homepage)}">${esc(r.homepage)}</a>` : "");
  row(t("Installation"), `${esc(kindLabel(r.install_kind))} (${esc(r.installation)})`);
  row(t("Status"), esc(r.disabled ? t("disabled") : t("enabled")) + (r.protected ? ` · <span title="${esc(protectedTip())}">${esc(t("Parkland needs it: it cannot be deleted or disabled"))}</span>` : ""));
  row(t("Priority"), esc(r.priority || ""));
  row("Collection ID", r.collection ? `<code>${esc(r.collection)}</code>` : "");
  row(t("Options"), esc((r.options || []).join(", ")));
  row(t("installed"), esc(remoteUse(r)));
  let h = `<h2>${esc(r.title || r.name)}</h2>`;
  if (r.description || r.comment) h += `<p>${esc(r.description || r.comment)}</p>`;
  h += `<div class="kv">${kv.join("")}</div>`;
  if (r.partial) h += `<p class="note">${esc(t("The sandbox cannot read this installation's remote configuration: only that something was installed from it is known. Management mode shows the rest."))}</p>`;
  if (r.apps.length) h += `<div class="rmapps">${r.apps.map((a) => `<button class="chip" data-rmapp="${esc(a.key)}">${esc(a.name)}</button>`).join("")}</div>`;
  h += `<div class="row"><button class="btn primary" data-rmclose>${esc(t("Close"))}</button></div>`;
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
  let body = `<div class="kv"><span>URL</span><span><code class="path">${esc(r.url || "")}</code></span><span>${esc(t("Installation"))}</span><span>${esc(kindLabel(r.install_kind))} (${esc(r.installation)})</span></div>`;
  if (apps.length || r.runtimes) {
    body += `<p class="note warn">${esc(t("The {0} apps and {1} runtimes installed from it stay, but get no more updates until a remote of the same name is added again.", apps.length, r.runtimes))}</p>`;
    if (apps.length) body += `<pre class="output">${esc(apps.slice(0, 20).join("\n") + (apps.length > 20 ? "\n…" : ""))}</pre>`;
  }
  if (r.install_kind !== "user") body += `<p class="note">${esc(t("System installation: the host asks for an administrator's password."))}</p>`;
  if (!(await ask(t("Delete the remote {0}?", r.title || r.name), body, t("Delete")))) return;
  await remoteAction(() => call("DeleteRemote", r.install_path, r.name), t("Remote deleted"), t("Could not delete the remote"));
}

async function toggleRemote(i, on) {
  const r = rmts && rmts.remotes[+i];
  if (!r || (!on && r.protected)) return;
  await remoteAction(() => call("SetRemoteEnabled", r.install_path, r.name, on),
    on ? t("Remote enabled") : t("Remote disabled"), on ? t("Could not enable the remote") : t("Could not disable the remote"));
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
        <span class="txt"><span class="label"><b>${esc(p.title)}</b> <code>${esc(p.name)}</code>${need ? `<span class="badge" title="${esc(protectedTip())}">${esc(t("required"))}</span>` : ""}</span><span class="desc">${esc(desc)}</span></span></button>`;
    }).join("") + `<button class="item preset" data-rpre="" aria-pressed="${f.pick === "custom"}">
        <span class="txt"><span class="label"><b>${esc(t("Custom"))}</b></span><span class="desc">${esc(t("Any .flatpakrepo file or repository address"))}</span></span></button>`;
    const sel = insts.map((i) => `<option value="${esc(i.path)}" ${i.path === f.install ? "selected" : ""}>${esc(kindLabel(i.kind))} (${esc(i.name)})</option>`).join("");
    const custom = f.pick === "custom";
    d.innerHTML = `<h2>${esc(t("Add remote"))}</h2>
      <div class="form"><label>${esc(t("Installation"))}</label><select data-rf="install">${sel}</select></div>
      <div class="presets">${presets}</div>
      <div class="form">
        ${f.pick ? `<label>${esc(t("name"))}</label><input data-rf="name" value="${esc(f.name)}" placeholder="my-remote" spellcheck="false">
        <label>${esc(t("Title"))}</label><input data-rf="title" value="${esc(f.title)}" placeholder="${esc(t("optional"))}" spellcheck="false">
        <label>${esc(t("Location"))}</label><input data-rf="location" value="${esc(f.location)}" placeholder="https://…/name.flatpakrepo" spellcheck="false" ${custom ? "" : "readonly"}>` : ""}
      </div>
      ${custom ? `<p class="note">${esc(t("Location: a .flatpakrepo file's URL or its path on the host (it carries the GPG key). A repository URL works too, but flatpak refuses it without a key."))}</p>` : ""}
      ${insts.find((i) => i.path === f.install).kind !== "user" ? `<p class="note">${esc(t("System installation: the host asks for an administrator's password."))}</p>` : ""}
      <div class="row"><button class="btn" data-rans="no">${esc(t("Cancel"))}</button><button class="btn primary" data-rans="yes" ${f.name.trim() && f.location.trim() ? "" : "disabled"}>${esc(t("Add"))}</button></div>`;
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
      toast(t("Adding"));
      await remoteAction(() => call("AddRemote", { install: f.install, name: f.name.trim(), title: f.title.trim(), location: f.location.trim() }),
        t("Remote added"), t("Could not add the remote"));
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
    uninst = { info: await call("UninstallInfo", detail.key), deleteData: false, deleteOverride: false, deleteGate: false, running: false, result: null };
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
  let h = `<h2>${esc(t("Uninstall {0}?", i.name))}</h2><div class="kv">
    <span>ref</span><span><code>${esc(i.ref)}</code></span>
    <span>${esc(t("Installation"))}</span><span>${esc(kindLabel(i.install_kind))} (${esc(i.installation)})</span></div>`;
  if (i.self) {
    h += `<p>${esc(t("Parkland does not uninstall itself; use a software centre or flatpak uninstall."))}</p><div class="row"><button class="btn" data-ans="no">${esc(t("Close"))}</button></div>`;
    $("#dlg").innerHTML = h;
    return;
  }
  if (u.result) {
    const r = u.result;
    h += `<div class="banner ${r.ok ? "info" : "err"}"><b>${esc(r.ok ? t("Uninstalled.") : t("Uninstall failed (exit code {0})", r.code))}</b>${r.error && !r.ok ? `<div class="note">${esc(r.error)}</div>` : ""}</div>
      <pre class="output">${esc("$ " + (r.command || []).join(" ") + "\n" + (r.output || ""))}</pre>
      ${r.removed.length ? `<p class="note">${esc(t("Deleted:"))}</p><pre class="output">${esc(r.removed.join("\n"))}</pre>` : ""}
      ${r.kept ? `<p class="note">${esc(t("The app is still installed elsewhere; its permission override and gate settings stay."))}</p>` : ""}
      ${r.cleanError ? `<p class="note warn">${esc(t("Deleting its settings failed: {0}", r.cleanError))}</p>` : ""}
      ${r.ok && i.running ? `<p class="note">${esc(t("{0} is running; it is really gone once it quits.", i.name))}</p>` : ""}
      <div class="row"><button class="btn primary" data-ans="done">${esc(t("Close"))}</button></div>`;
    $("#dlg").innerHTML = h;
    return;
  }
  const size = i.data_exists ? (i.data.state === "done" ? fmtBytes(i.data.size.bytes) : i.data.state === "running" ? t("measuring, {0} so far", fmtBytes(i.data.size.bytes)) : "") : "";
  h += `<label class="check"><input type="checkbox" data-deldata ${u.deleteData ? "checked" : ""} ${i.data_exists ? "" : "disabled"} ${u.running ? "disabled" : ""}>
    <span>${esc(t("Delete its data ({0})", "~/.var/app/" + i.id))}${u.deleteData && i.data_exists ? ` <b class="err">${esc(size)}</b>` : ""}${i.data_exists ? "" : ` <span class="note">${esc(t("(no data directory)"))}</span>`}</span></label>`;
  if (u.deleteData) h += `<p class="note warn">${esc(t("Deleted data cannot be brought back: settings, logins and local files are lost."))}</p>`;
  if (i.last) {
    if (i.override) h += `<label class="check"><input type="checkbox" data-delov ${u.deleteOverride ? "checked" : ""} ${u.running ? "disabled" : ""}>
      <span>${esc(t("Delete its permission override"))} <span class="note"><code>${esc(i.override)}</code></span></span></label>`;
    if (i.gate) h += `<label class="check"><input type="checkbox" data-delgate ${u.deleteGate ? "checked" : ""} ${u.running ? "disabled" : ""}>
      <span>${esc(t("Delete its gate settings"))} <span class="note">${esc(gateKeptDesc(i.gate).join("; "))}</span></span></label>`;
  } else if (i.override || i.gate) h += `<p class="note">${esc(t("Another installation or branch still has this app; its permission override and gate settings stay."))}</p>`;
  if (i.install_kind === "system") h += `<p class="note">${esc(t("System installation: the host asks for an administrator's password."))}</p>`;
  if (i.running) h += `<p class="note">${esc(t("{0} is running; flatpak uninstalls it anyway, and it is gone once it quits.", i.name))}</p>`;
  if (!m.active) {
    h += `<div class="banner"><b>${esc(t("Uninstalling needs management mode"))}</b>
      <div class="note">${esc(t("Management mode adds --talk-name=org.freedesktop.Flatpak to Parkland's own override; with it, this app can run commands on the host."))}</div>
      ${m.requested ? `<div class="btnrow"><span class="note warn">${esc(t("Turned on; it takes effect when Parkland restarts."))}</span><button class="btn small" data-act="restart">${esc(t("Restart now"))}</button></div>`
        : `<div class="btnrow"><button class="btn small" data-mgmt="on">${esc(t("Turn on management mode"))}</button></div>`}</div>`;
  }
  h += `<div class="row"><button class="btn" data-ans="no" ${u.running ? "disabled" : ""}>${esc(t("Cancel"))}</button>
    <button class="btn danger-fill" data-ans="uninstall" ${m.active && !u.running ? "" : "disabled"}>${esc(u.running ? t("Uninstalling") : t("Uninstall"))}</button></div>`;
  $("#dlg").innerHTML = h;
}

async function runUninstall() {
  const u = uninst;
  if (!u || u.running) return;
  u.running = true;
  renderUninstall();
  let r;
  try { r = await call("Uninstall", u.info.key, { delete_data: u.deleteData, delete_override: u.deleteOverride, delete_gate: u.deleteGate }); } catch (e) { r = { error: String(e.message || e), code: -1 }; }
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
    ? `<p>${esc(t("Management mode adds --talk-name=org.freedesktop.Flatpak to Parkland's own override; with it, this app can run commands on the host."))}</p><p>${esc(t("Used to uninstall apps, delete data and leftovers, uninstall unused runtimes. You can turn it off in Settings at any time."))}</p>`
    : `<p>${esc(t("Parkland will no longer run commands on the host: uninstalling apps, deleting data and leftovers, uninstalling unused runtimes will stop working."))}</p>`;
  const ok = await ask(on ? t("Turn on management mode?") : t("Turn off management mode?"),
    body + `<p class="note">${esc(t("Permissions are fixed at start-up, so Parkland restarts itself once you confirm."))}</p>`, on ? t("Turn on and restart") : t("Turn off and restart"));
  if (!ok) return;
  let r;
  try { r = await call("SetManagement", on, (await call("Management")).revision); } catch (e) { toast(String(e.message || e), true); return; }
  mgmt = r.management;
  if (r.error) {
    toast(r.conflict ? t("The file changed outside; reloaded from disk, this change was not written.") : r.error, true);
    return mgmtChanged();
  }
  return restart();
}

// restart starts a new Parkland on the shown page and closes this one.
async function restart() {
  try {
    await call("Restart", sel === INTRO ? "" : sel || "");
    toast(t("Restarting Parkland"));
  } catch (e) {
    toast(t("Parkland could not restart itself ({0}); please restart it yourself.", String(e.message || e)), true);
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
  d.innerHTML = `<h2>${esc(title)}</h2><div class="banner err">${esc(rep.error || "")}</div>${out}<div class="row"><button class="btn primary" data-ans="ok">${esc(t("Close"))}</button></div>`;
  d.querySelector('[data-ans="ok"]').onclick = () => d.close();
  d.oncancel = null;
  d.showModal();
}

async function deleteData(path, cacheOnly, size) {
  const id = path.split("/").pop();
  const sz = size !== "" && size !== undefined ? ` <b class="err">${esc(fmtBytes(Number(size)))}</b>` : "";
  const body = cacheOnly
    ? `<p><code class="path">${esc(path + "/cache")}</code>${sz}</p><p class="note">${esc(t("The app rebuilds its cache when it next starts. If it is running, quit it first."))}</p>`
    : `<p><code class="path">${esc(path)}</code>${sz}</p><p class="note warn">${esc(t("Deleted data cannot be brought back: settings, logins and local files are lost."))}</p><p class="note">${esc(t("If it is running, quit it first."))}</p>`;
  if (!(await ask(cacheOnly ? t("Clear the cache of {0}?", id) : t("Delete the data of {0}?", id), body, cacheOnly ? t("Clear cache") : t("Delete data")))) return;
  let r;
  try { r = await call("DeleteData", path, cacheOnly); } catch (e) { r = { ok: false, error: String(e.message || e) }; }
  if (r.ok) toast(cacheOnly ? t("Cache cleared") : t("Data deleted"));
  else showResults(cacheOnly ? t("Clearing the cache failed") : t("Deleting the data failed"), r);
  loadDisk(true);
}

// deleteOverrides deletes stale user overrides ("*": all listed),
// showing what each one held first.
async function deleteOverrides(which) {
  const all = (disk && disk.stale_overrides) || [];
  const rows = which === "*" ? all : all.filter((o) => o.id === which);
  if (!rows.length) return;
  const body = rows.map((o) => (o.path ? `<div><code class="path">${esc(o.path)}</code></div><pre class="output">${esc(o.content.trim() || t("(empty file)"))}</pre>` : "") +
    (o.parked ? `<div><code class="path">${esc(o.parked.path)}</code> ${esc(t("(turned-off entries)"))}</div><pre class="output">${esc(o.parked.flags.join("\n"))}</pre>` : "")).join("") +
    `<p class="note">${esc(t("If these apps are installed again, they start with their default permissions."))}</p>`;
  if (!(await ask(rows.length === 1 ? t("Delete the override of {0}?", rows[0].id) : t("Delete {0} unused overrides?", rows.length), body, t("Delete")))) return;
  let r;
  try { r = await call("DeleteStaleOverrides", rows.flatMap((o) => [o.path, o.parked && o.parked.path].filter(Boolean))); } catch (e) { r = { ok: false, error: String(e.message || e) }; }
  if (r.ok) toast(t("Override deleted"));
  else showResults(t("Could not delete the override"), r);
  loadDisk(false);
}

async function removeRuntimes(which) {
  const all = (disk && disk.runtimes) || [];
  const rows = which === "*" ? all.filter((r) => r.unused) : all.filter((r) => r.path === which);
  if (!rows.length) return;
  const sys = rows.some((r) => r.installation !== "user");
  const body = `${rows.map((r) => `<div><code>${esc(r.ref)}</code> <span class="note">${esc(r.installation)}${r.state === "done" ? " · " + esc(fmtBytes(r.size.bytes)) : ""}</span></div>`).join("")}
    <p class="note">${esc(t("flatpak uninstall --unused would uninstall these runtimes too; before uninstalling, Parkland asks the host's flatpak that none is pinned and that no app in a hidden installation uses them."))}</p>${sys ? `<p class="note">${esc(t("System installation: the host asks for an administrator's password."))}</p>` : ""}`;
  if (!(await ask(rows.length === 1 ? t("Uninstall {0}?", rows[0].ref) : t("Uninstall {0} unused runtimes?", rows.length), body, t("Uninstall")))) return;
  toast(t("Uninstalling"));
  let r;
  try { r = await call("RemoveRuntimes", rows.map((x) => x.path)); } catch (e) { r = { ok: false, error: String(e.message || e) }; }
  if (r.ok) toast(t("Uninstalled."));
  else showResults(t("Uninstalling failed"), r);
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
      const body = `<p>${esc(t("These pin patterns will be removed:"))}</p>${pats.map((p) => `<div><code>${esc(p)}</code></div>`).join("")}
        <p>${esc(t("They also pin:"))}</p>${others.map((x) => `<div><code>${esc(x.ref)}</code></div>`).join("")}`;
      if (!(await ask(t("Unpin {0}?", r.ref), body, t("Unpin")))) return;
    }
  }
  let res;
  try { res = await call("PinRuntime", path, on); } catch (e) { res = { ok: false, error: String(e.message || e) }; }
  if (res.ok) toast(on ? t("pinned") : t("Unpinned"));
  else showResults(on ? t("Pinning failed") : t("Unpinning failed"), res);
  loadDisk(true);
}

// ---------- intro ----------

function renderIntro() {
  const btn = introBack ? `<button class="btn small primary" data-act="intro-back">${esc(introBack === SETTINGS ? t("Back to settings") : t("Back"))}</button>`
    : `<button class="btn small primary" data-act="intro-done">${esc(t("Start"))}</button>`;
  setTop(`<img class="ico" src="logo.svg" alt="">`, t("Welcome to Parkland"), "", btn);
  $("#main").innerHTML = `<div class="page intro">
  <p>${esc(t("Manages the permissions of every installed app, from any source (Flathub, FlatPark, other remotes, local bundles). Changes go straight into your user override, as flatpak override writes them, and apply when the app next starts."))}</p>
  <h2>${esc(t("The spectrum of permissions"))}</h2>
  <div class="spectrum">
    <div><b>${esc(t("Inside the sandbox"))}</b>${esc(t("The app's own data directory; portals (file chooser, opening links) ask you each time."))}</div>
    <div><b>${esc(t("Specific resources"))}</b>${esc(t("Network, sound, GPU, one folder (such as Downloads). Clear in scope, usually fine to grant."))}</div>
    <div><b>${esc(t("Broad resources"))}</b>${esc(t("Your whole home, all devices, X11. The app can read a lot, but is still in its sandbox."))}</div>
    <div class="out"><b>${esc(t("Leaving the sandbox"))}</b>${esc(t("The talk-name org.freedesktop.Flatpak, the whole session bus, write access to overrides, a writable home (it can change your shell start-up files)."))}</div>
  </div>
  <h2>${esc(t("What really leaves the sandbox"))}</h2>
  <ul>
    <li>${esc(t("Permissions that run commands on the host: --talk-name=org.freedesktop.Flatpak (gate's switch writes it) and --socket=session-bus. With either, any code in the app (plugins included) can do anything as you."))}</li>
    <li>${esc(t("Access to overrides: this app (like Flatseal) writes user overrides, so it can itself give any app, itself included, every permission."))}</li>
    <li>${esc(t("gate's levels (explicit to full) only decide how much of normal operation runs on the host; only switching it off is a security boundary."))}</li>
  </ul>
  <h2>${esc(t("How to use it"))}</h2>
  <ul>
    <li>${esc(t("Every entry says where it comes from: manifest (the packager's), system, added by you, revoked by you; “differs from manifest” marks your changes."))}</li>
    <li>${esc(t("“Restore defaults” deletes the app's user override. The global page edits the one all apps share."))}</li>
    <li>${esc(t("If flatpak override or another tool changes a file, the window reads it again when you come back; the disk wins."))}</li>
  </ul>
  <h2>${esc(t("Documentation"))}</h2>
  <ul>
    <li><a data-open="override">${esc(t("flatpak override and common cases"))}</a></li>
    <li><a data-open="store">${esc(t("Portal permissions (permission store)"))}</a></li>
    <li><a data-open="gate">${esc(t("gate's levels"))}</a></li>
    <li><a data-open="trust">${esc(t("Trust and security"))}</a></li>
  </ul>
  </div>`;
}

// ---------- settings ----------
// One card (language, dark theme, management mode, help) and one about
// Parkland, which can be copied.
// Parkland's own settings: language, theme, the management mode, help and
// what Parkland is. Language and theme are kept in settings.json
// (gui.Prefs); the management mode in Parkland's own override.

// The dark theme is a switch. Without a choice the theme follows the
// system; switching to what the system has goes back to following it.
const systemDark = matchMedia("(prefers-color-scheme: dark)");
const isDark = () => { const th = (env.prefs || {}).theme; return th ? th === "dark" : systemDark.matches; };
systemDark.addEventListener("change", () => { if (sel === SETTINGS) renderSettings(); });

// aboutRows are the About card's facts, [label, value]; aboutText is what
// its button copies (labels in English, for a bug report).
const ABOUT_NAMES = new Set(["flatpak", "gate", "Go"]); // not translated
let about = null; // gui.About, read when the settings open
function aboutRows() {
  const a = about || { version: env.version, flatpak: env.flatpak_version };
  return [
    ["Version", a.version],
    ["Install method", a.install === "flatpak" ? "Flatpak" : a.install ? t("Outside Flatpak") : ""],
    ["Settings directory", a.config_dir],
    ["flatpak", a.flatpak], ["gate", a.gate],
    ["Operating system", a.os], ...(a.install === "host" ? [] : [["Flatpak runtime", a.runtime]]),
    ["Kernel", [a.kernel, a.arch].filter(Boolean).join(" · ")],
    ["Desktop environment", a.desktop], ["Locale", a.locale], ["Go", a.go], ["License", "MIT"],
  ];
}
const aboutText = () => "Parkland\n" + aboutRows().map(([k, v]) => `${k}: ${(k === "Install method" && about && about.install) || v || "unknown"}`).join("\n");
const setItem = (label, desc, ctl = "") => `<div class="item"><div class="txt"><div class="label">${esc(label)}</div>${desc ? `<div class="desc">${desc}</div>` : ""}</div>${ctl ? `<div class="ctl">${ctl}</div>` : ""}</div>`;

function renderSettings() {
  setTop(`<img class="ico" src="logo.svg" alt="">`, t("Parkland settings"));
  const p = env.prefs || {};
  let h = `<div class="page settings"><div class="meta facts">${esc(t("Parkland's own settings; they change no app's permissions."))}</div>`;

  let rows = setItem(t("Language"), "", `<select data-prefsel="lang">${[["", t("Follow system")], ...(env.languages || []).map((l) => [l.code, l.name])].map(([v, label]) =>
      `<option value="${v}" ${(p.lang || "") === v ? "selected" : ""}>${esc(label)}</option>`).join("")}</select>`) +
    setItem(t("Dark theme"), p.theme ? "" : esc(t("Follows the system until you change it.")), `<label class="switch"><input type="checkbox" data-darksw ${isDark() ? "checked" : ""}><span></span></label>`);

  const m = mgmt;
  let mg;
  if (m && !m.in_sandbox) {
    mg = setItem(t("Management mode"), esc(t("Parkland is not in a Flatpak sandbox: it runs commands on the host directly and needs no management mode.")));
  } else {
    const desc = esc(m && m.active ? t("On: Parkland can run commands on the host: uninstall apps, delete data and leftovers, uninstall unused runtimes.")
      : t("When on, Parkland can run commands on the host: uninstall apps, delete data and leftovers, uninstall unused runtimes.")) +
      (m && m.restart ? `<div class="btnrow"><span class="note warn">${esc(m.requested ? t("Turned on; it takes effect when Parkland restarts.") : t("Turned off; it takes effect when Parkland restarts."))}</span><button class="btn small" data-act="restart">${esc(t("Restart now"))}</button></div>` : "");
    const sw = `<label class="switch"><input type="checkbox" data-mgmtsw ${m && m.requested ? "checked" : ""} ${m ? "" : "disabled"}><span></span></label>`;
    mg = setItem(t("Management mode"), desc, sw);
  }
  rows += mg;

  const doc = (k, label) => `<a data-open="${k}">${esc(label)}</a>`;
  rows += setItem(t("Help"), `<div class="links"><a data-act="intro">${esc(t("Guide"))}</a>${doc("override", t("flatpak override and common cases"))}${doc("store", t("Portal permissions (permission store)"))}${doc("gate", t("gate's levels"))}${doc("trust", t("Trust and security"))}</div>`);
  h += `<section class="card"><div class="body">${rows}</div></section>`;

  const site = SITE[getLang()] || SITE.en;
  const link = (url, label) => `<a data-url="${esc(url)}" title="${esc(url)}">${esc(label)}</a>`;
  h += `<section class="card"><h2><span class="grow">${esc(t("About"))}</span><button class="btn small" data-act="about-copy">${esc(t("Copy"))}</button></h2><div class="body"><div class="pad">
    <div class="kv">${aboutRows().map(([k, v]) => `<span>${esc(ABOUT_NAMES.has(k) ? k : t(k))}</span><span>${esc(v || t("Unknown"))}${k === "Version" ? ` · ${link(REPO, REPO.replace("https://", ""))}` : ""}</span>`).join("")}</div>
    <div class="links">${link(site, t("Website"))}${link(REPO + "/issues", t("Report a problem"))}</div></div></div></section>`;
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
  try { e = await call("SetPrefs", prefs); } catch (err) { toast(String(err.message || err), true); if (sel === SETTINGS) renderSettings(); return; }
  env.prefs = e.prefs; env.lang = e.lang; env.system_lang = e.system_lang;
  applyTheme();
  if (getLang() !== env.lang) {
    await setLang(env.lang);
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
    if (r.conflict) toast(t("The file changed outside; reloaded from disk, this change was not written."), true);
    else if (r.error) toast(t("Not changed: {0}", r.error), true);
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
  el.innerHTML = `${esc(msg)} <button class="btn small" data-act="undo-global">${esc(t("Undo"))}</button>`;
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
    if (r.conflict) toast(t("The file changed outside; reloaded from disk, this change was not written."), true);
    else if (r.below) toast(t("These permissions come from a lower layer (the manifest, a system override or the global override); they cannot be turned off here."), true);
    else if (r.error) toast(t("Not changed: {0}", r.error), true);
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
  try { await call("Launch", detail.key); toast(t("{0} started", name)); } catch (e) {
    let msg = String(e.message || e);
    const g = detail.global_denied || [];
    if (g.length) msg += "\n" + t("The global settings take {0} away from this app, which may be why; you can allow it again at the top of the page.", g.map(refName).join(", "));
    toast(msg, true);
  }
}

// restartApp forces the shown app closed and starts it again, once the
// user confirms that unsaved work may be lost.
async function restartApp() {
  if (!detail || !detail.app) return;
  const key = detail.key, name = detail.app.name;
  const ok = await ask(t("Restart {0}?", name),
    `<p>${esc(t("All windows of {0} are closed and it starts again; unsaved work may be lost.", name))}</p><p class="note">${esc(t("It is safer to quit it from within the app and open it again."))}</p>`,
    t("Force restart"));
  if (!ok) return;
  busy = true;
  if (detail && detail.key === key) renderDetail();
  try {
    await call("RestartApp", key);
    edited.delete(key);
    restarted.add(key);
    toast(t("{0} restarted", name));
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
  else if (kept.length) toast(t("Defaults restored. So that Parkland is not locked out, it keeps {0}, which the global settings deny.", kept.map(refName).join(", ")));
  else toast(t("Defaults restored"));
  if (detail && detail.global) await refocus();
  patchRow();
  renderDetail();
}

// ask shows a question in the page (WebKitGTK under Wails is not sure to
// show the native confirm()); resolves true for ok.
function ask(title, body, ok) {
  return new Promise((resolve) => {
    const d = $("#dlg");
    d.innerHTML = `<h2>${esc(title)}</h2>${body}<div class="row"><button class="btn" data-ans="no">${esc(t("Cancel"))}</button><button class="btn primary" data-ans="yes">${esc(ok)}</button></div>`;
    const done = (v) => { d.close(); resolve(v); };
    d.querySelector('[data-ans="no"]').onclick = () => done(false);
    d.querySelector('[data-ans="yes"]').onclick = () => done(true);
    d.oncancel = () => resolve(false);
    d.showModal();
    d.querySelector('[data-ans="no"]').focus();
  });
}

// askGate is the question before switching gate on, prefilled
// with the packager's suggestion (level, and names to add) when the app's
// metainfo makes one. pv is PreviewGate's answer for the level it starts
// at. Resolves {level, add: [[list, name]…]} or null.
function askGate(name, pv, p) {
  const s = p.suggested || {};
  const have = new Set([...(p.forward || []), ...(p.local || []), ...(p.shims || [])].filter((n) => !n.removed).map((n) => n.name));
  const names = [];
  for (const list of ["local", "shims", "forward"]) for (const n of s[list] || []) if (!have.has(n)) { have.add(n); names.push([list, n]); }
  return new Promise((resolve) => {
    const d = $("#dlg");
    const opts = p.levels.map((l) => `<option value="${l.id}" ${l.id === pv.level ? "selected" : ""}>${esc(levelName(l.id))}${l.id === s.level ? " · " + t("suggested") : ""}</option>`).join("");
    const exposes = (id) => bt((p.levels.find((l) => l.id === id) || {}).exposes);
    const writes = () => t("Parkland writes a set of entries into {0}'s user override (the payload mounted read-only, LD_PRELOAD and other variables{1}); switching off removes them.", name,
      pv.talk ? t(", --talk-name=org.freedesktop.Flatpak") : "");
    const full = () => t("The app also gets --filesystem=home and --filesystem=/tmp: it can read and write all your files.");
    d.innerHTML = `<h2>${esc(t("Switch gate on for {0}?", name))}</h2>
      <p class="note warn">${GATE_EXPERIMENTAL()}</p>
      <p>${esc(GATE_RISK())}</p>
      <p>${esc(writes())}</p>
      <label class="check">${esc(t("Forwarding level"))} <select data-dlglevel>${opts}</select></label>
      <p class="note" data-dlgexp>${esc(exposes(pv.level))}</p>
      <p class="note warn" data-dlgfull ${pv.level === "full" ? "" : "hidden"}>${esc(full())}</p>
      ${s.note ? `<p class="note">${esc(t("Packager's suggestion"))}: ${esc(L(s.note))}</p>` : ""}
      ${names.length ? `<label class="check"><input type="checkbox" data-dlgnames checked><span>${esc(t("Also add the suggested names: {0}", names.map(([l, n]) => `${n} (${PLACES[l]()})`).join(listSeparator())))}</span></label>` : ""}
      <p class="note">${esc(t("Takes effect when {0} restarts.", name))}</p>
      <div class="row"><button class="btn" data-ans="no">${esc(t("Cancel"))}</button><button class="btn primary" data-ans="yes">${esc(t("Switch on"))}</button></div>`;
    const sel = d.querySelector("[data-dlglevel]"), yes = d.querySelector('[data-ans="yes"]');
    sel.onchange = () => {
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

const GATE_ERR = {
  conflict: () => t("config.yaml or the override changed outside; reloaded from disk, and this change was not made."),
  layout: () => t("This part of config.yaml cannot be changed automatically; edit it by hand."),
  invalid: () => t("config.yaml has errors and cannot be changed; fix the file first."),
  "no-payload": () => t("This Parkland carries no gate and none is deployed on this machine: it cannot be switched on."),
};

// gateConfirm asks before a change that exposes more than the switch
// already did: full's host files, switching every app off.
async function gateConfirm(e, key, name) {
  if (detail.app && e.op === "level" && e.level === "full") {
    let pv;
    try { pv = await call("PreviewGate", key, e); } catch (err) { toast(String(err.message || err), true); return false; }
    if (!(pv.fs || []).length) return true;
    return ask(t("Change {0} to \"{1}\"?", name, levelName("full")), `<p>${esc(t("The app uses the host's commands first and gets {0}: it can read and write all your files there.", pv.fs.map((x) => "--filesystem=" + x).join(listSeparator())))}</p>
      <p class="note">${esc(t("Choosing another level takes this access away again. Takes effect when {0} restarts.", name))}</p>`, t("Change"));
  }
  if (e.op === "delete-unused") {
    const rows = (detail.gate.unused || []).filter((u) => e.name === "*" || u.id === e.name);
    if (!rows.length) return false;
    const body = rows.map((u) => `<div><code>${esc(u.id)}</code></div><ul>${gateKeptDesc(u).map((x) => `<li>${esc(x)}</li>`).join("")}</ul>`).join("") +
      `<p class="note">${esc(t("Switched on again, these apps start without these settings."))}</p>`;
    return ask(rows.length === 1 ? t("Delete the gate settings of {0}?", rows[0].id) : t("Delete the gate settings of {0} apps?", rows.length), body, t("Delete"));
  }
  if (e.op === "off-all") {
    const n = (detail.gate.enabled || []).length;
    return ask(t("Switch gate off for all {0} apps?", n), `<p>${esc(t("Command rules are kept. Takes effect when the apps restart."))}</p>`, t("Switch all off"));
  }
  return true;
}

// gateSet makes a change of the gate panel. Switching on asks
// first (that, not the level, is what leaves the sandbox), and so do the
// changes gateConfirm names.
async function gateSet(e) {
  if (!detail || !detail.gate || busy) return;
  e.stamp = detail.gate.stamp;
  e.revision = detail.revision || "";
  const key = detail.key, name = detail.app ? detail.app.name : "";
  let extra = [];
  if (detail.app && e.op === "on") {
    let pv;
    try { pv = await call("PreviewGate", key, e); } catch (err) { toast(String(err.message || err), true); return; }
    const got = await askGate(name, pv, detail.gate);
    if (!got) return;
    e.level = got.level;
    extra = got.add;
  } else if (!(await gateConfirm(e, key, name))) return;
  busy = true;
  renderDetail();
  let r;
  try {
    r = await call("SetGate", key, e);
  } catch (err) {
    r = { error: String(err.message || err) };
  } finally {
    busy = false;
  }
  if (r.detail && sel === key) detail = r.detail;
  if (r.error) {
    const text = GATE_ERR[r.code] ? GATE_ERR[r.code]() : t("Not changed: {0}", r.error);
    gateMsg = { err: true, lines: [{ text }] };
    toast(text, true);
  } else if (r.effect) {
    gateMsg = { err: false, lines: effectLines(r.effect, name) };
  }
  // The packager's suggested names, when the confirmation asked for them.
  for (const [list, n] of r.error ? [] : extra) {
    try { r = await call("SetGate", key, { op: "place", list, name: n, stamp: r.detail.gate.stamp, revision: r.detail.revision || "" }); } catch { break; }
    if (r.detail && sel === key) detail = r.detail;
    if (r.error) { toast(t("Not changed: {0}", r.error), true); break; }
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
    toast(t("Changed outside; reloaded"));
  }
  if (detail && diskShown()) loadDisk(true);
  if (key && key !== "global" && !apps.some((a) => a.key === key)) {
    toast(t("This app was uninstalled"));
    sel = null;
    detail = null;
    setTop("", "");
    $("#main").innerHTML = "";
  }
  renderList();
}

// ---------- events ----------

document.addEventListener("click", async (ev) => {
  const el = ev.target.closest("[data-key],[data-act],[data-open],[data-portal],[data-revert],[data-revoke],[data-park],[data-unpark],[data-forget],[data-gatelevel],[data-gateop],[data-fold],[data-nav],[data-only],[data-tab],[data-fopen],[data-fclear],[data-uncond],[data-adv],[data-fbatch],[data-pfilter],[data-help],[data-measure],[data-opendir],[data-url],[data-diskapp],[data-mgmt],[data-diskdel],[data-ovdel],[data-rtdel],[data-rtpin],[data-rmdel],[data-rmon],[data-rminfo],[data-ans],[data-layer],[data-exempt],[data-exptool],[data-miseop],[data-miseconf],#global-btn,#reload-btn,#settings-btn");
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
    $("#main").scrollTop = 0; // the tabs are pinned: a tab opens at its top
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
  if (d.opendir) return call("OpenDir", d.opendir).catch((e) => toast(t("Cannot open: {0}", String(e.message || e)), true));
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
  if (d.act === "intro") return select(INTRO);
  if (d.act === "about-copy") return call("Copy", aboutText()).then(() => toast(t("Copied")), (e) => toast(String(e.message || e), true));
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
  if (d.open) return call("Open", DOCS[d.open][getLang()] || DOCS[d.open].en).catch((e) => toast(String(e.message || e), true));
  if (d.act === "undo-global") {
    $("#toast").className = "";
    return globalCall("UndoGlobal", [], t("Undone"), false);
  }
  if (d.act === "clear-denies" && detail && detail.global) {
    const s = detail.summary || {};
    if (!(await ask(t("Clear all global denies?"), `<p>${esc(t("This removes the {0} denies from the global override, and the {1} affected apps get their own permissions back; the other global settings stay.", s.denied, s.affected))}</p>`, t("Clear")))) return;
    return globalCall("ClearGlobalDenies", [detail.revision], t("All global denies cleared"), true);
  }
  if (d.act === "recover-global" && detail && detail.global) return globalCall("RecoverGlobal", [detail.revision], t("The broken global override was renamed as a backup"), false);
  if (d.layer !== undefined && el.tagName === "BUTTON") {
    if (el.getAttribute("aria-pressed") === "true") return;
    const row = (detail.groups || []).flatMap((g) => g.rows).find((r) => r.entry === d.layer);
    const label = d.name || (row ? bt(row.label) : d.layer);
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
  if (d.gatelevel) return gateSet({ op: "level", level: d.gatelevel });
  if (d.miseop && el.tagName === "BUTTON") return miseRun(d.miseop, d.tool, d.ver);
  if (d.miseconf) return miseConf(d.miseconf);
  if (d.act === "mise-job-close" && detail) { miseHidden.add(detail.key); const el2 = document.getElementById("misejob"); if (el2) el2.innerHTML = ""; return; }
  if (d.gateop && el.tagName === "BUTTON") return gateSet({ op: d.gateop, list: d.list || "", name: d.name || "" });
});

// ---------- completion ----------
// An add field with data-suggest completes what can be typed in it. Other
// files: without a "/" the names flatpak takes (the row's suggest list:
// xdg-*, home, host…, ~/, /, with where each points), filtered by prefix
// with or without "xdg-"; after a "/" the entries of that directory on
// the host (ListPath, kept a few seconds). The bus rows: common names
// (busMatches). ↑/↓ choose, Enter or Tab take one (a directory goes on
// to its entries), Esc closes.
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
  const entry = input.closest("form")?.dataset.add;
  if (entry === "session-bus" || entry === "system-bus") return { items: busMatches(suggestList(input), v.trim()) };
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
  if (l.reason === "management") return { items: [], note: t("Turn on management mode to complete paths on the host") };
  const b = base.toLowerCase();
  const items = (l.entries || [])
    .filter((n) => (b.startsWith(".") || !n.startsWith(".")) && n.toLowerCase().startsWith(b) && n !== base)
    .slice(0, 200)
    .map((n) => ({ name: dir + n, short: n }));
  return { items };
}
// busMatches filters the bus rows' common names loosely, case ignored:
// those that start with the text or with it after a dot first, then
// those that hold it, then those that hold its letters in order
// ("notif" and "fdnotif" both find org.freedesktop.Notifications).
function busMatches(list, v) {
  const q = v.toLowerCase();
  if (!q) return list;
  const rank = (n) => {
    const s = n.toLowerCase();
    if (s === q) return -1;
    if (s.startsWith(q) || s.includes("." + q)) return 0;
    if (s.includes(q)) return 1;
    let i = 0;
    for (const c of s) if (c === q[i]) i++;
    return i === q.length ? 2 : -1;
  };
  return list.map((s) => [rank(s.name), s]).filter(([r]) => r >= 0).sort((a, b) => a[0] - b[0]).map(([, s]) => s);
}
function showSuggest(input, active = -1) {
  const box = input.parentElement.querySelector(".sugg");
  const { items, note } = completions(input);
  if (!items.length && !note) return hideSuggest();
  sugg = { input, items, active: Math.min(active, items.length - 1) };
  box.innerHTML = items.map((s, i) => {
    const hint = s.path || bt(s.label);
    const sub = s.path && s.label ? `<span>${esc(bt(s.label))} · ${esc(s.path)}</span>` : hint ? `<span>${esc(hint)}</span>` : "";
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
  if (el.dataset.delgate !== undefined && uninst) { uninst.deleteGate = el.checked; renderUninstall(); return; }
  if (el.dataset.option) return setOption(el.dataset.option, el.checked);
  // The gate switch: back as it was until the change is made
  // (switching on asks first).
  if (el.dataset.misesw !== undefined) { const on = el.checked; el.checked = !on; return setMise(on); }
  if (el.dataset.gatesw !== undefined) { const on = el.checked; el.checked = !on; return gateSet({ op: on ? "on" : "off" }); }
  if (el.dataset.gatelogin !== undefined) { const on = el.checked; el.checked = !on; return gateSet({ op: "use-login", on }); }
  if (el.dataset.gateplace) return gateSet({ op: "place", list: el.value, name: el.dataset.gateplace });
  if (el.dataset.expopt) { expOpts[el.dataset.expopt] = el.checked; return loadExport(); }
  if (el.dataset.prefsel) return setPref(el.dataset.prefsel, el.value);
  if (el.dataset.darksw !== undefined) return setPref("theme", el.checked === systemDark.matches ? "" : el.checked ? "dark" : "light");
  if (el.dataset.mgmtsw !== undefined) { const on = el.checked; el.checked = !on; return setMgmt(on); }
  if (el.dataset.toggle) return apply({ op: "toggle", entry: el.dataset.toggle, on: el.checked });
  if (el.dataset.set) return apply({ op: "set", entry: el.dataset.set, name: el.dataset.name, value: el.value });
});

// A folded part of the Gate tab stays as it was when the page is drawn again.
document.addEventListener("toggle", (ev) => {
  const id = ev.target.dataset && ev.target.dataset.gfold; // [data-gfold]
  if (id) ev.target.open ? gateOpen.add(id) : gateOpen.delete(id);
}, true);
document.addEventListener("submit", (ev) => {
  ev.preventDefault();
  const f = ev.target;
  if (f.dataset.route !== undefined) return route(f);
  const input = f.querySelector("input");
  const v = input.value;
  if (!v.trim()) return;
  if (f.dataset.gatedir !== undefined && detail && detail.gate) {
    if (!/^(\/|~\/)/.test(v.trim())) return toast(t("Enter a path that starts with / or ~/"), true);
    return gateSet({ op: "place", list: "include_path", name: v.trim() });
  }
  if (f.dataset.gateadd !== undefined && detail && detail.gate) return addCommand(v.trim());
  if (f.dataset.miseuse !== undefined && detail && detail.mise) { input.value = ""; return miseRun("use", v.trim()); }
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

// ---------- select lists ----------
// openPop shows a select's options as a list of the page's own, in the
// theme's colours. The select stays what it is: it keeps the focus and the
// value, and fires input and change when an option is picked.
// Cellar's (../cellar/internal/gui/assets/index.html).
let pop = null; // { sel, el, at }
function closePop() {
  if (!pop) return;
  pop.sel.removeAttribute("aria-expanded");
  pop.el.remove();
  pop = null;
}
function openPop(sel) {
  closePop();
  const el = document.createElement("div");
  el.className = "pop"; el.setAttribute("role", "listbox");
  el.innerHTML = [...sel.options].map((o, i) => `<div class="popt${o.selected ? " cur" : ""}${o.disabled ? " off" : ""}" role="option" aria-selected="${o.selected}" data-i="${i}"><span>${esc(o.text)}</span><svg class="ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7.5"/></svg></div>`).join("");
  // What is outside an open modal dialog cannot be clicked: the list goes
  // into the dialog its select is in.
  (sel.closest("dialog") || document.body).append(el);
  pop = { sel, el, at: -1 };
  sel.setAttribute("aria-expanded", "true");
  // Below the select, or above it when there is more room there.
  const b = sel.getBoundingClientRect(), gap = 4, edge = 8;
  const below = innerHeight - b.bottom - gap - edge, above = b.top - gap - edge;
  el.style.minWidth = b.width + "px"; el.style.maxWidth = innerWidth - 2 * edge + "px";
  const up = el.offsetHeight > below && above > below;
  el.style.maxHeight = Math.min(340, up ? above : below) + "px";
  el.style.left = Math.max(edge, Math.min(b.left, innerWidth - el.offsetWidth - edge)) + "px";
  el.style.top = (up ? b.top - gap - el.offsetHeight : b.bottom + gap) + "px";
  popAt(sel.selectedIndex);
  el.onmousemove = (ev) => { const o = ev.target.closest(".popt"); if (o) popAt(+o.dataset.i, false); };
  el.onclick = (ev) => { const o = ev.target.closest(".popt"); if (o) popPick(+o.dataset.i); };
}
function popAt(i, scroll = true) {
  const o = pop.sel.options[i];
  if (!o || o.disabled) return;
  pop.at = i;
  pop.el.querySelectorAll(".popt").forEach((e, k) => e.classList.toggle("on", k === i));
  if (scroll) pop.el.children[i].scrollIntoView({ block: "nearest" });
}
function popPick(i) {
  const { sel } = pop, o = sel.options[i];
  if (o && o.disabled) return;
  closePop();
  if (!o || !sel.isConnected || sel.selectedIndex === i) return;
  sel.selectedIndex = i;
  for (const type of ["input", "change"]) sel.dispatchEvent(new Event(type, { bubbles: true }));
}
document.addEventListener("mousedown", (ev) => {
  // In the list: keep the focus on the select.
  if (pop && pop.el.contains(ev.target)) { ev.preventDefault(); return; }
  const was = pop && pop.sel, sel = ev.target.closest("select");
  closePop();
  if (!sel || sel.disabled || ev.button !== 0) return;
  ev.preventDefault(); // the toolkit's popup
  sel.focus({ preventScroll: true });
  if (sel !== was) openPop(sel);
}, true);
document.addEventListener("keydown", (ev) => {
  if (pop && !pop.sel.isConnected) closePop(); // its dialog was drawn again
  if (!pop) {
    const sel = ev.target.closest && ev.target.closest("select");
    if (sel && !sel.disabled && ["ArrowDown", "ArrowUp", "Enter", " "].includes(ev.key)) { ev.preventDefault(); openPop(sel); }
    return;
  }
  if (ev.key === "Tab") { closePop(); return; }
  const opts = [...pop.sel.options], step = (from, d) => {
    for (let i = from; i >= 0 && i < opts.length; i += d) if (!opts[i].disabled) return popAt(i);
  };
  if (ev.key === "ArrowDown") step(pop.at + 1, 1);
  else if (ev.key === "ArrowUp") step(pop.at < 0 ? opts.length - 1 : pop.at - 1, -1);
  else if (ev.key === "Home") step(0, 1);
  else if (ev.key === "End") step(opts.length - 1, -1);
  else if (ev.key === "Enter" || ev.key === " ") { if (pop.at >= 0) popPick(pop.at); }
  else if (ev.key === "Escape") closePop();
  else if (ev.key.length === 1 && !ev.ctrlKey && !ev.altKey && !ev.metaKey) {
    // A letter goes to the next option starting with it.
    const n = opts.length, c = ev.key.toLowerCase();
    for (let k = 1; k <= n; k++) {
      const i = (pop.at + k + n) % n;
      if (!opts[i].disabled && opts[i].text.trim().toLowerCase().startsWith(c)) { popAt(i); break; }
    }
  } else return;
  ev.preventDefault(); ev.stopPropagation();
}, true);
// The list does not follow its select: whatever moves that closes it.
document.addEventListener("scroll", (ev) => { if (pop && !pop.el.contains(ev.target)) closePop(); }, true);
window.addEventListener("resize", closePop);
window.addEventListener("blur", closePop);

// ---------- title bar ----------
// GTK's title bar is hidden (titlebar.go): the brand row and the bar over
// the content drag the window (--wails-draggable), a double click on them
// maximises it, as on a GNOME header bar (Wails does that only on macOS),
// and the bar has the close button. Once the page scrolls the bar gets a
// line, unless the page has tabs: those are pinned right under the bar.
const draggable = (el) => getComputedStyle(el).getPropertyValue("--wails-draggable").trim() === "drag";
function topBar() {
  const main = $("#main");
  $("#top").classList.toggle("scrolled", main.scrollTop > 0 && !main.querySelector(".tabs"));
}
// pinPad keeps what is jumped to clear of the pinned tabs and section bar
// (which wraps to more lines in a narrow window).
function pinPad() {
  const main = $("#main");
  const h = [...main.querySelectorAll(".tabs, .secnav")].reduce((n, e) => n + e.offsetHeight, 0);
  main.style.scrollPaddingTop = h ? h + 12 + "px" : "";
}
$("#main").addEventListener("scroll", topBar, { passive: true });
new MutationObserver(() => { topBar(); pinPad(); if (pop && !pop.sel.isConnected) closePop(); }).observe($("#main"), { childList: true });
new ResizeObserver(pinPad).observe($("#main"));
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
  $("#reload-btn").title = t("Reload (F5)");
  $("#reload-btn").setAttribute("aria-label", t("Reload"));
  $("#settings-btn").innerHTML = GEAR_ICON;
  $("#settings-btn").title = t("Parkland settings");
  $("#settings-btn").setAttribute("aria-label", t("Parkland settings"));
  $("#winclose").title = t("Close");
  $("#winclose").setAttribute("aria-label", t("Close"));
  $("#q").placeholder = t("Search apps");
  $("#global-btn").innerHTML = `${GLOBAL_TILE()}<div class="txt"><div class="name">${esc(t("Global settings"))}</div><div class="sub">${esc(t("The override every app shares"))}</div></div>`;
}

async function start() {
  env = await call("Env");
  applyTheme();
  try { mgmt = await call("Management"); } catch { /* the Run button stays off */ }
  await setLang(env.lang);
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
