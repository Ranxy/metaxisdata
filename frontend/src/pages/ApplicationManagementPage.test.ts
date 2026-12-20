import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import Dialog from "@/components/ui/dialog/Dialog.vue";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import ApplicationManagementPage from "./ApplicationManagementPage.vue";

const mocks = vi.hoisted(() => ({
  listApplications: vi.fn(),
  listApplicationAPIKeys: vi.fn(),
  createApplication: vi.fn(),
  createApplicationAPIKey: vi.fn(),
  revokeApplicationAPIKey: vi.fn(),
  updateApplication: vi.fn(),
  deleteApplication: vi.fn(),
}));

vi.mock("@/api/application", () => mocks);
vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
}));

import { notify } from "@/lib/notify";

const APPLICATION = {
  name: "applications/abc",
  applicationId: "abc",
  displayName: "customer",
  description: "",
  disabled: false,
  createdAt: { seconds: 1760000000n, nanos: 0 },
};

const KEY = {
  name: "applications/abc/apiKeys/1",
  maskedKey:
    "asql_d0ef996e****************************************************9f2b",
  description: "",
  lastUsedAt: undefined,
  statementAcceptedCount: 0,
  statementRejectedCount: 0,
};

function bodyButton(text: string): HTMLButtonElement | undefined {
  return Array.from(document.body.querySelectorAll("button")).find(
    (button) => button.textContent?.trim() === text
  ) as HTMLButtonElement | undefined;
}

function dialogButton(
  dialogText: string,
  buttonText: string
): HTMLButtonElement | undefined {
  const dialog = Array.from(
    document.body.querySelectorAll("[role=dialog]")
  ).find((candidate) => candidate.textContent?.includes(dialogText));
  return Array.from(dialog?.querySelectorAll("button") ?? []).find(
    (button) => button.textContent?.trim() === buttonText
  ) as HTMLButtonElement | undefined;
}

async function mountPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    permissions: [
      "metaxisdata.applications.list",
      "metaxisdata.applications.create",
      "metaxisdata.applications.update",
      "metaxisdata.applications.delete",
      "metaxisdata.applications.apiKeys.create",
    ],
  });
  const wrapper = mount(ApplicationManagementPage, {
    global: { plugins: [i18n, pinia] },
    attachTo: document.body,
  });
  await flushPromises();
  return wrapper;
}

describe("ApplicationManagementPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    i18n.global.locale.value = "en-US";
    mocks.listApplications.mockResolvedValue({
      applications: [APPLICATION],
      nextPageToken: "",
    });
    mocks.listApplicationAPIKeys.mockResolvedValue({ keys: [KEY] });
    mocks.createApplication.mockResolvedValue({ apiKey: "asql_secret_once" });
    mocks.createApplicationAPIKey.mockResolvedValue({
      apiKey: "asql_issued_once",
    });
    mocks.revokeApplicationAPIKey.mockResolvedValue({});
    mocks.updateApplication.mockResolvedValue({});
    mocks.deleteApplication.mockResolvedValue({});
  });

  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("labels the blank-form trigger and the create action differently, and copies the one-time key", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    const wrapper = await mountPage();

    expect(bodyButton("New application")).toBeDefined();
    bodyButton("New application")?.click();
    await flushPromises();
    await nextTick();

    const submit = bodyButton("Create application");
    expect(submit).toBeDefined();
    expect(submit?.disabled).toBe(true);
    expect(
      (document.getElementById("application-description") as HTMLInputElement)
        .placeholder
    ).toBe("Optional — what this application does");

    const name = document.getElementById(
      "application-name"
    ) as HTMLInputElement;
    expect(name.required).toBe(true);
    name.value = "orders";
    name.dispatchEvent(new Event("input"));
    await nextTick();
    await flushPromises();
    expect(bodyButton("Create application")?.disabled).toBe(false);

    // The form's submit event is what Enter and the submit button both run.
    document
      .getElementById("create-application-form")
      ?.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await flushPromises();
    await nextTick();

    expect(mocks.createApplication).toHaveBeenCalledWith(
      expect.objectContaining({ displayName: "orders" })
    );
    expect(
      document.querySelector('[data-testid="created-key"]')?.textContent
    ).toBe("asql_secret_once");

    bodyButton("Copy")?.click();
    await flushPromises();
    expect(writeText).toHaveBeenCalledWith("asql_secret_once");
    expect(bodyButton("Copied!")).toBeDefined();

    // Dismissing the dialog while the secret is shown asks first.
    const openDialog = wrapper
      .findAllComponents(Dialog)
      .find((dialog) => dialog.props("open") === true);
    openDialog?.vm.$emit("update:open", false);
    await flushPromises();
    await nextTick();
    expect(document.body.textContent).toContain("Close without copying?");
    expect(
      document.querySelector('[data-testid="created-key"]')
    ).not.toBeNull();

    dialogButton("Close without copying?", "Close without copying")?.click();
    await flushPromises();
    await nextTick();
    expect(document.querySelector('[data-testid="created-key"]')).toBeNull();
  });

  it("retries a failed key list, then asks before revoking a key and reports the result", async () => {
    mocks.listApplicationAPIKeys
      .mockRejectedValueOnce(
        new ConnectError("The server hit an internal error.", Code.Internal)
      )
      .mockResolvedValue({ keys: [KEY] });
    await mountPage();

    bodyButton("Keys")?.click();
    await flushPromises();
    await flushPromises();

    expect(document.body.textContent).toContain("Failed to load the keys.");
    expect(dialogButton("Failed to load the keys.", "Retry")).toBeDefined();
    expect(mocks.revokeApplicationAPIKey).not.toHaveBeenCalled();

    dialogButton("Failed to load the keys.", "Retry")?.click();
    await flushPromises();
    await flushPromises();

    expect(mocks.listApplicationAPIKeys).toHaveBeenCalledTimes(2);
    expect(document.body.textContent).toContain(KEY.maskedKey);

    dialogButton("Keys of customer", "Revoke")?.click();
    await flushPromises();
    await nextTick();

    // A revoke is a credential change with no undo: it waits for the confirm.
    expect(document.body.textContent).toContain("Revoke key");
    expect(mocks.revokeApplicationAPIKey).not.toHaveBeenCalled();

    dialogButton("Revoke key", "Revoke")?.click();
    await flushPromises();
    await flushPromises();

    expect(mocks.revokeApplicationAPIKey).toHaveBeenCalledWith(KEY.name);
    expect(notify.success).toHaveBeenCalledWith("Key revoked");
    expect(mocks.listApplicationAPIKeys).toHaveBeenCalledTimes(3);
  });

  it("asks before stopping an application and reports the stop", async () => {
    await mountPage();

    bodyButton("Stop")?.click();
    await flushPromises();
    await nextTick();

    expect(document.body.textContent).toContain("Stop application");
    expect(mocks.updateApplication).not.toHaveBeenCalled();

    dialogButton("Stop application", "Stop")?.click();
    await flushPromises();
    await flushPromises();

    expect(mocks.updateApplication).toHaveBeenCalledWith({
      name: APPLICATION.name,
      disabled: true,
    });
    expect(notify.success).toHaveBeenCalledWith("Application stopped");
  });

  it("offers a retry when the list fails and keeps the pager hidden", async () => {
    mocks.listApplications.mockRejectedValueOnce(
      new ConnectError("The server hit an internal error.", Code.Internal)
    );
    const wrapper = await mountPage();
    await flushPromises();

    expect(wrapper.text()).toContain("Failed to load the applications.");
    expect(wrapper.text()).not.toContain("Rows per page");

    const retry = wrapper
      .findAll("button")
      .find((button) => button.text() === "Retry");
    await retry?.trigger("click");
    await flushPromises();

    expect(mocks.listApplications).toHaveBeenCalledTimes(2);
    expect(wrapper.text()).toContain("customer");
  });
});
