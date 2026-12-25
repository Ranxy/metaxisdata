/**
 * The Feishu console configuration a workspace-level link-preview app needs.
 *
 * Metaxisdata is self-hosted, so every deployment configures its own Feishu
 * self-built app: the URL rules, callback event, scope and redirect URL cannot
 * be provisioned by the server. This module derives every value the operator
 * has to copy or register from the workspace External URL and the provider's
 * App ID, and mirrors the server's External URL rules so the page warns before
 * a save is refused.
 *
 * The console page paths are relative to `https://open.feishu.cn/app/{id}`;
 * `baseDomain` overrides the host for private deployments (Feishu/Lark).
 */

const DEFAULT_CONSOLE_BASE = "https://open.feishu.cn";
const CONTROL_CHARACTERS = /[\r\n\t]/;
const IPV4_HOSTNAME = /^\d{1,3}(\.\d{1,3}){3}$/;
// Match the raw URL because the URL parser normalizes `/../` away before the
// server's path-segment check could see it.
const PARENT_SEGMENT = /(^|\/)(?:\.\.|%2e%2e)(?=\/|$|\?|#)/i;

export interface FeishuLinkPreviewConsoleLinks {
  /** The developer console's app list. */
  appList: string;
  /** The app overview, or the app list when no App ID is known yet. */
  app: string;
  capability: string;
  linkPreview: string;
  callbacks: string;
  scopes: string;
  security: string;
  versions: string;
}

export interface FeishuLinkPreviewSetup {
  /** Whether the External URL can be registered as a Feishu URL rule. */
  externalUrlValid: boolean;
  /** `{scheme}://{host}{basePath}`; empty when the URL is not usable. */
  externalBase: string;
  /** Host and non-default port, without a scheme. */
  host: string;
  /** The External URL's base path, or an empty string at the root. */
  basePath: string;
  /** The two URL rules to add in the Feishu console, in issue/report order. */
  urlRules: string[];
  /** The OAuth callback, reused by Feishu sign-in and the connection test. */
  redirectUrl: string;
  callbackEvent: string;
  scope: string;
  consoleBase: string;
  /** The app overview, or the app list when no App ID is known yet. */
  appUrl: string;
  links: FeishuLinkPreviewConsoleLinks;
}

/**
 * Returns the parsed External URL when Feishu can register it: an HTTPS origin
 * with a DNS hostname that has a top-level domain. Feishu rejects an IP
 * address, localhost or a bare hostname as a URL rule, and the server refuses
 * to enable link previews for one. Credentials, queries and fragments are
 * refused too, matching the server's check.
 */
function parseExternalUrl(raw: string): URL | null {
  if (CONTROL_CHARACTERS.test(raw) || PARENT_SEGMENT.test(raw)) {
    return null;
  }
  const trimmed = raw.trim();
  if (trimmed === "") {
    return null;
  }
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    return null;
  }
  if (parsed.protocol !== "https:") {
    return null;
  }
  if (parsed.username !== "" || parsed.password !== "") {
    return null;
  }
  if (parsed.search !== "" || parsed.hash !== "") {
    return null;
  }
  if (isUnregistrableHost(parsed.hostname.toLowerCase())) {
    return null;
  }
  return parsed;
}

function isUnregistrableHost(hostname: string): boolean {
  return (
    IPV4_HOSTNAME.test(hostname) ||
    hostname.includes(":") ||
    hostname === "localhost" ||
    hostname.endsWith(".localhost") ||
    !hostname.includes(".")
  );
}

/** The URL path without trailing slashes; the root becomes an empty string. */
function basePathOf(url: URL): string {
  return url.pathname.replace(/\/+$/, "");
}

/** The console base is always an absolute URL, even for a bare host value. */
function consoleBaseOf(raw: string): string {
  const trimmed = raw.trim().replace(/\/+$/, "");
  if (trimmed === "") {
    return DEFAULT_CONSOLE_BASE;
  }
  if (/^https?:\/\//i.test(trimmed)) {
    return trimmed;
  }
  if (/^[A-Za-z0-9.-]+(?::\d+)?$/.test(trimmed)) {
    return `https://${trimmed}`;
  }
  return DEFAULT_CONSOLE_BASE;
}

/**
 * Builds every copyable console value for one Feishu app. `externalUrl` is the
 * workspace External URL as configured; an invalid one yields no URL rules and
 * no test links, so the page can warn instead of handing out values Feishu
 * will reject.
 */
export function buildFeishuLinkPreviewSetup(
  externalUrl: string,
  appId: string,
  baseDomain: string
): FeishuLinkPreviewSetup {
  const parsed = parseExternalUrl(externalUrl);
  const externalBase = parsed ? `${parsed.origin}${basePathOf(parsed)}` : "";
  const host = parsed ? parsed.host.toLowerCase() : "";
  const basePath = parsed ? basePathOf(parsed) : "";
  const urlRules = parsed
    ? [
        `${host}${basePath}/data-quality/issues/**`,
        `${host}${basePath}/reports/**`,
      ]
    : [];
  const consoleBase = consoleBaseOf(baseDomain);
  const app = appId.trim();
  const appList = `${consoleBase}/app`;
  const appUrl = app === "" ? appList : `${appList}/${app}`;
  const appPage = (path: string) => (app === "" ? appList : `${appUrl}${path}`);

  return {
    externalUrlValid: parsed !== null,
    externalBase,
    host,
    basePath,
    urlRules,
    redirectUrl: parsed ? `${externalBase}/oauth/callback` : "",
    callbackEvent: "url.preview.get",
    scope: "im:url_preview.update",
    consoleBase,
    appUrl,
    links: {
      appList,
      app: appUrl,
      capability: appPage("/capability"),
      linkPreview: appPage("/unify-url-preview"),
      callbacks: appPage("/event?tab=callback"),
      scopes: appPage("/auth"),
      security: appPage("/safe"),
      versions: appPage("/version"),
    },
  };
}
