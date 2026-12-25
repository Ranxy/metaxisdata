import { describe, expect, it } from "vitest";
import { buildFeishuLinkPreviewSetup } from "@/utils/feishuLinkPreview";

const APP_ID = "cli_a1b2c3d4";

describe("buildFeishuLinkPreviewSetup", () => {
  it("derives the URL rules, redirect and console links from a valid External URL", () => {
    const setup = buildFeishuLinkPreviewSetup(
      "  https://metaxis.example.com  ",
      ` ${APP_ID} `,
      ""
    );

    expect(setup.externalUrlValid).toBe(true);
    expect(setup.externalBase).toBe("https://metaxis.example.com");
    expect(setup.host).toBe("metaxis.example.com");
    expect(setup.basePath).toBe("");
    expect(setup.urlRules).toEqual([
      "metaxis.example.com/data-quality/issues/**",
      "metaxis.example.com/reports/**",
    ]);
    expect(setup.redirectUrl).toBe(
      "https://metaxis.example.com/oauth/callback"
    );
    expect(setup.callbackEvent).toBe("url.preview.get");
    expect(setup.scope).toBe("im:url_preview.update");
    expect(setup.consoleBase).toBe("https://open.feishu.cn");
    expect(setup.appUrl).toBe("https://open.feishu.cn/app/cli_a1b2c3d4");
    expect(setup.links).toEqual({
      appList: "https://open.feishu.cn/app",
      app: "https://open.feishu.cn/app/cli_a1b2c3d4",
      capability: "https://open.feishu.cn/app/cli_a1b2c3d4/capability",
      linkPreview: "https://open.feishu.cn/app/cli_a1b2c3d4/unify-url-preview",
      callbacks: "https://open.feishu.cn/app/cli_a1b2c3d4/event?tab=callback",
      scopes: "https://open.feishu.cn/app/cli_a1b2c3d4/auth",
      security: "https://open.feishu.cn/app/cli_a1b2c3d4/safe",
      versions: "https://open.feishu.cn/app/cli_a1b2c3d4/version",
    });
  });

  it("keeps a base path and a non-default port in the host, rules and redirect", () => {
    const setup = buildFeishuLinkPreviewSetup(
      "https://metaxis.example.com:8443/portal/",
      APP_ID,
      ""
    );

    expect(setup.externalUrlValid).toBe(true);
    expect(setup.externalBase).toBe("https://metaxis.example.com:8443/portal");
    expect(setup.host).toBe("metaxis.example.com:8443");
    expect(setup.basePath).toBe("/portal");
    expect(setup.urlRules).toEqual([
      "metaxis.example.com:8443/portal/data-quality/issues/**",
      "metaxis.example.com:8443/portal/reports/**",
    ]);
    expect(setup.redirectUrl).toBe(
      "https://metaxis.example.com:8443/portal/oauth/callback"
    );
  });

  it("normalizes the host and drops the default HTTPS port", () => {
    const setup = buildFeishuLinkPreviewSetup(
      "https://Metaxis.Example.COM:443/",
      APP_ID,
      ""
    );

    expect(setup.externalBase).toBe("https://metaxis.example.com");
    expect(setup.host).toBe("metaxis.example.com");
    expect(setup.redirectUrl).toBe(
      "https://metaxis.example.com/oauth/callback"
    );
  });

  const INVALID_URLS: [string, string][] = [
    ["an empty value", ""],
    ["whitespace only", "   "],
    ["a URL without a scheme", "metaxis.example.com"],
    ["an HTTP URL", "http://metaxis.example.com"],
    ["localhost", "https://localhost"],
    ["a localhost subdomain", "https://preview.localhost"],
    ["an IPv4 address", "https://127.0.0.1"],
    ["an IPv6 address", "https://[::1]"],
    ["credentials", "https://user:pass@metaxis.example.com"],
    ["a password without a username", "https://:pass@metaxis.example.com"],
    ["a query string", "https://metaxis.example.com?debug=1"],
    ["a fragment", "https://metaxis.example.com#section"],
    ["a bare hostname", "https://intranet"],
    ["a parent path segment", "https://metaxis.example.com/a/../b"],
    [
      "an encoded parent path segment",
      "https://metaxis.example.com/a/%2e%2e/b",
    ],
    ["a trailing parent path segment", "https://metaxis.example.com/.."],
    ["a control character", "https://metaxis.example.com\n"],
  ];

  it.each(INVALID_URLS)(
    "refuses %s, so the page can warn instead of handing out rules Feishu rejects",
    (_label, externalUrl) => {
      const setup = buildFeishuLinkPreviewSetup(externalUrl, APP_ID, "");

      expect(setup.externalUrlValid).toBe(false);
      expect(setup.externalBase).toBe("");
      expect(setup.host).toBe("");
      expect(setup.basePath).toBe("");
      expect(setup.urlRules).toEqual([]);
      expect(setup.redirectUrl).toBe("");
      // The console links do not depend on the External URL.
      expect(setup.links.app).toBe("https://open.feishu.cn/app/cli_a1b2c3d4");
    }
  );

  it("uses the app list for every console page until an App ID is configured", () => {
    const setup = buildFeishuLinkPreviewSetup(
      "https://metaxis.example.com",
      "  ",
      ""
    );

    expect(setup.appUrl).toBe("https://open.feishu.cn/app");
    expect(setup.links).toEqual({
      appList: "https://open.feishu.cn/app",
      app: "https://open.feishu.cn/app",
      capability: "https://open.feishu.cn/app",
      linkPreview: "https://open.feishu.cn/app",
      callbacks: "https://open.feishu.cn/app",
      scopes: "https://open.feishu.cn/app",
      security: "https://open.feishu.cn/app",
      versions: "https://open.feishu.cn/app",
    });
  });

  it("uses a baseDomain override and strips its trailing slash", () => {
    const setup = buildFeishuLinkPreviewSetup(
      "https://metaxis.example.com",
      APP_ID,
      " https://open.larksuite.com/ "
    );

    expect(setup.consoleBase).toBe("https://open.larksuite.com");
    expect(setup.appUrl).toBe("https://open.larksuite.com/app/cli_a1b2c3d4");
    expect(setup.links.versions).toBe(
      "https://open.larksuite.com/app/cli_a1b2c3d4/version"
    );
  });

  it("never emits a relative console link for a bare or malformed baseDomain", () => {
    const bare = buildFeishuLinkPreviewSetup(
      "https://metaxis.example.com",
      APP_ID,
      "open.larksuite.com"
    );
    expect(bare.consoleBase).toBe("https://open.larksuite.com");
    expect(bare.links.app).toBe("https://open.larksuite.com/app/cli_a1b2c3d4");

    const malformed = buildFeishuLinkPreviewSetup(
      "https://metaxis.example.com",
      APP_ID,
      "not a host"
    );
    expect(malformed.consoleBase).toBe("https://open.feishu.cn");
    expect(malformed.links.app).toBe("https://open.feishu.cn/app/cli_a1b2c3d4");
  });
});
