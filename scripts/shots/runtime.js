// Stand-in for the Wails runtime (/wails/runtime.js) when the page is
// rendered for screenshots (shoot.py): calls are answered from --dump
// output in /data/<set>/ (list.json, and <key with / as _>.json per page),
// icons from /icon/<app id>. The query string picks the data set, the
// language and the page:
//   ?data=host&lang=zh&start=<key>   (start "intro" for the intro page)
// Changes are not made: a change answers with the page as it is.
const q = new URLSearchParams(location.search);
const base = "/data/" + (q.get("data") || "host") + "/";
const pages = new Map();
const json = async (u) => { const r = await fetch(u); if (!r.ok) throw new Error(u + ": " + r.status); return r.json(); };
let list = null;
const getList = async () => (list ??= (await json(base + "list.json")).apps);
async function dump(key) {
  if (!pages.has(key)) pages.set(key, await json(base + key.replaceAll("/", "_") + ".json"));
  return structuredClone(pages.get(key));
}
const page = async (key) => (await dump(key)).app;

const handlers = {
  async Env() {
    const start = q.get("start") || "";
    return { version: "0.1.0", lang: q.get("lang") || "zh", system_lang: q.get("lang") || "zh", prefs: {}, flatpak_version: q.get("flatpak") || "1.18.6",
      in_sandbox: true, intro_seen: start !== "intro", start: start === "intro" ? "" : start };
  },
  // The settings page's choices, kept for the page's life.
  async SetPrefs(p) {
    const sys = q.get("lang") || "zh";
    return { lang: p.lang || sys, system_lang: sys, prefs: p };
  },
  async Restart() { throw new Error("not in screenshots"); },
  List: getList,
  async PermissionIndex() { return (await json(base + "list.json")).perm_index; },
  Detail: page,
  async Icon(key) {
    const row = (await getList()).find((a) => a.key === key);
    if (!row || !row.has_icon) return "";
    const r = await fetch("/icon/" + encodeURIComponent(row.id));
    return r.ok ? r.text() : "";
  },
  async Focus() { return { list: await getList() }; },
  async Apply(key) { return { detail: await page(key) }; },
  async Reset(key) { return { detail: await page(key) }; },
  // The spawn panel: a change to full counts as one that grants the
  // talk-name (so a shot can show the question); a change answers with the
  // page as it is and a narrowing effect.
  async PreviewSpawn(key, e) { return { grants: e.level === "full", effect: { changed: true } }; },
  async SetSpawn(key) { return { detail: await page(key), effect: { changed: true, narrower: true } }; },
  async Route() {
    return { argv: ["git", "status"], where: "host", target: "git", reason: "the host has it", level: "fallback",
      sandbox_has: false, host_has: true, asked_host: true };
  },
  async SetOption(key) { return { detail: await page(key) }; },
  // Global deny: the question answers from preview.json (the gdeny set);
  // a change answers with the page as it is.
  async PreviewGlobal() { return { preview: await json(base + "preview.json") }; },
  async UndoGlobal() { return { detail: await page("global") }; },
  async ClearGlobalDenies() { return { detail: await page("global") }; },
  async RecoverGlobal() { return { detail: await page("global") }; },
  async ExemptFromGlobal(key) { return { detail: await page(key) }; },
  // The Disk tabs: the measurements --dump made.
  async AppDisk(key) { return (await dump(key)).disk; },
  async GlobalDisk() { return (await dump("global")).disk; },
  async DiskMeasure(key) { return (await dump(key)).disk; },
  async DiskRefresh() {},
  async OpenDir() {},
  async Management() { return { active: false, requested: false, in_sandbox: true, revision: "" }; },
  async SetManagement() { return { management: { active: false, requested: true, in_sandbox: true, restart: true } }; },
  // The uninstall dialog without the management mode (nothing runs).
  async UninstallInfo(key) {
    const d = await dump(key), a = d.app.app;
    return { key, id: a.id, name: a.name, ref: d.app.about.ref, installation: a.installation, install_kind: a.install_kind,
      self: a.id === "org.flatpark.Parkland", data_path: d.disk ? d.disk.data.path : "", data_exists: !!(d.disk && d.disk.data_exists),
      data: d.disk ? d.disk.data : {}, management: { active: false, requested: false, in_sandbox: true }, command: [], command_delete_data: [] };
  },
  async Uninstall() { return { error: "not in screenshots", code: "management" }; },
  async IntroSeen() {},
  async Open() {},
};

export const Call = {
  ByName(name, ...args) {
    const m = name.split(".").pop();
    const h = handlers[m];
    return h ? h(...args) : Promise.reject(new Error("no stand-in for " + m));
  },
};
export const Events = { On() {} };
export const Clipboard = { SetText: async () => {} };
export const Window = { Close: async () => {}, ToggleMaximise: async () => {} };
