"use strict";
// A small Chrome DevTools Protocol client for the end-to-end tests (Node 20, no packages).
// Chrome must run with --remote-debugging-port (CDP_PORT, default 9222). Prints one line of JSON.
//   node cdp.js list                      page tabs: [{id, url, title}]
//   node cdp.js targets                   every target (the extension's service worker included)
//   node cdp.js open <url>                opens a new tab: {id}
//   node cdp.js activate <id>             brings the tab to the front of its window
//   node cdp.js close <id>
//   node cdp.js navigate <id> <url>
//   node cdp.js text <id>                 {url, title, text} of the page
//   node cdp.js click <id> <what>         a real (trusted) mouse click: what = "pill:<button label>" or a CSS selector
//   node cdp.js pill <id>                 the Study Guard pill on the page: {present, level, text, open, study, not, note}
//   node cdp.js eval <id> <expression>    the value of a JavaScript expression in the page (promises awaited)
//   node cdp.js sweval <expression>       the same in the Study Guard extension's service worker
const http = require("http");
const crypto = require("crypto");

const PORT = +(process.env.CDP_PORT || 9222);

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

async function session(id) {
  const list = await httpReq("GET", "/json/list");
  const t = list.find((x) => x.id === id);
  if (!t) throw new Error("no tab " + id);
  if (!t.webSocketDebuggerUrl) throw new Error("tab " + id + " has no debugger address (is DevTools open on it?)");
  const ws = await wsConnect(t.webSocketDebuggerUrl);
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
  const send = (method, params) => new Promise((resolve, reject) => {
    const n = ++seq;
    const timer = setTimeout(() => { wait.delete(n); reject(new Error(method + ": no answer")); }, 10000);
    wait.set(n, { resolve: (r) => { clearTimeout(timer); resolve(r); }, reject: (e) => { clearTimeout(timer); reject(e); } });
    ws.send(JSON.stringify({ id: n, method, params: params || {} }));
  });
  return { send, close: () => ws.close(), target: t };
}

// walk calls f on every node of a DOM.getDocument tree, shadow roots (closed ones too) included.
function walk(n, f, inShadow) {
  if (!n) return;
  f(n, inShadow);
  for (const c of n.children || []) walk(c, f, inShadow);
  for (const s of n.shadowRoots || []) walk(s, f, s);
  if (n.contentDocument) walk(n.contentDocument, f, inShadow);
}

function textOf(n) {
  let s = "";
  walk(n, (x) => { if (x.nodeType === 3) s += x.nodeValue; });
  return s;
}

function attr(n, name) {
  const a = n.attributes || [];
  for (let i = 0; i + 1 < a.length; i += 2) if (a[i] === name) return a[i + 1];
  return null;
}

// findPill: the <study-guard-pill> element (closed shadow root) and what it shows.
async function findPill(cdp) {
  const { root } = await cdp.send("DOM.getDocument", { depth: -1, pierce: true });
  let host = null;
  walk(root, (n) => { if (!host && n.nodeType === 1 && String(n.nodeName).toLowerCase() === "study-guard-pill") host = n; });
  if (!host || !(host.shadowRoots && host.shadowRoots.length)) return { present: false };
  const sr = host.shadowRoots[0];
  let pill = null, chip = null, text = null, acts = null, note = null;
  const buttons = [];
  walk(sr, (x) => {
    if (x.nodeType !== 1) return;
    const cls = attr(x, "class") || "";
    const tag = String(x.nodeName).toUpperCase();
    if (tag === "DIV" && /(^|\s)pill(\s|$)/.test(cls) && !pill) pill = x;
    if (tag === "BUTTON" && /(^|\s)chip(\s|$)/.test(cls)) chip = x;
    else if (tag === "BUTTON") buttons.push(x);
    if (tag === "SPAN" && cls === "t") text = x;
    if (tag === "SPAN" && cls === "acts") acts = x;
    if (tag === "SPAN" && cls === "note") note = x;
  });
  const cls = pill ? (attr(pill, "class") || "") : "";
  const level = /\bred\b/.test(cls) ? "red" : /\bamber\b/.test(cls) ? "amber" : "neutral";
  const btn = (label) => buttons.find((b) => textOf(b).trim().toLowerCase() === label);
  const study = btn("study"), not = btn("not study");
  return {
    present: true, level, cls, text: text ? textOf(text).trim() : "",
    open: chip ? attr(chip, "aria-expanded") === "true" : false,
    label: chip ? attr(chip, "aria-label") || "" : "",
    // full: what the pill says in full whether open or collapsed (its label without the button words)
    full: chip ? (attr(chip, "aria-label") || "").replace(/^Study Guard: /, "").replace(/ (Hide|Show) details$/, "") : "",
    // offered: the button is there (not hidden), whether or not the pill is open right now
    study: !!study && attr(study, "hidden") === null, not: !!not && attr(not, "hidden") === null,
    actsShown: !!acts && attr(acts, "hidden") === null,
    note: note && attr(note, "hidden") === null ? textOf(note).trim() : "",
    nodes: { chip: chip && chip.nodeId, study: study && study.nodeId, not: not && not.nodeId },
  };
}

async function boxOf(cdp, nodeId) {
  try {
    const { model } = await cdp.send("DOM.getBoxModel", { nodeId });
    const q = model.border;
    const x = (q[0] + q[2] + q[4] + q[6]) / 4, y = (q[1] + q[3] + q[5] + q[7]) / 4;
    if (!(model.width > 0 && model.height > 0)) return null;
    return { x, y };
  } catch (e) {
    return null; // hidden: no box
  }
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// pillClick: a trusted click on one of the pill's buttons. The pill moves out of the way the first time the
// pointer reaches it, and shows its buttons only while open, so: hover it until it stays put and is open,
// then click where the button is now.
async function pillClick(cdp, label) {
  const want = label.toLowerCase();
  let last = null;
  for (let i = 0; i < 8; i++) {
    const p = await findPill(cdp);
    if (!p.present) throw new Error("no pill on the page");
    const id = want === "study" ? p.nodes.study : want === "not study" ? p.nodes.not : p.nodes.chip;
    if (!id) throw new Error(`no pill button "${label}"`);
    const b = await boxOf(cdp, id);
    const target = b || (p.nodes.chip && (await boxOf(cdp, p.nodes.chip)));
    if (!target) { await sleep(300); continue; }
    if (b && last && Math.abs(b.x - last.x) < 2 && Math.abs(b.y - last.y) < 2) {
      await cdp.send("Input.dispatchMouseEvent", { type: "mousePressed", x: b.x, y: b.y, button: "left", buttons: 1, clickCount: 1 });
      await cdp.send("Input.dispatchMouseEvent", { type: "mouseReleased", x: b.x, y: b.y, button: "left", buttons: 0, clickCount: 1 });
      return { clicked: true, x: Math.round(b.x), y: Math.round(b.y), tries: i + 1 };
    }
    await cdp.send("Input.dispatchMouseEvent", { type: "mouseMoved", x: target.x, y: target.y });
    last = b;
    await sleep(400);
  }
  throw new Error(`could not click the pill button "${label}"`);
}

// browserEval: evaluate in the extension's service worker through the browser's own connection.
async function swEval(expr) {
  const ver = await httpReq("GET", "/json/version");
  const ws = await wsConnect(ver.webSocketDebuggerUrl);
  let seq = 0;
  const wait = new Map();
  ws.onmessage = (s) => {
    let m;
    try { m = JSON.parse(s); } catch (e) { return; }
    if (m.id && wait.has(m.id)) { const w = wait.get(m.id); wait.delete(m.id); m.error ? w.reject(new Error(m.error.message)) : w.resolve(m.result); }
  };
  const send = (method, params, sessionId) => new Promise((resolve, reject) => {
    const n = ++seq;
    const t = setTimeout(() => { wait.delete(n); reject(new Error(method + ": no answer")); }, 10000);
    wait.set(n, { resolve: (r) => { clearTimeout(t); resolve(r); }, reject: (e) => { clearTimeout(t); reject(e); } });
    const msg = { id: n, method, params: params || {} };
    if (sessionId) msg.sessionId = sessionId;
    ws.send(JSON.stringify(msg));
  });
  try {
    const ext = process.env.EXT_ID || "";
    let sw = null;
    for (let i = 0; i < 20 && !sw; i++) {
      const { targetInfos } = await send("Target.getTargets");
      sw = targetInfos.find((t) => t.type === "service_worker" && t.url.startsWith("chrome-extension://" + ext));
      if (!sw) await sleep(500);
    }
    if (!sw) throw new Error("the extension's service worker is not running");
    const { sessionId } = await send("Target.attachToTarget", { targetId: sw.targetId, flatten: true });
    const r = await send("Runtime.evaluate", { expression: expr, returnByValue: true, awaitPromise: true }, sessionId);
    if (r.exceptionDetails) throw new Error("exception: " + (r.exceptionDetails.exception && r.exceptionDetails.exception.description || r.exceptionDetails.text));
    try { await send("Target.detachFromTarget", { sessionId }); } catch (e) { /* gone */ }
    return r.result ? r.result.value : null;
  } finally {
    ws.close();
  }
}

async function clickNode(cdp, nodeId) {
  try { await cdp.send("DOM.scrollIntoViewIfNeeded", { nodeId }); } catch (e) { /* older Chrome */ }
  const { model } = await cdp.send("DOM.getBoxModel", { nodeId });
  const q = model.border;
  const x = (q[0] + q[2] + q[4] + q[6]) / 4, y = (q[1] + q[3] + q[5] + q[7]) / 4;
  await cdp.send("Input.dispatchMouseEvent", { type: "mouseMoved", x, y });
  await cdp.send("Input.dispatchMouseEvent", { type: "mousePressed", x, y, button: "left", buttons: 1, clickCount: 1 });
  await cdp.send("Input.dispatchMouseEvent", { type: "mouseReleased", x, y, button: "left", buttons: 0, clickCount: 1 });
  return { x: Math.round(x), y: Math.round(y) };
}

// An argument "b64:<base64>" carries text that would not survive the command line (quotes, newlines).
const arg = (x) => (typeof x === "string" && x.startsWith("b64:") ? Buffer.from(x.slice(4), "base64").toString("utf8") : x);

async function main() {
  const [cmd, a, b] = process.argv.slice(2).map(arg);
  let out;
  switch (cmd) {
    case "list": {
      const l = await httpReq("GET", "/json/list");
      out = l.filter((t) => t.type === "page").map((t) => ({ id: t.id, url: t.url, title: t.title }));
      break;
    }
    case "targets":
      out = (await httpReq("GET", "/json/list")).map((t) => ({ id: t.id, type: t.type, url: t.url, title: t.title }));
      break;
    case "open": {
      let t;
      try { t = await httpReq("PUT", "/json/new?" + a); } catch (e) { t = await httpReq("GET", "/json/new?" + a); }
      out = { id: t.id, url: t.url };
      break;
    }
    case "activate":
      await httpReq("GET", "/json/activate/" + a);
      out = { ok: true };
      break;
    case "close":
      await httpReq("GET", "/json/close/" + a);
      out = { ok: true };
      break;
    case "navigate": {
      const c = await session(a);
      try { await c.send("Page.navigate", { url: b }); out = { ok: true }; } finally { c.close(); }
      break;
    }
    case "pill": {
      const c = await session(a);
      try {
        const p = await findPill(c);
        delete p.nodes;
        out = Object.assign(p, { url: c.target.url, title: c.target.title });
      } finally { c.close(); }
      break;
    }
    case "eval": {
      const c = await session(a);
      try {
        const r = await c.send("Runtime.evaluate", { expression: b, returnByValue: true, awaitPromise: true });
        if (r.exceptionDetails) throw new Error("exception: " + (r.exceptionDetails.exception && r.exceptionDetails.exception.description || r.exceptionDetails.text));
        out = { value: r.result ? r.result.value : null, url: c.target.url };
      } finally { c.close(); }
      break;
    }
    case "sweval":
      out = { value: await swEval(a) };
      break;
    case "text": {
      const c = await session(a);
      try {
        const r = await c.send("Runtime.evaluate", { expression: "document.body ? document.body.innerText : ''", returnByValue: true });
        out = { url: c.target.url, title: c.target.title, text: String((r.result && r.result.value) || "") };
      } finally { c.close(); }
      break;
    }
    case "click": {
      const c = await session(a);
      try {
        try { await c.send("Page.bringToFront"); } catch (e) { /* fine */ }
        let nodeId = 0;
        if (b.startsWith("pill:")) {
          out = await pillClick(c, b.slice(5));
          break;
        } else {
          const { root } = await c.send("DOM.getDocument", { depth: 1 });
          const r = await c.send("DOM.querySelector", { nodeId: root.nodeId, selector: b });
          if (!r.nodeId) throw new Error("nothing matches " + b);
          nodeId = r.nodeId;
        }
        out = Object.assign({ clicked: true }, await clickNode(c, nodeId));
      } finally { c.close(); }
      break;
    }
    default:
      throw new Error("unknown command " + cmd);
  }
  process.stdout.write(JSON.stringify(out) + "\n");
}

main().then(() => process.exit(0), (e) => { process.stdout.write(JSON.stringify({ error: String(e && e.message || e) }) + "\n"); process.exit(1); });
