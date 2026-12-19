"use strict";
// The page Study Guard shows in place of a blocked tab. It asks the program (GET /api/block, through the
// background script) for the real reason and when it ends, and offers "Back to <site of the last study
// page>" and one-tap "This is study". Its layout and words match the native block window: state bar, title,
// the two numbers in one box, the study page's title on one small line, the body, and one right-aligned row
// of buttons [Open Study Guard] [Back to claude.ai] with the primary button on the right.
const q = new URLSearchParams(location.search);
const hint = (q.get("r") || "").slice(0, 120);
const url = (q.get("u") || "").slice(0, 2000);
const port = /^\d{5}$/.test(q.get("p") || "") ? q.get("p") : "47615";
const $ = (id) => document.getElementById(id);
const isWeb = (u) => /^(https?|file):\/\//i.test(u);
const NOT_ANSWERING = "Study Guard isn't answering on this laptop right now, so it can't say why this page is blocked or until when. Study sites still open.";

const HEADS = {
  limit: "Off-task time is used up for today",
  focus: "A focus block is on",
  night: "Night lock is on",
};

let host = "";
try {
  const x = new URL(url);
  if (x.protocol === "http:" || x.protocol === "https:") host = x.hostname.toLowerCase();
} catch (e) { /* not a web address */ }
const shownHost = host.replace(/^www\./, "");

// againLink: "try this page again" (a link inside the pass line) shown or not, with the words around it.
function againLink(on) {
  gone("again", !on);
  gone("passend", !on);
}
function state(name) {
  if (document.body) document.body.className = name;
}
function hide(id, yes) {
  const e = $(id);
  if (e) e.hidden = !!yes;
}
function gone(id, yes) {
  const e = $(id);
  if (e && e.style) e.style.display = yes ? "none" : "";
}

if (hint) $("reason").textContent = hint;
// The site, not the whole address: the address can be long and says nothing more.
$("url").textContent = shownHost || url.slice(0, 120);
if (!shownHost && !url) hide("what", true);
$("open").href = "http://127.0.0.1:" + port + "/";
// Only web addresses go back into the tab.
if (isWeb(url)) $("again").href = url; else againLink(false);
if (!host) gone("markbox", true);
else $("markq").textContent = "Is " + shownHost + " part of your study?";

function ask(msg) {
  return new Promise((done) => {
    try {
      chrome.runtime.sendMessage(msg, (res) => { done(chrome.runtime.lastError ? null : res || null); });
    } catch (e) {
      done(null);
    }
  });
}

const sameAddress = (a, b) => a.split("#")[0] === b.split("#")[0];
let backURL = "";

function sentence(s) { s = String(s || "").trim(); return s ? s.charAt(0).toUpperCase() + s.slice(1) : ""; }

// clocks: the app's clock format in a text: "4:00 AM" -> "4 AM"; "9:27 pm" -> "9:27 PM". The time and its
// AM/PM are joined by a no-break space (U+00A0), so "9:29" never ends a line with "PM." on the next.
function clocks(text) {
  return String(text || "").replace(/\b(\d{1,2})(?::(\d{2}))?\s*([AaPp])\.?\s*[Mm]\b\.?/g, (m, h, mm, ap) => h + (mm && mm !== "00" ? ":" + mm : "") + "\u00a0" + ap.toUpperCase() + "M");
}
// endAt: the time of day in an end text ("…ends at 9:27 PM") as a Date within the next 12 hours, or null.
function endAt(text, now) {
  const m = /(\d{1,2})(?::(\d{2}))?\s*([AP])M/i.exec(String(text || ""));
  if (!m) return null;
  let h = +m[1] % 12;
  if (/p/i.test(m[3])) h += 12;
  const at = new Date(now.getTime());
  at.setHours(h, +(m[2] || 0), 0, 0);
  if (at.getTime() < now.getTime() - 60000) at.setTime(at.getTime() + 24 * 3600000);
  const d = at.getTime() - now.getTime();
  return d >= -60000 && d <= 12 * 3600000 ? at : null;
}
const clockOf = (text) => { const m = /(\d{1,2}(?::\d{2})?)\s*([AP]M)/i.exec(String(text || "")); return m ? clocks(m[1] + " " + m[2]) : ""; };

// countdown: "37:15", "4:05", "1:02:03": the format of every timer in the app.
function countdown(sec) {
  const s = Math.max(0, Math.floor(sec));
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(s % 60).padStart(2, "0");
  return h ? h + ":" + String(m).padStart(2, "0") + ":" + x : m + ":" + x;
}

let focusEndsAt = 0; // ms since 1970 when the focus block ends (0: not in focus)
function tickFocus() {
  if (!focusEndsAt) return;
  const left = Math.max(0, Math.ceil((focusEndsAt - Date.now()) / 1000));
  $("until").textContent = countdown(left);
  if (left <= 0 && !refetched) {
    // The block should be over: ask again, so the page says so (or shows the new end).
    refetched = true;
    ask({ type: "block", port: +port, site: url }).then(show);
  }
}
let refetched = false;

function showNumbers(info) {
  const reason = info.reason || "";
  const studied = String(info.studyText || "");
  const until = String(info.endsText || "");
  let k = "", v = "";
  focusEndsAt = 0;
  $("until").className = "v";
  if (reason === "focus") {
    // Seconds left: the program's own number when it sends one, else to the minute of the end time.
    const now = new Date();
    const at = typeof info.focusLeftSec === "number" && info.focusLeftSec > 0 ? new Date(now.getTime() + info.focusLeftSec * 1000) : endAt(until, now);
    k = "Left in this block";
    if (at) {
      focusEndsAt = at.getTime();
      v = countdown(Math.max(0, Math.ceil((focusEndsAt - now.getTime()) / 1000)));
      $("until").className = "v accent";
    } else {
      v = clockOf(until);
      k = v ? "Focus ends at" : "";
    }
  } else if (reason === "limit") {
    k = "Back at";
    v = clockOf(until);
  } else if (reason === "night") {
    k = "Lock ends at";
    v = clockOf(until);
  }
  $("studied").textContent = studied;
  $("untilk").textContent = k;
  $("until").textContent = v;
  hide("studiedbox", !studied);
  hide("untilbox", !v);
  $("nums").hidden = !studied && !v;
  // Focus leads with its countdown (as the native window does); the limit leads with the study number.
  $("nums").className = "nums" + (studied && v ? "" : " one") + (reason === "focus" ? " lead" : "");
}

// passLine: the words before "try this page again" in the pass line: "2 passes left (5 min each). Get one
// in Study Guard, then " when the program says how many; "" with no passes left (then no link).
function passLine(info) {
  const n = info.passesLeft;
  if (typeof n !== "number") return null;
  if (n <= 0) return "";
  const each = typeof info.passMin === "number" && info.passMin > 0 ? " (" + info.passMin + " min each)" : "";
  return n + (n === 1 ? " pass" : " passes") + " left" + each + ". Get one in Study Guard, then ";
}

// backLabel: "Back to claude.ai": the study page's site, never its title, so the button is never cut (the
// title goes on the small line under the numbers).
function backLabel(b) {
  try {
    const x = new URL(b);
    let h = x.protocol === "file:" ? "" : x.hostname.replace(/^www\./, "").toLowerCase();
    if (h.length > 22) h = h.slice(0, 21) + "…";
    if (h) return "Back to " + h;
  } catch (e) { /* not a web address */ }
  return "Back to study";
}

function show(info) {
  const ends = $("ends");
  if (!info || !info.ok) {
    state("down");
    hide("what", true);
    ends.textContent = info && info.text ? info.text : NOT_ANSWERING;
    return;
  }
  const reason = info.reason || "";
  const until = clocks(String(info.endsText || "").trim());
  // The program's friendly name for the site, when it sends one ("YouTube").
  const name = typeof info.display === "string" && info.display.trim() ? info.display.trim().slice(0, 60) : "";
  if (name) {
    $("url").textContent = name;
    if (host) $("markq").textContent = "Is " + name + " part of your study?";
  }
  const named = !!(shownHost || name);
  if (!reason || reason === "other") {
    state("clear");
    focusEndsAt = 0;
    $("reason").textContent = "This page isn't blocked now";
    hide("what", true);
    ends.textContent = "It opens again now.";
    // The pass line keeps only its link: "Try this page again".
    gone("pass", !isWeb(url));
    $("passtext").textContent = "";
    $("again").textContent = "Try this page again";
    againLink(isWeb(url));
    gone("passend", true);
    $("nums").hidden = true;
  } else {
    state(HEADS[reason] ? reason : "limit");
    $("reason").textContent = HEADS[reason] || hint || "This page is blocked";
    hide("what", !named);
    // One sentence for the site, no orphan: "youtube.com is off-task and blocked until 4 AM. Study sites
    // still open." (the night lock says when it ends; it doesn't promise study sites).
    const open = reason === "night" ? "" : "Study sites still open.";
    if (named) {
      $("tail").textContent = " is off-task and blocked" + (until ? " " + until : "") + ".";
      ends.textContent = open;
    } else {
      ends.textContent = ((until ? "Off-task sites are blocked " + until + ". " : "") + open).trim();
    }
    // "Try this page again" can't work before a focus block or the night lock ends: the pass line (and its
    // link) shows for the limit only.
    if (reason !== "limit") { gone("pass", true); againLink(false); } else {
      const pl = passLine(info);
      if (pl !== null) $("passtext").textContent = pl ? pl : "No passes left today.";
      againLink(isWeb(url) && pl !== "");
    }
    showNumbers(info);
  }
  // "This is study" isn't offered for a site an off-task rule covers. An older program doesn't say:
  // then the button stays, and the program answers a press with its reason.
  if (info.canMarkStudy === false) gone("markbox", true);
  const b = String(info.backURL || "");
  // never go back to the page that was blocked, or to this page
  if (isWeb(b) && !(url && sameAddress(b, url))) {
    backURL = b;
    $("back").textContent = backLabel(b);
    $("back").title = b.slice(0, 300);
    // The study page's title, on one small line under the numbers (cut with "…" by the page's CSS).
    const title = String(info.backTitle || "").replace(/\s+/g, " ").trim().slice(0, 200);
    $("page").textContent = title;
    $("page").title = title;
    hide("page", !title);
  }
}

const loaded = ask({ type: "block", port: +port, site: url }).then(show);

// The focus countdown moves every second; once a minute the page asks again, to stay true.
if (typeof setInterval === "function") {
  setInterval(tickFocus, 1000);
  setInterval(() => { if (focusEndsAt) { refetched = false; ask({ type: "block", port: +port, site: url }).then(show); } }, 60000);
}

$("back").onclick = async () => {
  $("back").disabled = true;
  await loaded;
  const res = await ask({ type: "leave", url: backURL });
  if (!res || !res.ok) {
    $("back").disabled = false;
    $("ends").textContent = "This tab couldn't be moved. Close it, or open a new tab.";
  }
};

// markClick: "This is study" (only a real click). "Not study" isn't offered here: the site is off-task already.
function markClick(e, study) {
  if (!e || !e.isTrusted) return;
  $("study").disabled = true;
  $("marknote").textContent = "Saving…";
  ask({ type: "mark", host, study, port: +port }).then((res) => {
    $("marknote").textContent = res && res.text ? res.text : "Study Guard isn't answering on this laptop right now. Nothing was changed.";
    if (!res || !res.ok) $("study").disabled = false;
  });
}
$("study").onclick = (e) => markClick(e, true);
