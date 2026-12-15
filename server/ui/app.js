"use strict";
// Study Guard screens. Talks only to the agent on this same address.

const $ = (s, el = document) => el.querySelector(s);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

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

// ---------- formatting ----------
function fmtMs(ms) {
  const m = Math.floor(Math.max(0, ms || 0) / 60000);
  if (m < 60) return m + " min";
  return Math.floor(m / 60) + "h " + String(m % 60).padStart(2, "0") + "m";
}
// fmtGoal: "12h", "7h 30m".
function fmtGoal(min) {
  min = Math.max(0, Math.round(min || 0));
  if (min < 60) return min + " min";
  return Math.floor(min / 60) + "h" + (min % 60 ? " " + String(min % 60).padStart(2, "0") + "m" : "");
}
function fmtSmall(ms) { return ms > 0 && ms < 60000 ? "less than 1 min" : fmtMs(ms); }
function fmtClock(iso) {
  const d = new Date(iso);
  if (isNaN(d)) return "";
  return d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
}
function fmtHour(h) { const x = ((h % 24) + 24) % 24; return (x % 12 || 12) + " " + (x < 12 ? "AM" : "PM"); }
function minToHHMM(m) { return String(Math.floor(m / 60)).padStart(2, "0") + ":" + String(m % 60).padStart(2, "0"); }
function hhmmToMin(v) { const [h, m] = String(v || "0:0").split(":").map(Number); return ((h || 0) * 60 + (m || 0)) % 1440; }
function plural(n, one, many) { return n + " " + (n === 1 ? one : many); }
function toast(msg) {
  const t = $("#toast");
  t.textContent = msg;
  t.style.display = "block";
  clearTimeout(toast._t);
  toast._t = setTimeout(() => (t.style.display = "none"), 5000);
}

const BUCKETS = [
  ["study", "Study"], ["offtask", "Off-task"], ["untracked", "Not tracked"], ["essential", "Essential"], ["away", "Away"],
];
const bucketName = (b) => (BUCKETS.find((x) => x[0] === b) || [b, b === "off" ? "Not counted" : b])[1];
const REASON = { limit: "Off-task time is used up for today", focus: "Focus block running", night: "Night lock is on" };

// ---------- state ----------
let snap = null; // last good /api/snap
let conn = "starting"; // starting | ok | paused | down
let connMsg = "";
let fails = 0;
let view = "today";
let viewArg = "";
let dirty = false; // a form has unsaved edits
let draft = null;
let placeholder = true; // #main shows a "starting / paused" message, not a screen
let lastTodayHtml = null;
let lastTodayKey = "";
let pointerDown = false;
let review = null; // /api/review rows during the watch-only day
let markMsg = ""; // the server's answer to the last mark, shown on Today
let info = null; // /api/info, for Setup and Help
let pendingOpen = ""; // "focus" or "offline" from #focus / #offline, opened once a snapshot is in
let setupMsg = "";
let restoreKey = ""; // the control that started an action, focused again after the redraw

document.addEventListener("pointerdown", () => { pointerDown = true; }, true);
for (const ev of ["pointerup", "pointercancel"]) document.addEventListener(ev, () => { pointerDown = false; }, true);
window.addEventListener("blur", () => { pointerDown = false; });

const dialogOpen = () => !!document.querySelector("dialog[open]");
function focusInMain() {
  const a = document.activeElement;
  return !!(a && a !== document.body && a !== $("#main") && $("#main").contains(a));
}

// ---------- connection state (D4) ----------
function placeholderHtml() {
  if (conn === "paused") return `<div class="banner calm"><b>Paused on this account</b>${esc(connMsg || "Another account on this laptop is using Study Guard right now.")} This page comes back by itself.</div>`;
  if (fails >= 10) return `<div class="banner amber"><b>Still starting…</b>Study Guard hasn't answered yet. This page keeps trying by itself. If this lasts more than a few minutes, open Study Guard from the Start menu, or restart the laptop.</div>`;
  return `<div class="banner"><b>Starting…</b>Study Guard is getting ready. This page connects by itself in a few seconds.</div>`;
}
function showPlaceholder() {
  $("#main").innerHTML = placeholderHtml();
  placeholder = true;
  lastTodayHtml = null;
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
  st.innerHTML = `<div class="banner amber"><b>Study Guard isn't answering right now</b>It may be restarting. What you see may be a few seconds old; this page reconnects by itself.</div>`;
}

// ---------- Today ----------
function paceLine(s) {
  const p = s.pace || {};
  if (p.text) return p.text;
  if (p.needPerHourMin > 0) return `You need ${p.needPerHourMin} min of study per remaining hour.`;
  return "";
}

function offMeterClass(used, lim) {
  if (lim > 0 && used >= lim) return "over";
  if (used >= Math.max(0, lim - 10 * 60000)) return "warn";
  return "";
}

function isSiteName(n) {
  n = String(n || "");
  if (!/^[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(n)) return false;
  const last = n.slice(n.lastIndexOf(".") + 1).toLowerCase();
  return !["pdf", "exe", "txt", "doc", "docx", "ppt", "pptx", "xls", "xlsx", "html", "htm", "epub", "djvu", "png", "jpg", "jpeg", "mp4", "mkv", "md", "lnk", "zip"].includes(last);
}

function markButtons(name, bucket, key) {
  const s = snap;
  const noMarks = !s.watchOnly && s.marksLeft <= 0;
  const mine = (s.marked || []).includes(name);
  const studyDis = bucket === "study" || mine || noMarks;
  const why = bucket === "study" ? "Already counts as study" : mine ? "Already marked today" : noMarks ? "No marks left today" : "";
  return `<button class="small" data-act="mark" data-study="1" data-host="${esc(name)}" data-key="${esc(key)}-s" aria-label="Mark ${esc(name)} as study" ${studyDis ? "disabled" : ""} ${why ? `title="${esc(why)}"` : ""}>Study</button>
    <button class="small" data-act="mark" data-study="0" data-host="${esc(name)}" data-key="${esc(key)}-n" aria-label="Mark ${esc(name)} as not study" ${bucket === "offtask" ? "disabled" : ""}>Not study</button>`;
}

function marksLeftLine() {
  const s = snap;
  if (s.watchOnly) return `Watch-only day: what you mark applies at once and doesn't use up your ${s.marksLeft || 3} marks a day.`;
  return `<b>${plural(s.marksLeft, "mark", "marks")} left today.</b> "Study" stops the charge for the rest of today (no study credit) and counts the site as study from tomorrow. It can't be used for sites on your off-task list. "Not study" applies at once.`;
}

function reviewTable(rows, keyPrefix) {
  if (!rows || !rows.length) return `<p class="muted">Nothing to review yet.</p>`;
  const body = rows.map((r, i) => {
    const mine = r.marked || (snap.marked || []).includes(r.name);
    const acts = r.kind === "site" ? markButtons(r.name, r.bucket, keyPrefix + i) : `<a href="#list">Change on the Study list</a>`;
    return `<tr><td>${esc(r.name)}${mine ? ` <span class="pill mine">Marked by you</span>` : ""}</td><td>${r.kind === "site" ? "Site" : "Program"}</td><td><span class="pill ${esc(r.bucket)}">${esc(bucketName(r.bucket))}</span></td><td class="num">${fmtSmall((r.seconds || 0) * 1000)}</td><td class="acts">${acts}</td></tr>`;
  }).join("");
  return `<div class="scroll"><table><thead><tr><th scope="col">Site or program</th><th scope="col">Type</th><th scope="col">Counted as</th><th scope="col">Time</th><th scope="col"><span class="sr">Change</span></th></tr></thead><tbody>${body}</tbody></table></div>`;
}

function todayHtml(s) {
  const ms = s.ms || {};
  const study = ms.study || 0;
  const goal = (s.goalMin || 0) * 60000;
  const used = s.offUsedMs || 0;
  const lim = (s.limitMin || 0) * 60000;
  const left = Math.max(0, lim - used);
  const offPct = lim > 0 ? Math.min(100, (used / lim) * 100) : 100;
  const set = s.settings || {};
  const dayStart = fmtHour(set.dayStartHour ?? 4);
  const banners = [];
  if (s.watchOnly) banners.push(`<div class="banner amber"><b>Watch-only today</b>Study Guard is counting but not blocking anything until ${esc(dayStart)}, so you can check that it sorts your time correctly. <button data-act="enforceNow" data-key="enforceNow">Start blocking now</button></div>`);
  if (!s.extConnected) banners.push(`<div class="banner red"><b>${s.extEverSeen ? "Chrome extension not connected" : "Connect the Chrome extension"}</b>Until it is, time in Chrome counts as off-task. <a href="#help" data-key="extHelp">See the steps</a>.</div>`);
  if (s.prompt) banners.push(`<div class="banner"><b>Were you studying while away?</b>You were away for ${fmtMs(s.prompt.ms)}. If you were reading a book or solving on paper, that time can count as study (marked as your own report). <div class="row" style="margin-top:8px"><button data-act="awayYes" data-key="awayYes">Yes, I was studying</button><button data-act="awayNo" data-key="awayNo">No</button></div></div>`);
  if (s.blocking) banners.push(`<div class="banner red"><b>${esc(REASON[s.blockReason] || "Blocking")}</b>Off-task sites and programs are blocked${s.focusUntil ? " until " + fmtClock(s.focusUntil) : s.blockReason === "limit" ? " until " + esc(dayStart) : ""}. Study sites still open.</div>`);
  if (s.passUntil) banners.push(`<div class="banner amber"><b>Pass open until ${fmtClock(s.passUntil)}</b>Off-task time still counts.</div>`);
  if (s.offline) banners.push(`<div class="banner"><b>Offline study: ${esc(s.offline.subject)}${s.offline.paused ? " (paused)" : ""}</b>Next check at ${fmtClock(s.offline.nextCheck)}. <div class="row" style="margin-top:8px"><button data-act="offConfirm" data-key="offConfirm">I'm still studying</button><button data-act="offPause" data-key="offPause">${s.offline.paused ? "Resume" : "Pause"}</button><button data-act="offStop" data-key="offStop">Stop</button></div></div>`);
  if (s.pending) banners.push(`<div class="banner"><b>Some setting changes start tomorrow (${esc(s.pendingFrom)})</b>Changes that loosen the rules wait a day. <button data-act="cancelPending" data-key="cancelPending">Cancel them</button></div>`);
  if (s.clockChanges > 0) banners.push(`<div class="banner amber"><b>The clock was changed ${plural(s.clockChanges, "time", "times")} today</b>Study Guard kept counting with the real time.</div>`);

  const cur = s.current || {};
  const curText = cur.bucket ? `${esc((cur.now && cur.now.label) || "")} · <span class="pill ${esc(cur.bucket)}">${esc(bucketName(cur.bucket))}</span>${cur.now && cur.now.why ? ` <span class="muted">(${esc(cur.now.why)})</span>` : ""}` : "—";
  const list = (xs) => (xs || []).map((i) => `<div><span>${esc(i.label)}</span><b>${fmtMs(i.ms)}</b></div>`).join("") || `<p class="muted">Nothing yet.</p>`;
  const passesLeft = Math.max(0, (s.passesPerDay || 0) - (s.passesUsed || 0));
  const meter = offMeterClass(used, lim);
  const totals = [];
  if (s.selfMs) totals.push(`Offline, as you reported it: ${fmtMs(s.selfMs)} (included in study)`);
  if (s.faultMs > 0) totals.push(`Study Guard's own fault: ${fmtSmall(s.faultMs)} (not counted)`);

  let rev = "";
  if (s.watchOnly) {
    rev = `<div class="card" style="margin-top:14px"><h2>Review your day</h2>
      <p class="muted">Today is watch-only. Check that each site and program is counted the way you want. ${marksLeftLine()}</p>
      ${markMsg ? `<p class="banner calm" role="status">${esc(markMsg)}</p>` : ""}
      ${review === null ? `<p class="muted">Loading…</p>` : reviewTable(review, "rv")}</div>`;
  }

  return `${banners.join("")}
  <div class="grid">
    <div class="card"><h2>Studied today</h2>
      <div class="big">${fmtMs(study)} <small>of ${fmtGoal(s.goalMin)}</small></div>
      <div class="bar" role="img" aria-label="Study ${fmtMs(study)} of ${fmtGoal(s.goalMin)}"><i style="width:${goal ? Math.min(100, (study / goal) * 100) : 0}%"></i></div>
      <div>${esc(paceLine(s))}</div>
      ${s.selfMs ? `<div class="muted small">Includes ${fmtMs(s.selfMs)} offline, as you reported it.</div>` : ""}
    </div>
    <div class="card"><h2>Off-task time</h2>
      <div class="big">${fmtMs(used)} <small>of ${s.limitMin} min</small></div>
      <div class="bar off ${meter}" role="img" aria-label="Off-task ${fmtMs(used)} of ${s.limitMin} min"><i style="width:${offPct}%"></i></div>
      <div class="muted">${used >= lim ? (s.mode === "block" ? `Used up. Off-task sites and programs are blocked until ${esc(dayStart)}.` : "Past your limit. You'll get reminders.") : fmtMs(left) + " left today."}${ms.untracked ? ` Includes ${fmtMs(ms.untracked)} not tracked (Study Guard couldn't see what was in front).` : ""}</div>
    </div>
    <div class="card"><h2>Right now</h2>
      <div>${curText}</div>
      <div class="row" style="margin-top:12px">
        <button class="primary" data-act="focus" data-key="focusBtn" ${s.focusUntil ? "disabled" : ""}>${s.focusUntil ? "Focus until " + fmtClock(s.focusUntil) : "Start a " + (set.focusMin || 50) + "-min focus block"}</button>
        <button data-act="offline" data-key="offBtn" ${s.offline || !set.offlineEnabled ? "disabled" : ""}>Offline study</button>
        <button data-act="pass" data-key="passBtn" ${!s.blocking || s.blockReason === "focus" || passesLeft === 0 ? "disabled" : ""}>Get a pass (${passesLeft} left)</button>
      </div>
    </div>
  </div>
  <div class="card" style="margin-top:14px"><h2>Today's timeline</h2>${timelineBar(s.timeline)}
    <div class="legend">${BUCKETS.map((b) => `<span><i class="dot b-${b[0]}"></i>${b[1]} ${fmtMs(ms[b[0]] || 0)}</span>`).join("")}</div>
    ${totals.length ? `<p class="totals">${totals.map(esc).join(" · ")}</p>` : ""}</div>
  ${rev}
  <div class="grid" style="margin-top:14px">
    <div class="card list"><h2>Subjects</h2>${list(s.subjects)}</div>
    <div class="card list"><h2>Study time went to</h2>${list(s.studyTop)}</div>
    <div class="card list"><h2>Off-task time went to</h2>${list(s.offTop)}</div>
  </div>`;
}

// todayKey: things that must show at once even while focus is in the page (the away prompt, a block, ...).
function todayKey(s) {
  return JSON.stringify([s.prompt && s.prompt.id, s.blocking, s.blockReason, !!s.offline, s.offline && s.offline.paused, s.watchOnly, s.extConnected, !!s.pending, !!s.passUntil, !!s.focusUntil]);
}

// renderToday redraws Today only when something changed, and not while he is pressing or using a control (D3).
function renderToday(force) {
  if (!snap) return showPlaceholder();
  const main = $("#main");
  const html = todayHtml(snap);
  const key = todayKey(snap);
  if (!force && !placeholder) {
    if (html === lastTodayHtml) return;
    if (pointerDown || dialogOpen()) return;
    if (focusInMain() && key === lastTodayKey) return;
  }
  const a = document.activeElement;
  const fk = (a && main.contains(a) ? a.dataset.key : "") || restoreKey;
  restoreKey = "";
  main.innerHTML = html;
  lastTodayHtml = html;
  lastTodayKey = key;
  placeholder = false;
  if (fk) {
    const el = main.querySelector(`[data-key="${CSS.escape(fk)}"]`);
    if (el && !el.disabled) el.focus({ preventScroll: true });
  }
}

function timelineBar(segs) {
  if (!segs || !segs.length) return `<div class="timeline"></div><p class="muted">Nothing recorded yet.</p>`;
  const start = new Date(segs[0].s).getTime();
  const end = new Date(segs[segs.length - 1].e).getTime();
  const span = Math.max(1, end - start);
  let html = "";
  for (const g of segs) {
    const w = ((new Date(g.e) - new Date(g.s)) / span) * 100;
    if (!(w > 0)) continue;
    html += `<i class="b-${esc(g.b)}" style="width:${w.toFixed(3)}%" title="${esc(fmtClock(g.s) + "–" + fmtClock(g.e) + " " + bucketName(g.b) + (g.l ? ": " + g.l : ""))}"></i>`;
  }
  return `<div class="timeline" role="img" aria-label="Timeline from ${esc(fmtClock(segs[0].s))} to ${esc(fmtClock(segs[segs.length - 1].e))}">${html}</div><div class="muted small" style="margin-top:4px">${fmtClock(segs[0].s)} to ${fmtClock(segs[segs.length - 1].e)}</div>`;
}

// ---------- actions ----------
async function act(path, body, msg) {
  await api(path, body);
  if (msg) toast(msg);
  await refresh(true);
}

let askResolve = null;
function ask(title, text, okLabel, cancelFirst) {
  $("#askTitle").textContent = title;
  $("#askText").textContent = text;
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
  const m = snap.settings.focusMin;
  if (await ask("Start a focus block?", `For ${m} minutes, off-task sites and programs are blocked. It can't be stopped early, and passes don't work during it.`, `Start ${m} minutes`)) {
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
    await renderCheck(viewArg, said);
    window.scrollTo(0, y);
    const again = $(`[data-key="${CSS.escape(btn.dataset.key)}"]`);
    if (again && !again.disabled) again.focus({ preventScroll: true });
  }
}

const ACTIONS = {
  enforceNow: async () => { if (await ask("Start blocking now?", "The watch-only day ends now and the limit starts to apply. This can't be undone today.", "Start blocking", true)) await act("/api/enforce-now", {}, "Blocking is on."); },
  awayYes: () => act("/api/away", { id: snap.prompt.id, yes: true }, "Counted as study (your own report)."),
  awayNo: () => act("/api/away", { id: snap.prompt.id, yes: false }),
  offConfirm: () => act("/api/offline/confirm", {}, "Thanks. Study Guard will ask again in about an hour."),
  offPause: () => act("/api/offline/pause", { pause: !snap.offline.paused }),
  offStop: () => act("/api/offline/stop", {}),
  cancelPending: async () => {
    await act("/api/settings/cancel", {}, "Tomorrow's changes cancelled.");
    if (view !== "today") { dirty = false; draft = null; await render(); }
  },
  focus: askFocus,
  offline: () => openOffline(),
  pass: () => openPass(),
  mark: (b) => doMark(b),
  setupSave: () => saveSetup(),
};
$("#main").addEventListener("click", async (ev) => {
  const b = ev.target.closest("[data-act]");
  if (!b || !$("#main").contains(b) || b.disabled) return;
  const fn = ACTIONS[b.dataset.act];
  if (!fn) return;
  ev.preventDefault();
  restoreKey = b.dataset.key || "";
  b.disabled = true;
  try { await fn(b); } catch (e) { toast(e.message); } finally { if (b.isConnected) b.disabled = false; }
});

function bind(sel, fn) {
  const el = $(sel);
  if (el) el.onclick = async () => { try { await fn(); } catch (e) { toast(e.message); } };
}

// ---------- Pass ----------
let passTimer = null;
async function openPass() {
  const d = $("#passDlg");
  $("#passErr").textContent = "";
  $("#passInput").value = "";
  $("#passSentence").textContent = snap.sentence;
  $("#passInfo").textContent = `A pass opens off-task sites and programs for ${snap.settings.passMin} minutes. You have ${snap.passesPerDay - snap.passesUsed} left today. Off-task time keeps counting.`;
  let r;
  try { r = await api("/api/pass/request", {}); } catch (e) { toast(e.message); return; }
  d.showModal();
  const ready = new Date(r.readyAt).getTime();
  const serverNow = new Date(snap.now).getTime();
  const offset = Date.now() - serverNow; // our clock vs Study Guard's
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

// ---------- Offline ----------
function openOffline() {
  if (!snap) return;
  if (snap.offline) { toast("Offline study is already running."); return; }
  if (!snap.settings.offlineEnabled) { toast("Offline study is turned off in Settings."); return; }
  const subs = Object.keys(snap.settings.keywords || {}).concat(["General"]);
  $("#offSubject").innerHTML = subs.map((x) => `<option>${esc(x)}</option>`).join("");
  $("#offErr").textContent = "";
  $("#offDlg").showModal();
}
$("#offCancel").onclick = () => $("#offDlg").close();
$("#offStart").onclick = async () => {
  try {
    await api("/api/offline/start", { subject: $("#offSubject").value });
    $("#offDlg").close();
    refresh(true);
  } catch (e) { $("#offErr").textContent = e.message; }
};

// ---------- Week ----------
async function renderWeek() {
  const days = await api("/api/week?n=7");
  const max = Math.max(1, ...days.map((d) => Math.max(d.goalMin * 60000 || 0, Object.values(d.ms || {}).reduce((a, b) => a + b, 0))));
  const cols = days.map((d) => {
    const parts = ["study", "essential", "offtask", "untracked", "away"].map((b) => `<i class="b-${b}" style="height:${(((d.ms || {})[b] || 0) / max) * 100}%" title="${bucketName(b)} ${fmtMs((d.ms || {})[b] || 0)}"></i>`).join("");
    const goal = d.goalMin ? `<div class="goal" style="bottom:${((d.goalMin * 60000) / max) * 100}%"></div>` : "";
    const wd = new Date(d.day + "T12:00:00").toLocaleDateString([], { weekday: "short", day: "numeric" });
    return `<div class="col"><div class="stack">${goal}${parts}</div><b>${fmtMs((d.ms || {}).study || 0)}</b><span class="muted">${esc(wd)}</span></div>`;
  }).join("");
  const rows = days.slice().reverse().map((d) => `<tr><td>${esc(d.day)}</td><td>${d.saved ? fmtMs((d.ms || {}).study || 0) : "—"}</td><td>${d.saved && d.selfMs ? fmtMs(d.selfMs) : "—"}</td><td>${d.saved ? fmtMs(((d.ms || {}).offtask || 0) + ((d.ms || {}).untracked || 0)) + (d.limitMin ? " / " + d.limitMin + " min" : "") : "—"}</td><td>${d.saved ? fmtMs((d.ms || {}).away || 0) : "—"}</td><td>${d.saved ? d.passes : "—"}</td><td>${(d.subjects || []).slice(0, 3).map((s) => esc(s.label)).join(", ")}</td><td>${d.saved ? `<a href="#check/${esc(d.day)}">Check</a>` : ""}</td></tr>`).join("");
  $("#main").innerHTML = `<div class="card"><h2>Last 7 days</h2><div class="week">${cols}</div>
  <div class="legend">${BUCKETS.map((b) => `<span><i class="dot b-${b[0]}"></i>${b[1]}</span>`).join("")}<span>Dashed line: study goal</span></div></div>
  <div class="card scroll" style="margin-top:14px"><table><thead><tr><th scope="col">Day</th><th scope="col">Study</th><th scope="col">Of it, offline (your report)</th><th scope="col">Off-task + not tracked</th><th scope="col">Away</th><th scope="col">Passes</th><th scope="col">Top subjects</th><th scope="col"><span class="sr">Record</span></th></tr></thead><tbody>${rows}</tbody></table></div>`;
}

// ---------- Check the record ----------
async function renderCheck(day, msg) {
  day = day || snap.day;
  const today = day === snap.day;
  const d = await api("/api/day?d=" + encodeURIComponent(day));
  let rv = null;
  if (today) { try { rv = await api("/api/review"); } catch (e) { rv = null; } }
  const sites = new Set((rv || []).filter((r) => r.kind === "site").map((r) => r.name));
  const segs = (d.segments || []).filter((g) => g.b !== "off" && new Date(g.e) - new Date(g.s) >= 1000);
  const rows = segs.slice(-400).reverse().map((g, i) => {
    const name = String(g.l || "").replace(/^Playing: /, "");
    const markable = today && !g.self && (sites.has(name) || isSiteName(name));
    return `<tr><td class="num">${fmtClock(g.s)}–${fmtClock(g.e)}</td><td class="num">${fmtSmall(new Date(g.e) - new Date(g.s))}</td><td><span class="pill ${esc(g.b)}">${esc(bucketName(g.b))}</span></td><td>${esc(g.l || "")}${g.sub ? ` <span class="muted">· ${esc(g.sub)}</span>` : ""}${g.self ? ` <span class="muted">(your report)</span>` : ""}${markable && (snap.marked || []).includes(name) ? ` <span class="pill mine">Marked by you</span>` : ""}</td><td class="muted">${esc(g.w || "")}</td><td class="acts">${markable ? markButtons(name, g.b, "seg" + i) : ""}</td></tr>`;
  }).join("");
  const titles = (d.titles || []).sort((a, b) => b.ms - a.ms).map((t) => `<div><span>${esc(t.l)}: ${esc(t.t)}</span><b>${fmtMs(t.ms)}</b></div>`).join("");
  const ev = (d.events || []).slice(-60).reverse().map((e) => `<div><span>${esc(e)}</span></div>`).join("");
  const extra = [];
  if (d.selfMs) extra.push(`Offline, as you reported it: ${fmtMs(d.selfMs)} (included in study)`);
  if (d.faultMs > 0) extra.push(`Study Guard's own fault: ${fmtSmall(d.faultMs)} (not counted)`);
  $("#main").innerHTML = `${today ? `<div class="card"><h2>Today by time: is each one right?</h2>
    <p class="muted">${marksLeftLine()}</p>
    ${msg ? `<p class="banner calm" role="status">${esc(msg)}</p>` : ""}
    ${rv ? reviewTable(rv, "ck") : `<p class="muted">Couldn't load the list.</p>`}</div>` : ""}
  <div class="card" style="${today ? "margin-top:14px" : ""}"><h2>Check the record: ${esc(day)}</h2>
  <p class="muted">Every stretch of time and why it was counted that way. If something is wrong, use the buttons${today ? "" : " on today's record"}, change it on the Study list, or report it on Help.</p>
  <div class="row"><label for="chkDay" class="sr">Day</label><input type="date" id="chkDay" value="${esc(day)}"><button id="chkGo">Show</button></div>
  ${timelineBar(segs)}
  ${extra.length ? `<p class="totals">${extra.map(esc).join(" · ")}</p>` : ""}
  <div class="scroll"><table style="margin-top:10px"><thead><tr><th scope="col">When</th><th scope="col">How long</th><th scope="col">Counted as</th><th scope="col">What</th><th scope="col">Why</th><th scope="col"><span class="sr">Change</span></th></tr></thead><tbody>${rows || `<tr><td colspan="6" class="muted">Nothing recorded.</td></tr>`}</tbody></table></div></div>
  ${titles ? `<div class="card list" style="margin-top:14px"><h2>Page titles (Claude pages and Gemini)</h2>${titles}</div>` : ""}
  ${ev ? `<div class="card list" style="margin-top:14px"><h2>Events</h2>${ev}</div>` : ""}`;
  placeholder = false;
  bind("#chkGo", () => { location.hash = "#check/" + $("#chkDay").value; });
}

// ---------- tomorrow's settings (D8) ----------
const SETTING_KEYS = ["limitMin", "mode", "passesPerDay", "passMin", "passWaitSec", "examName", "idleMin", "studyGoalMin", "dayEndMin", "focusMin", "offlineEnabled", "nightEnabled", "nightStartMin", "nightEndMin", "earnedEnabled", "earnedBaseMin", "earnedPerHourMin"];
function pendingDiffers(keys) {
  if (!snap || !snap.pending) return false;
  return keys.some((k) => JSON.stringify(snap.pending[k]) !== JSON.stringify(snap.settings[k]));
}
function pendingBanner(what) {
  return `<div class="banner amber" role="note"><b>You're editing the ${what} that start${what.endsWith("list") ? "s" : ""} tomorrow at ${esc(fmtHour(snap.settings.dayStartHour ?? 4))} (${esc(snap.pendingFrom)})</b>Today still uses the old ones. Looser changes always wait a day. <button data-act="cancelPending" data-key="cancelPending2">Cancel tomorrow's changes</button></div>`;
}

// ---------- Study list ----------
function cloneSettings() { return JSON.parse(JSON.stringify(snap.pending || snap.settings)); }

function renderList() {
  if (!draft || !dirty) draft = cloneSettings();
  const rows = draft.rules.map((r, i) => `<tr>
    <td><input type="checkbox" data-i="${i}" data-k="enabled" aria-label="On" ${r.enabled ? "checked" : ""}></td>
    <td>${r.kind === "app" ? "Program" : "Site"}</td>
    <td><input data-i="${i}" data-k="pattern" aria-label="Pattern" value="${esc(r.pattern)}" class="wide">${r.note ? `<div class="muted small">${esc(r.note)}</div>` : ""}</td>
    <td><select data-i="${i}" data-k="cat" aria-label="Counts as">${["study", "essential", "offtask"].map((c) => `<option value="${c}" ${r.cat === c ? "selected" : ""}>${{ study: "Study", essential: "Essential", offtask: "Off-task" }[c]}</option>`).join("")}</select></td>
    <td><input data-i="${i}" data-k="subject" aria-label="Subject" value="${esc(r.subject || "")}" placeholder="Auto" style="width:110px"></td>
    <td><input type="number" min="0" max="600" data-i="${i}" data-k="capMin" aria-label="Daily cap in minutes" value="${r.capMin || 0}" title="0 = no limit"></td>
    <td><button data-del="${i}" aria-label="Remove ${esc(r.pattern)}">✕</button></td></tr>`).join("");
  $("#main").innerHTML = `${pendingDiffers(["rules", "studyFolders", "anyPdfStudy"]) ? pendingBanner("study list") : ""}<div class="card"><h2>Study list</h2>
  <p class="muted">Anything not on this list counts as off-task. Site patterns: <b>claude.ai/artifact/*</b> or <b>*.thehindu.com/*</b> (the star matches anything). Programs by file name, like <b>sumatrapdf.exe</b>. The most specific match wins. Changes that make the rules stricter apply now; looser ones start tomorrow.</p>
  <div class="scroll"><table><thead><tr><th scope="col">On</th><th scope="col">Type</th><th scope="col">Pattern</th><th scope="col">Counts as</th><th scope="col">Subject</th><th scope="col">Daily cap (min)</th><th scope="col"><span class="sr">Remove</span></th></tr></thead><tbody>${rows}</tbody></table></div>
  <div class="row" style="margin-top:12px"><button id="addSite">Add site</button><button id="addApp">Add program</button></div>
  <h2 style="margin-top:18px">PDF files</h2>
  <div class="field"><label for="folders">Study folders</label><textarea id="folders" rows="3" class="wide" placeholder="C:\\Users\\you\\Documents\\Study">${esc((draft.studyFolders || []).join("\n"))}</textarea><div class="hint">PDFs in these folders count as study in Chrome, Edge and PDF readers. One folder per line.</div></div>
  <div class="field"><label for="anyPdf">Any PDF counts as study</label><input type="checkbox" id="anyPdf" ${draft.anyPdfStudy ? "checked" : ""}><div class="hint">Looser: any PDF anywhere counts.</div></div>
  <div class="row" style="margin-top:14px"><button class="primary" id="saveList">Save changes</button><button id="resetList">Undo edits</button></div></div>`;
  placeholder = false;
  $("#main").querySelectorAll("[data-i]").forEach((el) => {
    el.oninput = el.onchange = () => {
      const r = draft.rules[+el.dataset.i];
      const k = el.dataset.k;
      r[k] = el.type === "checkbox" ? el.checked : el.type === "number" ? +el.value : el.value;
      dirty = true;
    };
  });
  $("#main").querySelectorAll("[data-del]").forEach((el) => { el.onclick = () => { draft.rules.splice(+el.dataset.del, 1); dirty = true; renderList(); }; });
  const add = (kind) => { draft.rules.push({ id: "", kind, pattern: "", cat: "study", subject: "", capMin: 0, logTitles: false, enabled: true, note: "" }); dirty = true; renderList(); };
  bind("#addSite", () => add("site"));
  bind("#addApp", () => add("app"));
  $("#folders").oninput = () => { draft.studyFolders = $("#folders").value.split("\n").map((x) => x.trim()).filter(Boolean); dirty = true; };
  $("#anyPdf").onchange = () => { draft.anyPdfStudy = $("#anyPdf").checked; dirty = true; };
  bind("#saveList", saveDraft);
  bind("#resetList", () => { dirty = false; draft = null; renderList(); });
}

function savedText(st) {
  if (snap.watchOnly) return "Saved. Applies now (watch-only day).";
  return st && st.pending ? `Saved. Stricter changes apply now; looser ones start tomorrow at ${fmtHour(snap.settings.dayStartHour ?? 4)}.` : "Saved. Applies now.";
}

async function saveDraft() {
  draft.rules = draft.rules.filter((r) => String(r.pattern).trim() !== "");
  const st = await api("/api/settings", draft);
  dirty = false;
  draft = null;
  toast(savedText(st));
  await refresh(true);
  await render();
}

// ---------- Settings ----------
function renderSettings() {
  if (!draft || !dirty) draft = cloneSettings();
  const d = draft;
  const today = snap.settings;
  const showToday = (k, fmt) => {
    if (!snap.pending || JSON.stringify(snap.pending[k]) === JSON.stringify(today[k])) return "";
    return `<div class="today">Today: ${esc(fmt ? fmt(today[k]) : today[k])}</div>`;
  };
  const onOff = (v) => (v ? "on" : "off");
  const f = (label, input, hint, k, fmt, id) => `<div class="field"><${id ? `label for="${id}"` : `span class="lbl"`}>${label}</${id ? "label" : "span"}><div>${input}</div>${k ? showToday(k, fmt) : ""}${hint ? `<div class="hint">${hint}</div>` : ""}</div>`;
  const num = (k, min, max) => `<input type="number" id="s-${k}" min="${min}" max="${max}" data-s="${k}" value="${d[k]}">`;
  const chk = (k, lbl) => `<input type="checkbox" id="s-${k}" data-s="${k}" ${d[k] ? "checked" : ""} aria-label="${esc(lbl)}">`;
  const time = (k, lbl) => `<input type="time" id="s-${k}" data-t="${k}" value="${minToHHMM(d[k])}" aria-label="${esc(lbl)}">`;
  $("#main").innerHTML = `${pendingDiffers(SETTING_KEYS) ? pendingBanner("settings") : ""}<div class="card"><h2>Settings</h2>
  <p class="muted">Stricter changes apply now. Looser ones start tomorrow, so a weak moment can't undo the rules. ${snap.watchOnly ? "<b>Today is the watch-only day, so every change applies at once.</b>" : ""}</p>
  ${f("Off-task time a day (minutes)", num("limitMin", 0, 240), "Includes time Study Guard couldn't see (not tracked).", "limitMin", null, "s-limitMin")}
  ${f("When the time is used up", `<select id="s-mode" data-s="mode"><option value="block" ${d.mode === "block" ? "selected" : ""}>Block off-task sites and programs</option><option value="remind" ${d.mode === "remind" ? "selected" : ""}>Only remind me</option></select>`, "", "mode", (v) => (v === "block" ? "block" : "remind"), "s-mode")}
  ${f("Passes a day", num("passesPerDay", 0, 5), "", "passesPerDay", null, "s-passesPerDay")}
  ${f("Minutes per pass", num("passMin", 1, 15), "", "passMin", null, "s-passMin")}
  ${f("Wait before a pass (seconds)", num("passWaitSec", 10, 300), "", "passWaitSec", null, "s-passWaitSec")}
  ${f("Exam in the pass sentence", `<input id="s-examName" data-s="examName" value="${esc(d.examName)}" maxlength="40">`, "You type: I am choosing distraction over " + esc(d.examName), "examName", null, "s-examName")}
  ${f("Away after no keyboard or mouse for (minutes)", num("idleMin", 2, 30), "Not while a study video is playing.", "idleMin", null, "s-idleMin")}
  ${f("Study goal (hours)", `<input type="number" min="1" max="16" step="0.5" id="goalH" value="${d.studyGoalMin / 60}">`, "", "studyGoalMin", fmtGoal, "goalH")}
  ${f("Study day usually ends at", time("dayEndMin", "Study day ends at"), "Used for the pace line.", "dayEndMin", minToHHMM, "s-dayEndMin")}
  ${f("Focus block length (minutes)", num("focusMin", 10, 180), "", "focusMin", null, "s-focusMin")}
  ${f("Offline study timer", chk("offlineEnabled", "Offline study timer"), "Books and notebooks away from the laptop, with a check about once an hour.", "offlineEnabled", onOff)}
  ${f("Night lock", chk("nightEnabled", "Night lock") + " from " + time("nightStartMin", "Night lock from") + " to " + time("nightEndMin", "Night lock to"), "Blocks off-task sites and programs at night, with no time left over.", "nightEnabled", onOff)}
  ${f("Earn off-task time by studying", chk("earnedEnabled", "Earn off-task time") + ` start with ${num("earnedBaseMin", 0, 60)} min, plus ${num("earnedPerHourMin", 0, 30)} min per study hour`, "Never more than the daily limit above.", "earnedEnabled", onOff)}
  <div class="row" style="margin-top:14px"><button class="primary" id="saveSet">Save changes</button><button id="resetSet">Undo edits</button><button id="defaults">Back to the defaults</button></div></div>`;
  placeholder = false;
  $("#main").querySelectorAll("[data-s]").forEach((el) => {
    el.oninput = el.onchange = () => { d[el.dataset.s] = el.type === "checkbox" ? el.checked : el.type === "number" ? +el.value : el.value; dirty = true; };
  });
  $("#main").querySelectorAll("[data-t]").forEach((el) => { el.onchange = () => { d[el.dataset.t] = hhmmToMin(el.value); dirty = true; }; });
  $("#goalH").oninput = () => { d.studyGoalMin = Math.round(+$("#goalH").value * 60); dirty = true; };
  bind("#saveSet", saveDraft);
  bind("#resetSet", () => { dirty = false; draft = null; renderSettings(); });
  bind("#defaults", async () => { const def = await api("/api/defaults"); def.rules = draft.rules; def.studyFolders = draft.studyFolders; draft = def; dirty = true; renderSettings(); });
}

// ---------- Setup (C1) ----------
const PAPERS = { thehindu: "The Hindu", indianexpress: "The Indian Express", bhaskar: "Dainik Bhaskar (Hindi)", patrika: "Rajasthan Patrika (Hindi)", jagran: "Dainik Jagran (Hindi)", amarujala: "Amar Ujala (Hindi)" };
const MOCKS = ["testbook", "oliveboard", "adda247"];
const NOTE_APPS = [["notepad.exe", "Notepad"], ["onenote.exe", "OneNote"], ["winword.exe", "Microsoft Word"], ["microsoft.notes.exe", "Sticky Notes"], ["obsidian.exe", "Obsidian"]];

function hostOnly(v) {
  let x = String(v || "").trim().toLowerCase().replace(/^[a-z]+:\/\//, "");
  x = x.split(/[/?#:]/)[0].replace(/^www\./, "").replace(/\.$/, "");
  return /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$/.test(x) ? x : "";
}
const paperRules = (s) => (s.rules || []).filter((r) => r.kind === "site" && r.cat === "study" && r.subject === "Newspaper");
const paperName = (r) => PAPERS[r.id] || r.pattern.replace(/^\*\./, "").replace(/\/\*$/, "");
const mockRules = (s) => (s.rules || []).filter((r) => r.kind === "site" && (MOCKS.includes(r.id) || r.note === "Mock tests"));

function checkRow(name, ok, fix) {
  const st = ok === true ? `<span class="pill study">Done</span>` : ok === false ? `<span class="pill offtask">Not yet</span>` : `<span class="pill">Can't tell</span>`;
  return `<div class="check"><span class="st">${st}</span><span>${esc(name)}${ok === false && fix ? `<span class="fix">${fix}</span>` : ""}</span></div>`;
}
function setupChecksHtml() {
  const i = info || {};
  const pol = "Run the Study Guard installer again; it sets this Chrome policy. Then close and reopen Chrome.";
  const bool = (v) => (v === true ? true : v === false ? false : null);
  return [
    checkRow("Study Guard app running", true),
    checkRow("Watchdog service running", bool(i.serviceRunning), "It restarts Study Guard if it stops. Run the installer again or restart the laptop."),
    checkRow("Chrome extension connected", !!(snap && snap.extConnected), `Without it, time in Chrome counts as off-task. <a href="#help">See the steps</a>.`),
    checkRow("Incognito windows off", bool(i.incognitoOff), pol),
    checkRow("Guest windows off", bool(i.guestOff), pol),
    checkRow("Adding Chrome profiles off", bool(i.addPersonOff), pol),
    snap && snap.watchOnly
      ? `<div class="check"><span class="st"><span class="pill">Tomorrow</span></span><span>Watch-only today: blocking starts at ${esc(fmtHour(snap.settings.dayStartHour ?? 4))}. Your answers below apply at once today.</span></div>`
      : `<div class="check"><span class="st"><span class="pill study">On</span></span><span>Blocking is on. Answers that make the rules stricter apply now; looser ones start tomorrow.</span></div>`,
  ].join("");
}
function updateSetupChecks() {
  const el = $("#setupChecks");
  if (el) el.innerHTML = setupChecksHtml();
}

async function renderSetup() {
  try { info = await api("/api/info"); } catch (e) { info = info || {}; }
  const s = snap.pending || snap.settings;
  const papers = paperRules(s);
  const mocks = mockRules(s);
  const mockOn = mocks.some((r) => r.enabled);
  const appRule = (exe) => (s.rules || []).find((r) => r.kind === "app" && r.pattern === exe);
  const notesCat = (appRule("notepad.exe") || {}).cat === "study" ? "study" : "essential";
  const dl = info && info.downloadsDir ? String(info.downloadsDir) : "";
  const folders = (s.studyFolders || []).filter((f) => !dl || f.toLowerCase() !== dl.toLowerCase());
  const dlOn = !!dl && (s.studyFolders || []).some((f) => f.toLowerCase() === dl.toLowerCase());
  $("#main").innerHTML = `<div class="card"><h2>Set up Study Guard</h2>
    <p class="muted">Each check updates by itself. A step that isn't done yet says how to fix it.</p>
    <div id="setupChecks">${setupChecksHtml()}</div></div>
  <div class="card" style="margin-top:14px"><h2>Four questions</h2>
    <p class="muted">Already filled in with the defaults. Change what's different for you, then save. You can change all of it later on the Study list.</p>
    <div class="q"><b id="q1">Where are your study PDFs?</b>
      ${dl ? `<label><input type="checkbox" id="suDl" ${dlOn ? "checked" : ""}> PDFs in my Downloads folder (${esc(dl)})</label>` : ""}
      <label for="suFolders" class="sr">Study folders</label>
      <textarea id="suFolders" rows="3" class="wide" aria-describedby="q1h" placeholder="C:\\Users\\you\\Documents\\NCERT">${esc(folders.join("\n"))}</textarea>
      <div class="muted small" id="q1h">One folder per line. PDFs in these folders count as study in Chrome, Edge and PDF readers.</div></div>
    <div class="q" role="group" aria-labelledby="q2"><b id="q2">Which newspapers do you read?</b>
      ${papers.map((r) => `<label><input type="checkbox" data-paper="${esc(r.id)}" ${r.enabled ? "checked" : ""}> ${esc(paperName(r))}</label>`).join("")}
      <div style="margin-top:6px"><label for="suPaper">Another paper's site</label> <input id="suPaper" placeholder="e.g. navbharattimes.indiatimes.com" style="width:300px"></div>
      <div class="muted small">Each paper counts as study for up to ${(papers[0] && papers[0].capMin) || 60} minutes a day. Its entertainment and lifestyle pages stay off-task.</div></div>
    <div class="q" role="radiogroup" aria-labelledby="q3"><b id="q3">Do you take mock tests on Testbook, Oliveboard or Adda247?</b>
      <label><input type="radio" name="suMock" value="1" ${mockOn ? "checked" : ""}> Yes, count them as study</label>
      <label><input type="radio" name="suMock" value="0" ${mockOn ? "" : "checked"}> No</label>
      <div style="margin-top:6px"><label for="suMockSite">Another mock-test site</label> <input id="suMockSite" placeholder="e.g. practicemock.com" style="width:260px"></div></div>
    <div class="q" role="group" aria-labelledby="q4"><b id="q4">Which program do you take notes in?</b>
      ${NOTE_APPS.map(([exe, name]) => { const r = appRule(exe); return `<label><input type="checkbox" data-note="${exe}" ${r && r.enabled && r.cat !== "offtask" ? "checked" : ""}> ${esc(name)}</label>`; }).join("")}
      <div style="margin-top:6px"><label for="suNoteExe">Another program (file name)</label> <input id="suNoteExe" placeholder="e.g. xournalpp.exe" style="width:200px"></div>
      <div style="margin-top:6px">Count notes as:
        <label><input type="radio" name="suNoteCat" value="essential" ${notesCat === "essential" ? "checked" : ""}> Neither (Essential)</label>
        <label><input type="radio" name="suNoteCat" value="study" ${notesCat === "study" ? "checked" : ""}> Study</label></div>
      <div class="muted small">A program you don't tick counts as off-task, like any program that isn't on your list.</div></div>
    ${setupMsg ? `<p class="banner calm" role="status">${esc(setupMsg)}</p>` : ""}
    <div class="row" style="margin-top:14px"><button class="primary" data-act="setupSave" data-key="setupSave">Save my answers</button><a href="#today">Go to Today</a></div></div>`;
  placeholder = false;
  setupMsg = "";
  $("#main").querySelectorAll("input,textarea").forEach((el) => { el.addEventListener("input", () => { dirty = true; }); el.addEventListener("change", () => { dirty = true; }); });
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
  setupMsg = savedText(st);
  toast(setupMsg);
  await refresh(true);
  await render();
}

// ---------- Help ----------
async function renderHelp() {
  info = await api("/api/info");
  let probs = [];
  try { probs = await api("/api/problems"); } catch (e) { /* none */ }
  const svc = info.serviceRunning === true ? "running" : info.serviceRunning === false ? "not running" : "unknown";
  $("#main").innerHTML = `<div class="card"><h2>Chrome extension</h2>
  <p>Status: <b>${snap.extConnected ? "connected" : "not connected"}</b>. Without it, time in Chrome counts as off-task. <a href="#setup">See all setup checks</a>.</p>
  <ol>
    <li>In Chrome, open <b>chrome://extensions</b>.</li>
    <li>Turn on <b>Developer mode</b> (top right).</li>
    <li>Press <b>Load unpacked</b> and choose the folder <b>${esc(info.extensionDir || "C:\\Program Files\\Study Guard\\extension")}</b>.</li>
    <li>Leave Developer mode on. Chrome may show a note about developer extensions when it starts; close it.</li>
  </ol>
  <p class="muted">Incognito and Guest windows are turned off by Study Guard's installer, and a Chrome window the extension can't see counts as off-task.</p></div>
  <div class="card" style="margin-top:14px"><h2>Report a problem</h2>
  <p class="muted">If time was counted wrongly, say when and what you were doing. It's saved with today's record in the data folder.</p>
  <label for="probText" class="sr">What went wrong</label>
  <textarea id="probText" rows="4" class="wide"></textarea>
  <div class="row" style="margin-top:8px"><button class="primary" id="probSend">Save the report</button></div>
  ${probs.length ? `<div class="list" style="margin-top:10px">${probs.map((p) => `<div><span>${esc(p.time)}: ${esc(p.text)}</span></div>`).join("")}</div>` : ""}</div>
  <div class="card" style="margin-top:14px"><h2>About</h2>
  <div class="list"><div><span>Version</span><b>${esc(info.version || "")}</b></div><div><span>Data folder</span><b>${esc(info.dataDir || "")}</b></div><div><span>Watchdog service</span><b>${esc(svc)}</b></div><div><span>Address</span><b>127.0.0.1:${esc(info.port)}</b></div></div></div>`;
  placeholder = false;
  $("#probText").addEventListener("input", () => { dirty = true; });
  bind("#probSend", async () => { await api("/api/problem", { text: $("#probText").value }); dirty = false; toast("Saved."); renderHelp(); });
}

// ---------- routing ----------
function maybeOpenPending() {
  if (!pendingOpen || !snap || view !== "today" || dialogOpen()) return;
  const p = pendingOpen;
  pendingOpen = "";
  if (p === "focus") askFocus().catch((e) => toast(e.message));
  else openOffline();
}

async function render() {
  let [v, arg] = (location.hash.slice(1) || "today").split("/");
  if (v === "focus" || v === "offline" || (v === "today" && (arg === "focus" || arg === "offline"))) {
    // From the tray: open the control on Today.
    pendingOpen = v === "today" ? arg : v;
    history.replaceState(null, "", "#today");
    v = "today";
    arg = "";
  }
  view = v;
  viewArg = arg || "";
  document.querySelectorAll("#nav a").forEach((a) => {
    const on = a.dataset.v === v || (v !== "week" && v !== "check" && v !== "list" && v !== "settings" && v !== "setup" && v !== "help" && a.dataset.v === "today");
    a.classList.toggle("on", on);
    if (on) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current");
  });
  lastTodayHtml = null;
  if (!snap) { showPlaceholder(); return; }
  try {
    if (v === "week") await renderWeek();
    else if (v === "check") await renderCheck(arg);
    else if (v === "list") renderList();
    else if (v === "settings") renderSettings();
    else if (v === "setup") await renderSetup();
    else if (v === "help") await renderHelp();
    else { view = "today"; if (snap.watchOnly) await loadReview(); renderToday(true); }
  } catch (e) {
    if (e.status === 503 || e.status === 0) { await refresh(); return; }
    $("#main").innerHTML = `<div class="banner red"><b>Couldn't load this screen</b>${esc(e.message)}</div>`;
    placeholder = false;
  }
  maybeOpenPending();
}

async function loadReview() {
  try { review = await api("/api/review"); } catch (e) { /* keep the last one */ }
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
    conn = "ok";
    showConn();
    if (view === "today") {
      if (snap.watchOnly) await loadReview();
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
  dirty = false; draft = null; markMsg = "";
  render();
});

if (typeof module === "object" && module.exports) {
  // node (ui_check.js): expose the pure parts.
  module.exports = { todayHtml, todayKey, fmtMs, fmtGoal, fmtHour, offMeterClass, isSiteName, hostOnly, paceLine, setSnap: (s) => { snap = s; }, setReview: (r) => { review = r; }, setupChecksHtml, setInfo: (i) => { info = i; }, reviewTable, placeholderHtml, setConn: (c, n) => { conn = c; fails = n || 0; } };
} else {
  // Draw "Starting…" for the screen in the address at once, then fill it in on the first good answer.
  render().then(() => refresh());
  setInterval(() => { refresh(); }, 3000);
}
