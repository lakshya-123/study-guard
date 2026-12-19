"use strict";
// A small Chrome DevTools Protocol client for the screenshot run (Node, no packages). Chrome for Testing runs
// with --remote-debugging-port=$CDP_PORT (default 9333). Each command prints one line of JSON; a failure
// prints {"error": …} and exits 1, so capture.ps1 records it instead of saving a wrong picture.
//   wait <url part> <sec>              a page tab whose address has <url part>, loaded (readyState complete,
//                                      a title): {id, url, title}
//   open <url> | navigate <id> <url> | reload <id> | front <id> | close <id>
//   pill <id>                          the Study Guard pill: {present, level, open, text, full, rect}
//   waitpill <id> <sec> <level|any>    waits for the pill (in that colour)
//   hover <id> | away <id>             the mouse over the pill (it opens) / away from it (it closes after 3 s)
//   waitopen <id> <sec> <true|false>   waits for the pill to be open / collapsed
//   drag <id> <dx> <dy>                drags the pill with the mouse
//   pillshot <id> <file> [pad] [scale] a picture of the page around the pill
//   elshot <id> <css> <file> [pad] [scale]  a picture of the page around an element
//   view <id> <file>                   a picture of what the tab shows
//   fullshot <id> <file> <width> [maxH] the whole page, however long: the window is made as tall as the page
//                                      (DevTools device metrics), then one picture (not headless --screenshot,
//                                      which stops at the window's height)
//   eval <id> <b64:expr> | sweval <b64:expr>   JavaScript in the page / in the extension's service worker
const fs = require("fs");
const http = require("http");
const crypto = require("crypto");

const PORT = +(process.env.CDP_PORT || 9333);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function httpReq(method, path) {
  return new Promise((resolve, reject) => {
    const req = http.request({ host: "127.0.0.1", port: PORT, path, method, timeout: 8000 }, (res) => {
      let b = "";
      res.setEncoding("utf8");
      res.on("data", (d) => (b += d));
      res.on("end", () => {
        if (res.statusCode >= 400) return reject(new Error(`${method} ${path}: HTTP ${res.statusCode} ${b.slice(0, 200)}`));
        try { resolve(b ? JSON.parse(b) : null); } catch (e) { resolve(b); }
      });
    });
    req.on("timeout", () => req.destroy(new Error(`${method} ${path}: timed out`)));
    req.on("error", reject);
    req.end();
  });
}

// ---- a minimal WebSocket client (RFC 6455, text frames) ----
class WS {
  constructor(sock, head) {
    this.sock = sock;
    this.buf = head && head.length ? Buffer.from(head) : Buffer.alloc(0);
    this.frag = null;
    this.onmessage = () => {};
    sock.on("data", (d) => { this.buf = Buffer.concat([this.buf, d]); this.parse(); });
    sock.on("error", () => {});
    if (this.buf.length) setImmediate(() => this.parse());
  }
  parse() {
    for (;;) {
      if (this.buf.length < 2) return;
      const b0 = this.buf[0], b1 = this.buf[1];
      let len = b1 & 127, off = 2;
      if (len === 126) { if (this.buf.length < 4) return; len = this.buf.readUInt16BE(2); off = 4; }
      else if (len === 127) { if (this.buf.length < 10) return; len = Number(this.buf.readBigUInt64BE(2)); off = 10; }
      let mask = null;
      if (b1 & 128) { if (this.buf.length < off + 4) return; mask = this.buf.slice(off, off + 4); off += 4; }
      if (this.buf.length < off + len) return;
      let payload = this.buf.slice(off, off + len);
      if (mask) payload = Buffer.from(payload.map((x, i) => x ^ mask[i & 3]));
      this.buf = this.buf.slice(off + len);
      const op = b0 & 15, fin = (b0 & 128) !== 0;
      if (op === 1 || op === 0) {
        this.frag = this.frag ? Buffer.concat([this.frag, payload]) : payload;
        if (fin) { const s = this.frag.toString("utf8"); this.frag = null; this.onmessage(s); }
      } else if (op === 8) {
        this.sock.end();
      } else if (op === 9) {
        this.frame(10, payload);
      }
    }
  }
  frame(op, p) {
    const mask = crypto.randomBytes(4);
    let hdr;
    if (p.length < 126) hdr = Buffer.from([0x80 | op, 0x80 | p.length]);
    else if (p.length < 65536) { hdr = Buffer.alloc(4); hdr[0] = 0x80 | op; hdr[1] = 0x80 | 126; hdr.writeUInt16BE(p.length, 2); }
    else { hdr = Buffer.alloc(10); hdr[0] = 0x80 | op; hdr[1] = 0x80 | 127; hdr.writeBigUInt64BE(BigInt(p.length), 2); }
    const m = Buffer.alloc(p.length);
    for (let i = 0; i < p.length; i++) m[i] = p[i] ^ mask[i & 3];
    this.sock.write(Buffer.concat([hdr, mask, m]));
  }
  send(s) { this.frame(1, Buffer.from(s, "utf8")); }
  close() { try { this.frame(8, Buffer.alloc(0)); this.sock.end(); } catch (e) { /* gone */ } }
}

function wsConnect(url) {
  return new Promise((resolve, reject) => {
    const u = new URL(url);
    const key = crypto.randomBytes(16).toString("base64");
    const req = http.request({ host: u.hostname, port: u.port, path: u.pathname + u.search,
      headers: { Connection: "Upgrade", Upgrade: "websocket", "Sec-WebSocket-Key": key, "Sec-WebSocket-Version": "13" } });
    req.on("upgrade", (res, sock, head) => resolve(new WS(sock, head)));
    req.on("response", (res) => reject(new Error("no WebSocket upgrade: HTTP " + res.statusCode)));
    req.on("error", reject);
    req.end();
  });
}

function rpc(ws) {
  let seq = 0;
  const wait = new Map();
  ws.onmessage = (s) => {
    let m;
    try { m = JSON.parse(s); } catch (e) { return; }
    if (m.id && wait.has(m.id)) {
      const w = wait.get(m.id);
      wait.delete(m.id);
      if (m.error) w.reject(new Error(m.error.message || JSON.stringify(m.error)));
      else w.resolve(m.result);
    }
  };
  return (method, params, sessionId) => new Promise((resolve, reject) => {
    const n = ++seq;
    const timer = setTimeout(() => { wait.delete(n); reject(new Error(method + ": no answer")); }, 15000);
    wait.set(n, { resolve: (r) => { clearTimeout(timer); resolve(r); }, reject: (e) => { clearTimeout(timer); reject(e); } });
    const msg = { id: n, method, params: params || {} };
    if (sessionId) msg.sessionId = sessionId;
    ws.send(JSON.stringify(msg));
  });
}

async function pages() {
  const l = await httpReq("GET", "/json/list");
  return l.filter((t) => t.type === "page" || (t.type === "other" && /popup\.html/.test(t.url)));
}

async function session(id) {
  const t = (await httpReq("GET", "/json/list")).find((x) => x.id === id);
  if (!t) throw new Error("no tab " + id);
  if (!t.webSocketDebuggerUrl) throw new Error("tab " + id + " has no debugger address");
  const ws = await wsConnect(t.webSocketDebuggerUrl);
  return { send: rpc(ws), close: () => ws.close(), target: t };
}

async function evalIn(c, expr) {
  const r = await c.send("Runtime.evaluate", { expression: expr, returnByValue: true, awaitPromise: true });
  if (r.exceptionDetails) throw new Error("exception: " + ((r.exceptionDetails.exception && r.exceptionDetails.exception.description) || r.exceptionDetails.text));
  return r.result ? r.result.value : null;
}

function walk(n, f) {
  if (!n) return;
  f(n);
  for (const c of n.children || []) walk(c, f);
  for (const s of n.shadowRoots || []) walk(s, f);
}
const attr = (n, name) => { const a = n.attributes || []; for (let i = 0; i + 1 < a.length; i += 2) if (a[i] === name) return a[i + 1]; return null; };
function textOf(n) { let s = ""; walk(n, (x) => { if (x.nodeType === 3) s += x.nodeValue; }); return s; }

async function boxOf(c, nodeId) {
  try {
    const { model } = await c.send("DOM.getBoxModel", { nodeId });
    const q = model.border;
    const xs = [q[0], q[2], q[4], q[6]], ys = [q[1], q[3], q[5], q[7]];
    const x = Math.min(...xs), y = Math.min(...ys);
    return { x, y, w: Math.max(...xs) - x, h: Math.max(...ys) - y };
  } catch (e) {
    return null;
  }
}

// findPill: the <study-guard-pill> element (closed shadow root) and what it shows, with its box.
async function findPill(c) {
  const { root } = await c.send("DOM.getDocument", { depth: -1, pierce: true });
  let host = null;
  walk(root, (n) => { if (!host && n.nodeType === 1 && String(n.nodeName).toLowerCase() === "study-guard-pill") host = n; });
  if (!host || !(host.shadowRoots && host.shadowRoots.length)) return { present: false };
  let pill = null, chip = null, text = null;
  walk(host.shadowRoots[0], (x) => {
    if (x.nodeType !== 1) return;
    const cls = attr(x, "class") || "", tag = String(x.nodeName).toUpperCase();
    if (tag === "DIV" && /(^|\s)pill(\s|$)/.test(cls) && !pill) pill = x;
    if (tag === "BUTTON" && /(^|\s)chip(\s|$)/.test(cls)) chip = x;
    if (tag === "SPAN" && cls === "t") text = x;
  });
  if (!pill) return { present: false };
  const cls = attr(pill, "class") || "";
  return {
    present: true, level: /\bred\b/.test(cls) ? "red" : /\bamber\b/.test(cls) ? "amber" : "neutral", cls,
    open: chip ? attr(chip, "aria-expanded") === "true" : false, text: text ? textOf(text).trim() : "",
    full: chip ? (attr(chip, "aria-label") || "").replace(/^Study Guard: /, "").replace(/ (Hide|Show) details$/, "") : "",
    rect: await boxOf(c, pill.nodeId), chipRect: chip ? await boxOf(c, chip.nodeId) : null,
  };
}

async function loaded(c) {
  return evalIn(c, "JSON.stringify({ready: document.readyState, title: document.title, url: location.href, h: document.body ? document.body.scrollHeight : 0, text: document.body ? document.body.innerText.slice(0, 160).replace(/\\s+/g, ' ') : ''})").then(JSON.parse);
}

async function shot(c, file, clip, beyond) {
  try { await c.send("Page.bringToFront"); } catch (e) { /* fine */ }
  const p = { format: "png", fromSurface: true };
  if (clip) p.clip = clip;
  if (beyond) p.captureBeyondViewport = true;
  const r = await c.send("Page.captureScreenshot", p);
  fs.writeFileSync(file, Buffer.from(r.data, "base64"));
  return { file, bytes: fs.statSync(file).size, clip: clip || null };
}

async function viewport(c) {
  return evalIn(c, "JSON.stringify({w: innerWidth, h: innerHeight})").then(JSON.parse);
}
function around(r, pad, vp, scale) {
  const x = Math.max(0, Math.floor(r.x - pad)), y = Math.max(0, Math.floor(r.y - pad));
  const w = Math.min(vp.w - x, Math.ceil(r.w + 2 * pad)), h = Math.min(vp.h - y, Math.ceil(r.h + 2 * pad));
  return { x, y, width: w, height: h, scale };
}

async function mouse(c, type, x, y, buttons) {
  const p = { type, x, y };
  if (type !== "mouseMoved") Object.assign(p, { button: "left", buttons: buttons || 0, clickCount: 1 });
  else if (buttons) Object.assign(p, { button: "left", buttons });
  await c.send("Input.dispatchMouseEvent", p);
}

async function swEval(expr) {
  const ver = await httpReq("GET", "/json/version");
  const ws = await wsConnect(ver.webSocketDebuggerUrl);
  const send = rpc(ws);
  try {
    let sw = null;
    for (let i = 0; i < 20 && !sw; i++) {
      const { targetInfos } = await send("Target.getTargets");
      sw = targetInfos.find((t) => t.type === "service_worker" && t.url.startsWith("chrome-extension://" + (process.env.EXT_ID || "")));
      if (!sw) await sleep(500);
    }
    if (!sw) throw new Error("the extension's service worker is not running");
    const { sessionId } = await send("Target.attachToTarget", { targetId: sw.targetId, flatten: true });
    const r = await send("Runtime.evaluate", { expression: expr, returnByValue: true, awaitPromise: true }, sessionId);
    if (r.exceptionDetails) throw new Error("exception: " + ((r.exceptionDetails.exception && r.exceptionDetails.exception.description) || r.exceptionDetails.text));
    return r.result ? r.result.value : null;
  } finally {
    ws.close();
  }
}

const arg = (x) => (typeof x === "string" && x.startsWith("b64:") ? Buffer.from(x.slice(4), "base64").toString("utf8") : x);

async function withTab(id, f) {
  const c = await session(id);
  try { return await f(c); } finally { c.close(); }
}

async function main() {
  const [cmd, a, b, d, e, f] = process.argv.slice(2).map(arg);
  switch (cmd) {
    case "targets": return (await httpReq("GET", "/json/list")).map((t) => ({ id: t.id, type: t.type, url: t.url, title: t.title }));
    case "wait": {
      const until = Date.now() + (+b || 20) * 1000;
      let last = "no tab";
      while (Date.now() < until) {
        let list = [];
        try { list = await pages(); } catch (err) { last = String(err.message || err); }
        for (const t of list) {
          if (!t.url.includes(a)) continue;
          try {
            const s = await withTab(t.id, loaded);
            if (s.ready === "complete" && s.title && s.h > 0) return { id: t.id, url: s.url, title: s.title };
            last = `'${s.title}' ${s.ready} at ${s.url}: ${s.text || ''}`;
          } catch (err) { last = String(err.message || err); }
        }
        await sleep(400);
      }
      throw new Error(`no loaded page with '${a}' after ${b} s (last: ${last})`);
    }
    case "open": {
      let t;
      try { t = await httpReq("PUT", "/json/new?" + a); } catch (err) { t = await httpReq("GET", "/json/new?" + a); }
      return { id: t.id, url: t.url };
    }
    case "close": await httpReq("GET", "/json/close/" + a); return { ok: true };
    case "front": await httpReq("GET", "/json/activate/" + a); return withTab(a, async (c) => { try { await c.send("Page.bringToFront"); } catch (err) { /* fine */ } return { ok: true }; });
    case "navigate": return withTab(a, async (c) => { await c.send("Page.navigate", { url: b }); return { ok: true }; });
    case "reload": return withTab(a, async (c) => { await c.send("Page.reload", { ignoreCache: true }); return { ok: true }; });
    case "pill": return withTab(a, findPill);
    case "waitpill": return withTab(a, async (c) => {
      const until = Date.now() + (+b || 15) * 1000;
      let p = null;
      while (Date.now() < until) {
        p = await findPill(c);
        if (p.present && p.rect && (d === "any" || !d || p.level === d)) return p;
        await sleep(400);
      }
      throw new Error(`no ${d || ""} pill after ${b} s (saw ${JSON.stringify(p && { present: p.present, level: p.level, text: p.text })})`);
    });
    case "waitopen": return withTab(a, async (c) => {
      const want = d === "true";
      const until = Date.now() + (+b || 10) * 1000;
      let p = null;
      while (Date.now() < until) {
        p = await findPill(c);
        if (p.present && p.open === want) { await sleep(300); return findPill(c); }
        await sleep(300);
      }
      throw new Error(`pill not ${want ? "open" : "collapsed"} after ${b} s`);
    });
    case "hover": return withTab(a, async (c) => {
      const p = await findPill(c);
      if (!p.present || !p.chipRect) throw new Error("no pill to hover");
      await mouse(c, "mouseMoved", p.chipRect.x + p.chipRect.w / 2, p.chipRect.y + p.chipRect.h / 2);
      for (let i = 0; i < 15; i++) { await sleep(200); const q = await findPill(c); if (q.open) { await sleep(250); return findPill(c); } }
      throw new Error("the pill didn't open on hover");
    });
    case "away": return withTab(a, async (c) => { await mouse(c, "mouseMoved", 30, 200); return { ok: true }; });
    case "drag": return withTab(a, async (c) => {
      const p = await findPill(c);
      if (!p.present || !p.chipRect) throw new Error("no pill to drag");
      const x = p.chipRect.x + p.chipRect.w / 2, y = p.chipRect.y + p.chipRect.h / 2;
      await mouse(c, "mouseMoved", x, y);
      await mouse(c, "mousePressed", x, y, 1);
      for (let i = 1; i <= 10; i++) { await mouse(c, "mouseMoved", x + (+b * i) / 10, y + (+d * i) / 10, 1); await sleep(30); }
      await mouse(c, "mouseReleased", x + +b, y + +d, 0);
      await sleep(300);
      return findPill(c);
    });
    case "pillshot": return withTab(a, async (c) => {
      const p = await findPill(c);
      if (!p.present || !p.rect) throw new Error("no pill on the page");
      return Object.assign(await shot(c, b, around(p.rect, +d || 24, await viewport(c), +e || 2)), { pill: { level: p.level, open: p.open, text: p.text } });
    });
    case "elshot": return withTab(a, async (c) => {
      const { root } = await c.send("DOM.getDocument", { depth: 1 });
      const r = await c.send("DOM.querySelector", { nodeId: root.nodeId, selector: b });
      if (!r.nodeId) throw new Error("nothing matches " + b);
      const box = await boxOf(c, r.nodeId);
      if (!box || !(box.w > 0)) throw new Error(b + " has no box");
      return shot(c, d, around(box, +e || 0, await viewport(c), +f || 2));
    });
    case "view": return withTab(a, (c) => shot(c, b, null));
    case "fullshot": return withTab(a, async (c) => {
      const w = Math.max(320, +d || 1366), maxH = Math.max(600, +e || 16000);
      const tall = () => evalIn(c, "Math.max(document.documentElement.scrollHeight, document.body ? document.body.scrollHeight : 0)");
      let h = 900;
      // Grow the window to the page until the page stops growing (a page can lay out longer once taller).
      for (let i = 0; i < 4; i++) {
        await c.send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
        await sleep(i ? 600 : 1000);
        const nh = Math.min(maxH, Math.ceil(await tall()));
        if (nh <= h) break;
        h = nh;
      }
      try {
        return Object.assign(await shot(c, b, { x: 0, y: 0, width: w, height: h, scale: 1 }, true), { height: h });
      } finally {
        try { await c.send("Emulation.clearDeviceMetricsOverride"); } catch (err) { /* fine */ }
      }
    });
    case "eval": return withTab(a, async (c) => ({ value: await evalIn(c, b) }));
    case "sweval": return { value: await swEval(a) };
    default: throw new Error("unknown command " + cmd);
  }
}

main().then((out) => { process.stdout.write(JSON.stringify(out) + "\n"); process.exit(0); },
  (err) => { process.stdout.write(JSON.stringify({ error: String((err && err.message) || err) }) + "\n"); process.exit(1); });
