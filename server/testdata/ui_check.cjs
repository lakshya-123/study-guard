// Headless-free checks of server/ui/app.js: loads it with a tiny stand-in for the DOM and runs the pure
// screen builders on made-up states and on real engine output written by the Go test.
// Usage: node ui_check.cjs app.js [snap.json ...] [day=day.json] [week=week.json]
"use strict";
const fs = require("fs");
const vm = require("vm");

class El {
  constructor() { this.style = {}; this.dataset = {}; this.classList = { toggle() {}, add() {}, remove() {} }; this.innerHTML = ""; this.textContent = ""; this.hidden = false; this.open = false; }
  addEventListener() {}
  querySelector() { return new El(); }
  querySelectorAll() { return []; }
  contains() { return false; }
  showModal() { this.open = true; }
  close() { this.open = false; }
  focus() {}
  setAttribute() {}
  removeAttribute() {}
}
const els = new Map();
const document = {
  body: new El(),
  activeElement: null,
  querySelector(s) { if (!els.has(s)) els.set(s, new El()); return els.get(s); },
  querySelectorAll() { return []; },
  addEventListener() {},
};
const fakeModule = { exports: {} };
const ctx = { document, window: { addEventListener() {}, scrollY: 0, scrollTo() {} }, module: fakeModule, console, setTimeout, clearTimeout, setInterval() {}, clearInterval() {}, location: { hash: "" }, history: { replaceState() {} }, fetch: () => Promise.reject(new Error("no fetch")), CSS: { escape: (x) => x } };
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(process.argv[2], "utf8"), ctx, { filename: "app.js" });
const ui = fakeModule.exports;

let failed = 0;
function check(name, cond, detail) {
  if (!cond) { failed++; console.error("FAIL " + name + (detail !== undefined ? ": " + String(detail).slice(0, 400) : "")); }
}
function eq(name, got, want) { check(name, got === want, JSON.stringify(got) + " want " + JSON.stringify(want)); }
function clean(name, html) {
  check(name + " has no undefined/NaN/null", !/undefined|NaN|\bnull\b|\[object Object\]/.test(html), (html.match(/.{0,80}(undefined|NaN|\bnull\b|\[object Object\]).{0,40}/) || [])[0]);
  // Never Go durations, ISO stamps or the 24-hour clock on a screen.
  const bad = /\b\d+m\d+s\b|\b\d{4}-\d{2}-\d{2}T\d|>\s*(1[3-9]|2[0-3]):\d{2}\b/;
  check(name + " has no raw durations or ISO times", !bad.test(html), (html.match(/.{0,60}(\b\d+m\d+s\b|\b\d{4}-\d{2}-\d{2}T\d|>\s*(1[3-9]|2[0-3]):\d{2}).{0,30}/) || [])[0]);
}
const text = (html) => html.replace(/<[^>]+>/g, " ").replace(/&amp;/g, "&").replace(/&#39;/g, "'").replace(/\s+/g, " ");

// ---------- formatting: one floor rule, 12-hour clock ----------
eq("fmtMin 0", ui.fmtMin(0), "0 min");
eq("fmtMin 45", ui.fmtMin(45), "45 min");
eq("fmtMin floors", ui.fmtMin(299.99), "4h 59m");
eq("fmtMin never negative", ui.fmtMin(-3), "0 min");
eq("fmtMs 59.999 s is 0 min", ui.fmtMs(59999), "0 min");
eq("fmtMs 4h 59m 59s", ui.fmtMs(299 * 60000 + 59999), "4h 59m");
eq("fmtMs 5h", ui.fmtMs(300 * 60000), "5h 00m");
eq("fmtGoal 12h", ui.fmtGoal(720), "12h");
eq("fmtGoal 7h 30m", ui.fmtGoal(450), "7h 30m");
check("fmtHour", ui.fmtHour(4) === "4 AM" && ui.fmtHour(0) === "12 AM" && ui.fmtHour(12) === "12 PM" && ui.fmtHour(23) === "11 PM");
eq("fmtClock evening", ui.fmtClock(new Date(2026, 11, 15, 20, 5)), "8:05 PM");
eq("fmtClock after midnight", ui.fmtClock(new Date(2026, 11, 15, 0, 5)), "12:05 AM");
eq("fmtClock bad input", ui.fmtClock("nonsense"), "");
eq("fmtClockMin", ui.fmtClockMin(1380), "11 PM");
eq("fmtCountdown", ui.fmtCountdown(1694), "28:14");
eq("fmtCountdown hours", ui.fmtCountdown(3723), "1:02:03");
eq("fmtDay", ui.fmtDay("2026-12-15"), "Tue 15 Dec");
eq("goDur 6m0s", ui.goDur("6m0s"), "6 min");
eq("goDur 1h2m0s", ui.goDur("1h2m0s"), "1h 02m");
eq("goDur 45s", ui.goDur("45s"), "under 1 min");
eq("fmtStamp", ui.fmtStamp("2026-12-15 20:58"), "Tue 15 Dec, 8:58 PM");
eq("one name for self-reported time", ui.cleanLabel("Offline (self-reported)"), "Offline study");
{
  const e1 = ui.eventText("20:05 Study Guard stopped working for 6m0s: not counted (its own fault)");
  eq("old event clock", e1.t, "8:05 PM");
  check("old event words", e1.text.includes("6 min") && !e1.text.includes("6m0s") && e1.text.includes("Not charged to you"), e1.text);
  const e2 = ui.eventText("4:28 PM away time counted as offline study (your report): 20 min");
  eq("12-hour event clock kept", e2.t, "4:28 PM");
  eq("event in the app's words", e2.text, "Away time counted as Offline study: 20 min");
  eq("12 AM event", ui.eventText("12:10 AM pass 1 of 2 used").t, "12:10 AM");
  eq("12 PM event", ui.eventText("12:10 PM pass 1 of 2 used").t, "12:10 PM");
}
check("pdf is not a site", !ui.isSiteName("ncert maths.pdf") && !ui.isSiteName("notes.pdf") && !ui.isSiteName("vlc.exe"));
check("host is a site", ui.isSiteName("thehindu.com") && ui.isSiteName("m.youtube.com"));
check("hostOnly", ui.hostOnly("https://www.Patrika.com/news?x=1") === "patrika.com" && ui.hostOnly("not a site") === "");

// ---------- numbers: the engine's fields win, else the same floor rule (bug #3) ----------
{
  const a = ui.nums({ limitMin: 30, offUsedMs: 59000, ms: { study: 299 * 60000 + 59999 } });
  check("floor: 59 s used is 0, 30 left", a.usedMin === 0 && a.leftMin === 30 && a.studyMin === 299, JSON.stringify(a));
  const b = ui.nums({ limitMin: 30, offUsedMs: 999999, offUsedMin: 12, offLeftMin: 18, studyMin: 300, ms: { study: 1 } });
  check("engine numbers used as they are", b.usedMin === 12 && b.leftMin === 18 && b.studyMin === 300, JSON.stringify(b));
}

// ---------- connection states ----------
ui.setConn("starting", 0);
check("starting text", ui.placeholderHtml().includes("Starting"));
ui.setConn("paused", 0);
check("paused text", ui.placeholderHtml().includes("Paused"));
ui.setConn("starting", 12);
check("still starting text", ui.placeholderHtml().includes("Still starting"));

// A half-empty snapshot must never throw.
for (const partial of [{}, { ms: {}, settings: {} }, { pace: null, timeline: null, current: null }, { offline: { subject: "Quant" } }, { blocking: true, blockReason: "limit" }]) {
  try {
    ui.setSnap(partial);
    clean("partial " + JSON.stringify(partial), ui.todayHtml(partial));
    ui.todayKey(partial);
    ui.weekHtml([], partial);
  } catch (e) {
    check("partial snapshot " + JSON.stringify(partial), false, e.stack);
  }
}

// ---------- Today: state -> strip, next step, hero ----------
const NOW = new Date(2026, 11, 15, 20, 30, 0);
const iso = (min) => new Date(NOW.getTime() + min * 60000).toISOString();
const base = () => ({
  now: NOW.toISOString(), day: "2026-12-15", limitMin: 30, goalMin: 720, studyMin: 300, offUsedMin: 12, offLeftMin: 18, mode: "block",
  passesPerDay: 2, passesUsed: 0, extConnected: true, blocking: false, watchOnly: false, ms: { study: 300 * 60000, offtask: 9 * 60000, untracked: 3 * 60000 },
  settings: { passMin: 5, focusMin: 50, offlineEnabled: true, dayStartHour: 4, dayEndMin: 1380, idleMin: 5, rules: [] },
  current: { bucket: "study", now: { label: "claude.ai", subject: "Quant" } },
  timeline: [{ s: iso(-360), e: iso(-1), b: "study", l: "claude.ai" }], offTop: [{ label: "youtube.com", ms: 300000 }, { label: "vlc", ms: 240000 }],
});
// name: [changes, strip tone, next-step kind, primary button]
const states = {
  normal: [{}, null, "normal", "Start 50-min focus"],
  near: [{ offUsedMin: 24, offLeftMin: 6 }, "warn", "normal", "Start 50-min focus"],
  blocked: [{ blocking: true, blockReason: "limit", offUsedMin: 30, offLeftMin: 0 }, "plain", "blocked", "Offline study"],
  pass: [{ passUntil: iso(4), passLeftSec: 240, offUsedMin: 30, offLeftMin: 0, passesUsed: 1 }, "warn", "pass", "Start 50-min focus"],
  practice: [{ watchOnly: true, offUsedMin: 73, offLeftMin: 0 }, null, "practice", "Start 50-min focus"],
  focus: [{ focusUntil: iso(28), blocking: true, blockReason: "focus" }, "focus", "focus", null],
  offline: [{ offline: { subject: "Quant", started: iso(-35), nextCheck: iso(25) }, offlineElapsedSec: 35 * 60 + 5 }, "good", "offline", null],
  offlineCheck: [{ offline: { subject: "Quant", started: iso(-50), nextCheck: iso(-2), checkShown: true }, offlineAnswerBy: iso(13), offlineElapsedSec: 3000 }, "warn", "offline-check", null],
  offlinePaused: [{ offline: { subject: "Quant", started: iso(-50), paused: true }, offlineElapsedSec: 600 }, "warn", "offline-paused", "Resume"],
  away: [{ prompt: { id: 7, ms: 13 * 60000 } }, "warn", "away", null],
  night: [{ blocking: true, blockReason: "night" }, "bad", "blocked", "Offline study"],
  remindOver: [{ mode: "remind", offUsedMin: 40, offLeftMin: 0 }, "warn", "normal", "Start 50-min focus"],
};
const html = {};
for (const [name, [over, tone, kind, primary]] of Object.entries(states)) {
  const s = Object.assign(base(), over);
  ui.setSnap(s);
  ui.setBlockInfo(null);
  const st = ui.stateOf(s);
  eq(name + " strip tone", st ? st.tone : null, tone);
  if (st) check(name + " red only when blocked", st.tone !== "bad" || (s.blocking && !s.watchOnly), st.tone);
  const step = ui.nextStep(s, null);
  eq(name + " next step", step.kind, kind);
  eq(name + " primary button", step.primary ? step.primary.label : null, primary);
  // One primary per screen: the strip's or the Now card's, never both.
  if (st && (st.acts || []).some((a) => a.primary)) check(name + " one primary", !step.primary);
  let h = "";
  try { h = ui.todayHtml(s); } catch (e) { check(name + " today", false, e.stack); continue; }
  clean(name + " today", h);
  check(name + " one primary button on the page", (h.match(/class="(btn )?primary"/g) || []).length <= 1, h.match(/class="(btn )?primary"[^>]*>[^<]*/g));
  html[name] = h;
}
check("normal: off-task shows minutes left", text(html.normal).includes("18 min left") && text(html.normal).includes("12 of 30 min used"), text(html.normal).slice(0, 400));
check("near: hero turns amber", /class="stat warn">6 min/.test(html.near), html.near.match(/class="stat[^>]*>[^<]*/));
check("near: nudge", text(html.near).includes("A focus block protects the rest of today"));
check("blocked: hero says blocked, in red", html.blocked.includes('class="stat bad word"') && text(html.blocked).includes("Blocked until 4 AM"));
check("blocked: pass offered in the strip", html.blocked.includes("Use a pass: 5 min (2 left)"));
check("blocked: no focus button", !html.blocked.includes('data-act="focus"'));
// Bug #1: a pass is open, so nothing says "blocked until 4 AM" as if it were blocked now.
check("pass: hero shows the pass, not Blocked", !html.pass.includes("stat bad") && text(html.pass).includes("Pass") && html.pass.includes('data-tick="down"'));
check("pass: no Use a pass button", !html.pass.includes('data-act="pass"'));
// Bug #2: the practice day blocks nothing and is never red.
check("practice: never blocked", !/(?<!Nothing is )blocked until/i.test(text(html.practice)) && !html.practice.includes("stat bad") && !html.practice.includes("meter bad") && !html.practice.includes("strip bad"));
check("practice: over the limit, not blocking", text(html.practice).includes("Over the 30 min limit by 43 min. Not blocking today."), text(html.practice));
check("practice: Getting started card", text(html.practice).includes("Getting started"));
check("practice: no passes, no pace shaming", !html.practice.includes('data-act="pass"') && !/can.t be reached/i.test(text(html.practice)));
check("focus: countdown in the Now card", /class="clock focus"><span data-tick="down"[^>]*>28:00</.test(html.focus), html.focus.match(/clock focus.{0,80}/));
check("offline: elapsed clock", /class="clock good"><span data-tick="up"[^>]*>35:05</.test(html.offline));
check("offline: no Offline study or focus button", !html.offline.includes('data-act="offline"') && !html.offline.includes('data-act="focus"'));
check("offline check: answer-by", text(html.offlineCheck).includes("Answer by"));
check("away: yes is primary", /class="primary" data-act="awayYes"/.test(html.away));
check("remind: over, reminders only", text(html.remindOver).includes("Over your off-task limit by 10 min"));
{
  // Back to the last study page while blocked, only for a web address.
  const s = Object.assign(base(), states.blocked[0]);
  const st = ui.nextStep(s, { backUrl: "https://claude.ai/artifact/abc" });
  check("blocked: back to study", st.primary && st.primary.href === "https://claude.ai/artifact/abc" && st.primary.label === "Back to claude.ai", JSON.stringify(st.primary));
  check("blocked: unsafe back link refused", ui.backLink({ backUrl: "javascript:alert(1)" }) === null && ui.backLink({}) === null);
  const none = Object.assign(base(), states.blocked[0], { passesUsed: 2 });
  ui.setSnap(none);
  check("blocked: no passes left", text(ui.todayHtml(none)).includes("No passes left today.") && !ui.todayHtml(none).includes('data-act="pass"'));
  const noOff = Object.assign(base(), states.blocked[0]);
  noOff.settings = Object.assign({}, noOff.settings, { offlineEnabled: false });
  eq("blocked, no offline study: no primary", ui.nextStep(noOff, null).primary, null);
}
{
  // Bug #3: a first-run snapshot without the engine's numbers floors the same way everywhere.
  const s = { now: NOW.toISOString(), day: "2026-12-15", limitMin: 30, goalMin: 720, offUsedMs: 59000, mode: "block", watchOnly: false, ms: { offtask: 59000 }, settings: { dayStartHour: 4 }, timeline: [] };
  ui.setSnap(s);
  const h = text(ui.todayHtml(s));
  check("first run: 0 used and 30 left", h.includes("30 min left") && h.includes("0 of 30 min used") && !h.includes("29 min left"), h);
  check("first run: legend agrees", h.includes("Off-task 0 min"), h);
}
{
  // Goal reached: a calm green moment with the streak.
  const s = Object.assign(base(), { studyMin: 760 });
  ui.setSnap(s);
  const days = [];
  for (let i = 6; i >= 0; i--) days.push({ day: "2026-12-" + String(15 - i).padStart(2, "0"), saved: true, studyMin: i < 3 ? 730 : 400, offUsedMin: 10, goalMin: 720, limitMin: 30 });
  ui.setWeek(days);
  const h = ui.todayHtml(s);
  check("goal reached: hero", h.includes("hero reached") && text(h).includes("Goal reached") && text(h).includes("Day 3 in a row"), text(h).slice(0, 300));
  check("goal reached: no pace line", !text(h).includes("On pace"));
}
{
  // Pace line: never discouraging.
  const s = Object.assign(base(), { pace: { projectedMin: 421, text: "Your goal of 12h 00m can't be reached today" } });
  ui.setSnap(s);
  const p = ui.paceInfo(s);
  check("pace: no discouragement", !/can.t be reached|aim for/i.test(p.line) && p.line.includes("On pace for"), p.line);
}

// ---------- timeline legend (bug #14) and labels (bug #15) ----------
{
  const l = ui.legendHtml({ study: 3600000, offtask: 60000, untracked: 120000 }, { studyMin: 60, selfMs: 1200000, hasOff: true, faultMs: 360000 });
  check("legend: Study Guard was off", text(l).includes("Study Guard was off 6 min"), text(l));
  check("legend: every colour", ["b-study", "b-offtask", "b-untracked", "b-off"].every((c) => l.includes("sw " + c)));
  check("legend: offline study inside study", text(l).includes("Study 1h 00m, 20 min offline"), text(l));
  const tl = ui.timelineHtml([{ s: iso(-120), e: iso(-60), b: "study" }, { s: iso(-60), e: iso(-50), b: "off" }, { s: iso(-50), e: iso(-1), b: "untracked" }], { now: NOW.getTime() });
  check("timeline: hatched kinds drawn", tl.includes("b-off") && tl.includes("b-untracked"));
  clean("timeline", tl);
}

// ---------- Week ----------
{
  const s = Object.assign(base(), { studyMin: 300, offUsedMin: 12 });
  ui.setSnap(s);
  const mk = (day, study, off, saved = true) => ({ day, saved, studyMin: study, offUsedMin: off, goalMin: 720, limitMin: 30, ms: { study: study * 60000, away: 3600000 }, subjects: [{ label: "Quant", ms: 3600000 }] });
  const days = [mk("2026-12-09", 410, 24), mk("2026-12-10", 559, 31), mk("2026-12-11", 730, 17), mk("2026-12-12", 0, 0, false), mk("2026-12-13", 724, 11), mk("2026-12-14", 721, 22), mk("2026-12-15", 999, 999)];
  const st = ui.weekStats(days, s);
  const total = 410 + 559 + 730 + 724 + 721 + 300;
  eq("week total (today from the snapshot)", st.total, total);
  eq("week days with a record", st.daysWith, 6);
  eq("week average floors", st.avg, Math.floor(total / 6));
  eq("week goal met", st.goalMet, 3);
  eq("week under the limit", st.under, 5);
  eq("week best day", st.best.d.day, "2026-12-11");
  eq("week goal streak ends today", st.goalRow, 0);
  const prev = ui.weekStats([mk("2026-12-02", 600, 10), mk("2026-12-03", 600, 10)], s);
  eq("trend", ui.trendText(st, prev), ui.fmtMin(total - 1200) + " more than the week before");
  const h = ui.weekHtml(days, s, [mk("2026-12-02", 600, 10)]);
  clean("week", h);
  check("week: dates in words", text(h).includes("Thu 10 Dec") && !h.includes(">2026-12-10<"));
  check("week: over-limit day in red", /class="r num over">31 \/ 30 min/.test(h));
  check("week: goal line labelled", text(h).includes("12h goal"));
  check("week: no record shows a dash, not a bar", (h.match(/val none/g) || []).length === 1);
  check("week: today outlined", h.includes('class="col today"'));
  check("week: trend shown", text(h).includes("more than the week before"));
  const bars = h.slice(h.indexOf('class="bars"'), h.indexOf('class="days"'));
  check("week: study-only bars", !/b-away|b-essential|b-offtask/.test(bars));
  const empty = ui.weekHtml([mk("2026-12-15", 0, 0)], Object.assign(base(), { studyMin: 0, offUsedMin: 0 }));
  check("week: first day message", text(empty).includes("Your week fills in from today"));
}

// ---------- Record: one table, WHY on every row, only working buttons ----------
{
  const s = Object.assign(base(), { noStudyMark: ["claude.ai", "youtube.com"], marksLeft: 3 });
  ui.setSnap(s);
  const segs = [
    { s: iso(-300), e: iso(-240), b: "study", l: "claude.ai", w: "matches claude.ai/artifact/*" },
    { s: iso(-240), e: iso(-230), b: "offtask", l: "claude.ai", w: "on your list as off-task" },
    { s: iso(-230), e: iso(-220), b: "away", l: "" },
    { s: iso(-220), e: iso(-200), b: "study", l: "Offline (self-reported)", self: true },
    { s: iso(-200), e: iso(-190), b: "offtask", l: "vlc" },
    { s: iso(-190), e: iso(-180), b: "essential", l: "notepad.exe", w: "Essential: notes" },
  ];
  const rv = [{ name: "claude.ai", kind: "site", bucket: "study", seconds: 3600, canMarkStudy: false }, { name: "claude.ai", kind: "site", bucket: "offtask", seconds: 600, canMarkStudy: false },
    { name: "vlc.exe", kind: "app", bucket: "offtask", seconds: 600, canMarkStudy: true }, { name: "notepad.exe", kind: "app", bucket: "essential", seconds: 600, canMarkStudy: true }];
  const g = ui.siteGroups(segs, rv, true);
  const sum = g.reduce((a, x) => a + x.ms, 0);
  eq("record rows add up (review rows plus away and offline study)", sum, (3600 + 600 + 600 + 600) * 1000 + 10 * 60000 + 20 * 60000);
  check("record: every row says why", g.every((x) => x.why), JSON.stringify(g.map((x) => [x.name, x.why])));
  check("record: twin rows named", g.some((x) => x.name === "claude.ai" && x.part === "study pages") && g.some((x) => x.name === "claude.ai" && x.part === "other pages"));
  const t = ui.siteTable(g, true);
  clean("record table", t);
  check("record: one name for offline study (bug #15)", (text(t).match(/Offline study/g) || []).length === 1 && !t.includes("self-reported"), text(t));
  check("record: no Study for an off-task-list site", /claude\.ai<\/b> <span class="muted">\(other pages\)[\s\S]*?On your off-task list/.test(t));
  check("record: programs can be marked too", t.includes('data-host="vlc.exe"') && t.includes('data-host="notepad.exe"'));
  check("record: no buttons on away or offline study", !t.includes('data-host="Away"') && !t.includes('data-host="Offline study"'));
  ui.setSnap(Object.assign({}, s, { marksLeft: 0 }));
  check("record: no marks left disables Study, says why", /disabled title="No marks left today"/.test(ui.markCtl({ name: "example.org", kind: "site", bucket: "offtask", canMark: true }, "k")));
  ui.setSnap(s);
  const day = { day: "2026-12-14", ms: { study: 3600000, offtask: 600000 }, goalMin: 720, limitMin: 30, segments: segs, events: ["20:05 Study Guard stopped working for 6m0s: not counted (its own fault)", "4:28 PM pass 1 of 2 used"] };
  const r = ui.recordHtml(day, null, "2026-12-14", "");
  clean("past record", r);
  check("record: events in the 12-hour clock (bug #16)", text(r).includes("8:05 PM") && text(r).includes("4:28 PM") && !text(r).includes("20:05") && !r.includes("6m0s"));
  check("record: past day summary", text(r).includes("Goal not met") && text(r).includes("Studied 1h 00m"));
  check("record: no buttons on a past day", !r.includes('data-act="mark"'));
}

// ---------- Rules ----------
{
  eq("cap 0 is no limit", ui.capText({ cat: "study", capMin: 0 }), "No limit");
  eq("cap 60", ui.capText({ cat: "study", capMin: 60 }), "60 min a day");
  eq("no cap text off study", ui.capText({ cat: "offtask", capMin: 0 }), "");
  eq("subgroup newspaper", ui.subgroupOf({ kind: "site", cat: "study", subject: "Newspaper" }), "Newspapers");
  eq("subgroup mock", ui.subgroupOf({ kind: "site", cat: "study", id: "testbook" }), "Mock tests");
  eq("subgroup portal", ui.subgroupOf({ kind: "site", cat: "essential", note: "Exam portal" }), "Exam portals");
  eq("subgroup program", ui.subgroupOf({ kind: "app", cat: "offtask" }), "Programs");
  const rules = [
    { id: "thehindu", kind: "site", pattern: "*.thehindu.com/*", cat: "study", subject: "Newspaper", capMin: 60, enabled: true },
    { id: "", kind: "site", pattern: "*.thehindu.com/entertainment/*", cat: "offtask", enabled: true, note: "Entertainment pages" },
    { id: "ncert", kind: "site", pattern: "*.ncert.nic.in/*", cat: "study", capMin: 0, enabled: true },
    { id: "yt", kind: "site", pattern: "*.youtube.com/*", cat: "offtask", enabled: false },
  ];
  const s = Object.assign(base(), { settings: Object.assign(base().settings, { rules, limitMin: 30, passesPerDay: 2, passMin: 5, passWaitSec: 60, examName: "IBPS SO", studyGoalMin: 720, studyFolders: [] }) });
  ui.setSnap(s);
  const h = ui.rulesHtml(JSON.parse(JSON.stringify(s.settings)), s);
  clean("rules", h);
  check("rules: cap 0 never reads as 0 min", !/>\s*0 min a day/.test(h) && text(h).includes("No limit"));
  check("rules: grouped", text(h).includes("Newspapers") && text(h).includes("Study sites"));
  check("rules: child rule folded under its paper", text(h).includes("Entertainment pages stay off-task"), text(h));
  check("rules: switched-off rule dimmed", /class="rule disabled"/.test(h));
  check("rules: units as suffixes", h.includes('<span class="suffix"><input type="number" id="s-limitMin"'));
}

// ---------- Real engine output ----------
let realDay = null, realWeek = null;
const snaps = [];
for (const a of process.argv.slice(3)) {
  if (a.startsWith("day=")) realDay = JSON.parse(fs.readFileSync(a.slice(4), "utf8"));
  else if (a.startsWith("week=")) realWeek = JSON.parse(fs.readFileSync(a.slice(5), "utf8"));
  else snaps.push(a);
}
for (const f of snaps) {
  const s = JSON.parse(fs.readFileSync(f, "utf8"));
  ui.setSnap(s);
  ui.setReview([{ name: "example.org", kind: "site", bucket: "offtask", seconds: 600, canMarkStudy: true }, { name: "notepad.exe", kind: "app", bucket: "essential", seconds: 30, canMarkStudy: false }]);
  let h = "";
  try { h = ui.todayHtml(s); } catch (e) { check(f + " today", false, e.stack); continue; }
  clean(f + " today", h);
  check(f + " study number from the engine", text(h).includes(ui.fmtMin(s.studyMin)), s.studyMin);
  check(f + " review only on watch-only day", h.includes("Review your day") === !!s.watchOnly);
  if (s.watchOnly) {
    check(f + " site has buttons", h.includes('data-host="example.org"'));
    check(f + " app that can't be study has none", !h.includes('data-host="notepad.exe"'));
  }
  if (s.pending) check(f + " pending chips", text(h).includes("From tomorrow") && h.includes('class="chip"'));
  const s2 = Object.assign({}, s, { faultMs: 3 * 60000 + 5000, selfMs: 40 * 60000 });
  ui.setSnap(s2);
  const h2 = ui.todayHtml(s2);
  clean(f + " today+fault", h2);
  check(f + " fault in the legend", text(h2).includes("Study Guard was off 3 min"), text(h2).match(/Study Guard was off[^,]*/));
  check(f + " key changes with prompt", ui.todayKey(s2) !== ui.todayKey(Object.assign({}, s2, { prompt: { id: 7, ms: 600000 } })));
  ui.setSnap(s);
  if (realWeek) {
    const w = ui.weekHtml(realWeek, s);
    clean(f + " week", w);
    const last = realWeek[realWeek.length - 1];
    check(f + " week today equals Today", last.day !== s.day || last.studyMin === s.studyMin, last.studyMin + " vs " + s.studyMin);
  }
  if (realDay && realDay.day === s.day) clean(f + " record", ui.recordHtml(realDay, null, s.day, ""));
  for (const inf of [{}, { serviceRunning: true, incognitoOff: true, guestOff: true, addPersonOff: true }, { serviceRunning: false, incognitoOff: false, guestOff: false, addPersonOff: false }]) {
    ui.setInfo(inf);
    const c = ui.setupChecksHtml();
    clean(f + " setup " + JSON.stringify(inf), c);
    if (inf.serviceRunning === false) check(f + " setup shows Not yet", c.includes("Not yet"));
    if (inf.serviceRunning === undefined) check(f + " setup shows Can't tell", c.includes("Can&#39;t tell") || c.includes("Can't tell"));
    if (inf.serviceRunning === true && s.extConnected) check(f + " setup all done", c.includes("6 of 6 done"));
  }
}
if (failed) process.exit(1);
console.log("ui_check ok");
