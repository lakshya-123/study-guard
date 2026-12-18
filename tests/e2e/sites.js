"use strict";
// The web sites for the end-to-end tests, served on this machine. Chrome is started with
// --host-resolver-rules="MAP * 127.0.0.1:<port>" and --ignore-certificate-errors, so https://www.youtube.com/...
// and every other address lands here: the extension sees the real host names, and no test depends on the
// internet. One port answers both plain HTTP and HTTPS (sites like youtube.com are HTTPS-only in Chrome).
//   node tests/e2e/sites.js <port> <pfx file> <pfx password>
const fs = require("fs");
const net = require("net");
const http = require("http");
const https = require("https");

const port = +(process.argv[2] || 8099);
const pfx = process.argv[3];
const pass = process.argv[4] || "";
const titles = {
  "ncert.nic.in": "NCERT Class 12 Maths Chapter 7: Integrals",
  "www.google.com": "compound interest formula - Google Search",
  "www.youtube.com": "India vs Australia highlights - YouTube",
  "en.wikipedia.org": "Reserve Bank of India - Wikipedia",
  "claude.ai": "Claude",
  "www.khanacademy.org": "Probability basics | Khan Academy",
  "testbook.com": "IBPS SO IT Officer mock test 6",
  "www.instagram.com": "Instagram",
};

function esc(s) {
  return String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
}

function page(req, res) {
  const host = String(req.headers.host || "").replace(/:\d+$/, "").toLowerCase();
  const u = new URL(req.url, "http://" + (host || "localhost"));
  if (u.pathname === "/favicon.ico") { res.writeHead(404); res.end(); return; }
  let title = titles[host] || host + " test page";
  if (host === "claude.ai" && u.pathname.startsWith("/artifact/")) title = "Profit and loss: 40 practice questions";
  if (host === "claude.ai" && u.pathname.startsWith("/chat/")) title = "Weekend plans - Claude";
  const body = `<!DOCTYPE html><html><head><meta charset="utf-8"><title>${esc(title)}</title></head>` +
    `<body style="font:18px Segoe UI;margin:60px"><h1>${esc(title)}</h1><p>${esc(host + u.pathname)}</p>` +
    `<p>${"Study Guard end-to-end test page. ".repeat(20)}</p></body></html>`;
  res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" });
  res.end(body);
}

const plain = http.createServer(page);
const secure = pfx ? https.createServer({ pfx: fs.readFileSync(pfx), passphrase: pass }, page) : null;
// The first byte tells TLS (0x16, a handshake) from plain HTTP.
net.createServer((sock) => {
  sock.on("error", () => {});
  sock.once("data", (buf) => {
    sock.pause();
    sock.unshift(buf);
    const srv = buf[0] === 0x16 && secure ? secure : plain;
    srv.emit("connection", sock);
    process.nextTick(() => sock.resume());
  });
}).listen(port, "127.0.0.1", () => console.log("sites on 127.0.0.1:" + port + (secure ? " (http and https)" : " (http)")));
