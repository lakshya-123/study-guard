"use strict";
// Reports whether a video is playing on this page (picture-in-picture included) and shows the strip when asked.
// The strip has "This is study" and "Not study": they only act when the person clicks them.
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
  setInterval(() => send(true), 2000);

  let strip = null;
  let noteUntil = 0;
  let noteTimer = null;
  const BTN = "all:initial;pointer-events:auto;cursor:pointer;font:600 12px/1.2 'Segoe UI',system-ui,sans-serif;color:#fff;" +
    "background:rgba(0,0,0,.18);border:1px solid rgba(255,255,255,.75);border-radius:5px;padding:3px 9px;margin-left:8px";
  function button(label, study) {
    const b = document.createElement("button");
    b.type = "button";
    b.textContent = label;
    b.style.cssText = BTN;
    b.addEventListener("click", (e) => markClick(e, study));
    return b;
  }
  function build() {
    const host = document.createElement("div");
    host.style.cssText = "all:initial;position:fixed;left:0;right:0;top:0;z-index:2147483647;pointer-events:none";
    const root = host.attachShadow({ mode: "closed" });
    const bar = document.createElement("div");
    bar.style.cssText = "font:600 13px/1.2 'Segoe UI',system-ui,sans-serif;background:#c81e14;color:#fff;padding:4px 12px;text-align:center;" +
      "letter-spacing:.02em;box-shadow:0 1px 4px rgba(0,0,0,.3);pointer-events:none";
    const text = document.createElement("span");
    const study = button("This is study", true);
    const not = button("Not study", false);
    const note = document.createElement("span");
    note.style.cssText = "margin-left:10px;font-weight:400";
    bar.append(text, study, not, note);
    root.appendChild(bar);
    host._parts = { bar, text, study, not, note };
    return host;
  }
  function remove() { if (strip) { strip.remove(); strip = null; } }
  function showNote(msg) {
    if (!strip) return;
    const p = strip._parts;
    p.note.textContent = String(msg || "").slice(0, 300);
    noteUntil = Date.now() + 8000;
    clearTimeout(noteTimer);
    noteTimer = setTimeout(() => {
      noteUntil = 0;
      if (!strip) return;
      p.note.textContent = "";
      p.study.disabled = p.not.disabled = false;
      if (!p.text.textContent) remove();
    }, 8000);
  }
  // markClick: only a real click by the person marks a site; a page's own script can't press these buttons.
  function markClick(e, study) {
    if (!e || !e.isTrusted || !strip) return;
    const p = strip._parts;
    p.study.disabled = p.not.disabled = true;
    p.note.textContent = "Saving…";
    try {
      chrome.runtime.sendMessage({ type: "mark", study }, (res) => {
        const err = chrome.runtime.lastError;
        showNote(!err && res && res.text ? res.text : NOT_ANSWERING);
      });
    } catch (err) {
      showNote(NOT_ANSWERING);
    }
  }
  function showStrip(text) {
    if (!text) {
      // keep the answer to a click on screen for a few seconds, even when the strip is no longer needed
      if (strip && Date.now() < noteUntil) {
        const p = strip._parts;
        p.text.textContent = "";
        p.study.style.display = p.not.style.display = "none";
        return;
      }
      remove();
      return;
    }
    if (!strip) strip = build();
    const p = strip._parts;
    p.text.textContent = "STUDY GUARD · " + text;
    p.study.style.display = p.not.style.display = "";
    if (!strip.isConnected) (document.documentElement || document).appendChild(strip);
  }
  chrome.runtime.onMessage.addListener((msg) => { if (msg && msg.type === "strip") showStrip(String(msg.text || "").slice(0, 200)); });
})();
