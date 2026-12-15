"use strict";
// Reports whether a video is playing on this page and shows the off-task strip when asked.
(() => {
  if (window.top !== window) return;
  let last = "";
  function state() {
    let playing = false;
    for (const v of document.querySelectorAll("video")) {
      if (!v.paused && !v.ended && v.readyState > 2) {
        const r = v.getBoundingClientRect();
        if (r.width * r.height > 20000 || !v.muted) { playing = true; break; }
      }
    }
    return { playing, visible: document.visibilityState === "visible" };
  }
  function send(force) {
    const s = state();
    const k = s.playing + "|" + s.visible;
    if (!force && k === last) return;
    last = k;
    try { chrome.runtime.sendMessage({ type: "media", playing: s.playing, visible: s.visible }); } catch (e) { /* extension reloaded */ }
  }
  ["play", "pause", "ended", "playing"].forEach((ev) => document.addEventListener(ev, () => send(false), true));
  document.addEventListener("visibilitychange", () => send(false));
  setInterval(() => send(true), 2000);

  let strip = null;
  function showStrip(text) {
    if (!text) { if (strip) { strip.remove(); strip = null; } return; }
    if (!strip) {
      const host = document.createElement("div");
      host.style.cssText = "all:initial;position:fixed;left:0;right:0;top:0;z-index:2147483647;pointer-events:none";
      const root = host.attachShadow({ mode: "closed" });
      const bar = document.createElement("div");
      bar.style.cssText = "font:600 13px/1.2 'Segoe UI',system-ui,sans-serif;background:#e8251a;color:#fff;padding:5px 12px;text-align:center;letter-spacing:.02em;box-shadow:0 1px 4px rgba(0,0,0,.3)";
      root.appendChild(bar);
      strip = host;
      strip._bar = bar;
      (document.documentElement || document).appendChild(host);
    }
    strip._bar.textContent = "STUDY GUARD · " + text;
    if (!strip.isConnected) (document.documentElement || document).appendChild(strip);
  }
  chrome.runtime.onMessage.addListener((msg) => { if (msg && msg.type === "strip") showStrip(String(msg.text || "").slice(0, 200)); });
})();
