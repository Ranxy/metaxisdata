#!/usr/bin/env node
/**
 * Layout regression audit.
 *
 * Measures the content-first criteria from `.agents/docs/frontend-ui.md`
 * against a running dev server, so a later change cannot quietly push the page
 * chrome back up. It reports, per route:
 *
 *   - firstDataRowY / pct   how much of the viewport is spent before the first
 *                           row of real data
 *   - h1Count               exactly one page heading per route
 *   - nestedScrollers       ordinary pages must not nest their own scroll containers
 *                           while they load. A full-height workbench owns its content
 *                           panes by design; those routes are covered by page tests when
 *                           they need live data (the agent transcript needs a session id).
 *   - documentOverflow      the window itself must never scroll: the shell is
 *                           one h-dvh scroller, so a taller document is a
 *                           second scrollbar over blank space at the bottom
 *   - clippedTableCells     table cells narrower than their own content, which
 *                           is what a column layout that has been squeezed too
 *                           far looks like before it visibly breaks
 *   - consoleErrors         runtime errors seen while the route loaded
 *
 * It speaks the Chrome DevTools Protocol directly over the built-in WebSocket
 * and fetch, so it needs no browser-automation dependency.
 *
 * Usage:
 *   # terminal 1: the app
 *   pnpm --dir frontend dev
 *   # terminal 2: a browser exposing CDP (any Chrome/Chromium)
 *   google-chrome-stable --headless=new --remote-debugging-port=9222 about:blank
 *   # terminal 3:
 *   AUDIT_COOKIE="access-token=<jwt>" pnpm --dir frontend audit:ui
 *
 * Options:
 *   --base-url <url>     app under test          (default http://localhost:3000)
 *   --cdp-url <url>      browser CDP endpoint    (default http://127.0.0.1:9222)
 *   --width/--height     viewport                (default 1440x900)
 *   --json               machine-readable output
 *   --cookie <cookie>    session cookie; falls back to $AUDIT_COOKIE
 *
 * Exit codes: 0 all routes within budget, 1 a route regressed, 2 the audit
 * could not run (no browser, no session).
 */
import process from "node:process";

const DEFAULT_BASE_URL = "http://localhost:3000";
const DEFAULT_CDP_URL = "http://127.0.0.1:9222";

/**
 * Budgets are on `tableTopY`: how far down the viewport the chrome above the
 * table pushes it. The table's own header row sits ~48px further down, so
 * `firstDataRowY` is reported next to it for context but is not the budget —
 * a header row is data presentation, not chrome.
 */
const ROUTES = [
  { path: "/", name: "home" },
  { path: "/metadata", name: "metadata root", tableTopMaxY: 220 },
  {
    path: "/metadata/ms-sql-1%2Fmetaxis_demo%2Fsales",
    name: "metadata tables",
    tableTopMaxY: 220,
  },
  {
    path: "/metadata/ms-sql-1%2Fmetaxis_demo%2Fsales%2Fcustomer?metaType=4",
    name: "metadata table detail",
    tableTopMaxY: 280,
  },
  { path: "/instances", name: "instances", tableTopMaxY: 160 },
  { path: "/databases", name: "databases", tableTopMaxY: 160 },
  { path: "/manual-sql", name: "manual sql", tableTopMaxY: 160 },
  { path: "/explain-sql", name: "explain sql" },
  { path: "/settings/applications", name: "settings applications", tableTopMaxY: 160 },
  { path: "/application-sql", name: "application sql", tableTopMaxY: 220 },
  // The OpenLineage directory pages. Their budgets are on `tableTopY` like the
  // rest; what they were really failing was `overflowingTables`, which none of
  // them could previously report because the audit did not look for it.
  { path: "/openlineage/overview", name: "openlineage overview", tableTopMaxY: 400 },
  { path: "/openlineage/jobs", name: "openlineage jobs", tableTopMaxY: 360 },
  { path: "/openlineage/datasets", name: "openlineage datasets", tableTopMaxY: 400 },
  { path: "/openlineage/events", name: "openlineage events", tableTopMaxY: 400 },
  { path: "/settings/general", name: "settings general" },
  { path: "/settings/data-quality", name: "settings data quality" },
  { path: "/settings/notifications", name: "settings notifications", tableTopMaxY: 160 },
  { path: "/settings/audit-logs", name: "settings audit logs", tableTopMaxY: 290 },
  // Same failure as audit-logs above: seven columns of long values inside the
  // section's reading column put the revoke action behind a scrollbar.
  { path: "/settings/openlineage", name: "settings openlineage" },
  // The quality pages. The execution detail and rule edit routes are deliberately
  // absent: they need a real execution/rule id, which only the deployment that
  // produced it has. The editor's create route is static and has no data table,
  // so it is audited for the page frame (one heading, no nested scroller).
  { path: "/data-quality", name: "data quality overview" },
  // The target list is the section's directory: a search row and a table whose
  // chrome budget matches the rule list it replaces as the primary entry.
  {
    path: "/data-quality/targets",
    name: "data quality targets",
    tableTopMaxY: 260,
  },
  // The agent directory is a card grid, not a table; it carries the page header
  // and the list cards only.
  { path: "/data-quality/agents", name: "data quality agents" },
  // The target workspace route needs a real target GUID, like the rule detail,
  // and the agent detail routes (home, subagents, usage, drafts) need a real agent id,
  // so they are not registered here; their layout invariants are exercised by
  // their page tests instead.
  // The cross-target directory replaced the old rule list; the target workspace
  // is where checks are authored, so no "new rule" route is audited.
  { path: "/data-quality/checks", name: "data quality checks", tableTopMaxY: 260 },
  {
    path: "/data-quality/executions",
    name: "data quality executions",
    tableTopMaxY: 200,
  },
  { path: "/data-quality/issues", name: "data quality issues", tableTopMaxY: 240 },
  // The report directory is a card list, not a table; it carries the page header,
  // the owned/by-agent filter and the cards only. The reading page needs a real
  // report id, so its layout invariants are exercised by its page test instead.
  { path: "/reports", name: "reports" },
  // The suggestion center carries the AI drafting job status strip above the
  // queue. The strip is a fixed two-row block (summary + the one live/recent
  // job) that never grows with the job history; the old collapsed header
  // measured ~274, and the always-visible live-job line adds the rest of this
  // budget. The history drawer is a dialog and stays closed during the audit.
  { path: "/data-quality/suggestions", name: "data quality suggestions", tableTopMaxY: 320 },
];

const MEASURE = `(() => {
  const main = document.querySelector('main');
  if (!main) return { missing: true, pathname: location.pathname };
  const row = main.querySelector('table:not(.sr-only) tbody tr');
  const table = main.querySelector('table:not(.sr-only)');
  const anchor = row || table;
  const y = anchor ? Math.round(anchor.getBoundingClientRect().top) : null;
  const tableY = table ? Math.round(table.getBoundingClientRect().top) : null;
  return {
    pathname: location.pathname,
    firstDataRowY: y,
    pct: y === null ? null : Math.round((y / innerHeight) * 100),
    tableTopY: tableY,
    viewportW: innerWidth,
    viewportH: innerHeight,
    h1Count: main.querySelectorAll('h1').length,
    headingLevels: [...main.querySelectorAll('h1, h2, h3, h4, h5, h6')].map((h) =>
      Number(h.tagName.slice(1))
    ),
    // A cell narrower than its own content is what a squashed table looks like
    // before anything visibly breaks: headers collide and values lose their
    // ellipsis. Truncating cells clip themselves, so they never count here.
    clippedTableCells: [...main.querySelectorAll('table:not(.sr-only) th, table:not(.sr-only) td')].filter(
      (el) => el.scrollWidth > el.clientWidth + 1
    ).length,
    // Only a box the user can actually scroll counts: overflow:hidden clipping
    // is how sr-only and truncate work, and neither hides content behind a
    // scrollbar.
    nestedScrollers: [...main.querySelectorAll('*')].filter((el) => {
      const overflowY = getComputedStyle(el).overflowY;
      return (
        (overflowY === 'auto' || overflowY === 'scroll') &&
        el.scrollHeight > el.clientHeight + 4
      );
    }).length,
    // The window itself must never scroll. The shell is h-dvh overflow-hidden,
    // so any document height beyond the viewport comes from an element that
    // escaped the scroller — the hidden native <select> radix-vue renders for a
    // select far down a long form is the classic case — and shows up as a
    // second scrollbar whose bottom is blank.
    documentOverflow: Math.max(
      0,
      document.documentElement.scrollHeight - innerHeight
    ),
    mainWidth: Math.round(main.getBoundingClientRect().width),
    scrollWidth: Math.round(main.scrollWidth),
    // A table wide enough to overflow its own overflow-auto wrapper never
    // reaches main.scrollWidth, and its cells are not narrower than their
    // content either, so both checks above miss it: the columns on the right —
    // often the row actions — simply sit behind a scrollbar nobody notices.
    overflowingTables: [...main.querySelectorAll('table:not(.sr-only)')]
      .filter((table) => table.scrollWidth > table.parentElement.clientWidth + 1)
      .map((table) => {
        const hidden = table.scrollWidth - table.parentElement.clientWidth;
        const headers = [...table.querySelectorAll('thead th')].map((th) =>
          th.textContent.trim()
        );
        return { hidden: Math.round(hidden), headers: headers.join(' | ') };
      }),
    gutter: getComputedStyle(main).scrollbarGutter,
  };
})()`;

// The first data row only moves when the chrome above it settles, so sampling a
// fixed delay after load would race a slow fetch.
const ANCHOR_Y = `(() => {
  const main = document.querySelector('main');
  if (!main) return null;
  const anchor =
    main.querySelector('table:not(.sr-only) tbody tr') ||
    main.querySelector('table:not(.sr-only)');
  return anchor ? Math.round(anchor.getBoundingClientRect().top) : null;
})()`;

function parseArgs(argv) {
  const options = {
    baseUrl: process.env.AUDIT_BASE_URL || DEFAULT_BASE_URL,
    cdpUrl: process.env.AUDIT_CDP_URL || DEFAULT_CDP_URL,
    width: 1440,
    height: 900,
    json: false,
    cookie: process.env.AUDIT_COOKIE || "",
  };
  for (let i = 0; i < argv.length; i += 1) {
    const flag = argv[i];
    const value = argv[i + 1];
    if (flag === "--json") options.json = true;
    else if (flag === "--base-url") [options.baseUrl, i] = [value, i + 1];
    else if (flag === "--cdp-url") [options.cdpUrl, i] = [value, i + 1];
    else if (flag === "--cookie") [options.cookie, i] = [value, i + 1];
    else if (flag === "--width") [options.width, i] = [Number(value), i + 1];
    else if (flag === "--height") [options.height, i] = [Number(value), i + 1];
    else if (flag === "--help" || flag === "-h") options.help = true;
    else throw new Error(`unknown argument: ${flag}`);
  }
  return options;
}

const USAGE = `Usage: node scripts/audit-ui-layout.mjs [--base-url url] [--cdp-url url]
       [--width px] [--height px] [--cookie cookie] [--json]

Needs the app running and a browser exposing CDP. See the file header.`;

class Cdp {
  constructor(socket) {
    this.socket = socket;
    this.nextId = 0;
    this.pending = new Map();
    this.listeners = new Set();
    socket.addEventListener("message", (event) => {
      const message = JSON.parse(event.data);
      if (message.id !== undefined) {
        const entry = this.pending.get(message.id);
        if (!entry) return;
        this.pending.delete(message.id);
        if (message.error) entry.reject(new Error(message.error.message));
        else entry.resolve(message.result);
        return;
      }
      for (const listener of this.listeners) listener(message);
    });
  }

  send(method, params = {}, sessionId) {
    const id = (this.nextId += 1);
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.socket.send(
        JSON.stringify({ id, method, params, ...(sessionId && { sessionId }) })
      );
    });
  }

  on(listener) {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  /** Releases the socket so the process can exit once the audit is done. */
  close() {
    this.listeners.clear();
    this.pending.clear();
    this.socket.close();
  }
}

async function connect(cdpUrl) {
  let version;
  try {
    version = await (await fetch(`${cdpUrl}/json/version`)).json();
  } catch {
    throw Object.assign(
      new Error(
        `no DevTools endpoint at ${cdpUrl}. Start a browser with --remote-debugging-port.`
      ),
      { fatal: true }
    );
  }
  const socket = new WebSocket(version.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    socket.addEventListener("open", resolve, { once: true });
    socket.addEventListener("error", () =>
      reject(
        Object.assign(new Error("DevTools socket failed to open"), {
          fatal: true,
        })
      )
    );
  });
  return new Cdp(socket);
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

const LOAD_TIMEOUT_MS = 10000;

/**
 * A section heading that jumps from h1 straight to h3 breaks screen-reader
 * outline navigation, so the audit treats it as a regression.
 */
function firstHeadingSkip(levels = []) {
  let previous = 0;
  for (const level of levels) {
    if (previous !== 0 && level > previous + 1) {
      return { from: previous, to: level };
    }
    previous = level;
  }
  return null;
}

function createRunner(cdp, sessionId) {
  const consoleErrors = [];

  const stopListening = cdp.on((message) => {
    if (message.sessionId !== sessionId) return;
    if (message.method === "Runtime.exceptionThrown") {
      consoleErrors.push(
        message.params.exceptionDetails?.exception?.description ??
          message.params.exceptionDetails?.text ??
          "uncaught exception"
      );
      return;
    }
    if (
      message.method === "Runtime.consoleAPICalled" &&
      message.params.type === "error"
    ) {
      consoleErrors.push(
        message.params.args
          .map((arg) => arg.value ?? arg.description ?? "")
          .join(" ")
      );
    }
  });

  async function evaluate(expression) {
    const result = await cdp.send(
      "Runtime.evaluate",
      { expression, returnByValue: true, awaitPromise: true },
      sessionId
    );
    if (result.exceptionDetails) {
      throw new Error(
        result.exceptionDetails.exception?.description ?? "evaluation failed"
      );
    }
    return result.result.value;
  }

  async function waitForApp(timeoutMs = 15000) {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
      // The authed shell renders <main>; /login uses the auth layout and has
      // none, so treat it as terminal instead of waiting out the timeout on
      // every route.
      const ready = await evaluate(
        `(!!document.querySelector('main') && !document.querySelector('main .animate-spin'))
          || location.pathname === '/login'`
      );
      if (ready) return true;
      await sleep(150);
    }
    return false;
  }

  async function waitForSettledAnchor(timeoutMs = 6000) {
    const deadline = Date.now() + timeoutMs;
    let previous;
    let stable = 0;
    while (Date.now() < deadline) {
      const y = await evaluate(ANCHOR_Y);
      if (y !== null && y === previous) {
        stable += 1;
        if (stable >= 3) return true;
      } else {
        stable = 0;
      }
      previous = y;
      await sleep(120);
    }
    return false;
  }

  async function visit(url) {
    consoleErrors.length = 0;
    // Bounded: a page that never fires a load event (a hard redirect, a
    // same-document navigation) must not hang the whole audit.
    let stop = () => {};
    const loaded = new Promise((resolve) => {
      stop = cdp.on((message) => {
        if (
          message.sessionId === sessionId &&
          message.method === "Page.loadEventFired"
        ) {
          resolve();
        }
      });
    });
    await cdp.send("Page.navigate", { url }, sessionId);
    await Promise.race([loaded, sleep(LOAD_TIMEOUT_MS)]);
    stop();
    await waitForApp();
    await waitForSettledAnchor();
  }

  return { evaluate, visit, stop: stopListening, consoleErrors };
}

async function main() {
  const options = parseArgs(process.argv.slice(2));
  if (options.help) {
    console.log(USAGE);
    return 0;
  }

  const cdp = await connect(options.cdpUrl);
  const { targetId } = await cdp.send("Target.createTarget", { url: "about:blank" });
  const { sessionId } = await cdp.send("Target.attachToTarget", {
    targetId,
    flatten: true,
  });
  await cdp.send("Page.enable", {}, sessionId);
  await cdp.send("Runtime.enable", {}, sessionId);
  await cdp.send(
    "Emulation.setDeviceMetricsOverride",
    {
      width: options.width,
      height: options.height,
      deviceScaleFactor: 1,
      mobile: false,
    },
    sessionId
  );

  const runner = createRunner(cdp, sessionId);

  if (options.cookie) {
    await runner.visit(`${options.baseUrl}/login`);
    await runner.evaluate(
      `document.cookie = ${JSON.stringify(`${options.cookie}; path=/; SameSite=Lax`)}, true`
    );
  }

  const results = [];
  let unauthenticated = false;
  for (const route of ROUTES) {
    const url = `${options.baseUrl}${route.path}`;
    await runner.visit(url);
    const measured = await runner.evaluate(MEASURE);
    const failures = [];

    if (measured.pathname === "/login") {
      unauthenticated = true;
      failures.push("redirected to /login — pass a session cookie via --cookie");
    } else if (measured.missing) {
      failures.push(`no <main> element rendered (at ${measured.pathname})`);
    } else {
      if (
        measured.viewportW !== options.width ||
        measured.viewportH !== options.height
      ) {
        failures.push(
          `viewport is ${measured.viewportW}x${measured.viewportH}, expected ${options.width}x${options.height}`
        );
      }
      if (measured.h1Count !== 1) {
        failures.push(`expected exactly 1 <h1>, found ${measured.h1Count}`);
      }
      const skip = firstHeadingSkip(measured.headingLevels);
      if (skip) {
        failures.push(
          `heading level skips from h${skip.from} to h${skip.to}`
        );
      }
      if (measured.nestedScrollers !== 0) {
        failures.push(`${measured.nestedScrollers} nested scroll container(s)`);
      }
      if (measured.documentOverflow > 0) {
        failures.push(
          `window scrolls: document is ${measured.documentOverflow}px taller than the viewport`
        );
      }
      if (
        route.tableTopMaxY !== undefined &&
        (measured.tableTopY === null || measured.tableTopY > route.tableTopMaxY)
      ) {
        failures.push(
          `table top at y=${measured.tableTopY} (budget ${route.tableTopMaxY})`
        );
      }
      if (measured.scrollWidth > measured.mainWidth + 1) {
        failures.push(
          `horizontal overflow: ${measured.scrollWidth} > ${measured.mainWidth}`
        );
      }
      if (measured.clippedTableCells > 0) {
        failures.push(
          `${measured.clippedTableCells} table cell(s) narrower than their content`
        );
      }
      for (const table of measured.overflowingTables || []) {
        failures.push(
          `table hides ${table.hidden}px behind a horizontal scrollbar (${table.headers})`
        );
      }
    }
    if (runner.consoleErrors.length > 0) {
      failures.push(`${runner.consoleErrors.length} console error(s)`);
    }

    results.push({
      ...route,
      ...measured,
      consoleErrors: [...runner.consoleErrors],
      failures,
    });

    // Every remaining route would fail the same way; stop and report once.
    if (unauthenticated) break;
  }

  runner.stop();
  await cdp.send("Target.closeTarget", { targetId });
  cdp.close();

  const failed = results.filter((result) => result.failures.length > 0);

  if (options.json) {
    console.log(JSON.stringify({ options, results, failed: failed.length }, null, 2));
  } else {
    console.log(
      `Layout audit — ${options.baseUrl} @ ${options.width}x${options.height}\n`
    );
    for (const result of results) {
      const marker = result.failures.length > 0 ? "FAIL" : "ok  ";
      const budget =
        result.tableTopMaxY === undefined
          ? ""
          : ` / budget ${result.tableTopMaxY}`;
      const position =
        result.tableTopY === null
          ? "no data table"
          : `table top y=${result.tableTopY}${budget} · first row y=${result.firstDataRowY}`;
      console.log(`${marker} ${result.name.padEnd(24)} ${position}`);
      for (const failure of result.failures) {
        console.log(`       ↳ ${failure}`);
      }
    }
    console.log(
      `\n${results.length - failed.length}/${results.length} routes within budget`
    );
  }

  if (unauthenticated) {
    console.error(
      "\nThe audit has no session. Pass one with --cookie \"access-token=<jwt>\" or $AUDIT_COOKIE."
    );
    return 2;
  }
  return failed.length > 0 ? 1 : 0;
}

main()
  .then((code) => {
    process.exitCode = code;
  })
  .catch((error) => {
    console.error(error.fatal ? `\n${error.message}` : error);
    process.exitCode = 2;
  });
