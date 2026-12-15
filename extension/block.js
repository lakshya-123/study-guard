"use strict";
// The page Study Guard shows in place of a blocked tab. It asks the program (GET /api/block, through the
// background script) for the real reason and when it ends, and offers "Back to study" and one-tap marking.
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

if (hint) $("reason").textContent = hint;
$("url").textContent = url;
$("open").href = "http://127.0.0.1:" + port + "/";
// Only web addresses go back into the tab.
if (isWeb(url)) $("again").href = url; else $("again").style.display = "none";

let host = "";
try {
  const x = new URL(url);
  if (x.protocol === "http:" || x.protocol === "https:") host = x.hostname.toLowerCase();
} catch (e) { /* not a web address */ }
if (!host) $("markbox").style.display = "none";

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

function show(info) {
  const ends = $("ends");
  if (!info || !info.ok) {
    ends.textContent = info && info.text ? info.text : NOT_ANSWERING;
    return;
  }
  const reason = info.reason || "";
  const until = String(info.endsText || "").trim();
  if (!reason) {
    $("reason").textContent = "This page isn't blocked now";
    ends.textContent = "Press \"Try this page again\" to open it.";
    $("pass").style.display = "none";
  } else {
    $("reason").textContent = HEADS[reason] || hint || "This page is blocked";
    if (reason === "night") ends.textContent = until ? "It lasts " + until + "." : "";
    else if (reason === "limit" || reason === "focus") ends.textContent = (until ? "Off-task sites stay blocked " + until + ". " : "") + "Study sites still open.";
    else ends.textContent = until ? sentence("blocked " + until + ".") : "";
    if (reason !== "limit") $("pass").style.display = "none";
  }
  const b = String(info.backURL || "");
  // never go back to the page that was blocked, or to this page
  if (isWeb(b) && !(url && sameAddress(b, url))) backURL = b;
}

const loaded = ask({ type: "block", port: +port }).then(show);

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
