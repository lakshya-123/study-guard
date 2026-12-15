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
      w.calls.push({ port, path: u.pathname, method: opt.method || "GET", headers: opt.headers || {}, body: opt.body ? JSON.parse(opt.body) : null });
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
    tagName: String(tag || "div").toUpperCase(), id, textContent: "", href: "", style: { cssText: "", display: "" }, disabled: false,
    type: "", children: [], listeners: {}, isConnected: false, onclick: null,
    append(...c) { for (const x of c) this.children.push(x); },
    appendChild(c) { this.children.push(c); c.isConnected = true; return c; },
    attachShadow() { this.shadow = fakeEl("shadow-root"); return this.shadow; },
    addEventListener(t, f) { (this.listeners[t] = this.listeners[t] || []).push(f); },
    remove() { this.isConnected = false; },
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
  const p = { videos: [], sent: [], listeners: [], timers: [], intervals: [], answer: () => ({ ok: true, text: "Saved." }) };
  const root = fakeEl("html");
  p.document = {
    visibilityState: "visible", pictureInPictureElement: null, documentElement: root, listeners: {},
    querySelectorAll: (sel) => (sel === "video" ? p.videos : []),
    createElement: (t) => fakeEl(t),
    addEventListener(t, f) { (this.listeners[t] = this.listeners[t] || []).push(f); },
  };
  p.root = root;
  const ctx = {
    document: p.document, String, Date,
    setInterval: (f) => { p.intervals.push(f); return 1; }, setTimeout: (f) => { p.timers.push(f); return 1; }, clearTimeout: () => {},
    chrome: { runtime: { lastError: undefined, onMessage: { addListener: (f) => p.listeners.push(f) },
      sendMessage: (m, cb) => { p.sent.push(m); if (cb) cb(p.answer(m)); } } },
  };
  ctx.window = ctx;
  ctx.top = ctx;
  if (setup) setup(p, ctx);
  vm.createContext(ctx);
  vm.runInContext(fs.readFileSync(path.join(EXT, "content.js"), "utf8"), ctx);
  p.ctx = ctx;
  p.strip = (text) => p.listeners.forEach((f) => f({ type: "strip", text }));
  p.bar = () => { const host = root.children[root.children.length - 1]; return host && host.isConnected ? host.shadow.children[0] : null; };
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
    assert.strictEqual(b.els.ends.textContent, "Off-task sites stay blocked until 4:00 AM. Study sites still open.");
    assert.ok(!b.els.pass || b.els.pass.style.display !== "none", "pass line stays for the limit");
    b = blockPage(blockedYT, blockAnswerFor({ ok: true, reason: "night", endsText: "until 5:00 AM", backURL: "" }));
    await sleep(20);
    assert.strictEqual(b.els.reason.textContent, "Night lock is on");
    assert.strictEqual(b.els.ends.textContent, "It lasts until 5:00 AM.");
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

  await test("strip has This is study / Not study; a click marks and shows the answer", async () => {
    const p = contentPage();
    p.answer = (m) => (m.type === "mark" ? { ok: false, text: "This site is covered by an off-task rule." } : undefined);
    p.strip("Off-task: 12 min left today");
    const bar = p.bar();
    assert.ok(bar, "strip shown");
    const [text, study, not, note] = bar.children;
    assert.strictEqual(text.textContent, "STUDY GUARD · Off-task: 12 min left today");
    assert.deepStrictEqual([study.textContent, not.textContent], ["This is study", "Not study"]);
    assert.ok(/pointer-events:auto/.test(study.style.cssText), "buttons take clicks");
    assert.ok(/#c81e14/.test(bar.style.cssText), "darker red for contrast");
    assert.ok(!p.sent.some((m) => m.type === "mark"), "nothing marked on its own");
    study.click(false);
    assert.ok(!p.sent.some((m) => m.type === "mark"), "a page script's click is ignored");
    study.click();
    assert.deepStrictEqual(plain(p.sent.filter((m) => m.type === "mark")), [{ type: "mark", study: true }]);
    assert.strictEqual(note.textContent, "This site is covered by an off-task rule.");
    not.click();
    assert.strictEqual(p.sent.filter((m) => m.type === "mark")[1].study, false);
    // the answer stays readable when the strip is no longer needed, then goes
    p.strip("");
    assert.ok(p.bar(), "answer still on screen");
    assert.strictEqual(study.style.display, "none");
    p.timers.forEach((f) => f());
    assert.strictEqual(p.bar(), null, "strip gone after the answer");
  });

  await test("strip says plainly when the program doesn't answer a click", async () => {
    const p = contentPage();
    p.answer = () => undefined;
    p.strip("Off-task: 2 min left today");
    const [, study, , note] = p.bar().children;
    study.click();
    assert.ok(/isn't answering on this laptop/.test(note.textContent), note.textContent);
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
