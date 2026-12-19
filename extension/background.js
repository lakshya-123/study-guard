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
let inflight = null; // the report running now, if any
const pills = new Map(); // tabId -> {msg, at}: the last pill sent, for a page whose script starts late
const titles = new Map(); // address without #… -> page title, for study pages seen lately ("Back to <title>")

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
  if (msg.type === "status") { status().then(reply, () => reply({ ok: false, answer: null, port: null })); return true; }
  // A page's script just started (first load, or the page replaced its document): send its pill at once.
  if (msg.type === "hello" && sender.tab && typeof sender.tab.id === "number") {
    const p = pills.get(sender.tab.id);
    reply(p && Date.now() - p.at < 5000 ? p.msg : null);
    if (!p) report();
    return;
  }
  if (msg.type === "block") { blockInfo(msg.port, msg.site).then(reply, () => reply({ ok: false, down: true })); return true; }
  if (msg.type === "mark") { mark(msg, sender).then(reply, () => reply({ ok: false, text: NOT_ANSWERING })); return true; }
  if (msg.type === "leave" && fromOwnPage(sender) && sender.tab) { leave(sender.tab, msg.url).then(() => reply({ ok: true }), () => reply({ ok: false })); return true; }
});
chrome.tabs.onRemoved.addListener((id) => { media.delete(id); pills.delete(id); });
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

// report: posts the tabs to the program and carries out its answer. A call while one runs joins it.
function report() {
  if (!inflight) inflight = doReport().finally(() => { inflight = null; });
  return inflight;
}

async function doReport() {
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
    lastAnswer = numbers(ans);
    await apply(rep, ans);
  } catch (e) {
    // a tab closed mid-report; the next second tries again
  }
}

// status: what the popup shows. After a service worker restart nothing is known yet, so ask first.
async function status() {
  if (Date.now() - lastOk >= 2500) await report();
  const ok = Date.now() - lastOk < 5000 && !!lastAnswer;
  let site = null;
  try {
    const [t] = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
    const p = t && pills.get(t.id);
    const host = t ? hostOf(t.url || "") : "";
    if (host) {
      const pill = p && p.msg.pill;
      site = { host: host.replace(/^www\./, ""), name: pill && pill.name ? pill.name : host.replace(/^www\./, ""), markHost: host, offTask: !!pill, canMarkStudy: !!(pill && pill.canStudy) };
    }
  } catch (e) { /* no tab */ }
  return { ok, answer: ok ? lastAnswer : null, port, site };
}

// ---------- numbers: one rule everywhere ----------
// Durations are floored to whole minutes (never overstate study). Left = limit - shown used, never below 0.
const num = (v) => (typeof v === "number" && isFinite(v) ? v : null);
const floorMin = (ms) => Math.max(0, Math.floor((num(ms) || 0) / 60000));

// fmtDur: "0 min", "45 min", "4h 59m".
function fmtDur(min) {
  const m = Math.max(0, Math.floor(num(min) || 0));
  return m < 60 ? m + " min" : Math.floor(m / 60) + "h " + String(m % 60).padStart(2, "0") + "m";
}
// clockText: an hour of the day as the app writes it: "4 AM", "12 PM", with a no-break space (U+00A0) so
// the time never wraps away from its AM/PM.
function clockText(h) {
  h = ((Math.floor(h) % 24) + 24) % 24;
  return (h % 12 || 12) + (h < 12 ? "\u00a0AM" : "\u00a0PM");
}
// joinClock: the program's own words with each clock time joined to its AM/PM by U+00A0 ("(4 AM)").
const joinClock = (t) => String(t || "").replace(/\b(\d{1,2}(?::\d{2})?)[ \t]+([AP]M)\b/g, "$1\u00a0$2");
// dayStart: the hour the day starts (and the limit's block ends). The program's own number when it sends
// one; else the hour an earlier block page named ("until 4 AM"); else the program's default, 4 AM.
let seenDayStart = null;
function dayStartHour(a) {
  const h = num(a && a.dayStartHour);
  if (h !== null && h >= 0 && h <= 12) return Math.floor(h);
  return seenDayStart !== null ? seenDayStart : 4;
}
// fmtGoal: a goal as the app writes it: "12h", "7h 30m", "45 min".
function fmtGoal(min) {
  const m = Math.max(0, Math.floor(num(min) || 0));
  if (m < 60) return m + " min";
  return Math.floor(m / 60) + "h" + (m % 60 ? " " + String(m % 60).padStart(2, "0") + "m" : "");
}
// fmtClock: a countdown as every screen shows it: "4:05", "12:30", "1:02:03".
const fmtClock = (sec) => {
  const s = Math.max(0, Math.floor(num(sec) || 0));
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(s % 60).padStart(2, "0");
  return h ? h + ":" + String(m).padStart(2, "0") + ":" + x : m + ":" + x;
};
// friendly: the name the program gives a site or program ("YouTube", "VLC media player") when it sends
// one, else the site without "www.".
function friendly(display, host) {
  const d = typeof display === "string" ? display.replace(/\s+/g, " ").trim().slice(0, 60) : "";
  return d || String(host || "").replace(/^www\./, "");
}

// numbers: the program's answer as the numbers every screen shows. Uses the program's own minutes when it
// sends them (offLeftMin, studyMin, ...); an older program sends milliseconds, floored the same way here.
function numbers(a) {
  a = a || {};
  const studyMin = num(a.studyMin) !== null ? Math.max(0, Math.floor(a.studyMin)) : floorMin(a.studyMs);
  const offUsedMin = num(a.offUsedMin) !== null ? Math.max(0, Math.floor(a.offUsedMin)) : floorMin(a.offUsedMs);
  const limitMin = Math.max(0, Math.floor(num(a.limitMin) || 0));
  const offLeftMin = num(a.offLeftMin) !== null ? Math.max(0, Math.floor(a.offLeftMin)) : Math.max(0, limitMin - offUsedMin);
  const passLeftSec = Math.max(0, Math.floor(num(a.passLeftSec) || 0));
  const focusLeftSec = Math.max(0, Math.floor(num(a.focusLeftSec) || 0));
  const goalMin = Math.max(0, Math.floor(num(a.goalMin) || 0));
  const passesPerDay = num(a.passesPerDay), passesUsed = num(a.passesUsed);
  const passesLeft = num(a.passesLeft) !== null ? Math.max(0, a.passesLeft) : passesPerDay !== null && passesUsed !== null ? Math.max(0, passesPerDay - passesUsed) : null;
  const passMin = num(a.passMin);
  const watchOnly = !!a.watchOnly, blocking = !!a.blocking;
  // remind: off-task time never blocks (Settings: "Only remind me"). The program says so in `mode`; an older
  // one doesn't, but the limit used up with nothing blocked and no pass running can only be remind mode.
  const mode = a.mode === "remind" || a.mode === "block" ? a.mode : "";
  const remind = !watchOnly && (mode === "remind" || (!mode && !blocking && passLeftSec <= 0 && limitMin > 0 && offLeftMin <= 0));
  // Colours (one rule on every screen): red only when blocked or about to be; amber at 10 min or less, in a
  // pass, and over the limit when nothing is blocked (practice day, remind mode).
  const level = watchOnly ? (offLeftMin > 0 ? "neutral" : "amber") : passLeftSec > 0 ? "amber" : offLeftMin <= 0 ? (remind ? "amber" : "red") : offLeftMin <= 10 ? "amber" : "neutral";
  const over = Math.max(0, offUsedMin - limitMin);
  return {
    studyMin, studyText: fmtDur(studyMin), goalMin, goalText: goalMin ? fmtGoal(goalMin) : "",
    offUsedMin, limitMin, offLeftMin, leftText: fmtDur(offLeftMin) + " left",
    usedText: offUsedMin + " of " + limitMin + " min used", level,
    overMin: over, overText: fmtDur(over) + " over",
    passLeftSec, focusLeftSec, passesLeft, passMin, watchOnly, blocking, mode, remind, untilText: clockText(dayStartHour(a)), blockReason: typeof a.blockReason === "string" ? a.blockReason : "",
    noStudyMark: Array.isArray(a.noStudyMark) ? a.noStudyMark.filter((x) => typeof x === "string").map((x) => x.toLowerCase()) : [],
    uiPort: num(a.uiPort),
  };
}

// canMark: whether "This is study" may be offered for this tab. The program says so when it can
// (canMarkStudy, noStudyMark); an older program only gives the reason, and with no reason at all the
// buttons show as they always did.
function canMark(d, n, url) {
  if (typeof d.canMarkStudy === "boolean") return d.canMarkStudy;
  const host = hostOf(url).replace(/^www\./, "");
  if (host && n.noStudyMark.some((x) => x === host || x.replace(/^www\./, "") === host)) return false;
  const why = String(d.reason || "");
  return !/off-task|limit for/i.test(why);
}

// pillFor: what the floating pill on an off-task page shows. Durations as everywhere: "18 min", "1h 13m",
// "4 min over" (never "18m" or "+4m"); countdowns "3:35".
// Colours: neutral above 10 min left, amber at 10 or less, during a pass and over the limit when nothing is
// blocked; red only when off-task sites are blocked.
function pillFor(d, n, url) {
  const text = String(d.text || "");
  const pm = /^pass\b.*?(\d+):(\d{2})/i.exec(text);
  const passSec = n.passLeftSec > 0 ? n.passLeftSec : pm ? +pm[1] * 60 + +pm[2] : 0;
  const p = { canStudy: canMark(d, n, url), leftMin: n.offLeftMin, passLeftSec: 0, name: friendly(d.display, hostOf(url)) };
  const over = Math.max(0, n.offUsedMin - n.limitMin);
  if (passSec > 0) {
    Object.assign(p, { kind: "pass", level: "amber", passLeftSec: passSec, text: "Pass · " + fmtClock(passSec) + " left", short: fmtClock(passSec),
      label: "Pass: " + fmtClock(passSec) + " left. Then off-task sites block again." });
  } else if (n.watchOnly) {
    Object.assign(p, n.offLeftMin > 0
      ? { kind: "watch", level: "neutral", text: fmtDur(n.offLeftMin) + " left · practice day", short: fmtDur(n.offLeftMin), label: fmtDur(n.offLeftMin) + " of off-task time left today. Practice day: nothing is blocked." }
      : { kind: "watch", level: "amber", text: fmtDur(over) + " over · nothing is blocked today", short: fmtDur(over) + " over", label: "Over the off-task limit by " + fmtDur(over) + ". Practice day: nothing is blocked." });
  } else if (n.offLeftMin <= 0 && n.remind) {
    // Remind mode: nothing is blocked, so amber (never red), and the pill says so.
    Object.assign(p, { kind: "remind", level: "amber", text: (over > 0 ? fmtDur(over) + " over" : "0 min left") + " · nothing is blocked",
      short: over > 0 ? fmtDur(over) + " over" : "0 min left",
      label: (over > 0 ? "Over the off-task limit by " + fmtDur(over) + "." : "No off-task time left today.") + " Nothing is blocked: you get reminders only." });
  } else if (n.offLeftMin <= 0) {
    Object.assign(p, over > 0
      ? { kind: "over", level: "red", text: fmtDur(over) + " over", short: fmtDur(over) + " over", label: "Over the off-task limit by " + fmtDur(over) + " today." }
      : { kind: "left", level: "red", text: "0 min left", short: "0 min", label: "No off-task time left today." });
  } else {
    Object.assign(p, { kind: "left", level: n.offLeftMin <= 10 ? "amber" : "neutral", text: fmtDur(n.offLeftMin) + " left", short: fmtDur(n.offLeftMin),
      label: fmtDur(n.offLeftMin) + " of off-task time left today." });
  }
  return p;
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
      sendStrip(d.id, { type: "strip", text: String(d.text || ""), pill: pillFor(d, lastAnswer || numbers(ans), t.url) });
    } else {
      sendStrip(d.id, { type: "strip", text: "", pill: null });
    }
    if (d.cat === "study" && /^(https?|file):\/\//i.test(t.url)) rememberTitle(t.url, t.title);
  }
}

// rememberTitle keeps the titles of the last 40 study pages, so the block page can say "Back to <title>".
function rememberTitle(url, title) {
  const k = url.split("#")[0].slice(0, 2000);
  titles.delete(k);
  titles.set(k, String(title || "").slice(0, 200));
  while (titles.size > 40) titles.delete(titles.keys().next().value);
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
async function blockInfo(hint, site) {
  // ?site= names the blocked page, so the program can say whether "This is study" may be offered there.
  const s = typeof site === "string" && /^https?:\/\//i.test(site) ? site.slice(0, 2000) : "";
  const path = s ? "/api/block?site=" + encodeURIComponent(s) : "/api/block";
  for (const p of portsToTry(hint)) {
    const a = await call(p, path, { method: "GET" });
    if (!a) continue;
    if (!a.ok) return { ok: false, text: String(a.data.error).slice(0, 300), port: p };
    const d = a.data;
    // The limit's block ends when the day starts: remember that hour for the popup ("until 4 AM").
    const ends = /^until (\d{1,2})(?::00)?\s?([AP])M$/i.exec(pick(d, "endsText", "EndsText").trim());
    if (pick(d, "reason", "Reason") === "limit" && ends) seenDayStart = (+ends[1] % 12) + (/p/i.test(ends[2]) ? 12 : 0);
    const backURL = cutBytes(pick(d, "backURL", "backUrl", "BackURL"), MAX_BYTES);
    // Numbers the block page shows beside the reason: the program's own when it sends them, else the last report's.
    const n = lastAnswer || numbers({});
    const b = numbers(d);
    const flag = [d.canMarkStudy, d.CanMarkStudy].find((x) => typeof x === "boolean");
    const out = {
      ok: true, port: p,
      reason: pick(d, "reason", "Reason").slice(0, 40),
      endsText: pick(d, "endsText", "EndsText").slice(0, 200),
      backURL,
      backTitle: backURL ? (titles.get(backURL.split("#")[0]) || "").slice(0, 120) : "",
      studyText: num(d.studyMin) !== null || num(d.studyMs) !== null ? b.studyText : lastAnswer ? n.studyText : "",
      passesLeft: b.passesLeft !== null ? b.passesLeft : lastAnswer ? n.passesLeft : null,
      passMin: b.passMin !== null ? b.passMin : lastAnswer ? n.passMin : null,
    };
    const shown = pick(d, "display", "Display").replace(/\s+/g, " ").trim().slice(0, 60);
    if (shown) out.display = shown;
    // Seconds left in a focus block, for the mm:ss countdown: the program's own number when it sends one.
    const fl = num(d.focusLeftSec) !== null ? d.focusLeftSec : lastAnswer && lastAnswer.blockReason === "focus" ? n.focusLeftSec : 0;
    if (fl > 0) out.focusLeftSec = Math.floor(fl);
    if (flag !== undefined) out.canMarkStudy = flag; // absent from an older program: the page keeps its buttons
    return out;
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
    if (!a.ok) return { ok: false, text: joinClock(String(a.data.error)).slice(0, 300) };
    const said = joinClock(pick(a.data, "message", "text"));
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

function sendStrip(tabId, msg) {
  if (msg.pill) pills.set(tabId, { msg, at: Date.now() }); else pills.delete(tabId);
  try {
    const r = chrome.tabs.sendMessage(tabId, msg);
    if (r && r.catch) r.catch(() => {}); // a page without our script (chrome:// pages, the Web Store, still loading)
  } catch (e) { /* tab gone */ }
}

ensureOffscreen();
chrome.alarms.create("keep", { periodInMinutes: 0.5 });
report();
