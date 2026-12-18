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
    updates: [], created: [], removed: [], msgs: [], posts: [], listeners: {}, alive: { 47615: false, 47616: true, 47617: false },
    answer: null,
  };
  const ev = (name) => ({ addListener: (f) => { (w.listeners[name] = w.listeners[name] || []).push(f); } });
  w.chrome = {
    runtime: {
      getURL: (p) => "chrome-extension://mpjmllbhmpechdoodebpebolclkgpbel/" + p,
      getManifest: () => ({ version: "1.1.0" }),
      onInstalled: ev("installed"), onStartup: ev("startup"), onMessage: ev("message"),
    },
    offscreen: { hasDocument: async () => true, createDocument: async () => {} },
    alarms: { create: () => {}, onAlarm: ev("alarm") },
    tabs: {
      onRemoved: ev("removed"), onActivated: ev("activated"), onUpdated: ev("updated"),
      update: async (id, props) => { w.updates.push({ id, props }); },
      create: async (props) => { w.created.push(props); return { id: 99 }; },
      remove: async (id) => { w.removed.push(id); },
      sendMessage: (id, m) => { w.msgs.push({ id, m }); return Promise.resolve(); },
      query: async () => { for (const win of w.wins) for (const t of win.tabs || []) if (t.active && win.focused) return [JSON.parse(JSON.stringify(t))]; return []; },
    },
    windows: { getAll: async () => JSON.parse(JSON.stringify(w.wins)), onFocusChanged: ev("focus") },
  };
  w.calls = []; // requests to /api/*
  w.blockAnswer = { status: 200, body: { reason: "focus", endsText: "until the focus block ends at 3:30 PM", backURL: "https://claude.ai/artifact/notes" } };
  w.markAnswer = { status: 200, body: { ok: true } };
  const reply = (a) => ({ ok: a.status >= 200 && a.status < 300, status: a.status,
    headers: { get: (k) => (/content-type/i.test(k) ? (a.type || "application/json; charset=utf-8") : null) },
    json: async () => (typeof a.body === "string" ? JSON.parse(a.body) : JSON.parse(JSON.stringify(a.body))) });
  w.fetch = async (url, opt) => {
    const u = new URL(url);
    const port = +u.port;
    opt = opt || {};
    if (u.pathname.startsWith("/api/")) {
      w.calls.push({ port, path: u.pathname, site: u.searchParams.get("site"), method: opt.method || "GET", headers: opt.headers || {}, body: opt.body ? JSON.parse(opt.body) : null });
      if (!w.alive[port]) throw new Error("refused");
      return reply(u.pathname === "/api/block" ? w.blockAnswer : w.markAnswer);
    }
    w.posts.push({ port, body: JSON.parse(opt.body), raw: opt.body });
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
const EXT_URL = "chrome-extension://mpjmllbhmpechdoodebpebolclkgpbel/";
// ask: send a message to the background script and wait for its reply.
const ask = (w, msg, sender) => new Promise((res) => {
  w.fire("message", msg, sender || {}, res);
  setTimeout(() => res(undefined), 3000);
});
const utf8 = (s) => Buffer.byteLength(s, "utf8");
const plain = (x) => JSON.parse(JSON.stringify(x)); // objects from the script's own realm, for deepStrictEqual

// fakeEl: just enough of a DOM element for content.js and block.js.
function fakeEl(tag, id) {
  const el = {
    tagName: String(tag || "div").toUpperCase(), id, textContent: "", href: "", disabled: false, hidden: false, className: "", title: "",
    style: { cssText: "", display: "", props: {}, setProperty(k, v, pr) { this.props[k] = v + (pr ? " !" + pr : ""); } },
    type: "", children: [], listeners: {}, isConnected: false, onclick: null, attrs: {},
    setAttribute(k, v) { this.attrs[k] = String(v); }, getAttribute(k) { return this.attrs[k]; },
    append(...c) { for (const x of c) this.children.push(x); },
    appendChild(c) { this.children.push(c); c.isConnected = true; return c; },
    attachShadow() { this.shadow = fakeEl("shadow-root"); return this.shadow; },
    addEventListener(t, f) { (this.listeners[t] = this.listeners[t] || []).push(f); },
    remove() { this.isConnected = false; },
    fire(t, e) { (this.listeners[t] || []).forEach((f) => f(e || {})); },
    click(trusted) {
      const e = { isTrusted: trusted !== false, type: "click" };
      (this.listeners.click || []).forEach((f) => f(e));
      if (this.onclick) return this.onclick(e);
    },
  };
  return el;
}

// blockPage: runs block.js with a fake page and a fake background that answers with answer(msg).
function blockPage(search, answer) {
  const els = {};
  const sent = [];
  const mk = (id) => (els[id] = els[id] || fakeEl(id === "back" || id === "study" || id === "notstudy" ? "button" : "p", id));
  const ctx = {
    URLSearchParams, URL, Promise, setTimeout, location: { search, href: "" }, document: { getElementById: mk }, history: { length: 3, back() { ctx.wentBack = true; } },
    chrome: { runtime: { lastError: undefined, sendMessage: (m, cb) => { sent.push(m); const a = answer ? answer(m) : undefined; setTimeout(() => cb(a), 1); } } },
  };
  vm.createContext(ctx);
  vm.runInContext(fs.readFileSync(path.join(EXT, "block.js"), "utf8"), ctx);
  return { els, sent, ctx };
}

// contentPage: runs content.js with a fake page.
function contentPage(setup) {
  const p = { videos: [], sent: [], listeners: [], timers: [], intervals: [], answer: () => ({ ok: true, text: "Saved." }), stored: {}, sets: [] };
  const root = fakeEl("html");
  p.document = {
    visibilityState: "visible", pictureInPictureElement: null, documentElement: root, listeners: {},
    querySelectorAll: (sel) => (sel === "video" ? p.videos : []),
    createElement: (t) => fakeEl(t),
    createElementNS: (ns, t) => fakeEl(t),
    addEventListener(t, f) { (this.listeners[t] = this.listeners[t] || []).push(f); },
  };
  p.root = root;
  const ctx = {
    document: p.document, String, Date, Math,
    setInterval: (f) => { p.intervals.push(f); return p.intervals.length; }, clearInterval: () => {},
    setTimeout: (f) => { p.timers.push(f); return 1; }, clearTimeout: () => {},
    location: { hostname: "www.youtube.com", port: "" }, innerWidth: 1280, innerHeight: 720,
    chrome: { storage: { local: {
      get: (k, cb) => cb({ [k]: p.stored[k] }),
      set: (o) => { p.sets.push(JSON.parse(JSON.stringify(o))); Object.assign(p.stored, o); },
      remove: (k) => { delete p.stored[k]; },
    } }, runtime: { lastError: undefined, onMessage: { addListener: (f) => p.listeners.push(f) },
      sendMessage: (m, cb) => { p.sent.push(m); if (cb) cb(p.answer(m)); } } },
  };
  ctx.window = ctx;
  ctx.top = ctx;
  if (setup) setup(p, ctx);
  vm.createContext(ctx);
  vm.runInContext(fs.readFileSync(path.join(EXT, "content.js"), "utf8"), ctx);
  p.ctx = ctx;
  p.strip = (text, pill) => p.listeners.forEach((f) => f({ type: "strip", text, pill }));
  p.host = () => { const host = root.children[root.children.length - 1]; return host && host.isConnected ? host : null; };
  // the pill element inside the closed shadow root (after its style element, when there is one)
  p.bar = () => { const h = p.host(); return h ? h.shadow.children.find((c) => c.className && /\bpill\b/.test(c.className)) : null; };
  p.parts = () => { const b = p.bar(); if (!b) return null; const [chip, acts, note] = b.children; return { chip, text: chip.children[1], acts, study: acts.children[0], not: acts.children[1], note }; };
  return p;
}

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

  await test("shows and hides the pill, with the numbers worked out the app's way", async () => {
    const w = makeWorld();
    w.answer = (t) => ({ id: t.id, do: "strip", text: "Off-task: 12 min left today", reason: "not on your study list" });
    await sleep(50);
    const m = w.msgs.find((m) => m.id === 11);
    assert.ok(m && m.m.text === "Off-task: 12 min left today", "the program's words travel along");
    assert.ok(m.m.pill, "a pill is sent");
    w.answer = (t) => ({ id: t.id, do: "ok" });
    w.msgs.length = 0;
    w.fire("message", { type: "tick" }, {});
    await sleep(50);
    assert.ok(w.msgs.some((m) => m.id === 11 && m.m.text === "" && m.m.pill === null));
  });

  await test("keeps trying when the program is down, and status says so", async () => {
    const w = makeWorld();
    w.alive = { 47615: false, 47616: false, 47617: false };
    await sleep(50);
    assert.strictEqual(w.updates.length, 0);
    let st = await ask(w, { type: "status" });
    assert.strictEqual(st.ok, false);
    w.alive[47617] = true;
    w.fire("message", { type: "tick" }, {});
    await sleep(50);
    st = await ask(w, { type: "status" });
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


  // ---- A8: picture-in-picture ----
  await test("QA: muted video in picture-in-picture (tab not active) is reported as visible", async () => {
    const w = makeWorld();
    w.answer = (t) => ({ id: t.id, do: "ok" });
    await sleep(50);
    w.wins = [{ id: 1, focused: true, state: "normal", tabs: [
      { id: 1, active: true, url: "https://claude.ai/artifact/x", title: "Notes" },
      { id: 2, active: false, url: "https://www.youtube.com/watch?v=c", title: "Live cricket", audible: false, mutedInfo: { muted: true } },
    ] }];
    // content.js in a PiP tab: video in picture-in-picture, document hidden (tab in background)
    w.fire("message", { type: "media", playing: true, visible: false, pip: true }, { tab: { id: 2 } });
    w.posts.length = 0;
    w.fire("message", { type: "tick" }, {});
    await sleep(50);
    const t2 = w.posts[w.posts.length - 1].body.tabs.find((t) => t.id === 2);
    assert.ok(t2, "PiP tab reported");
    assert.strictEqual(t2.visible, true, "PiP video is on screen but reported visible=" + t2.visible);
    assert.strictEqual(t2.videoPlaying, true);
    assert.strictEqual(t2.pip, true);
  });

  await test("picture-in-picture stays visible when its Chrome window is minimized", async () => {
    const w = makeWorld();
    w.answer = (t) => ({ id: t.id, do: "ok" });
    await sleep(50);
    w.wins = [{ id: 1, focused: false, state: "minimized", tabs: [{ id: 5, active: true, url: "https://www.youtube.com/watch?v=d", title: "Film" }] }];
    w.fire("message", { type: "media", playing: false, visible: false, pip: true }, { tab: { id: 5 } });
    w.posts.length = 0;
    w.fire("message", { type: "tick" }, {});
    await sleep(50);
    const t5 = w.posts[w.posts.length - 1].body.tabs.find((t) => t.id === 5);
    assert.strictEqual(t5.visible, true);
    assert.strictEqual(t5.videoPlaying, true, "a PiP video counts as playing even if content.js said playing=false");
  });

  await test("a stale picture-in-picture report is ignored", async () => {
    const w = makeWorld();
    w.answer = (t) => ({ id: t.id, do: "ok" });
    await sleep(50);
    w.wins = [{ id: 1, focused: true, state: "normal", tabs: [{ id: 1, active: true, url: "https://a.example", title: "A" }, { id: 2, active: false, url: "https://b.example", title: "B" }] }];
    w.fire("message", { type: "media", playing: true, visible: false, pip: true }, { tab: { id: 2 } });
    const realNow = Date.now;
    w.ctx.Date.now = () => realNow() + 10000;
    w.posts.length = 0;
    w.fire("message", { type: "tick" }, {});
    await sleep(50);
    w.ctx.Date.now = realNow;
    assert.ok(!w.posts[w.posts.length - 1].body.tabs.some((t) => t.id === 2), "old PiP report dropped");
  });

  await test("content script reports a muted, small picture-in-picture video as playing PiP", async () => {
    const small = { tagName: "VIDEO", paused: false, ended: false, muted: true, readyState: 4, getBoundingClientRect: () => ({ width: 100, height: 60 }) };
    const p = contentPage((p) => { p.videos = [small]; p.document.visibilityState = "hidden"; });
    p.intervals[0]();
    let m = p.sent.filter((x) => x.type === "media").pop();
    assert.deepStrictEqual({ playing: m.playing, pip: m.pip }, { playing: false, pip: false }, "small muted video alone is not counted");
    p.document.pictureInPictureElement = small;
    (p.document.listeners.enterpictureinpicture || []).forEach((f) => f({}));
    m = p.sent.filter((x) => x.type === "media").pop();
    assert.strictEqual(m.pip, true);
    assert.strictEqual(m.playing, true);
    assert.strictEqual(m.visible, false);
    small.paused = true;
    (p.document.listeners.leavepictureinpicture || []).forEach((f) => f({}));
    m = p.sent.filter((x) => x.type === "media").pop();
    assert.strictEqual(m.pip, false, "paused PiP video isn't playing");
  });

  await test("content script sees a video playing in a document picture-in-picture window", async () => {
    const v = { tagName: "VIDEO", paused: false, ended: false, muted: true };
    const p = contentPage((p, ctx) => {
      ctx.documentPictureInPicture = { window: { document: { querySelectorAll: () => [v] } }, addEventListener: () => {} };
    });
    p.intervals[0]();
    const m = p.sent.filter((x) => x.type === "media").pop();
    assert.strictEqual(m.pip, true);
    assert.strictEqual(m.playing, true);
  });

  // ---- QA 10: size caps; B1: no empty titles ----
  await test("url and title are cut to 4 KB of UTF-8 without splitting a character", async () => {
    const w = makeWorld((w) => {
      w.wins[0].tabs[0].url = "https://example.com/?" + "a".repeat(9000);
      w.wins[0].tabs[0].title = "अध्याय ".repeat(1000) + "😀".repeat(500);
      w.answer = (t) => ({ id: t.id, do: "ok" });
    });
    await sleep(50);
    const t = w.posts[w.posts.length - 1].body.tabs[0];
    assert.ok(utf8(t.url) <= 4096 && utf8(t.url) > 4000, "url bytes " + utf8(t.url));
    assert.ok(utf8(t.title) <= 4096 && utf8(t.title) > 4000, "title bytes " + utf8(t.title));
    assert.ok(!/\uFFFD/.test(Buffer.from(t.title, "utf8").toString("utf8")), "no broken character");
    assert.ok(t.title.startsWith("अध्याय"));
    const raw = w.posts[w.posts.length - 1].raw;
    assert.ok(utf8(raw) < 9000, "whole report stays small: " + utf8(raw));
  });

  await test("short url and title are sent unchanged", async () => {
    const w = makeWorld((w) => { w.wins[0].tabs[0].title = "NCERT Physics – Chapter 4"; w.answer = (t) => ({ id: t.id, do: "ok" }); });
    await sleep(50);
    const t = w.posts[w.posts.length - 1].body.tabs[0];
    assert.strictEqual(t.url, "https://www.youtube.com/watch?v=1");
    assert.strictEqual(t.title, "NCERT Physics – Chapter 4");
  });

  await test("an empty or blank title is never sent (it would match any window)", async () => {
    const w = makeWorld((w) => {
      w.wins[0].tabs = [
        { id: 1, active: true, url: "https://example.com/page/", title: "" },
        { id: 2, active: false, audible: true, url: "https://music.example/x", title: "   " },
        { id: 3, active: false, audible: true, url: "", title: "" },
      ];
      w.answer = (t) => ({ id: t.id, do: "ok" });
    });
    await sleep(50);
    const tabs = w.posts[w.posts.length - 1].body.tabs;
    assert.strictEqual(tabs.find((t) => t.id === 1).title, "example.com/page");
    assert.strictEqual(tabs.find((t) => t.id === 2).title, "music.example/x");
    assert.ok(tabs.every((t) => t.title.trim() !== ""), JSON.stringify(tabs.map((t) => t.title)));
  });

  await test("the report keeps its shape", async () => {
    const w = makeWorld((w) => { w.answer = (t) => ({ id: t.id, do: "ok" }); });
    await sleep(50);
    const rep = w.posts[w.posts.length - 1].body;
    assert.deepStrictEqual(Object.keys(rep).sort(), ["focusedWindow", "tabs", "version"]);
    assert.strictEqual(rep.version, "1.1.0");
    assert.deepStrictEqual(Object.keys(rep.tabs[0]).sort(),
      ["active", "audible", "id", "incognito", "muted", "pip", "title", "url", "videoPlaying", "visible", "windowId"]);
  });

  // ---- D2: block reason from GET /api/block ----
  await test("background asks GET /api/block on the answering port and passes reason, end text and back address", async () => {
    const w = makeWorld();
    await sleep(50);
    const r = await ask(w, { type: "block", port: 47616 }, { url: EXT_URL + "block.html?r=x", tab: { id: 11 } });
    assert.strictEqual(r.ok, true);
    assert.strictEqual(r.reason, "focus");
    assert.strictEqual(r.endsText, "until the focus block ends at 3:30 PM");
    assert.strictEqual(r.backURL, "https://claude.ai/artifact/notes");
    const c = w.calls.find((c) => c.path === "/api/block");
    assert.strictEqual(c.port, 47616);
    assert.strictEqual(c.method, "GET");
  });

  await test("background names the blocked page in GET /api/block?site= so the mark can be offered (e2e C15)", async () => {
    const w = makeWorld();
    await sleep(50);
    await ask(w, { type: "block", port: 47616, site: "https://en.wikipedia.org/wiki/Quark" }, { url: EXT_URL + "block.html?r=x", tab: { id: 11 } });
    const c = w.calls.find((c) => c.path === "/api/block");
    assert.strictEqual(c.site, "https://en.wikipedia.org/wiki/Quark");
    await ask(w, { type: "block", port: 47616, site: "javascript:alert(1)" }, { url: EXT_URL + "block.html?r=x", tab: { id: 11 } });
    const d = w.calls.filter((c) => c.path === "/api/block").pop();
    assert.strictEqual(d.site, null, "only web addresses are passed on");
  });

  await test("background also reads Go's default field names from /api/block", async () => {
    const w = makeWorld();
    w.blockAnswer = { status: 200, body: { Reason: "limit", EndsText: "until 4:00 AM", BackURL: "" } };
    const r = await ask(w, { type: "block" }, { url: EXT_URL + "block.html" });
    assert.deepStrictEqual([r.ok, r.reason, r.endsText, r.backURL], [true, "limit", "until 4:00 AM", ""]);
  });

  await test("block info: a refusal from the program is passed on; no answer says down", async () => {
    const w = makeWorld();
    w.blockAnswer = { status: 503, body: { error: "Another account on this laptop is using Study Guard right now." } };
    let r = await ask(w, { type: "block" }, { url: EXT_URL + "block.html" });
    assert.strictEqual(r.ok, false);
    assert.strictEqual(r.text, "Another account on this laptop is using Study Guard right now.");
    w.alive = { 47615: false, 47616: false, 47617: false };
    r = await ask(w, { type: "block" }, { url: EXT_URL + "block.html" });
    assert.deepStrictEqual([r.ok, r.down], [false, true]);
    w.alive = { 47615: true, 47616: false, 47617: false };
    w.blockAnswer = { status: 404, type: "text/plain", body: "\"404 page not found\"" };
    r = await ask(w, { type: "block" }, { url: EXT_URL + "block.html" });
    assert.deepStrictEqual([r.ok, r.down], [false, true], "an old program without /api/block counts as not answering");
  });

  function blockAnswerFor(info) {
    return (m) => (m.type === "block" ? info : m.type === "leave" ? { ok: true } : m.type === "mark" ? { ok: true, text: "Marked by you." } : undefined);
  }
  const blockedYT = "?r=Off-task%20time%20is%20used%20up%20for%20today&u=" + encodeURIComponent("https://www.youtube.com/watch?v=1") + "&p=47616";

  await test("block page shows the true reason and end text for a focus block", async () => {
    const b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "focus", endsText: "until the focus block ends at 3:30 PM", backURL: "https://claude.ai/artifact/notes" }));
    await sleep(20);
    assert.strictEqual(b.sent[0].type, "block");
    assert.strictEqual(b.sent[0].port, 47616);
    assert.strictEqual(b.els.reason.textContent, "A focus block is on");
    assert.strictEqual(b.els.ends.textContent, "Off-task sites stay blocked until the focus block ends at 3:30 PM. Study sites still open.");
    assert.ok(!/4 AM/.test(b.els.ends.textContent));
    assert.strictEqual(b.els.pass.style.display, "none", "no pass line during a focus block");
  });

  await test("block page wording for the limit and night lock", async () => {
    let b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "limit", endsText: "until 4:00 AM", backURL: "" }));
    await sleep(20);
    assert.strictEqual(b.els.reason.textContent, "Off-task time is used up for today");
    assert.strictEqual(b.els.ends.textContent, "Off-task sites stay blocked until 4 AM. Study sites still open.", "the app's clock: no :00");
    assert.ok(!b.els.pass || b.els.pass.style.display !== "none", "pass line stays for the limit");
    assert.notStrictEqual(b.els.again.style.display, "none", "after a pass, 'Try this page again' can work");
    b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "night", endsText: "until 5:00 AM", backURL: "" }));
    await sleep(20);
    assert.strictEqual(b.els.reason.textContent, "Night lock is on");
    assert.strictEqual(b.els.ends.textContent, "It lasts until 5 AM.");
    assert.strictEqual(b.els.again.style.display, "none", "no 'Try this page again' during the night lock");
    b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "", endsText: "", backURL: "" }));
    await sleep(20);
    assert.strictEqual(b.els.reason.textContent, "This page isn't blocked now");
  });

  await test("block page says plainly when Study Guard doesn't answer", async () => {
    const b = blockPage(blockedYT, blockAnswerFor({ ok: false, down: true }));
    await sleep(20);
    assert.ok(/isn't answering on this laptop/.test(b.els.ends.textContent), b.els.ends.textContent);
    const c = blockPage(blockedYT, () => undefined); // background not running at all
    await sleep(20);
    assert.ok(/isn't answering on this laptop/.test(c.els.ends.textContent));
  });

  await test("Back to study opens the last study page, never history.back()", async () => {
    const b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "limit", endsText: "until 4:00 AM", backURL: "https://claude.ai/artifact/notes" }));
    await b.els.back.click();
    await sleep(20);
    const leave = b.sent.find((m) => m.type === "leave");
    assert.strictEqual(leave.url, "https://claude.ai/artifact/notes");
    assert.ok(!b.ctx.wentBack, "history.back() would return to the blocked page");
  });

  await test("Back to study never goes back to the blocked page itself, or to a non-web address", async () => {
    for (const back of ["https://www.youtube.com/watch?v=1", "https://www.youtube.com/watch?v=1#t=3", "javascript:alert(1)", "chrome://settings"]) {
      const b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "limit", endsText: "", backURL: back }));
      await b.els.back.click();
      await sleep(20);
      assert.strictEqual(b.sent.find((m) => m.type === "leave").url, "", back);
    }
    const c = blockPage(blockedYT, blockAnswerFor({ ok: false, down: true }));
    await c.els.back.click();
    await sleep(20);
    assert.strictEqual(c.sent.find((m) => m.type === "leave").url, "", "no answer: a new tab");
  });

  await test("background: Back with an address moves the tab there; without one it opens a new tab and closes this one", async () => {
    const w = makeWorld();
    await sleep(50);
    const me = { url: EXT_URL + "block.html?r=x", tab: { id: 11, windowId: 1 } };
    let r = await ask(w, { type: "leave", url: "https://claude.ai/artifact/notes" }, me);
    assert.strictEqual(r.ok, true);
    assert.deepStrictEqual(plain(w.updates.pop()), { id: 11, props: { url: "https://claude.ai/artifact/notes" } });
    r = await ask(w, { type: "leave", url: "" }, me);
    assert.deepStrictEqual(plain(w.created), [{ windowId: 1, active: true }]);
    assert.deepStrictEqual(w.removed, [11]);
    // Chrome refuses a file address (no file access): fall back to a new tab
    w.created.length = 0; w.removed.length = 0;
    w.chrome.tabs.update = async () => { throw new Error("Cannot navigate to a file URL"); };
    r = await ask(w, { type: "leave", url: "file:///C:/Study/ncert.pdf" }, me);
    assert.strictEqual(r.ok, true);
    assert.deepStrictEqual([w.created.length, plain(w.removed)], [1, [11]]);
    w.chrome.tabs.update = async (id, props) => { w.updates.push({ id, props }); };
    // a web page can't use this to move its tab
    w.created.length = 0; w.removed.length = 0; const n = w.updates.length;
    w.fire("message", { type: "leave", url: "https://evil.example" }, { url: "https://evil.example/", tab: { id: 11, windowId: 1 } }, () => {});
    await sleep(20);
    assert.deepStrictEqual([w.created.length, w.removed.length, w.updates.length], [0, 0, n]);
  });

  // ---- C2: one-tap correction ----
  await test("block page marks the blocked site on a click and shows the program's answer", async () => {
    const b = blockPage(blockedYT, (m) => (m.type === "mark" ? { ok: false, text: "YouTube is covered by an off-task rule, so it can't be marked as study." } : { ok: true, reason: "limit", endsText: "" }));
    await sleep(20);
    assert.ok(!b.sent.some((m) => m.type === "mark"), "nothing is marked on its own");
    b.els.study.click(false); // a script's fake click
    await sleep(20);
    assert.ok(!b.sent.some((m) => m.type === "mark"), "untrusted click ignored");
    b.els.study.click();
    await sleep(20);
    const m = b.sent.find((x) => x.type === "mark");
    assert.deepStrictEqual([m.host, m.study], ["www.youtube.com", true]);
    assert.strictEqual(b.els.marknote.textContent, "YouTube is covered by an off-task rule, so it can't be marked as study.");
    assert.strictEqual(b.els.study.disabled, false, "buttons come back after a refusal");
    b.els.notstudy.click();
    await sleep(20);
    assert.strictEqual(b.sent.filter((x) => x.type === "mark")[1].study, false);
  });

  await test("block page hides the mark buttons for a non-web address", async () => {
    const b = blockPage("?u=" + encodeURIComponent("file:///C:/Users/x/game.html"), blockAnswerFor({ ok: true, reason: "limit" }));
    assert.strictEqual(b.els.markbox.style.display, "none");
  });

  await test("background marks via POST /api/mark {host, study} and passes on the answer or refusal", async () => {
    const w = makeWorld();
    await sleep(50);
    w.markAnswer = { status: 400, body: { error: "You can mark 3 sites as study a day. You've used all 3 today." } };
    let r = await ask(w, { type: "mark", study: true, host: "www.youtube.com" }, { url: EXT_URL + "block.html?u=x", tab: { id: 11 } });
    assert.deepStrictEqual(plain(r), { ok: false, text: "You can mark 3 sites as study a day. You've used all 3 today." });
    const c = w.calls.find((c) => c.path === "/api/mark");
    assert.deepStrictEqual(plain(c.body), { host: "www.youtube.com", study: true });
    assert.strictEqual(c.method, "POST");
    assert.strictEqual(c.headers["X-SG"], "1");
    assert.strictEqual(c.port, 47616);
    w.markAnswer = { status: 200, body: { ok: true, message: "Marked by you: counts as essential today and as study from tomorrow." } };
    r = await ask(w, { type: "mark", study: true, host: "testbook.com" }, { url: EXT_URL + "block.html" });
    assert.deepStrictEqual(plain(r), { ok: true, text: "Marked by you: counts as essential today and as study from tomorrow." });
    w.markAnswer = { status: 200, body: { ok: true } };
    r = await ask(w, { type: "mark", study: false, host: "testbook.com" }, { url: EXT_URL + "block.html" });
    assert.strictEqual(r.ok, true);
    assert.ok(/not study/.test(r.text), r.text);
  });

  await test("a page's strip can only mark its own site", async () => {
    const w = makeWorld();
    await sleep(50);
    const r = await ask(w, { type: "mark", study: true, host: "claude.ai" }, { url: "https://Games.Example/play", tab: { id: 11, url: "https://Games.Example/play" } });
    assert.strictEqual(r.ok, true);
    assert.deepStrictEqual(plain(w.calls.find((c) => c.path === "/api/mark").body), { host: "games.example", study: true });
  });

  await test("marking refuses non-web pages and says so when the program is down", async () => {
    const w = makeWorld();
    await sleep(50);
    let r = await ask(w, { type: "mark", study: true }, { url: "file:///C:/notes/a.pdf", tab: { id: 11 } });
    assert.strictEqual(r.ok, false);
    assert.strictEqual(w.calls.filter((c) => c.path === "/api/mark").length, 0);
    r = await ask(w, { type: "mark", study: true, host: "bad host/x" }, { url: EXT_URL + "block.html" });
    assert.strictEqual(r.ok, false);
    w.alive = { 47615: false, 47616: false, 47617: false };
    r = await ask(w, { type: "mark", study: true, host: "testbook.com" }, { url: EXT_URL + "block.html" });
    assert.strictEqual(r.ok, false);
    assert.ok(/isn't answering/.test(r.text));
  });

  await test("nothing is ever marked without a click", async () => {
    const w = makeWorld((w) => { w.answer = (t) => ({ id: t.id, do: "strip", text: "Off-task: 3 min left today" }); });
    for (let i = 0; i < 5; i++) { w.fire("message", { type: "tick" }, {}); await sleep(15); }
    w.answer = (t) => ({ id: t.id, do: "block", text: "x" });
    for (let i = 0; i < 3; i++) { w.fire("message", { type: "tick" }, {}); await sleep(15); }
    assert.strictEqual(w.calls.filter((c) => c.path === "/api/mark").length, 0);
  });

  const PILL = { kind: "left", level: "neutral", text: "18 min left", short: "18m", label: "18 min of off-task time left today.", canStudy: true };

  await test("pill has Study / Not study; a click marks and shows the answer", async () => {
    const p = contentPage();
    p.answer = (m) => (m.type === "mark" ? { ok: false, text: "This site is covered by an off-task rule." } : undefined);
    p.strip("Off-task: 18 min left today", PILL);
    const x = p.parts();
    assert.ok(x, "pill shown");
    assert.strictEqual(x.text.textContent, "18 min left", "opens with the full words");
    assert.deepStrictEqual([x.study.textContent, x.not.textContent], ["Study", "Not study"]);
    assert.strictEqual(x.acts.hidden, false);
    assert.ok(!p.sent.some((m) => m.type === "mark"), "nothing marked on its own");
    x.study.click(false);
    assert.ok(!p.sent.some((m) => m.type === "mark"), "a page script's click is ignored");
    x.study.click();
    assert.deepStrictEqual(plain(p.sent.filter((m) => m.type === "mark")), [{ type: "mark", study: true }]);
    assert.strictEqual(x.note.textContent, "This site is covered by an off-task rule.");
    assert.strictEqual(x.note.hidden, false);
    x.not.click();
    assert.strictEqual(p.sent.filter((m) => m.type === "mark")[1].study, false);
    // the answer stays readable when the pill is no longer needed, then goes
    p.strip("", null);
    assert.ok(p.bar(), "answer still on screen");
    assert.strictEqual(x.study.hidden, true);
    const realNow = Date.now;
    p.ctx.Date.now = () => realNow() + 9000;
    p.timers.forEach((f) => f());
    p.ctx.Date.now = realNow;
    assert.strictEqual(p.bar(), null, "pill gone after the answer");
  });

  await test("pill says plainly when the program doesn't answer a click", async () => {
    const p = contentPage();
    p.answer = () => undefined;
    p.strip("Off-task: 2 min left today", Object.assign({}, PILL, { level: "amber", text: "2 min left", short: "2m" }));
    const x = p.parts();
    x.study.click();
    assert.ok(/isn't answering on this laptop/.test(x.note.textContent), x.note.textContent);
  });

  await test("pill never breaks the page: closed shadow root, no room taken, clicks only on the pill, top z-index", async () => {
    const p = contentPage();
    p.strip("x", PILL);
    const h = p.host();
    assert.strictEqual(h.tagName, "STUDY-GUARD-PILL", "its own element name: page rules for div don't reach it");
    assert.ok(h.shadow, "shadow root");
    assert.strictEqual(h.style.props.position, "fixed !important");
    assert.strictEqual(h.style.props["z-index"], "2147483647 !important");
    assert.strictEqual(h.style.props["pointer-events"], "none !important");
    assert.strictEqual(h.style.props.width, "0 !important", "takes no room: no layout shift");
    const css = h.shadow.children.find((c) => c.tagName === "STYLE").textContent;
    assert.ok(/\.pill\{position:fixed;right:16px;bottom:16px/.test(css), "bottom right, 16px inset (fewer site controls there)");
    assert.ok(!/top:12px/.test(css), "never at the top right, over a site's sign-in button");
    assert.ok(/pointer-events:auto/.test(css), "the pill itself takes clicks");
    assert.ok(/border-radius:16px/.test(css) && /min-height:32px/.test(css) && /0 4px 12px rgba\(0,0,0,\.18\)/.test(css), "32px pill, radius 16, the report's shadow");
    assert.ok(/#171B1F/.test(css) && /#F5A524/.test(css) && /#D93025/.test(css), "dark tokens: surface, warn, off-task");
    assert.ok(/prefers-reduced-motion/.test(css));
    // no documentElement yet: wait rather than append to the document itself
    const q = contentPage((q) => { q.document.documentElement = null; });
    q.strip("x", PILL);
    assert.strictEqual(q.root.children.length, 0);
  });

  await test("pill colours: neutral above 10 min, amber at 10 or less and in a pass, red only at 0", async () => {
    const p = contentPage();
    const cls = () => p.bar().className;
    p.strip("x", PILL);
    assert.ok(/\bneutral\b/.test(cls()), cls());
    p.strip("x", Object.assign({}, PILL, { level: "amber", text: "10 min left", short: "10m" }));
    assert.ok(/\bamber\b/.test(cls()), cls());
    p.strip("x", Object.assign({}, PILL, { level: "red", text: "0 min left", short: "0m" }));
    assert.ok(/\bred\b/.test(cls()), cls());
  });

  await test("pill collapses to the short number, opens again when its colour changes and on hover", async () => {
    const p = contentPage();
    p.strip("x", PILL);
    const x = p.parts();
    assert.strictEqual(x.text.textContent, "18 min left");
    p.timers.forEach((f) => f()); // the 6 s timer
    p.timers.length = 0;
    assert.strictEqual(x.text.textContent, "18m", "collapsed");
    assert.strictEqual(x.acts.hidden, true, "no buttons when collapsed");
    assert.strictEqual(x.chip.getAttribute("aria-expanded"), "false");
    p.strip("x", Object.assign({}, PILL, { text: "17 min left", short: "17m" }));
    assert.strictEqual(x.text.textContent, "17m", "same colour: stays collapsed, number moves");
    // pointer over the collapsed pill: it opens where it is (it no longer jumps away)
    p.bar().fire("pointerenter");
    assert.ok(!/\blow\b/.test(p.bar().className), p.bar().className);
    assert.strictEqual(x.text.textContent, "17 min left");
    p.bar().fire("pointerleave");
    p.timers.forEach((f) => f());
    p.timers.length = 0;
    assert.strictEqual(x.text.textContent, "17m");
    p.strip("x", Object.assign({}, PILL, { level: "amber", text: "10 min left", short: "10m" }));
    assert.strictEqual(x.text.textContent, "10 min left", "turning amber opens it");
    // the chip is a button: a keyboard press toggles it
    x.chip.click();
    assert.strictEqual(x.text.textContent, "10m");
    x.chip.click();
    assert.strictEqual(x.text.textContent, "10 min left");
    assert.ok(/10 min of off-task|18 min of off-task/.test(x.chip.getAttribute("aria-label")) || /Study Guard:/.test(x.chip.getAttribute("aria-label")));
  });

  // ---- R3: the pill's place ----
  const at = (el) => [el.style.right, el.style.bottom];
  await test("pill starts at the bottom right, 16px in from both edges", async () => {
    const p = contentPage();
    p.strip("x", PILL);
    assert.deepStrictEqual(at(p.bar()), ["16px", "16px"]);
    p.bar().fire("pointerenter");
    assert.deepStrictEqual(at(p.bar()), ["16px", "16px"], "hovering doesn't move it");
  });

  await test("pill is draggable; its place is remembered for the site; a drag doesn't click", async () => {
    const p = contentPage();
    p.strip("x", PILL);
    const b = p.bar(), x = p.parts();
    const ev = (cx, cy) => ({ isTrusted: true, button: 0, pointerId: 1, clientX: cx, clientY: cy, preventDefault() {} });
    b.fire("pointerdown", ev(1200, 700));
    b.fire("pointermove", ev(1202, 701));
    assert.deepStrictEqual(at(b), ["16px", "16px"], "a 3px wobble isn't a drag");
    b.fire("pointermove", ev(700, 400));
    assert.deepStrictEqual(at(b), ["516px", "316px"], "follows the pointer");
    assert.ok(/\bdragging\b/.test(b.className), b.className);
    b.fire("pointerup", ev(700, 400));
    assert.deepStrictEqual(plain(p.sets.pop()), { "pill:www.youtube.com": { r: 516, b: 316 } }, "saved for this site");
    assert.ok(!/\bdragging\b/.test(b.className));
    const before = x.text.textContent;
    x.chip.click(); // the click that ends a drag on the chip
    assert.strictEqual(x.text.textContent, before, "the drag didn't also open or close it");
    x.study.click();
    assert.ok(!p.sent.some((m) => m.type === "mark"), "nor mark the site");
    p.timers.forEach((f) => f()); // the drag's click guard ends
    p.timers.length = 0;
    // never off screen
    b.fire("pointerdown", ev(700, 400));
    b.fire("pointermove", ev(-500, -900));
    assert.deepStrictEqual(at(b), ["1156px", "684px"], "kept 4px inside the window");
    b.fire("pointerup", ev(-500, -900));
    // a dragged pill that isn't really a person's press is ignored
    b.fire("pointerdown", Object.assign(ev(10, 10), { isTrusted: false }));
    b.fire("pointermove", ev(300, 300));
    assert.deepStrictEqual(at(b), ["1156px", "684px"]);
  });

  await test("pill comes back where the person left it on that site; Alt+arrows move it; double-click resets", async () => {
    const p = contentPage((p) => { p.stored["pill:www.youtube.com"] = { r: 300, b: 200 }; });
    p.strip("x", PILL);
    const b = p.bar();
    assert.deepStrictEqual(at(b), ["300px", "200px"]);
    b.fire("keydown", { isTrusted: true, altKey: true, key: "ArrowLeft", preventDefault() {} });
    b.fire("keydown", { isTrusted: true, altKey: true, key: "ArrowUp", preventDefault() {} });
    assert.deepStrictEqual(at(b), ["316px", "216px"]);
    assert.deepStrictEqual(plain(p.stored["pill:www.youtube.com"]), { r: 316, b: 216 });
    b.fire("keydown", { isTrusted: true, altKey: false, key: "ArrowLeft" });
    assert.deepStrictEqual(at(b), ["316px", "216px"], "plain arrows belong to the page");
    b.fire("dblclick", { isTrusted: true });
    assert.deepStrictEqual(at(b), ["16px", "16px"]);
    assert.ok(!("pill:www.youtube.com" in p.stored), "forgotten");
    const q = contentPage((q, ctx) => { q.stored["pill:www.youtube.com"] = { r: 300, b: 200 }; ctx.location = { hostname: "en.wikipedia.org", port: "" }; });
    q.strip("x", PILL);
    assert.deepStrictEqual(at(q.bar()), ["16px", "16px"], "another site: its own place");
  });

  await test("pill never sits over a page control: it rises until the control is clear", async () => {
    // A page with a row of buttons along the bottom 60px; the pill is 120 x 32 in a 1280 x 720 window.
    const p = contentPage((p, ctx) => {
      const mk = p.document.createElement;
      p.document.createElement = (t) => {
        const e = mk(t);
        e.getBoundingClientRect = function () {
          const r = parseFloat(this.style.right) || 16, bo = parseFloat(this.style.bottom) || 16;
          return { left: 1280 - r - 120, right: 1280 - r, top: 720 - bo - 32, bottom: 720 - bo, width: 120, height: 32 };
        };
        return e;
      };
      const button = Object.assign(fakeEl("button"), { nodeType: 1, parentElement: null });
      const plainDiv = Object.assign(fakeEl("div"), { nodeType: 1, parentElement: null });
      p.document.elementsFromPoint = (x, y) => [y > 660 ? button : plainDiv];
    });
    p.strip("x", PILL);
    assert.deepStrictEqual(at(p.bar()), ["16px", "72px"], "lifted just clear of the buttons (8px apart)");
    // a place the person chose is kept even over a control
    const b = p.bar();
    const ev = (cx, cy) => ({ isTrusted: true, button: 0, pointerId: 1, clientX: cx, clientY: cy, preventDefault() {} });
    b.fire("pointerdown", ev(1000, 600));
    b.fire("pointermove", ev(1000, 656));
    b.fire("pointerup", ev(1000, 656));
    p.intervals[0]();
    assert.deepStrictEqual(at(b), ["16px", "16px"], "dragged there by the person: it stays");
  });

  await test("pill with controls everywhere above it stays in its corner rather than wander", async () => {
    const p = contentPage((p) => {
      const mk = p.document.createElement;
      p.document.createElement = (t) => {
        const e = mk(t);
        e.getBoundingClientRect = function () {
          const r = parseFloat(this.style.right) || 16, bo = parseFloat(this.style.bottom) || 16;
          return { left: 1280 - r - 120, right: 1280 - r, top: 720 - bo - 32, bottom: 720 - bo, width: 120, height: 32 };
        };
        return e;
      };
      const link = Object.assign(fakeEl("a"), { nodeType: 1, parentElement: null });
      p.document.elementsFromPoint = () => [link];
    });
    p.strip("x", PILL);
    assert.deepStrictEqual(at(p.bar()), ["16px", "16px"]);
  });

  await test("pill hides Study / Not study where marking isn't offered (#11)", async () => {
    const p = contentPage();
    p.strip("x", Object.assign({}, PILL, { canStudy: false }));
    const x = p.parts();
    assert.strictEqual(x.acts.hidden, true);
    assert.strictEqual(x.study.hidden, true);
  });

  await test("pass: a live countdown from the seconds left", async () => {
    const p = contentPage();
    p.strip("Pass: 4:12 left", { kind: "pass", level: "amber", text: "Pass · 4:12 left", short: "4:12", label: "Pass", passLeftSec: 252, canStudy: true });
    const x = p.parts();
    assert.strictEqual(x.text.textContent, "Pass · 4:12 left");
    const realNow = Date.now;
    p.ctx.Date.now = () => realNow() + 2000;
    p.intervals[p.intervals.length - 1]();
    p.ctx.Date.now = realNow;
    assert.strictEqual(x.text.textContent, "Pass · 4:10 left");
    assert.ok(/\bamber\b/.test(p.bar().className));
    p.strip("Pass", { kind: "pass", level: "amber", text: "", short: "", label: "Pass", passLeftSec: 3725, canStudy: true });
    assert.strictEqual(x.text.textContent, "Pass · 1:02:05 left", "over an hour: h:mm:ss");
  });

  await test("pill goes away when the background stops answering (Study Guard stopped)", async () => {
    const p = contentPage();
    p.strip("x", PILL);
    assert.ok(p.bar());
    const realNow = Date.now;
    p.ctx.Date.now = () => realNow() + 7000;
    p.intervals[0](); // the 2 s media timer also checks for silence
    p.ctx.Date.now = realNow;
    assert.strictEqual(p.bar(), null);
  });

  await test("no pill on Study Guard's own page", async () => {
    const p = contentPage((p, ctx) => { ctx.location = { hostname: "127.0.0.1", port: "47616" }; });
    p.strip("x", PILL);
    assert.strictEqual(p.root.children.length, 0);
    assert.ok(!p.sent.some((m) => m.type === "hello"), "doesn't even ask");
    const q = contentPage((q, ctx) => { ctx.location = { hostname: "127.0.0.1", port: "8080" }; });
    q.strip("x", PILL);
    assert.ok(q.bar(), "another local page is a page like any other");
  });

  await test("no pill in a frame: only the top page", async () => {
    const p = contentPage((p, ctx) => { ctx.top = {}; });
    assert.strictEqual(p.listeners.length, 0);
    assert.strictEqual(p.sent.length, 0);
  });

  await test("#17: a page whose script starts late asks for its pill and shows it at once", async () => {
    const p = contentPage((p) => { p.answer = (m) => (m.type === "hello" ? { type: "strip", text: "x", pill: PILL } : undefined); });
    assert.ok(p.sent.some((m) => m.type === "hello"));
    assert.ok(p.bar(), "shown without waiting for the next report");
    assert.strictEqual(p.parts().text.textContent, "18 min left");
    const q = contentPage((q) => { q.answer = () => null; });
    assert.strictEqual(q.bar(), null, "nothing to show: nothing shown");
  });

  await test("#17: the pill comes back when the page replaces its document", async () => {
    const p = contentPage();
    p.strip("x", PILL);
    const h = p.host();
    h.isConnected = false; // document.open() / a framework re-rendering <html>
    p.strip("x", PILL);
    assert.strictEqual(h.isConnected, true);
  });

  // ---- R2: one number rule, pill states, #11 ----
  await test("numbers: floored minutes, left = limit - shown used (the app's rule, #12)", async () => {
    const w = makeWorld();
    const n = w.ctx.numbers({ offUsedMs: 12.9 * 60000, limitMin: 30, studyMs: (4 * 60 + 59) * 60000 + 59000 });
    assert.strictEqual(n.offUsedMin, 12);
    assert.strictEqual(n.offLeftMin, 18, "30 - 12, not floor(30 - 12.9) = 17");
    assert.strictEqual(n.leftText, "18 min left");
    assert.strictEqual(n.usedText, "12 of 30 min used");
    assert.strictEqual(n.studyText, "4h 59m", "never rounds study up to 5h 00m");
    assert.strictEqual(n.level, "neutral");
    // the program's own minutes win when it sends them
    const m = w.ctx.numbers({ offUsedMs: 12.9 * 60000, limitMin: 30, studyMs: 1, offLeftMin: 6, offUsedMin: 24, studyMin: 299 });
    assert.deepStrictEqual([m.offLeftMin, m.offUsedMin, m.studyText, m.level], [6, 24, "4h 59m", "amber"]);
    assert.strictEqual(w.ctx.numbers({ offUsedMs: 31 * 60000, limitMin: 30 }).offLeftMin, 0, "never below 0");
    assert.strictEqual(w.ctx.numbers({ offUsedMs: 31 * 60000, limitMin: 30 }).overText, "Over by 1 min");
    assert.strictEqual(w.ctx.numbers({}).studyText, "0 min");
    assert.deepStrictEqual(["0 min", "45 min", "1h 00m", "4h 05m", "12h 40m"], [0, 45, 60, 245, 760].map((x) => w.ctx.fmtDur(x)));
    assert.deepStrictEqual(["18m", "1h 5m"], [18, 65].map((x) => w.ctx.fmtShort(x)));
    const k = w.ctx.numbers({ passesPerDay: 2, passesUsed: 0, passMin: 5 });
    assert.deepStrictEqual([k.passesLeft, k.passMin], [2, 5]);
    assert.strictEqual(w.ctx.numbers({}).passesLeft, null, "unknown stays unknown");
  });

  await test("pill states: neutral > 10 min, amber <= 10 and in a pass, red only at 0; watch-only never red", async () => {
    const w = makeWorld();
    const pill = (ans, d) => plain(w.ctx.pillFor(Object.assign({ text: "", reason: "not on your study list" }, d || {}), w.ctx.numbers(ans), "https://games.example/"));
    let p = pill({ offUsedMs: 12 * 60000, limitMin: 30 });
    assert.deepStrictEqual([p.kind, p.level, p.text, p.short], ["left", "neutral", "18 min left", "18m"]);
    p = pill({ offUsedMs: 19 * 60000, limitMin: 30 });
    assert.deepStrictEqual([p.level, p.text], ["neutral", "11 min left"]);
    p = pill({ offUsedMs: 20 * 60000, limitMin: 30 });
    assert.deepStrictEqual([p.level, p.text], ["amber", "10 min left"]);
    p = pill({ offUsedMs: 29.99 * 60000, limitMin: 30 });
    assert.deepStrictEqual([p.level, p.text, p.short], ["amber", "1 min left", "1m"], "29.99 used shows as 29: 1 min left");
    p = pill({ offUsedMs: 30 * 60000, limitMin: 30 });
    assert.deepStrictEqual([p.level, p.text, p.short], ["red", "0 min left", "0m"]);
    p = pill({ offUsedMs: 37 * 60000, limitMin: 30 }, { text: "Past your off-task limit: 37 min used" });
    assert.deepStrictEqual([p.kind, p.level, p.text, p.short], ["over", "red", "Over by 7 min", "+7m"]);
    p = pill({ offUsedMs: 30 * 60000, limitMin: 30 }, { text: "Pass: 4:12 left" });
    assert.deepStrictEqual([p.kind, p.level, p.text, p.short, p.passLeftSec], ["pass", "amber", "Pass · 4:12 left", "4:12", 252]);
    p = pill({ offUsedMs: 30 * 60000, limitMin: 30, passLeftSec: 61 }, { text: "Pass: 9:99 left" });
    assert.deepStrictEqual([p.text, p.passLeftSec], ["Pass · 1:01 left", 61], "the program's seconds win");
    p = pill({ offUsedMs: 12 * 60000, limitMin: 30, watchOnly: true });
    assert.deepStrictEqual([p.kind, p.level, p.text], ["watch", "neutral", "18 min left · practice day"]);
    p = pill({ offUsedMs: 73 * 60000, limitMin: 30, watchOnly: true });
    assert.deepStrictEqual([p.level, p.text, p.short], ["amber", "Over by 43 min · not blocking today", "+43m"]);
  });

  await test("#11: Study is offered only where marking can work; an older program keeps today's buttons", async () => {
    const w = makeWorld();
    const can = (d, ans, url) => w.ctx.pillFor(Object.assign({ text: "" }, d), w.ctx.numbers(Object.assign({ limitMin: 30 }, ans || {})), url || "https://www.youtube.com/").canStudy;
    assert.strictEqual(can({ reason: "on your list as off-task" }), false, "covered by an off-task rule");
    assert.strictEqual(can({ reason: "past the 60-minute limit for The Hindu" }), false, "a study site over its cap");
    assert.strictEqual(can({ reason: "not on your study list" }), true);
    assert.strictEqual(can({}), true, "no reason at all: as before");
    assert.strictEqual(can({ reason: "not on your study list", canMarkStudy: false }), false, "the program's own flag wins");
    assert.strictEqual(can({ reason: "on your list as off-task", canMarkStudy: true }), true);
    assert.strictEqual(can({ reason: "not on your study list" }, { noStudyMark: ["youtube.com"] }), false, "noStudyMark from the program");
  });

  await test("the pill goes to the page with the decision; a late page gets it on hello; a closed tab is forgotten", async () => {
    const w = makeWorld();
    w.answer = (t) => ({ id: t.id, do: "strip", text: "Off-task: 6 min left today", reason: "on your list as off-task" });
    w.fetch = ((orig) => orig)(w.fetch);
    await sleep(50);
    const m = w.msgs.filter((m) => m.id === 11).pop().m;
    assert.strictEqual(m.pill.canStudy, false);
    const hello = await ask(w, { type: "hello" }, { tab: { id: 11 }, url: "https://www.youtube.com/" });
    assert.ok(hello && hello.pill, "cached pill sent back at once");
    assert.strictEqual(hello.pill.text, m.pill.text);
    w.fire("removed", 11);
    w.posts.length = 0;
    w.fire("message", { type: "hello" }, { tab: { id: 11 } }, (r) => assert.strictEqual(r, null));
    await sleep(30);
    assert.ok(w.posts.length > 0, "no pill known: ask the program now");
  });

  await test("status after a service worker restart asks the program first; it names the active off-task site", async () => {
    const w = makeWorld((w) => { w.answer = (t) => ({ id: t.id, do: "strip", text: "x", reason: "not on your study list" }); });
    const st = await ask(w, { type: "status" });
    assert.strictEqual(st.ok, true, "no stale 'Not connected' right after a restart");
    assert.strictEqual(st.answer.leftText.endsWith(" left"), true);
    assert.deepStrictEqual(plain(st.site), { host: "youtube.com", name: "youtube.com", markHost: "www.youtube.com", offTask: true, canMarkStudy: true });
  });

  await test("block info: canMarkStudy passes through only when the program sends it; Back gets the study page's title", async () => {
    const w = makeWorld((w) => {
      w.wins[0].tabs = [{ id: 11, active: true, url: "https://claude.ai/artifact/notes", title: "Profit and loss" }];
      w.answer = (t) => ({ id: t.id, do: "ok", cat: "study" });
    });
    await sleep(50);
    let r = await ask(w, { type: "block" }, { url: EXT_URL + "block.html" });
    assert.ok(!("canMarkStudy" in r), "older program: no flag, the page keeps its buttons");
    assert.strictEqual(r.backTitle, "Profit and loss");
    w.blockAnswer = { status: 200, body: { reason: "limit", endsText: "until 4:00 AM", backURL: "https://claude.ai/artifact/notes#top", canMarkStudy: false, passesLeft: 2, passMin: 5, studyMin: 299 } };
    r = await ask(w, { type: "block" }, { url: EXT_URL + "block.html" });
    assert.deepStrictEqual([r.canMarkStudy, r.backTitle, r.passesLeft, r.passMin, r.studyText], [false, "Profit and loss", 2, 5, "4h 59m"]);
  });

  const limitInfo = (more) => Object.assign({ ok: true, reason: "limit", endsText: "until 4:00 AM", backURL: "https://claude.ai/artifact/notes" }, more || {});

  await test("block page: no 'This is study' when the program says so (#11); kept when it doesn't say", async () => {
    let b = blockPage(blockedYT, blockAnswerFor(limitInfo({ canMarkStudy: false })));
    await sleep(20);
    assert.strictEqual(b.els.markbox.style.display, "none");
    b = blockPage(blockedYT, blockAnswerFor(limitInfo()));
    await sleep(20);
    assert.ok(!b.els.markbox || b.els.markbox.style.display !== "none", "field absent: today's behaviour");
    assert.strictEqual(b.els.markq.textContent, "Is youtube.com part of your study?");
    assert.strictEqual(b.els.url.textContent, "youtube.com", "the site, not the whole address");
  });

  await test("block page: Back to <last study page>, passes left, and the two numbers", async () => {
    let b = blockPage(blockedYT, blockAnswerFor(limitInfo({ backTitle: "Profit and loss", passesLeft: 2, passMin: 5, studyText: "4h 59m" })));
    await sleep(20);
    assert.strictEqual(b.els.back.textContent, "Back to Profit and loss");
    assert.strictEqual(b.els.pass.textContent, "2 passes left (5 min each). Get one in Study Guard, then press \"Try this page again\".");
    assert.deepStrictEqual([b.els.studied.textContent, b.els.untilk.textContent, b.els.until.textContent, b.els.nums.hidden], ["4h 59m", "Back at", "4 AM", false]);
    assert.strictEqual(b.els.nums.className, "nums", "limit: studied first, then Back at");
    b = blockPage(blockedYT, blockAnswerFor(limitInfo({ backTitle: "", passesLeft: 1 })));
    await sleep(20);
    assert.strictEqual(b.els.back.textContent, "Back to claude.ai", "no title: the site");
    assert.strictEqual(b.els.pass.textContent, "1 pass left. Get one in Study Guard, then press \"Try this page again\".");
    assert.strictEqual(b.els.studiedbox.hidden, true, "no study number: its cell hides");
    b = blockPage(blockedYT, blockAnswerFor(limitInfo({ passesLeft: 0 })));
    await sleep(20);
    assert.strictEqual(b.els.pass.textContent, "No passes left today.");
    b = blockPage(blockedYT, blockAnswerFor(limitInfo({ backURL: "", passesLeft: undefined })));
    await sleep(20);
    assert.strictEqual(b.els.back.textContent, "", "no study page: the page's own 'Back to study' stays");
    assert.ok(!b.els.pass || b.els.pass.textContent === "", "unknown passes: the page's general words stay untouched");
    const t = "A focus block title that is much longer than forty characters in all";
    b = blockPage(blockedYT, blockAnswerFor(limitInfo({ backTitle: t })));
    await sleep(20);
    assert.ok(b.els.back.textContent.length <= 49 && b.els.back.textContent.endsWith("…"), b.els.back.textContent);
  });

  await test("block page: focus counts down in mm:ss (accent, first box); night shows when the lock ends", async () => {
    const at = new Date(Date.now() + 28.5 * 60000);
    const h = at.getHours() % 12 || 12, mm = String(at.getMinutes()).padStart(2, "0"), ap = at.getHours() < 12 ? "AM" : "PM";
    let b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "focus", endsText: `until the focus block ends at ${h}:${mm} ${ap}`, backURL: "", studyText: "5h 02m" }));
    await sleep(20);
    assert.strictEqual(b.els.untilk.textContent, "Left in this block");
    assert.ok(/^2[78]:\d\d$/.test(b.els.until.textContent), b.els.until.textContent);
    assert.strictEqual(b.els.until.className, "v accent");
    assert.strictEqual(b.els.nums.className, "nums lead", "the countdown leads, as in the native window");
    assert.strictEqual(b.els.again.style.display, "none", "'Try this page again' can't work before the block ends");
    const shown = mm === "00" ? `${h} ${ap}` : `${h}:${mm} ${ap}`; // whole hours drop ":00" (round 3 rule)
    assert.strictEqual(b.els.ends.textContent, `Off-task sites stay blocked until the focus block ends at ${shown}. Study sites still open.`);
    // the program's own seconds win when it sends them
    b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "focus", endsText: `until the focus block ends at ${h}:${mm} ${ap}`, focusLeftSec: 37 * 60 + 15 }));
    await sleep(20);
    assert.strictEqual(b.els.until.textContent, "37:15");
    b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "focus", endsText: "until the focus block ends at 9:27 PM", focusLeftSec: 3725 }));
    await sleep(20);
    assert.strictEqual(b.els.until.textContent, "1:02:05", "over an hour: h:mm:ss");
    b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "night", endsText: "until the night lock ends at 5:00 AM" }));
    await sleep(20);
    assert.deepStrictEqual([b.els.untilk.textContent, b.els.until.textContent], ["Lock ends at", "5 AM"]);
    b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "night", endsText: "until the night lock ends at 5:30 AM" }));
    await sleep(20);
    assert.strictEqual(b.els.until.textContent, "5:30 AM");
  });

  await test("block page: the program's friendly name for the site, when it sends one", async () => {
    let b = blockPage(blockedYT, blockAnswerFor(limitInfo({ display: "YouTube" })));
    await sleep(20);
    assert.strictEqual(b.els.url.textContent, "YouTube");
    assert.strictEqual(b.els.markq.textContent, "Is YouTube part of your study?");
    b = blockPage(blockedYT, blockAnswerFor(limitInfo({ display: "  " })));
    await sleep(20);
    assert.strictEqual(b.els.url.textContent, "youtube.com", "blank name: the site");
    const w = makeWorld((w) => { w.answer = (t) => ({ id: t.id, do: "ok", cat: "study" }); });
    await sleep(50);
    w.blockAnswer = { status: 200, body: { reason: "limit", endsText: "until 4:00 AM", backURL: "", display: "YouTube" } };
    const r = await ask(w, { type: "block" }, { url: EXT_URL + "block.html" });
    assert.strictEqual(r.display, "YouTube");
  });

  // popup: the same numbers as the app
  function popupPage(status) {
    const els = {};
    const mk = (id) => (els[id] = els[id] || Object.assign(fakeEl("div", id), { parentNode: fakeEl("div") }));
    const sent = [];
    const ctx = {
      document: { getElementById: mk }, Math, String, setInterval: () => 1,
      chrome: { runtime: { lastError: undefined, sendMessage: (m, cb) => { sent.push(m); cb(typeof status === "function" ? status(m) : status); } } },
    };
    vm.createContext(ctx);
    vm.runInContext(fs.readFileSync(path.join(EXT, "popup.js"), "utf8"), ctx);
    return { els, sent };
  }

  await test("popup shows the app's two numbers, coloured by the same rule", async () => {
    const w = makeWorld();
    const a = plain(w.ctx.numbers({ studyMs: 299.9 * 60000, offUsedMs: 24.5 * 60000, limitMin: 30, goalMin: 720, uiPort: 47616 }));
    const p = popupPage({ ok: true, answer: a, port: 47616, site: { host: "youtube.com", markHost: "www.youtube.com", offTask: true, canMarkStudy: false } });
    assert.strictEqual(p.els.study.textContent, "4h 59m");
    assert.strictEqual(p.els.goal.textContent, "of 12h", "the goal as the app writes it");
    assert.strictEqual(p.els.leftk.textContent, "Off-task left");
    assert.strictEqual(p.els.left.textContent, "6 min");
    assert.strictEqual(p.els.left.className, "v amber");
    assert.strictEqual(p.els.used.textContent, "24 of 30 min used");
    assert.strictEqual(p.els.offbar.style.width, "80%");
    assert.strictEqual(p.els.state.textContent, "Connected");
    assert.ok(/runs out/.test(p.els.detail.textContent));
    assert.strictEqual(p.els.site.hidden, true, "#11: no marking for a site an off-task rule covers");
    assert.strictEqual(p.els.open.href, "http://127.0.0.1:47616/");
    assert.strictEqual(p.els.focus.hidden, false, "Start 50-min focus is offered");
    assert.strictEqual(p.els.focus.href, "http://127.0.0.1:47616/#focus");
  });

  await test("popup: not running, blocked, and marking the current site", async () => {
    let p = popupPage({ ok: false, answer: null, port: null });
    assert.strictEqual(p.els.state.textContent, "Not running");
    assert.strictEqual(p.els.stats.hidden, true);
    assert.ok(!/can't be reached/.test(p.els.detail.textContent));
    const w = makeWorld();
    const a = plain(w.ctx.numbers({ offUsedMs: 31 * 60000, limitMin: 30, blocking: true, blockReason: "limit" }));
    p = popupPage((m) => (m.type === "status" ? { ok: true, answer: a, site: { host: "games.example", markHost: "games.example", offTask: true, canMarkStudy: true } } : { ok: true, text: "Marked by you." }));
    assert.strictEqual(p.els.left.textContent, "+1 min");
    assert.strictEqual(p.els.leftk.textContent, "Over the limit");
    assert.strictEqual(p.els.left.className, "v red");
    assert.strictEqual(p.els.focus.hidden, true, "no focus offer while blocked");
    assert.ok(/blocked for the rest of today/.test(p.els.detail.textContent));
    assert.strictEqual(p.els.site.hidden, false);
    p.els.markstudy.onclick({ isTrusted: false });
    assert.ok(!p.sent.some((m) => m.type === "mark"));
    p.els.markstudy.onclick({ isTrusted: true });
    assert.deepStrictEqual(plain(p.sent.find((m) => m.type === "mark")), { type: "mark", host: "games.example", study: true });
    assert.strictEqual(p.els.sitenote.textContent, "Marked by you.");
  });

  await test("formats: countdowns m:ss / h:mm:ss, goals '12h', clock times without ':00'", async () => {
    const w = makeWorld();
    const f = (e) => vm.runInContext(e, w.ctx);
    assert.deepStrictEqual([f("fmtClock(0)"), f("fmtClock(204)"), f("fmtClock(2235)"), f("fmtClock(3600)"), f("fmtClock(3725)")], ["0:00", "3:24", "37:15", "1:00:00", "1:02:05"]);
    assert.deepStrictEqual([f("fmtGoal(720)"), f("fmtGoal(450)"), f("fmtGoal(45)"), f("fmtGoal(605)")], ["12h", "7h 30m", "45 min", "10h 05m"]);
    const b = blockPage(blockedYT, () => undefined);
    const c = (t) => vm.runInContext("clocks(" + JSON.stringify(t) + ")", b.ctx);
    assert.deepStrictEqual([c("until 4:00 AM"), c("until 9:27 PM"), c("at 12:00 pm"), c("until 10:05 a.m.")], ["until 4 AM", "until 9:27 PM", "at 12 PM", "until 10:05 AM"]);
  });

  await test("friendly names: the program's `display` names the site in the popup and pill status", async () => {
    const w = makeWorld((w) => { w.answer = (t) => ({ id: t.id, do: "strip", text: "x", display: "YouTube", canMarkStudy: true }); });
    const st = await ask(w, { type: "status" });
    assert.strictEqual(st.site.name, "YouTube");
    const v = makeWorld((w) => { w.answer = (t) => ({ id: t.id, do: "strip", text: "x", display: 42 }); });
    const sv = await ask(v, { type: "status" });
    assert.strictEqual(sv.site.name, "youtube.com", "no usable name: the site");
    const a = plain(w.ctx.numbers({ offUsedMs: 12 * 60000, limitMin: 30 }));
    const p = popupPage({ ok: true, answer: a, site: { host: "youtube.com", name: "YouTube", markHost: "www.youtube.com", offTask: true, canMarkStudy: true } });
    assert.strictEqual(p.els.siteq.textContent, "YouTube counts as off-task. Is it part of your study?");
  });

  await test("popup in a pass: amber countdown, passes left", async () => {
    const w = makeWorld();
    const a = plain(w.ctx.numbers({ offUsedMin: 30, offLeftMin: 0, limitMin: 30, passLeftSec: 204, passesPerDay: 2, passesUsed: 1 }));
    const p = popupPage({ ok: true, answer: a });
    assert.deepStrictEqual([p.els.leftk.textContent, p.els.left.textContent, p.els.left.className, p.els.used.textContent, p.els.offbar.className],
      ["Pass left", "3:24", "v amber", "1 pass left today", "fill amber"]);
    assert.ok(/still adds up/.test(p.els.detail.textContent), p.els.detail.textContent);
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
    assert.strictEqual(m.version, "1.1.0");
    assert.ok(!m.content_security_policy, "default MV3 policy: no remote code");
    for (const f of fs.readdirSync(EXT).filter((f) => f.endsWith(".html"))) {
      const html = fs.readFileSync(path.join(EXT, f), "utf8");
      for (const src of html.match(/<script[^>]*>/g) || []) assert.ok(/src="[a-z]+\.js"/.test(src), f + ": " + src);
      assert.ok(!/<script>[^<]/.test(html), f + " has inline script");
    }
    for (const f of fs.readdirSync(EXT).filter((f) => f.endsWith(".js"))) {
      const js = fs.readFileSync(path.join(EXT, f), "utf8");
      assert.ok(!/\beval\(|new Function\(|importScripts\(|import\(/.test(js), f + " loads code at run time");
    }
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
