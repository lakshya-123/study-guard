"use strict";
// Study Guard extension: reports Chrome tabs to the Study Guard program on this laptop once a second,
// and carries out its answer (show the off-task strip, or send a blocked tab to the block page).

const PORTS = [47615, 47616, 47617];
const BLOCK_PAGE = chrome.runtime.getURL("block.html");
const media = new Map(); // tabId -> {playing, visible, at}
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
    media.set(sender.tab.id, { playing: !!msg.playing, visible: !!msg.visible, at: Date.now() });
    return;
  }
  if (msg.type === "status") { reply({ ok: Date.now() - lastOk < 5000, answer: lastAnswer, port }); return true; }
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
      const playing = !!(fresh && m.playing);
      if (!(t.active || t.audible || playing)) continue;
      tabs.push({
        id: t.id, windowId: w.id, url: t.pendingUrl || t.url || "", title: t.title || "", active: !!t.active,
        audible: !!t.audible, muted: !!(t.mutedInfo && t.mutedInfo.muted), videoPlaying: playing,
        visible: !!(fresh && m.visible) && t.active && w.state !== "minimized", incognito: !!t.incognito,
      });
    }
  }
  return { focusedWindow: focused, tabs, version: chrome.runtime.getManifest().version };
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

function sendStrip(tabId, text) {
  chrome.tabs.sendMessage(tabId, { type: "strip", text }).catch(() => {});
}

ensureOffscreen();
chrome.alarms.create("keep", { periodInMinutes: 0.5 });
report();
