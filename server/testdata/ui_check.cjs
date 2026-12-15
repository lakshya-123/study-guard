// Headless-free checks of server/ui/app.js: loads it with a tiny stand-in for the DOM and runs the pure
// screen builders on real snapshots written by the Go test. Usage: node ui_check.cjs app.js [snap.json ...]
"use strict";
const fs = require("fs");
const vm = require("vm");

class El {
  constructor() { this.style = {}; this.dataset = {}; this.classList = { toggle() {} }; this.innerHTML = ""; this.textContent = ""; this.hidden = false; this.open = false; }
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
  if (!cond) { failed++; console.error("FAIL " + name + (detail ? ": " + String(detail).slice(0, 400) : "")); }
}
function clean(name, html) {
  check(name + " has no undefined/NaN/null", !/undefined|NaN|\bnull\b|\[object Object\]/.test(html), (html.match(/.{0,80}(undefined|NaN|\bnull\b|\[object Object\]).{0,40}/) || [])[0]);
}

// Formatting.
check("fmtGoal 12h", ui.fmtGoal(720) === "12h", ui.fmtGoal(720));
check("fmtGoal 7h 30m", ui.fmtGoal(450) === "7h 30m", ui.fmtGoal(450));
check("fmtHour 4 AM", ui.fmtHour(4) === "4 AM" && ui.fmtHour(0) === "12 AM" && ui.fmtHour(12) === "12 PM");
check("pdf is not a site", !ui.isSiteName("ncert maths.pdf") && !ui.isSiteName("notes.pdf") && !ui.isSiteName("vlc.exe"));
check("host is a site", ui.isSiteName("thehindu.com") && ui.isSiteName("m.youtube.com"));
check("hostOnly", ui.hostOnly("https://www.Patrika.com/news?x=1") === "patrika.com" && ui.hostOnly("not a site") === "");
check("meter grey", ui.offMeterClass(5 * 60000, 30 * 60000) === "");
check("meter amber", ui.offMeterClass(21 * 60000, 30 * 60000) === "warn");
check("meter red", ui.offMeterClass(30 * 60000, 30 * 60000) === "over");

// Connection states (D4).
ui.setConn("starting", 0);
check("starting text", ui.placeholderHtml().includes("Starting…"));
ui.setConn("paused", 0);
check("paused text", ui.placeholderHtml().includes("Paused"));

// A half-empty snapshot must never throw.
for (const partial of [{}, { ms: {}, settings: {} }, { pace: null, timeline: null, current: null }]) {
  try {
    ui.setSnap(partial);
    ui.todayHtml(partial);
    ui.todayKey(partial);
  } catch (e) {
    check("partial snapshot " + JSON.stringify(partial), false, e.stack);
  }
}

// Real snapshots from the engine.
for (const f of process.argv.slice(3)) {
  const s = JSON.parse(fs.readFileSync(f, "utf8"));
  ui.setSnap(s);
  ui.setReview([{ name: "example.org", kind: "site", bucket: "offtask", seconds: 600 }, { name: "notepad.exe", kind: "app", bucket: "essential", seconds: 30 }]);
  let html = "";
  try { html = ui.todayHtml(s); } catch (e) { check(f + " today", false, e.stack); continue; }
  clean(f + " today", html);
  if (s.pace && s.pace.text) check(f + " pace text shown", html.includes(s.pace.text.replace(/&/g, "&amp;")), s.pace.text);
  check(f + " review only on watch-only day", html.includes("Review your day") === !!s.watchOnly);
  if (s.watchOnly) {
    check(f + " site has buttons", html.includes('data-host="example.org"'));
    check(f + " app has no buttons", !html.includes('data-host="notepad.exe"'));
  }
  if (s.pending) check(f + " pending banner", html.includes("start tomorrow"));
  // Fault and self-reported time, each with its own label.
  const s2 = Object.assign({}, s, { faultMs: 3 * 60000 + 5000, selfMs: 40 * 60000 });
  ui.setSnap(s2);
  const h2 = ui.todayHtml(s2);
  clean(f + " today+fault", h2);
  check(f + " fault line", h2.includes("Study Guard&#39;s own fault: 3 min (not counted)"), h2.match(/own fault[^<]*/));
  check(f + " self line", h2.includes("Offline, as you reported it: 40 min"));
  check(f + " key changes with prompt", ui.todayKey(s2) !== ui.todayKey(Object.assign({}, s2, { prompt: { id: 7, ms: 600000 } })));
  ui.setSnap(s);
  for (const inf of [{}, { serviceRunning: true, incognitoOff: true, guestOff: true, addPersonOff: true }, { serviceRunning: false, incognitoOff: false, guestOff: false, addPersonOff: false }]) {
    ui.setInfo(inf);
    const c = ui.setupChecksHtml();
    clean(f + " setup " + JSON.stringify(inf), c);
    if (inf.serviceRunning === false) check(f + " setup shows Not yet", c.includes("Not yet"));
    if (inf.serviceRunning === undefined) check(f + " setup shows Can't tell", c.includes("Can&#39;t tell") || c.includes("Can't tell"));
  }
}
if (failed) process.exit(1);
console.log("ui_check ok");
