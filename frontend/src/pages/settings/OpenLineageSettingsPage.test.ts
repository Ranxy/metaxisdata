import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { Select, SelectTrigger } from "@/components/ui/select";
import { notify } from "@/lib/notify";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { State } from "@/types/proto-es/v1/common_pb";
import { InstanceSchema } from "@/types/proto-es/v1/instance_service_pb";
import {
  type APIKey,
  APIKeySchema,
  type NamespaceMapping,
  NamespaceMappingSchema,
} from "@/types/proto-es/v1/openlineage_service_pb";
import { WorkspaceProfileSettingSchema } from "@/types/proto-es/v1/setting_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import OpenLineageSettingsPage from "./OpenLineageSettingsPage.vue";

const mocks = vi.hoisted(() => ({
  listNamespaceMappings: vi.fn(),
  createNamespaceMapping: vi.fn(),
  updateNamespaceMapping: vi.fn(),
  deleteNamespaceMapping: vi.fn(),
  listAPIKeys: vi.fn(),
  createAPIKey: vi.fn(),
  revokeAPIKey: vi.fn(),
  getWorkspaceProfileSetting: vi.fn(),
  listAllInstances: vi.fn(),
}));

vi.mock("@/api/openlineage", () => ({
  createAPIKey: mocks.createAPIKey,
  createNamespaceMapping: mocks.createNamespaceMapping,
  deleteNamespaceMapping: mocks.deleteNamespaceMapping,
  listAPIKeys: mocks.listAPIKeys,
  listNamespaceMappings: mocks.listNamespaceMappings,
  revokeAPIKey: mocks.revokeAPIKey,
  updateNamespaceMapping: mocks.updateNamespaceMapping,
}));

vi.mock("@/api/setting", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/setting")>();
  return {
    ...actual,
    getWorkspaceProfileSetting: mocks.getWorkspaceProfileSetting,
  };
});

vi.mock("@/api/instance", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/instance")>();
  return {
    ...actual,
    listAllInstances: mocks.listAllInstances,
  };
});

vi.mock("@/lib/notify", () => ({
  notify: {
    success: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
    info: vi.fn(),
  },
}));

const ALL_PERMISSIONS = [
  "metaxisdata.openlineage.namespaceMappings.list",
  "metaxisdata.openlineage.namespaceMappings.create",
  "metaxisdata.openlineage.namespaceMappings.update",
  "metaxisdata.openlineage.namespaceMappings.delete",
  "metaxisdata.openlineage.apiKeys.list",
  "metaxisdata.openlineage.apiKeys.create",
  "metaxisdata.openlineage.apiKeys.delete",
];

const LIST_ONLY = [
  "metaxisdata.openlineage.namespaceMappings.list",
  "metaxisdata.openlineage.apiKeys.list",
];

function mapping(
  id: string,
  namespace: string,
  instanceResourceId: string,
  databaseName = ""
): NamespaceMapping {
  return create(NamespaceMappingSchema, {
    name: `openlineage/namespaceMappings/${id}`,
    namespace,
    instanceResourceId,
    databaseName,
  });
}

function defaultMappings(): NamespaceMapping[] {
  return [
    mapping("1", "airflow-prod", "clickhouse-dev-1", "analytics"),
    mapping("2", "airflow-staging", "mysql-dev-1"),
  ];
}

function apiKey(
  id: string,
  description: string,
  options: { revoked?: boolean; scope?: string } = {}
): APIKey {
  return create(APIKeySchema, {
    name: `openlineage/apiKeys/${id}`,
    maskedKey: `ol_${id}${"*".repeat(40)}tail`,
    description,
    createdBy: "admin@example.com",
    createdAt: timestampFromDate(new Date("2026-09-26T12:39:57Z")),
    scopeNamespace: options.scope ?? "",
    revokedAt: options.revoked
      ? timestampFromDate(new Date("2026-10-02T03:04:05Z"))
      : undefined,
  });
}

function defaultKeys(): APIKey[] {
  return [
    apiKey("201", "Airflow production"),
    apiKey("202", "Nightly rebuild", { revoked: true, scope: "default" }),
  ];
}

function defaultInstances() {
  return [
    create(InstanceSchema, {
      name: "instances/clickhouse-dev-1",
      title: "local_clickhouse",
      state: State.ACTIVE,
    }),
    create(InstanceSchema, {
      name: "instances/mysql-dev-1",
      title: "localmysql",
      state: State.ACTIVE,
    }),
  ];
}

let current: VueWrapper | undefined;
let clipboardWrite: ReturnType<typeof vi.fn>;
let consoleError: ReturnType<typeof vi.spyOn>;

async function mountPage(permissions = ALL_PERMISSIONS) {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, { permissions });
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div />" } }],
  });
  await router.push("/settings/openlineage");
  await router.isReady();
  current = mount(OpenLineageSettingsPage, {
    global: { plugins: [i18n, pinia, router] },
    attachTo: document.body,
  });
  await flushPromises();
  return current;
}

function buttonsByText(
  text: string,
  root: ParentNode = document
): HTMLButtonElement[] {
  return Array.from(root.querySelectorAll("button")).filter(
    (button) => button.textContent?.trim() === text
  );
}

/** Row actions are icon-only; their accessible name comes from aria-label. */
function actionButtons(label: string): HTMLButtonElement[] {
  return Array.from(
    document.querySelectorAll<HTMLButtonElement>(
      `button[aria-label="${label}"]`
    )
  );
}

function dialogElement(): HTMLElement {
  const dialog = document.querySelector('[role="dialog"]');
  if (!(dialog instanceof HTMLElement)) {
    throw new Error("dialog not open");
  }
  return dialog;
}

function dialogButtonsByText(text: string): HTMLButtonElement[] {
  return buttonsByText(text, dialogElement());
}

function inputByLabel(label: string): HTMLInputElement | null {
  const field = Array.from(document.querySelectorAll("label")).find(
    (element) =>
      element.getAttribute("for") &&
      element.textContent?.trim().startsWith(label)
  );
  const id = field?.getAttribute("for");
  return id ? (document.getElementById(id) as HTMLInputElement | null) : null;
}

async function setInput(input: HTMLInputElement | null, value: string) {
  if (!input) {
    throw new Error("input not found");
  }
  input.value = value;
  input.dispatchEvent(new Event("input", { bubbles: true }));
  await flushPromises();
}

async function chooseSelect(
  wrapper: VueWrapper,
  triggerId: string,
  value: string
) {
  const select = wrapper
    .findAllComponents(Select)
    .find((candidate) =>
      candidate
        .findAllComponents(SelectTrigger)
        .some((trigger) => trigger.attributes("id") === triggerId)
    );
  select?.vm.$emit("update:modelValue", value);
  await flushPromises();
}

beforeEach(() => {
  localStorage.clear();
  vi.clearAllMocks();
  mocks.listNamespaceMappings.mockResolvedValue({
    mappings: defaultMappings(),
  });
  mocks.listAPIKeys.mockResolvedValue({ apiKeys: defaultKeys() });
  mocks.listAllInstances.mockResolvedValue(defaultInstances());
  mocks.getWorkspaceProfileSetting.mockResolvedValue(
    create(WorkspaceProfileSettingSchema, {
      externalUrl: "https://metaxisdata.example.com",
    })
  );
  mocks.createNamespaceMapping.mockImplementation(async (input) =>
    mapping("99", input.namespace, input.instanceResourceId, input.databaseName)
  );
  mocks.updateNamespaceMapping.mockImplementation(async (_name, input) =>
    mapping("1", input.namespace, input.instanceResourceId, input.databaseName)
  );
  mocks.deleteNamespaceMapping.mockResolvedValue({});
  mocks.createAPIKey.mockResolvedValue({ key: "ol_new_secret_key_value" });
  mocks.revokeAPIKey.mockResolvedValue({});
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

describe("OpenLineageSettingsPage", () => {
  it("gates every write action on its own OpenLineage permission and explains read-only", async () => {
    await mountPage(LIST_ONLY);

    expect(document.body.textContent).toContain("airflow-prod");
    expect(document.body.textContent).toContain("Airflow production");
    expect(document.body.textContent).toContain(
      "You can view ingestion settings, but you do not have permission to change mappings or API keys."
    );
    expect(buttonsByText("Add Mapping")).toHaveLength(0);
    expect(buttonsByText("Create API Key")).toHaveLength(0);
    expect(actionButtons("Edit")).toHaveLength(0);
    expect(actionButtons("Delete")).toHaveLength(0);
    expect(actionButtons("Revoke API Key")).toHaveLength(0);
    // No empty Actions column or action slot either.
    const headers = Array.from(document.querySelectorAll("thead th")).map(
      (th) => th.textContent?.trim()
    );
    expect(headers).not.toContain("Actions");
  });

  it("keeps only the actions a partial role can use", async () => {
    await mountPage([
      "metaxisdata.openlineage.namespaceMappings.list",
      "metaxisdata.openlineage.namespaceMappings.create",
      "metaxisdata.openlineage.apiKeys.list",
    ]);

    expect(buttonsByText("Add Mapping")).toHaveLength(1);
    expect(buttonsByText("Create API Key")).toHaveLength(0);
    expect(actionButtons("Edit")).toHaveLength(0);
    expect(actionButtons("Delete")).toHaveLength(0);
    expect(actionButtons("Revoke API Key")).toHaveLength(0);
    expect(document.body.textContent).not.toContain(
      "You can view ingestion settings"
    );
  });

  it("shows one no-access message instead of empty cards when neither list may be read", async () => {
    await mountPage([]);

    expect(document.body.textContent).toContain(
      "You do not have permission to view or manage namespace mappings and API keys."
    );
    expect(document.body.textContent).not.toContain("Namespace Mappings");
    expect(document.body.textContent).not.toContain("API Keys");
    expect(mocks.listNamespaceMappings).not.toHaveBeenCalled();
    expect(mocks.listAPIKeys).not.toHaveBeenCalled();
  });

  it("renders a per-card load failure with retry instead of an empty state", async () => {
    mocks.listNamespaceMappings.mockRejectedValueOnce(
      new ConnectError("unavailable", Code.Unavailable)
    );
    mocks.listAPIKeys.mockRejectedValueOnce(
      new ConnectError("unavailable", Code.Unavailable)
    );
    await mountPage();

    expect(document.body.textContent).toContain(
      "Failed to load namespace mappings"
    );
    expect(document.body.textContent).toContain("Failed to load API keys");
    expect(document.body.textContent).not.toContain(
      "No namespace mappings configured"
    );
    expect(document.body.textContent).not.toContain("No API keys created");
    expect(notify.error).not.toHaveBeenCalled();
    expect(buttonsByText("Retry")).toHaveLength(2);

    mocks.listNamespaceMappings.mockResolvedValueOnce({
      mappings: defaultMappings(),
    });
    buttonsByText("Retry")[0]?.click();
    await flushPromises();

    expect(document.body.textContent).toContain("airflow-prod");
    expect(document.body.textContent).not.toContain(
      "Failed to load namespace mappings"
    );
    expect(document.body.textContent).toContain("Failed to load API keys");
  });

  it("creates a mapping from the form and confirms it with a toast", async () => {
    const wrapper = await mountPage();

    buttonsByText("Add Mapping")[0]?.click();
    await flushPromises();
    const dialog = dialogElement();
    expect(dialog.textContent).toContain("Add Mapping");
    expect(dialog.textContent).toContain(
      "Map OpenLineage namespaces to internal instances and databases"
    );

    await setInput(inputByLabel("Namespace"), "airflow-prod");
    await chooseSelect(wrapper, "mapping-instance", "clickhouse-dev-1");
    const save = dialogButtonsByText("Save")[0];
    // Enter in the namespace field submits through the form: the button lives
    // outside the form (pinned footer) but is associated with it.
    expect(save?.getAttribute("type")).toBe("submit");
    expect(save?.getAttribute("form")).toBe("mapping-form");
    expect(save?.disabled).toBe(false);

    document
      .querySelector("#mapping-form")
      ?.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await flushPromises();
    await flushPromises();

    expect(mocks.createNamespaceMapping).toHaveBeenCalledTimes(1);
    expect(mocks.createNamespaceMapping).toHaveBeenCalledWith({
      namespace: "airflow-prod",
      instanceResourceId: "clickhouse-dev-1",
      databaseName: "",
    });
    expect(notify.success).toHaveBeenCalledWith("Namespace mapping added");
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });

  it("edits a mapping and confirms the update with a toast", async () => {
    await mountPage();

    actionButtons("Edit")[0]?.click();
    await flushPromises();
    const dialog = dialogElement();
    expect(dialog.textContent).toContain("Edit Mapping");
    expect(inputByLabel("Namespace")?.value).toBe("airflow-prod");

    await setInput(inputByLabel("Namespace"), "airflow-prod-v2");
    dialogButtonsByText("Save")[0]?.click();
    await flushPromises();
    await flushPromises();

    expect(mocks.updateNamespaceMapping).toHaveBeenCalledTimes(1);
    const [name, payload] = mocks.updateNamespaceMapping.mock.calls[0] as [
      string,
      { namespace: string; instanceResourceId: string; databaseName: string },
    ];
    expect(name).toBe("openlineage/namespaceMappings/1");
    expect(payload.namespace).toBe("airflow-prod-v2");
    expect(payload.instanceResourceId).toBe("clickhouse-dev-1");
    expect(notify.success).toHaveBeenCalledWith("Namespace mapping updated");
  });

  it("deletes a mapping through the shared confirmation dialog", async () => {
    await mountPage();

    actionButtons("Delete")[0]?.click();
    await flushPromises();
    const dialog = dialogElement();
    expect(dialog.textContent).toContain("Delete Mapping");
    expect(dialog.textContent).toContain(
      "Are you sure you want to delete this namespace mapping?"
    );
    expect(dialog.textContent).toContain("airflow-prod");

    dialogButtonsByText("Delete")[0]?.click();
    await flushPromises();

    expect(mocks.deleteNamespaceMapping).toHaveBeenCalledTimes(1);
    expect(mocks.deleteNamespaceMapping).toHaveBeenCalledWith(
      "openlineage/namespaceMappings/1"
    );
    expect(notify.success).toHaveBeenCalledWith("Namespace mapping deleted");
  });

  it("creates an API key, labels the result, and copies the key with matching icon and label", async () => {
    await mountPage();

    buttonsByText("Create API Key")[0]?.click();
    await flushPromises();
    let dialog = dialogElement();
    expect(dialog.textContent).toContain("Create API Key");
    expect(dialog.textContent).toContain(
      "Manage API keys for OpenLineage event ingestion"
    );
    const create = dialogButtonsByText("Create")[0];
    expect(create?.getAttribute("type")).toBe("submit");
    expect(create?.getAttribute("form")).toBe("api-key-form");
    expect(create?.disabled).toBe(true);

    await setInput(inputByLabel("Description"), "Airflow production");
    expect(dialogButtonsByText("Create")[0]?.disabled).toBe(false);
    document
      .querySelector("#api-key-form")
      ?.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await flushPromises();
    await flushPromises();

    expect(mocks.createAPIKey).toHaveBeenCalledWith("Airflow production", "");
    dialog = dialogElement();
    expect(dialog.textContent).toContain("API key created");
    expect(dialog.textContent).toContain(
      "API key created successfully. Copy the key now — it will not be shown again."
    );
    expect(dialog.textContent).toContain("API Key");
    expect(dialog.textContent).toContain("ol_new_secret_key_value");
    // "Confirm" is gone: creating uses Create, dismissing uses Close.
    expect(dialogButtonsByText("Confirm")).toHaveLength(0);

    const copy = dialogButtonsByText("Copy")[0];
    copy?.click();
    await flushPromises();
    expect(clipboardWrite).toHaveBeenCalledWith("ol_new_secret_key_value");
    const copied = dialogButtonsByText("Copied!")[0];
    expect(copied).toBeDefined();
    expect(copied?.querySelector("svg")?.getAttribute("class")).toContain(
      "lucide-check"
    );

    dialogButtonsByText("Close")[0]?.click();
    await flushPromises();
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });

  it("revokes a key through the shared confirmation dialog and toasts the success", async () => {
    await mountPage();

    // A revoked key keeps the row aligned but has no revoke action.
    expect(actionButtons("Revoke API Key")).toHaveLength(1);
    const revokedRow = Array.from(document.querySelectorAll("li")).find((row) =>
      row.textContent?.includes("Nightly rebuild")
    );
    expect(revokedRow?.textContent).toContain("Revoked");
    expect(
      revokedRow?.querySelector('[title="This key is already revoked"]')
    ).toBeDefined();
    // The description keeps its full text available on hover.
    const description = Array.from(
      document.querySelectorAll("li span.truncate")
    ).find((span) => span.textContent?.includes("Nightly rebuild"));
    expect(description?.getAttribute("title")).toBe("Nightly rebuild");

    actionButtons("Revoke API Key")[0]?.click();
    await flushPromises();
    const dialog = dialogElement();
    expect(dialog.textContent).toContain("Revoke API Key");
    expect(dialog.textContent).toContain(
      "Are you sure you want to revoke this API key? This action cannot be undone."
    );
    expect(dialog.textContent).toContain("Airflow production");

    dialogButtonsByText("Revoke API Key")[0]?.click();
    await flushPromises();

    expect(mocks.revokeAPIKey).toHaveBeenCalledTimes(1);
    expect(mocks.revokeAPIKey).toHaveBeenCalledWith("openlineage/apiKeys/201");
    // The action verb is not the success message; the key names the outcome.
    expect(notify.success).toHaveBeenCalledWith("API key revoked");
    expect(notify.success).not.toHaveBeenCalledWith("Revoke API Key");
  });

  it("copies the endpoint and curl snippet and confirms both, including the icon-only button", async () => {
    await mountPage();

    const endpointCopy = buttonsByText("Copy")[0];
    endpointCopy?.click();
    await flushPromises();
    expect(clipboardWrite).toHaveBeenCalledWith(
      "https://metaxisdata.example.com/api/v1/lineage"
    );
    expect(buttonsByText("Copied!")).toHaveLength(1);
    expect(document.querySelector('button[title="Copied!"]')).toBeNull();

    // The icon-only curl button confirms through its accessible name (title),
    // which a screen reader or a phone has no other way to learn.
    document.querySelector<HTMLButtonElement>('button[title="Copy"]')?.click();
    await flushPromises();
    expect(clipboardWrite).toHaveBeenLastCalledWith(
      expect.stringContaining("curl -X POST")
    );
    expect(document.querySelector('button[title="Copied!"]')).not.toBeNull();
    expect(buttonsByText("Copy")).toHaveLength(1);
  });

  it("reports a clipboard failure instead of throwing", async () => {
    clipboardWrite.mockRejectedValueOnce(
      new DOMException("Write permission denied", "NotAllowedError")
    );
    await mountPage();

    buttonsByText("Copy")[0]?.click();
    await flushPromises();

    expect(notify.error).toHaveBeenCalledWith(
      "Could not copy to the clipboard."
    );
    expect(buttonsByText("Copied!")).toHaveLength(0);
    expect(buttonsByText("Copy")).toHaveLength(1);
  });

  it("explains an origin-based endpoint when no external URL is configured", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {})
    );
    await mountPage();

    expect(document.body.textContent).toContain(
      "No external URL is configured, so this address follows the browser origin."
    );
    expect(
      document.querySelector('a[href="/settings/general"]')?.textContent?.trim()
    ).toBe("Configure it");
  });
});
