import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { Select, SelectTrigger } from "@/components/ui/select";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { QualityIssueSchema } from "@/types/proto-es/v1/data_quality_service_pb";
import {
  FeishuIdentityProviderConfigSchema,
  FeishuLinkPreviewStatusSchema,
  IdentityProviderConfigSchema,
  IdentityProviderSchema,
  IdentityProviderType,
} from "@/types/proto-es/v1/identity_provider_service_pb";
import { ReportSchema } from "@/types/proto-es/v1/report_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import FeishuLinkPreviewSettingsPage from "./FeishuLinkPreviewSettingsPage.vue";

const mocks = vi.hoisted(() => ({
  listIdentityProviders: vi.fn(),
  updateIdentityProvider: vi.fn(),
  getFeishuLinkPreviewStatus: vi.fn(),
  getWorkspaceProfileSetting: vi.fn(),
  listQualityIssues: vi.fn(),
  listReports: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));

vi.mock("@/api/identity-provider", () => ({
  listIdentityProviders: mocks.listIdentityProviders,
  updateIdentityProvider: mocks.updateIdentityProvider,
  getFeishuLinkPreviewStatus: mocks.getFeishuLinkPreviewStatus,
  identityProviderId: (name: string) =>
    name.startsWith("idps/") ? name.slice("idps/".length) : name,
}));
vi.mock("@/api/setting", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/setting")>()),
  getWorkspaceProfileSetting: mocks.getWorkspaceProfileSetting,
}));
vi.mock("@/api/data-quality", () => ({
  listQualityIssues: mocks.listQualityIssues,
}));
vi.mock("@/api/report", () => ({
  listReports: mocks.listReports,
}));
vi.mock("@/lib/notify", () => ({
  notify: {
    success: mocks.success,
    error: mocks.error,
    warning: vi.fn(),
    info: vi.fn(),
  },
}));

const ALL_PERMISSIONS = [
  "metaxisdata.identityProviders.list",
  "metaxisdata.identityProviders.get",
  "metaxisdata.identityProviders.update",
  "metaxisdata.dataQuality.issues.list",
  "metaxisdata.dataQuality.issues.get",
  "metaxisdata.reports.read",
];

function feishuProvider(
  options: {
    name?: string;
    title?: string;
    appId?: string;
    baseDomain?: string;
    linkPreviewEnabled?: boolean;
  } = {}
) {
  return create(IdentityProviderSchema, {
    name: options.name ?? "idps/feishu-login",
    title: options.title ?? "Feishu login",
    type: IdentityProviderType.FEISHU,
    config: create(IdentityProviderConfigSchema, {
      config: {
        case: "feishuConfig",
        value: create(FeishuIdentityProviderConfigSchema, {
          appId: options.appId ?? "cli_123",
          oauthDomain: "https://accounts.feishu.cn",
          baseDomain: options.baseDomain ?? "",
          scopes: ["contact:user.email:readonly"],
          linkPreviewEnabled: options.linkPreviewEnabled ?? false,
        }),
      },
    }),
  });
}

function connectedStatus() {
  return create(FeishuLinkPreviewStatusSchema, {
    name: "idps/feishu-login",
    connected: true,
    connectionTime: timestampFromDate(new Date("2026-12-25T10:00:00Z")),
    lastPreviewTime: timestampFromDate(new Date("2026-12-25T11:00:00Z")),
    lastPreviewResult: "ok",
    lastPreviewKind: "issue",
  });
}

function buttonsByText(text: string): HTMLButtonElement[] {
  return [...document.querySelectorAll<HTMLButtonElement>("button")].filter(
    (button) => button.textContent?.trim() === text
  );
}

/** The copy button beside the code block carrying `value`. */
function copyButtonFor(value: string): HTMLButtonElement | undefined {
  const code = [...document.querySelectorAll("code")].find(
    (element) => element.textContent?.trim() === value
  );
  return (
    code?.parentElement?.querySelector<HTMLButtonElement>("button") ?? undefined
  );
}

let current: VueWrapper | undefined;
let clipboardWrite: ReturnType<typeof vi.fn>;
let consoleError: ReturnType<typeof vi.spyOn>;

async function mountPage(permissions = ALL_PERMISSIONS) {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    permissions,
  });
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div />" } }],
  });
  await router.push("/settings/feishu-link-preview");
  await router.isReady();
  current = mount(FeishuLinkPreviewSettingsPage, {
    global: { plugins: [i18n, pinia, router] },
    attachTo: document.body,
  });
  await flushPromises();
  return current;
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.getWorkspaceProfileSetting.mockResolvedValue({
    externalUrl: "https://metaxis.example.com",
  });
  mocks.listIdentityProviders.mockResolvedValue([feishuProvider()]);
  mocks.getFeishuLinkPreviewStatus.mockResolvedValue(connectedStatus());
  mocks.listQualityIssues.mockResolvedValue({ items: [], nextPageToken: "" });
  mocks.listReports.mockResolvedValue({ items: [], nextPageToken: "" });
  mocks.updateIdentityProvider.mockImplementation(
    async (provider: unknown) => provider
  );
  clipboardWrite = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", {
    value: { writeText: clipboardWrite },
    configurable: true,
  });
  consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  current?.unmount();
  current = undefined;
  consoleError.mockRestore();
  document.body.innerHTML = "";
});

describe("FeishuLinkPreviewSettingsPage", () => {
  it("explains a missing Feishu provider instead of showing a guide", async () => {
    mocks.listIdentityProviders.mockResolvedValue([
      create(IdentityProviderSchema, {
        name: "idps/acme-sso",
        title: "Acme SSO",
        type: IdentityProviderType.OAUTH2,
      }),
    ]);
    await mountPage();

    expect(document.body.textContent).toContain(
      "No Feishu identity provider yet"
    );
    expect(document.body.textContent).toContain(
      "Link previews need a Feishu self-built app configured as a Feishu identity provider."
    );
    const action = document.querySelector<HTMLAnchorElement>(
      'a[href="/settings/identity-providers"]'
    );
    expect(action?.textContent?.trim()).toBe("Go to Identity providers");
    expect(document.body.textContent).not.toContain(
      "Connect your own Feishu app"
    );
    expect(mocks.getFeishuLinkPreviewStatus).not.toHaveBeenCalled();
    expect(mocks.listQualityIssues).not.toHaveBeenCalled();
    expect(mocks.listReports).not.toHaveBeenCalled();
  });

  it("shows the selected provider and copies an exact URL rule from the guide", async () => {
    await mountPage();

    expect(document.body.textContent).toContain("Feishu login");
    expect(document.body.textContent).toContain("App ID: cli_123");
    expect(document.body.textContent).toContain("Connect your own Feishu app");
    expect(document.body.textContent).toContain(
      "metaxis.example.com/data-quality/issues/**"
    );
    expect(document.body.textContent).toContain(
      "metaxis.example.com/reports/**"
    );
    expect(document.body.textContent).toContain(
      "https://metaxis.example.com/oauth/callback"
    );
    expect(document.body.textContent).toContain("url.preview.get");
    expect(document.body.textContent).toContain("im:url_preview.update");

    // Console links open the operator's own Feishu console in a new tab.
    const capability = document.querySelector<HTMLAnchorElement>(
      'a[href="https://open.feishu.cn/app/cli_123/capability"]'
    );
    expect(capability?.getAttribute("target")).toBe("_blank");
    expect(capability?.getAttribute("rel")).toBe("noopener noreferrer");

    copyButtonFor("metaxis.example.com/data-quality/issues/**")?.click();
    await flushPromises();
    expect(clipboardWrite).toHaveBeenCalledWith(
      "metaxis.example.com/data-quality/issues/**"
    );
    expect(
      copyButtonFor(
        "metaxis.example.com/data-quality/issues/**"
      )?.textContent?.trim()
    ).toBe("Copied!");

    copyButtonFor("metaxis.example.com/reports/**")?.click();
    await flushPromises();
    expect(clipboardWrite).toHaveBeenLastCalledWith(
      "metaxis.example.com/reports/**"
    );
  });

  it("enables Link previews with the full config, an empty secret and the config mask", async () => {
    let enabled = false;
    mocks.listIdentityProviders.mockImplementation(async () => [
      feishuProvider({ linkPreviewEnabled: enabled }),
    ]);
    mocks.updateIdentityProvider.mockImplementation(
      async (provider: {
        config?: { config?: { value?: { linkPreviewEnabled?: boolean } } };
      }) => {
        enabled = provider.config?.config?.value?.linkPreviewEnabled ?? false;
        return provider;
      }
    );
    await mountPage();

    const toggle = document.querySelector<HTMLElement>(
      "#feishu-link-preview-enabled"
    );
    expect(toggle?.getAttribute("aria-checked")).toBe("false");
    toggle?.click();
    await flushPromises();

    expect(mocks.updateIdentityProvider).toHaveBeenCalledTimes(1);
    const [provider, mask] = mocks.updateIdentityProvider.mock.calls[0] as [
      {
        name: string;
        title: string;
        config?: {
          config?: { case?: string; value?: Record<string, unknown> };
        };
      },
      string[],
    ];
    expect(provider.name).toBe("idps/feishu-login");
    expect(provider.title).toBe("Feishu login");
    expect(provider.config?.config?.case).toBe("feishuConfig");
    expect(provider.config?.config?.value).toMatchObject({
      appId: "cli_123",
      appSecret: "",
      oauthDomain: "https://accounts.feishu.cn",
      baseDomain: "",
      scopes: ["contact:user.email:readonly"],
      linkPreviewEnabled: true,
    });
    expect(mask).toEqual(["config"]);
    expect(mocks.success).toHaveBeenCalledWith("Link previews enabled");
    // The list and status reload, so the switch reflects the stored value.
    expect(mocks.listIdentityProviders).toHaveBeenCalledTimes(2);
    expect(mocks.getFeishuLinkPreviewStatus).toHaveBeenCalledTimes(2);
    expect(
      document
        .querySelector("#feishu-link-preview-enabled")
        ?.getAttribute("aria-checked")
    ).toBe("true");
  });

  it("shows the connection state and last preview and refreshes on demand", async () => {
    mocks.getFeishuLinkPreviewStatus
      .mockResolvedValueOnce(connectedStatus())
      .mockResolvedValueOnce(
        create(FeishuLinkPreviewStatusSchema, {
          name: "idps/feishu-login",
          connected: false,
          connectionError: "handshake failed",
        })
      );
    await mountPage();

    expect(document.body.textContent).toContain("Connection status");
    expect(document.body.textContent).toContain("Preview connection");
    expect(document.body.textContent).toContain("Connected");
    expect(document.body.textContent).toContain("Resolved");
    expect(document.body.textContent).toContain("Issue");
    expect(document.body.textContent).toContain(
      "Status is from this server process and resets on restart."
    );

    buttonsByText("Refresh status")[0]?.click();
    await flushPromises();

    expect(mocks.getFeishuLinkPreviewStatus).toHaveBeenCalledTimes(2);
    expect(mocks.getFeishuLinkPreviewStatus).toHaveBeenLastCalledWith(
      "idps/feishu-login"
    );
    expect(document.body.textContent).toContain("Not connected");
    expect(document.body.textContent).toContain(
      "Connection error: handshake failed"
    );
  });

  it("copies the absolute latest issue and report links", async () => {
    mocks.listQualityIssues.mockResolvedValue({
      items: [
        create(QualityIssueSchema, {
          name: "workspaces/ws/qualityIssues/7",
        }),
      ],
      nextPageToken: "",
    });
    mocks.listReports.mockResolvedValue({
      items: [
        create(ReportSchema, {
          name: "workspaces/ws/reports/r1",
          title: "Weekly report",
        }),
      ],
      nextPageToken: "",
    });
    await mountPage();

    expect(document.body.textContent).toContain("Verify the setup");
    const issueLink =
      "https://metaxis.example.com/data-quality/issues/workspaces/ws/qualityIssues/7";
    const reportLink = "https://metaxis.example.com/reports/ws/r1";
    expect(document.body.textContent).toContain(issueLink);
    expect(document.body.textContent).toContain(reportLink);

    copyButtonFor(issueLink)?.click();
    await flushPromises();
    expect(clipboardWrite).toHaveBeenCalledWith(issueLink);
    expect(copyButtonFor(issueLink)?.textContent?.trim()).toBe("Copied!");

    copyButtonFor(reportLink)?.click();
    await flushPromises();
    expect(clipboardWrite).toHaveBeenLastCalledWith(reportLink);
    expect(copyButtonFor(reportLink)?.textContent?.trim()).toBe("Copied!");
  });

  it("warns about an unusable external URL and still lets an enabled switch be turned off", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue({
      externalUrl: "http://localhost:8083",
    });
    mocks.listIdentityProviders.mockResolvedValue([
      feishuProvider({ linkPreviewEnabled: true }),
    ]);
    await mountPage();

    expect(document.body.textContent).toContain(
      "Link previews need a valid external URL."
    );
    expect(
      document.querySelector('a[href="/settings/general"]')?.textContent?.trim()
    ).toBe("Configure external URL");
    // No URL rules or test links can be handed out for an unusable External URL.
    expect(document.body.textContent).not.toContain("data-quality/issues/**");
    expect(document.body.textContent).not.toContain("Latest issue link");

    const toggle = document.querySelector<HTMLElement>(
      "#feishu-link-preview-enabled"
    );
    expect(toggle?.getAttribute("aria-checked")).toBe("true");
    expect(toggle?.hasAttribute("disabled")).toBe(false);
    toggle?.click();
    await flushPromises();

    expect(mocks.updateIdentityProvider).toHaveBeenCalledTimes(1);
    const [provider] = mocks.updateIdentityProvider.mock.calls[0] as [
      {
        config?: {
          config?: { value?: { linkPreviewEnabled?: boolean } };
        };
      },
    ];
    expect(provider.config?.config?.value?.linkPreviewEnabled).toBe(false);
    expect(mocks.success).toHaveBeenCalledWith("Link previews disabled");
  });

  it("links to issues and reports when there is nothing to preview", async () => {
    await mountPage();

    expect(document.body.textContent).toContain("No issues yet.");
    expect(document.body.textContent).toContain("No reports yet.");
    expect(
      document
        .querySelector('a[href="/data-quality/issues"]')
        ?.textContent?.trim()
    ).toBe("Open issues");
    expect(
      document.querySelector('a[href="/reports"]')?.textContent?.trim()
    ).toBe("Open reports");
  });

  it("hides unavailable test links without an error toast", async () => {
    mocks.listQualityIssues.mockRejectedValue(new Error("permission denied"));
    mocks.listReports.mockRejectedValue(new Error("permission denied"));
    await mountPage();

    expect(document.body.textContent).toContain("No issues yet.");
    expect(document.body.textContent).toContain("No reports yet.");
    expect(mocks.error).not.toHaveBeenCalled();
  });

  it("gates the switch, status and test links on their permissions", async () => {
    await mountPage(["metaxisdata.identityProviders.list"]);

    expect(document.body.textContent).toContain("Feishu login");
    expect(document.body.textContent).not.toContain("Connection status");
    expect(document.body.textContent).not.toContain("Latest issue link");
    expect(document.body.textContent).toContain(
      "You can view these settings, but you do not have permission to change link previews."
    );
    const toggle = document.querySelector<HTMLElement>(
      "#feishu-link-preview-enabled"
    );
    expect(toggle?.hasAttribute("disabled")).toBe(true);
    expect(mocks.getFeishuLinkPreviewStatus).not.toHaveBeenCalled();
    expect(mocks.listQualityIssues).not.toHaveBeenCalled();
    expect(mocks.listReports).not.toHaveBeenCalled();
  });

  it("switches the guide and status when another Feishu provider is selected", async () => {
    mocks.listIdentityProviders.mockResolvedValue([
      feishuProvider({
        name: "idps/feishu-a",
        title: "Feishu A",
        appId: "cli_a",
        baseDomain: "https://open.larksuite.com",
      }),
      feishuProvider({
        name: "idps/feishu-b",
        title: "Feishu B",
        appId: "cli_b",
      }),
    ]);
    const wrapper = await mountPage();

    expect(wrapper.find("#feishu-link-preview-provider").exists()).toBe(true);
    expect(document.body.textContent).toContain("Feishu A");
    expect(document.body.textContent).toContain("App ID: cli_a");
    expect(
      document.querySelector(
        'a[href="https://open.larksuite.com/app/cli_a/capability"]'
      )
    ).not.toBeNull();
    expect(mocks.getFeishuLinkPreviewStatus).toHaveBeenLastCalledWith(
      "idps/feishu-a"
    );

    const select = wrapper
      .findAllComponents(Select)
      .find((candidate) =>
        candidate
          .findAllComponents(SelectTrigger)
          .some(
            (trigger) =>
              trigger.attributes("id") === "feishu-link-preview-provider"
          )
      );
    select?.vm.$emit("update:modelValue", "idps/feishu-b");
    await flushPromises();

    expect(mocks.getFeishuLinkPreviewStatus).toHaveBeenLastCalledWith(
      "idps/feishu-b"
    );
    expect(document.body.textContent).toContain("App ID: cli_b");
    expect(
      document.querySelector(
        'a[href="https://open.feishu.cn/app/cli_b/capability"]'
      )
    ).not.toBeNull();
  });

  it("reports a refused enable and keeps the switch off", async () => {
    mocks.updateIdentityProvider.mockRejectedValueOnce(
      new Error(
        "Feishu link previews need a workspace external URL that Feishu can register"
      )
    );
    await mountPage();

    const toggle = document.querySelector<HTMLElement>(
      "#feishu-link-preview-enabled"
    );
    expect(toggle?.getAttribute("aria-checked")).toBe("false");
    toggle?.click();
    await flushPromises();

    expect(mocks.updateIdentityProvider).toHaveBeenCalledTimes(1);
    expect(mocks.success).not.toHaveBeenCalled();
    expect(mocks.error).toHaveBeenCalledTimes(1);
    expect(mocks.error.mock.calls[0]?.[0]).toContain(
      "Failed to save link previews"
    );
    expect(mocks.error.mock.calls[0]?.[0]).toContain(
      "workspace external URL that Feishu can register"
    );
    expect(
      document
        .querySelector("#feishu-link-preview-enabled")
        ?.getAttribute("aria-checked")
    ).toBe("false");
  });

  it("shows a status read failure without hiding the setup guide", async () => {
    mocks.getFeishuLinkPreviewStatus.mockRejectedValueOnce(
      new Error("status unavailable")
    );
    await mountPage();

    expect(document.body.textContent).toContain(
      "Failed to load link preview status: status unavailable"
    );
    expect(document.body.textContent).toContain("Connect your own Feishu app");
  });

  it("keeps the selected provider's answer when a slower earlier status response arrives", async () => {
    let resolveA!: (value: unknown) => void;
    let resolveB!: (value: unknown) => void;
    mocks.listIdentityProviders.mockResolvedValue([
      feishuProvider({
        name: "idps/feishu-a",
        title: "Feishu A",
        appId: "cli_a",
      }),
      feishuProvider({
        name: "idps/feishu-b",
        title: "Feishu B",
        appId: "cli_b",
      }),
    ]);
    mocks.getFeishuLinkPreviewStatus.mockImplementation((name: string) => {
      return new Promise((resolve) => {
        if (name === "idps/feishu-a") {
          resolveA = resolve;
        } else {
          resolveB = resolve;
        }
      });
    });
    const wrapper = await mountPage();

    const select = wrapper
      .findAllComponents(Select)
      .find((candidate) =>
        candidate
          .findAllComponents(SelectTrigger)
          .some(
            (trigger) =>
              trigger.attributes("id") === "feishu-link-preview-provider"
          )
      );
    select?.vm.$emit("update:modelValue", "idps/feishu-b");
    await flushPromises();

    resolveB(
      create(FeishuLinkPreviewStatusSchema, {
        name: "idps/feishu-b",
        connected: true,
        lastPreviewTime: timestampFromDate(new Date("2026-12-25T11:00:00Z")),
        lastPreviewResult: "ok",
        lastPreviewKind: "issue",
      })
    );
    await flushPromises();
    expect(document.body.textContent).toContain("Connected");
    expect(document.body.textContent).toContain("Resolved");

    // The slower answer for A must not replace B's card.
    resolveA(
      create(FeishuLinkPreviewStatusSchema, {
        name: "idps/feishu-a",
        connected: false,
        connectionError: "stale provider error",
      })
    );
    await flushPromises();

    expect(document.body.textContent).toContain("Connected");
    expect(document.body.textContent).not.toContain("stale provider error");
  });

  it("does not offer an Issue test link when the caller can list but cannot get issues", async () => {
    await mountPage(
      ALL_PERMISSIONS.filter(
        (permission) => permission !== "metaxisdata.dataQuality.issues.get"
      )
    );

    expect(document.body.textContent).toContain("Latest report link");
    expect(document.body.textContent).not.toContain("Latest issue link");
    expect(mocks.listQualityIssues).not.toHaveBeenCalled();
  });
});
