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
  // B17: a clock time never wraps away from its AM/PM: always joined by U+00A0.
  check(name + " joins every clock time to its AM/PM", !/\d[ \t]+[AP]M\b/.test(html), (html.match(/.{0,60}\d[ \t]+[AP]M\b.{0,20}/) || [])[0]);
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
check("fmtHour", ui.fmtHour(4) === "4\u00a0AM" && ui.fmtHour(0) === "12\u00a0AM" && ui.fmtHour(12) === "12\u00a0PM" && ui.fmtHour(23) === "11\u00a0PM");
eq("fmtClock evening", ui.fmtClock(new Date(2026, 11, 15, 20, 5)), "8:05\u00a0PM");
eq("fmtClock after midnight", ui.fmtClock(new Date(2026, 11, 15, 0, 5)), "12:05\u00a0AM");
eq("B17 engine text gets the no-break space", ui.esc("blocked until 4 AM, ends at 9:29 pm or 9:29 PM."), "blocked until 4\u00a0AM, ends at 9:29 pm or 9:29\u00a0PM.");
eq("fmtClock bad input", ui.fmtClock("nonsense"), "");
eq("fmtClockMin", ui.fmtClockMin(1380), "11\u00a0PM");
eq("fmtCountdown", ui.fmtCountdown(1694), "28:14");
eq("fmtCountdown m:ss, no leading zero", ui.fmtCountdown(204), "3:24");
eq("fmtCountdown pass 3:01", ui.fmtCountdown(181), "3:01");
eq("fmtCountdown under a minute", ui.fmtCountdown(9), "0:09");
eq("fmtCountdown 12:05", ui.fmtCountdown(725), "12:05");
eq("fmtCountdown hours pad minutes", ui.fmtCountdown(3600 + 65), "1:01:05");
eq("fmtClock on the hour drops :00", ui.fmtClock(new Date(2026, 11, 15, 21, 0)), "9\u00a0PM");
eq("fmtClock 4 AM", ui.fmtClock(new Date(2026, 11, 15, 4, 0)), "4\u00a0AM");
eq("fmtCountdown hours", ui.fmtCountdown(3723), "1:02:03");
eq("fmtDay", ui.fmtDay("2026-12-15"), "Tue 15 Dec");
eq("goDur 6m0s", ui.goDur("6m0s"), "6 min");
eq("goDur 1h2m0s", ui.goDur("1h2m0s"), "1h 02m");
eq("goDur 45s", ui.goDur("45s"), "under 1 min");
eq("fmtStamp", ui.fmtStamp("2026-12-15 20:58"), "Tue 15 Dec, 8:58\u00a0PM");
eq("fmtStamp on the hour", ui.fmtStamp("2026-12-15 20:00"), "Tue 15 Dec, 8\u00a0PM");
eq("event on the hour", ui.eventText("20:00 pass 1 of 2 used").t, "8\u00a0PM");
{
  // Time fields: the app's own 12-hour words, never "05:00 AM".
  const o = ui.timeOptions(300);
  check("time field 5\u00a0AM selected", /<option value="300" selected>5\u00a0AM<\/option>/.test(o), o.slice(0, 200));
  check("time field 11:30\u00a0PM", o.includes(">11:30\u00a0PM<") && !/>0\d:/.test(o));
  check("time field keeps an off-grid time", ui.timeOptions(1387).includes('value="1387" selected>11:07\u00a0PM'));
}
// Friendly program names: the engine's display name wins, else its name for the file, else no ".exe" and a capital.
eq("showName display", ui.showName("vlc.exe", "VLC media player"), "VLC media player");
eq("showName exe", ui.showName("calculatorapp.exe"), "Calculator");
eq("showName bare program", ui.showName("vlc"), "VLC media player");
eq("showName unknown program", ui.showName("sumthing.exe"), "Sumthing");
eq("showName site unchanged", ui.showName("youtube.com"), "youtube.com");
eq("showName offline study", ui.showName("Offline (self-reported)"), "Offline study");
{
  // Two names for two things (N3): charged "Not tracked", uncharged "Study Guard was off".
  const a = ui.eventText("19:51 Study Guard was not running for 3m0s while the laptop was on").text;
  const b = ui.eventText("19:51 Study Guard stopped working for 6m0s: not counted (its own fault)").text;
  check("N3 charged gap is Not tracked", a.startsWith("Not tracked for 3 min") && !/Study Guard was off/.test(a), a);
  check("N3 uncharged gap is Study Guard was off", b.startsWith("Study Guard was off for 6 min") && /Not charged/.test(b), b);
}
eq("one name for self-reported time", ui.cleanLabel("Offline (self-reported)"), "Offline study");
{
  const e1 = ui.eventText("20:05 Study Guard stopped working for 6m0s: not counted (its own fault)");
  eq("old event clock", e1.t, "8:05\u00a0PM");
  check("old event words", e1.text.includes("6 min") && !e1.text.includes("6m0s") && e1.text.includes("Not charged to you"), e1.text);
  const e2 = ui.eventText("4:28 PM away time counted as offline study (your report): 20 min");
  eq("12-hour event clock kept", e2.t, "4:28\u00a0PM");
  eq("event in the app's words", e2.text, "Away time counted as Offline study: 20 min");
  eq("12 AM event", ui.eventText("12:10 AM pass 1 of 2 used").t, "12:10\u00a0AM");
  eq("12 PM event", ui.eventText("12:10 PM pass 1 of 2 used").t, "12:10\u00a0PM");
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
  blocked: [{ blocking: true, blockReason: "limit", offUsedMin: 30, offLeftMin: 0 }, "plain ok", "blocked", "Offline study"],
  pass: [{ passUntil: iso(4), passLeftSec: 240, offUsedMin: 30, offLeftMin: 0, passesUsed: 1 }, null, "pass", "Start 50-min focus"],
  practice: [{ watchOnly: true, offUsedMin: 73, offLeftMin: 0, extConnected: false, current: { bucket: "offtask", now: { label: "Chrome" } } }, null, "practice", null],
  focus: [{ focusUntil: iso(28), blocking: true, blockReason: "focus" }, null, "focus", null],
  offline: [{ offline: { subject: "Quant", started: iso(-35), nextCheck: iso(25) }, offlineElapsedSec: 35 * 60 + 5 }, null, "offline", null],
  offlineCheck: [{ offline: { subject: "Quant", started: iso(-50), nextCheck: iso(-5), checkShown: true, countedMs: 45 * 60000 }, offlineAnswerBy: iso(10), offlineElapsedSec: 3000 }, "warn", "offline-check", null],
  offlinePaused: [{ offline: { subject: "Quant", started: iso(-50), paused: true }, offlineElapsedSec: 600 }, null, "offline-paused", "Resume"],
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
check("near: nudge is true and short (N7, no orphan)", text(html.near).includes("are blocked until 4 AM. A focus block helps.") && !/stay on track|protects the rest/.test(text(html.near)), text(html.near).slice(0, 300));
check("near: left said once", (text(html.near).match(/6 min/g) || []).length === 1, text(html.near).slice(0, 400));
check("blocked: hero says blocked, in red", html.blocked.includes('class="stat bad word"') && text(html.blocked).includes("Blocked until 4 AM"));
check("blocked: pass offered in the strip", html.blocked.includes("Use a pass (2 left)"));
check("blocked: until 4 AM said once", (text(html.blocked).match(/4 AM/g) || []).length === 1, text(html.blocked).slice(0, 300));
// The hero carries the red lock; the "still open" strip carries a green shield-check, never a lock.
check("blocked: shield-check in the strip", /class="strip plain ok"[^>]*><svg[^>]*><path fill="currentColor" d="M10 1.5 3 4.2/.test(html.blocked) && !/class="strip plain ok"[^>]*><svg[^>]*><path fill="currentColor" d="M6 8V6/.test(html.blocked), html.blocked.slice(0, 300));
check("blocked: used line, no period", text(html.blocked).includes("30 of 30 min used") && !text(html.blocked).includes("min used."));
check("blocked: no focus button", !html.blocked.includes('data-act="focus"'));
// Bug #1: a pass is open, so nothing says "blocked until 4 AM" as if it were blocked now.
check("pass: hero shows the pass, not Blocked", !html.pass.includes("stat bad") && text(html.pass).includes("Pass") && html.pass.includes('data-tick="down"'));
check("pass: no Use a pass button", !html.pass.includes('data-act="pass"'));
// Bug #2: the practice day blocks nothing and is never red.
check("practice: never blocked", !/(?<!Nothing is )blocked until/i.test(text(html.practice)) && !html.practice.includes("stat bad") && !html.practice.includes("meter bad") && !html.practice.includes("strip bad"));
check("practice: over the limit, not blocking", text(html.practice).includes("Over the 30 min limit by 43 min"), text(html.practice));
check("practice: Getting started card", text(html.practice).includes("Getting started"));
// N5: a practice day says "Practice day" once, has one primary (Connect Chrome), and nothing red.
eq("practice: Practice day once", (text(html.practice).match(/Practice day/g) || []).length, 1);
check("practice: one primary is Connect Chrome", (html.practice.match(/class="(btn )?primary[^"]*"/g) || []).length === 1 && /btn primary small" href="#setup"/.test(html.practice));
check("practice: calm, amber", html.practice.includes('class="stack calm"') && html.practice.includes('class="dot warn"') && !html.practice.includes('class="dot offtask"') && !/stat bad|meter bad|strip bad|pill offtask/.test(html.practice));
check("practice: no use-your-laptop sentence twice", (text(html.practice).match(/as usual/g) || []).length === 1);
check("practice: no passes, no pace shaming", !html.practice.includes('data-act="pass"') && !/can.t be reached/i.test(text(html.practice)));
check("focus: countdown in the Now card", /class="clock focus"><span data-tick="down"[^>]*>28:00</.test(html.focus), html.focus.match(/clock focus.{0,80}/));
check("focus: until said once, no banner", (text(html.focus).match(/until/g) || []).length === 1 && !html.focus.includes('class="strip'), text(html.focus).slice(0, 400));
check("focus: passes line under the countdown", text(html.focus).includes("Passes don't work now"));
check("focus: off-task card dimmed", html.focus.includes('class="stat dim"') && text(html.focus).includes("Not used during focus"));
check("offline: elapsed clock", /class="clock good"><span data-tick="up"[^>]*>35:05</.test(html.offline));
check("offline: said once, no banner", !html.offline.includes('class="strip') && (text(html.offline).match(/Offline study/g) || []).length === 1, text(html.offline).slice(0, 300));
// N2: while the check waits, the counted time is frozen (no ticking clock) and amber, with Answer by.
check("offline check: timer frozen", !html.offlineCheck.includes('data-tick="up"') && /class="clock frozen">45:00</.test(html.offlineCheck) && !/clock warn/.test(html.offlineCheck), html.offlineCheck.match(/clock.{0,60}/));
check("offline check: I stopped offered", html.offlineCheck.includes('data-act="offStop"') && text(html.offlineCheck).includes("No, I stopped"));
check("offline: no Offline study or focus button", !html.offline.includes('data-act="offline"') && !html.offline.includes('data-act="focus"'));
check("offline check: answer-by", text(html.offlineCheck).includes("Answer by"));
check("away: yes is primary", /class="primary" data-act="awayYes"/.test(html.away));
check("remind: over, reminders only", text(html.remindOver).includes("reminders only") && text(html.remindOver).includes("10 min over"));
// Pass: the bar shows pass time left (4:00 of 5:00 = 80%), and passes left.
check("pass: bar is pass time left", /class="meter warn"[^>]*><i style="width:80%"/.test(html.pass), html.pass.match(/meter warn.{0,80}/));
check("pass: passes left, one line with no orphan", text(html.pass).includes("Then blocked until 4 AM · 1 pass left") && !text(html.pass).includes("left today.") && text(html.pass).includes("still adds up"), text(html.pass).slice(0, 500));
check("pass: countdown without a leading zero", /data-tick="down"[^>]*>4:00</.test(html.pass), html.pass.match(/data-tick="down"[^>]*>[^<]*/));
check("pass: no banner", !html.pass.includes('class="strip'));
check("away: the Now card stays", html.away.includes('aria-label="Right now"') && !html.away.includes("Nothing in front yet"), html.away.slice(0, 400));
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
  check("first run: a sliver says under 1 min", h.includes("Off-task under 1 min"), h);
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
  // Round 5: no "+40m" on the hero; the extra time in plain words on the pace line.
  check("goal reached: no '+40m'", !/\+\d|\d+m\b(?!in)/.test(text(ui.heroHtml(s)).replace(/\d+h \d+m/g, "")) && text(h).includes("12h goal reached. 40 min over your goal. Day 3 in a row."), text(ui.heroHtml(s)));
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
  check("legend: no stray comma before not charged", !l.includes(", not charged") && /<\/b> <span class="tail">· not charged<\/span>/.test(l), l.slice(-200));
  // N4: off-task + not tracked always add up to the hero's number.
  for (let i = 0; i < 2000; i++) {
    const off = Math.floor(Math.random() * 40 * 60000), unt = Math.floor(Math.random() * 10 * 60000);
    const used = Math.floor((off + unt) / 60000);
    const p = ui.offParts({ offtask: off, untracked: unt }, used);
    if (p.off + p.unt !== used || p.off < 0 || p.unt < 0) { check("offParts add up", false, JSON.stringify([off, unt, used, p])); break; }
  }
  const s = Object.assign(base(), { offUsedMin: 12, ms: { study: 300 * 60000, offtask: 9 * 60000 + 59000, untracked: 2 * 60000 + 30000 } });
  ui.setSnap(s);
  const raw = ui.todayHtml(s);
  const h = text(raw);
  check("hero parts: 9 off-task and 3 not tracked", h.includes("12 of 30 min used 9 off-task · 3 not tracked"), h.slice(0, 600));
  // Two lines, so "used" never wraps alone: the sum (13px meta), then its parts (12px caption).
  check("hero shows the sum on its own line", /<p class="meta">12 of 30 min used<\/p><p class="cap split"[^>]*>9 off-task · 3 not tracked<\/p>/.test(raw), raw.match(/off-side.{0,900}/));
  check("hero: no = sum sentence", !h.includes(" = 12 of 30"));
  check("legend parts match the hero", h.includes("Off-task 9 min") && h.includes("Not tracked 3 min"), h);
  check("legend: every colour", ["b-study", "b-offtask", "b-untracked", "b-off"].every((c) => l.includes("sw " + c)));
  check("legend: offline study inside study, own swatch", text(l).includes("Study 1h 00m · 20 min offline") && l.includes('class="sw b-study self"'), text(l));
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
  // N9: today is unfinished, so the average, goal-met and under-the-limit count full days only.
  eq("week full days", st.daysDone, 5);
  eq("week average floors, full days only", st.avg, Math.floor((total - 300) / 5));
  eq("week goal met", st.goalMet, 3);
  eq("week under the limit (today left out)", st.under, 4);
  eq("week best day", st.best.d.day, "2026-12-11");
  eq("week goal streak runs to yesterday", st.goalRow, 2);
  const prev = ui.weekStats([mk("2026-12-02", 600, 10), mk("2026-12-03", 600, 10)], s);
  eq("trend", ui.trendText(st, prev), ui.fmtMin(Math.floor((total - 300) / 5) - 600) + " more a day than the week before");
  const h = ui.weekHtml(days, s, [mk("2026-12-02", 600, 10)]);
  clean("week", h);
  check("week: dates in words", text(h).includes("Thu 10 Dec") && !h.includes(">2026-12-10<"));
  check("week: over-limit day in red", /class="r num over">31 \/ 30 min/.test(h));
  check("week: goal line labelled", text(h).includes("12h goal"));
  check("week: no record shows a dash, not a bar", (h.match(/val none/g) || []).length === 1);
  check("week: today marked with a dot, not a ring", h.includes('class="col today"') && h.includes('class="today-dot"') && (h.match(/today-dot/g) || []).length === 1);
  check("week: within the limit wording", text(h).includes("Within the off-task limit") && !text(h).includes("Under 30 min"));
  check("week: trend shown", text(h).includes("more a day than the week before"));
  check("week: tiles say full days", text(h).includes("of 5 full days"));
  check("week: one bar colour", !h.includes("bar part"));
  check("week: goal on the axis, not over a bar", /<div class="goal"[^>]*><span>12h<\/span>/.test(h));
  check("week: rows open with a chevron", (h.match(/class="go" aria-hidden="true">›/g) || []).length === 6);
  check("week: Ticked text only with a tick", !text(h).includes("Ticked days"));
  const bars = h.slice(h.indexOf('class="bars"'), h.indexOf('class="days"'));
  check("week: study-only bars", !/b-away|b-essential|b-offtask/.test(bars));
  const empty = ui.weekHtml([mk("2026-12-15", 0, 0)], Object.assign(base(), { studyMin: 0, offUsedMin: 0 }));
  check("week: first day message", text(empty).includes("Each day adds a bar"));
  check("week: empty week shows no numbers", !text(empty).includes("Daily average") && !text(empty).includes("of 1 day"), text(empty));
}

// ---------- Round 4: Week y-max, today in goal met and best day ----------
{
  const mk = (day, study, off, saved = true) => ({ day, saved, studyMin: study, offUsedMin: off, goalMin: 720, limitMin: 30, ms: { study: study * 60000 } });
  const s = Object.assign(base(), { day: "2026-12-18", studyMin: 760, offUsedMin: 14 });
  ui.setSnap(s);
  const days = [mk("2026-12-12", 410, 24), mk("2026-12-13", 559, 31), mk("2026-12-14", 614, 17), mk("2026-12-15", 469, 28), mk("2026-12-16", 704, 11), mk("2026-12-17", 649, 22), mk("2026-12-18", 760, 14)];
  const st = ui.weekStats(days, s);
  eq("week: today at the goal joins goal met", st.goalMet, 1);
  eq("week: today at the goal can be the best day", st.best && st.best.today, true);
  eq("week: within the limit counts 30 of 30", ui.weekStats([mk("2026-12-16", 600, 30), mk("2026-12-18", 0, 0)], Object.assign(base(), { day: "2026-12-18", studyMin: 0 })).under, 1);
  const h = ui.weekHtml(days, s);
  check("week: best day says Today", text(h).includes("Best day: Today, 12h 40m"), text(h));
  check("week: goal met says and today", text(h).includes("1 of 6 full days and today"), text(h));
  // y-max = max(goal, highest bar) x 1.05: the 760-min bar is 760/798 = 95.24% tall, the 12h goal 90.23%.
  check("week: y-max from the highest bar", /class="bar" style="height:95\.24%"/.test(h), h.match(/class="bar" style="height:[^"]*"/g));
  check("week: goal line under y-max", /class="goal" style="bottom:90\.23%"/.test(h), h.match(/class="goal" style="[^"]*"/));
  check("week: 12px goal tick", h.includes('class="gtick"') && !/icon tick/.test(h));
  const notYet = Object.assign(base(), { day: "2026-12-18", studyMin: 300 });
  ui.setSnap(notYet);
  const st2 = ui.weekStats(days.slice(0, 6).concat([mk("2026-12-18", 300, 14)]), notYet);
  check("week: today under the goal stays out of best and goal met", st2.goalMet === 0 && !st2.best.today, JSON.stringify([st2.goalMet, st2.best && st2.best.d.day]));
  const flat = ui.weekHtml([mk("2026-12-17", 300, 10), mk("2026-12-18", 0, 0)], Object.assign(base(), { day: "2026-12-18", studyMin: 0 }));
  check("week: goal sets y-max when bars are lower", /class="goal" style="bottom:95\.24%"/.test(flat), flat.match(/class="goal" style="[^"]*"/));
}

// ---------- Round 4: away question with answer-by and a subject picker; offline check wording ----------
{
  const s = Object.assign(base(), { prompt: { id: 9, ms: 13 * 60000, until: new Date(NOW.getTime() + 15 * 60000).toISOString() }, settings: Object.assign(base().settings, { keywords: { Quant: ["x"], Reasoning: ["y"] } }) });
  ui.setSnap(s);
  ui.setAwayPick(0);
  const h = ui.todayHtml(s);
  check("away: answer-by time shown", text(h).includes("Answer by " + text(ui.fmtClock(s.prompt.until)) + "."), text(h).slice(0, 300));
  check("away: wording matches native", text(h).includes("Yes, I was studying") && text(h).includes("No, I was on a break"));
  ui.setAwayPick(9, "Reasoning");
  const p = ui.todayHtml(s);
  check("away: Yes opens subject chips", /name="awaySub" value="Quant"/.test(p) && /name="awaySub" value="Reasoning"[^>]*checked/.test(p) && /name="awaySub" value="General"/.test(p), p.slice(0, 900));
  check("away: picker confirms as offline study", /class="primary" data-act="awayYesGo"[^>]*>Count as Offline study</.test(p) && p.includes('data-act="awayBack"'));
  check("away: picker keeps the answer-by", text(p).includes("Answer by"));
  // Round 6: the subject studied last is named on "Yes", as in the native window; "Another subject…" opens the chips.
  ui.setAwayPick(0);
  const sq = Object.assign({}, s, { prompt: Object.assign({}, s.prompt, { subject: "Quant" }) });
  const q = ui.todayHtml(sq);
  check("away: Yes names the subject", text(q).includes("A yes counts it as Offline study in Quant, the subject you studied last.") && text(q).includes("Answer by"), text(q).slice(0, 400));
  check("away: one-click Yes and Another subject", /class="primary" data-act="awayYesSub"[^>]*>Yes, I was studying</.test(q) && /class="tertiary" data-act="awayYes"[^>]*>Another subject\u2026</.test(q), q.slice(0, 1200));
  clean("away picker", p);
  ui.setAwayPick(0);
  eq("subject list ends with General once", ui.subjectList().join(","), "Quant,Reasoning,General");
  const oc = Object.assign(base(), { offline: { subject: "Quant", started: iso(-50), nextCheck: iso(-5), checkShown: true, countedMs: 45 * 60000 }, offlineAnswerBy: iso(10) });
  ui.setSnap(oc);
  check("offline check: Yes, still studying (as the native window)", (ui.stateOf(oc).acts || []).some((a) => a.label === "Yes, still studying"));
}

// ---------- Round 4: one reason for Not tracked; Chrome-only row locked; titles ----------
{
  const s = Object.assign(base(), { marksLeft: 3 });
  ui.setSnap(s);
  const why = "Study Guard wasn't running (closed or stopped). Counts toward the off-task limit.";
  const u = ui.siteGroups([{ s: iso(-20), e: iso(-10), b: "untracked", l: "Not tracked", w: "Study Guard wasn't running while the laptop was in use, so this counts as off-task" }], [], true)[0];
  eq("not tracked: Record row reason", u.why, why);
  eq("not tracked: event reason", ui.eventText("7:57 PM Not tracked for 3 min: Study Guard couldn't see while the laptop was on. Counted as off-task.").text, "Not tracked for 3 min: " + why);
  eq("not tracked: old event reason", ui.eventText("20:05 Study Guard was not running for 3m0s while the laptop was on").text, "Not tracked for 3 min: " + why);
  check("not tracked: legend tip", ui.legendHtml({ study: 60000, untracked: 120000 }, {}).includes('title="' + why.replace(/'/g, "&#39;") + '"'));
  const d = JSON.parse(JSON.stringify(base().settings));
  d.rules = []; d.studyFolders = [];
  check("not tracked: Rules hint", !text(ui.rulesHtml(d, s)).includes("couldn't see counts") && text(ui.rulesHtml(d, s)).includes("Study Guard wasn't running counts here too"));
  // Chrome while the extension wasn't connected: its own row, its mark locked.
  const rv = [{ name: "chrome", kind: "browser", display: "Chrome (extension not connected)", bucket: "offtask", seconds: 60, canMarkStudy: false }, { name: "explorer.exe", kind: "app", display: "File Explorer", bucket: "essential", seconds: 60, canMarkStudy: false }];
  const g = ui.siteGroups([], rv, true);
  const t = ui.siteTable(g, true);
  check("chrome row: shown, locked, points to Setup", text(t).includes("Chrome (extension not connected)") && text(t).includes("Off-task Connect Chrome") && t.includes('class="pill locked"') && !t.includes('data-host="chrome"'), text(t));
  check("chrome row: says why", g[0].why.includes("extension wasn't connected"), g[0].why);
  const segRow = ui.markCtl({ name: "Chrome", kind: "app", bucket: "offtask", segs: [] }, "k");
  check("record: Chrome (other pages) row locked", segRow.includes("Connect Chrome") && !segRow.includes('data-act="mark"'), segRow);
  check("record: other programs still markable", ui.markCtl({ name: "vlc.exe", kind: "app", bucket: "offtask", canMark: true }, "k").includes('data-act="mark"'));
  const r = ui.recordHtml({ day: s.day, ms: {}, segments: [], events: ["7:57 PM Study Guard was off for 6 min by its own fault. Not charged."] }, [], s.day, "");
  check("record: title is Record on today too", /<h1 class="page-title">Record<\/h1>/.test(r));
  // Help: action cards use 17/600 titles; the steps fold away once Chrome is connected.
  ui.setSnap(Object.assign(base(), { extConnected: true }));
  const hp = ui.helpHtml({ version: "1", port: 1, dataDir: "C:\\x" }, []);
  check("help: 17px titles", (hp.match(/class="card-title"/g) || []).length === 3 && !/class="sec-title" id="h[xpa]T"/.test(hp));
  check("help: connected folds the steps", /<details class="howto"><summary>Show the steps/.test(hp));
  check("help: details uses the 12px chevron", /<details class="more-info"><summary>Details<svg[^>]*class="chev"/.test(hp));
  ui.setSnap(Object.assign(base(), { extConnected: false }));
  check("help: not connected shows the steps", /<details class="howto" open>/.test(ui.helpHtml({ version: "1", port: 1 }, [])));
  ui.setInfo({ serviceRunning: true, incognitoOff: true, guestOff: true, addPersonOff: true });
  check("setup: Checks is 17px", ui.setupChecksHtml().includes('<h2 class="card-title">Checks</h2>'));
  ui.setSnap(base());
  check("today: pending cancel matches Rules", text(ui.todayHtml(Object.assign(base(), { pending: Object.assign({}, base().settings, { limitMin: 45 }) }))).includes("Cancel tomorrow's changes"));
  // The pace mark has its caption.
  const ph = ui.heroHtml(Object.assign(base(), { pace: { projectedMin: 600 } }));
  check("pace: mark has a caption, or no mark", !ph.includes('class="pace"') || /class="pace-cap[^"]*"[^>]*>pace</.test(ph), ph.slice(0, 400));
  const fh = ui.heroHtml(Object.assign(base(), { focusUntil: iso(20), blocking: true, blockReason: "focus" }));
  check("focus: off-task card says only Not used during focus", text(fh).includes("Not used during focus") && !text(fh).includes("min used"), text(fh));
}

// ---------- Round 4: page chrome and CSS ----------
{
  const dir = require("path").dirname(process.argv[2]);
  const idx = fs.readFileSync(dir + "/index.html", "utf8");
  const css = fs.readFileSync(dir + "/style.css", "utf8");
  check("index: shield favicon", /<link rel="icon" type="image\/svg\+xml" href="data:image\/svg\+xml,[^"]+%231E8E4E/.test(idx));
  check("index: theme colours", idx.includes('name="theme-color" content="#FFFFFF" media="(prefers-color-scheme: light)"') && idx.includes('name="theme-color" content="#0F1215" media="(prefers-color-scheme: dark)"'));
  check("index: offline dialog body in two lines' worth", idx.includes("Study Guard checks about once an hour; using the laptop pauses the timer."));
  check("css: custom select chevron", /select \{ appearance: none;[^}]*height: 36px;[^}]*padding: 0 32px 0 10px;[^}]*var\(--chev\)[^}]*16px 16px/.test(css));
  check("css: no ring on the today bar", !/\.today \.bar \{[^}]*outline/.test(css) && css.includes(".today-dot"));
  check("css: event times left-aligned in the 72px column", /\.events li \{[^}]*72px/.test(css) && /\.events \.t \{[^}]*text-align: left/.test(css));
  check("css: data-card eyebrow 13/600", /\.sec-title \{ font: 600 13px/.test(css));
  check("css: flush links end on the content edge", /button\.tertiary\.flush \{ margin-right: -8px; \}/.test(css));
  check("css: no orphans", /text-wrap: pretty/.test(css));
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
  check("record: no Study for an off-task-list site", /claude\.ai<\/b> <span class="muted">\(other pages\)[\s\S]*?Off-task<\/span> <a href="#rules">Change on Rules/.test(t));
  check("record: programs can be marked too", t.includes('data-host="vlc.exe"'));
  check("record: essential rows say where to change", text(t).includes("Essential Change on Rules") && !t.includes('data-host="notepad.exe"'));
  check("record: no Counted-as column", !t.includes(">Counted as<"));
  check("record: friendly program names", text(t).includes("VLC media player") && text(t).includes("Notepad") && !text(t).includes("vlc.exe"));
  {
    const u = ui.siteGroups([{ s: iso(-20), e: iso(-10), b: "untracked", l: "Study Guard was not running", w: "Untracked counts as off-task" }], [], true)[0];
    check("record: not tracked named so (N3)", u.name === "Not tracked" && /Counts toward the off-task limit/.test(u.why), JSON.stringify([u.name, u.why]));
  }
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
  check("record: past day shows how each counts", r.includes('<span class="pill offtask">Off-task</span>'));
  check("record: day picker in the app's words", text(r).includes("Mon 14 Dec") && /nav-arrow[^>]*>‹/.test(r) && /nav-arrow[^>]*>›/.test(r));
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
  check("rules: section cards with titles", (h.match(/class="card-title"/g) || []).length === 5);
  check("rules: no native time fields", !h.includes('type="time"') && h.includes("11\u00a0PM"));
  // B16: the PDF-name rule has its own checkbox under PDF files; an engine that doesn't send it reads as on.
  const pdf = h.slice(h.indexOf('id="pdf"'));
  check("B16 PDF-name checkbox under PDF files", /<input type="checkbox" id="pdfName" checked> A PDF named after a subject counts as study/.test(pdf), pdf.slice(0, 1200));
  const off = ui.rulesHtml(Object.assign(JSON.parse(JSON.stringify(s.settings)), { pdfNameStudy: false }), s);
  check("B16 off stays off", /id="pdfName" >/.test(off));
  check("B16 switching it back on starts tomorrow", ui.looser("pdfNameStudy", false, true) && !ui.looser("pdfNameStudy", true, false) && !ui.looser("pdfNameStudy", undefined, true));
  // Number fields: the unit in a fixed slot, the number right-aligned against it.
  const css = fs.readFileSync(require("path").join(require("path").dirname(process.argv[2]), "style.css"), "utf8");
  check("rules: unit in a fixed slot", /\.field \.suffix span \{[^}]*width: 64px/.test(css) && /\.suffix input \{[^}]*text-align: right/.test(css));
  // N6: Claude study pages sit inside the off-task claude.ai/* rule but keep their own row under Study.
  const cl = [
    { id: "claude-artifact", kind: "site", pattern: "claude.ai/artifact/*", cat: "study", enabled: true, note: "Your Claude study pages" },
    { id: "claude-chat", kind: "site", pattern: "claude.ai/*", cat: "offtask", enabled: true, note: "Claude chat" },
    { id: "bhaskar", kind: "site", pattern: "*.bhaskar.com/*", cat: "study", subject: "Newspaper", capMin: 60, enabled: false, note: "Hindi newspaper, 60 min a day (switch on in Setup)" },
    { id: "bhaskar-ent", kind: "site", pattern: "*.bhaskar.com/entertainment/*", cat: "offtask", enabled: true, note: "Entertainment pages of the newspaper" },
  ];
  eq("parentOf: study page not folded under off-task", ui.parentOf(cl, cl[0]), -1);
  eq("parentOf: entertainment folded under the paper", ui.parentOf(cl, cl[3]), 2);
  const lh = ui.ruleListHtml({ rules: cl });
  const studyGroup = lh.slice(0, lh.indexOf("rgroup offtask"));
  check("rules: one header per kind, Study · count", text(lh).includes("Study · 2") && text(lh).includes("Off-task · 1") && !lh.includes('<span class="pill study">Study</span>'), text(lh).slice(0, 200));
  check("rules: claude study pages listed under Study", studyGroup.includes("Your Claude study pages"), text(lh));
  check("rules: off-task claude.ai says except", text(lh).includes("Except claude.ai/artifact: study"), text(lh));
  check("rules: Hindi rows say tick to switch on, once, without the cap again", text(lh).includes("Dainik Bhaskar (Hindi) Hindi newspaper \u00b7 tick to switch on Newspaper 60 min a day") && !text(lh).includes("in Setup") && (text(lh).match(/60 min a day/g) || []).length === 1, text(lh));
  // Programs: the friendly name in bold, the program file as the mono subline.
  const ap = [
    { id: "calc", kind: "app", pattern: "calculatorapp.exe", cat: "essential", enabled: true, note: "Calculator" },
    { id: "calc-old", kind: "app", pattern: "calc.exe", cat: "essential", enabled: true, note: "Calculator" },
    { id: "phone-link", kind: "app", pattern: "phoneexperiencehost.exe", cat: "essential", enabled: true, note: "Phone Link, for calls" },
    { id: "", kind: "app", pattern: "mytool.exe", cat: "offtask", enabled: true },
  ];
  const ah = ui.ruleListHtml({ rules: ap });
  check("rules: programs by friendly name, file as subline", ah.includes('<b>Calculator</b><span class="mono">calculatorapp.exe</span>') && ah.includes('<b>Calculator</b><span class="mono">calc.exe</span>')
    && ah.includes('<b>Phone Link</b><span class="mono">phoneexperiencehost.exe</span>') && ah.includes('<b>Mytool</b><span class="mono">mytool.exe</span>'), ah);
}

{
  // The web's friendly program names are the engine's (core/format.go friendlyNames), entry for entry.
  const pth = require("path"), go = pth.join(pth.dirname(process.argv[2]), "..", "..", "core", "format.go");
  if (fs.existsSync(go)) {
    const src = fs.readFileSync(go, "utf8");
    const blk = src.slice(src.indexOf("var friendlyNames = "), src.indexOf("\n}\n", src.indexOf("var friendlyNames = ")));
    const want = {};
    for (const m of blk.matchAll(/^\s*"([^"]+)":\s*"([^"]+)",/gm)) want[m[1]] = m[2];
    eq("APP_NAMES equal core friendlyNames", JSON.stringify(Object.entries(ui.APP_NAMES).sort()), JSON.stringify(Object.entries(want).sort()));
  }
}
// ---------- Real engine output ----------
// ---------- Round 5 ----------
{
  const dir = require("path").dirname(process.argv[2]);
  const idx = fs.readFileSync(dir + "/index.html", "utf8");
  const css = fs.readFileSync(dir + "/style.css", "utf8");
  // The tray's app window caption: an unqualified theme-color and a manifest.
  check("r5 index: unqualified theme-color", idx.includes('<meta name="theme-color" content="#FFFFFF">'));
  check("r5 index: manifest linked", idx.includes('<link rel="manifest" href="manifest.webmanifest">'));
  const man = JSON.parse(fs.readFileSync(dir + "/manifest.webmanifest", "utf8"));
  check("r5 manifest: theme colour", man.theme_color === "#FFFFFF" && man.name === "Study Guard", JSON.stringify(man));
  // Week: a bar over the goal keeps its true height (its number can't squeeze it).
  check("r5 css: bars never shrink", /\.bars \.bar \{[^}]*flex: none/.test(css) && /\.bars \.val \{[^}]*flex: none/.test(css));
  // Banners: 64px, 12px padding all round.
  check("r5 css: banner 64px with 12px padding", /\.strip \{[^}]*min-height: 64px;[^}]*padding: 12px 12px 12px 16px/.test(css));
  // One 40px header row on every tab.
  check("r5 css: page head 40px", /\.page-head \{[^}]*min-height: 40px/.test(css));
  // Rules: one 112px number field.
  check("r5 css: number fields 112px", /\.field \.suffix \{ width: 112px/.test(css));
  // Review heads: 8px title to helper, 16px to the table.
  check("r5 css: review head rhythm", /\.review-head \{[^}]*margin-bottom: 16px/.test(css) && /\.review-head > h2 \{[^}]*line-height: 32px/.test(css) && /\.review-head > \.meta \{[^}]*margin-top: 1px/.test(css));
  // Offline dialog: the picked subject has a check, a 1.5px green edge and a green fill.
  check("r5 css: picked subject", /\.subj input:checked \+ span \{[^}]*var\(--subj-on\)[^}]*1\.5px solid var\(--study\)/.test(css) && /\.subj input:checked \+ span svg \{ display: block/.test(css));
  check("r5 css: locked chip", /\.pill\.locked \{[^}]*var\(--chip-locked\)/.test(css) && /\.pill\.locked svg \{ width: 12px; height: 12px/.test(css));
}
{
  // B7: Study Guard's own window, from the engine's Chrome row or as a program row: Essential, no Connect Chrome.
  const s = Object.assign(base(), { watchOnly: true, extConnected: false });
  ui.setSnap(s);
  for (const row of [{ name: "Study Guard", kind: "chrome", display: "Study Guard", bucket: "essential", seconds: 230 }, { name: "studyguard.exe", kind: "app", display: "Study Guard", bucket: "essential", seconds: 230, canMarkStudy: false }]) {
    const g = ui.siteGroups([], [row, { name: "explorer.exe", kind: "app", display: "File Explorer", bucket: "essential", seconds: 70 }], true);
    const t = ui.siteTable(g, true);
    const ours = t.slice(0, t.indexOf("File Explorer"));
    eq("B7 " + row.kind + ": own window reason", g[0].why, "Study Guard's own window \u00b7 always essential");
    check("B7 " + row.kind + ": no Connect Chrome, no link", !ours.includes("Connect Chrome") && !/<a /.test(ours.slice(ours.indexOf("<tbody>"))) && ours.includes('class="pill locked"') && text(ours).includes("Essential"), ours);
    check("B7 " + row.kind + ": no mark buttons", !ours.includes('data-act="mark"'));
  }
  // A past day's segment of our own window says the same.
  const pg = ui.siteGroups([{ s: iso(-20), e: iso(-10), b: "essential", l: "Study Guard", w: "Study Guard's own window \u00b7 always essential" }], null, false);
  eq("B7 past day reason", pg[0].why, "Study Guard's own window \u00b7 always essential");
  eq("B7 past day reason from an engine that gave none", ui.siteGroups([{ s: iso(-20), e: iso(-10), b: "essential", l: "Study Guard" }], null, false)[0].why, "Study Guard's own window \u00b7 always essential");
  check("B7 past day: no link", !ui.siteTable(pg, false).includes("<a "));
}
{
  // B9: the rows add up to the legend (largest remainder), first-run: 3m50s + 1m10s under "Essential 5 min".
  const s = Object.assign(base(), { watchOnly: true, ms: { essential: 5 * 60000 + 10000 } });
  ui.setSnap(s);
  ui.setReview([{ name: "Study Guard", kind: "chrome", display: "Study Guard", bucket: "essential", seconds: 230 }, { name: "explorer.exe", kind: "app", display: "File Explorer", bucket: "essential", seconds: 70 }]);
  const h = ui.todayHtml(s);
  const rows = [...h.matchAll(/<td class="r num">([^<]*)<\/td>/g)].map((m) => m[1]);
  check("B9 legend says 5 min", text(h).includes("Essential 5 min"), text(h));
  eq("B9 rows add up to the legend", JSON.stringify(rows), JSON.stringify(["4 min", "1 min"]));
  // Random days: every bucket's rows add up to its legend number.
  for (let k = 0; k < 300; k++) {
    const rv = [], ms = {};
    for (const b of ["study", "offtask", "essential"]) {
      let tot = 0;
      const n = 1 + Math.floor(Math.random() * 6);
      for (let i = 0; i < n; i++) { const sec = Math.floor(Math.random() * 1500); tot += sec * 1000; rv.push({ name: b + i + ".com", kind: "site", bucket: b, seconds: sec }); }
      ms[b] = tot + Math.floor(Math.random() * 50000);
    }
    const lm = ui.legendMins(ms, {});
    const g = ui.siteGroups([], rv, true, lm);
    for (const b of ["study", "offtask", "essential"]) {
      const sum = g.filter((x) => x.bucket === b).reduce((a, x) => a + x.min, 0);
      if (sum !== lm[b].min) { check("B9 random rows add up", false, JSON.stringify([b, sum, lm[b], rv.filter((x) => x.bucket === b)])); k = 1e9; break; }
    }
  }
  // B15: minutes no row's leftover can explain go to no one: no made-up "Other" row, no site inflated.
  const g2 = ui.siteGroups([], [{ name: "a.com", kind: "site", bucket: "offtask", seconds: 60 }], true, ui.legendMins({ offtask: 3 * 60000 }, {}));
  check("B15 no Other row", g2.length === 1 && g2[0].min === 1 && !JSON.stringify(g2).includes("Other"), JSON.stringify(g2));
  // A row never gets more than its own time rounded up, and only one minute.
  for (let k = 0; k < 300; k++) {
    const rv = [];
    let tot = 0;
    for (let i = 0; i < 1 + Math.floor(Math.random() * 6); i++) { const ms = Math.floor(Math.random() * 1500000); tot += ms; rv.push({ name: "s" + i + ".com", kind: "site", bucket: "study", seconds: Math.floor(ms / 1000), ms }); }
    const g = ui.siteGroups([], rv, true, ui.legendMins({ study: tot + Math.floor(Math.random() * 30 * 60000) }, {}));
    if (g.some((x) => x.min > Math.ceil(x.ms / 60000) || x.min < Math.floor(x.ms / 60000))) { check("B15 one number per item", false, JSON.stringify(g)); break; }
  }
}
{
  // B15: the watch-only review lists PDF files like Record (a locked chip: a file counts by its folder or
  // its name), the engine's "N more items" row, and Where time went shows the table's own minutes.
  const s = Object.assign(base(), { watchOnly: true, ms: { study: 62 * 60000 + 5000, offtask: 0 }, studyMin: 62,
    studyTop: [{ label: "claude.ai", ms: 50 * 60000 + 20000 }, { label: "Polity notes.pdf", ms: 11 * 60000 + 45000 }] });
  ui.setSnap(s);
  ui.setReview([
    { name: "claude.ai", kind: "site", display: "claude.ai", bucket: "study", seconds: 3020, ms: 50 * 60000 + 20000, canMarkStudy: false, why: "matches claude.ai/artifact/*" },
    { name: "Polity notes.pdf", kind: "file", display: "Polity notes.pdf", bucket: "study", seconds: 705, ms: 11 * 60000 + 45000, canMarkStudy: false, why: "a PDF named after a study subject (Polity)" },
    { name: "", kind: "more", display: "3 more items", bucket: "study", seconds: 0, ms: 0, count: 3, why: "too many to list here: see Record" },
  ]);
  const h = ui.todayHtml(s);
  const t = text(h);
  check("B15 no Other row on Today", !/\bOther\b/.test(t) && !t.includes("Short visits"), t);
  check("B15 PDF row with the engine's reason", t.includes("Polity notes.pdf A PDF named after a study subject (Polity)"), t);
  check("B15 PDF row has a locked chip and a Rules link", /Polity notes\.pdf[\s\S]*?class="pill locked"[^]*?Change on Rules/.test(h.slice(h.indexOf("Polity notes.pdf"))), h.slice(h.indexOf("Polity notes.pdf"), h.indexOf("Polity notes.pdf") + 900));
  const g = ui.siteGroups([], [
    { name: "claude.ai", kind: "site", bucket: "study", seconds: 3020, ms: 50 * 60000 + 20000 },
    { name: "Polity notes.pdf", kind: "file", bucket: "study", seconds: 705, ms: 11 * 60000 + 45000 }], true, ui.legendMins(s.ms, { studyMin: 62 }));
  eq("B15 rows add up to the legend", g.map((x) => x.min).join("+"), "50+12");
  check("B15 Where time went says the table's number", t.includes("claude.ai 50 min") && t.includes("Polity notes.pdf 12 min"), t.slice(t.indexOf("Where time went")));
}
{
  // One reason per row: Today's review and Record show the engine's words as given (only a capital letter).
  const s = Object.assign(base(), { watchOnly: true });
  ui.setSnap(s);
  const rv = [{ name: "explorer.exe", kind: "app", display: "File Explorer", bucket: "essential", seconds: 120, ms: 120000, why: "part of Windows" },
    { name: "youtube.com", kind: "site", bucket: "offtask", seconds: 600, ms: 600000, canMarkStudy: false, why: "on your off-task list" }];
  const segs = [{ s: iso(-30), e: iso(-28), b: "essential", l: "explorer.exe", display: "File Explorer", w: "part of Windows" }, { s: iso(-20), e: iso(-10), b: "offtask", l: "youtube.com", w: "on your off-task list" }];
  const today = ui.siteGroups([], rv, true), rec = ui.siteGroups(segs, rv, true), past = ui.siteGroups(segs, null, false);
  for (const name of ["explorer.exe", "youtube.com"]) {
    const w = [today, rec, past].map((g) => g.find((x) => x.name === name).why);
    check("one why for " + name, w[0] === w[1] && w[1] === w[2] && w[0] === (name === "youtube.com" ? "On your off-task list" : "Part of Windows"), JSON.stringify(w));
  }
}
{
  // Watch-only: an off-task-list row says so, not "Not on your study list".
  const s = Object.assign(base(), { watchOnly: true });
  ui.setSnap(s);
  const g = ui.siteGroups([], [{ name: "youtube.com", kind: "site", bucket: "offtask", seconds: 600, canMarkStudy: false }, { name: "example.org", kind: "site", bucket: "offtask", seconds: 60, canMarkStudy: true }], true);
  eq("watch-only: off-task list reason", g[0].why, "On your off-task list");
  eq("watch-only: other sites keep the plain reason", g[1].why, "Not on your study list");
  // The engine's reason is shown as given, the same in the site table and the time table.
  const c = ui.siteGroups([{ s: iso(-20), e: iso(-10), b: "essential", l: "calculatorapp.exe", display: "Calculator", w: "Essential: on your list" }], null, false);
  eq("record: the engine's reason as given", c[0].why, "Essential: on your list");
}
{
  // Over the limit in remind mode: amber everywhere on the web, with "nothing is blocked".
  const r0 = (x) => ui.recordHtml({ day: x.day, ms: { offtask: 40 * 60000 }, segments: [] }, [], x.day, "");
  const s = Object.assign(base(), { mode: "remind", offUsedMin: 40, offLeftMin: 0 });
  ui.setSnap(s);
  const h = ui.todayHtml(s);
  check("remind over: hero amber, never red", h.includes('class="stat warn">10 min') && h.includes('class="meter warn"') && !/stat bad|meter bad|strip bad/.test(h));
  check("remind over: nothing is blocked", text(h).includes("Nothing is blocked"));
  const r = ui.recordHtml({ day: s.day, ms: { offtask: 40 * 60000 }, segments: [] }, [], s.day, "");
  check("remind: off-task amber in the timeline and legend (calm)", h.startsWith('<div class="stack calm">') && r0(s).startsWith('<div class="stack calm">'));
  check("remind: a focus block blocks, so not calm", !ui.calmOf(Object.assign({}, s, { blocking: true, blockReason: "focus" })) && ui.calmOf({ watchOnly: true }) && !ui.calmOf({ mode: "block" }));
  check("remind over: Record amber with nothing is blocked", r.includes('class="over remind"') && text(r).includes("nothing is blocked"), r.slice(0, 900));
  const w = ui.weekHtml([{ day: s.day, saved: false, studyMin: 300, offUsedMin: 40, goalMin: 720, limitMin: 30, ms: {} }], s);
  check("remind over: Week today amber", /class="r num over remind"[^>]*>40 \/ 30 min/.test(w), w.match(/r num over[^<]*/));
  const sb = Object.assign(base(), { mode: "block", offUsedMin: 40, offLeftMin: 0 });
  ui.setSnap(sb);
  check("block mode: off-task stays red (not calm)", !ui.todayHtml(sb).startsWith('<div class="stack calm">'));
  check("block mode over: Record stays red", /class="over">40 min/.test(ui.recordHtml({ day: sb.day, ms: { offtask: 40 * 60000 }, segments: [] }, [], sb.day, "")));
}
{
  // Week on a practice day: "would have counted", never "0 / 30 min"; days with no record share one row.
  const s = Object.assign(base(), { watchOnly: true, studyMin: 0, offUsedMin: 0 });
  ui.setSnap(s);
  const days = ["2026-12-09", "2026-12-10", "2026-12-11", "2026-12-12", "2026-12-13", "2026-12-14"].map((day) => ({ day, saved: false, ms: {} })).concat([{ day: "2026-12-15", saved: false, ms: {}, goalMin: 720, limitMin: 30 }]);
  const w = ui.weekHtml(days, s);
  check("week practice: would have counted", text(w).includes("0 min would have counted") && !w.includes("0 / 30 min"), text(w).slice(-600));
  const lbl = w.slice(w.indexOf('class="days"'), w.indexOf('class="chart-foot'));
  check("week practice: the label under today's bar says would have counted", text(lbl).includes("Today 15 Dec 0 min would have counted") && !text(lbl).includes("off-task"), text(lbl));
  check("week: no-record days in one row", (text(w).match(/No record/g) || []).length === 1 && text(w).includes("Wed 9 Dec to Mon 14 Dec"), text(w).slice(-600));
}
{
  // Review heads: the helper inside the head, no inline gaps.
  const s = Object.assign(base(), { marksLeft: 3 });
  ui.setSnap(s);
  const r = ui.recordHtml({ day: s.day, ms: {}, segments: [] }, [], s.day, "");
  check("review head on Record", /<div class="review-head"><h2 class="sec-title" id="rcT">Is each one right\?<\/h2>[\s\S]*?<p class="meta">\u201cStudy\u201d stops/.test(r) && !r.includes('style="margin-bottom:8px"'));
  // A past day is read-only: a plain title, no question nothing can answer.
  const past = ui.recordHtml({ day: "2026-12-14", ms: {}, segments: [] }, null, "2026-12-14", "");
  check("past day: 'Each site and program', no question", past.includes('id="rcT">Each site and program</h2>') && !past.includes("Is each one right"));
  ui.setSnap(Object.assign(base(), { watchOnly: true }));
  ui.setReview([]);
  const t = ui.todayHtml(Object.assign(base(), { watchOnly: true }));
  check("review head on Today", /<div class="review-head"><h2 class="sec-title" id="rvT">Review your day<\/h2>\s*<p class="meta">/.test(t) && !t.includes('<div style="margin-top:8px">'));
  // Setup all set: one confirmation, not a page badge as well.
  ui.setSnap(Object.assign(base(), { extConnected: true }));
  ui.setInfo({ serviceRunning: true, incognitoOff: true, guestOff: true, addPersonOff: true });
  check("setup all set: checks say 6 of 6", ui.setupChecksHtml().includes("6 of 6 done"));
  // Help: the report box has an example.
  check("help: report placeholder", ui.helpHtml({ version: "1", port: 1 }, []).includes('placeholder="For example: 3:10 PM, Calculator counted as essential"'));
  // Rules: a newspaper's subline doesn't repeat its chips.
  const d = JSON.parse(JSON.stringify(base().settings));
  d.studyFolders = [];
  d.rules = [{ id: "thehindu", kind: "site", pattern: "*.thehindu.com/*", cat: "study", subject: "Newspaper", capMin: 60, enabled: true, note: "Newspaper, 60 min a day" },
    { id: "", kind: "site", pattern: "*.ncert.nic.in/*", cat: "study", subject: "", capMin: 0, enabled: true, note: "NCERT books" }];
  const rl = ui.ruleListHtml(d);
  check("rules: newspaper subline is its address", !rl.includes("Newspaper, 60 min a day") && rl.includes('<span class="mono">*.thehindu.com/*</span>'), rl);
  check("rules: other notes stay", rl.includes('<span class="meta">NCERT books</span>'));
  // Offline dialog chips and the away picker carry the check.
  const aw = Object.assign(base(), { prompt: { id: 9, ms: 600000 } });
  ui.setSnap(aw);
  ui.setAwayPick(9, "Quant");
  check("away picker: chips carry the check", /name="awaySub"[^>]*><span><svg[^>]*>.*?<\/svg>/.test(ui.todayHtml(aw)));
  ui.setAwayPick(0);
}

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
