"use strict";
// The toolbar popup: the same two numbers as the app's Today screen, from the same answer and the same
// rule (whole minutes, floored; left = limit - used). The background works them out; this only shows them.
const $ = (id) => document.getElementById(id);
const pct = (a, b) => (b > 0 ? Math.max(0, Math.min(100, (a / b) * 100)) : 0);
const clock = (sec) => Math.floor(sec / 60) + ":" + String(sec % 60).padStart(2, "0");

const BLOCKED = {
  limit: "Off-task sites are blocked for the rest of today. Study sites still open.",
  focus: "Focus block on. Off-task sites are blocked until it ends.",
  night: "Night lock is on. Off-task sites are blocked.",
};

// line: one sentence for the state, or nothing on an ordinary day.
function line(a) {
  if (a.blocking) return BLOCKED[a.blockReason] || "Off-task sites are blocked now. Study sites still open.";
  if (a.passLeftSec > 0) return "Pass: " + clock(a.passLeftSec) + " left. Then off-task sites block again.";
  if (a.watchOnly) return "Practice day: nothing is blocked today.";
  if (a.offLeftMin > 0 && a.offLeftMin <= 10) return "When it runs out, off-task sites are blocked until the day starts.";
  return "";
}

let marking = false;
function render(s) {
  const conn = $("conn");
  const port = (s && s.answer && s.answer.uiPort) || (s && s.port) || 47615;
  $("open").href = "http://127.0.0.1:" + port + "/";
  if (!s || !s.ok || !s.answer) {
    conn.className = "conn off";
    $("state").textContent = "Not running";
    $("stats").hidden = true;
    $("site").hidden = true;
    $("detail").textContent = "Study Guard isn't answering on this laptop. Open it from the Start menu; this window updates by itself.";
    return;
  }
  const a = s.answer;
  conn.className = "conn on";
  $("state").textContent = "Connected";
  $("stats").hidden = false;
  $("study").textContent = a.studyText;
  $("goal").textContent = a.goalMin ? "of " + a.goalText + " goal" : "";
  $("studybar").style.width = pct(a.studyMin, a.goalMin) + "%";
  $("studybar").parentNode.hidden = !a.goalMin;
  const lvl = a.level === "amber" || a.level === "red" ? a.level : "";
  $("left").textContent = a.offLeftMin <= 0 && a.overMin > 0 ? a.overText : a.leftText;
  $("left").className = "v " + lvl;
  $("used").textContent = a.usedText;
  $("offbar").style.width = pct(a.offUsedMin, a.limitMin) + "%";
  $("offbar").className = "fill " + lvl;
  $("detail").textContent = line(a);
  const site = s.site;
  if (!marking) {
    $("site").hidden = !(site && site.offTask && site.canMarkStudy);
    if (site) $("siteq").textContent = site.host + " counts as off-task. Is it part of your study?";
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
