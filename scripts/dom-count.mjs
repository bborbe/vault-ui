#!/usr/bin/env node
// dom-count.mjs measures what the board actually puts in the DOM: the rendered
// `.task-card` count, the total element count, and the per-column split.
//
// It drives playwright-cli rather than a bundled browser so it measures the
// live board exactly as the operator's tab does. One JSON object per URL is
// printed to stdout, one per line, so a caller can pipe it into jq.
//
// Usage: node scripts/dom-count.mjs [--session NAME] [--longtasks] <url>...
//   --session    playwright-cli session name (default: dom-count)
//   --longtasks  also report PerformanceObserver long tasks seen after load

import { execFileSync } from "node:child_process";

const WAIT_MS = 20000;

const WAIT_EXPR = `(async () => {
  const t0 = performance.now();
  while (performance.now() - t0 < ${WAIT_MS}) {
    if (document.querySelectorAll(".task-card").length > 0) break;
    await new Promise((r) => setTimeout(r, 100));
  }
  return "settled";
})()`;

const COUNT_EXPR = `JSON.stringify((() => {
  const cols = [...document.querySelectorAll(".cards")];
  return {
    cards: document.querySelectorAll(".task-card").length,
    dom: document.getElementsByTagName("*").length,
    perColumn: cols.map((c) => c.children.length),
  };
})())`;

const LONGTASK_EXPR = `(async () => {
  const seen = [];
  const po = new PerformanceObserver((l) => {
    for (const e of l.getEntries()) seen.push(Math.round(e.duration));
  });
  po.observe({ entryTypes: ["longtask"] });
  await new Promise((r) => setTimeout(r, 6000));
  po.disconnect();
  return JSON.stringify({ longTasks: seen });
})()`;

function cli(args) {
  return execFileSync("playwright-cli", args, {
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
  });
}

// playwright-cli eval prints the returned value as a quoted JSON string on its
// own line; the command echo around it is not part of the payload.
function payload(out) {
  for (const line of out.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed.startsWith('"')) continue;
    try {
      let value = JSON.parse(trimmed);
      // A JSON-string result may itself hold a JSON document; unwrap one level
      // when it parses, otherwise keep the plain string.
      if (typeof value === "string") {
        try {
          value = JSON.parse(value);
        } catch {
          // plain string, not a nested document
        }
      }
      return value;
    } catch {
      // not the payload line
    }
  }
  throw new Error(`no eval payload in output:\n${out}`);
}

const argv = process.argv.slice(2);
let session = "dom-count";
let longTasks = false;
const urls = [];
for (let i = 0; i < argv.length; i++) {
  if (argv[i] === "--session") {
    session = argv[++i];
    continue;
  }
  if (argv[i] === "--longtasks") {
    longTasks = true;
    continue;
  }
  urls.push(argv[i]);
}
if (urls.length === 0) {
  console.error("usage: node scripts/dom-count.mjs [--session NAME] [--longtasks] <url>...");
  process.exit(2);
}

let opened = false;
for (const url of urls) {
  cli(opened ? ["-s=" + session, "goto", url] : ["-s=" + session, "open", url]);
  opened = true;
  payload(cli(["-s=" + session, "eval", WAIT_EXPR]));
  const counts = payload(cli(["-s=" + session, "eval", COUNT_EXPR]));
  const row = { url, ...counts };
  if (longTasks) {
    row.longTasks = payload(cli(["-s=" + session, "eval", LONGTASK_EXPR])).longTasks;
  }
  console.log(JSON.stringify(row));
}
