"use strict";
// Reports whether a video is playing on this page (picture-in-picture included) and shows the off-task pill
// when asked. The pill floats at the bottom right (16px in, above page controls and fixed page buttons such as
// "Back to top", draggable and remembered per site) in a closed shadow root, so the page can't restyle it and it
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
  let ours = false, host = "";
  try {
    const l = window.location;
    ours = !!l && /^(127\.0\.0\.1|localhost|\[::1\])$/i.test(l.hostname) && /^4761[5-7]$/.test(l.port);
    host = String((l && l.hostname) || "").toLowerCase();
  } catch (e) { /* no address */ }

  const DARK = { surface: "#171B1F", border: "#272D33", text: "#E8EAED", study: "#2FB36E", accent: "#7C9BFF", warn: "#F5A524", off: "#D93025" };
  // INSET: the gap to the window's edges. The pill starts at the bottom right, where few sites put controls.
  const INSET = 16;
  const CSS = `
:host{all:initial}
.pill{position:fixed;right:${INSET}px;bottom:${INSET}px;display:flex;align-items:center;gap:4px;box-sizing:border-box;min-height:32px;max-width:min(420px,calc(100vw - 32px));
  padding:0 4px;border-radius:16px;background:${DARK.surface};color:${DARK.text};border:1px solid ${DARK.border};
  box-shadow:0 4px 12px rgba(0,0,0,.18);font:600 13px/18px "Segoe UI Variable Text","Segoe UI",system-ui,sans-serif;
  font-variant-numeric:tabular-nums;letter-spacing:0;text-align:left;white-space:nowrap;pointer-events:auto;cursor:grab;touch-action:none;user-select:none;
  transition:opacity .15s ease;-webkit-font-smoothing:antialiased}
.pill.dragging{cursor:grabbing;transition:none;box-shadow:0 8px 24px rgba(0,0,0,.28)}
.pill.amber{background:${DARK.warn};color:#111418;border-color:${DARK.warn}}
.pill.red{background:${DARK.off};color:#fff;border-color:${DARK.off}}
.pill.wrap{white-space:normal;align-items:flex-start;padding:4px}
button{all:initial;box-sizing:border-box;display:inline-flex;align-items:center;gap:6px;height:24px;padding:0 8px;border-radius:12px;
  font:inherit;color:inherit;cursor:pointer;white-space:nowrap}
/* Hover tints: only on the action buttons (the chip opens on hover; a tint there drew a pill inside the
   pill), and only where there is a mouse, so no tint stays on after a tap. */
@media (hover:hover){
  .acts button:not(:disabled):hover{background:rgba(255,255,255,.10)}
  .amber .acts button:not(:disabled):hover{background:rgba(0,0,0,.08)}
}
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
  let lastMsgAt = 0, shownLevel = "", expanded = false, hovering = false;
  let collapseTimer = null, passTimer = null, passEndsAt = 0, noteUntil = 0, noteTimer = null;
  // Where the pill sits: its right and bottom gaps to the window's edges. saved: the person dragged it here on
  // this site (kept in chrome.storage.local per host). lift: how far it moved up to clear a page control.
  let pos = { r: INSET, b: INSET }, saved = false, lift = 0, drag = null, justDragged = false, resizeHooked = false;
  const KEY = "pill:" + host;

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

  // ---------- position: bottom right, draggable, remembered per site, clear of page controls ----------
  const viewport = () => ({
    w: Math.max(200, +window.innerWidth || (document.documentElement && document.documentElement.clientWidth) || 1280),
    h: Math.max(120, +window.innerHeight || (document.documentElement && document.documentElement.clientHeight) || 720),
  });
  function size() {
    try {
      const r = ui.pill.getBoundingClientRect();
      if (r && r.width > 0) return { w: r.width, h: r.height };
    } catch (e) { /* no layout (tests) */ }
    return { w: 120, h: 32 };
  }
  // clampPos keeps the whole pill on screen, at least 4px from every edge.
  function clampPos(p) {
    const v = viewport(), s = size();
    const r = Math.min(Math.max(4, Math.round(+p.r || 0)), Math.max(4, v.w - s.w - 4));
    const b = Math.min(Math.max(4, Math.round(+p.b || 0)), Math.max(4, v.h - s.h - 4));
    return { r, b };
  }
  function applyPos() {
    if (!ui) return;
    const p = clampPos({ r: pos.r, b: pos.b + (saved ? 0 : lift) });
    ui.pill.style.right = p.r + "px";
    ui.pill.style.bottom = p.b + "px";
  }
  // isControl: something on the page a person clicks or types in (a link, a button, a field, a player's
  // controls), or that the page marks as clickable.
  const CONTROL = /^(A|BUTTON|INPUT|SELECT|TEXTAREA|LABEL|SUMMARY|IFRAME|EMBED|OBJECT)$/;
  const ROLES = /^(button|link|tab|menuitem|checkbox|radio|switch|textbox|searchbox|combobox|slider|option)$/;
  function isControl(e) {
    for (let n = e, i = 0; n && n.nodeType === 1 && i < 6; n = n.parentElement, i++) {
      if (n === document.body || n === document.documentElement) return false;
      if (CONTROL.test(String(n.tagName).toUpperCase())) return true;
      const role = n.getAttribute && n.getAttribute("role");
      if (role && ROLES.test(role)) return true;
      if (n.isContentEditable || typeof n.onclick === "function") return true;
      try { if (getComputedStyle(n).cursor === "pointer") return true; } catch (err) { /* no styles */ }
    }
    return false;
  }
  // isFixed: a page element that stays put on screen (position fixed or sticky, itself or a near parent), such
  // as Wikipedia's "Back to top" button or a chat bubble, that isn't a whole-page layer (those are left
  // alone: the pill would never find a clear place).
  function isFixed(e) {
    const v = viewport();
    for (let n = e, i = 0; n && n.nodeType === 1 && i < 6; n = n.parentElement, i++) {
      if (n === document.body || n === document.documentElement) return false;
      let pos = "";
      try { pos = getComputedStyle(n).position; } catch (err) { return false; }
      if (pos === "fixed" || pos === "sticky") {
        let r = null;
        try { r = n.getBoundingClientRect(); } catch (err) { /* no layout */ }
        return !r || (r.width * r.height < (v.w * v.h) / 4 && r.height < v.h / 2);
      }
    }
    return false;
  }
  // covers: page controls or fixed page elements under the pill or within 8px of it (sampled on a grid over
  // its box and around it), the pill itself left out. Every element under a point counts, not only the
  // topmost, so a see-through layer over a button doesn't hide it.
  const MARGIN = 8;
  // blocks: isControl or isFixed, remembered for one avoid() (the page doesn't change while the pill looks).
  let memo = null;
  function blocks(e) {
    if (memo && memo.has(e)) return memo.get(e);
    const yes = isControl(e) || isFixed(e);
    if (memo) memo.set(e, yes);
    return yes;
  }
  function covers() {
    if (typeof document.elementsFromPoint !== "function") return false;
    let r;
    try { r = ui.pill.getBoundingClientRect(); } catch (e) { return false; }
    if (!r || !(r.width > 0)) return false;
    const xs = [r.left - MARGIN, r.left + 4, r.left + r.width / 3, r.left + (2 * r.width) / 3, r.right - 4, r.right + MARGIN];
    const ys = [r.top - MARGIN, r.top + r.height / 2, r.bottom + MARGIN];
    for (const x of xs) for (const y of ys) {
      let list = [];
      try { list = document.elementsFromPoint(x, y) || []; } catch (e) { /* off screen */ }
      let seen = 0;
      for (const e of list) {
        if (e === ui.host || (ui.host.contains && ui.host.contains(e))) continue;
        if (e === document.body || e === document.documentElement || ++seen > 8) break;
        if (blocks(e)) return true;
      }
    }
    return false;
  }
  // avoid: where the person hasn't placed it, lift the pill (8px at a time, up to a third of the window)
  // until no page control or fixed page element is under it or next to it. Checked on show, again as the
  // page settles (next frame, 0.3 s, 1 s, 2.5 s, the page's load event), on resize and every 2 s, as pages
  // draw late.
  function avoid() {
    if (!ui || saved || drag) return;
    const max = Math.floor(viewport().h / 3);
    const was = lift;
    memo = typeof Map === "function" ? new Map() : null;
    try {
      for (lift = 0; ; lift += 8) {
        applyPos();
        if (!covers()) break;
        if (lift + 8 > max) { lift = was; break; } // nowhere clear: stay where it was
      }
    } finally {
      memo = null;
    }
    applyPos();
  }
  // settle: avoid() again once the page's layout has settled (fonts, late scripts, the load event).
  let loadHooked = false;
  function settle() {
    try { if (typeof requestAnimationFrame === "function") requestAnimationFrame(() => avoid()); } catch (e) { /* no frames */ }
    for (const ms of [300, 1000, 2500]) setTimeout(avoid, ms);
    if (!loadHooked) {
      loadHooked = true;
      try {
        if (document.readyState !== "complete") window.addEventListener("load", () => { avoid(); setTimeout(avoid, 300); }, { once: true });
        if (document.fonts && document.fonts.ready) document.fonts.ready.then(() => avoid(), () => {});
      } catch (e) { /* no window events */ }
    }
  }
  function loadPos() {
    try {
      const st = chrome.storage && chrome.storage.local;
      if (!st || !host) return;
      st.get(KEY, (o) => {
        const p = o && o[KEY];
        if (p && typeof p === "object" && isFinite(p.r) && isFinite(p.b)) {
          pos = { r: +p.r, b: +p.b };
          saved = true;
          lift = 0;
          applyPos();
        }
      });
    } catch (e) { /* storage not available */ }
  }
  function savePos() {
    try {
      const st = chrome.storage && chrome.storage.local;
      if (st && host) st.set({ [KEY]: { r: pos.r, b: pos.b } });
    } catch (e) { /* storage not available */ }
  }
  function forgetPos() {
    try {
      const st = chrome.storage && chrome.storage.local;
      if (st && host) st.remove(KEY);
    } catch (e) { /* storage not available */ }
    saved = false;
    pos = { r: INSET, b: INSET };
    avoid();
  }
  // Dragging: press anywhere on the pill and move more than 4px. Its buttons still click; a drag that
  // started on the chip doesn't also open or close it.
  function onDown(e) {
    if (!e || e.isTrusted === false || (e.button !== undefined && e.button !== 0)) return;
    const p = clampPos({ r: pos.r, b: pos.b + (saved ? 0 : lift) });
    drag = { x: +e.clientX || 0, y: +e.clientY || 0, r: p.r, b: p.b, moved: false, id: e.pointerId };
  }
  function onMove(e) {
    if (!drag || !e) return;
    const dx = (+e.clientX || 0) - drag.x, dy = (+e.clientY || 0) - drag.y;
    if (!drag.moved && Math.abs(dx) + Math.abs(dy) < 5) return;
    if (!drag.moved) {
      drag.moved = true;
      try { if (ui.pill.setPointerCapture && drag.id !== undefined) ui.pill.setPointerCapture(drag.id); } catch (err) { /* fine */ }
      ui.pill.className += " dragging";
    }
    pos = clampPos({ r: drag.r - dx, b: drag.b - dy });
    saved = true;
    lift = 0;
    applyPos();
    if (e.preventDefault) e.preventDefault();
  }
  function onUp() {
    if (!drag) return;
    const moved = drag.moved;
    drag = null;
    if (moved) {
      justDragged = true;
      setTimeout(() => { justDragged = false; }, 0);
      savePos();
      render();
    }
  }
  // Keyboard: Alt+arrows move the pill 16px; Alt+Home puts it back in its corner.
  function onKey(e) {
    if (!e || !e.altKey || e.isTrusted === false) return;
    const step = { ArrowLeft: [16, 0], ArrowRight: [-16, 0], ArrowUp: [0, 16], ArrowDown: [0, -16] }[e.key];
    if (e.key === "Home") { forgetPos(); if (e.preventDefault) e.preventDefault(); return; }
    if (!step) return;
    const p = clampPos({ r: pos.r, b: pos.b + (saved ? 0 : lift) });
    pos = clampPos({ r: p.r + step[0], b: p.b + step[1] });
    saved = true;
    lift = 0;
    applyPos();
    savePos();
    if (e.preventDefault) e.preventDefault();
  }

  function build() {
    const h = el("study-guard-pill");
    hostStyle(h);
    const root = h.attachShadow({ mode: "closed" });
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
    chip.addEventListener("click", (e) => {
      if ((e && e.isTrusted === false) || justDragged) return;
      setExpanded(!expanded, true);
    });
    pill.addEventListener("pointerdown", onDown);
    pill.addEventListener("pointermove", onMove);
    pill.addEventListener("pointerup", onUp);
    pill.addEventListener("pointercancel", onUp);
    pill.addEventListener("keydown", onKey);
    pill.addEventListener("dblclick", (e) => { if (e && e.isTrusted !== false && saved) forgetPos(); });
    pill.addEventListener("pointerenter", () => {
      hovering = true;
      clearTimeout(collapseTimer);
      if (!expanded) setExpanded(true, true);
    });
    pill.addEventListener("pointerleave", () => { hovering = false; if (expanded && !drag) collapseLater(3000); });
    pill.addEventListener("focusin", () => clearTimeout(collapseTimer));
    return { host: h, pill, chip, text, acts, study, not, note };
  }
  function attach() {
    if (!ui) {
      ui = build();
      loadPos();
      if (!resizeHooked) {
        resizeHooked = true;
        try { window.addEventListener("resize", () => { applyPos(); avoid(); }); } catch (e) { /* no window events */ }
      }
    }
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
    drag = null;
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
  // countdown: "4:05", "12:30", "1:02:03" (the app's format for timers).
  const countdown = (sec) => {
    const s = Math.max(0, Math.floor(sec));
    const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(s % 60).padStart(2, "0");
    return h ? h + ":" + String(m).padStart(2, "0") + ":" + x : m + ":" + x;
  };
  function render() {
    if (!ui || !view) return;
    const v = view;
    let text = v.text, short = v.short, label = v.label;
    if (v.kind === "pass") {
      const sec = Math.max(0, Math.round((passEndsAt - Date.now()) / 1000));
      text = "Pass · " + countdown(sec) + " left";
      short = countdown(sec);
      label = "Pass: " + countdown(sec) + " left. Then off-task sites block again.";
    }
    const noting = Date.now() < noteUntil;
    const open = expanded || noting;
    ui.pill.className = "pill " + (v.level === "amber" || v.level === "red" ? v.level : "neutral") + (noting ? " wrap" : "") + (drag && drag.moved ? " dragging" : "");
    ui.text.textContent = open ? text : short;
    ui.chip.setAttribute("aria-expanded", open ? "true" : "false");
    ui.chip.setAttribute("aria-label", "Study Guard: " + label + (open ? " Hide details" : " Show details"));
    ui.chip.title = "Study Guard: " + label + " Drag to move it.";
    ui.study.hidden = !v.canStudy;
    ui.not.hidden = !v.canStudy;
    ui.acts.hidden = !open || noting || !v.canStudy;
    ui.note.hidden = !noting;
    applyPos();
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
      avoid();
      settle();
      return;
    }
    render();
  }
  // stale: the background answers once a second; with no word for a while (Study Guard stopped, Chrome
  // restarted the extension), take the pill away rather than show old numbers. Also looks again for page
  // controls under the pill (pages draw late).
  function stale() {
    if (ui && Date.now() - lastMsgAt > 6500 && Date.now() >= noteUntil) { remove(); return; }
    avoid();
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
    if (!e || !e.isTrusted || !ui || justDragged) return;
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
