"use strict";
// Wakes the extension once a second so the report keeps running.
setInterval(() => { chrome.runtime.sendMessage({ type: "tick" }).catch(() => {}); }, 1000);
