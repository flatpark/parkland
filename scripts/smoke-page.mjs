// Renders every page of the window with stubbed DOM and Wails calls, from
// `--dump` output, to catch errors in the page's code without opening a
// window:
//
//   for id in $(flatpak list --app --columns=application) global; do
//     flatpak run org.flatpark.Parkland --dump --app $id > dumps/$id.json; done
//   flatpak run org.flatpark.Parkland --dump > dumps/list.json
//   node scripts/smoke-page.mjs dumps [zh|en]
//
// The stub DOM only stores innerHTML; this checks the page's logic (every
// row type, badge and panel built from real data), not the layout.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";

const dir = process.argv[2];
const lang = process.argv[3] || "zh";
const assets = path.join(path.dirname(new URL(import.meta.url).pathname), "..", "internal", "gui", "assets");
const list = JSON.parse(fs.readFileSync(path.join(dir, "list.json"))).apps;
const pages = {}, disks = {};
for (const f of fs.readdirSync(dir)) {
  if (f === "list.json") continue;
  const j = JSON.parse(fs.readFileSync(path.join(dir, f)));
  if (j.app) { pages[j.app.key] = j.app; if (j.disk) disks[j.app.key] = j.disk; }
}

// The stub DOM.
const els = {};
function el(sel) {
  if (!els[sel]) {
    els[sel] = {
      sel, innerHTML: "", textContent: "", className: "", hidden: true, scrollTop: 0, dataset: {}, style: {},
      placeholder: "", title: "",
      addEventListener() {}, setAttribute() {}, querySelector: () => null, querySelectorAll: () => [],
      getBoundingClientRect: () => ({ left: 0, bottom: 0 }),
      showModal() { this.open = true; }, close() { this.open = false; }, focus() {}, scrollIntoView() {}, open: false,
      classList: { toggle() {}, add() {}, remove() {}, contains: () => false },
    };
  }
  return els[sel];
}
const handlers = {};
globalThis.document = {
  documentElement: { dataset: {} }, title: "",
  querySelector: el, querySelectorAll: () => [], addEventListener(type, f) { handlers[type] = f; },
};
globalThis.FormData = class { constructor(f) { this.f = f.fields; } get(k) { return this.f[k]; } };
// fire dispatches an event whose target is an element with these data-*.
async function fire(type, dataset, extra = {}) {
  const target = { dataset, id: "", tagName: extra.tagName || "DIV", fields: extra.fields, matches: () => false,
    querySelector: () => extra.input || null, value: extra.value, checked: extra.checked };
  target.closest = () => target;
  await handlers[type]({ target, preventDefault() {} });
  await new Promise((r) => setTimeout(r, 10));
}
globalThis.window = { addEventListener() {} };
globalThis.matchMedia = () => ({ matches: false, addEventListener() {} });
globalThis.MutationObserver = globalThis.ResizeObserver = class { observe() {} };

let calls = [];
const Call = {
  ByName: async (name, ...args) => {
    const m = name.split(".").pop();
    calls.push(m);
    switch (m) {
      case "Env": return { version: "smoke", lang, system_lang: lang, languages: [{ code: "en", name: "English" }, { code: "zh", name: "中文" }], prefs: {}, flatpak_version: "1.18.6", intro_seen: true, start: "" };
      case "List": return list;
      case "Detail": if (!pages[args[0]]) throw new Error("no page " + args[0]); return structuredClone(pages[args[0]]);
      case "Icon": return "";
      case "Focus": return { list };
      case "Route": return { argv: ["git"], where: "host", target: "git", reason: "the host has it", level: "fallback", sandbox_has: false, host_has: true };
      case "PreviewSpawn": return { level: "fallback", talk: false, fs: [] };
      case "SetSpawn": return { detail: structuredClone(pages[args[0]]), effect: { changed: true, narrower: true } };
      case "SetOption": return { detail: structuredClone(pages[args[0]]) };
      case "AppDisk": return disks[args[0]] || { key: args[0], deploy: { path: "/x" }, data: { path: "/d" }, data_exists: false, access: [] };
      case "GlobalDisk": return { management: { active: false, in_sandbox: true }, ...(disks.global || { var_app: { path: "/v" }, apps: [], leftovers: [], runtimes: [] }) };
      case "DiskRefresh": return null;
      case "Remotes": return {
        management: { active: true, in_sandbox: true },
        installations: [{ name: "user", kind: "user", path: "/u" }, { name: "system", kind: "system", path: "/s" }],
        self_install: "/u",
        presets: [{ name: "flathub", title: "Flathub", repo: "https://dl.flathub.org/repo/flathub.flatpakrepo", url: "https://dl.flathub.org/repo/" },
          { name: "flatpark", title: "FlatPark", repo: "https://dl.flatpark.org/flatpark.flatpakrepo", url: "https://dl.flatpark.org/" },
          { name: "gnome-nightly", title: "GNOME Nightly", repo: "https://nightly.gnome.org/gnome-nightly.flatpakrepo", url: "https://nightly.gnome.org/repo/" },
          { name: "fedora", title: "Fedora Flatpaks", repo: "oci+https://registry.fedoraproject.org", url: "oci+https://registry.fedoraproject.org" }],
        remotes: [
          { name: "flathub", title: "Flathub", url: "https://dl.flathub.org/repo/", homepage: "https://flathub.org/", comment: "Central repository", priority: "1", installation: "user", install_kind: "user", install_path: "/u", protected: true, apps: [{ key: "user/a", name: "A" }], runtimes: 3 },
          { name: "local", url: "file:///r", installation: "user", install_kind: "user", install_path: "/u", disabled: true, options: ["no-gpg-verify"], apps: [], runtimes: 0 },
        ],
        unread: ["system"],
      };
      case "About": return { version: "smoke", install: "flatpak", config_dir: "~/c", flatpak: "1.18.6", flatpark_spawn: "0.4.0", os: "Debian", runtime: "GNOME 51", kernel: "7.3", arch: "amd64", desktop: "GNOME wayland", locale: "en_US.UTF-8", go: "go1" };
      case "Management": return { active: false, requested: false, in_sandbox: true, revision: "" };
      case "UninstallInfo": {
        const p = pages[args[0]];
        return { key: args[0], id: p.app.id, name: p.app.name, ref: p.about ? p.about.ref : "app/x", installation: p.app.installation,
          install_kind: p.app.install_kind, self: p.app.id === "org.flatpark.Parkland", data_path: "/d", data_exists: true,
          data: { state: "done", size: { bytes: 1234 } }, management: { active: false }, command: [], command_delete_data: [],
          last: true, override: "/o/" + p.app.id, spawn: { id: p.app.id, config: true, dir: "/r/apps/" + p.app.id, on: true } };
      }
    }
    return {};
  },
};
let selectHandler;
const Events = { On: (name, f) => { if (name === "select") selectHandler = f; } };

// app.js imports /wails/runtime.js; load a copy that takes the stubs.
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "fpm-smoke-"));
globalThis.__wails = { Call, Events, Clipboard: { SetText: async () => {} }, Window: { ToggleMaximise() {}, Close() {} } };
fs.writeFileSync(path.join(tmp, "runtime.js"), "export const { Call, Events, Clipboard, Window } = globalThis.__wails;\n");
fs.copyFileSync(path.join(assets, "i18n.js"), path.join(tmp, "i18n.js"));
fs.cpSync(path.join(assets, "..", "..", "..", "locales"), path.join(tmp, "locales"), { recursive: true });
fs.writeFileSync(path.join(tmp, "app.js"),
  fs.readFileSync(path.join(assets, "app.js"), "utf8").replace('from "/wails/runtime.js"', 'from "./runtime.js"'));
const warn = console.warn;
let missing = 0;
console.warn = (...a) => { missing++; warn(...a); };
await import(pathToFileURL(path.join(tmp, "app.js")));
await new Promise((r) => setTimeout(r, 50));

let n = 0, bad = 0;
for (const key of [...Object.keys(pages), "\u0000intro", "settings"]) {
  els["#main"].innerHTML = "";
  selectHandler({ data: key });
  await new Promise((r) => setTimeout(r, 10));
  const spawnTab = pages[key]?.spawn?.app && !pages[key].spawn.self;
  if (pages[key] && !pages[key].global && els["#main"].innerHTML.includes("data-spawnsw")) { bad++; console.log("BAD spawn switch on the Permissions tab", key); }
  if (spawnTab) {
    // flatpark-spawn is a tab of its own.
    await fire("click", { tab: "spawn" });
    if (!els["#main"].innerHTML.includes("data-spawnsw") || els["#main"].innerHTML.includes('id="all-perms"')) { bad++; console.log("BAD spawn tab", key); }
  }
  if (spawnTab && !pages[key].spawn.on) {
    // A switched-off app: the switch and nothing else of the panel.
    const h = els["#main"].innerHTML;
    if (h.includes("data-spawnlevel")) { bad++; console.log("BAD spawn switch", key); }
  }
  if (spawnTab && pages[key].spawn.on) {
    // The spawn panel's changes (answered by the stub) and its preview.
    calls = [];
    await fire("click", { spawnlevel: "full" });
    await fire("click", { spawnop: "remove", list: "forward", name: "git" }, { tagName: "BUTTON" });
    await fire("submit", { spawnadd: "shims" }, { input: { value: "nvim" } });
    await fire("submit", { route: "" }, { fields: { command: "git status", cwd: "", sandbox_has: "", host_has: "", level: "" } });
    const h = els["#main"].innerHTML;
    if (calls.filter((c) => c === "SetSpawn").length !== 3 || !calls.includes("PreviewSpawn")) { bad++; console.log("BAD spawn calls", key, calls); }
    if (!h.includes(lang === "en" ? "Saved;" : "已保存;")) { bad++; console.log("BAD spawn effect", key); }
    if (!h.includes('class="verdict"')) { bad++; console.log("BAD route preview", key); }
  }
  if (spawnTab) await fire("click", { tab: "perm" });
  let spawnHTML = "";
  if (pages[key]?.global && pages[key].spawn) {
    // The global flatpark-spawn tab.
    await fire("click", { tab: "spawn" });
    if (!els["#main"].innerHTML.includes('data-spawnop="gc"')) { bad++; console.log("BAD global spawn tab"); }
    if ((pages[key].spawn.unused || []).length && !els["#main"].innerHTML.includes('data-spawnop="delete-unused"')) { bad++; console.log("BAD unused spawn card"); }
    spawnHTML = els["#main"].innerHTML;
    await fire("click", { tab: "perm" });
  }
  let html = els["#main"].innerHTML + spawnHTML;
  // The other tabs (Disk, About; the global page has Disk, Runtime and Remotes), then back.
  if (pages[key]) {
    for (const tabId of pages[key].global ? ["disk", "runtime", "remote"] : ["disk", "about"]) {
      await fire("click", { tab: tabId });
      if (tabId === "remote") {
        await new Promise((r) => setTimeout(r, 0));
        const h = els["#main"].innerHTML;
        if (!h.includes('<button class="btn small danger" data-rmdel="1">') || !h.includes('data-rmon="1" data-on="1"') || !/class="tipwrap"[^>]*><button disabled class="btn small danger" data-rmdel="0"/.test(h) || !h.includes('data-rminfo="0"')) { bad++; console.log("BAD remotes tab"); }
        await fire("click", { rminfo: "0" });
        if (!els["#dlg"].innerHTML.includes("data-rmurl") || !els["#dlg"].innerHTML.includes("data-rmapp")) { bad++; console.log("BAD remote details"); }
        html += els["#dlg"].innerHTML;
        // The add dialog: the installation first; Flathub is there already, FlatPark is not.
        await fire("click", { act: "remote-add" });
        const dh = els["#dlg"].innerHTML;
        if (dh.indexOf("data-rf=\"install\"") > dh.indexOf("data-rpre") || dh.includes('data-rpre="flathub"') || !dh.includes('data-rpre="flatpark"') || !dh.includes('data-rpre=""')) { bad++; console.log("BAD add remote dialog"); }
        html += dh;
      }
      const h = els["#main"].innerHTML;
      if (!h.includes(`aria-selected="true">`)) { bad++; console.log("BAD tab", key, tabId); }
      html += h;
    }
    if (!pages[key].global) {
      await fire("click", { act: "uninstall" });
      html += els["#dlg"].innerHTML;
      if (!els["#dlg"].innerHTML.includes("data-ans")) { bad++; console.log("BAD uninstall dialog", key); }
      if (pages[key].app.id !== "org.flatpark.Parkland" && !(els["#dlg"].innerHTML.includes("data-delov") && els["#dlg"].innerHTML.includes("data-delspawn"))) { bad++; console.log("BAD uninstall cleanup options", key); }
    }
    await fire("click", { tab: "perm" });
  }
  n++;
  const why = !html ? "empty" : html.includes("banner err") && !pages[key]?.errors?.length ? "error banner"
    : html.includes("undefined") ? "undefined" : html.includes("[object Object]") ? "[object Object]"
    : /flatpark-spawn set (--default|\S+\.\S+)/.test(html) ? "flatpark-spawn set" : "";
  if (why) {
    bad++;
    const i = Math.max(0, html.indexOf(why === "error banner" ? "banner err" : why) - 150);
    console.log("BAD", JSON.stringify(key), why, html.slice(i, i + 300));
  }
}
console.log(`${n} pages rendered (${lang}), ${bad} bad, ${missing} missing translations; list ${els["#list"].innerHTML.length} chars`);
fs.rmSync(tmp, { recursive: true });
process.exit(bad || missing ? 1 : 0);
