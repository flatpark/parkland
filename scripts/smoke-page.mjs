// Renders every page of the window with stubbed DOM and Wails calls, from
// `--dump` output, to catch errors in the page's code without opening a
// window:
//
//   for id in $(flatpak list --app --columns=application) global; do
//     flatpak run org.flatpark.Manager --dump --app $id > dumps/$id.json; done
//   flatpak run org.flatpark.Manager --dump > dumps/list.json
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
const pages = {};
for (const f of fs.readdirSync(dir)) {
  if (f === "list.json") continue;
  const d = JSON.parse(fs.readFileSync(path.join(dir, f))).app;
  if (d) pages[d.key] = d;
}

// The stub DOM.
const els = {};
function el(sel) {
  if (!els[sel]) {
    els[sel] = {
      sel, innerHTML: "", textContent: "", className: "", hidden: true, scrollTop: 0, dataset: {}, style: {},
      placeholder: "", title: "",
      addEventListener() {}, querySelector: () => null, querySelectorAll: () => [],
      getBoundingClientRect: () => ({ left: 0, bottom: 0 }),
    };
  }
  return els[sel];
}
const handlers = {};
globalThis.document = {
  documentElement: {}, title: "",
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

let calls = [];
const Call = {
  ByName: async (name, ...args) => {
    const m = name.split(".").pop();
    calls.push(m);
    switch (m) {
      case "Env": return { version: "smoke", lang, flatpak_version: "1.18.6", intro_seen: true, start: "" };
      case "List": return list;
      case "Detail": if (!pages[args[0]]) throw new Error("no page " + args[0]); return structuredClone(pages[args[0]]);
      case "Icon": return "";
      case "Focus": return { list };
      case "Route": return { argv: ["git"], where: "host", target: "git", reason: "the host has it", level: "fallback", sandbox_has: false, host_has: true };
    }
    return {};
  },
};
let selectHandler;
const Events = { On: (name, f) => { if (name === "select") selectHandler = f; } };
const Clipboard = { SetText: async () => {} };

// app.js imports /wails/runtime.js; load a copy that takes the stubs.
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "fpm-smoke-"));
globalThis.__wails = { Call, Events, Clipboard };
fs.writeFileSync(path.join(tmp, "runtime.js"), "export const { Call, Events, Clipboard } = globalThis.__wails;\n");
fs.copyFileSync(path.join(assets, "i18n.js"), path.join(tmp, "i18n.js"));
fs.writeFileSync(path.join(tmp, "app.js"),
  fs.readFileSync(path.join(assets, "app.js"), "utf8").replace('from "/wails/runtime.js"', 'from "./runtime.js"'));
const warn = console.warn;
let missing = 0;
console.warn = (...a) => { missing++; warn(...a); };
await import(pathToFileURL(path.join(tmp, "app.js")));
await new Promise((r) => setTimeout(r, 50));

let n = 0, bad = 0;
for (const key of [...Object.keys(pages), "\u0000intro"]) {
  els["#main"].innerHTML = "";
  selectHandler({ data: key });
  await new Promise((r) => setTimeout(r, 10));
  if (pages[key]?.spawn?.app) {
    // The spawn panel's local interactions.
    await fire("click", { level: "full" });
    await fire("click", { spawncmd: "forward-=git" });
    await fire("submit", { spawnadd: "shims" }, { input: { value: "nvim" } });
    await fire("submit", { route: "" }, { fields: { command: "git status", cwd: "", sandbox_has: "", host_has: "", level: "" } });
    const h = els["#main"].innerHTML;
    if (!h.includes("level=full") && !h.includes("shims+=nvim")) { bad++; console.log("BAD spawn command", key); }
    if (!h.includes('class="verdict"')) { bad++; console.log("BAD route preview", key); }
  }
  const html = els["#main"].innerHTML;
  n++;
  if (!html || html.includes("banner err") && !pages[key]?.errors?.length || html.includes("undefined") || html.includes("[object Object]")) {
    bad++;
    console.log("BAD", JSON.stringify(key), html.slice(0, 300));
  }
}
console.log(`${n} pages rendered (${lang}), ${bad} bad, ${missing} missing translations; list ${els["#list"].innerHTML.length} chars`);
fs.rmSync(tmp, { recursive: true });
process.exit(bad || missing ? 1 : 0);
