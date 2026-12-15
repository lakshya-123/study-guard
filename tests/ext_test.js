"use strict";
// Runs the extension's background script against a fake Chrome and a fake Study Guard program.
// node tests/ext_test.js
const fs = require("fs");
const path = require("path");
const vm = require("vm");
const assert = require("assert");

const EXT = path.join(__dirname, "..", "extension");
let failures = 0;

function makeWorld(setup) {
  const w = {
    wins: [{ id: 1, focused: true, state: "normal", tabs: [{ id: 11, active: true, url: "https://www.youtube.com/watch?v=1", title: "Video", audible: false, mutedInfo: { muted: false }, incognito: false }] }],
    updates: [], msgs: [], posts: [], listeners: {}, alive: { 47615: false, 47616: true, 47617: false },
    answer: null,
  };
  const ev = (name) => ({ addListener: (f) => { (w.listeners[name] = w.listeners[name] || []).push(f); } });
  w.chrome = {
    runtime: {
      getURL: (p) => "chrome-extension://mpjmllbhmpechdoodebpebolclkgpbel/" + p,
      getManifest: () => ({ version: "1.0.0" }),
      onInstalled: ev("installed"), onStartup: ev("startup"), onMessage: ev("message"),
    },
    offscreen: { hasDocument: async () => true, createDocument: async () => {} },
    alarms: { create: () => {}, onAlarm: ev("alarm") },
    tabs: {
      onRemoved: ev("removed"), onActivated: ev("activated"), onUpdated: ev("updated"),
      update: async (id, props) => { w.updates.push({ id, props }); },
      sendMessage: (id, m) => { w.msgs.push({ id, m }); return Promise.resolve(); },
    },
    windows: { getAll: async () => JSON.parse(JSON.stringify(w.wins)), onFocusChanged: ev("focus") },
  };
  w.fetch = async (url, opt) => {
    const port = +new URL(url).port;
    w.posts.push({ port, body: JSON.parse(opt.body) });
    if (!w.alive[port]) throw new Error("refused");
    const rep = JSON.parse(opt.body);
    const tabs = (w.answer || ((t) => ({ id: t.id, do: /youtube/.test(t.url) ? "block" : "ok", text: "Off-task time is used up for today" })));
    return { ok: true, json: async () => ({ tabs: rep.tabs.map(tabs), uiPort: port, blocking: true }) };
  };
  if (setup) setup(w);
  const ctx = { chrome: w.chrome, fetch: w.fetch, AbortController, setTimeout, clearTimeout, console, URL, Date, Map, JSON, Promise, encodeURIComponent };
  vm.createContext(ctx);
  vm.runInContext(fs.readFileSync(path.join(EXT, "background.js"), "utf8"), ctx);
  w.ctx = ctx;
  w.fire = (name, ...a) => (w.listeners[name] || []).forEach((f) => f(...a));
  return w;
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function test(name, fn) {
  try { await fn(); console.log("ok   " + name); } catch (e) { failures++; console.log("FAIL " + name + "\n     " + (e.stack || e)); }
}

(async () => {
  await test("finds the port and blocks an off-task tab", async () => {
    const w = makeWorld();
    await sleep(50);
    assert.ok(w.posts.some((p) => p.port === 47616), "tried the second port");
    const up = w.updates.find((u) => u.id === 11);
    assert.ok(up, "tab was sent to the block page");
    assert.ok(up.props.url.startsWith("chrome-extension://mpjmllbhmpechdoodebpebolclkgpbel/block.html?r="), up.props.url);
    assert.ok(up.props.url.includes(encodeURIComponent("https://www.youtube.com/watch?v=1")));
    assert.ok(up.props.url.endsWith("&p=47616"));
  });

  await test("doesn't send the block page to itself again", async () => {
    const w = makeWorld((w) => {
      w.wins[0].tabs[0].url = "chrome-extension://mpjmllbhmpechdoodebpebolclkgpbel/block.html?r=x";
      w.answer = (t) => ({ id: t.id, do: "block" });
    });
    await sleep(50);
    assert.strictEqual(w.updates.length, 0);
  });

  await test("reports active, audible and playing tabs only", async () => {
    const w = makeWorld();
    await sleep(50);
    w.wins = [{ id: 1, focused: false, state: "normal", tabs: [
      { id: 1, active: true, url: "https://claude.ai/artifact/x", title: "Notes" },
      { id: 2, active: false, url: "https://example.com", title: "bg" },
      { id: 3, active: false, url: "https://music.example", title: "song", audible: true },
    ] }, { id: 2, focused: true, state: "minimized", tabs: [{ id: 4, active: true, url: "https://a.example", title: "A" }] }];
    w.answer = (t) => ({ id: t.id, do: "ok" });
    w.posts.length = 0;
    w.fire("message", { type: "media", playing: true, visible: true }, { tab: { id: 4 } });
    w.fire("message", { type: "tick" }, {});
    await sleep(50);
    const rep = w.posts[w.posts.length - 1].body;
    assert.deepStrictEqual(rep.tabs.map((t) => t.id).sort(), [1, 3, 4]);
    assert.strictEqual(rep.focusedWindow, 2);
    const t4 = rep.tabs.find((t) => t.id === 4);
    assert.strictEqual(t4.videoPlaying, true);
    assert.strictEqual(t4.visible, false, "minimized window isn't visible");
    assert.strictEqual(rep.tabs.find((t) => t.id === 3).audible, true);
  });

  await test("shows and hides the strip", async () => {
    const w = makeWorld();
    w.answer = (t) => ({ id: t.id, do: "strip", text: "Off-task: 12 min left today" });
    await sleep(50);
    assert.ok(w.msgs.some((m) => m.id === 11 && m.m.text === "Off-task: 12 min left today"));
    w.answer = (t) => ({ id: t.id, do: "ok" });
    w.msgs.length = 0;
    w.fire("message", { type: "tick" }, {});
    await sleep(50);
    assert.ok(w.msgs.some((m) => m.id === 11 && m.m.text === ""));
  });

  await test("keeps trying when the program is down, and status says so", async () => {
    const w = makeWorld();
    w.alive = { 47615: false, 47616: false, 47617: false };
    await sleep(50);
    assert.strictEqual(w.updates.length, 0);
    let st;
    w.fire("message", { type: "status" }, {}, (s) => (st = s));
    assert.strictEqual(st.ok, false);
    w.alive[47617] = true;
    w.fire("message", { type: "tick" }, {});
    await sleep(50);
    w.fire("message", { type: "status" }, {}, (s) => (st = s));
    assert.strictEqual(st.ok, true);
    assert.strictEqual(st.port, 47617);
  });

  await test("stale media reports are ignored", async () => {
    const w = makeWorld();
    w.answer = (t) => ({ id: t.id, do: "ok" });
    w.fire("message", { type: "media", playing: true, visible: true }, { tab: { id: 11 } });
    const realNow = Date.now;
    w.ctx.Date.now = () => realNow() + 10000;
    w.posts.length = 0;
    w.fire("message", { type: "tick" }, {});
    await sleep(50);
    w.ctx.Date.now = realNow;
    const rep = w.posts[w.posts.length - 1].body;
    assert.strictEqual(rep.tabs[0].videoPlaying, false);
  });

  // block page: shows only web addresses as "try again"
  await test("block page refuses non-web addresses", async () => {
    const html = {};
    const els = {};
    const mk = (id) => (els[id] = els[id] || { id, textContent: "", href: "", style: {}, onclick: null });
    const ctx = {
      URLSearchParams, location: { search: "?r=Night%20lock%20is%20on&u=" + encodeURIComponent("javascript:alert(1)") + "&p=abc", href: "" },
      document: { getElementById: mk }, history: { length: 1, back() {} },
    };
    vm.createContext(ctx);
    vm.runInContext(fs.readFileSync(path.join(EXT, "block.js"), "utf8"), ctx);
    assert.strictEqual(els.reason.textContent, "Night lock is on");
    assert.strictEqual(els.again.style.display, "none");
    assert.strictEqual(els.open.href, "http://127.0.0.1:47615/");
    void html;
  });

  // manifest
  await test("manifest is valid and its key gives the ID the program expects", async () => {
    const m = JSON.parse(fs.readFileSync(path.join(EXT, "manifest.json"), "utf8"));
    assert.strictEqual(m.manifest_version, 3);
    const crypto = require("crypto");
    const h = crypto.createHash("sha256").update(Buffer.from(m.key, "base64")).digest("hex").slice(0, 32);
    const id = [...h].map((c) => String.fromCharCode(97 + parseInt(c, 16))).join("");
    const go = fs.readFileSync(path.join(__dirname, "..", "core", "extid.go"), "utf8");
    assert.ok(go.includes('"' + id + '"'), "extid.go has " + id);
    for (const f of [m.background.service_worker, ...m.content_scripts[0].js, "block.html", "offscreen.html", "popup.html", ...Object.values(m.icons)]) {
      assert.ok(fs.existsSync(path.join(EXT, f)), "missing " + f);
    }
  });

  console.log(failures ? failures + " failed" : "all extension tests passed");
  process.exit(failures ? 1 : 0);
})();
