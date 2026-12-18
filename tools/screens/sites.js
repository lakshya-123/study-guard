"use strict";
// Local stand-ins for the web pages in the extension screenshots, so no picture depends on the internet.
// Chrome runs with --host-resolver-rules="MAP * 127.0.0.1:<port>,EXCLUDE 127.0.0.1,EXCLUDE localhost" and
// --ignore-certificate-errors: https://www.youtube.com/... and the rest land here, the extension sees the real
// host names, and Study Guard sorts them with its usual rules (youtube.com off-task by rule, wikipedia.org
// off-task as not on the study list, claude.ai/artifact study). One port answers both HTTP and HTTPS.
// Every page says at its foot that it is a local test page. Nothing on them plays or moves.
//   node tools/screens/sites.js <port> [<pfx file> <pfx password>]
const fs = require("fs");
const net = require("net");
const http = require("http");
const https = require("https");

const port = +(process.argv[2] || 8099);
const pfx = process.argv[3];
const pass = process.argv[4] || "";

const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
const FOOT = `<footer class="lt">Local test page for the Study Guard screenshots (tools/screens/sites.js). Not the real site.</footer>`;
const BASE = `*{box-sizing:border-box}body{margin:0;font:15px/1.5 "Segoe UI",system-ui,sans-serif}
.lt{margin:48px 24px 96px;color:#888;font-size:12px}
button{font:inherit;cursor:pointer}`;

function page(title, css, body) {
  return `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>${esc(title)}</title><style>${BASE}${css}</style></head><body>${body}${FOOT}</body></html>`;
}

const lorem = (n) => Array.from({ length: n }, (_, i) => ["The Reserve Bank of India regulates the issue and supply of the Indian rupee.",
  "It manages the country's main payment systems and works to promote its economic development.",
  "Monetary policy decisions are taken by a six-member committee chaired by the governor.",
  "The bank also acts as the banker to the central and state governments and to other banks."][i % 4]).join(" ");

function video(u) {
  const recs = ["Top 10 catches of the series", "Post-match press conference", "Every six from the final over", "Fielding drills with the coach",
    "Match analysis: what went wrong", "Highlights: 2nd ODI"].map((t, i) =>
    `<a class="rec" href="#r${i}"><span class="th"></span><span><b>${esc(t)}</b><small>Cricket channel · ${i + 2}M views</small></span></a>`).join("");
  return page("India vs Australia, 3rd ODI highlights - YouTube", `
body{background:#0f0f0f;color:#f1f1f1}
header{display:flex;align-items:center;gap:16px;height:56px;padding:0 16px;position:sticky;top:0;background:#0f0f0f}
.logo{font-weight:700;font-size:18px}.logo small{font-weight:400;color:#aaa;font-size:12px;margin-left:6px}
.search{flex:1;max-width:560px;margin:0 auto;height:40px;border:1px solid #303030;border-radius:20px;background:#121212;color:#aaa;display:flex;align-items:center;padding:0 16px}
.signin{height:36px;padding:0 14px;border-radius:18px;border:1px solid #3ea6ff55;background:transparent;color:#3ea6ff;font-weight:600}
main{display:grid;grid-template-columns:minmax(0,1fr) 380px;gap:24px;padding:16px 24px}
.player{aspect-ratio:16/9;background:linear-gradient(135deg,#1d2b1f,#0b130d);border-radius:12px;display:flex;align-items:center;justify-content:center;color:#6c8;font-size:15px}
h1{font-size:20px;margin:12px 0 4px}.meta{color:#aaa;font-size:14px}
.row{display:flex;gap:8px;margin-top:12px}.row button{height:36px;padding:0 16px;border-radius:18px;border:0;background:#272727;color:#f1f1f1}
.rec{display:flex;gap:8px;margin-bottom:10px;color:inherit;text-decoration:none}.th{flex:none;width:168px;height:94px;border-radius:8px;background:#222}
.rec b{display:block;font-size:14px;font-weight:600}.rec small{color:#aaa}`, `
<header><span class="logo">youtube.com<small>local test page</small></span><span class="search">Search</span><button class="signin">Sign in</button></header>
<main><section><div class="player">Video paused</div><h1>India vs Australia, 3rd ODI highlights</h1><div class="meta">Cricket channel · 4.1M views · 2 days ago</div>
<div class="row"><button>Like</button><button>Share</button><button>Save</button></div></section><aside>${recs}</aside></main>`);
}

function wiki() {
  const secs = ["History", "Structure", "Functions", "Monetary policy", "Currency management", "See also"];
  return page("Reserve Bank of India - Wikipedia", `
body{background:#fff;color:#202122}
header{display:flex;align-items:center;gap:16px;height:56px;padding:0 24px;border-bottom:1px solid #eaecf0}
.logo{font-family:Georgia,serif;font-size:20px}.search{flex:1;max-width:520px;height:34px;border:1px solid #a2a9b1;border-radius:2px;color:#72777d;display:flex;align-items:center;padding:0 10px}
header a{color:#36c;text-decoration:none;font-size:14px}
main{display:grid;grid-template-columns:200px minmax(0,1fr);gap:32px;padding:24px;max-width:1240px}
nav a{display:block;color:#36c;text-decoration:none;font-size:14px;padding:3px 0}
h1{font-family:Georgia,serif;font-weight:400;font-size:30px;border-bottom:1px solid #a2a9b1;margin:0 0 12px}
h2{font-family:Georgia,serif;font-weight:400;font-size:22px;border-bottom:1px solid #a2a9b1;margin:24px 0 8px}
p{max-width:820px}
.top{position:fixed;right:16px;bottom:16px;height:40px;padding:0 14px;border:1px solid #a2a9b1;border-radius:20px;background:#f8f9fa;color:#202122}`, `
<header><span class="logo">wikipedia.org</span><span class="search">Search Wikipedia</span><a href="#donate">Donate</a><a href="#create">Create account</a><a href="#login">Log in</a></header>
<main><nav>${secs.map((s) => `<a href="#${s}">${s}</a>`).join("")}</nav><article><h1>Reserve Bank of India</h1>
<p>${lorem(4)}</p>${secs.map((s) => `<h2 id="${s}">${s}</h2><p>${lorem(5)}</p>`).join("")}</article></main>
<button class="top" onclick="scrollTo(0,0)">↑ Back to top</button>`);
}

function artifact() {
  const qs = ["A shopkeeper buys an article for Rs 800 and sells it for Rs 920. Find the profit per cent.",
    "By selling a watch for Rs 1,140 a man loses 5%. At what price should he sell it to gain 5%?",
    "The cost price of 20 articles equals the selling price of 16. Find the gain per cent.",
    "A trader marks his goods 25% above cost and allows a 12% discount. Find his gain per cent.",
    "A sells to B at 10% profit, B sells to C at 15% profit. If C pays Rs 2,530, what did A pay?",
    "An article sold at a 12% loss would have given Rs 108 more at an 8% gain. Find the cost price."];
  return page("Profit and loss: 40 practice questions", `
body{background:#f7f6f2;color:#1f1e1d}
header{height:52px;display:flex;align-items:center;padding:0 24px;border-bottom:1px solid #e5e2da;font-weight:600}
main{max-width:820px;margin:32px auto;padding:0 24px}
h1{font-size:26px;margin:0 0 6px}.sub{color:#6b6862;margin:0 0 24px}
ol{padding-left:22px}li{margin:0 0 18px;background:#fff;border:1px solid #e5e2da;border-radius:10px;padding:14px 16px}
.opts{display:flex;gap:8px;margin-top:10px}.opts span{border:1px solid #d6d2c8;border-radius:6px;padding:2px 10px;font-size:14px}`, `
<header>claude.ai · artifact (local test page)</header><main><h1>Profit and loss: 40 practice questions</h1>
<p class="sub">Quant practice for IBPS SO. Work each on paper, then check.</p>
<ol>${qs.map((q) => `<li>${esc(q)}<div class="opts"><span>(a)</span><span>(b)</span><span>(c)</span><span>(d)</span></div></li>`).join("")}</ol></main>`);
}

function handler(req, res) {
  const host = String(req.headers.host || "").replace(/:\d+$/, "").toLowerCase();
  const u = new URL(req.url, "http://" + (host || "localhost"));
  if (u.pathname === "/favicon.ico") { res.writeHead(404); res.end(); return; }
  let body;
  if (/(^|\.)youtube\.com$/.test(host)) body = video(u);
  else if (/(^|\.)wikipedia\.org$/.test(host)) body = wiki();
  else if (host === "claude.ai" && u.pathname.startsWith("/artifact/")) body = artifact();
  else body = page(host + " test page", "body{padding:40px}", `<h1>${esc(host + u.pathname)}</h1><p>Local test page.</p>`);
  res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" });
  res.end(body);
}

const plain = http.createServer(handler);
const secure = pfx ? https.createServer({ pfx: fs.readFileSync(pfx), passphrase: pass }, handler) : null;
// The first byte tells TLS (0x16, a handshake) from plain HTTP.
net.createServer((sock) => {
  sock.on("error", () => {});
  sock.once("data", (buf) => {
    sock.pause();
    sock.unshift(buf);
    (buf[0] === 0x16 && secure ? secure : plain).emit("connection", sock);
    process.nextTick(() => sock.resume());
  });
}).listen(port, "127.0.0.1", () => console.log("sites on 127.0.0.1:" + port + (secure ? " (http and https)" : " (http)")));
