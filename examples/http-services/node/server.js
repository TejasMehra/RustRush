"use strict";

const http = require("node:http");
const { TextDecoder } = require("node:util");

// JSON.parse validates syntax; inspect its source for duplicate keys and
// non-integer numeric literals, which JSON.parse otherwise normalizes away.
function validDetails(text) {
  const keys = new Set();
  let depth = 0, keyExpected = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (c === '"') {
      const start = i++;
      while (i < text.length && text[i] !== '"') {
        if (text[i] === "\\") i++;
        i++;
      }
      if (depth === 1 && keyExpected) {
        const key = JSON.parse(text.slice(start, i + 1));
        if (keys.has(key)) return false;
        keys.add(key);
        keyExpected = false;
      }
    } else if (c === "{" || c === "[") {
      depth++;
      if (depth === 1 && c === "{") keyExpected = true;
    } else if (c === "}" || c === "]") {
      depth--;
    } else if (c === "," && depth === 1) {
      keyExpected = true;
    } else if (c === "-" || (c >= "0" && c <= "9")) {
      const number = text.slice(i).match(/^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?/)[0];
      if (/[.eE]/.test(number)) return false;
      i += number.length - 1;
    }
  }
  return true;
}

function aggregate(body) {
  try {
    const text = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(body);
    const obj = JSON.parse(text);
    if (!validDetails(text) || obj === null || Array.isArray(obj) || typeof obj !== "object"
        || Object.keys(obj).length !== 2 || !Object.prototype.hasOwnProperty.call(obj, "values")
        || !Object.prototype.hasOwnProperty.call(obj, "minimum")) return null;
    const validInteger = n => Number.isInteger(n) && Math.abs(n) <= 1000000;
    if (!Array.isArray(obj.values) || obj.values.length < 1 || obj.values.length > 100
        || !validInteger(obj.minimum) || !obj.values.every(validInteger)) return null;
    const values = obj.values.filter(n => n >= obj.minimum);
    return JSON.stringify({ count: values.length, sum: values.reduce((a, b) => a + b, 0),
      min: values.length ? Math.min(...values) : null, max: values.length ? Math.max(...values) : null });
  } catch {
    return null;
  }
}

function respond(res, status, body) {
  res.writeHead(status, { "Content-Type": "application/json", "Content-Length": Buffer.byteLength(body) });
  res.end(body);
}

const server = http.createServer((req, res) => {
  if (req.method === "GET" && req.url === "/ready") {
    req.resume();
    return respond(res, 200, '{"ready":true}');
  }
  if (req.method !== "POST" || req.url !== "/aggregate") {
    req.resume();
    return respond(res, 404, '{"error":"not found"}');
  }
  const length = req.headers["content-length"];
  if (req.headers["transfer-encoding"] !== undefined || length === undefined || !/^[0-9]+$/.test(length)) {
    req.resume();
    return respond(res, 411, '{"error":"content length required"}');
  }
  const significantLength = length.replace(/^0+/, "") || "0";
  if (significantLength.length > 4 || Number(significantLength) > 1024) {
    req.resume();
    return respond(res, 413, '{"error":"body too large"}');
  }
  const chunks = [];
  req.on("data", chunk => chunks.push(chunk));
  req.on("end", () => {
    const result = aggregate(Buffer.concat(chunks));
    if (result === null) {
      return respond(res, 400, '{"error":"invalid input"}');
    }
    respond(res, 200, result);
  });
});
server.on("connection", socket => socket.setNoDelay(true));
server.listen(8080, "0.0.0.0");
