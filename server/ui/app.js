"use strict";
// Study Guard screens. Talks only to the agent on this same address. No build step, nothing from outside.
// Numbers: every duration is floored to whole minutes (never overstate study), and "left" is
// floor(limit) - floor(used). Where the engine sends a number (studyMin, offLeftMin, ...) it is used as is.

const $ = (s, el = document) => el.querySelector(s);
// joinClock: a clock time and its AM/PM joined by a no-break space (U+00A0), so "9:29" never ends a line with
// "PM" on the next. Every text that reaches the screen goes through it (esc, toasts, the ask dialog), engine
// texts included.
const NB = "\u00a0";
const joinClock = (s) => String(s ?? "").replace(/\b(\d{1,2}(?::\d{2})?)[ \t]+([AP]M)\b/g, "$1" + NB + "$2");
const esc = (s) => joinClock(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const num = (v) => (typeof v === "number" && isFinite(v) ? v : null);

async function api(path, body) {
  const opt = body === undefined ? {} : { method: "POST", headers: { "Content-Type": "application/json", "X-SG": "1" }, body: JSON.stringify(body) };
  let r;
  try {
    r = await fetch(path, opt);
  } catch (e) {
    const err = new Error("Study Guard isn't answering. It may be restarting; try again in a few seconds.");
    err.status = 0;
    throw err;
  }
  let j = null;
  try { j = await r.json(); } catch (e) { /* empty */ }
  if (!r.ok) {
    const err = new Error((j && j.error) || "Something went wrong (" + r.status + ").");
    err.status = r.status;
    throw err;
  }
  return j;
}

// ---------- formatting (one rule everywhere) ----------
const floorMin = (ms) => Math.floor(Math.max(0, Number(ms) || 0) / 60000);
// fmtMin: "0 min", "45 min", "4h 59m".
function fmtMin(min) {
  min = Math.max(0, Math.floor(Number(min) || 0));
  if (min < 60) return min + " min";
  return Math.floor(min / 60) + "h " + String(min % 60).padStart(2, "0") + "m";
}
const fmtMs = (ms) => fmtMin(floorMin(ms));
// fmtSmall: like fmtMs, but a few seconds read "under 1 min" instead of "0 min".
function fmtSmall(ms) { return ms > 0 && ms < 60000 ? "under 1 min" : fmtMs(ms); }
// fmtGoal: "12h", "7h 30m", "45 min".
function fmtGoal(min) {
  min = Math.max(0, Math.round(Number(min) || 0));
  if (min < 60) return min + " min";
  return Math.floor(min / 60) + "h" + (min % 60 ? " " + String(min % 60).padStart(2, "0") + "m" : "");
}
// fmtClock: "8:05 PM" (or "9 PM" on the hour) from a date or an ISO string.
function fmtClock(t) {
  const d = t instanceof Date ? t : new Date(t);
  if (!t || isNaN(d)) return "";
  return fmtClockMin(d.getHours() * 60 + d.getMinutes());
}
// fmtClockMin: minutes after midnight as "11 PM" or "11:30 PM".
function fmtClockMin(m) {
  m = ((Math.round(Number(m) || 0) % 1440) + 1440) % 1440;
  const h = Math.floor(m / 60), mm = m % 60;
  return (h % 12 || 12) + (mm ? ":" + String(mm).padStart(2, "0") : "") + NB + (h < 12 ? "AM" : "PM");
}
function fmtHour(h) { const x = ((h % 24) + 24) % 24; return (x % 12 || 12) + NB + (x < 12 ? "AM" : "PM"); }
// fmtCountdown: "m:ss" under an hour ("3:24", "28:14"), "h:mm:ss" from an hour ("1:02:03"). No leading zero.
function fmtCountdown(sec) {
  sec = Math.max(0, Math.floor(Number(sec) || 0));
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60;
  return (h ? h + ":" + String(m).padStart(2, "0") : String(m)) + ":" + String(s).padStart(2, "0");
}
const WD = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MO = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
function dayDate(day) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(String(day || ""));
  return m ? new Date(+m[1], +m[2] - 1, +m[3], 12) : null;
}
// fmtDay: "2026-12-15" as "Tue 15 Dec".
function fmtDay(day) {
  const d = dayDate(day);
  return d ? WD[d.getDay()] + " " + d.getDate() + " " + MO[d.getMonth()] : String(day || "");
}
function addDays(day, n) {
  const d = dayDate(day);
  if (!d) return day;
  d.setDate(d.getDate() + n);
  return d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
}
// goDur: a Go duration in an event ("6m0s", "1h2m0s", "45s") in the app's words.
function goDur(s) {
  const m = /^(?:(\d+)h)?(?:(\d+)m(?!s))?(?:([\d.]+)s)?$/.exec(String(s || ""));
  if (!m || !(m[1] || m[2] || m[3])) return String(s || "");
  const sec = (+m[1] || 0) * 3600 + (+m[2] || 0) * 60 + (+m[3] || 0);
  return sec > 0 && sec < 60 ? "under 1 min" : fmtMin(sec / 60);
}
// fmtStamp: "2026-12-15 20:58" (a saved report) as "Tue 15 Dec, 8:58 PM".
function fmtStamp(s) {
  const m = /^(\d{4}-\d{2}-\d{2})[ T](\d{1,2}):(\d{2})/.exec(String(s || ""));
  if (!m) return String(s || "");
  return fmtDay(m[1]) + ", " + fmtClockMin(+m[2] * 60 + +m[3]);
}
const SELF = "Offline study"; // one name for self-reported time
// One reason for "Not tracked" everywhere (Record rows, events, legend, Rules): never "couldn't see", which
// sounds like Study Guard's own fault (that is "Study Guard was off", and never charged).
const NOT_TRACKED_WHY = "Study Guard wasn't running (closed or stopped). Counts toward the off-task limit.";
// "Study Guard was off": it stopped by itself, so the time is never charged.
const SG_OFF_WHY = "Study Guard stopped by itself (its own fault). Not charged to you.";
// Study Guard's own window: always Essential, never marked, never a Chrome page.
const OURS_WHY = "Study Guard's own window \u00b7 always essential";
const MARKS_A_DAY = 3; // core.MaxMarksPerDay
// cleanLabel: the engine's old name for self-reported time, in the app's one name.
const cleanLabel = (l) => String(l || "").replace(/^Offline \(self-reported\)$/, SELF).replace(/^Playing: /, "");
// showName: the one friendly name for a site or program on screen. The engine's display name wins
// ("VLC media player"); otherwise a program file loses ".exe" and gets a capital ("Calculatorapp"). Sites
// stay as they are. Only for showing: marks and rules keep the raw name.
function showName(raw, display) {
  if (display && String(display).trim()) return String(display).trim();
  const l = cleanLabel(raw);
  if (/\.exe$/i.test(l) || /^[a-z][a-z0-9_-]*$/.test(l)) return appName(l);
  return l;
}
const dispOf = (x) => (x && (x.display || x.displayName || x.dn)) || "";
// eventText: one line of the day's events in plain words and the 12-hour clock.
function eventText(raw) {
  let t = "";
  let x = String(raw || "").trim();
  // "4:28 PM text" (the engine now) or "20:05 text" (records saved before it used the 12-hour clock).
  const m = /^(\d{1,2}):(\d{2})(?:\s*([AaPp])\.?[Mm]\.?)?\s+(.*)$/.exec(x);
  if (m) {
    let h = +m[1] % 24;
    if (m[3]) h = (h % 12) + (/p/i.test(m[3]) ? 12 : 0);
    t = fmtClockMin(h * 60 + +m[2]);
    x = m[4];
  }
  x = x.replace(/\b(?:\d+h)?(?:\d+m(?!s))?(?:[\d.]+s)\b|\b\d+h(?:\d+m)?\b|\b\d+m\b/g, (d) => (/\d/.test(d) && /[hms]$/.test(d) ? goDur(d) : d));
  x = x.replace(/^away time counted as (?:study \(self-reported\)|offline study \(your report\))/i, "Away time counted as " + SELF)
    .replace(/\(self-reported\)/gi, "(" + SELF + ")")
    // Two different things, two names: "Not tracked" counts toward the off-task limit; "Study Guard was off"
    // (its own fault) is never charged.
    .replace(/^Study Guard was not running for (.+?) while the laptop was on$/i, "Not tracked for $1: " + NOT_TRACKED_WHY)
    .replace(/^Not tracked for (.+?):\s.*$/i, "Not tracked for $1: " + NOT_TRACKED_WHY)
    .replace(/^Study Guard stopped working for (.+?): not counted \(its own fault\)$/i, "Study Guard was off for $1 (a restart on its side). Not charged to you.")
    .replace(/^focus block of (.+?) started$/i, "Focus block of $1 started")
    .replace(/^marked (.+?) as not study$/i, "You marked $1 as not study")
    .replace(/^marked (.+?) as study: not counted today, study from tomorrow$/i, "You marked $1 as study: not charged today, study from tomorrow")
    .replace(/^marked (.+?) as study$/i, "You marked $1 as study")
    .replace(/^pass (\d+) of (\d+) used$/i, "Pass $1 of $2 used")
    .replace(/^offline study started: (.+)$/i, SELF + " started: $1");
  x = x.charAt(0).toUpperCase() + x.slice(1);
  return { t, text: x };
}
function plural(n, one, many) { return n + " " + (n === 1 ? one : many); }
const ordinal = (n) => n + (n % 100 >= 11 && n % 100 <= 13 ? "th" : ["th", "st", "nd", "rd"][n % 10] || "th");

// ---------- icons ----------
const ICON = {
  lock: '<path fill="currentColor" d="M6 8V6a4 4 0 1 1 8 0v2h1a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V9a1 1 0 0 1 1-1h1Zm2 0h4V6a2 2 0 1 0-4 0v2Z"/>',
  okc: '<circle cx="10" cy="10" r="8" fill="currentColor"/><path fill="none" style="stroke:var(--surface)" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" d="m6.6 10.2 2.3 2.3 4.6-4.8"/>',
  ok: '<path fill="currentColor" d="M10 2a8 8 0 1 0 0 16 8 8 0 0 0 0-16Zm3.7 5.3a1 1 0 0 1 0 1.4l-4.5 4.5a1 1 0 0 1-1.4 0l-2-2a1 1 0 1 1 1.4-1.4l1.3 1.3 3.8-3.8a1 1 0 0 1 1.4 0Z"/>',
  tick: '<path fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" d="m5 10.5 3.2 3.2L15 7"/>',
  alert: '<path fill="currentColor" d="M10 2a8 8 0 1 0 0 16 8 8 0 0 0 0-16Zm0 4a1 1 0 0 1 1 1v3.5a1 1 0 1 1-2 0V7a1 1 0 0 1 1-1Zm0 7.2a1.2 1.2 0 1 1 0 2.4 1.2 1.2 0 0 1 0-2.4Z"/>',
  timer: '<circle cx="10" cy="11" r="6.5" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M10 7.5V11l2.5 1.5M8 2.5h4" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/>',
  focus: '<circle cx="10" cy="10" r="7" fill="none" stroke="currentColor" stroke-width="1.8"/><circle cx="10" cy="10" r="3" fill="currentColor"/>',
  book: '<path fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" d="M3 4.5c2.5-.8 4.8-.6 7 .8 2.2-1.4 4.5-1.6 7-.8v11c-2.5-.8-4.8-.6-7 .8-2.2-1.4-4.5-1.6-7-.8v-11ZM10 5.3v11"/>',
  pause: '<rect x="5" y="4" width="3.5" height="12" rx="1" fill="currentColor"/><rect x="11.5" y="4" width="3.5" height="12" rx="1" fill="currentColor"/>',
  info: '<path fill="currentColor" d="M10 2a8 8 0 1 0 0 16 8 8 0 0 0 0-16Zm0 3.6a1.2 1.2 0 1 1 0 2.4 1.2 1.2 0 0 1 0-2.4ZM11 14a1 1 0 1 1-2 0v-4a1 1 0 1 1 2 0v4Z"/>',
  shield: '<path fill="currentColor" d="M10 1.5 3 4.2v5.1c0 4.3 2.9 7.9 7 9.2 4.1-1.3 7-4.9 7-9.2V4.2L10 1.5Z"/>',
  shieldok: '<path fill="currentColor" d="M10 1.5 3 4.2v5.1c0 4.3 2.9 7.9 7 9.2 4.1-1.3 7-4.9 7-9.2V4.2L10 1.5Z"/><path fill="none" style="stroke:var(--surface)" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="m6.8 10 2.2 2.2 4.2-4.4"/>',
  chev: '<path fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" d="m4.5 7.5 5.5 5.5 5.5-5.5"/>',
};
// icon("ok") has the class "ic" (20px, quiet grey); icon("ok", "") has none, so its box sets size and colour.
const icon = (n, cls) => `<svg viewBox="0 0 20 20"${cls === undefined ? ' class="ic"' : cls ? ` class="${cls}"` : ""} aria-hidden="true">${ICON[n] || ""}</svg>`;

let toastUndo = null;
function toast(msg, undo) {
  const t = $("#toast");
  const txt = $("#toastText");
  msg = joinClock(msg);
  if (txt) txt.textContent = msg; else t.textContent = msg;
  const u = $("#toastUndo");
  toastUndo = undo || null;
  if (u) u.hidden = !undo;
  t.classList.add("show");
  clearTimeout(toast._t);
  toast._t = setTimeout(() => { t.classList.remove("show"); toastUndo = null; }, undo ? 8000 : 5000);
}
{
  const u = $("#toastUndo");
  if (u) u.onclick = () => { const f = toastUndo; toastUndo = null; $("#toast").classList.remove("show"); if (f) f(); };
}

const BUCKETS = [["study", "Study"], ["offtask", "Off-task"], ["untracked", "Not tracked"], ["essential", "Essential"], ["away", "Away"]];
const bucketName = (b) => (BUCKETS.find((x) => x[0] === b) || [b, b === "off" ? "Study Guard was off" : b])[1];

// ---------- state ----------
let snap = null; // last good /api/snap
let snapAt = 0; // Date.now() when it came
let conn = "starting"; // starting | ok | paused | down
let connMsg = "";
let fails = 0;
let view = "today";
let viewArg = "";
let dirty = false; // a form has unsaved edits
let draft = null;
let placeholder = true; // #main shows a "starting / paused" message, not a screen
let lastTodayCmp = null;
let lastTodayKey = "";
let pointerDown = false;
let review = null; // /api/review rows for today: the review table, and Today's per-item minutes
let markMsg = ""; // the server's answer to the last mark
let info = null; // /api/info, for Setup and Help
let pendingOpen = ""; // "focus", "offline" or "pass" from #focus / #offline / #pass (the tray), opened once a snapshot is in
let setupMsg = "";
let restoreKey = ""; // the control that started an action, focused again after the redraw
let week = null; // { day, at, days } for the streak on Today
let whereTab = "study"; // Today: "Where time went" shows study or off-task
const showAll = {}; // Today lists opened with "Show all"
let recMode = "site"; // Record: by site or by time
let ruleSearch = "";
let editing = -1; // Rules: the rule open in the editor
let blockInfo = null; // /api/block while blocked: the last study page for "Back to ..."
let blockInfoAt = 0;
let awayPick = 0; // the away question's id while its subject picker is open
let awaySubject = ""; // the subject picked there

document.addEventListener("pointerdown", () => { pointerDown = true; }, true);
for (const ev of ["pointerup", "pointercancel"]) document.addEventListener(ev, () => { pointerDown = false; }, true);
window.addEventListener("blur", () => { pointerDown = false; });

const dialogOpen = () => !!document.querySelector("dialog[open]");
function focusInMain() {
  const a = document.activeElement;
  return !!(a && a !== document.body && a !== $("#main") && $("#main").contains(a));
}
// nowAt: Study Guard's clock now (its last answer plus the time since).
function nowAt() {
  const t = snap && new Date(snap.now).getTime();
  return t && !isNaN(t) ? t + (Date.now() - snapAt) : Date.now();
}

// ---------- connection state ----------
function placeholderHtml() {
  if (conn === "paused") return `<div class="card empty-state">${icon("pause", "")}<h2>Paused on this account</h2><p>Another account on this laptop is using Study Guard right now. To use it here, sign out of that Windows account, or switch to it.</p><span class="wait"><i class="spin" aria-hidden="true"></i>This page comes back by itself.</span></div>`;
  if (fails >= 10) return `<div class="card empty-state">${icon("shield", "")}<h2>Still starting</h2><p>Study Guard hasn't answered yet. If this lasts more than a few minutes, open Study Guard from the Start menu, or restart the laptop.</p><span class="wait"><i class="spin" aria-hidden="true"></i>Trying again</span></div>`;
  return `<div class="card empty-state">${icon("shield", "")}<h2>Starting</h2><p>Study Guard is getting ready. This page connects by itself in a few seconds.</p><span class="wait"><i class="spin" aria-hidden="true"></i>Connecting</span></div>`;
}
function showPlaceholder() {
  $("#main").innerHTML = placeholderHtml();
  placeholder = true;
  lastTodayCmp = null;
}
function showConn() {
  const st = $("#status");
  if (conn === "ok" || !snap) {
    st.hidden = true;
    st.innerHTML = "";
    if (!snap) showPlaceholder();
    return;
  }
  st.hidden = false;
  st.innerHTML = `<div class="notice warn">${icon("alert")}<div class="txt"><b>Study Guard isn't answering right now.</b> <span class="muted">It may be restarting. This page reconnects by itself.</span></div></div>`;
}

// ---------- Today: the numbers ----------
// nums: the day's numbers, from the engine's fields when present.
function nums(s) {
  s = s || {};
  const ms = s.ms || {};
  const studyMin = num(s.studyMin) ?? floorMin(ms.study);
  const limitMin = Math.max(0, Math.floor(num(s.limitMin) ?? 0));
  const usedMin = num(s.offUsedMin) ?? floorMin(s.offUsedMs);
  const leftMin = num(s.offLeftMin) ?? Math.max(0, limitMin - usedMin);
  const goalMin = Math.max(0, num(s.goalMin) ?? 0);
  const passes = Math.max(0, (s.passesPerDay || 0) - (s.passesUsed || 0));
  return { studyMin, limitMin, usedMin, leftMin, goalMin, overMin: Math.max(0, usedMin - limitMin), passes };
}
function secsTo(iso) {
  const t = new Date(iso).getTime();
  return iso && !isNaN(t) ? Math.max(0, Math.round((t - nowAt()) / 1000)) : 0;
}
const passLeft = (s) => (s.passUntil ? num(s.passLeftSec) ?? secsTo(s.passUntil) : 0);
const focusLeft = (s) => (s.focusUntil ? secsTo(s.focusUntil) : 0);
function offlineElapsed(s) {
  const o = s.offline;
  if (!o) return 0;
  const e = num(s.offlineElapsedSec);
  if (e !== null) return e;
  const t = new Date(o.started).getTime();
  return isNaN(t) ? 0 : Math.max(0, Math.round((nowAt() - t) / 1000));
}
// answerBy: while an offline check waits, the time to answer by.
function answerBy(s) {
  const o = s.offline;
  if (!o || o.paused) return null;
  if (s.offlineAnswerBy) return new Date(s.offlineAnswerBy);
  if (o.checkShown && o.nextCheck) return new Date(new Date(o.nextCheck).getTime() + 15 * 60000);
  return null;
}
const dayStartTxt = (s) => fmtHour(((s && s.settings) || {}).dayStartHour ?? 4);

// A live number: the ticker updates its text every second. at = the local time it counts to (down) or from (up).
function tickSpan(kind, sec) {
  const at = kind === "down" ? Date.now() + sec * 1000 : Date.now() - sec * 1000;
  return `<span data-tick="${kind}" data-at="${Math.round(at / 1000) * 1000}">${fmtCountdown(sec)}</span>`;
}
function tickAll() {
  let ended = false;
  document.querySelectorAll("[data-tick]").forEach((el) => {
    const at = +el.dataset.at;
    const sec = el.dataset.tick === "down" ? Math.ceil((at - Date.now()) / 1000) : Math.floor((Date.now() - at) / 1000);
    if (el.dataset.tick === "down" && sec <= 0) ended = true;
    const t = fmtCountdown(sec);
    if (el.textContent !== t) el.textContent = t;
  });
  if (ended && view === "today" && !tickAll.asked) { tickAll.asked = true; refresh(true).finally(() => { tickAll.asked = false; }); }
}

// offTopNames: "YouTube, Instagram and VLC media player" from today's off-task list.
function offTopNames(s) {
  const n = (s.offTop || []).slice(0, 3).map((i) => showName(i.label, dispOf(i)));
  if (!n.length) return "off-task sites and programs";
  return n.length === 1 ? n[0] : n.slice(0, -1).join(", ") + " and " + n[n.length - 1];
}

// stateOf: the one state strip at the top of Today, or null. The strip is only for what the rest of the page
// doesn't already say: a question to answer, a lock that isn't the off-task limit, what still works while
// blocked, a warning. Focus, offline study and a pass are said once, in the Now card or the hero.
// tone: good | focus | warn | bad | plain. acts: buttons [{act, label, primary}].
function stateOf(s) {
  if (!s) return null;
  const n = nums(s);
  const set = s.settings || {};
  const start = dayStartTxt(s);
  if (s.prompt) {
    const until = s.prompt.until && fmtClock(s.prompt.until);
    const by = until ? ` Answer by ${esc(until)}.` : "";
    // "Yes" first asks which subject (the same chips as Offline study); the answer is sent with it.
    if (awayPick === s.prompt.id) {
      const subs = subjectList();
      const pick = subs.includes(awaySubject) ? awaySubject : subs[0];
      return { tone: "warn", icon: "book", pick: true, html: `<b>Which subject?</b> <span class="sub">${esc(fmtMs(s.prompt.ms))} counts as ${SELF}.${by}</span>
        <div class="subj inline-subj" role="radiogroup" aria-label="Subject">${subs.map((x, i) => `<label><input type="radio" name="awaySub" value="${esc(x)}" data-key="awaySub${i}" ${x === pick ? "checked" : ""}><span>${icon("tick", "")}${esc(x)}</span></label>`).join("")}</div>`,
        acts: [{ act: "awayBack", label: "Back" }, { act: "awayYesGo", label: `Count as ${SELF}`, primary: true }] };
    }
    // The subject studied right before the time away: as in the native window, "Yes" records it in one click
    // and says so; "Another subject…" opens the chips for the odd time it was something else.
    const sub = String(s.prompt.subject || "").trim();
    if (sub) {
      return { tone: "warn", icon: "info", html: `<b>Were you studying while away?</b> <span class="sub">You were away for ${esc(fmtMs(s.prompt.ms))}. A yes counts it as ${esc(sub)} (${SELF}).${by}</span>`,
        acts: [{ act: "awayYes", label: "Another subject\u2026", style: "tertiary" }, { act: "awayNo", label: "No, I was on a break" }, { act: "awayYesSub", label: "Yes, I was studying", primary: true }] };
    }
    return { tone: "warn", icon: "info", html: `<b>Were you studying while away?</b> <span class="sub">You were away for ${esc(fmtMs(s.prompt.ms))}.${by} Books and paper count as ${SELF}; breaks don't use off-task time.</span>`,
      acts: [{ act: "awayNo", label: "No, I was on a break" }, { act: "awayYes", label: "Yes, I was studying", primary: true }] };
  }
  const by = answerBy(s);
  if (s.offline && by) {
    return { tone: "warn", icon: "book", html: `<b>Still studying ${esc(s.offline.subject)}?</b> <span class="sub">Answer by ${esc(fmtClock(by))} to keep the timer going.</span>`,
      acts: [{ act: "offStop", label: "No, I stopped" }, { act: "offConfirm", label: "Yes, still studying", primary: true }] };
  }
  if (s.focusUntil || s.passUntil || s.offline || s.watchOnly) return null;
  if (s.blocking) {
    if (s.blockReason === "night") {
      const end = fmtClockMin(set.nightEndMin ?? 300);
      return { tone: "bad", icon: "lock", html: `<b>Night lock until ${esc(end)}.</b> <span class="sub">Off-task sites and programs are blocked. Study sites still open.</span>` };
    }
    // The hero already says "Blocked until 4 AM" in red: the strip says what still works, once.
    const passMin = set.passMin || 5;
    const limit = s.blockReason === "limit";
    const acts = limit && n.passes > 0 ? [{ act: "pass", label: `Use a pass (${n.passes} left)` }] : [];
    const sub = !limit ? "" : n.passes > 0 ? `A pass opens off-task for ${passMin} min.` : "No passes left today.";
    return { tone: "plain ok", icon: "shieldok", html: `<b>Study sites and programs still open.</b>${sub ? ` <span class="sub">${esc(sub)}</span>` : ""}`, acts };
  }
  if (n.limitMin > 0 && n.usedMin >= n.limitMin && s.mode !== "block") {
    return { tone: "warn", icon: "alert", html: `<b>Off-task limit used up.</b> <span class="sub">Nothing is blocked: you get reminders only.</span>` };
  }
  if (s.mode === "block" && n.limitMin > 0 && n.leftMin > 0 && n.leftMin <= 10) {
    const names = offTopNames(s);
    const are = (s.offTop || []).length > 1 ? "are" : "is";
    return { tone: "warn", icon: "alert", html: `<b>Off-task time is almost used up.</b> <span class="sub">Then ${esc(names)} ${are} blocked until ${esc(start)}. A focus block helps.</span>` };
  }
  return null;
}

// backLink: the last study page (from /api/block) as a safe link, or null.
function backLink(bi) {
  const u = bi && typeof bi.backUrl === "string" ? bi.backUrl.trim() : "";
  if (!/^https?:\/\//i.test(u)) return null;
  const host = hostOnly(u);
  if (!host) return null;
  const title = bi && typeof bi.backTitle === "string" ? bi.backTitle.trim() : "";
  return { href: u, host, title: title.length > 40 ? title.slice(0, 39) + "…" : title };
}

// nextStep: the one next step the Now card offers for the state (primary, or null when the strip above
// holds it), and the quieter actions beside it. kind names the state (tested in ui_check.cjs).
function nextStep(s, bi) {
  s = s || {};
  const set = s.settings || {};
  const offBtn = set.offlineEnabled ? [{ act: "offline", label: SELF }] : [];
  const focus = { act: "focus", label: `Start ${set.focusMin || 50}-min focus` };
  if (s.prompt) return { kind: "away", primary: null, others: [] };
  if (s.offline) {
    const o = s.offline;
    if (answerBy(s)) return { kind: "offline-check", primary: null, others: [] };
    if (o.paused) return { kind: "offline-paused", primary: { act: "offPause", label: "Resume" }, others: [{ act: "offStop", label: "Stop" }] };
    return { kind: "offline", primary: null, others: [{ act: "offPause", label: "Pause" }, { act: "offStop", label: "Stop" }] };
  }
  if (s.focusUntil) return { kind: "focus", primary: null, others: [] };
  if (s.blocking && !s.watchOnly && !s.passUntil) {
    const b = backLink(bi);
    if (b) return { kind: "blocked", primary: { href: b.href, label: "Back to " + (b.title || b.host) }, others: offBtn };
    return { kind: "blocked", primary: offBtn[0] || null, others: [] };
  }
  if (s.passUntil) return { kind: "pass", primary: focus, others: offBtn };
  // A practice day's one primary is "Connect Chrome" in Getting started: focus stays quiet there.
  if (s.watchOnly) return { kind: "practice", primary: null, others: offBtn.concat([focus]) };
  return { kind: "normal", primary: focus, others: offBtn };
}

// paceInfo: where he should be by now (a tick on the bar) and one line that never discourages.
function paceInfo(s) {
  const n = nums(s);
  const set = s.settings || {};
  if (s.watchOnly) return { tick: null, line: "" }; // Getting started says what a practice day is
  if (!n.goalMin) return { tick: null, line: "" };
  if (n.studyMin >= n.goalMin) return { tick: null, line: "" };
  const now = nowAt();
  const d = dayDate(s.day);
  const startH = set.dayStartHour ?? 4;
  let tick = null;
  let end = null;
  if (d) {
    const ds = new Date(d.getFullYear(), d.getMonth(), d.getDate(), startH).getTime();
    end = ds + ((((set.dayEndMin ?? 1380) - startH * 60) % 1440) + 1440) % 1440 * 60000;
    const first = (s.timeline || []).find((g) => g.b !== "off");
    const f = first ? new Date(first.s).getTime() : NaN;
    if (!isNaN(f) && end > f && now > f) tick = Math.max(0, Math.min(1, (now - f) / (end - f))) * 100;
  }
  const endTxt = fmtClockMin(set.dayEndMin ?? 1380);
  const p = s.pace || {};
  const proj = num(p.projectedMin);
  let line;
  if (proj !== null && proj >= n.goalMin) line = `On pace for your ${esc(fmtGoal(n.goalMin))} goal by ${esc(endTxt)}.`;
  else if (proj !== null && proj > n.studyMin) line = `On pace for <b>${esc(fmtMin(proj))}</b> by ${esc(endTxt)}.`;
  else line = "";
  const next = (Math.floor(n.studyMin / 60) + 1) * 60;
  const at = now + (next - n.studyMin) * 60000;
  if (next <= n.goalMin && (!end || at <= end)) line += `${line ? " " : ""}Next: <b>${esc(fmtGoal(next))}</b> at about ${esc(fmtClock(new Date(at)))}.`;
  return { tick, line };
}

// streak: days in a row (ending today) that reached the goal, and goal days in the 7, from the week data.
function streak(days, s) {
  if (!days || !days.length) return { row: 0, inWeek: 0 };
  const n = nums(s);
  const met = days.map((d) => {
    const study = d.day === s.day ? n.studyMin : studyOfDay(d);
    const goal = d.goalMin || n.goalMin;
    return !!(d.saved || d.day === s.day) && goal > 0 && study >= goal;
  });
  let row = 0;
  for (let i = met.length - 1; i >= 0 && met[i]; i--) row++;
  return { row, inWeek: met.filter(Boolean).length };
}
const studyOfDay = (d) => num(d.studyMin) ?? floorMin((d.ms || {}).study);
const offOfDay = (d) => num(d.offUsedMin) ?? floorMin(((d.ms || {}).offtask || 0) + ((d.ms || {}).untracked || 0));

// ---------- Today: the parts ----------
function ladderHtml(n, tick) {
  const goal = Math.max(1, n.goalMin);
  const cells = Math.max(1, Math.min(16, Math.ceil(goal / 60)));
  let html = "";
  for (let i = 0; i < cells; i++) {
    const size = Math.min(60, goal - i * 60);
    const fill = Math.max(0, Math.min(1, (n.studyMin - i * 60) / size));
    html += `<i style="flex-grow:${(size / 60).toFixed(3)}"><b style="width:${(fill * 100).toFixed(1)}%"></b></i>`;
  }
  // The pace mark carries its own 11px caption, so it never needs a tooltip to be understood.
  const t = tick !== null && tick !== undefined ? `<span class="pace" style="left:${tick.toFixed(2)}%" title="Where a steady day would be by now"></span><span class="pace-cap${tick > 94 ? " end" : tick < 6 ? " start" : ""}" style="left:${tick.toFixed(2)}%" aria-hidden="true">pace</span>` : "";
  return `<div class="ladder${t ? " has-pace" : ""}" role="img" aria-label="${esc(fmtMin(n.studyMin))} of your ${esc(fmtGoal(n.goalMin))} goal${t ? ", with a mark where a steady day would be by now" : ""}">${html}${t}</div>`;
}

// offParts: the off-task minutes the hero shows, split into off-task and not tracked so the two parts always
// add up to it. The total is the engine's (floored once); off-task is floored on its own and not tracked is
// what remains, so "9 + 3 = 12" can never read "9 + 2 = 12".
function offParts(ms, usedMin) {
  ms = ms || {};
  const used = Math.max(0, Math.floor(Number(usedMin) || 0));
  if (!(ms.untracked > 0)) return { off: used, unt: 0, used };
  const off = Math.min(used, floorMin(ms.offtask));
  return { off, unt: used - off, used };
}
// usedLine: "12 of 30 min used". splitLine: "9 off-task · 3 not tracked", or "" with nothing untracked.
// Two short lines, so neither wraps to an orphan word in the 300px card.
function usedLine(s) {
  const n = nums(s);
  return `${offParts(s.ms, n.usedMin).used} of ${n.limitMin} min used`;
}
function splitLine(s) {
  const p = offParts(s.ms, nums(s).usedMin);
  return p.unt > 0 ? `${p.off} off-task · ${p.unt} not tracked` : "";
}
// usedMeta: the off-task card's foot: the sum (13px text-2) and, when part was not tracked, its parts (12px text-3).
function usedMeta(s) {
  const sp = splitLine(s);
  return `<p class="meta">${esc(usedLine(s))}</p>${sp ? `<p class="cap split" title="${esc("Not tracked: " + NOT_TRACKED_WHY)}">${esc(sp)}</p>` : ""}`;
}

function heroHtml(s) {
  const n = nums(s);
  const reached = n.goalMin > 0 && n.studyMin >= n.goalMin && !s.watchOnly;
  const pace = paceInfo(s);
  let study;
  if (reached) {
    const st = week && week.day === s.day ? streak(week.days, s) : { row: 0, inWeek: 0 };
    const extra = st.row >= 2 ? `Day ${st.row} in a row.` : st.inWeek >= 2 ? `${ordinal(st.inWeek)} day this week.` : st.inWeek === 1 ? "First this week." : "";
    const bonus = n.studyMin - n.goalMin;
    study = `<div class="lbl">Studied today <span class="badge">${icon("okc", "")}Goal reached</span></div>
      <div class="hero-num"><span class="n">${esc(fmtMin(n.studyMin))}</span><span class="of">of ${esc(fmtGoal(n.goalMin))}</span></div>
      ${ladderHtml(n, null)}
      <p class="pace-line"><b>${esc(fmtGoal(n.goalMin))} goal reached.</b> ${bonus > 0 ? esc(fmtMin(bonus) + " over your goal.") : "Anything more is a bonus."}${extra ? " " + esc(extra) : ""}</p>`;
  } else {
    study = `<div class="lbl">Studied today</div>
      <div class="hero-num"><span class="n">${esc(fmtMin(n.studyMin))}</span>${n.goalMin ? `<span class="of">of ${esc(fmtGoal(n.goalMin))}</span>` : ""}</div>
      ${n.goalMin ? ladderHtml(n, pace.tick) : ""}
      ${pace.line ? `<p class="pace-line">${pace.line}</p>` : ""}`;
  }

  let off;
  const pct = n.limitMin > 0 ? Math.min(100, (n.usedMin / n.limitMin) * 100) : 100;
  const used = usedLine(s);
  const foot = usedMeta(s);
  if (s.watchOnly) {
    // Practice day: nothing is blocked, so no red and no "left"; what would have counted is amber.
    const over = n.limitMin > 0 && n.usedMin > n.limitMin;
    off = `<div class="lbl">Off-task time</div>
      <div class="stat${over ? " warn" : ""}">${esc(fmtMin(n.usedMin))}<small>would have counted</small></div>
      <div class="meter warn"><i style="width:${pct.toFixed(1)}%"></i></div>
      <p class="meta">${over ? `Over the ${n.limitMin} min limit by ${esc(fmtMin(n.overMin))}` : `Of a ${n.limitMin} min daily limit`}</p>`;
  } else if (s.passUntil) {
    const left = passLeft(s);
    const full = Math.max(60, ((s.settings || {}).passMin || 5) * 60);
    const pp = Math.max(0, Math.min(100, Math.round((left / full) * 100)));
    off = `<div class="lbl">Pass open</div>
      <div class="stat warn">${tickSpan("down", left)}<small>left</small></div>
      <div class="meter warn" role="img" aria-label="${esc(pp + "% of the pass left")}"><i style="width:${pp}%"></i></div>
      <p class="meta">Then blocked until ${esc(dayStartTxt(s))} · ${esc(plural(n.passes, "pass", "passes"))} left</p>
      <p class="cap split">Time on off-task sites still adds up.</p>`;
  } else if (s.blocking && s.blockReason === "limit") {
    off = `<div class="lbl">Off-task time</div>
      <div class="stat bad word">${icon("lock", "ico")}Blocked<small>until ${esc(dayStartTxt(s))}</small></div>
      <div class="meter bad"><i style="width:100%"></i></div>
      ${foot}`;
  } else if (s.focusUntil) {
    // Nothing off-task opens during a focus block, so what's left is moot: shown quietly.
    off = `<div class="lbl">Off-task time</div>
      <div class="stat dim">${esc(fmtMin(n.leftMin))}<small>left</small></div>
      <div class="meter dim" role="img" aria-label="${esc(used)}"><i style="width:${pct.toFixed(1)}%"></i></div>
      <p class="meta">Not used during focus</p>`;
  } else if (n.limitMin > 0 && n.usedMin >= n.limitMin && s.mode !== "block") {
    off = `<div class="lbl">Off-task time</div>
      <div class="stat warn">${esc(fmtMin(n.overMin))}<small>over</small></div>
      <div class="meter warn"><i style="width:100%"></i></div>
      ${foot}`;
  } else {
    const tone = n.limitMin > 0 && n.leftMin === 0 ? "bad" : n.leftMin <= 10 ? "warn" : "";
    off = `<div class="lbl">Off-task time</div>
      <div class="stat ${tone}">${esc(fmtMin(n.leftMin))}<small>left</small></div>
      <div class="meter ${tone}" role="img" aria-label="${esc(used)}"><i style="width:${pct.toFixed(1)}%"></i></div>
      ${foot}`;
  }
  return `<section class="card hero${reached ? " reached" : ""}" aria-label="Today's numbers"><div>${study}</div><div class="off-side">${off}</div></section>`;
}

function stripHtml(st) {
  if (!st) return "";
  const acts = (st.acts || []).map((a, i) => `<button class="${a.primary ? "primary" : a.style || ""}" data-act="${a.act}" data-key="st-${a.act}-${i}">${esc(a.label)}</button>`).join("");
  return `<div class="strip ${st.tone}" role="status">${icon(st.icon)}<div class="txt">${st.html}</div>${acts ? `<div class="row">${acts}</div>` : ""}</div>`;
}

function btnHtml(x, primary) {
  if (x.href) return `<a class="btn${primary ? " primary" : ""}" href="${esc(x.href)}" target="_blank" rel="noopener noreferrer" data-key="back">${esc(x.label)}</a>`;
  return `<button${primary ? ' class="primary"' : ""} data-act="${x.act}" data-key="now-${x.act}">${esc(x.label)}</button>`;
}
// offlineCounted: while the check waits, the time already counted (frozen: it doesn't climb until he answers).
function offlineCounted(s) {
  const o = s.offline || {};
  if (num(o.countedMs) !== null) return Math.floor(o.countedMs / 1000);
  const e = num(s.offlineElapsedSec);
  if (e !== null) return e;
  const a = new Date(o.started).getTime(), b = new Date(o.nextCheck).getTime();
  return !isNaN(a) && !isNaN(b) && b > a ? Math.floor((b - a) / 1000) : 0;
}
// nowCard: the Now card's frame: a dot, a line (and a quieter line under it), a clock, buttons.
function nowCard(cls, dot, line, sub, clock, row) {
  return `<section class="card now${cls ? " " + cls : ""}" aria-label="Right now"><div class="what"><span class="dot${dot ? " " + dot : ""}"></span><div class="t"><div class="line">${line}</div>${sub ? `<div class="meta">${sub}</div>` : ""}</div></div>${clock ? `<div class="clock-box">${clock}</div>` : ""}${row}</section>`;
}
function nowHtml(s) {
  const cur = s.current || {};
  const nowv = cur.now || {};
  const step = nextStep(s, blockInfo);
  const btns = step.others.map((x) => btnHtml(x, false)).join("") + (step.primary ? btnHtml(step.primary, true) : "");
  const row = btns ? `<div class="row">${btns}</div>` : "";
  if (step.kind === "focus") {
    return nowCard("focus", "focus", `<b>Focus block</b> until ${esc(fmtClock(s.focusUntil))}`, "Off-task sites and programs are blocked. Passes don't work now.",
      `<span class="clock focus">${tickSpan("down", focusLeft(s))}</span><span class="muted">left</span>`, row);
  }
  if (s.offline) {
    const o = s.offline;
    const line = `<b>${SELF}</b> · ${esc(o.subject)}`;
    if (step.kind === "offline-check") {
      return nowCard("offline", "warn", line, "", `<span class="clock frozen">${fmtCountdown(offlineCounted(s))}</span><span class="muted">counted</span>`, row);
    }
    if (o.paused) return nowCard("offline", "", line, "Paused. Resume when you're back at your books.", `<span class="clock">${fmtCountdown(offlineElapsed(s))}</span><span class="muted">so far</span>`, row);
    const nc = o.nextCheck ? `Next check about ${esc(fmtClock(o.nextCheck))}. ` : "";
    return nowCard("offline", "study", line, nc + "If you use the laptop, the timer pauses.", `<span class="clock good">${tickSpan("up", offlineElapsed(s))}</span><span class="muted">so far</span>`, row);
  }
  let dot = "", line;
  if (cur.bucket === "away") { dot = "away"; line = "Away from the laptop"; }
  else if (cur.bucket && nowv.label) {
    const sub = nowv.subject && cur.bucket === "study" ? ` · ${esc(nowv.subject)}` : "";
    // Nothing can be blocked (a practice day, or remind mode): off-task is amber, never red.
    dot = calmOf(s) && cur.bucket === "offtask" ? "warn" : cur.bucket;
    const what = s.watchOnly && cur.bucket === "offtask" ? "Off-task, would count" : bucketName(cur.bucket);
    line = `Now: <b>${esc(showName(nowv.label, dispOf(nowv)))}</b> · ${esc(what)}${sub}`;
  } else line = `<span class="muted">Nothing in front yet</span>`;
  return nowCard("", dot, line, "", "", row);
}

// calmOf: nothing can be blocked right now: a practice day, or "only remind me" with no focus block or night
// lock on. Off-task is then amber everywhere (timeline and legend too), never red.
const calmOf = (s) => !!s && (!!s.watchOnly || (s.mode === "remind" && !s.blocking));
// timelineHtml: the day as one bar, with 2-hour ticks, a "now" caret (today) and every colour in the legend.
function timelineHtml(segs, opt) {
  opt = opt || {};
  segs = (segs || []).filter((g) => g && g.s && g.e && new Date(g.e) > new Date(g.s));
  if (!segs.length) return `<div class="timeline"></div><p class="meta" style="margin-top:8px">Nothing recorded yet.</p>`;
  const start = new Date(segs[0].s).getTime();
  let end = Math.max(...segs.map((g) => new Date(g.e).getTime()));
  if (opt.now && opt.now > end && opt.now - end < 30 * 60000) end = opt.now;
  const span = Math.max(1, end - start);
  const pos = (t) => ((t - start) / span) * 100;
  let bars = "";
  for (const g of segs) {
    const a = new Date(g.s).getTime(), b = new Date(g.e).getTime();
    const w = pos(b) - pos(a);
    if (!(w > 0)) continue;
    const lbl = g.self ? SELF : g.l ? showName(g.l, dispOf(g)) : "";
    bars += `<i class="b-${esc(g.b)}${g.self && g.b === "study" ? " self" : ""}" style="left:${pos(a).toFixed(3)}%;width:${Math.max(w, 0.15).toFixed(3)}%" title="${esc(fmtClock(g.s) + " to " + fmtClock(g.e) + ": " + bucketName(g.b) + (lbl ? ", " + lbl : ""))}"></i>`;
  }
  // Ticks every 2 hours on even hours, kept clear of the two ends.
  const ticks = [`<span class="first" style="left:0">${esc(fmtClock(new Date(start)))}</span>`];
  const t0 = new Date(start);
  t0.setMinutes(0, 0, 0);
  t0.setHours(t0.getHours() + 1);
  if (t0.getHours() % 2) t0.setHours(t0.getHours() + 1);
  for (let t = t0.getTime(); t < end; t += 2 * 3600000) {
    const p = pos(t);
    if (p > 9 && p < 91) ticks.push(`<span style="left:${p.toFixed(2)}%">${esc(fmtHour(new Date(t).getHours()))}</span>`);
  }
  ticks.push(`<span class="last" style="left:100%">${opt.now && end === opt.now ? "now" : esc(fmtClock(new Date(end)))}</span>`);
  const caret = opt.now && opt.now <= end && opt.now >= start ? `<span class="caret" style="left:${pos(opt.now).toFixed(2)}%" aria-hidden="true"></span>` : "";
  return `<div class="tl-wrap"><div class="timeline" role="img" aria-label="${esc("Timeline from " + fmtClock(new Date(start)) + " to " + fmtClock(new Date(end)))}">${bars}</div>${caret}</div><div class="tl-ticks" aria-hidden="true">${ticks.join("")}</div>`;
}
// legendHtml: every colour the bar can show, with its time. ms: bucket times; x: { studyMin, usedMin, selfMs,
// faultMs, hasOff }. With usedMin, off-task and not tracked are offParts of it, so they add up to the hero.
// legendMins: the minutes the legend shows for each bucket (the one source the rows below it add up to).
function legendMins(ms, x) {
  ms = ms || {};
  x = x || {};
  const p = num(x.usedMin) !== null ? offParts(ms, x.usedMin) : null;
  const out = {};
  for (const [b] of BUCKETS) {
    let min = floorMin(ms[b]);
    if (b === "study" && num(x.studyMin) !== null) min = x.studyMin;
    if (p && b === "offtask") min = p.off;
    if (p && b === "untracked") min = p.unt;
    out[b] = { min, ms: Math.max(0, Number(ms[b]) || 0) };
  }
  // Offline study is part of study but not a site or program: a table of sites alone leaves it out.
  out.study.selfMs = Math.max(0, Number(x.selfMs) || 0);
  return out;
}
function legendHtml(ms, x) {
  ms = ms || {};
  x = x || {};
  const parts = [];
  const mins = legendMins(ms, x);
  // A bucket with time below a minute says "under 1 min", never "0 min" beside a sliver of colour.
  const val = (min, raw) => (min === 0 && raw > 0 ? "under 1 min" : fmtMin(min));
  for (const [b, name] of BUCKETS) {
    if (b !== "study" && b !== "offtask" && !(ms[b] > 0)) continue;
    const min = mins[b].min;
    const v = val(min, ms[b] || 0);
    // Offline study is part of study, drawn a lighter green on the bar: its own swatch inside the study entry.
    const self = b === "study" && floorMin(x.selfMs) > 0 ? ` <span class="tail">· <i class="sw b-study self"></i>${esc(fmtMs(x.selfMs))} offline</span>` : "";
    const tip = b === "untracked" ? ` title="${esc(NOT_TRACKED_WHY)}"` : "";
    parts.push(`<span${tip}><i class="sw b-${b}"></i>${name} <b>${esc(v)}</b>${self}</span>`);
  }
  if (x.faultMs > 0 || x.hasOff) {
    const t = floorMin(x.faultMs) > 0 ? ` <b>${esc(fmtMs(x.faultMs))}</b>` : x.faultMs > 0 ? ` <b>under 1 min</b>` : "";
    parts.push(`<span title="${esc(SG_OFF_WHY)}"><i class="sw b-off"></i>Study Guard was off${t} <span class="tail">· not charged</span></span>`);
  }
  return `<div class="legend">${parts.join("")}</div>`;
}

// itemMins: each site, program and file's minutes as the review table shows them (siteGroups), by bucket and
// name, so Where time went says the same number for it. null while the review rows haven't come.
function itemMins(groups) {
  if (!groups) return null;
  const m = new Map();
  for (const x of groups) {
    if (num(x.min) === null || x.kind === "more" || x.kind === "other") continue;
    for (const n of [x.name, x.display]) if (n) m.set(x.bucket + "|" + normName(n), x.min);
  }
  return m;
}
function listHtml(items, key, kind, mins) {
  items = (items || []).filter((i) => i && i.ms > 0);
  const bucket = key === "off" ? "offtask" : "study";
  const timeOf = (i) => {
    const m = key !== "subjects" && mins ? mins.get(bucket + "|" + normName(i.label)) ?? mins.get(bucket + "|" + normName(dispOf(i))) : undefined;
    return m === undefined ? fmtSmall(i.ms) : m === 0 ? "under 1 min" : fmtMin(m);
  };
  if (!items.length) return `<p class="empty">${kind === "offtask" ? "No off-task time today." : "Nothing yet today."}</p>`;
  const max = Math.max(...items.map((i) => i.ms));
  const open = showAll[key];
  const shown = open ? items : items.slice(0, 5);
  const name = (i) => (key === "subjects" ? cleanLabel(i.label) : showName(i.label, dispOf(i)));
  const rows = shown.map((i) => `<li><div class="l"><span>${esc(name(i))}</span><b>${esc(timeOf(i))}</b></div><div class="prop ${kind || ""}"><i style="width:${((i.ms / max) * 100).toFixed(1)}%"></i></div></li>`).join("");
  const more = items.length > 5 ? `<button class="tertiary small more" data-act="showAll" data-list="${key}" data-key="more-${key}">${open ? "Show fewer" : `Show all ${items.length}`}</button>` : "";
  return `<ul class="rows">${rows}</ul>${more}`;
}

// The first day: one "Getting started" card says what a practice day is, once.
function startedHtml(s) {
  const ext = !!s.extConnected;
  const start = dayStartTxt(s);
  return `<section class="card" aria-labelledby="gsT"><div class="sec-head"><h2 class="card-title" id="gsT">Getting started</h2><span class="pill warn">Practice day</span></div>
    <p class="muted">Use your laptop as usual today, so Study Guard learns your day. Nothing is blocked yet.</p>
    <ol class="steps">
      <li><span class="nc ${ext ? "done" : ""}">${ext ? icon("tick", "") : "1"}</span><div class="txt"><b>Connect the Chrome extension</b><span class="meta">${ext ? "Connected. Study Guard sees which site is in front." : "Until it's connected, all time in Chrome counts as off-task."}</span></div>${ext ? "" : `<a class="btn primary small" href="#setup" data-key="gsExt">Connect Chrome</a>`}</li>
      <li><span class="nc">2</span><div class="txt"><b>Check today's sites tonight</b><span class="meta">Mark anything counted the wrong way in Review your day, below. Marks today are free; from tomorrow you get ${MARKS_A_DAY} a day.</span></div></li>
      <li><span class="nc">3</span><div class="txt"><b>Blocking starts at ${esc(start)}</b><span class="meta">Then off-task time over ${esc(String(nums(s).limitMin))} min a day is blocked.</span></div><button class="small" data-act="enforceNow" data-key="enforceNow">Start blocking now</button></li>
    </ol></section>`;
}

// pendingChips: what changes tomorrow, as "Off-task limit 30 → 45 min".
function pendingChips(s) {
  const a = s.settings || {}, b = s.pending || {};
  const out = [];
  const ch = (k, name, f) => { if (b[k] !== undefined && JSON.stringify(a[k]) !== JSON.stringify(b[k])) out.push([name, f(a[k]), f(b[k])]); };
  const minF = (v) => v + " min";
  ch("limitMin", "Off-task limit", minF);
  ch("mode", "When used up", (v) => (v === "block" ? "block" : "remind"));
  ch("passesPerDay", "Passes", String);
  ch("passMin", "Pass length", minF);
  ch("passWaitSec", "Pass wait", (v) => v + " s");
  ch("studyGoalMin", "Goal", fmtGoal);
  ch("dayEndMin", "Day ends", fmtClockMin);
  ch("focusMin", "Focus block", minF);
  ch("idleMin", "Away after", minF);
  ch("offlineEnabled", SELF, (v) => (v ? "on" : "off"));
  ch("nightEnabled", "Night lock", (v) => (v ? "on" : "off"));
  ch("earnedEnabled", "Earned time", (v) => (v ? "on" : "off"));
  ch("anyPdfStudy", "Any PDF as study", (v) => (v ? "on" : "off"));
  if (b.pdfNameStudy !== undefined && (a.pdfNameStudy !== false) !== (b.pdfNameStudy !== false)) out.push(["PDFs named after a subject", a.pdfNameStudy !== false ? "on" : "off", b.pdfNameStudy !== false ? "on" : "off"]);
  if (JSON.stringify(a.studyFolders || []) !== JSON.stringify(b.studyFolders || [])) out.push(["Study folders", "", "changed"]);
  const old = new Map((a.rules || []).map((r) => [r.kind + "|" + r.pattern, r]));
  for (const r of b.rules || []) {
    const o = old.get(r.kind + "|" + r.pattern);
    const cat = (x) => (x && x.enabled ? CAT[x.cat] || x.cat : "off");
    if (!o || cat(o) !== cat(r)) out.push([ruleName(r), "", cat(r)]);
    else if ((o.capMin || 0) !== (r.capMin || 0)) out.push([ruleName(r), capText(o), capText(r)]);
  }
  const shown = out.slice(0, 6).map(([n, x, y]) => `<span class="chip">${esc(n)}${x ? ` ${esc(x)} <span class="arrow">→</span>` : " <span class=\"arrow\">→</span>"} ${esc(y)}</span>`).join("");
  return shown + (out.length > 6 ? `<span class="chip">${out.length - 6} more</span>` : "");
}

function noticesHtml(s) {
  const out = [];
  if (!s.watchOnly && !s.extConnected) out.push(`<div class="notice warn">${icon("alert")}<div class="txt"><b>${s.extEverSeen ? "The Chrome extension isn't connected." : "Connect the Chrome extension."}</b> <span class="muted">Until it is, time in Chrome counts as off-task.</span></div><a class="btn small" href="#setup" data-key="extFix">Fix it</a></div>`);
  if (s.pending) out.push(`<div class="notice">${icon("info")}<div class="txt"><b>From tomorrow, ${esc(dayStartTxt(s))}</b> <span class="muted">Looser changes wait a day.</span><div class="chips">${pendingChips(s)}</div></div><button class="small" data-act="cancelPending" data-key="cancelPending">Cancel tomorrow's changes</button></div>`);
  if (s.clockChanges > 0) out.push(`<div class="notice">${icon("info")}<div class="txt">The laptop clock was changed ${esc(plural(s.clockChanges, "time", "times"))} today. <span class="muted">Study Guard kept counting with the real time.</span></div></div>`);
  return out.join("");
}

function todayHtml(s) {
  s = s || {};
  const ms = s.ms || {};
  const n = nums(s);
  const parts = [];
  parts.push(stripHtml(stateOf(s)));
  parts.push(noticesHtml(s));
  if (s.watchOnly) parts.push(startedHtml(s));
  parts.push(heroHtml(s));
  parts.push(nowHtml(s));
  const hasOff = (s.timeline || []).some((g) => g.b === "off");
  parts.push(`<section class="card" aria-labelledby="tlT"><div class="sec-head"><h2 class="sec-title" id="tlT">Today</h2></div>
    ${timelineHtml(s.timeline, { now: nowAt() })}
    ${legendHtml(ms, { studyMin: n.studyMin, usedMin: n.usedMin, selfMs: s.selfMs, faultMs: s.faultMs, hasOff })}</section>`);
  const groups = review === null ? null : siteGroups([], review, true, legendMins(ms, { studyMin: n.studyMin, usedMin: n.usedMin, selfMs: s.selfMs }));
  const mins = itemMins(groups);
  if (s.watchOnly) {
    // Title, 8px, helper, 16px, the table's header: one rhythm with Record's "Is each one right?" (a past day, read-only: "Each site and program").
    parts.push(`<section class="card" aria-labelledby="rvT"><div class="review-head"><h2 class="sec-title" id="rvT">Review your day</h2>
      <p class="meta">Is each site counted the right way? What you mark applies at once today.</p></div>
      ${markMsg ? `<p class="notice review-msg" role="status">${esc(markMsg)}</p>` : ""}
      ${groups === null ? `<p class="empty">Loading…</p>` : siteTable(groups, true)}</section>`);
  }
  const tab = whereTab === "off" ? "off" : "study";
  parts.push(`<div class="cols">
    <section class="card" aria-labelledby="sbT"><div class="sec-head"><h2 class="sec-title" id="sbT">Subjects</h2></div>${listHtml(s.subjects, "subjects", "")}</section>
    <section class="card" aria-labelledby="wtT"><div class="sec-head"><h2 class="sec-title" id="wtT">Where time went</h2>
      <div class="seg" role="group" aria-label="Show"><button aria-pressed="${tab === "study"}" data-act="where" data-tab="study" data-key="whereS">Study</button><button aria-pressed="${tab === "off"}" data-act="where" data-tab="off" data-key="whereO">Off-task</button></div></div>
      ${tab === "off" ? listHtml(s.offTop, "off", "offtask", mins) : listHtml(s.studyTop, "study", "", mins)}</section></div>`);
  // Nothing can be blocked (a practice day, or remind mode): "calm" turns every off-task red (timeline,
  // legend, dots, pills, lists) into amber.
  return `<div class="stack${calmOf(s) ? " calm" : ""}">${parts.filter(Boolean).join("")}</div>`;
}

// todayKey: things that must show at once even while focus is in the page (the away prompt, a block, ...).
function todayKey(s) {
  s = s || {};
  return JSON.stringify([s.prompt && s.prompt.id, s.blocking, s.blockReason, !!s.offline, s.offline && s.offline.paused, s.offline && s.offline.checkShown, s.watchOnly, s.extConnected, !!s.pending, !!s.passUntil, !!s.focusUntil]);
}
// cmpOf: the page without its live numbers, so a ticking clock doesn't force a redraw.
const cmpOf = (html) => html.replace(/ data-at="\d+"/g, "").replace(/(<span data-tick="\w+">)[^<]*(<\/span>)/g, "$1$2");

// renderToday redraws Today only when something changed, and not while he is pressing or using a control.
function renderToday(force) {
  if (!snap) return showPlaceholder();
  const main = $("#main");
  const html = todayHtml(snap);
  const cmp = cmpOf(html);
  const key = todayKey(snap);
  if (!force && !placeholder) {
    if (cmp === lastTodayCmp) { syncTicks(html); return; }
    if (pointerDown || dialogOpen()) return;
    if (focusInMain() && key === lastTodayKey) return;
  }
  const a = document.activeElement;
  const fk = restoreKey || (a && main.contains(a) ? a.dataset.key : "");
  restoreKey = "";
  main.innerHTML = html;
  lastTodayCmp = cmp;
  lastTodayKey = key;
  placeholder = false;
  tickAll();
  if (fk) {
    const el = main.querySelector(`[data-key="${CSS.escape(fk)}"]`);
    if (el && !el.disabled) el.focus({ preventScroll: true });
  }
}
// syncTicks: the page is the same; move the live numbers to the newest anchors.
function syncTicks(html) {
  const ats = [...html.matchAll(/data-at="(\d+)"/g)].map((m) => m[1]);
  const els = document.querySelectorAll("[data-tick]");
  if (els.length === ats.length) els.forEach((el, i) => { el.dataset.at = ats[i]; });
}

// ---------- actions ----------
async function act(path, body, msg) {
  await api(path, body);
  if (msg) toast(msg);
  await refresh(true);
}

let askResolve = null;
function ask(title, text, okLabel, cancelFirst) {
  $("#askTitle").textContent = joinClock(title);
  $("#askText").textContent = joinClock(text);
  $("#askOk").textContent = okLabel;
  if (askResolve) askResolve(false);
  return new Promise((res) => {
    askResolve = res;
    $("#askDlg").showModal();
    (cancelFirst ? $("#askCancel") : $("#askOk")).focus();
  });
}
function askDone(v) {
  const r = askResolve;
  askResolve = null;
  if ($("#askDlg").open) $("#askDlg").close();
  if (r) r(v);
}
$("#askOk").onclick = () => askDone(true);
$("#askCancel").onclick = () => askDone(false);
$("#askDlg").addEventListener("close", () => askDone(false));

async function askFocus() {
  if (!snap) return;
  if (snap.focusUntil) { toast("A focus block is already running until " + fmtClock(snap.focusUntil) + "."); return; }
  const m = (snap.settings || {}).focusMin || 50;
  if (await ask(`Start a ${m}-min focus block?`, `For ${m} minutes, off-task sites and programs are blocked. It can't be stopped early, and passes don't work during it.`, `Start ${m} min`, true)) {
    await act("/api/focus", { min: m }, "Focus block started.");
  }
}

async function doMark(btn) {
  const host = btn.dataset.host;
  const study = btn.dataset.study === "1";
  let said;
  try {
    const r = await api("/api/mark", { host, study });
    said = (r && r.message) || "Saved.";
  } catch (e) {
    said = e.message;
  }
  markMsg = said;
  toast(said);
  await refresh(true);
  if (view === "check") {
    const y = window.scrollY;
    await renderCheck(viewArg);
    window.scrollTo(0, y);
    const again = $(`[data-key="${CSS.escape(btn.dataset.key)}"]`);
    if (again && !again.disabled) again.focus({ preventScroll: true });
  }
}

const ACTIONS = {
  enforceNow: async () => { if (await ask("Start blocking now?", "The practice day ends now and the off-task limit starts to apply. This can't be undone today.", "Start blocking", true)) await act("/api/enforce-now", {}, "Blocking is on."); },
  // "Yes" opens the subject chips in the question itself; "Count as Offline study" sends the answer.
  awayYes: () => { awayPick = snap.prompt.id; awaySubject = awaySubject || (snap.prompt && subjectList().includes(snap.prompt.subject) ? snap.prompt.subject : "") || defaultSubject(); restoreKey = "awaySub" + Math.max(0, subjectList().indexOf(awaySubject)); renderToday(true); },
  awayBack: () => { awayPick = 0; restoreKey = snap.prompt && snap.prompt.subject ? "st-awayYes-0" : "st-awayYes-1"; renderToday(true); },
  // "Yes" when the subject is known: recorded under it at once, as the native window does.
  awayYesSub: () => ACTIONS.awayYesGo(String(snap.prompt.subject || "").trim()),
  awayYesGo: async (known) => {
    const c = document.querySelector('input[name="awaySub"]:checked');
    const subject = (typeof known === "string" && known) || (c && c.value) || awaySubject || "General";
    // An engine that doesn't take a subject yet ignores it; the answer still counts.
    await act("/api/away", { id: snap.prompt.id, yes: true, subject }, `Counted as ${SELF} (${subject}).`);
    try { localStorage.setItem("sg.subject", subject); } catch (e) { /* private window */ }
    awayPick = 0;
  },
  awayNo: () => act("/api/away", { id: snap.prompt.id, yes: false }, "Counted as a break. Breaks don't use your off-task time."),
  offConfirm: () => act("/api/offline/confirm", {}, "Thanks. Study Guard will ask again in about an hour."),
  offPause: () => act("/api/offline/pause", { pause: !snap.offline.paused }),
  offStop: () => act("/api/offline/stop", {}, SELF + " stopped."),
  cancelPending: async () => {
    await act("/api/settings/cancel", {}, "Tomorrow's changes cancelled.");
    if (view !== "today") { dirty = false; draft = null; await render(); }
  },
  focus: askFocus,
  offline: () => openOffline(),
  pass: () => openPass(),
  mark: (b) => doMark(b),
  setupSave: () => saveSetup(),
  showAll: (b) => { showAll[b.dataset.list] = !showAll[b.dataset.list]; renderToday(true); },
  where: (b) => { whereTab = b.dataset.tab; renderToday(true); },
  recMode: (b) => { recMode = b.dataset.mode; return renderCheck(viewArg); },
};
$("#main").addEventListener("click", async (ev) => {
  const b = ev.target.closest("[data-act]");
  if (!b || !$("#main").contains(b) || b.disabled || b.getAttribute("aria-pressed") === "true") return;
  const fn = ACTIONS[b.dataset.act];
  if (!fn) return;
  ev.preventDefault();
  restoreKey = b.dataset.key || "";
  b.disabled = true;
  try { await fn(b); } catch (e) { toast(e.message); } finally { if (b.isConnected) b.disabled = false; }
});

$("#main").addEventListener("change", (ev) => { if (ev.target && ev.target.name === "awaySub") awaySubject = ev.target.value; });

function bind(sel, fn) {
  const el = $(sel);
  if (el) el.onclick = async () => { try { await fn(); } catch (e) { toast(e.message); } };
}

// ---------- Pass ----------
let passTimer = null;
async function openPass() {
  const d = $("#passDlg");
  const set = snap.settings || {};
  $("#passErr").textContent = "";
  $("#passInput").value = "";
  $("#passSentence").textContent = snap.sentence;
  $("#passInfo").textContent = `A pass opens off-task sites and programs for ${set.passMin} minutes. You have ${nums(snap).passes} left today. Off-task time keeps counting.`;
  let r;
  try { r = await api("/api/pass/request", {}); } catch (e) { toast(e.message); return; }
  d.showModal();
  const ready = new Date(r.readyAt).getTime();
  const offset = Date.now() - nowAt(); // our clock vs Study Guard's
  clearInterval(passTimer);
  const tick = () => {
    const left = Math.ceil((ready - (Date.now() - offset)) / 1000);
    const ok = left <= 0;
    $("#passWaitLine").innerHTML = ok ? "Now type:" : `Wait <b id="passWait">${Math.max(0, left)}</b> seconds, then type:`;
    $("#passInput").disabled = !ok;
    $("#passOk").disabled = !ok;
    if (ok) { clearInterval(passTimer); $("#passInput").focus(); }
  };
  tick();
  passTimer = setInterval(tick, 250);
}
$("#passCancel").onclick = () => { clearInterval(passTimer); $("#passDlg").close(); };
$("#passDlg").addEventListener("close", () => clearInterval(passTimer));
$("#passInput").addEventListener("paste", (e) => e.preventDefault());
$("#passInput").addEventListener("drop", (e) => e.preventDefault());
$("#passOk").onclick = async () => {
  try {
    await api("/api/pass/confirm", { sentence: $("#passInput").value });
    $("#passDlg").close();
    toast("Pass open.");
    refresh(true);
  } catch (e) {
    $("#passErr").textContent = e.message;
  }
};

// ---------- Offline study ----------
function lastSubject() { try { return localStorage.getItem("sg.subject") || ""; } catch (e) { return ""; } }
// subjectList: the subjects to pick from (the keyword subjects, then General); defaultSubject: the last one
// picked, or today's top subject.
function subjectList() {
  const subs = Object.keys(((snap || {}).settings || {}).keywords || {});
  return subs.includes("General") ? subs : subs.concat(["General"]);
}
function defaultSubject() {
  const subs = subjectList();
  const top = ((snap || {}).subjects || []).map((x) => x.label).find((l) => subs.includes(l));
  return subs.includes(lastSubject()) ? lastSubject() : top || subs[0];
}
function openOffline() {
  if (!snap) return;
  if (snap.offline) { toast(SELF + " is already running."); return; }
  if (!(snap.settings || {}).offlineEnabled) { toast(SELF + " is turned off on Rules."); return; }
  const subs = subjectList();
  const pick = defaultSubject();
  $("#offSubject").innerHTML = `<legend>Subject</legend>` + subs.map((x, i) => `<label><input type="radio" name="offSub" value="${esc(x)}" id="offSub${i}" ${x === pick ? "checked" : ""}><span>${icon("tick", "")}${esc(x)}</span></label>`).join("");
  $("#offErr").textContent = "";
  $("#offDlg").classList.remove("kb");
  $("#offDlg").showModal();
  const c = document.querySelector('input[name="offSub"]:checked');
  if (c) c.focus();
}
$("#offCancel").onclick = () => $("#offDlg").close();
$("#offDlg").addEventListener("keydown", (e) => { if (/^(Tab|Arrow)/.test(e.key)) $("#offDlg").classList.add("kb"); });
$("#offStart").onclick = async () => {
  const c = document.querySelector('input[name="offSub"]:checked');
  const subject = c ? c.value : "General";
  try {
    await api("/api/offline/start", { subject });
    try { localStorage.setItem("sg.subject", subject); } catch (e) { /* private window */ }
    $("#offDlg").close();
    refresh(true);
  } catch (e) { $("#offErr").textContent = e.message; }
};

// ---------- Week ----------
// weekStats: the week in numbers. Today is still running, so it adds to the total but not to the average or
// the within-the-limit count: those count full days only (done). Once today reaches the goal it can't un-reach
// it, so from then it joins the goal-met count and may be the best day.
function weekStats(days, s) {
  s = s || snap || {};
  const n = nums(s);
  const rows = (days || []).map((d) => {
    const today = d.day === s.day;
    const has = !!d.saved || today;
    const study = today ? n.studyMin : studyOfDay(d);
    const off = today ? n.usedMin : offOfDay(d);
    const goal = d.goalMin || n.goalMin;
    const limit = d.limitMin || n.limitMin;
    return { d, today, has, done: has && !today, study, off, goal, limit, met: has && goal > 0 && study >= goal, under: has && off <= limit };
  });
  const had = rows.filter((r) => r.has);
  const done = rows.filter((r) => r.done);
  const total = had.reduce((a, r) => a + r.study, 0);
  const doneTotal = done.reduce((a, r) => a + r.study, 0);
  const todayRow = rows.find((r) => r.today && r.met);
  const best = done.concat(todayRow ? [todayRow] : []).reduce((b, r) => (!b || r.study > b.study ? r : b), null);
  // Streaks run back from the last full day; today joins the goal streak once it reached the goal.
  let end = rows.length - 1;
  if (end >= 0 && rows[end].today) end--;
  let underRow = 0;
  for (let i = end; i >= 0 && rows[i].done && rows[i].under; i--) underRow++;
  let goalRow = rows.length && rows[rows.length - 1].today && rows[rows.length - 1].met ? 1 : 0;
  for (let i = end; i >= 0 && rows[i].done && rows[i].met; i--) goalRow++;
  return { rows, total, avg: done.length ? Math.floor(doneTotal / done.length) : 0, daysWith: had.length, daysDone: done.length,
    goalMet: done.filter((r) => r.met).length + (todayRow ? 1 : 0), todayMet: !!todayRow, under: done.filter((r) => r.under).length, best, underRow, goalRow };
}

// GOAL_TICK: the goal check, a 12px glyph in --study-text (drawn edge to edge, unlike the 20px icons).
const GOAL_TICK = '<svg class="gtick" viewBox="0 0 12 12" aria-hidden="true"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M1.5 6.4 4.6 9.5 10.5 2.6"/></svg>';
// trendText: the daily average against the 7 days before ("45 min more a day than the week before").
function trendText(st, prev) {
  if (!prev || !prev.daysDone || !st.daysDone) return "";
  const d = st.avg - prev.avg;
  if (d === 0) return "Same as the week before";
  return `${fmtMin(Math.abs(d))} ${d > 0 ? "more" : "less"} a day than the week before`;
}

function weekHtml(days, s, prevDays) {
  s = s || snap || {};
  const n = nums(s);
  const st = weekStats(days, s);
  const prev = prevDays && prevDays.length ? weekStats(prevDays, s) : null;
  const trend = trendText(st, prev);
  const goal = n.goalMin || 720;
  const maxStudy = Math.max(60, ...st.rows.filter((r) => r.has).map((r) => r.study));
  // y-max: the goal or the tallest bar, whichever is higher, plus 5%. Bar numbers sit in the chart's top margin.
  const top = Math.max(goal, maxStudy) * 1.05;
  const y = (m) => (m / top) * 100;
  let grid = "";
  for (let g = 240; g < top; g += 240) if (Math.abs(g - goal) > 60) grid += `<div class="grid" style="bottom:${y(g).toFixed(2)}%"><span>${g / 60}h</span></div>`;
  grid += `<div class="grid" style="bottom:0"><span>0</span></div>`;
  // The goal is labelled on the axis, so no label can sit on a bar's number.
  const goalLine = `<div class="goal" style="bottom:${y(goal).toFixed(2)}%"><span>${esc(fmtGoal(goal))}</span></div>`;
  const cols = st.rows.map((r) => {
    const h = r.has ? y(r.study) : 0;
    const name = r.today ? "Today so far" : fmtDay(r.d.day);
    const val = r.has ? `<span class="val">${r.met ? GOAL_TICK : ""}${esc(fmtMin(r.study))}</span>` : `<span class="val none">—</span>`;
    // Today: its label is in accent, with a 4px accent dot under the bar (never a ring, which reads as focus).
    return `<div class="col${r.today ? " today" : ""}">${val}${r.has ? `<div class="bar" style="height:${h.toFixed(2)}%" title="${esc(name + ": " + fmtMin(r.study) + " study")}"></div>` : ""}${r.today ? `<i class="today-dot" aria-hidden="true"></i>` : ""}</div>`;
  }).join("");
  const labels = st.rows.map((r) => {
    const dd = dayDate(r.d.day);
    // A practice day blocks nothing: its off-task time "would have counted", as in the table below.
    const practice = (r.today && s.watchOnly) || r.d.watchOnly === true;
    const off = !r.has ? "&nbsp;" : practice ? `<span>${esc(fmtMin(r.off))} would count</span>` : `<span class="${r.under || r.today ? "" : "over"}">${esc(fmtMin(r.off))} off-task</span>`;
    return `<div class="${r.today ? "today" : ""}"><b>${r.today ? "Today" : dd ? WD[dd.getDay()] : ""}</b>${dd ? dd.getDate() + " " + MO[dd.getMonth()] : ""}<br>${off}</div>`;
  }).join("");
  const dd = () => `of ${st.daysDone} full ${st.daysDone === 1 ? "day" : "days"}`;
  // No full day yet: no numbers that would only describe a few minutes of today.
  const tiles = st.daysDone ? `<section class="card stats" aria-label="This week">
    <div><div class="sec-title">This week</div><div class="v">${esc(fmtMin(st.total))}</div><div class="meta">With today so far</div></div>
    <div><div class="sec-title">Daily average</div><div class="v">${esc(fmtMin(st.avg))}</div>${trend ? `<div class="meta trend ${st.avg >= prev.avg ? "up" : "down"}">${esc(trend)}</div>` : `<div class="meta">Full days only</div>`}</div>
    <div><div class="sec-title">Goal met</div><div class="v">${st.goalMet}<small>${dd()}${st.todayMet ? " and today" : ""}</small></div></div>
    <div><div class="sec-title">Within the off-task limit</div><div class="v">${st.under}<small>${dd()}</small></div></div></section>` : "";
  const foot = [];
  if (st.best && st.best.study > 0 && st.daysDone > 1) foot.push(`Best day: <b>${st.best.today ? "Today" : esc(fmtDay(st.best.d.day))}, ${esc(fmtMin(st.best.study))}</b>`);
  if (st.goalRow >= 2) foot.push(`Goal streak: <b>${st.goalRow} days</b>`);
  if (st.underRow >= 2) foot.push(`Within the off-task limit: <b>${st.underRow} days in a row</b>`);
  const anyMet = st.rows.some((r) => r.met);
  const anyPass = st.rows.some((r) => r.d.passes > 0);
  // Days with no record next to each other share one row ("Wed 9 Dec to Sat 12 Dec").
  const runs = [];
  for (const r of st.rows.slice().reverse()) {
    const last = runs[runs.length - 1];
    if (!r.has && last && !last.has) last.first = r; else runs.push(r.has ? r : { has: false, d: r.d, first: r });
  }
  const remind = s.mode !== "block";
  const trs = runs.map((r) => {
    if (!r.has) {
      const when = r.first.d.day === r.d.day ? fmtDay(r.d.day) : fmtDay(r.first.d.day) + " to " + fmtDay(r.d.day);
      return `<tr><td class="num">${esc(when)}</td><td class="r muted" colspan="${anyPass ? 4 : 3}">No record</td><td class="tops"></td><td class="go"></td></tr>`;
    }
    const subj = (r.d.subjects || []).slice(0, 3).map((x) => esc(cleanLabel(x.label))).join(", ");
    const self = r.d.selfMs > 0 ? `<span class="why">${esc(fmtMs(r.d.selfMs))} offline</span>` : "";
    // A practice day blocks nothing: its off-task time "would have counted", never "0 / 30 min".
    // Today over the limit in remind mode is amber: nothing is blocked.
    const offCell = (r.today && s.watchOnly) || r.d.watchOnly === true
      ? `<td class="r num">${esc(fmtMin(r.off))} <span class="muted">would have counted</span></td>`
      : r.today && !r.under && remind
        ? `<td class="r num over remind" title="Over the limit. Nothing is blocked: reminders only.">${esc(r.off)} / ${esc(r.limit)} min</td>`
        : `<td class="r num${r.under ? "" : " over"}">${esc(r.off)} / ${esc(r.limit)} min</td>`;
    return `<tr class="link" data-href="#check/${esc(r.today ? "" : r.d.day)}"><td><a href="#check/${esc(r.today ? "" : r.d.day)}">${r.today ? "Today" : esc(fmtDay(r.d.day))}</a></td><td class="r num">${esc(fmtMin(r.study))}${self}</td>${offCell}<td class="r num">${esc(fmtMs((r.d.ms || {}).away || 0))}</td>${anyPass ? `<td class="r num">${r.d.passes || 0}</td>` : ""}<td class="tops muted">${subj}</td><td class="go" aria-hidden="true">›</td></tr>`;
  }).join("");
  return `<div class="stack${s.watchOnly ? " calm" : ""}">
    <div class="page-head"><h1 class="page-title">Week</h1><span class="meta">Last 7 days</span></div>
    ${tiles}
    <section class="card" aria-labelledby="chT"><div class="sec-head"><h2 class="sec-title" id="chT">Study each day</h2></div>
      ${st.daysDone ? "" : `<p class="muted">Each day adds a bar. The week's numbers start once your first full day ends, at ${esc(dayStartTxt(s))}.</p>`}
      <div class="chart" role="img" aria-label="${esc("Study each day: " + st.rows.map((r) => fmtDay(r.d.day) + " " + (r.has ? fmtMin(r.study) : "no record")).join(", "))}">${grid}${goalLine}<div class="bars">${cols}</div></div>
      <div class="days" aria-hidden="true">${labels}</div>
      <div class="chart-foot meta"><span class="key"><i class="k-bar"></i>Study</span><span class="key"><i class="k-goal"></i>${esc(fmtGoal(goal))} goal</span>${anyMet ? `<span class="key">${GOAL_TICK}Goal reached</span>` : ""}${foot.map((f) => `<span>${f}</span>`).join("")}</div></section>
    <section class="card" aria-labelledby="tbT"><div class="sec-head"><h2 class="sec-title" id="tbT">Day by day</h2><span class="meta">Open a day to check its record</span></div>
      <div class="tbl-wrap"><table class="week-tbl"><thead><tr><th scope="col">Day</th><th scope="col" class="r">Study</th><th scope="col" class="r">Off-task</th><th scope="col" class="r">Away</th>${anyPass ? `<th scope="col" class="r">Passes</th>` : ""}<th scope="col" class="tops">Top subjects</th><th class="go"><span class="sr">Open</span></th></tr></thead><tbody>${trs}</tbody></table></div></section></div>`;
}

async function renderWeek() {
  const all = (await api("/api/week?n=14")) || [];
  const days = all.slice(-7);
  week = { day: snap.day, at: Date.now(), days };
  $("#main").innerHTML = weekHtml(days, snap, all.length > 7 ? all.slice(0, all.length - 7) : null);
  placeholder = false;
}
$("#main").addEventListener("click", (ev) => {
  const tr = ev.target.closest("tr[data-href]");
  if (tr && !ev.target.closest("a,button")) location.hash = tr.dataset.href;
});

// ---------- Record ----------
const normName = (x) => cleanLabel(x).toLowerCase().replace(/^www\./, "").replace(/\.exe$/, "");
function isSiteName(n) {
  n = String(n || "");
  if (!/^[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(n)) return false;
  const last = n.slice(n.lastIndexOf(".") + 1).toLowerCase();
  return !["pdf", "exe", "txt", "doc", "docx", "ppt", "pptx", "xls", "xlsx", "html", "htm", "epub", "djvu", "png", "jpg", "jpeg", "mp4", "mkv", "md", "lnk", "zip"].includes(last);
}
// whyOf: why a stretch was counted the way it was. One reason per item everywhere: the engine's own words
// (its `why`), shown as given with only a capital first letter, on Today and on Record alike. The plain
// rules below are only for records from an engine that gave no reason. "Not tracked" keeps the app's one
// sentence for it (it counts toward the limit, unlike "Study Guard was off").
const capFirst = (w) => { w = String(w || "").trim(); return w ? w.charAt(0).toUpperCase() + w.slice(1) : ""; };
function whyOf(g, s) {
  if (g.b === "untracked") return NOT_TRACKED_WHY;
  if (g.w) return capFirst(g.w);
  const idle = ((s || snap || {}).settings || {}).idleMin || 5;
  if (g.self) return "Your own report: you said you were studying";
  switch (g.b) {
    case "study": return g.sub && cleanLabel(g.sub) !== cleanLabel(g.l) ? `On your study list (${cleanLabel(g.sub)})` : "On your study list";
    case "offtask": return "Not on your study list";
    case "essential": return "Essential: counts as neither study nor off-task";
    case "away": return `No keyboard or mouse for ${idle} min`;
    case "off": return SG_OFF_WHY;
  }
  return "";
}
// noStudyMark: sites "This is study" must not be offered for (the engine's list, or sites on the off-task list).
function noStudyMark(name, s) {
  s = s || snap || {};
  const n = normName(name);
  if (Array.isArray(s.noStudyMark)) return s.noStudyMark.some((x) => normName(x) === n);
  return ((s.settings || {}).rules || []).some((r) => {
    if (!r.enabled || r.cat !== "offtask" || r.kind !== "site") return false;
    const m = /^(\*\.)?([^/*]+)\/\*$/.exec(String(r.pattern || "").trim().toLowerCase());
    if (!m) return false;
    return n === m[2] || n.endsWith("." + m[2]);
  });
}
// isFileName: a document's name ("Polity notes.pdf"), not a site and not a program.
const isFileName = (n) => /\.(pdf|epub|djvu|txt|docx?|pptx?|xlsx?|md|html?)$/i.test(String(n || "").trim()) && !isSiteName(n);
// siteGroups: the day by site, program or file: time, how it counted, why, and its stretches. On today, the
// review rows (rv) give the sites, programs and files with their exact time, the engine's reason and whether
// "Study" may be offered; the stretches attach to them, and everything else (away, offline study, not
// tracked) is added from the stretches, so the rows add up to the day's summary.
//
// One number per item everywhere: a named site, program or file shows its own time, the same number on
// Record and in Today's lists (itemMins), and minutes are never moved from one item to another. tot
// (legendMins of the same day) only settles true sub-minute rounding: when the rows fall short of the legend
// above them, the minutes missing go one each to the rows with the largest leftover seconds, so the rows add
// up to it. There is no made-up row: the engine lists every item (and one "N more items" row a bucket past its limit).
function siteGroups(segs, rv, today, tot) {
  segs = (segs || []).filter((g) => g.b !== "off");
  const groups = [];
  const find = (name, b) => groups.find((x) => x.kind !== "more" && normName(x.name) === normName(name) && x.bucket === b);
  for (const r of rv || []) {
    // A row that is neither a site, a program nor a file (Chrome while the extension isn't connected) can't be marked.
    const kind = ["site", "app", "file", "ours", "more"].includes(r.kind) ? r.kind : "browser";
    const ms = num(r.ms) !== null ? Math.max(0, r.ms) : (r.seconds || 0) * 1000;
    groups.push({ name: kind === "more" ? dispOf(r) || plural(r.count || 0, "more item", "more items") : r.name, display: dispOf(r), kind, bucket: r.bucket, ms, marked: !!r.marked,
      canMark: typeof r.canMarkStudy === "boolean" ? r.canMarkStudy : undefined, w: typeof r.why === "string" ? r.why : "", count: r.count || 0, segs: [] });
  }
  for (const g of segs) {
    const name = g.self ? SELF : g.b === "untracked" || g.b === "away" ? bucketName(g.b) : cleanLabel(g.l) || bucketName(g.b);
    let x = find(name, g.b);
    if (!x) {
      const other = g.self || g.b === "away" || g.b === "untracked";
      x = { name, display: dispOf(g), kind: other ? "other" : isSiteName(name) ? "site" : isFileName(name) ? "file" : "app", bucket: g.b, ms: 0, segs: [], self: !!g.self, sum: true };
      groups.push(x);
    }
    x.segs.push(g);
    if (x.sum) x.ms += Math.max(0, new Date(g.e) - new Date(g.s));
  }
  // The same site can count two ways (claude.ai: study pages and chat): say which row is which.
  for (const x of groups) {
    if (x.kind === "other" || x.kind === "more") continue;
    const twin = groups.some((y) => y !== x && y.kind !== "other" && y.kind !== "more" && normName(y.name) === normName(x.name));
    if (twin) x.part = x.bucket === "study" ? "study pages" : x.bucket === "essential" ? "essential pages" : "other pages";
  }
  for (const x of groups) {
    x.ours = x.kind !== "more" && ourOwn(x);
    // The engine's reason, as given: the row's own (today), else its latest stretch with one.
    let w = x.w || "";
    for (let i = x.segs.length - 1; !w && i >= 0; i--) if (x.segs[i].w) w = x.segs[i].w;
    if (w) { x.why = whyOf({ b: x.bucket, w }); continue; }
    // An engine that gave no reason: the plain rule behind the row.
    if (x.ours) x.why = OURS_WHY;
    else if (chromeOnly(x)) x.why = "The Chrome extension wasn't connected, so the page in front isn't known";
    else if (x.bucket === "offtask" && (x.kind === "site" || x.kind === "app") && !canStudy(x, snap)) x.why = "On your off-task list";
    else x.why = whyOf(x.segs[0] || { b: x.bucket, l: x.name, self: x.self }, snap);
  }
  const out = groups.filter((x) => x.ms > 0 || x.segs.length).sort((a, b) => (a.kind === "more") - (b.kind === "more") || b.ms - a.ms);
  if (tot) {
    for (const [b] of BUCKETS) {
      const rows = out.filter((x) => x.bucket === b);
      if (!rows.length || !tot[b]) continue;
      // Offline study with no row of its own (Today's review lists sites, programs and files) isn't owed to the rows.
      const skip = b === "study" && !rows.some((x) => x.self) ? tot[b].selfMs || 0 : 0;
      let need = Math.max(0, tot[b].min - floorMin(skip));
      for (const x of rows) { x.min = floorMin(x.ms); need -= x.min; }
      // Largest remainder over the rows' own leftover seconds, one minute at most each: a row shows its own
      // time, floored or rounded up, never minutes another item had. Minutes no row's leftover can explain
      // (time the rows don't cover) are given to no one.
      const cand = rows.filter((x) => x.ms % 60000 > 0).sort((p, q) => (q.ms % 60000) - (p.ms % 60000));
      for (let i = 0; i < cand.length && need > 0; i++, need--) cand[i].min++;
      // Rows over the legend (seconds counted twice at an edge): take back only minutes given just now.
      for (let i = cand.length - 1; i >= 0 && need < 0; i--) if (cand[i].min > floorMin(cand[i].ms)) { cand[i].min--; need++; }
    }
  }
  return out;
}
// ourOwn: Study Guard's own window (the engine's Chrome row "Study Guard", or the program studyguard.exe).
function ourOwn(x) {
  const n = normName(x && x.name);
  return (!!x && x.kind === "ours") || n === "study guard" || n === "studyguard" || (!!x && x.kind !== "site" && /^study guard$/i.test(String(x.display || "").trim()));
}
// rowTime: a row's minutes as shown (its share after rounding, when the rows were made to add up).
function rowTime(x) {
  if (num(x.min) === null) return fmtSmall(x.ms);
  return x.min === 0 && x.ms > 0 ? "under 1 min" : fmtMin(x.min);
}
// canStudy: may "Study" be offered for this row today? The engine says so on review rows (canMarkStudy);
// otherwise its noStudyMark list (or, from an older engine, the off-task rules) decides.
function canStudy(x, s) {
  if (x.bucket === "study") return false;
  if (typeof x.canMark === "boolean") return x.canMark;
  return !noStudyMark(x.name, s);
}
// chromeOnly: Chrome itself, not a site in it: the time Chrome had while the extension couldn't say which page
// was in front ("Chrome (other pages)", or the engine's "browser" row). Marking it would mark every page at
// once, so its mark is locked and the way out is connecting the extension.
function chromeOnly(x) {
  if (ourOwn(x)) return false;
  if (x.kind === "browser") return true;
  return x.kind === "app" && /^(google )?chrome(\.exe)?$/i.test(cleanLabel(x.name).replace(/\s*\(.*\)$/, ""));
}
// markCtl: Study / Not study for one site or program today, or why it can't change here.
// lockChip: how a row counts when it can't be changed here: a grey chip with a 12px lock, then where to
// change it (if anywhere). The same chip shape as the bucket chips, so the column reads as one list of chips.
function lockChip(how, title, link) {
  return `<span class="lock" title="${esc(title)}"><span class="pill locked">${icon("lock", "")}${esc(how)}</span>${link ? ` ${link}` : ""}</span>`;
}
function markCtl(x, key) {
  const s = snap || {};
  // Study Guard's own window is always Essential: nothing to change, nothing to connect.
  if (x.ours) return lockChip("Essential", "Study Guard's own window always counts as essential.", "");
  if (chromeOnly(x)) {
    const how = x.bucket === "offtask" ? "Off-task" : bucketName(x.bucket);
    return lockChip(how, "Chrome's pages can't be marked one by one until the extension is connected.", `<a href="#setup">Connect Chrome</a>`);
  }
  // A file counts by its folder or its name (Rules → PDF files); "N more items" stands for many rows.
  if (x.kind === "file") return lockChip(bucketName(x.bucket), "A file counts by its folder or its name. Change that on Rules.", `<a href="#rules/pdf">Change on Rules</a>`);
  if (x.kind === "more") return lockChip(bucketName(x.bucket), "Too many to list here. Record lists each one.", "");
  if (x.kind !== "site" && x.kind !== "app") return "";
  const mine = x.marked || (s.marked || []).includes(x.name);
  const study = x.bucket === "study" || mine;
  // Essential rows, and sites an off-task rule covers, change on Rules only: say how they count and where.
  if (!study && (x.bucket === "essential" || !canStudy(x, s))) {
    const how = x.bucket === "offtask" ? "Off-task" : bucketName(x.bucket);
    return lockChip(how, "\u201cStudy\u201d isn't offered for " + showName(x.name, x.display) + " here. Change it on Rules.", `<a href="#rules">Change on Rules</a>`);
  }
  const noMarks = !s.watchOnly && (s.marksLeft || 0) <= 0;
  const offOn = !study && x.bucket === "offtask";
  const studyDis = !study && noMarks;
  return `<div class="seg" role="group" aria-label="${esc("Is " + showName(x.name, x.display) + " study?")}">
    <button class="is-study" aria-pressed="${study}" data-act="mark" data-study="1" data-host="${esc(x.name)}" data-key="${esc(key)}-s" ${studyDis ? `disabled title="No marks left today"` : ""}>Study</button>
    <button class="is-off" aria-pressed="${offOn}" data-act="mark" data-study="0" data-host="${esc(x.name)}" data-key="${esc(key)}-n">Not study</button></div>`;
}
// siteTable: one row per site or program: its name and why, its time, and how it counts. Today that last
// column is the control that changes it; on a past day, or for away and offline study, a label.
function siteTable(groups, today) {
  if (!groups.length) return `<p class="empty">Nothing recorded yet.</p>`;
  const body = groups.map((x, i) => {
    const stretches = x.segs.length ? `<details class="stretch"><summary>${plural(x.segs.length, "stretch", "stretches")}</summary><ul>${x.segs.slice(0, 40).map((g) => `<li>${esc(fmtClock(g.s))} to ${esc(fmtClock(g.e))}, ${esc(fmtSmall(new Date(g.e) - new Date(g.s)))}</li>`).join("")}</ul></details>` : "";
    const mine = x.marked || ((snap || {}).marked || []).includes(x.name);
    const name = x.kind === "other" ? cleanLabel(x.name) : showName(x.name, x.display);
    const chip = `<span class="pill ${esc(x.bucket)}">${esc(bucketName(x.bucket))}</span>`;
    const how = x.ours ? markCtl(x) : today && x.kind !== "other" ? markCtl(x, "m" + i) || chip : chip;
    return `<tr><td class="name"><b>${esc(name)}</b>${x.part ? ` <span class="muted">(${esc(x.part)})</span>` : ""}${mine ? ` <span class="pill accent">Marked by you</span>` : ""}<span class="why">${esc(x.why)}</span>${stretches}</td>
      <td class="r num">${esc(rowTime(x))}</td>
      <td class="acts">${how}</td></tr>`;
  }).join("");
  return `<div class="tbl-wrap"><table class="site-tbl"><thead><tr><th scope="col">Site or program</th><th scope="col" class="r">Time</th><th scope="col" class="r">Counts as</th></tr></thead><tbody>${body}</tbody></table></div>`;
}
function timeTable(segs) {
  segs = (segs || []).filter((g) => g.b !== "off" && new Date(g.e) - new Date(g.s) >= 1000);
  if (!segs.length) return `<p class="empty">Nothing recorded yet.</p>`;
  const body = segs.slice(-400).reverse().map((g) => {
    const l = g.self ? SELF : g.l && g.b !== "untracked" && g.b !== "away" ? showName(g.l, dispOf(g)) : bucketName(g.b);
    const sub = g.sub && cleanLabel(g.sub) !== cleanLabel(g.l) ? ` <span class="muted">· ${esc(cleanLabel(g.sub))}</span>` : "";
    return `<tr><td class="num">${esc(fmtClock(g.s))} to ${esc(fmtClock(g.e))}</td><td class="r num">${esc(fmtSmall(new Date(g.e) - new Date(g.s)))}</td><td><span class="pill ${esc(g.b)}">${esc(bucketName(g.b))}</span></td><td>${esc(l)}${sub}<span class="why">${esc(whyOf(g))}</span></td></tr>`;
  }).join("");
  return `<div class="tbl-wrap"><table><thead><tr><th scope="col">When</th><th scope="col" class="r">How long</th><th scope="col">Counted as</th><th scope="col">What and why</th></tr></thead><tbody>${body}</tbody></table></div>`;
}

function recordHtml(d, rv, day, msg) {
  const s = snap || {};
  const today = day === s.day;
  d = d || {};
  const ms = d.ms || {};
  const segs = (d.segments || []).filter((g) => new Date(g.e) - new Date(g.s) >= 1000);
  const study = today ? nums(s).studyMin : floorMin(ms.study);
  const goal = d.goalMin || nums(s).goalMin;
  const limit = d.limitMin || nums(s).limitMin;
  const off = today ? nums(s).usedMin : floorMin((ms.offtask || 0) + (ms.untracked || 0));
  // Today over the limit with "only remind me" (or on a practice day): amber, and said plainly.
  const remindOver = today && off > limit && (s.watchOnly || s.mode !== "block");
  const goalTxt = goal ? (study >= goal ? `<span class="pill study">Goal met</span>` : today ? "" : `<span class="pill">Goal not met</span>`) : "";
  const chip = today ? (s.watchOnly ? `<span class="pill accent" title="${esc(`From tomorrow you get ${MARKS_A_DAY} a day.`)}">Marks are free today</span>` : `<span class="pill accent">${esc(plural(s.marksLeft || 0, "mark", "marks"))} left today</span>`) : "";
  const mode = recMode === "time" ? "time" : "site";
  const groups = siteGroups(segs, today ? rv : null, today, legendMins(ms, { studyMin: study, usedMin: off, selfMs: d.selfMs }));
  // Titles under a minute (a page seen in passing, or an address Chrome showed while loading) add nothing to read.
  const titles = (d.titles || []).filter((t) => (t.ms || 0) >= 60000).sort((a, b) => b.ms - a.ms).map((t) => `<li><div class="l"><span>${esc(t.t)} <span class="muted">· ${esc(t.l)}</span></span><b>${esc(fmtMs(t.ms))}</b></div></li>`).join("");
  const evs = (d.events || []).slice(-60).reverse().map(eventText).map((e) => `<li><span class="t">${esc(e.t)}</span><span>${esc(e.text)}</span></li>`).join("");
  const next = addDays(day, 1);
  // The day picker in the app's own words: "‹ Thu 17 Dec ›". The date field under the label only opens
  // the browser's calendar; it never shows its own "12/17/2026".
  const later = today ? `<button class="small nav-arrow" disabled aria-label="The day after (today is the latest)">›</button>` : `<a class="btn small nav-arrow" href="#check/${esc(next >= s.day ? "" : next)}" aria-label="The day after">›</a>`;
  return `<div class="stack${today && calmOf(s) ? " calm" : ""}">
    <div class="page-head"><h1 class="page-title">Record</h1>
      <div class="daynav"><a class="btn small nav-arrow" href="#check/${esc(addDays(day, -1))}" aria-label="The day before">‹</a><span class="daypick"><button class="small" id="dayBtn" aria-label="${esc("Pick a day. Showing " + fmtDay(day))}">${esc(fmtDay(day))}</button><input type="date" id="chkDay" tabindex="-1" aria-hidden="true" value="${esc(day)}" max="${esc(s.day || "")}"></span>${later}</div></div>
    <section class="card"><div class="sec-head"><div class="summary"><span>Studied <b>${esc(fmtMin(study))}</b>${goal ? ` of ${esc(fmtGoal(goal))}` : ""}</span><span>Off-task <b class="${off > limit ? (remindOver ? "over remind" : "over") : ""}">${esc(fmtMin(off))}</b> of ${esc(String(limit))} min${remindOver ? `, nothing is blocked` : ""}</span>${goalTxt}</div>${chip}</div>
      ${timelineHtml(segs, { now: today ? nowAt() : null })}
      ${legendHtml(ms, { studyMin: study, usedMin: off, selfMs: d.selfMs, faultMs: d.faultMs, hasOff: segs.some((g) => g.b === "off") })}</section>
    <section class="card" aria-labelledby="rcT"><div class="review-head"><h2 class="sec-title" id="rcT">${today ? "Is each one right?" : "Each site and program"}</h2>
      <div class="seg" role="group" aria-label="Show the record"><button aria-pressed="${mode === "site"}" data-act="recMode" data-mode="site" data-key="rmS">By site</button><button aria-pressed="${mode === "time"}" data-act="recMode" data-mode="time" data-key="rmT">By time</button></div>
      ${today && mode === "site" ? `<p class="meta">${s.watchOnly ? "What you mark applies at once today." : "\u201cStudy\u201d stops the charge for the rest of today and counts the site as study from tomorrow. \u201cNot study\u201d applies at once."}</p>` : ""}</div>
      ${msg ? `<p class="notice review-msg" role="status">${esc(msg)}</p>` : ""}
      ${mode === "site" ? siteTable(groups, today) : timeTable(segs)}
      ${today ? "" : `<p class="meta" style="margin-top:12px">Something wrong on a past day? Change the site on <a href="#rules">Rules</a>, or tell us on <a href="#help">Help</a>.</p>`}</section>
    ${titles ? `<section class="card" aria-labelledby="ptT"><div class="sec-head"><h2 class="sec-title" id="ptT">Page titles</h2><span class="meta">Claude pages and Gemini</span></div><ul class="rows">${titles}</ul></section>` : ""}
    ${evs ? `<section class="card" aria-labelledby="evT"><div class="sec-head"><h2 class="sec-title" id="evT">What happened</h2></div><ul class="events">${evs}</ul></section>` : ""}</div>`;
}

async function renderCheck(day, msg) {
  day = day || snap.day;
  const today = day === snap.day;
  const d = await api("/api/day?d=" + encodeURIComponent(day));
  let rv = null;
  if (today) { try { rv = await api("/api/review"); } catch (e) { rv = null; } }
  $("#main").innerHTML = recordHtml(d, rv, day, msg || "");
  placeholder = false;
  const inp = $("#chkDay");
  if (inp) inp.onchange = () => { if (inp.value) location.hash = "#check/" + (inp.value === snap.day ? "" : inp.value); };
  const btn = $("#dayBtn");
  if (btn && inp) btn.onclick = () => { try { inp.showPicker(); } catch (e) { inp.focus(); inp.click(); } };
}

// ---------- Rules (the old Study list and Settings) ----------
const SETTING_KEYS = ["limitMin", "mode", "passesPerDay", "passMin", "passWaitSec", "examName", "idleMin", "studyGoalMin", "dayEndMin", "focusMin", "offlineEnabled", "nightEnabled", "nightStartMin", "nightEndMin", "earnedEnabled", "earnedBaseMin", "earnedPerHourMin"];
const CAT = { study: "Study", essential: "Essential", offtask: "Off-task" };
const PAPERS = { thehindu: "The Hindu", indianexpress: "The Indian Express", bhaskar: "Dainik Bhaskar (Hindi)", patrika: "Rajasthan Patrika (Hindi)", jagran: "Dainik Jagran (Hindi)", amarujala: "Amar Ujala (Hindi)" };
function cloneSettings() { return JSON.parse(JSON.stringify(snap.pending || snap.settings)); }
// APP_NAMES: the engine's friendly program names (core/format.go friendlyNames, kept equal by ui_check.cjs),
// so a program rule reads "Calculator" with "calculatorapp.exe" under it.
const APP_NAMES = {
  "vlc": "VLC media player", "calculatorapp": "Calculator", "calculator": "Calculator", "calc": "Calculator", "win32calc": "Calculator",
  "notepad": "Notepad", "notepad++": "Notepad++", "explorer": "File Explorer", "msedge": "Microsoft Edge",
  "chrome": "Google Chrome", "firefox": "Firefox", "brave": "Brave", "opera": "Opera", "winword": "Word",
  "excel": "Excel", "powerpnt": "PowerPoint", "onenote": "OneNote", "outlook": "Outlook", "olk": "Outlook",
  "acrord32": "Adobe Acrobat", "acrobat": "Adobe Acrobat", "sumatrapdf": "SumatraPDF", "code": "Visual Studio Code",
  "devenv": "Visual Studio", "whatsapp": "WhatsApp", "whatsapp.root": "WhatsApp", "telegram": "Telegram",
  "spotify": "Spotify", "zoom": "Zoom", "ms-teams": "Microsoft Teams", "teams": "Microsoft Teams", "steam": "Steam",
  "steamwebhelper": "Steam", "discord": "Discord", "slack": "Slack", "netflix": "Netflix",
  "wmplayer": "Windows Media Player", "microsoft.media.player": "Media Player", "photos": "Photos",
  "microsoft.photos": "Photos", "mspaint": "Paint", "snippingtool": "Snipping Tool",
  "windowsterminal": "Windows Terminal", "cmd": "Command Prompt", "powershell": "PowerShell", "pwsh": "PowerShell",
  "taskmgr": "Task Manager", "systemsettings": "Settings", "applicationframehost": "Windows app",
  "searchhost": "Windows Search", "startmenuexperiencehost": "Start menu", "shellexperiencehost": "Windows",
  "lockapp": "Lock screen", "studyguard": "Study Guard", "epicgameslauncher": "Epic Games",
  "riotclientservices": "Riot Client", "minecraft": "Minecraft", "minecraftlauncher": "Minecraft",
  "robloxplayerbeta": "Roblox", "potplayermini64": "PotPlayer", "mpc-hc64": "MPC-HC", "obs64": "OBS Studio",
  "anki": "Anki", "obsidian": "Obsidian", "notion": "Notion", "kindle": "Kindle", "foxitpdfreader": "Foxit PDF Reader",
  "msaccess": "Access", "wordpad": "WordPad", "skype": "Skype", "microsoft.msn.weather": "Weather",
  "video.ui": "Movies & TV", "gamebar": "Xbox Game Bar", "xboxapp": "Xbox", "xbox": "Xbox", "idea64": "IntelliJ IDEA",
  "pycharm64": "PyCharm", "winrar": "WinRAR", "7zfm": "7-Zip", "googledrivefs": "Google Drive", "onedrive": "OneDrive",
  "msteams": "Microsoft Teams", "zoom.us": "Zoom", "instagram": "Instagram", "youtube": "YouTube",
  "primevideo": "Prime Video", "hotstar": "Disney+ Hotstar", "disneyplus": "Disney+", "jiocinema": "JioCinema",
  "mxplayer": "MX Player", "pdfxedit": "PDF-XChange Editor", "geogebra": "GeoGebra", "texstudio": "TeXstudio",
  "libreoffice": "LibreOffice", "soffice": "LibreOffice", "zotero": "Zotero",
  "msedgewebview2": "Microsoft Edge WebView", "microsoftedge": "Microsoft Edge",
  "internet explorer": "Internet Explorer", "iexplore": "Internet Explorer", "chromium": "Chromium",
  "vivaldi": "Vivaldi", "thunderbird": "Thunderbird", "bittorrent": "BitTorrent", "qbittorrent": "qBittorrent",
  "utorrent": "uTorrent", "messenger": "Messenger", "signal": "Signal", "battle.net": "Battle.net", "origin": "Origin",
  "eadesktop": "EA app", "ubisoftconnect": "Ubisoft Connect", "gog galaxy": "GOG Galaxy", "galaxyclient": "GOG Galaxy",
  "leagueclient": "League of Legends", "valorant": "Valorant", "fortniteclient-win64-shipping": "Fortnite"};
// appName: a program file's friendly name: the engine's own word for it, else the file name without ".exe"
// with a capital (as core.DisplayName).
function appName(exe) {
  const b = String(exe || "").trim().replace(/\\/g, "/").split("/").pop().replace(/\.exe$/i, "");
  return APP_NAMES[b.toLowerCase()] || (b ? b.charAt(0).toUpperCase() + b.slice(1) : String(exe || ""));
}
// ruleName: what a rule is about, in short: "The Hindu", "claude.ai/artifact", "vlc.exe".
function ruleName(r) {
  if (PAPERS[r.id]) return PAPERS[r.id];
  const p = String(r.pattern || "").trim();
  if (!p) return r.kind === "app" ? "New program" : "New site";
  if (r.kind === "app") return ruleAppName(r);
  return p.replace(/^\*\./, "").replace(/\/\*$/, "").replace(/\*$/, "");
}
// ruleAppName: a program rule's title: the engine's friendly name for its file ("Calculator"); for a file it
// doesn't know, the rule's own short name from its note ("Phone Link" from "Phone Link, for calls"); else the
// file name without ".exe". The file itself is the row's mono subline.
function ruleAppName(r) {
  const p = String(r.pattern || "").trim();
  const b = p.replace(/\\/g, "/").split("/").pop().replace(/\.exe$/i, "").toLowerCase();
  if (APP_NAMES[b]) return APP_NAMES[b];
  const n = String(r.note || "").split(/[,;(·]/)[0].trim();
  return n && n.length <= 28 ? n : appName(p);
}
// capText: a study rule's daily cap; 0 means no limit (never "0 min").
const capText = (r) => (r && r.cat === "study" ? (r.capMin > 0 ? r.capMin + " min a day" : "No limit") : "");
// nestOf: the broader site rule (of another kind) that a narrower one sits inside: "*.thehindu.com/entertainment/*"
// in "*.thehindu.com/*", "claude.ai/artifact/*" in "claude.ai/*".
function nestOf(rules, r) {
  if (r.kind !== "site") return -1;
  const p = String(r.pattern || "").toLowerCase();
  let best = -1, len = 0;
  rules.forEach((q, i) => {
    if (q === r || q.kind !== "site" || !/\/\*$/.test(q.pattern || "")) return;
    const base = q.pattern.toLowerCase().slice(0, -1);
    if (p.startsWith(base) && p.length > base.length && base.length > len && q.cat !== r.cat) { best = i; len = base.length; }
  });
  return best;
}
// parentOf: the row a narrower rule folds under. Only off-task pieces of a study or essential site fold (a
// paper's entertainment pages); a study rule inside an off-task site (Claude study pages inside claude.ai)
// keeps its own row under Study, so the Study list is complete.
function parentOf(rules, r) {
  const i = nestOf(rules, r);
  return i >= 0 && r.cat === "offtask" && rules[i].cat !== "offtask" ? i : -1;
}
// noteText: a rule's note as shown, without what the row already says beside it. Setup is no longer a tab,
// so its old pointer becomes what to do here: "Hindi newspaper, 60 min a day (switch on in Setup)" beside
// "60 min a day" reads "Hindi newspaper · tick to switch on".
function noteText(n, r) {
  let t = String(n || "").trim();
  const tick = /\s*\((?:switch on in Setup|tick to switch on)\)\s*$/i.test(t);
  t = t.replace(/\s*\((?:switch on in Setup|tick to switch on)\)\s*$/i, "");
  if (r) {
    const norm = (x) => String(x || "").toLowerCase().replace(/[^a-z0-9]+/g, " ").trim();
    const said = [r.subject, r.cat === "study" ? capText(r) : ""].filter(Boolean).map(norm);
    t = t.split(/\s*[,;·]\s*/).filter((p) => p && !said.includes(norm(p))).join(", ");
  }
  return tick ? (t ? t + " \u00b7 tick to switch on" : "Tick to switch on") : t;
}
// noteRepeats: the note only says what the chips beside it already say ("Newspaper, 60 min a day" next to
// the Newspaper chip and "60 min a day"): the row shows the site address instead.
function noteRepeats(r) {
  const norm = (x) => String(x || "").toLowerCase().replace(/[^a-z0-9]+/g, " ").trim();
  const said = [r.subject, r.cat === "study" ? capText(r) : ""].filter(Boolean).map(norm);
  const left = String(r.note || "").split(/[,;·]/).map(norm).filter((p) => p && !said.includes(p));
  return !!said.length && !left.length;
}
// looser: whether a new value loosens today's rule (it then starts tomorrow).
function looser(k, a, b) {
  switch (k) {
    case "limitMin": case "passesPerDay": case "passMin": case "earnedBaseMin": case "earnedPerHourMin": return +b > +a;
    case "passWaitSec": return +b < +a;
    case "mode": return a === "block" && b === "remind";
    case "nightEnabled": return !!a && !b;
    case "earnedEnabled": return !a && !!b;
    // More PDFs counting as study is looser. A missing pdfNameStudy (an older engine) reads as on.
    case "anyPdfStudy": return !a && !!b;
    case "pdfNameStudy": return a === false && b !== false;
  }
  return false;
}
function pendingDiffers(keys) {
  if (!snap || !snap.pending) return false;
  return keys.some((k) => JSON.stringify(snap.pending[k]) !== JSON.stringify(snap.settings[k]));
}

function rulesHtml(d, s) {
  s = s || snap;
  const today = s.settings || {};
  const tomorrowChip = (k) => {
    if (s.watchOnly) return "";
    const wait = looser(k, today[k], d[k]) || (s.pending && JSON.stringify(s.pending[k]) !== JSON.stringify(today[k]) && JSON.stringify(d[k]) !== JSON.stringify(today[k]));
    return wait ? `<span class="pill warn" title="Today still uses ${esc(String(fmtSetting(k, today[k])))}">Starts tomorrow</span>` : "";
  };
  const field = (label, id, ctl, hint, k) => `<div class="field"><label class="lbl" ${id ? `for="${id}"` : ""}>${label}</label><div class="ctl">${ctl}${k ? tomorrowChip(k) : ""}</div>${hint ? `<div class="hint">${hint}</div>` : ""}</div>`;
  const numIn = (k, min, max, unit, step) => `<span class="suffix"><input type="number" id="s-${k}" data-s="${k}" min="${min}" max="${max}" ${step ? `step="${step}"` : ""} value="${esc(d[k])}"><span>${unit}</span></span>`;
  const chk = (k, lbl) => `<label class="check-label"><input type="checkbox" id="s-${k}" data-s="${k}" ${d[k] ? "checked" : ""}> ${esc(lbl)}</label>`;
  // Times in the app's own 12-hour words ("5 AM", "11:30 PM"), every 15 minutes, never the browser's "05:00 AM".
  const time = (k, lbl) => `<select id="s-${k}" data-t="${k}" aria-label="${esc(lbl)}">${timeOptions(d[k])}</select>`;
  const pend = pendingDiffers(SETTING_KEYS.concat(["rules", "studyFolders", "anyPdfStudy", "pdfNameStudy"]));
  return `<div class="stack">
    <div class="page-head"><h1 class="page-title">Rules</h1><span class="meta">${s.watchOnly ? "Practice day: every change applies at once." : "Stricter changes apply now. Looser ones start tomorrow at " + esc(dayStartTxt(s)) + "."}</span></div>
    ${pend ? `<div class="notice warn">${icon("info")}<div class="txt"><b>You're editing tomorrow's rules.</b> <span class="muted">Today still uses the old ones.</span><div class="chips">${pendingChips(s)}</div></div><button class="small" data-act="cancelPending" data-key="cancelPending2">Cancel tomorrow's changes</button></div>` : ""}
    <nav class="jump" aria-label="Sections on this page"><a href="#rules/limits" data-jump="limits">Off-task limit</a><a href="#rules/day" data-jump="day">Study day</a><a href="#rules/extras" data-jump="extras">Extras</a><a href="#rules/sites" data-jump="sites">Sites and programs</a><a href="#rules/pdf" data-jump="pdf">PDF files</a></nav>
    <section class="card group" id="limits" aria-labelledby="liT"><div class="sec-head"><h2 class="card-title" id="liT">Off-task limit and passes</h2></div>
        ${field("Off-task time a day", "s-limitMin", numIn("limitMin", 0, 240, "min"), "Time when Study Guard wasn't running counts here too.", "limitMin")}
        ${field("When it's used up", "s-mode", `<select id="s-mode" data-s="mode"><option value="block" ${d.mode === "block" ? "selected" : ""}>Block off-task sites and programs</option><option value="remind" ${d.mode === "remind" ? "selected" : ""}>Only remind me</option></select>`, "", "mode")}
        ${field("Passes", "s-passesPerDay", numIn("passesPerDay", 0, 5, "a day"), "", "passesPerDay")}
        ${field("Each pass lasts", "s-passMin", numIn("passMin", 1, 15, "min"), "", "passMin")}
        ${field("Wait before a pass", "s-passWaitSec", numIn("passWaitSec", 10, 300, "seconds"), "", "passWaitSec")}
        ${field("Exam in the pass sentence", "s-examName", `<input id="s-examName" data-s="examName" value="${esc(d.examName)}" maxlength="40">`, "You type: I am choosing distraction over " + esc(d.examName), "")}
    </section>
    <section class="card group" id="day" aria-labelledby="sdT"><div class="sec-head"><h2 class="card-title" id="sdT">Your study day</h2></div>
        ${field("Study goal", "goalH", `<span class="suffix"><input type="number" min="1" max="16" step="0.5" id="goalH" value="${esc(d.studyGoalMin / 60)}"><span>hours</span></span>`, "", "")}
        ${field("Study day usually ends", "s-dayEndMin", time("dayEndMin", "Study day ends at"), "Used for the pace line on Today.", "")}
        ${field("Focus block", "s-focusMin", numIn("focusMin", 10, 180, "min"), "", "")}
        ${field("Away after no keyboard or mouse for", "s-idleMin", numIn("idleMin", 2, 30, "min"), "Not while a study video is playing.", "")}
    </section>
    <section class="card group" id="extras" aria-labelledby="exT"><div class="sec-head"><h2 class="card-title" id="exT">Extras</h2></div>
        ${field(SELF, "", chk("offlineEnabled", "Timer for books and notebooks"), "Asks about once an hour whether you're still studying.", "")}
        ${field("Night lock", "", `<div class="row">${chk("nightEnabled", "Block off-task at night, from")} ${time("nightStartMin", "Night lock from")} <span class="muted">to</span> ${time("nightEndMin", "Night lock to")}</div>`, "", "nightEnabled")}
        ${field("Earn off-task time", "", `<div class="row">${chk("earnedEnabled", "Start with")} ${numIn("earnedBaseMin", 0, 60, "min")} <span class="muted">plus</span> ${numIn("earnedPerHourMin", 0, 30, "min")} <span class="muted">per study hour</span></div>`, "Never more than the daily limit above.", "earnedEnabled")}
    </section>
    <div class="defaults-row"><span class="meta">Limits, passes, times and extras above. Your sites and programs stay.</span><button class="small tertiary flush" id="defaults">Back to the default settings</button></div>
    <section class="card" id="sites" aria-labelledby="siT">
      <div class="sec-head"><h2 class="card-title" id="siT">Sites and programs</h2></div>
      <p class="meta" style="margin:-4px 0 12px">Anything not listed counts as off-task. The most specific match wins.</p>
      <div class="rule-tools"><label for="ruleQ" class="sr">Find a rule</label><input type="search" id="ruleQ" placeholder="Find a site, program or subject" value="${esc(ruleSearch)}"><button id="addSite">Add a site</button><button id="addApp">Add a program</button></div>
      <div id="ruleList">${ruleListHtml(d)}</div>
    </section>
    <section class="card group" id="pdf" aria-labelledby="pdT"><div class="sec-head"><h2 class="card-title" id="pdT">PDF files</h2></div>
      <div class="field"><label class="lbl" for="folders">Study folders</label><div class="ctl"><textarea id="folders" rows="3" placeholder="C:\\Users\\you\\Documents\\Study">${esc((d.studyFolders || []).join("\n"))}</textarea></div><div class="hint">PDFs in these folders count as study in Chrome, Edge and PDF readers. One folder per line.</div></div>
      <div class="field"><span class="lbl">Any PDF</span><div class="ctl"><label class="check-label"><input type="checkbox" id="anyPdf" ${d.anyPdfStudy ? "checked" : ""}> Count any PDF anywhere as study</label>${tomorrowChip("anyPdfStudy")}</div></div>
      <div class="field"><span class="lbl">PDF names</span><div class="ctl"><label class="check-label"><input type="checkbox" id="pdfName" ${d.pdfNameStudy !== false ? "checked" : ""}> A PDF named after a subject counts as study</label>${tomorrowChip("pdfNameStudy")}</div><div class="hint">For example “Polity notes.pdf” counts as GA, wherever it is.</div></div>
    </section>
    <div class="savebar" id="saveBar" ${dirty ? "" : "hidden"}><div class="in"><div class="txt"><b>Unsaved changes.</b> <span class="muted">${s.watchOnly ? "They apply at once today." : "Looser ones start tomorrow."}</span></div><button id="resetSet">Undo edits</button><button class="primary" id="saveSet">Save changes</button></div></div></div>`;
}
function fmtSetting(k, v) {
  if (k === "mode") return v === "block" ? "block" : "remind";
  if (typeof v === "boolean") return v ? "on" : "off";
  if (k === "passWaitSec") return v + " seconds";
  if (/Min$/.test(k)) return v + " min";
  return v;
}

function ruleRow(r, i, d, kids, except) {
  let kidTxt = kids.length ? `<div class="kids">${esc(kids.map((k) => (k.note || ruleName(k)).replace(/ of the newspaper$/i, "")).join(", "))} stay ${esc(CAT[kids[0].cat] ? CAT[kids[0].cat].toLowerCase() : "")}.</div>` : "";
  const ex = (except || []).filter((k) => k.enabled);
  if (ex.length) {
    const names = ex.map(ruleName);
    const list = names.length === 1 ? names[0] : names.slice(0, -1).join(", ") + " and " + names[names.length - 1];
    kidTxt += `<div class="kids">Except ${esc(list)}: ${esc(CAT[ex[0].cat] ? CAT[ex[0].cat].toLowerCase() : "")}, listed there.</div>`;
  }
  const facts = [];
  if (r.subject) facts.push(`<span class="pill">${esc(r.subject)}</span>`);
  if (r.cat === "study") facts.push(`<span class="cap-t">${esc(capText(r))}</span>`);
  const open = editing === i;
  const editor = open ? `<div class="editor" id="ed${i}">
      <label class="span2">${r.kind === "app" ? "Program file name" : "Site address"}<input data-i="${i}" data-k="pattern" value="${esc(r.pattern)}" placeholder="${r.kind === "app" ? "sumatrapdf.exe" : "*.thehindu.com/*"}" class="mono"></label>
      <label>Counts as<select data-i="${i}" data-k="cat">${Object.keys(CAT).map((c) => `<option value="${c}" ${r.cat === c ? "selected" : ""}>${CAT[c]}</option>`).join("")}</select></label>
      ${r.cat === "study" ? `<label>Subject<input data-i="${i}" data-k="subject" value="${esc(r.subject || "")}" placeholder="From the page title"></label>
      <label>Daily cap<span class="suffix" style="width:100%"><input type="number" min="0" max="600" data-i="${i}" data-k="capMin" value="${r.capMin > 0 ? r.capMin : ""}" placeholder="No limit" style="width:100%"><span>min</span></span></label>` : ""}
      <label class="span2">Note<input data-i="${i}" data-k="note" value="${esc(r.note || "")}" placeholder="What this is, for you"></label>
      <div class="acts"><button class="primary small" data-done="${i}">Done</button><button class="danger small" data-del="${i}">Remove</button></div></div>` : "";
  return `<div class="rule${r.enabled ? "" : " disabled"}" data-row="${i}">
    <input type="checkbox" data-i="${i}" data-k="enabled" ${r.enabled ? "checked" : ""} aria-label="${esc("Use the rule for " + ruleName(r))}">
    <div class="name"><b>${esc(ruleName(r))}</b>${r.kind !== "app" && r.note && !noteRepeats(r) ? `<span class="meta">${esc(noteText(r.note, r))}</span>` : `<span class="mono">${esc(r.pattern)}</span>`}${r.enabled ? kidTxt : ""}</div>
    <div class="facts">${facts.join("")}<button class="tertiary small flush" data-edit="${i}" aria-expanded="${open}" aria-label="${esc("Edit " + ruleName(r))}">${open ? "Close" : "Edit"}</button></div>${editor}</div>`;
}
function ruleListHtml(d) {
  const rules = d.rules || [];
  const q = ruleSearch.trim().toLowerCase();
  if (q) {
    const hits = rules.map((r, i) => [r, i]).filter(([r]) => [r.pattern, r.note, r.subject, ruleName(r)].join(" ").toLowerCase().includes(q));
    if (!hits.length) return `<p class="empty" style="margin-top:12px">No rule matches \u201c${esc(ruleSearch)}\u201d.</p>`;
    return `<div class="rgroup">${hits.map(([r, i]) => ruleRow(r, i, d, [])).join("")}</div>`;
  }
  const parent = rules.map((r) => parentOf(rules, r));
  const nest = rules.map((r) => nestOf(rules, r));
  const out = [];
  for (const cat of ["study", "essential", "offtask"]) {
    const subs = new Map(SUBGROUPS[cat].map((g) => [g, []]));
    let count = 0;
    rules.forEach((r, i) => {
      if (r.cat !== cat || (parent[i] >= 0 && editing !== i)) return;
      const kids = rules.filter((k, j) => parent[j] === i);
      const except = rules.filter((k, j) => nest[j] === i && parent[j] !== i);
      subs.get(subgroupOf(r)).push(ruleRow(r, i, d, kids, except));
      count++;
    });
    if (!count) continue;
    const used = [...subs].filter(([, rows]) => rows.length);
    const body = used.map(([g, rows]) => (used.length > 1 ? `<h4>${esc(g)} <span class="cap">${rows.length}</span></h4>` : "") + rows.join("")).join("");
    // One header per kind: "Study · 15" and a chevron. The subheads under it (Study sites, Newspapers) stay small.
    out.push(`<details class="rgroup ${cat}" open><summary><span class="rg-name">${CAT[cat]} · ${count}</span><span class="sr"> ${plural(count, "rule", "rules")}</span>${icon("chev", "chev")}</summary>${body}</details>`);
  }
  return out.join("");
}
// The groups inside each kind of rule, in the order shown.
const SUBGROUPS = { study: ["Study sites", "Newspapers", "Mock tests", "Programs"], essential: ["Exam portals", "Sites", "Programs"], offtask: ["Sites", "Programs"] };
function subgroupOf(r) {
  if (r.kind === "app") return "Programs";
  if (r.cat === "study") {
    if (r.subject === "Newspaper") return "Newspapers";
    if (MOCKS.includes(r.id) || r.note === "Mock tests") return "Mock tests";
    return "Study sites";
  }
  if (r.cat === "essential") return /^exam portal/i.test(r.note || "") ? "Exam portals" : "Sites";
  return "Sites";
}

function setDirty() {
  dirty = true;
  const b = $("#saveBar");
  if (b) b.hidden = false;
  document.body.classList.add("has-savebar");
}
function renderRules(scrollTo) {
  if (!draft || !dirty) draft = cloneSettings();
  const d = draft;
  $("#main").innerHTML = rulesHtml(d, snap);
  document.body.classList.toggle("has-savebar", dirty);
  placeholder = false;
  const main = $("#main");
  const redrawChips = () => {
    // The "Starts tomorrow" marks follow the edits.
    const y = window.scrollY;
    const a = document.activeElement && document.activeElement.id;
    $("#main").innerHTML = rulesHtml(d, snap);
    wire();
    if (a && $("#" + a)) $("#" + a).focus({ preventScroll: true });
    window.scrollTo(0, y);
  };
  const wire = () => {
    main.querySelectorAll("[data-s]").forEach((el) => {
      el.oninput = () => { d[el.dataset.s] = el.type === "checkbox" ? el.checked : el.type === "number" ? +el.value : el.value; setDirty(); };
      el.onchange = () => { el.oninput(); if (el.type !== "text") redrawChips(); };
    });
    main.querySelectorAll("[data-t]").forEach((el) => { el.onchange = () => { d[el.dataset.t] = +el.value; setDirty(); }; });
    main.querySelectorAll("[data-jump]").forEach((a) => { a.onclick = (ev) => { ev.preventDefault(); const t = $("#" + a.dataset.jump); if (t) { t.scrollIntoView({ block: "start" }); const h = t.querySelector("h2"); if (h) { h.tabIndex = -1; h.focus({ preventScroll: true }); } } }; });
    const g = $("#goalH");
    if (g) g.oninput = () => { d.studyGoalMin = Math.round(+g.value * 60); setDirty(); };
    $("#folders").oninput = () => { d.studyFolders = $("#folders").value.split("\n").map((x) => x.trim()).filter(Boolean); setDirty(); };
    $("#anyPdf").onchange = () => { d.anyPdfStudy = $("#anyPdf").checked; setDirty(); };
    $("#pdfName").onchange = () => { d.pdfNameStudy = $("#pdfName").checked; setDirty(); };
    $("#ruleQ").oninput = () => { ruleSearch = $("#ruleQ").value; drawList(); };
    bind("#addSite", () => addRule("site"));
    bind("#addApp", () => addRule("app"));
    bind("#saveSet", saveDraft);
    bind("#resetSet", () => { dirty = false; draft = null; editing = -1; document.body.classList.remove("has-savebar"); renderRules(); });
    bind("#defaults", async () => { const def = await api("/api/defaults"); def.rules = d.rules; def.studyFolders = d.studyFolders; Object.assign(d, def); setDirty(); redrawChips(); });
    wireList();
  };
  const drawList = () => { $("#ruleList").innerHTML = ruleListHtml(d); wireList(); };
  const wireList = () => {
    const list = $("#ruleList");
    list.querySelectorAll("[data-i]").forEach((el) => {
      el.oninput = () => {
        const r = d.rules[+el.dataset.i];
        const k = el.dataset.k;
        r[k] = el.type === "checkbox" ? el.checked : el.type === "number" ? (el.value === "" ? 0 : Math.max(0, +el.value)) : el.value;
        setDirty();
        if (k === "pattern") { const b = el.closest(".rule").querySelector(".name b"); if (b) b.textContent = ruleName(r); }
      };
      if (el.type === "checkbox" || el.tagName === "SELECT") el.onchange = () => { el.oninput(); const k = el.dataset.k; drawList(); const back = $(`#ruleList [data-i="${el.dataset.i}"][data-k="${k}"]`); if (back) back.focus(); };
    });
    list.querySelectorAll("[data-edit]").forEach((el) => {
      el.onclick = () => {
        const i = +el.dataset.edit;
        editing = editing === i ? -1 : i;
        drawList();
        const f = editing >= 0 ? $(`#ed${editing} input`) : $(`#ruleList [data-edit="${i}"]`);
        if (f) f.focus();
      };
    });
    list.querySelectorAll("[data-done]").forEach((el) => { el.onclick = () => { const i = +el.dataset.done; editing = -1; drawList(); const b = $(`#ruleList [data-edit="${i}"]`); if (b) b.focus(); }; });
    list.querySelectorAll("[data-del]").forEach((el) => {
      el.onclick = () => {
        const i = +el.dataset.del;
        const [gone] = d.rules.splice(i, 1);
        editing = -1;
        setDirty();
        drawList();
        toast(`Removed ${ruleName(gone)}. Save to keep it removed.`, () => { d.rules.splice(i, 0, gone); setDirty(); drawList(); });
      };
    });
  };
  const addRule = (kind) => {
    d.rules.push({ id: "", kind, pattern: "", cat: "study", subject: "", capMin: 0, logTitles: false, enabled: true, note: "" });
    editing = d.rules.length - 1;
    ruleSearch = "";
    $("#ruleQ").value = "";
    setDirty();
    drawList();
    const f = $(`#ed${editing} input`);
    if (f) { f.scrollIntoView({ block: "center" }); f.focus(); }
  };
  wire();
  if (scrollTo && $("#" + scrollTo)) $("#" + scrollTo).scrollIntoView();
}

function savedText(st) {
  if (snap.watchOnly) return "Saved. Applies now (practice day).";
  return st && st.pending ? `Saved. Stricter changes apply now; looser ones start tomorrow at ${dayStartTxt(snap)}.` : "Saved. Applies now.";
}

async function saveDraft() {
  draft.rules = draft.rules.filter((r) => String(r.pattern).trim() !== "");
  const st = await api("/api/settings", draft);
  dirty = false;
  draft = null;
  editing = -1;
  document.body.classList.remove("has-savebar");
  toast(savedText(st));
  await refresh(true);
  await render();
}

// timeOptions: a time field's choices every 15 minutes, as "12 AM" ... "11:45 PM", with the saved time kept
// even when it is off the 15-minute grid.
function timeOptions(cur) {
  cur = ((Math.round(Number(cur) || 0) % 1440) + 1440) % 1440;
  const ms = [];
  for (let m = 0; m < 1440; m += 15) ms.push(m);
  if (!ms.includes(cur)) { ms.push(cur); ms.sort((a, b) => a - b); }
  return ms.map((m) => `<option value="${m}"${m === cur ? " selected" : ""}>${esc(fmtClockMin(m))}</option>`).join("");
}

// ---------- Setup: a short wizard ----------
const MOCKS = ["testbook", "oliveboard", "adda247"];
const NOTE_APPS = [["notepad.exe", "Notepad"], ["onenote.exe", "OneNote"], ["winword.exe", "Microsoft Word"], ["microsoft.notes.exe", "Sticky Notes"], ["obsidian.exe", "Obsidian"]];
let setupStep = 1;

function hostOnly(v) {
  let x = String(v || "").trim().toLowerCase().replace(/^[a-z]+:\/\//, "");
  x = x.split(/[/?#:]/)[0].replace(/^www\./, "").replace(/\.$/, "");
  return /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$/.test(x) ? x : "";
}
const paperRules = (s) => (s.rules || []).filter((r) => r.kind === "site" && r.cat === "study" && r.subject === "Newspaper");
const paperName = (r) => PAPERS[r.id] || r.pattern.replace(/^\*\./, "").replace(/\/\*$/, "");
const mockRules = (s) => (s.rules || []).filter((r) => r.kind === "site" && (MOCKS.includes(r.id) || r.note === "Mock tests"));

// The setup checks: each says whether it's done and, if not, how to fix it.
function setupChecks() {
  const i = info || {};
  const pol = "Run the Study Guard installer again; it sets this Chrome policy. Then close and reopen Chrome.";
  const bool = (v) => (v === true ? true : v === false ? false : null);
  return [
    ["Study Guard is running", true, ""],
    ["Watchdog service is running", bool(i.serviceRunning), "It restarts Study Guard if it stops. Run the installer again or restart the laptop."],
    ["Chrome extension is connected", !!(snap && snap.extConnected), "Without it, time in Chrome counts as off-task. Step 1 shows how."],
    ["Incognito windows are off", bool(i.incognitoOff), pol],
    ["Guest windows are off", bool(i.guestOff), pol],
    ["Adding Chrome profiles is off", bool(i.addPersonOff), pol],
  ];
}
function setupChecksHtml() {
  const all = setupChecks();
  const done = all.filter((c) => c[1] === true).length;
  const open = all.filter((c) => c[1] !== true);
  // A check that isn't done yet is a to-do, not a block: amber, never red.
  const rows = open.map(([name, ok, fix]) => `<li class="${ok === false ? "todo" : "unk"}"><span class="nc ${ok === false ? "todo" : "unk"}">${ok === false ? "!" : "?"}</span><div class="txt"><b>${esc(name)}</b> <span class="pill ${ok === false ? "warn" : ""}">${ok === false ? "Not yet" : "Can't tell"}</span><div class="meta">${esc(ok === false ? fix : "Study Guard couldn't check this. " + fix)}</div></div></li>`).join("");
  const blk = snap && snap.watchOnly ? `Practice day: blocking starts at ${esc(dayStartTxt(snap))}.` : "Blocking is on.";
  return `<div class="sec-head"><h2 class="card-title">Checks</h2><span class="pill ${open.length ? "warn" : "study"}">${done} of ${all.length} done</span></div>
    ${rows ? `<ul class="checks">${rows}</ul>` : `<p class="muted">Everything is set. ${blk}</p>`}${rows ? `<p class="meta" style="margin-top:8px">${blk}</p>` : ""}`;
}
function updateSetupChecks() {
  const el = $("#setupChecks");
  if (el) el.innerHTML = setupChecksHtml();
  const ext = $("#extState");
  if (ext) ext.innerHTML = extStateHtml();
}
const extStateHtml = () => (snap && snap.extConnected
  ? `<span class="badge">${icon("okc", "")}Connected</span>`
  : `<span class="pill warn">Waiting for Chrome</span>`);

async function renderSetup(step) {
  try { info = await api("/api/info"); } catch (e) { info = info || {}; }
  setupStep = Math.min(3, Math.max(1, +step || setupStep || 1));
  try { localStorage.setItem("sg.setupSeen", "1"); } catch (e) { /* private window */ }
  // Once every check passes, Setup is a summary to come back to, not a "Step 1 of 3" wizard.
  const allSet = setupChecks().every((c) => c[1] === true);
  const head = allSet
    ? `<div class="page-head"><h1 class="page-title">Setup</h1></div>`
    : `<div class="page-head"><h1 class="page-title">Set up Study Guard</h1><div class="row"><span class="meta">Step ${setupStep} of 3</span><span class="progress-dots" aria-hidden="true">${[1, 2, 3].map((k) => `<i class="${k <= setupStep ? "on" : ""}"></i>`).join("")}</span></div></div>`;
  let body;
  if (setupStep === 1) {
    const dir = (info && info.extensionDir) || "C:\\Program Files\\Study Guard\\extension";
    const on = !!(snap && snap.extConnected);
    body = `<section class="card"><div class="sec-head"><h2 class="card-title">Connect Chrome</h2><span id="extState">${extStateHtml()}</span></div>
      <p class="muted">${on ? "The Chrome extension is connected: Study Guard sees which site is in front." : "Study Guard's Chrome extension tells it which site is in front. This page ticks by itself when it connects."}</p>
      <details class="howto"${on ? "" : " open"}><summary>${on ? "Show the steps" : "Steps"}${icon("chev", "chev")}</summary><ol class="how">
        <li><div>In Chrome, open <code>chrome://extensions</code>.</div></li>
        <li><div>Turn on <b>Developer mode</b>, top right.</div></li>
        <li><div>Press <b>Load unpacked</b> and choose this folder:<div class="inline"><code id="extDir">${esc(dir)}</code><button class="small" id="copyDir">Copy folder path</button></div></div></li>
        <li><div>Leave Developer mode on. If Chrome shows a note about developer extensions when it starts, close it.</div></li>
      </ol></details></section>
      <section class="card" id="setupChecks">${setupChecksHtml()}</section>
      ${allSet ? `<div class="row" style="justify-content:flex-end"><a class="btn" href="#setup/2">Change your study material</a><a class="btn primary" href="#today">Go to Today</a></div>` : `<div class="row" style="justify-content:flex-end"><a class="btn" href="#today">Later</a><a class="btn primary" href="#setup/2">Next: your study material</a></div>`}`;
  } else if (setupStep === 2) {
    body = `<section class="card">${questionsHtml()}</section>
      ${setupMsg ? `<p class="notice" role="status">${esc(setupMsg)}</p>` : ""}
      <div class="row" style="justify-content:flex-end"><a class="btn" href="#setup/1">Back</a><button class="primary" data-act="setupSave" data-key="setupSave">Save and continue</button></div>`;
  } else {
    const wo = snap && snap.watchOnly;
    body = `<section class="card empty-state" style="margin-top:0;max-width:none">${icon("okc", "good")}<h2>You're set</h2>
      <p>${wo ? `Today is a practice day: nothing is blocked until ${esc(dayStartTxt(snap))}. Tonight, check the review list on Today.` : "Blocking is on. You can change any of it on Rules."}</p>
      <div class="row" style="justify-content:center;margin-top:20px"><a class="btn" href="#rules">Open Rules</a><a class="btn primary" href="#today">Go to Today</a></div></section>`;
  }
  $("#main").innerHTML = `<div class="stack">${head}${body}</div>`;
  placeholder = false;
  setupMsg = "";
  bind("#copyDir", async () => {
    const t = $("#extDir").textContent;
    try { await navigator.clipboard.writeText(t); toast("Folder path copied."); } catch (e) {
      const r = document.createRange(); r.selectNodeContents($("#extDir")); const sel = getSelection(); sel.removeAllRanges(); sel.addRange(r); toast("Press Ctrl+C to copy the selected path.");
    }
  });
  $("#main").querySelectorAll("input,textarea").forEach((el) => { el.addEventListener("input", () => { dirty = true; }); el.addEventListener("change", () => { dirty = true; }); });
}

function questionsHtml() {
  const s = snap.pending || snap.settings;
  const papers = paperRules(s);
  const mocks = mockRules(s);
  const mockOn = mocks.some((r) => r.enabled);
  const appRule = (exe) => (s.rules || []).find((r) => r.kind === "app" && r.pattern === exe);
  const notesCat = (appRule("notepad.exe") || {}).cat === "study" ? "study" : "essential";
  const dl = info && info.downloadsDir ? String(info.downloadsDir) : "";
  const folders = (s.studyFolders || []).filter((f) => !dl || f.toLowerCase() !== dl.toLowerCase());
  const dlOn = !!dl && (s.studyFolders || []).some((f) => f.toLowerCase() === dl.toLowerCase());
  return `<div class="sec-head"><h2 class="card-title">Your study material</h2></div>
    <p class="muted" style="margin-bottom:8px">Filled in with the usual choices. Change what's different for you. Claude study pages and Gemini already count as study.</p>
    <div class="q"><b id="q1">Where are your study PDFs?</b>
      ${dl ? `<label class="check-label"><input type="checkbox" id="suDl" ${dlOn ? "checked" : ""}> PDFs in my Downloads folder <code>${esc(dl)}</code></label>` : ""}
      <label for="suFolders" class="sr">Study folders</label>
      <textarea id="suFolders" rows="2" aria-describedby="q1h" style="margin-top:8px" placeholder="C:\\Users\\you\\Documents\\NCERT">${esc(folders.join("\n"))}</textarea>
      <div class="meta" id="q1h">One folder per line. PDFs in these folders count as study in Chrome, Edge and PDF readers.</div></div>
    <div class="q" role="group" aria-labelledby="q2"><b id="q2">Which newspapers do you read?</b>
      <div class="opts">${papers.map((r) => `<label><input type="checkbox" data-paper="${esc(r.id)}" ${r.enabled ? "checked" : ""}> ${esc(paperName(r))}</label>`).join("")}</div>
      <div class="inline"><label for="suPaper">Another paper's site</label><input id="suPaper" placeholder="navbharattimes.indiatimes.com" style="width:300px;max-width:100%"></div>
      <div class="meta" style="margin-top:6px">Each paper counts as study for up to ${(papers[0] && papers[0].capMin) || 60} minutes a day. Its entertainment and lifestyle pages stay off-task.</div></div>
    <div class="q" role="radiogroup" aria-labelledby="q3"><b id="q3">Do you take mock tests on Testbook, Oliveboard or Adda247?</b>
      <div class="opts"><label><input type="radio" name="suMock" value="1" ${mockOn ? "checked" : ""}> Yes, count them as study</label><label><input type="radio" name="suMock" value="0" ${mockOn ? "" : "checked"}> No</label></div>
      <div class="inline"><label for="suMockSite">Another mock-test site</label><input id="suMockSite" placeholder="practicemock.com" style="width:260px;max-width:100%"></div></div>
    <div class="q" role="group" aria-labelledby="q4"><b id="q4">Which program do you take notes in?</b>
      <div class="opts">${NOTE_APPS.map(([exe, name]) => { const r = appRule(exe); return `<label><input type="checkbox" data-note="${exe}" ${r && r.enabled && r.cat !== "offtask" ? "checked" : ""}> ${esc(name)}</label>`; }).join("")}</div>
      <div class="inline"><label for="suNoteExe">Another program (file name)</label><input id="suNoteExe" placeholder="xournalpp.exe" style="width:200px;max-width:100%"></div>
      <div class="inline"><span class="muted" style="font-size:14px">Count notes as</span><div class="opts"><label><input type="radio" name="suNoteCat" value="essential" ${notesCat === "essential" ? "checked" : ""}> Neither (Essential)</label><label><input type="radio" name="suNoteCat" value="study" ${notesCat === "study" ? "checked" : ""}> Study</label></div></div>
      <div class="meta" style="margin-top:6px">A program you don't tick counts as off-task, like any program that isn't on your list.</div></div>`;
}

function upsertRule(rules, r) {
  const key = (x) => x.kind + "|" + String(x.pattern).trim().toLowerCase();
  const i = rules.findIndex((x) => key(x) === key(r));
  if (i >= 0) rules[i] = Object.assign({}, rules[i], r, { id: rules[i].id });
  else rules.push(r);
}

// setupSettings: the settings the Setup answers ask for, from tomorrow's (or today's) choice.
function setupSettings() {
  const s = cloneSettings();
  s.rules = s.rules || [];
  const errs = [];
  const dl = info && info.downloadsDir ? String(info.downloadsDir) : "";
  const folders = $("#suFolders").value.split("\n").map((x) => x.trim()).filter(Boolean);
  if ($("#suDl") && $("#suDl").checked && dl && !folders.some((f) => f.toLowerCase() === dl.toLowerCase())) folders.push(dl);
  s.studyFolders = folders;

  document.querySelectorAll("[data-paper]").forEach((el) => {
    const r = s.rules.find((x) => x.id === el.dataset.paper);
    if (r) r.enabled = el.checked;
  });
  const paper = $("#suPaper").value.trim();
  if (paper) {
    const h = hostOnly(paper);
    if (!h) errs.push(`"${paper}" isn't a site address.`);
    else upsertRule(s.rules, { id: "", kind: "site", pattern: "*." + h + "/*", cat: "study", subject: "Newspaper", capMin: 60, logTitles: false, enabled: true, note: "Newspaper, 60 min a day" });
  }

  const mockOn = (document.querySelector('input[name="suMock"]:checked') || {}).value === "1";
  mockRules(s).forEach((r) => { r.enabled = mockOn; });
  const mock = $("#suMockSite").value.trim();
  if (mock) {
    const h = hostOnly(mock);
    if (!h) errs.push(`"${mock}" isn't a site address.`);
    else upsertRule(s.rules, { id: "", kind: "site", pattern: "*." + h + "/*", cat: "study", subject: "", capMin: 0, logTitles: false, enabled: true, note: "Mock tests" });
  }

  const cat = (document.querySelector('input[name="suNoteCat"]:checked') || {}).value === "study" ? "study" : "essential";
  const apps = NOTE_APPS.map(([exe, name]) => [exe, name, $(`[data-note="${exe}"]`).checked]);
  const other = $("#suNoteExe").value.trim().toLowerCase();
  if (other) {
    if (!/^[a-z0-9._ -]+\.exe$/.test(other)) errs.push(`"${other}" isn't a program file name (like notes.exe).`);
    else apps.push([other, other, true]);
  }
  for (const [exe, name, on] of apps) {
    const r = s.rules.find((x) => x.kind === "app" && x.pattern === exe);
    if (on) upsertRule(s.rules, { id: r ? r.id : "", kind: "app", pattern: exe, cat, subject: r ? r.subject || "" : "", capMin: 0, logTitles: false, enabled: true, note: r && r.note ? r.note : "Notes (" + name + ")" });
    else if (r && r.cat !== "offtask") r.enabled = false;
  }
  return { s, errs };
}

async function saveSetup() {
  const { s, errs } = setupSettings();
  if (errs.length) { toast(errs.join(" ")); return; }
  const st = await api("/api/settings", s);
  dirty = false;
  toast(savedText(st));
  await refresh(true);
  location.hash = "#setup/3";
}

// ---------- Help ----------
function helpHtml(inf, probs) {
  const s = snap || {};
  const svc = inf.serviceRunning === true ? "Running" : inf.serviceRunning === false ? "Not running" : "Unknown";
  const dir = inf.extensionDir || "C:\\Program Files\\Study Guard\\extension";
  return `<div class="stack">
    <div class="page-head"><h1 class="page-title">Help</h1><a class="btn" href="#setup">Open setup</a></div>
    <section class="card" aria-labelledby="hxT"><div class="sec-head"><h2 class="card-title" id="hxT">Chrome extension</h2>${s.extConnected ? `<span class="badge">${icon("okc", "")}Connected</span>` : `<span class="pill warn">Not connected</span>`}</div>
      <p class="muted">${s.extConnected ? "Study Guard sees which site is in front. If time in Chrome looks wrong, check the steps once more." : "Not connected? Without it, time in Chrome counts as off-task."}</p>
      <details class="howto"${s.extConnected ? "" : " open"}><summary>${s.extConnected ? "Show the steps" : "Steps"}${icon("chev", "chev")}</summary><ol class="how">
        <li><div>In Chrome, open <code>chrome://extensions</code>.</div></li>
        <li><div>Turn on <b>Developer mode</b>, top right.</div></li>
        <li><div>Press <b>Load unpacked</b> and choose <code>${esc(dir)}</code></div></li>
        <li><div>Still not connected? Close every Chrome window and open Chrome again.</div></li>
      </ol></details>
      <p class="meta" style="margin-top:12px">Incognito and Guest windows are turned off by the installer. A Chrome window the extension can't see counts as off-task.</p></section>
    <section class="card" aria-labelledby="hpT"><div class="sec-head"><h2 class="card-title" id="hpT">Report a problem</h2></div>
      <p class="muted">If time was counted wrongly, say when and what you were doing. It's saved with today's record in the data folder.</p>
      <label for="probText" class="sr">What went wrong</label>
      <textarea id="probText" rows="4" placeholder="For example: 3:10 PM, Calculator counted as essential" style="margin-top:12px;font-family:var(--font);font-size:15px;line-height:22px"></textarea>
      <div class="row" style="margin-top:12px;justify-content:flex-end"><button class="primary" id="probSend">Save the report</button></div>
      ${probs.length ? `<h3 class="sec-title" style="margin-top:20px">Saved reports</h3><ul class="events reports" style="margin-top:8px">${probs.map((p) => `<li><span class="t">${esc(fmtStamp(p.time))}</span><span>${esc(p.text)}</span></li>`).join("")}</ul>` : ""}</section>
    <section class="card" aria-labelledby="haT"><div class="sec-head"><h2 class="card-title" id="haT">About</h2></div>
      <dl class="kv"><dt>Version</dt><dd>${esc(inf.version || "")}</dd><dt>Watchdog service</dt><dd>${esc(svc)}</dd><dt>Data folder</dt><dd><code>${esc(inf.dataDir || "")}</code></dd></dl>
      <details class="more-info"><summary>Details${icon("chev", "chev")}</summary><dl class="kv" style="margin-top:8px"><dt>Address</dt><dd><code>127.0.0.1:${esc(inf.port)}</code></dd></dl></details></section></div>`;
}
async function renderHelp() {
  info = await api("/api/info");
  let probs = [];
  try { probs = await api("/api/problems"); } catch (e) { /* none */ }
  $("#main").innerHTML = helpHtml(info, probs || []);
  placeholder = false;
  $("#probText").addEventListener("input", () => { dirty = true; });
  bind("#probSend", async () => { await api("/api/problem", { text: $("#probText").value }); dirty = false; toast("Report saved."); renderHelp(); });
}

// ---------- routing ----------
const NAV_OF = { today: "today", week: "week", check: "check", rules: "rules", list: "rules", settings: "rules", setup: "setup", help: "help" };
function maybeOpenPending() {
  if (!pendingOpen || !snap || view !== "today" || dialogOpen()) return;
  const p = pendingOpen;
  pendingOpen = "";
  if (p === "focus") askFocus().catch((e) => toast(e.message));
  else if (p === "pass") openPass().catch((e) => toast(e.message));
  else openOffline();
}

async function render() {
  // The very first visit on a practice day, before Chrome is connected, opens Setup.
  if (!location.hash && snap && snap.watchOnly && !snap.extConnected) {
    let seen = "1";
    try { seen = localStorage.getItem("sg.setupSeen") || ""; } catch (e) { /* private window */ }
    if (!seen) history.replaceState(null, "", "#setup");
  }
  let [v, arg] = (location.hash.slice(1) || "today").split("/");
  const OPENS = ["focus", "offline", "pass"];
  if (OPENS.includes(v) || (v === "today" && OPENS.includes(arg))) {
    // From the tray: open the control on Today.
    pendingOpen = v === "today" ? arg : v;
    history.replaceState(null, "", "#today");
    v = "today";
    arg = "";
  }
  if (!NAV_OF[v]) v = "today";
  view = v;
  viewArg = arg || "";
  document.querySelectorAll("#nav a").forEach((a) => {
    const on = a.dataset.v === NAV_OF[v];
    a.classList.toggle("on", on);
    if (on) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current");
  });
  if (v !== "rules" && v !== "list" && v !== "settings") document.body.classList.remove("has-savebar");
  lastTodayCmp = null;
  if (!snap) { showPlaceholder(); return; }
  try {
    if (v === "week") await renderWeek();
    else if (v === "check") await renderCheck(arg);
    else if (v === "rules" || v === "list" || v === "settings") renderRules(v === "list" ? "sites" : arg || "");
    else if (v === "setup") await renderSetup(arg);
    else if (v === "help") await renderHelp();
    else { view = "today"; await loadReview(); await loadBlockInfo(); renderToday(true); }
  } catch (e) {
    if (e.status === 503 || e.status === 0) { await refresh(); return; }
    $("#main").innerHTML = `<div class="card empty-state">${icon("alert", "")}<h2>This screen didn't load</h2><p>${esc(e.message)}</p><div class="row" style="justify-content:center;margin-top:16px"><button class="primary" id="retry">Try again</button></div></div>`;
    placeholder = false;
    bind("#retry", render);
  }
  // Rules opened at a section (#list, #rules/day) stays where renderRules scrolled it.
  if (v !== "today" && !(v === "list" || (v === "rules" && arg))) window.scrollTo(0, 0);
  setupDot();
  maybeOpenPending();
}

// setupDot: an amber dot on the Setup tab while Chrome isn't connected.
function setupDot() {
  const a = document.querySelector('#nav a[data-v="setup"]');
  if (a && a.classList) a.classList.toggle("todo", !!(snap && !snap.extConnected));
}

// loadBlockInfo: while blocked, the last study page for "Back to ..." (at most every 15 seconds).
async function loadBlockInfo() {
  if (!snap || !snap.blocking || snap.watchOnly) { blockInfo = null; return; }
  if (blockInfo && Date.now() - blockInfoAt < 15000) return;
  try { blockInfo = await api("/api/block"); blockInfoAt = Date.now(); } catch (e) { /* keep the last one */ }
}
async function loadReview() {
  try { review = await api("/api/review"); } catch (e) { /* keep the last one */ }
}
// loadWeek: the last 7 days for the streak on Today, at most once a minute.
async function loadWeek() {
  if (!snap || (week && week.day === snap.day && Date.now() - week.at < 60000)) return false;
  try { week = { day: snap.day, at: Date.now(), days: await api("/api/week?n=7") }; return true; } catch (e) { return false; }
}

let refreshing = null;
async function refresh(force) {
  if (refreshing) { await refreshing; if (!force) return; }
  refreshing = (async () => {
    let s;
    try {
      s = await api("/api/snap");
    } catch (e) {
      fails++;
      if (e.status === 503) { conn = "paused"; connMsg = e.message; snap = null; }
      else { conn = snap ? "down" : "starting"; connMsg = e.message; }
      showConn();
      return;
    }
    fails = 0;
    const wasOut = placeholder || conn !== "ok";
    snap = s;
    snapAt = Date.now();
    conn = "ok";
    showConn();
    setupDot();
    if (view === "today") {
      await loadReview(); // the review rows also give Today's lists their per-item minutes
      await loadBlockInfo();
      if (nums(snap).goalMin && nums(snap).studyMin >= nums(snap).goalMin) await loadWeek();
      renderToday(force || wasOut);
      maybeOpenPending();
    } else if (placeholder) {
      await render(); // back after "starting" or "paused": draw the screen he is on
    } else if (view === "setup") {
      try { info = await api("/api/info"); } catch (e) { /* keep */ }
      updateSetupChecks();
    }
  })();
  try { await refreshing; } finally { refreshing = null; }
}

window.addEventListener("hashchange", () => {
  dirty = false; draft = null; markMsg = ""; editing = -1;
  render();
});

if (typeof module === "object" && module.exports) {
  // node (server/testdata/ui_check.cjs): the pure parts.
  module.exports = {
    todayHtml, todayKey, weekHtml, weekStats, trendText, recordHtml, rulesHtml, ruleListHtml, subgroupOf, helpHtml, stateOf, nextStep, backLink, paceInfo, nums, siteGroups, siteTable, markCtl, canStudy,
    noStudyMark, legendMins, ourOwn, calmOf, looser, capText, ruleName, parentOf, nestOf, pendingChips, offParts, usedLine, splitLine, usedMeta, chromeOnly, subjectList, showName, timeOptions, legendHtml, timelineHtml, heroHtml, nowHtml, streak,
    esc, joinClock, APP_NAMES, appName, fmtMin, fmtMs, fmtSmall, fmtGoal, fmtHour, fmtClock, fmtClockMin, fmtCountdown, fmtDay, fmtStamp, goDur, eventText, cleanLabel, cmpOf, isSiteName, hostOnly,
    setSnap: (s) => { snap = s; snapAt = Date.now(); }, setReview: (r) => { review = r; }, setWeek: (d) => { week = d && { day: snap && snap.day, at: Date.now(), days: d }; },
    setBlockInfo: (b) => { blockInfo = b; }, setupChecksHtml, setInfo: (i) => { info = i; }, placeholderHtml, setConn: (c, n) => { conn = c; fails = n || 0; }, setAwayPick: (id, sub) => { awayPick = id; awaySubject = sub || ""; },
  };
} else {
  // Draw "Starting" for the screen in the address at once, then fill it in on the first good answer.
  render().then(() => refresh());
  setInterval(() => { refresh(); }, 3000);
  setInterval(tickAll, 1000);
}
