#!/usr/bin/env node
/**
 * Browser verification of the HTML report bridge.
 *
 * The one path jsdom cannot cover is the interaction between a reader and a
 * sandboxed `srcdoc` report: real layout, a real opaque-origin iframe, a real
 * text selection, and the parent-drawn highlight overlay. This script drives
 * headless Chrome over the DevTools Protocol (no browser-automation dependency,
 * same approach as `audit-ui-layout.mjs`) against the development-only harness
 * in `e2e/report-bridge.html`, which mounts the real `HtmlReportViewer` under
 * the app's CSP. It asserts:
 *
 *   - the bridge answers activation inside the CSP-restricted iframe,
 *   - selecting a quote emits a selection with a non-empty rect,
 *   - locating a quote returns its box and draws the highlight overlay,
 *   - collapsing the selection emits `selection-cleared`.
 *
 * It starts Vite and Chrome itself and tears both down on exit.
 *
 * Usage:
 *   pnpm --dir frontend test:report-bridge
 *   node scripts/verify-report-bridge.mjs [--base-url url] [--cdp-url url]
 *        [--chrome path] [--port n]
 *
 * Exit codes: 0 pass, 1 regression, 2 could not run (no Chrome, Vite never
 * became ready, DevTools unreachable).
 */
import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { fileURLToPath } from "node:url";

const FRONTEND_DIR = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const HARNESS_PATH = "e2e/report-bridge.html";
const DEFAULT_PORT = 5199;
const START_TIMEOUT_MS = 30000;
const STEP_TIMEOUT_MS = 15000;
const CDP_TIMEOUT_MS = 15000;

const USAGE = `Usage: node scripts/verify-report-bridge.mjs [--base-url url]
       [--cdp-url url] [--chrome path] [--port n]`;

function parseArgs(argv) {
  const options = {
    baseURL: undefined,
    cdpURL: undefined,
    chrome: undefined,
    port: DEFAULT_PORT,
  };
  for (let index = 0; index < argv.length; index += 1) {
    const argument = argv[index];
    const next = () => {
      const value = argv[index + 1];
      if (value === undefined) throw fatalError(`${argument} needs a value`);
      index += 1;
      return value;
    };
    switch (argument) {
      case "--base-url":
        options.baseURL = next();
        break;
      case "--cdp-url":
        options.cdpURL = next();
        break;
      case "--chrome":
        options.chrome = next();
        break;
      case "--port":
        options.port = Number(next());
        break;
      case "--help":
      case "-h":
        console.log(USAGE);
        process.exit(0);
        break;
      default:
        throw fatalError(`unknown argument ${argument}\n${USAGE}`);
    }
  }
  return options;
}

/** An error that means "the check could not run", not "the check failed". */
function fatalError(message) {
  return Object.assign(new Error(message), { fatal: true });
}

/** A failed assertion: the code under test is wrong. */
function regression(message) {
  return Object.assign(new Error(message), { regression: true });
}

function assert(condition, message) {
  if (!condition) throw regression(message);
}

/**
 * Waits for a probe. A timeout is classified: `fatal` means the check could not
 * run (Vite or Chrome never came up), `regression` means the harness loaded but
 * the product did not answer -- the bridge, a selection or a cleared selection
 * never arrived, which is exactly what this check exists to catch.
 */
async function waitFor(
  description,
  probe,
  { timeoutMs = STEP_TIMEOUT_MS, kind = "fatal" } = {}
) {
  const deadline = Date.now() + timeoutMs;
  let lastError;
  while (Date.now() < deadline) {
    try {
      const value = await probe();
      if (value) return value;
    } catch (error) {
      lastError = error;
    }
    await delay(50);
  }
  const message = `timed out waiting for ${description}${lastError ? `: ${lastError.message}` : ""}`;
  throw kind === "regression" ? regression(message) : fatalError(message);
}

function findOnPath(binary) {
  for (const directory of (process.env.PATH ?? "").split(":")) {
    if (directory === "") continue;
    const candidate = join(directory, binary);
    if (existsSync(candidate)) return candidate;
  }
  return undefined;
}

function findChrome(override) {
  if (override !== undefined) {
    if (!existsSync(override)) throw fatalError(`no Chrome at ${override}`);
    return override;
  }
  if (process.env.CHROME_BIN) return findChrome(process.env.CHROME_BIN);
  const candidates =
    process.platform === "darwin"
      ? [
          "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
          "/Applications/Chromium.app/Contents/MacOS/Chromium",
        ]
      : ["google-chrome-stable", "google-chrome", "chromium", "chromium-browser"];
  for (const candidate of candidates) {
    if (candidate.startsWith("/")) {
      if (existsSync(candidate)) return candidate;
      continue;
    }
    const found = findOnPath(candidate);
    if (found !== undefined) return found;
  }
  return undefined;
}

/** A spawned child whose output is kept so a startup failure can be reported. */
function spawnTracked(command, args, options) {
  const child = spawn(command, args, { stdio: ["ignore", "pipe", "pipe"], ...options });
  child.output = "";
  const collect = (chunk) => {
    child.output = (child.output + chunk).slice(-8000);
  };
  child.stdout?.on("data", collect);
  child.stderr?.on("data", collect);
  return child;
}

async function stopChild(child) {
  if (child === undefined || child.exitCode !== null) return;
  child.kill("SIGTERM");
  const exited = new Promise((resolveExit) => {
    child.once("exit", resolveExit);
  });
  const timeout = delay(3000).then(() => "timeout");
  const result = await Promise.race([exited, timeout]);
  if (result === "timeout") child.kill("SIGKILL");
}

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
        clearTimeout(entry.timer);
        if (message.error) entry.reject(new Error(message.error.message));
        else entry.resolve(message.result);
        return;
      }
      for (const listener of this.listeners) listener(message);
    });
  }

  send(method, params = {}, sessionId) {
    const id = (this.nextId += 1);
    return new Promise((resolveSend, rejectSend) => {
      // A hung browser must fail the check, not hang the CI job until its
      // timeout; the call is an environment failure, not a product regression.
      const timer = setTimeout(() => {
        this.pending.delete(id);
        rejectSend(fatalError(`the browser did not answer ${method} within ${CDP_TIMEOUT_MS}ms`));
      }, CDP_TIMEOUT_MS);
      this.pending.set(id, { resolve: resolveSend, reject: rejectSend, timer });
      this.socket.send(
        JSON.stringify({ id, method, params, ...(sessionId && { sessionId }) })
      );
    });
  }

  on(listener) {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  close() {
    this.listeners.clear();
    for (const entry of this.pending.values()) clearTimeout(entry.timer);
    this.pending.clear();
    this.socket.close();
  }
}

async function connectBrowser(webSocketURL) {
  const socket = new WebSocket(webSocketURL);
  await new Promise((resolveOpen, rejectOpen) => {
    socket.addEventListener("open", resolveOpen, { once: true });
    socket.addEventListener("error", () =>
      rejectOpen(fatalError("the DevTools socket failed to open"))
    );
  });
  return new Cdp(socket);
}

/** Starts the dev server and returns its base URL and process. */
async function startVite(port) {
  const vite = join(FRONTEND_DIR, "node_modules", ".bin", "vite");
  if (!existsSync(vite)) {
    throw fatalError(
      `no Vite at ${vite}; run pnpm --dir frontend install first`
    );
  }
  const child = spawnTracked(vite, [
    "--config",
    "e2e/vite.config.mts",
    "--host",
    "127.0.0.1",
    "--port",
    String(port),
    "--strictPort",
  ], { cwd: FRONTEND_DIR });
  const baseURL = `http://127.0.0.1:${port}`;
  try {
    await waitFor(
      "the Vite dev server",
      async () => {
        if (child.exitCode !== null) {
          throw fatalError(`Vite exited early:\n${child.output}`);
        }
        const response = await fetch(`${baseURL}/${HARNESS_PATH}`, {
          signal: AbortSignal.timeout(2000),
        });
        return response.ok;
      },
      { timeoutMs: START_TIMEOUT_MS }
    );
  } catch (error) {
    await stopChild(child);
    throw error;
  }
  return { baseURL, child };
}

/** Starts headless Chrome with an ephemeral debugging port. */
async function startChrome(chrome, profileDir) {
  const args = [
    "--headless=new",
    "--disable-gpu",
    "--disable-extensions",
    "--disable-background-networking",
    "--disable-sync",
    "--mute-audio",
    "--no-first-run",
    "--no-default-browser-check",
    "--hide-scrollbars",
    "--window-size=1280,900",
    `--user-data-dir=${profileDir}`,
    "--remote-debugging-port=0",
    "about:blank",
  ];
  if (process.getuid?.() === 0) args.unshift("--no-sandbox");
  const child = spawnTracked(chrome, args, { stdio: ["ignore", "pipe", "pipe"] });
  const portFile = join(profileDir, "DevToolsActivePort");
  try {
    const contents = await waitFor(
      "Chrome's DevToolsActivePort",
      async () => {
        if (child.exitCode !== null) {
          throw fatalError(`Chrome exited early:\n${child.output}`);
        }
        if (!existsSync(portFile)) return undefined;
        return readFile(portFile, "utf8");
      },
      { timeoutMs: START_TIMEOUT_MS }
    );
    const [port, path] = contents.split("\n");
    return { child, webSocketURL: `ws://127.0.0.1:${port}${path}` };
  } catch (error) {
    await stopChild(child);
    throw error;
  }
}

/** Opens the harness page and returns the session and its CDP plumbing. */
async function openHarness(cdp, harnessURL) {
  const created = await cdp.send("Target.createTarget", { url: "about:blank" });
  const attached = await cdp.send("Target.attachToTarget", {
    targetId: created.targetId,
    flatten: true,
  });
  const sessionId = attached.sessionId;

  let loaded = false;
  cdp.on((message) => {
    if (
      message.sessionId === sessionId &&
      message.method === "Page.loadEventFired"
    ) {
      loaded = true;
    }
  });

  await cdp.send("Page.enable", {}, sessionId);
  await cdp.send("Runtime.enable", {}, sessionId);
  await cdp.send("Page.navigate", { url: harnessURL }, sessionId);

  await waitFor("the harness page to load", () => loaded);

  /** Runs an expression in one target's own main JavaScript context. */
  async function evaluate(session, expression, { awaitPromise = false } = {}) {
    const response = await cdp.send(
      "Runtime.evaluate",
      { expression, returnByValue: true, awaitPromise },
      session
    );
    if (response.exceptionDetails) {
      throw regression(
        `page script failed: ${
          response.exceptionDetails.exception?.description ??
          response.exceptionDetails.text
        }`
      );
    }
    return response.result.value;
  }

  /**
   * The report iframe is a sandboxed srcdoc document with an opaque origin, so
   * Chrome renders it as a separate out-of-process target: its DOM is not
   * reachable from the page session's frame tree. Attach to it directly and
   * drive its own context, which is also what a reader's selection happens in.
   */
  async function reportSession() {
    const targets = await cdp.send("Target.getTargets");
    const iframe = targets.targetInfos.find(
      (target) => target.type === "iframe" && target.url === "about:srcdoc"
    );
    if (iframe === undefined) {
      // The bridge answered, so the frame exists; a missing target is a product
      // regression in how the viewer builds its document, not a missing browser.
      throw regression("the report iframe target was not found after the bridge activated");
    }
    const child = await cdp.send("Target.attachToTarget", {
      targetId: iframe.targetId,
      flatten: true,
    });
    await cdp.send("Runtime.enable", {}, child.sessionId);
    return child.sessionId;
  }

  return { sessionId, evaluate, reportSession };
}

async function runCheck(cdp, harnessURL) {
  const page = await openHarness(cdp, harnessURL);

  // The bridge only answers after the parent activates it, and the parent only
  // activates after the iframe loads the srcdoc it was given. A state message
  // therefore proves both the CSP allowed the same-origin bridge asset and the
  // sandboxed document could talk back.
  await waitFor(
    "the bridge to answer activation",
    () =>
      page.evaluate(
        page.sessionId,
        "Boolean(window.__reportBridgeHarness && window.__reportBridgeHarness.ready())"
      ),
    { kind: "regression" }
  );
  console.log("  · bridge activated inside the CSP-restricted iframe");

  const childSession = await page.reportSession();
  const quotes = await page.evaluate(
    page.sessionId,
    "window.__reportBridgeHarness.quotes"
  );

  // A real selection in the report document: the bridge's own listeners turn it
  // into a message and the viewer re-emits it as an anchor candidate.
  await page.evaluate(
    childSession,
    `(() => {
      const target = document.querySelector("#target");
      if (!target) throw new Error("the fixture's target paragraph is missing");
      const range = document.createRange();
      range.selectNodeContents(target);
      const selection = window.getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
      // The bridge reads the selection on the mouseup it listens for; a
      // programmatic selection fires no selectionchange in Chrome, so the test
      // dispatches the same event a real drag ends with.
      document.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    })()`
  );
  const selection = await waitFor(
    "a selection message",
    async () => {
      const list = await page.evaluate(
        page.sessionId,
        "window.__reportBridgeHarness.selections()"
      );
      return Array.isArray(list) && list.length > 0 ? list[0] : undefined;
    },
    { kind: "regression" }
  );
  assert(
    selection.quote === quotes.selection,
    `the selection quote is ${JSON.stringify(selection.quote)}, want ${JSON.stringify(quotes.selection)}`
  );
  assert(
    selection.rect.w > 0 && selection.rect.h > 0,
    `the selection rect is ${JSON.stringify(selection.rect)}, want a non-empty box`
  );
  console.log(
    `  · selection "${quotes.selection}" reported a ${selection.rect.w}x${selection.rect.h} box`
  );

  // Locating a quote goes parent → child → parent and ends in the overlay the
  // page draws above the iframe. A box of zero size is a broken highlight.
  const located = await page.evaluate(
    page.sessionId,
    `window.__reportBridgeHarness.locate(${JSON.stringify(quotes.locate)})`,
    { awaitPromise: true }
  );
  assert(
    located !== null && located.rect !== null,
    "locating a quote the report contains returned nothing"
  );
  assert(
    located.rect.x >= 0 && located.rect.y >= 0 && located.rect.w > 0,
    `the located rect is ${JSON.stringify(located.rect)}, want a document box`
  );
  assert(
    located.box !== null && located.box.width > 0 && located.box.height > 0,
    "the highlight overlay was not drawn for the located quote"
  );
  console.log(
    `  · locate drew a ${Math.round(located.box.width)}x${Math.round(located.box.height)} highlight overlay`
  );

  // Collapsing the selection tells the page to drop a pending draft.
  await page.evaluate(
    childSession,
    `(() => {
      window.getSelection().removeAllRanges();
      document.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    })()`
  );
  await waitFor(
    "a selection-cleared message",
    () =>
      page.evaluate(
        page.sessionId,
        "window.__reportBridgeHarness.cleared()"
      ),
    { kind: "regression" }
  );
  console.log("  · collapsing the selection cleared the draft");

  // The same sentence twice: a selection records the element path, and a locate
  // narrowed by it lands on the paragraph the reader selected rather than the
  // first identical one.
  await page.evaluate(
    childSession,
    `(() => {
      const target = document.querySelector("#duplicate-second");
      if (!target) throw new Error("the fixture's repeated paragraph is missing");
      const range = document.createRange();
      range.selectNodeContents(target);
      const selection = window.getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
      document.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    })()`
  );
  const duplicate = await waitFor(
    "the repeated-quote selection",
    async () => {
      const list = await page.evaluate(
        page.sessionId,
        "window.__reportBridgeHarness.selections()"
      );
      return Array.isArray(list) && list.length > 1
        ? list[list.length - 1]
        : undefined;
    },
    { kind: "regression" }
  );
  assert(
    duplicate.quote === quotes.duplicate,
    `the repeated selection quote is ${JSON.stringify(duplicate.quote)}`
  );
  assert(
    typeof duplicate.path === "string" && duplicate.path !== "",
    "the selection records the containing element's path"
  );
  const byPath = await page.evaluate(
    page.sessionId,
    `window.__reportBridgeHarness.locate(${JSON.stringify(quotes.duplicate)}, ${JSON.stringify(duplicate.path)})`,
    { awaitPromise: true }
  );
  const byText = await page.evaluate(
    page.sessionId,
    `window.__reportBridgeHarness.locate(${JSON.stringify(quotes.duplicate)})`,
    { awaitPromise: true }
  );
  assert(
    byPath !== null && byPath.rect !== null,
    "the path-narrowed locate found nothing"
  );
  assert(
    Math.abs(byPath.rect.y - duplicate.rect.y) <= 2,
    `the path-narrowed locate landed at ${JSON.stringify(byPath.rect)}, want the selected paragraph at ${JSON.stringify(duplicate.rect)}`
  );
  assert(
    byText !== null && byText.rect !== null,
    "the text-only locate found nothing"
  );
  assert(
    Math.abs(byText.rect.y - duplicate.rect.y) > 2,
    "without the path the first identical paragraph must be picked, proving the path decides"
  );
  console.log(
    `  · a repeated quote locates by path at y=${Math.round(byPath.rect.y)} (text-only picks y=${Math.round(byText.rect.y)})`
  );

  // A same-document fragment stays inside the report. The srcdoc document resolves
  // "#next-steps" against the parent page's URL, so a fragment link the browser
  // follows navigates the iframe to the app shell; the parent then refuses to
  // activate that unexpected document and the reader loses the report.
  const fragment = await page.evaluate(
    childSession,
    `(() => {
      const link = document.querySelector('a[href="#next-steps"]');
      if (!link) throw new Error("the fixture's fragment link is missing");
      link.click();
      const target = document.getElementById("next-steps");
      return {
        href: location.href,
        found: target !== null,
        top: target === null ? null : Math.round(target.getBoundingClientRect().top),
        viewport: window.innerHeight,
      };
    })()`
  );
  assert(
    typeof fragment.href === "string" &&
      fragment.href.indexOf("about:srcdoc") === 0,
    `a same-document link navigated the report to ${fragment.href}`
  );
  assert(
    fragment.found,
    "the fragment target is still in the report document"
  );
  assert(
    fragment.top !== null &&
      fragment.top >= -1 &&
      fragment.top <= fragment.viewport,
    `the fragment target is at ${fragment.top}px, outside the ${fragment.viewport}px viewport`
  );
  console.log("  · a same-document link scrolled inside the report");

  return page;
}

async function main() {
  const options = parseArgs(process.argv.slice(2));
  const cleanups = [];
  let cdp;
  let profileDir;

  try {
    let baseURL = options.baseURL;
    if (baseURL === undefined) {
      const vite = await startVite(options.port);
      baseURL = vite.baseURL;
      cleanups.push(() => stopChild(vite.child));
    }
    const harnessURL = `${baseURL.replace(/\/$/, "")}/${HARNESS_PATH}`;

    let webSocketURL;
    if (options.cdpURL !== undefined) {
      const version = await (await fetch(`${options.cdpURL}/json/version`)).json();
      webSocketURL = version.webSocketDebuggerUrl;
    } else {
      const chrome = findChrome(options.chrome);
      if (chrome === undefined) {
        throw fatalError(
          "no Chrome or Chromium found; set CHROME_BIN or pass --chrome <path>"
        );
      }
      profileDir = await mkdtemp(join(tmpdir(), "report-bridge-"));
      const started = await startChrome(chrome, profileDir);
      webSocketURL = started.webSocketURL;
      cleanups.push(() => stopChild(started.child));
    }

    cdp = await connectBrowser(webSocketURL);
    console.log(`report bridge browser check against ${harnessURL}`);
    await runCheck(cdp, harnessURL);
    console.log("PASS report bridge: selection, locate and highlight");
    return 0;
  } finally {
    cdp?.close();
    for (const cleanup of cleanups.reverse()) {
      await cleanup();
    }
    if (profileDir !== undefined) {
      // Chrome may still be flushing its profile helpers when it exits, and a
      // leftover temp directory is an environment failure rather than a product
      // regression: retry briefly and warn instead of failing the bridge check.
      try {
        await rm(profileDir, {
          recursive: true,
          force: true,
          maxRetries: 10,
          retryDelay: 100,
        });
      } catch (error) {
        console.warn(`could not remove the temporary Chrome profile: ${error}`);
      }
    }
  }
}

main()
  .then((code) => process.exit(code))
  .catch((error) => {
    console.error(
      error.fatal || error.regression
        ? `FAIL ${error.message}`
        : error.stack ?? String(error)
    );
    process.exit(error.fatal ? 2 : 1);
  });
