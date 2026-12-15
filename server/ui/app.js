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
    throw new Error("Study Guard isn't answering. It may be restarting; try again in a few seconds.");
  }
  let j = null;
  try { j = await r.json(); } catch (e) { /* empty */ }
  if (!r.ok) throw new Error((j && j.error) || "Something went wrong (" + r.status + ").");
  return j;
}

function fmtMs(ms) {
  const m = Math.floor(Math.max(0, ms) / 60000);
  if (m < 60) return m + " min";
  return Math.floor(m / 60) + "h " + String(m % 60).padStart(2, "0") + "m";
}
function fmtClock(iso) {
  const d = new Date(iso);
  return d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
}
function minToHHMM(m) { return String(Math.floor(m / 60)).padStart(2, "0") + ":" + String(m % 60).padStart(2, "0"); }
function hhmmToMin(v) { const [h, m] = String(v || "0:0").split(":").map(Number); return ((h || 0) * 60 + (m || 0)) % 1440; }
function toast(msg) {
  const t = $("#toast");
  t.textContent = msg;
  t.style.display = "block";
  clearTimeout(toast._t);
  toast._t = setTimeout(() => (t.style.display = "none"), 3500);
}

const BUCKETS = [
  ["study", "Study"], ["offtask", "Off-task"], ["untracked", "Not tracked"], ["essential", "Essential"], ["away", "Away"],
];
const REASON = { limit: "Off-task time is used up for today", focus: "Focus block running", night: "Night lock is on" };

let snap = null;
let view = "today";
let dirty = false; // settings form has unsaved edits

// ---------- Today ----------
function renderToday() {
  const s = snap;
  const study = s.ms.study || 0;
  const goal = s.goalMin * 60000;
  const used = s.offUsedMs;
  const lim = s.limitMin * 60000;
  const left = Math.max(0, lim - used);
  const offPct = lim > 0 ? Math.min(100, (used / lim) * 100) : 100;
  const banners = [];
  if (s.watchOnly) banners.push(`<div class="banner amber"><b>Watch-only today</b>Study Guard is counting but not blocking anything until 4 AM, so you can check that it sorts your time correctly. <button id="enforceNow">Start blocking now</button></div>`);
  if (!s.extConnected) banners.push(`<div class="banner red"><b>${s.extEverSeen ? "Chrome extension not connected" : "Connect the Chrome extension"}</b>Until it is, time in Chrome counts as off-task. <a href="#help">See the setup steps</a>.</div>`);
  if (s.prompt) banners.push(`<div class="banner"><b>Were you studying while away?</b>You were away for ${fmtMs(s.prompt.ms)}. If you were reading a book or solving on paper, that time can count as study (marked as your own report). <div class="row" style="margin-top:8px"><button class="primary" id="awayYes">Yes, I was studying</button><button id="awayNo">No</button></div></div>`);
  if (s.blocking) banners.push(`<div class="banner red"><b>${esc(REASON[s.blockReason] || "Blocking")}</b>Off-task sites and programs are blocked${s.focusUntil ? " until " + fmtClock(s.focusUntil) : ""}.</div>`);
  if (s.passUntil) banners.push(`<div class="banner amber"><b>Pass open until ${fmtClock(s.passUntil)}</b>Off-task time still counts.</div>`);
  if (s.offline) banners.push(`<div class="banner"><b>Offline study: ${esc(s.offline.subject)}${s.offline.paused ? " (paused)" : ""}</b>Next check at ${fmtClock(s.offline.nextCheck)}. <div class="row" style="margin-top:8px"><button id="offConfirm">I'm still studying</button><button id="offPause">${s.offline.paused ? "Resume" : "Pause"}</button><button id="offStop">Stop</button></div></div>`);
  if (s.pending) banners.push(`<div class="banner"><b>Some setting changes start tomorrow (${esc(s.pendingFrom)})</b>Changes that loosen the rules wait a day. <button id="cancelPending">Cancel them</button></div>`);
  if (s.clockChanges > 0) banners.push(`<div class="banner amber"><b>The clock was changed ${s.clockChanges} time${s.clockChanges > 1 ? "s" : ""} today</b>Study Guard kept counting with the real time.</div>`);

  const cur = s.current || {};
  const curText = cur.bucket ? `${esc((cur.now && cur.now.label) || "")} · <span class="pill ${esc(cur.bucket)}">${esc(BUCKETS.find((b) => b[0] === cur.bucket)?.[1] || cur.bucket)}</span>${cur.now && cur.now.why ? ` <span class="muted">(${esc(cur.now.why)})</span>` : ""}` : "—";
  const subj = (s.subjects || []).map((i) => `<div><span>${esc(i.label)}</span><b>${fmtMs(i.ms)}</b></div>`).join("") || `<p class="muted">Nothing yet.</p>`;
  const st = (s.studyTop || []).map((i) => `<div><span>${esc(i.label)}</span><b>${fmtMs(i.ms)}</b></div>`).join("") || `<p class="muted">Nothing yet.</p>`;
  const ot = (s.offTop || []).map((i) => `<div><span>${esc(i.label)}</span><b>${fmtMs(i.ms)}</b></div>`).join("") || `<p class="muted">Nothing yet.</p>`;
  const passesLeft = Math.max(0, s.passesPerDay - s.passesUsed);

  $("#main").innerHTML = `${banners.join("")}
  <div class="grid">
    <div class="card"><h2>Studied today</h2>
      <div class="big">${fmtMs(study)} <small>of ${fmtMs(goal)}</small></div>
      <div class="bar"><i style="width:${goal ? Math.min(100, (study / goal) * 100) : 0}%"></i></div>
      <div class="muted">${s.pace.needPerHourMin > 0 ? `At this pace: ${fmtMs(s.pace.projectedMin * 60000)} by the end of the day. You need ${s.pace.needPerHourMin} min of study per remaining hour.` : "Goal reached. Well done."}${s.selfMs ? ` Includes ${fmtMs(s.selfMs)} offline, as you reported it.` : ""}</div>
    </div>
    <div class="card"><h2>Off-task time</h2>
      <div class="big">${fmtMs(used)} <small>of ${s.limitMin} min</small></div>
      <div class="bar off ${used >= lim ? "over" : ""}"><i style="width:${offPct}%"></i></div>
      <div class="muted">${used >= lim ? (s.mode === "block" ? "Used up. Off-task sites and programs are blocked until 4 AM." : "Past your limit. You'll get reminders.") : fmtMs(left) + " left today."}${s.ms.untracked ? ` Includes ${fmtMs(s.ms.untracked)} when Study Guard wasn't running.` : ""}</div>
    </div>
    <div class="card"><h2>Right now</h2>
      <div>${curText}</div>
      <div class="row" style="margin-top:12px">
        <button class="primary" id="focusBtn" ${s.focusUntil ? "disabled" : ""}>${s.focusUntil ? "Focus until " + fmtClock(s.focusUntil) : "Start a " + s.settings.focusMin + "-min focus block"}</button>
        <button id="offBtn" ${s.offline || !s.settings.offlineEnabled ? "disabled" : ""}>Offline study</button>
        <button id="passBtn" ${!s.blocking || s.blockReason === "focus" || passesLeft === 0 ? "disabled" : ""}>Get a pass (${passesLeft} left)</button>
      </div>
    </div>
  </div>
  <div class="card" style="margin-top:14px"><h2>Today's timeline</h2>${timelineBar(s.timeline, s.day)}
    <div class="legend">${BUCKETS.map((b) => `<span><i class="dot b-${b[0]}"></i>${b[1]} ${fmtMs(s.ms[b[0]] || 0)}</span>`).join("")}</div></div>
  <div class="grid" style="margin-top:14px">
    <div class="card list"><h2>Subjects</h2>${subj}</div>
    <div class="card list"><h2>Study time went to</h2>${st}</div>
    <div class="card list"><h2>Off-task time went to</h2>${ot}</div>
  </div>`;
  bind("#enforceNow", async () => { if (confirm("Start blocking now? This can't be undone today.")) { await act("/api/enforce-now", {}); } });
  bind("#awayYes", () => act("/api/away", { id: s.prompt.id, yes: true }, "Counted as study."));
  bind("#awayNo", () => act("/api/away", { id: s.prompt.id, yes: false }));
  bind("#offConfirm", () => act("/api/offline/confirm", {}, "Next check in 60 minutes."));
  bind("#offPause", () => act("/api/offline/pause", { pause: !s.offline.paused }));
  bind("#offStop", () => act("/api/offline/stop", {}));
  bind("#cancelPending", () => act("/api/settings/cancel", {}, "Tomorrow's changes cancelled."));
  bind("#focusBtn", async () => { if (confirm(`Start a ${s.settings.focusMin}-minute focus block? It can't be stopped early, and passes don't work during it.`)) await act("/api/focus", { min: s.settings.focusMin }); });
  bind("#offBtn", openOffline);
  bind("#passBtn", openPass);
}

function timelineBar(segs, day) {
  if (!segs || !segs.length) return `<div class="timeline"></div><p class="muted">Nothing recorded yet.</p>`;
  const start = new Date(segs[0].s).getTime();
  const end = new Date(segs[segs.length - 1].e).getTime();
  const span = Math.max(1, end - start);
  let html = "";
  for (const g of segs) {
    const w = ((new Date(g.e) - new Date(g.s)) / span) * 100;
    if (w <= 0) continue;
    html += `<i class="b-${esc(g.b)}" style="width:${w.toFixed(3)}%" title="${esc(fmtClock(g.s) + "–" + fmtClock(g.e) + " " + (g.l || g.b))}"></i>`;
  }
  return `<div class="timeline">${html}</div><div class="muted" style="font-size:13px;margin-top:4px">${fmtClock(segs[0].s)} to ${fmtClock(segs[segs.length - 1].e)}</div>`;
}

function bind(sel, fn) {
  const el = $(sel);
  if (el) el.onclick = async () => { try { await fn(); } catch (e) { toast(e.message); } };
}
async function act(path, body, msg) {
  await api(path, body);
  if (msg) toast(msg);
  await refresh();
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
    $("#passWait").textContent = Math.max(0, left);
    const ok = left <= 0;
    $("#passInput").disabled = !ok;
    $("#passOk").disabled = !ok;
    if (ok) clearInterval(passTimer);
  };
  tick();
  passTimer = setInterval(tick, 250);
}
$("#passCancel").onclick = () => { clearInterval(passTimer); $("#passDlg").close(); };
$("#passInput").addEventListener("paste", (e) => e.preventDefault());
$("#passInput").addEventListener("drop", (e) => e.preventDefault());
$("#passOk").onclick = async () => {
  try {
    await api("/api/pass/confirm", { sentence: $("#passInput").value });
    $("#passDlg").close();
    toast("Pass open.");
    refresh();
  } catch (e) {
    $("#passErr").textContent = e.message;
  }
};

// ---------- Offline ----------
function openOffline() {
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
    refresh();
  } catch (e) { $("#offErr").textContent = e.message; }
};

// ---------- Week ----------
async function renderWeek() {
  const days = await api("/api/week?n=7");
  const max = Math.max(1, ...days.map((d) => Math.max(d.goalMin * 60000 || 0, Object.values(d.ms || {}).reduce((a, b) => a + b, 0))));
  const cols = days.map((d) => {
    const parts = ["study", "essential", "offtask", "untracked", "away"].map((b) => `<i class="b-${b}" style="height:${(((d.ms || {})[b] || 0) / max) * 100}%" title="${BUCKETS.find((x) => x[0] === b)[1]} ${fmtMs((d.ms || {})[b] || 0)}"></i>`).join("");
    const goal = d.goalMin ? `<div class="goal" style="bottom:${((d.goalMin * 60000) / max) * 100}%"></div>` : "";
    const wd = new Date(d.day + "T12:00:00").toLocaleDateString([], { weekday: "short", day: "numeric" });
    return `<div class="col"><div class="stack">${goal}${parts}</div><b>${fmtMs((d.ms || {}).study || 0)}</b><span class="muted">${esc(wd)}</span></div>`;
  }).join("");
  const rows = days.slice().reverse().map((d) => `<tr><td>${esc(d.day)}</td><td>${d.saved ? fmtMs((d.ms || {}).study || 0) : "—"}</td><td>${d.saved ? fmtMs(((d.ms || {}).offtask || 0) + ((d.ms || {}).untracked || 0)) + (d.limitMin ? " / " + d.limitMin + " min" : "") : "—"}</td><td>${d.saved ? fmtMs((d.ms || {}).away || 0) : "—"}</td><td>${d.saved ? d.passes : "—"}</td><td>${(d.subjects || []).slice(0, 3).map((s) => esc(s.label)).join(", ")}</td><td>${d.saved ? `<a href="#check/${esc(d.day)}">Check</a>` : ""}</td></tr>`).join("");
  $("#main").innerHTML = `<div class="card"><h2>Last 7 days</h2><div class="week">${cols}</div>
  <div class="legend">${BUCKETS.map((b) => `<span><i class="dot b-${b[0]}"></i>${b[1]}</span>`).join("")}<span>Dashed line: study goal</span></div></div>
  <div class="card" style="margin-top:14px"><table><tr><th>Day</th><th>Study</th><th>Off-task</th><th>Away</th><th>Passes</th><th>Top subjects</th><th></th></tr>${rows}</table></div>`;
}

// ---------- Check the record ----------
async function renderCheck(day) {
  day = day || snap.day;
  const d = await api("/api/day?d=" + encodeURIComponent(day));
  const segs = (d.segments || []).filter((g) => g.b !== "off" && new Date(g.e) - new Date(g.s) >= 1000);
  const rows = segs.slice(-400).reverse().map((g) => `<tr><td>${fmtClock(g.s)}–${fmtClock(g.e)}</td><td>${fmtMs(new Date(g.e) - new Date(g.s))}</td><td><span class="pill ${esc(g.b)}">${esc(BUCKETS.find((b) => b[0] === g.b)?.[1] || g.b)}</span></td><td>${esc(g.l || "")}${g.sub ? ` <span class="muted">· ${esc(g.sub)}</span>` : ""}${g.self ? ` <span class="muted">(your report)</span>` : ""}</td><td class="muted">${esc(g.w || "")}</td></tr>`).join("");
  const titles = (d.titles || []).sort((a, b) => b.ms - a.ms).map((t) => `<div><span>${esc(t.l)}: ${esc(t.t)}</span><b>${fmtMs(t.ms)}</b></div>`).join("");
  const ev = (d.events || []).slice(-60).reverse().map((e) => `<div><span>${esc(e)}</span></div>`).join("");
  $("#main").innerHTML = `<div class="card"><h2>Check the record: ${esc(day)}</h2>
  <p class="muted">Every stretch of time and why it was counted that way. If something is wrong, change it on the Study list, or report it on Setup and help.</p>
  <div class="row"><input type="date" id="chkDay" value="${esc(day)}"><button id="chkGo">Show</button></div>
  ${timelineBar(segs, day)}
  <table style="margin-top:10px"><tr><th>When</th><th>How long</th><th>Counted as</th><th>What</th><th>Why</th></tr>${rows || `<tr><td colspan="5" class="muted">Nothing recorded.</td></tr>`}</table></div>
  ${titles ? `<div class="card list" style="margin-top:14px"><h2>Chat titles (Gemini)</h2>${titles}</div>` : ""}
  ${ev ? `<div class="card list" style="margin-top:14px"><h2>Events</h2>${ev}</div>` : ""}`;
  bind("#chkGo", () => { location.hash = "#check/" + $("#chkDay").value; });
}

// ---------- Study list ----------
let draft = null;
function cloneSettings() { return JSON.parse(JSON.stringify(snap.pending || snap.settings)); }

function renderList() {
  if (!draft || !dirty) draft = cloneSettings();
  const rows = draft.rules.map((r, i) => `<tr>
    <td><input type="checkbox" data-i="${i}" data-k="enabled" ${r.enabled ? "checked" : ""}></td>
    <td>${r.kind === "app" ? "Program" : "Site"}</td>
    <td><input data-i="${i}" data-k="pattern" value="${esc(r.pattern)}" style="width:100%"></td>
    <td><select data-i="${i}" data-k="cat">${["study", "essential", "offtask"].map((c) => `<option value="${c}" ${r.cat === c ? "selected" : ""}>${{ study: "Study", essential: "Essential", offtask: "Off-task" }[c]}</option>`).join("")}</select></td>
    <td><input data-i="${i}" data-k="subject" value="${esc(r.subject || "")}" placeholder="guess" style="width:110px"></td>
    <td><input type="number" min="0" max="600" data-i="${i}" data-k="capMin" value="${r.capMin || 0}" title="0 = no limit"></td>
    <td><button data-del="${i}" title="Remove">✕</button></td></tr>`).join("");
  $("#main").innerHTML = `<div class="card"><h2>Study list</h2>
  <p class="muted">Anything not on this list counts as off-task. Site patterns: <b>claude.ai/artifact/*</b> or <b>*.thehindu.com/*</b> (the star matches anything). Programs by file name, like <b>sumatrapdf.exe</b>. The most specific match wins. Changes that make the rules stricter apply now; looser ones start tomorrow.</p>
  <table><tr><th>On</th><th>Type</th><th>Pattern</th><th>Counts as</th><th>Subject</th><th>Daily cap (min)</th><th></th></tr>${rows}</table>
  <div class="row" style="margin-top:12px"><button id="addSite">Add site</button><button id="addApp">Add program</button></div>
  <h2 style="margin-top:18px">PDF files</h2>
  <div class="field"><label>Study folders</label><textarea id="folders" rows="3" style="width:100%" placeholder="C:\\Users\\you\\Documents\\Study">${esc((draft.studyFolders || []).join("\n"))}</textarea><div class="hint">PDFs in these folders count as study in Chrome, Edge and PDF readers. One folder per line.</div></div>
  <div class="field"><label>Any PDF counts as study</label><input type="checkbox" id="anyPdf" ${draft.anyPdfStudy ? "checked" : ""}><div class="hint">Looser: any PDF anywhere counts.</div></div>
  <div class="row" style="margin-top:14px"><button class="primary" id="saveList">Save changes</button><button id="resetList">Undo edits</button></div></div>`;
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

async function saveDraft() {
  draft.rules = draft.rules.filter((r) => String(r.pattern).trim() !== "");
  const st = await api("/api/settings", draft);
  dirty = false;
  draft = null;
  toast(st.pending ? "Saved. Stricter changes apply now; looser ones start tomorrow." : "Saved. Applies now.");
  await refresh();
}

// ---------- Settings ----------
function renderSettings() {
  if (!draft || !dirty) draft = cloneSettings();
  const d = draft;
  const f = (label, input, hint) => `<div class="field"><label>${label}</label><div>${input}</div>${hint ? `<div class="hint">${hint}</div>` : ""}</div>`;
  const num = (k, min, max) => `<input type="number" min="${min}" max="${max}" data-s="${k}" value="${d[k]}">`;
  const chk = (k) => `<input type="checkbox" data-s="${k}" ${d[k] ? "checked" : ""}>`;
  const time = (k) => `<input type="time" data-t="${k}" value="${minToHHMM(d[k])}">`;
  $("#main").innerHTML = `<div class="card"><h2>Settings</h2>
  <p class="muted">Stricter changes apply now. Looser ones start tomorrow, so a weak moment can't undo the rules. ${snap.watchOnly ? "<b>Today is the watch-only day, so every change applies at once.</b>" : ""}</p>
  ${f("Off-task time a day (minutes)", num("limitMin", 0, 240), "Includes time Study Guard wasn't running.")}
  ${f("When the time is used up", `<select data-s="mode"><option value="block" ${d.mode === "block" ? "selected" : ""}>Block off-task sites and programs</option><option value="remind" ${d.mode === "remind" ? "selected" : ""}>Only remind me</option></select>`)}
  ${f("Passes a day", num("passesPerDay", 0, 5))}
  ${f("Minutes per pass", num("passMin", 1, 15))}
  ${f("Wait before a pass (seconds)", num("passWaitSec", 10, 300))}
  ${f("Exam in the pass sentence", `<input data-s="examName" value="${esc(d.examName)}" maxlength="40">`, "You type: I am choosing distraction over " + esc(d.examName))}
  ${f("Away after no typing for (minutes)", num("idleMin", 2, 30), "Not while a study video is playing.")}
  ${f("Study goal (hours)", `<input type="number" min="1" max="16" step="0.5" id="goalH" value="${d.studyGoalMin / 60}">`)}
  ${f("Study day usually ends at", time("dayEndMin"), "Used for the pace line.")}
  ${f("Focus block length (minutes)", num("focusMin", 10, 180))}
  ${f("Offline study timer", chk("offlineEnabled"), "Books and notebooks away from the laptop, with an hourly check.")}
  ${f("Night lock", chk("nightEnabled") + " from " + time("nightStartMin") + " to " + time("nightEndMin"), "Blocks off-task sites and programs at night, with no time left over.")}
  ${f("Earn off-task time by studying", chk("earnedEnabled") + ` start with ${num("earnedBaseMin", 0, 60)} min, plus ${num("earnedPerHourMin", 0, 30)} min per study hour`, "Never more than the daily limit above.")}
  <div class="row" style="margin-top:14px"><button class="primary" id="saveSet">Save changes</button><button id="resetSet">Undo edits</button><button id="defaults">Back to the defaults</button></div></div>`;
  $("#main").querySelectorAll("[data-s]").forEach((el) => {
    el.oninput = el.onchange = () => { d[el.dataset.s] = el.type === "checkbox" ? el.checked : el.type === "number" ? +el.value : el.value; dirty = true; };
  });
  $("#main").querySelectorAll("[data-t]").forEach((el) => { el.onchange = () => { d[el.dataset.t] = hhmmToMin(el.value); dirty = true; }; });
  $("#goalH").oninput = () => { d.studyGoalMin = Math.round(+$("#goalH").value * 60); dirty = true; };
  bind("#saveSet", saveDraft);
  bind("#resetSet", () => { dirty = false; draft = null; renderSettings(); });
  bind("#defaults", async () => { const def = await api("/api/defaults"); def.rules = draft.rules; def.studyFolders = draft.studyFolders; draft = def; dirty = true; renderSettings(); });
}

// ---------- Help ----------
async function renderHelp() {
  const info = await api("/api/info");
  let probs = [];
  try { probs = await api("/api/problems"); } catch (e) { /* none */ }
  $("#main").innerHTML = `<div class="card"><h2>Chrome extension</h2>
  <p>Status: <b>${snap.extConnected ? "connected" : "not connected"}</b>. Without it, time in Chrome counts as off-task.</p>
  <ol>
    <li>In Chrome, open <b>chrome://extensions</b>.</li>
    <li>Turn on <b>Developer mode</b> (top right).</li>
    <li>Press <b>Load unpacked</b> and choose the folder <b>${esc(info.extensionDir || "C:\\Program Files\\Study Guard\\extension")}</b>.</li>
    <li>Leave Developer mode on. Chrome may show a note about developer extensions when it starts; close it.</li>
  </ol>
  <p class="muted">Incognito and Guest windows are turned off by Study Guard's installer, and a Chrome window the extension can't see counts as off-task.</p></div>
  <div class="card" style="margin-top:14px"><h2>Report a problem</h2>
  <p class="muted">If time was counted wrongly, say when and what you were doing. It's saved with today's record in the data folder.</p>
  <textarea id="probText" rows="4" style="width:100%"></textarea>
  <div class="row" style="margin-top:8px"><button class="primary" id="probSend">Save the report</button></div>
  ${probs.length ? `<div class="list" style="margin-top:10px">${probs.map((p) => `<div><span>${esc(p.time)}: ${esc(p.text)}</span></div>`).join("")}</div>` : ""}</div>
  <div class="card" style="margin-top:14px"><h2>About</h2>
  <div class="list"><div><span>Version</span><b>${esc(info.version || "")}</b></div><div><span>Data folder</span><b>${esc(info.dataDir || "")}</b></div><div><span>Watchdog service</span><b>${esc(info.service || "")}</b></div><div><span>Address</span><b>127.0.0.1:${esc(info.port)}</b></div></div></div>`;
  bind("#probSend", async () => { await api("/api/problem", { text: $("#probText").value }); toast("Saved."); renderHelp(); });
}

// ---------- routing ----------
async function render() {
  const [v, arg] = (location.hash.slice(1) || "today").split("/");
  view = v;
  document.querySelectorAll("#nav a").forEach((a) => a.classList.toggle("on", a.dataset.v === v));
  try {
    if (v === "week") await renderWeek();
    else if (v === "check") await renderCheck(arg);
    else if (v === "list") renderList();
    else if (v === "settings") renderSettings();
    else if (v === "help") await renderHelp();
    else renderToday();
  } catch (e) {
    $("#main").innerHTML = `<div class="banner red"><b>Couldn't load this screen</b>${esc(e.message)}</div>`;
  }
}

async function refresh() {
  try {
    snap = await api("/api/snap");
  } catch (e) {
    $("#main").innerHTML = `<div class="banner red"><b>Study Guard isn't answering</b>${esc(e.message)}</div>`;
    return;
  }
  // Don't redraw a form the person is editing.
  if (view === "today" || !["list", "settings", "help", "check", "week"].includes(view)) renderToday();
}

window.addEventListener("hashchange", () => { dirty = false; draft = null; render(); });
(async () => {
  await refresh();
  await render();
  setInterval(() => { if (view === "today" && !document.querySelector("dialog[open]")) refresh(); else api("/api/snap").then((s) => (snap = s)).catch(() => {}); }, 3000);
})();
