"use strict";
// The toolbar popup: the same two numbers as the app's Today screen, from the same answer and the same
// rule (whole minutes, floored; left = limit - used). The background works them out; this only shows them.
const $ = (id) => document.getElementById(id);
const pct = (a, b) => (b > 0 ? Math.max(0, Math.min(100, (a / b) * 100)) : 0);
// countdown: "3:24", "12:30", "1:02:03": the app's format for timers.
const countdown = (sec) => {
  const s = Math.max(0, Math.floor(sec));
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(s % 60).padStart(2, "0");
  return h ? h + ":" + String(m).padStart(2, "0") + ":" + x : m + ":" + x;
};
// passLenSec: how long a pass lasts (Settings: "Each pass lasts"), 5 min when the program doesn't say.
const passLenSec = (a) => Math.max(60, (typeof a.passMin === "number" && a.passMin > 0 ? a.passMin : 5) * 60);
const minText = (m) => (m < 60 ? m + " min" : Math.floor(m / 60) + "h " + String(m % 60).padStart(2, "0") + "m");

// line: one sentence for the state, or nothing on an ordinary day. "until 4 AM": the hour the day starts,
// as everywhere else (never "for the rest of today" or "until the day starts").
function line(a) {
  const until = a.untilText || "4\u00a0AM";
  if (a.blocking) {
    if (a.blockReason === "focus") return "Focus block on. Off-task sites are blocked until it ends.";
    if (a.blockReason === "night") return "Night lock is on. Off-task sites are blocked.";
    return "Off-task sites are blocked until " + until + ". Study sites still open.";
  }
  if (a.passLeftSec > 0) return "Time on off-task sites still adds up. When the pass ends, they block again.";
  if (a.watchOnly) return "Practice day: nothing is blocked today.";
  if (a.remind && a.offLeftMin <= 0) return "Nothing is blocked: you get reminders only.";
  if (a.offLeftMin > 0 && a.offLeftMin <= 10) {
    return a.remind || a.mode === "remind" ? "When it runs out, nothing is blocked: you get reminders only." : "When it runs out, off-task sites are blocked until " + until + ".";
  }
  return "";
}

// big: the stat's number with its unit in small type after it ("4 min" over, "3:33" left).
function big(id, value, unit) {
  const e = $(id);
  e.textContent = value;
  if (unit) {
    const u = document.createElement("span");
    u.className = "u";
    u.textContent = " " + unit;
    e.appendChild(u);
  }
}

let marking = false;
function render(s) {
  const conn = $("conn");
  const port = (s && s.answer && s.answer.uiPort) || (s && s.port) || 47615;
  $("open").href = "http://127.0.0.1:" + port + "/";
  $("focus").href = "http://127.0.0.1:" + port + "/#focus";
  if (!s || !s.ok || !s.answer) {
    conn.className = "conn off";
    $("state").textContent = "Not running";
    $("stats").hidden = true;
    $("site").hidden = true;
    $("focus").hidden = true;
    $("detail").textContent = "Study Guard isn't answering on this laptop. Open it from the Start menu; this window updates by itself.";
    return;
  }
  const a = s.answer;
  conn.className = "conn on";
  $("state").textContent = "Connected";
  $("stats").hidden = false;
  $("study").textContent = a.studyText;
  $("goal").textContent = a.goalMin ? "of " + a.goalText : "";
  $("studybar").style.width = pct(a.studyMin, a.goalMin) + "%";
  $("studybar").parentNode.hidden = !a.goalMin;
  const lvl = a.level === "amber" || a.level === "red" ? a.level : "";
  if (a.passLeftSec > 0 && !a.blocking) {
    // A pass: its countdown, amber, like the pill and the app ("Pass open · 3:33 left · 1 pass left today").
    $("leftk").textContent = "Pass open";
    big("left", countdown(a.passLeftSec), "left");
    $("left").className = "v amber";
    $("used").textContent = typeof a.passesLeft === "number" ? (a.passesLeft ? a.passesLeft + (a.passesLeft === 1 ? " pass" : " passes") + " left today" : "No passes left today") : a.usedText;
    // The bar drains with the pass, as on the app's hero: time left of the pass's length.
    $("offbar").style.width = pct(a.passLeftSec, passLenSec(a)) + "%";
    $("offbar").className = "fill amber";
  } else if (a.blocking && a.blockReason === "limit") {
    $("leftk").textContent = "Off-task time";
    big("left", "Blocked", "");
    $("left").className = "v red";
    $("used").textContent = a.usedText;
    $("offbar").style.width = "100%";
    $("offbar").className = "fill red";
  } else {
    const over = a.offLeftMin <= 0 && a.overMin > 0;
    // Over the limit: "4 min over", as on the app's Today screen (amber when nothing is blocked).
    $("leftk").textContent = over ? "Off-task time" : "Off-task left";
    if (over) big("left", minText(a.overMin), "over"); else big("left", minText(a.offLeftMin), "");
    $("left").className = "v " + lvl;
    $("used").textContent = a.usedText;
    $("offbar").style.width = (over ? 100 : pct(a.offUsedMin, a.limitMin)) + "%";
    $("offbar").className = "fill " + lvl;
  }
  $("detail").textContent = line(a);
  // A focus block is one press away, except while something already blocks off-task sites.
  $("focus").hidden = !!a.blocking;
  const site = s.site;
  if (!marking) {
    $("site").hidden = !(site && site.offTask && site.canMarkStudy);
    if (site) $("siteq").textContent = (site.name || site.host) + " counts as off-task. Is it part of your study?";
  }
}

let siteHost = "";
function refresh() {
  try {
    chrome.runtime.sendMessage({ type: "status" }, (s) => {
      if (chrome.runtime.lastError) s = null;
      if (s && s.site) siteHost = s.site.markHost;
      render(s);
    });
  } catch (e) {
    render(null);
  }
}

function mark(e, study) {
  if (!e || !e.isTrusted || !siteHost) return;
  marking = true;
  $("markstudy").disabled = $("marknot").disabled = true;
  $("sitenote").textContent = "Saving…";
  chrome.runtime.sendMessage({ type: "mark", host: siteHost, study }, (res) => {
    const err = chrome.runtime.lastError;
    $("sitenote").textContent = !err && res && res.text ? res.text : "Study Guard isn't answering on this laptop right now. Nothing was changed.";
    if (err || !res || !res.ok) { $("markstudy").disabled = $("marknot").disabled = false; marking = false; }
  });
}
$("markstudy").onclick = (e) => mark(e, true);
$("marknot").onclick = (e) => mark(e, false);

refresh();
// The numbers move while the popup is open.
setInterval(refresh, 1000);
