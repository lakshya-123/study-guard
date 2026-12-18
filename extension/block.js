"use strict";
// The page Study Guard shows in place of a blocked tab. It asks the program (GET /api/block, through the
// background script) for the real reason and when it ends, and offers "Back to <last study page>" and
// one-tap marking. Its layout and words match the native block window: state bar, big message, the two
// numbers, one primary button.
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

function state(name) {
  if (document.body) document.body.className = name;
}
function hide(id, yes) {
  const e = $(id);
  if (e) e.hidden = !!yes;
}

if (hint) $("reason").textContent = hint;
// The site, not the whole address: the address can be long and says nothing more.
$("url").textContent = shownHost || url.slice(0, 120);
$("open").href = "http://127.0.0.1:" + port + "/";
// Only web addresses go back into the tab.
if (isWeb(url)) $("again").href = url; else $("again").style.display = "none";
if (!host) $("markbox").style.display = "none";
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

// clockIn: the "3:30 PM" in an end text, as whole minutes from now (within the next 12 hours), or -1.
function clockIn(text, now) {
  const m = /(\d{1,2}):(\d{2})\s*([AP])M/i.exec(String(text || ""));
  if (!m) return -1;
  let h = +m[1] % 12;
  if (/p/i.test(m[3])) h += 12;
  const at = new Date(now.getTime());
  at.setHours(h, +m[2], 0, 0);
  let d = (at.getTime() - now.getTime()) / 60000;
  if (d < -1) d += 24 * 60;
  // floored, like every other number: never promise more time than there is
  return d >= 0 && d <= 12 * 60 ? Math.floor(d) : -1;
}
const clockOf = (text) => { const m = /(\d{1,2}:\d{2})\s*([AP]M)/i.exec(String(text || "")); return m ? m[1] + " " + m[2].toUpperCase() : ""; };

// fmtLeft: minutes in the app's one format ("28 min", "1h 05m").
function fmtLeft(min) { return min < 60 ? min + " min" : Math.floor(min / 60) + "h " + String(min % 60).padStart(2, "0") + "m"; }

let focusEnds = "";
function showNumbers(info) {
  const reason = info.reason || "";
  const studied = String(info.studyText || "");
  const until = String(info.endsText || "");
  let k = "", v = "";
  if (reason === "focus") {
    const left = clockIn(until, new Date());
    focusEnds = until;
    k = clockOf(until) ? "Focus ends at " + clockOf(until) : "Focus block";
    v = left >= 0 ? fmtLeft(left) + " left" : clockOf(until);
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
  $("nums").className = "nums" + (studied && v ? "" : " one");
}

// passLine: "2 passes left (5 min each)" when the program says how many; else the general words stay.
function passLine(info) {
  const n = info.passesLeft;
  if (typeof n !== "number") return "";
  if (n <= 0) return "No passes left today.";
  const each = typeof info.passMin === "number" && info.passMin > 0 ? " (" + info.passMin + " min each)" : "";
  return n + (n === 1 ? " pass" : " passes") + " left" + each + ". Get one in Study Guard, then press \"Try this page again\".";
}

function backLabel(info, b) {
  const title = String(info.backTitle || "").trim();
  if (title) return "Back to " + (title.length > 40 ? title.slice(0, 39).trimEnd() + "…" : title);
  try {
    const h = new URL(b).hostname.replace(/^www\./, "");
    if (h) return "Back to " + h;
  } catch (e) { /* not a web address */ }
  return "Back to study";
}

function show(info) {
  const ends = $("ends");
  if (!info || !info.ok) {
    state("down");
    ends.textContent = info && info.text ? info.text : NOT_ANSWERING;
    return;
  }
  const reason = info.reason || "";
  const until = String(info.endsText || "").trim();
  if (!reason || reason === "other") {
    state("clear");
    $("reason").textContent = "This page isn't blocked now";
    ends.textContent = "Press \"Try this page again\" to open it.";
    $("pass").style.display = "none";
  } else {
    state(HEADS[reason] ? reason : "limit");
    $("reason").textContent = HEADS[reason] || hint || "This page is blocked";
    if (reason === "night") ends.textContent = until ? "It lasts " + until + "." : "";
    else if (reason === "limit" || reason === "focus") ends.textContent = (until ? "Off-task sites stay blocked " + until + ". " : "") + "Study sites still open.";
    else ends.textContent = until ? sentence("blocked " + until + ".") : "";
    if (reason !== "limit") $("pass").style.display = "none";
    else if (passLine(info)) $("pass").textContent = passLine(info);
    showNumbers(info);
  }
  // "This is study" isn't offered for a site an off-task rule covers. An older program doesn't say:
  // then the buttons stay, and the program answers a press with its reason.
  if (info.canMarkStudy === false) $("markbox").style.display = "none";
  const b = String(info.backURL || "");
  // never go back to the page that was blocked, or to this page
  if (isWeb(b) && !(url && sameAddress(b, url))) {
    backURL = b;
    $("back").textContent = backLabel(info, b);
    $("back").title = b.slice(0, 300);
  }
}

const loaded = ask({ type: "block", port: +port, site: url }).then(show);

// Keep the focus countdown true while the page stays open.
if (typeof setInterval === "function") {
  setInterval(() => {
    if (!focusEnds) return;
    const left = clockIn(focusEnds, new Date());
    if (left >= 0) $("until").textContent = fmtLeft(left) + " left";
  }, 15000);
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

function markClick(e, study) {
  if (!e || !e.isTrusted) return;
  $("study").disabled = $("notstudy").disabled = true;
  $("marknote").textContent = "Saving…";
  ask({ type: "mark", host, study, port: +port }).then((res) => {
    $("marknote").textContent = res && res.text ? res.text : "Study Guard isn't answering on this laptop right now. Nothing was changed.";
    if (!res || !res.ok) $("study").disabled = $("notstudy").disabled = false;
  });
}
$("study").onclick = (e) => markClick(e, true);
$("notstudy").onclick = (e) => markClick(e, false);
