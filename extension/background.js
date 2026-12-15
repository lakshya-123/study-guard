"use strict";
// Study Guard extension: reports Chrome tabs to the Study Guard program on this laptop once a second,
// and carries out its answer (show the off-task strip, or send a blocked tab to the block page).

const PORTS = [47615, 47616, 47617];
const BLOCK_PAGE = chrome.runtime.getURL("block.html");
const MAX_BYTES = 4096; // url and title are cut to 4 KB before posting
const media = new Map(); // tabId -> {playing, visible, pip, at}
let port = null;
let lastOk = 0;
let lastAnswer = null;
let busy = false;

async function ensureOffscreen() {
  try {
    if (await chrome.offscreen.hasDocument()) return;
    await chrome.offscreen.createDocument({ url: "offscreen.html", reasons: ["DOM_PARSER"], justification: "Keeps the once-a-second report running." });
  } catch (e) {
    // another call created it at the same time
  }
}

chrome.runtime.onInstalled.addListener(() => { chrome.alarms.create("keep", { periodInMinutes: 0.5 }); ensureOffscreen(); report(); });
chrome.runtime.onStartup.addListener(() => { chrome.alarms.create("keep", { periodInMinutes: 0.5 }); ensureOffscreen(); report(); });
chrome.alarms.onAlarm.addListener(() => { ensureOffscreen(); report(); });

chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  if (!msg || typeof msg !== "object") return;
  if (msg.type === "tick") { report(); return; }
  if (msg.type === "media" && sender.tab && typeof sender.tab.id === "number") {
    media.set(sender.tab.id, { playing: !!msg.playing, visible: !!msg.visible, pip: !!msg.pip, at: Date.now() });
    return;
  }
  if (msg.type === "status") { reply({ ok: Date.now() - lastOk < 5000, answer: lastAnswer, port }); return true; }
  if (msg.type === "block") { blockInfo(msg.port).then(reply, () => reply({ ok: false, down: true })); return true; }
  if (msg.type === "mark") { mark(msg, sender).then(reply, () => reply({ ok: false, text: NOT_ANSWERING })); return true; }
  if (msg.type === "leave" && fromOwnPage(sender) && sender.tab) { leave(sender.tab, msg.url).then(() => reply({ ok: true }), () => reply({ ok: false })); return true; }
});
chrome.tabs.onRemoved.addListener((id) => media.delete(id));
chrome.tabs.onActivated.addListener(() => report());
chrome.tabs.onUpdated.addListener((id, info) => { if (info.url || info.audible !== undefined || info.status === "complete") report(); });
chrome.windows.onFocusChanged.addListener(() => report());

async function collect() {
  const wins = await chrome.windows.getAll({ populate: true, windowTypes: ["normal", "popup", "app"] });
  let focused = 0;
  const tabs = [];
  const now = Date.now();
  for (const w of wins) {
    if (w.focused) focused = w.id;
    for (const t of w.tabs || []) {
      const m = media.get(t.id);
      const fresh = m && now - m.at < 6000;
      // A video in picture-in-picture floats on screen even when its tab is in the back or its window is minimized.
      const pip = !!(fresh && m.pip);
      const playing = !!(fresh && (m.playing || m.pip));
      if (!(t.active || t.audible || playing)) continue;
      const url = cutBytes(t.pendingUrl || t.url || "", MAX_BYTES);
      tabs.push({
        id: t.id, windowId: w.id, url, title: cutBytes(tabTitle(t.title, url), MAX_BYTES), active: !!t.active,
        audible: !!t.audible, muted: !!(t.mutedInfo && t.mutedInfo.muted), videoPlaying: playing,
        visible: pip || (!!(fresh && m.visible) && t.active && w.state !== "minimized"), pip, incognito: !!t.incognito,
      });
    }
  }
  return { focusedWindow: focused, tabs, version: chrome.runtime.getManifest().version };
}

// cutBytes: at most max bytes of UTF-8, never splitting a character.
function cutBytes(s, max) {
  s = String(s == null ? "" : s);
  if (s.length * 3 <= max) return s;
  let bytes = 0, i = 0;
  while (i < s.length) {
    const c = s.codePointAt(i);
    const n = c < 0x80 ? 1 : c < 0x800 ? 2 : c < 0x10000 ? 3 : 4;
    if (bytes + n > max) break;
    bytes += n;
    i += c > 0xffff ? 2 : 1;
  }
  return s.slice(0, i);
}

// tabTitle: never send an empty title, because an empty title would match any window title.
// Chrome shows a page with no title by its address without the scheme, so send that instead.
function tabTitle(title, url) {
  const t = String(title || "").trim();
  if (t) return title;
  const shown = String(url || "").replace(/^[a-z][a-z0-9+.-]*:\/\/(\/)?/i, "").replace(/\/$/, "");
  return shown || "(untitled)";
}

async function post(p, body) {
  const ctl = new AbortController();
  const timer = setTimeout(() => ctl.abort(), 1500);
  try {
    const r = await fetch(`http://127.0.0.1:${p}/ext/report`, { method: "POST", headers: { "Content-Type": "application/json" }, body, signal: ctl.signal });
    if (!r.ok) return null;
    return await r.json();
  } catch (e) {
    return null;
  } finally {
    clearTimeout(timer);
  }
}

async function report() {
  if (busy) return;
  busy = true;
  try {
    const rep = await collect();
    const body = JSON.stringify(rep);
    let ans = null;
    for (const p of port ? [port, ...PORTS.filter((x) => x !== port)] : PORTS) {
      ans = await post(p, body);
      if (ans) { port = p; break; }
    }
    if (!ans) { port = null; return; }
    lastOk = Date.now();
    lastAnswer = { blocking: ans.blocking, blockReason: ans.blockReason, offUsedMs: ans.offUsedMs, limitMin: ans.limitMin, studyMs: ans.studyMs, watchOnly: ans.watchOnly, uiPort: ans.uiPort };
    await apply(rep, ans);
  } catch (e) {
    // a tab closed mid-report; the next second tries again
  } finally {
    busy = false;
  }
}

async function apply(rep, ans) {
  const byId = new Map(rep.tabs.map((t) => [t.id, t]));
  for (const d of ans.tabs || []) {
    const t = byId.get(d.id);
    if (!t) continue;
    if (d.do === "block") {
      if (t.url.startsWith(BLOCK_PAGE)) continue;
      const u = BLOCK_PAGE + "?r=" + encodeURIComponent(d.text || "") + "&u=" + encodeURIComponent(t.url.slice(0, 2000)) + "&p=" + (ans.uiPort || "");
      try { await chrome.tabs.update(d.id, { url: u, muted: false }); } catch (e) { /* tab gone */ }
    } else if (d.do === "strip") {
      sendStrip(d.id, d.text || "");
    } else {
      sendStrip(d.id, "");
    }
  }
}

const NOT_ANSWERING = "Study Guard isn't answering on this laptop right now. Nothing was changed.";

function fromOwnPage(sender) {
  return !!(sender && typeof sender.url === "string" && sender.url.startsWith(chrome.runtime.getURL("")));
}

function portsToTry(hint) {
  const out = [];
  for (const p of [port, +hint, ...PORTS]) if (PORTS.includes(p) && !out.includes(p)) out.push(p);
  return out;
}

// call: one request to the program. Returns {data} when it answered with JSON (even a refusal), or null.
async function call(p, path, init) {
  const ctl = new AbortController();
  const timer = setTimeout(() => ctl.abort(), 2000);
  try {
    const r = await fetch(`http://127.0.0.1:${p}${path}`, Object.assign({ signal: ctl.signal }, init || {}));
    const type = (r.headers && r.headers.get && r.headers.get("Content-Type")) || "";
    if (!/json/i.test(type) && !r.ok) return null;
    const data = await r.json();
    if (!data || typeof data !== "object") return null;
    if (!r.ok && typeof data.error !== "string") return null;
    return { ok: r.ok, data };
  } catch (e) {
    return null;
  } finally {
    clearTimeout(timer);
  }
}

const pick = (o, ...keys) => { for (const k of keys) if (typeof o[k] === "string") return o[k]; return ""; };

// blockInfo: why the page is blocked and until when, from GET /api/block.
async function blockInfo(hint) {
  for (const p of portsToTry(hint)) {
    const a = await call(p, "/api/block", { method: "GET" });
    if (!a) continue;
    if (!a.ok) return { ok: false, text: String(a.data.error).slice(0, 300), port: p };
    const d = a.data;
    return {
      ok: true, port: p,
      reason: pick(d, "reason", "Reason").slice(0, 40),
      endsText: pick(d, "endsText", "EndsText").slice(0, 200),
      backURL: cutBytes(pick(d, "backURL", "backUrl", "BackURL"), MAX_BYTES),
    };
  }
  return { ok: false, down: true };
}

function hostOf(u) {
  try {
    const x = new URL(u);
    if (x.protocol !== "http:" && x.protocol !== "https:") return "";
    return x.hostname.toLowerCase();
  } catch (e) {
    return "";
  }
}

// mark: the person pressed "This is study" or "Not study". Only ever called from a click.
// A web page's own strip may only mark its own site; the block page names the blocked site.
async function mark(msg, sender) {
  let host = "";
  if (fromOwnPage(sender)) {
    host = String(msg.host || "").toLowerCase();
  } else {
    host = hostOf(sender.url || (sender.tab && sender.tab.url) || "");
  }
  if (!/^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$/.test(host) || host.length > 253) {
    return { ok: false, text: "Only web sites can be marked here." };
  }
  const study = msg.study === true;
  const body = JSON.stringify({ host, study });
  for (const p of portsToTry(msg.port)) {
    const a = await call(p, "/api/mark", { method: "POST", headers: { "Content-Type": "application/json", "X-SG": "1" }, body });
    if (!a) continue;
    if (!a.ok) return { ok: false, text: String(a.data.error).slice(0, 300) };
    const said = pick(a.data, "message", "text");
    setTimeout(report, 0);
    return { ok: true, text: (said || (study ? "Saved: you marked " + host + " as study." : "Saved: you marked " + host + " as not study.")).slice(0, 300) };
  }
  return { ok: false, text: NOT_ANSWERING };
}

// leave: "Back to study" from the block page. Opens the last study page in this tab, or if there is none,
// opens a new tab and closes this one, so it never returns to the blocked page.
async function leave(tab, url) {
  const u = String(url || "");
  if (/^(https?|file):\/\//i.test(u)) {
    try {
      await chrome.tabs.update(tab.id, { url: u });
      return;
    } catch (e) {
      // Chrome may refuse a file address without file access: fall back to a new tab
    }
  }
  await chrome.tabs.create({ windowId: tab.windowId, active: true });
  await chrome.tabs.remove(tab.id);
}

function sendStrip(tabId, text) {
  chrome.tabs.sendMessage(tabId, { type: "strip", text }).catch(() => {});
}

ensureOffscreen();
chrome.alarms.create("keep", { periodInMinutes: 0.5 });
report();
