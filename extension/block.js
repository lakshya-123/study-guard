"use strict";
const q = new URLSearchParams(location.search);
const reason = (q.get("r") || "").slice(0, 120);
const url = (q.get("u") || "").slice(0, 2000);
const port = /^\d{5}$/.test(q.get("p") || "") ? q.get("p") : "47615";
if (reason) document.getElementById("reason").textContent = reason;
document.getElementById("url").textContent = url;
document.getElementById("open").href = "http://127.0.0.1:" + port + "/";
const again = document.getElementById("again");
// Only web addresses go back into the tab.
if (/^(https?|file):\/\//i.test(url)) again.href = url; else again.style.display = "none";
document.getElementById("back").onclick = () => { if (history.length > 1) history.back(); else location.href = "chrome://newtab/"; };
