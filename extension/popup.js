"use strict";
const fmt = (ms) => { const m = Math.floor((ms || 0) / 60000); return m < 60 ? m + " min" : Math.floor(m / 60) + "h " + String(m % 60).padStart(2, "0") + "m"; };
chrome.runtime.sendMessage({ type: "status" }, (s) => {
  const st = document.getElementById("state"), d = document.getElementById("detail"), o = document.getElementById("open");
  if (!s || !s.ok || !s.answer) { st.textContent = "Not connected"; d.textContent = "Study Guard isn't answering on this laptop. Chrome time counts as off-task until it does."; o.href = "http://127.0.0.1:47615/"; return; }
  const a = s.answer;
  st.textContent = "Connected";
  d.textContent = `Studied ${fmt(a.studyMs)} today. Off-task ${fmt(a.offUsedMs)} of ${a.limitMin} min.` + (a.blocking ? " Off-task sites are blocked now." : "") + (a.watchOnly ? " Watch-only today." : "");
  o.href = "http://127.0.0.1:" + (a.uiPort || s.port || 47615) + "/";
});
