"use strict";
// Reports whether a video is playing on this page (picture-in-picture included) and shows the off-task pill
// when asked. The pill floats at the top right in a closed shadow root, so the page can't restyle it and it
// never moves the page. It has "Study" and "Not study": they only act when the person clicks them.
(() => {
  if (window.top !== window) return;
  const NOT_ANSWERING = "Study Guard isn't answering on this laptop right now. Nothing was changed.";
  let last = "";
  // pipPlaying: a playing video in a picture-in-picture window. It floats on screen whatever the tab, size or sound.
  function pipPlaying() {
    try {
      const el = document.pictureInPictureElement;
      if (el && String(el.tagName).toUpperCase() === "VIDEO" && !el.paused && !el.ended) return true;
      const dp = window.documentPictureInPicture;
      const w = dp && dp.window;
      if (w && w.document) {
        for (const v of w.document.querySelectorAll("video")) if (!v.paused && !v.ended) return true;
      }
    } catch (e) {
      // the picture-in-picture window closed while we looked
    }
    return false;
  }
  function state() {
    let playing = false;
    for (const v of document.querySelectorAll("video")) {
      if (!v.paused && !v.ended && v.readyState > 2) {
        const r = v.getBoundingClientRect();
        if (r.width * r.height > 20000 || !v.muted) { playing = true; break; }
      }
    }
    const pip = pipPlaying();
    return { playing: playing || pip, visible: document.visibilityState === "visible", pip };
  }
  function send(force) {
    const s = state();
    const k = s.playing + "|" + s.visible + "|" + s.pip;
    if (!force && k === last) return;
    last = k;
    try { chrome.runtime.sendMessage({ type: "media", playing: s.playing, visible: s.visible, pip: s.pip }); } catch (e) { /* extension reloaded */ }
  }
  ["play", "pause", "ended", "playing", "enterpictureinpicture", "leavepictureinpicture"].forEach((ev) => document.addEventListener(ev, () => send(false), true));
  document.addEventListener("visibilitychange", () => send(false));
  try {
    if (window.documentPictureInPicture) {
      window.documentPictureInPicture.addEventListener("enter", (e) => {
        send(false);
        const w = e && e.window;
        if (w && w.addEventListener) w.addEventListener("pagehide", () => setTimeout(() => send(false), 0));
      });
    }
  } catch (e) { /* not supported */ }
  setInterval(() => { send(true); stale(); }, 2000);


  // ---------- the pill ----------
  // Never on Study Guard's own page (the app at 127.0.0.1:47615-47617).
  let ours = false;
  try {
    const l = window.location;
    ours = !!l && /^(127\.0\.0\.1|localhost|\[::1\])$/i.test(l.hostname) && /^4761[5-7]$/.test(l.port);
  } catch (e) { /* no address */ }

  const DARK = { surface: "#171B1F", border: "#272D33", text: "#E8EAED", study: "#2FB36E", accent: "#7C9BFF", warn: "#F5A524", off: "#D93025" };
  const CSS = `
:host{all:initial}
.pill{position:fixed;top:12px;right:12px;display:flex;align-items:center;gap:4px;box-sizing:border-box;min-height:32px;max-width:min(420px,calc(100vw - 24px));
  padding:0 4px;border-radius:16px;background:${DARK.surface};color:${DARK.text};border:1px solid ${DARK.border};
  box-shadow:0 4px 12px rgba(0,0,0,.18);font:600 13px/18px "Segoe UI Variable Text","Segoe UI",system-ui,sans-serif;
  font-variant-numeric:tabular-nums;letter-spacing:0;text-align:left;white-space:nowrap;pointer-events:auto;cursor:default;
  transition:opacity .15s ease,transform .15s ease;-webkit-font-smoothing:antialiased}
.pill.low{top:auto;bottom:12px}
.pill.amber{background:${DARK.warn};color:#111418;border-color:${DARK.warn}}
.pill.red{background:${DARK.off};color:#fff;border-color:${DARK.off}}
.pill.wrap{white-space:normal;align-items:flex-start;padding:4px}
button{all:initial;box-sizing:border-box;display:inline-flex;align-items:center;gap:6px;height:24px;padding:0 8px;border-radius:12px;
  font:inherit;color:inherit;cursor:pointer;white-space:nowrap}
button:hover{background:rgba(255,255,255,.10)}
.amber button:hover{background:rgba(0,0,0,.08)}
button:focus-visible{outline:2px solid ${DARK.accent};outline-offset:1px}
.amber button:focus-visible,.red button:focus-visible{outline-color:currentColor}
button:disabled{opacity:.55;cursor:default}
.chip{padding:0 8px 0 8px;font-weight:600}
.sh{width:14px;height:14px;flex:none;color:${DARK.study}}
.amber .sh,.red .sh{color:currentColor}
.acts{display:inline-flex;align-items:center;gap:2px;padding-left:4px;margin-left:2px;border-left:1px solid rgba(255,255,255,.14)}
.amber .acts{border-left-color:rgba(0,0,0,.16)}
.red .acts{border-left-color:rgba(255,255,255,.3)}
.acts button{font-weight:400}
.note{font-weight:400;padding:3px 8px 3px 4px;max-width:300px;white-space:normal}
[hidden]{display:none !important}
@media (prefers-reduced-motion:reduce){.pill{transition:none}}
@media print{.pill{display:none}}
`;
  const NS = "http://www.w3.org/2000/svg";
  let ui = null; // {host, pill, chip, text, acts, study, not, note}
  let view = null; // the last pill sent by the background: {kind, level, text, short, label, canStudy, passLeftSec}
  let lastMsgAt = 0, shownLevel = "", expanded = false, dodged = false, hovering = false;
  let collapseTimer = null, passTimer = null, passEndsAt = 0, noteUntil = 0, noteTimer = null;

  function el(tag, cls) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    return e;
  }
  function shield() {
    try {
      const svg = document.createElementNS(NS, "svg");
      svg.setAttribute("viewBox", "0 0 16 16");
      svg.setAttribute("class", "sh");
      svg.setAttribute("aria-hidden", "true");
      const path = document.createElementNS(NS, "path");
      path.setAttribute("fill", "currentColor");
      path.setAttribute("d", "M8 1 2.5 3.2v4.2c0 3.4 2.3 6.4 5.5 7.1 3.2-.7 5.5-3.7 5.5-7.1V3.2L8 1Zm-1 9.6L4.4 8l1-1L7 8.6l3.6-3.6 1 1L7 10.6Z");
      svg.appendChild(path);
      return svg;
    } catch (e) {
      return el("span", "sh");
    }
  }
  // style: page CSS can't reach into the shadow root; a constructed sheet also passes a strict page CSP.
  function style(root) {
    try {
      if (typeof CSSStyleSheet === "function" && "adoptedStyleSheets" in root) {
        const sheet = new CSSStyleSheet();
        sheet.replaceSync(CSS);
        root.adoptedStyleSheets = [sheet];
        return;
      }
    } catch (e) { /* fall back to a style element */ }
    const st = el("style");
    st.textContent = CSS;
    root.appendChild(st);
  }
  function hostStyle(h) {
    // The host takes no room and no clicks: only the pill inside takes clicks.
    const set = (k, v) => { try { h.style.setProperty(k, v, "important"); } catch (e) { h.style[k] = v; } };
    for (const [k, v] of [["all", "initial"], ["position", "fixed"], ["top", "0"], ["right", "0"], ["width", "0"], ["height", "0"],
      ["z-index", "2147483647"], ["pointer-events", "none"], ["display", "block"], ["overflow", "visible"]]) set(k, v);
  }
  function build() {
    const host = el("study-guard-pill");
    hostStyle(host);
    const root = host.attachShadow({ mode: "closed" });
    style(root);
    const pill = el("div", "pill");
    const chip = el("button", "chip");
    chip.type = "button";
    const text = el("span", "t");
    chip.append(shield(), text);
    const acts = el("span", "acts");
    const study = el("button");
    study.type = "button";
    study.textContent = "Study";
    study.title = "This site is part of my study";
    const not = el("button");
    not.type = "button";
    not.textContent = "Not study";
    not.title = "This site isn't study";
    acts.append(study, not);
    const note = el("span", "note");
    note.setAttribute("role", "status");
    note.hidden = true;
    pill.append(chip, acts, note);
    root.appendChild(pill);
    study.addEventListener("click", (e) => markClick(e, true));
    not.addEventListener("click", (e) => markClick(e, false));
    chip.addEventListener("click", (e) => { if (e && e.isTrusted === false) return; setExpanded(!expanded, true); });
    pill.addEventListener("pointerenter", () => {
      // The first time the pointer reaches it, the pill gets out of the way of whatever is under it (a
      // site's sign-in button, say) by moving to the bottom corner. Followed there, it stays and opens.
      if (!dodged) { dodged = true; render(); return; }
      hovering = true;
      clearTimeout(collapseTimer);
      if (!expanded) setExpanded(true, true);
    });
    pill.addEventListener("pointerleave", () => { hovering = false; if (expanded) collapseLater(3000); });
    pill.addEventListener("focusin", () => clearTimeout(collapseTimer));
    return { host, pill, chip, text, acts, study, not, note };
  }
  function attach() {
    if (!ui) ui = build();
    if (!ui.host.isConnected) {
      const r = document.documentElement;
      if (!r) return false; // never append to the document itself: that would replace the page's root
      r.appendChild(ui.host);
    }
    return true;
  }
  function remove() {
    clearTimeout(collapseTimer);
    clearInterval(passTimer);
    passTimer = null;
    if (ui) ui.host.remove();
    ui = null;
    view = null;
    expanded = false;
    dodged = false;
  }
  function collapseLater(ms) {
    clearTimeout(collapseTimer);
    collapseTimer = setTimeout(() => { if (!hovering && Date.now() >= noteUntil) setExpanded(false); }, ms);
  }
  function setExpanded(on, byPerson) {
    expanded = !!on;
    if (expanded && !byPerson) collapseLater(5000);
    else if (expanded) collapseLater(hovering ? 6000 : 4000);
    render();
  }
  const clock = (sec) => Math.floor(sec / 60) + ":" + String(sec % 60).padStart(2, "0");
  function render() {
    if (!ui || !view) return;
    const v = view;
    let text = v.text, short = v.short, label = v.label;
    if (v.kind === "pass") {
      const sec = Math.max(0, Math.round((passEndsAt - Date.now()) / 1000));
      text = "Pass · " + clock(sec) + " left";
      short = clock(sec);
      label = "Pass: " + clock(sec) + " left. Then off-task sites block again.";
    }
    const noting = Date.now() < noteUntil;
    const open = expanded || noting;
    ui.pill.className = "pill " + (v.level === "amber" || v.level === "red" ? v.level : "neutral") + (dodged ? " low" : "") + (noting ? " wrap" : "");
    ui.text.textContent = open ? text : short;
    ui.chip.setAttribute("aria-expanded", open ? "true" : "false");
    ui.chip.setAttribute("aria-label", "Study Guard: " + label + (open ? " Hide details" : " Show details"));
    ui.chip.title = "Study Guard: " + label;
    ui.study.hidden = !v.canStudy;
    ui.not.hidden = !v.canStudy;
    ui.acts.hidden = !open || noting || !v.canStudy;
    ui.note.hidden = !noting;
  }
  // showPill: the background's answer for this tab, once a second. pill is null when the page isn't off-task.
  function showPill(p, text) {
    if (ours) return;
    lastMsgAt = Date.now();
    if (!p && text) p = { kind: "text", level: "neutral", text, short: "SG", label: text, canStudy: true };
    if (!p) {
      if (ui && Date.now() < noteUntil) { view.canStudy = false; render(); return; } // let the answer to a click be read
      remove();
      return;
    }
    const first = !view;
    view = {
      kind: String(p.kind || ""), level: String(p.level || "neutral"), text: String(p.text || "").slice(0, 80), short: String(p.short || "").slice(0, 12),
      label: String(p.label || p.text || "").slice(0, 200), canStudy: p.canStudy !== false, passLeftSec: Math.max(0, +p.passLeftSec || 0),
    };
    if (!attach()) return;
    if (view.kind === "pass") {
      passEndsAt = Date.now() + view.passLeftSec * 1000;
      if (!passTimer) passTimer = setInterval(render, 1000);
    } else if (passTimer) {
      clearInterval(passTimer);
      passTimer = null;
    }
    // Open it when it first shows and whenever its colour changes (more time used, a pass starts or ends).
    const level = view.kind + "/" + view.level;
    if (first || level !== shownLevel) {
      shownLevel = level;
      setExpanded(true);
      return;
    }
    render();
  }
  // stale: the background answers once a second; with no word for a while (Study Guard stopped, Chrome
  // restarted the extension), take the pill away rather than show old numbers.
  function stale() {
    if (ui && Date.now() - lastMsgAt > 6500 && Date.now() >= noteUntil) remove();
  }
  function showNote(msg) {
    if (!ui) return;
    ui.note.textContent = String(msg || "").slice(0, 300);
    noteUntil = Date.now() + 8000;
    clearTimeout(noteTimer);
    render();
    noteTimer = setTimeout(() => {
      noteUntil = 0;
      if (!ui) return;
      ui.note.textContent = "";
      ui.study.disabled = ui.not.disabled = false;
      if (!view || Date.now() - lastMsgAt > 6500) { remove(); return; }
      collapseLater(3000);
      render();
    }, 8000);
  }
  // markClick: only a real click by the person marks a site; a page's own script can't press these buttons.
  function markClick(e, study) {
    if (!e || !e.isTrusted || !ui) return;
    ui.study.disabled = ui.not.disabled = true;
    showNote("Saving…");
    try {
      chrome.runtime.sendMessage({ type: "mark", study }, (res) => {
        const err = chrome.runtime.lastError;
        showNote(!err && res && res.text ? res.text : NOT_ANSWERING);
      });
    } catch (err) {
      showNote(NOT_ANSWERING);
    }
  }
  if (!ours) {
    chrome.runtime.onMessage.addListener((msg) => {
      if (msg && msg.type === "strip") showPill(msg.pill && typeof msg.pill === "object" ? msg.pill : null, String(msg.text || "").slice(0, 200));
    });
    // Ask for this tab's pill now rather than wait for the next report (a page that loads late, or one
    // that replaced its document).
    try {
      chrome.runtime.sendMessage({ type: "hello" }, (res) => {
        if (chrome.runtime.lastError) return;
        if (res && res.type === "strip") showPill(res.pill && typeof res.pill === "object" ? res.pill : null, String(res.text || "").slice(0, 200));
      });
    } catch (e) { /* extension reloaded */ }
  }
})();
