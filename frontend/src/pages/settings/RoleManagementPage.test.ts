import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { PERMISSION_GROUPS } from "@/lib/permissions";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { RoleSchema } from "@/types/proto-es/v1/role_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import RoleManagementPage from "./RoleManagementPage.vue";

const mocks = vi.hoisted(() => ({
  listRoles: vi.fn(),
  createRole: vi.fn(),
  updateRole: vi.fn(),
  deleteRole: vi.fn(),
}));

vi.mock("@/api/role", () => ({
  listRoles: mocks.listRoles,
  createRole: mocks.createRole,
  updateRole: mocks.updateRole,
  deleteRole: mocks.deleteRole,
}));
vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
}));

const PERMISSIONS = [
  "metaxisdata.roles.list",
  "metaxisdata.roles.create",
  "metaxisdata.roles.update",
  "metaxisdata.roles.delete",
];

function role(
  name: string,
  title: string,
  predefined: boolean,
  permissions: string[]
) {
  return create(RoleSchema, {
    name,
    title,
    description: `${title} description`,
    predefined,
    permissions,
  });
}

function dialog(): HTMLElement | null {
  return document.body.querySelector<HTMLElement>('[role="dialog"]');
}

function dialogButton(text: string): HTMLButtonElement | undefined {
  return [
    ...(dialog()?.querySelectorAll<HTMLButtonElement>("button") ?? []),
  ].find((button) => button.textContent?.trim() === text);
}

function setInput(selector: string, value: string) {
  const element = document.querySelector(selector) as HTMLInputElement;
  Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )?.set?.call(element, value);
  element.dispatchEvent(new Event("input", { bubbles: true }));
}

async function mountPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    permissions: PERMISSIONS,
  });
  const wrapper = mount(RoleManagementPage, {
    global: { plugins: [i18n, pinia] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.listRoles.mockResolvedValue({
    roles: [
      role("roles/workspaceAdmin", "Workspace admin", true, [
        "metaxisdata.instances.get",
        "metaxisdata.instances.list",
      ]),
      role("roles/audit-reader", "Audit reader", false, [
        "metaxisdata.instances.get",
      ]),
    ],
  });
  mocks.createRole.mockResolvedValue({});
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("RoleManagementPage", () => {
  it("shows a readable read-only marker instead of disabled controls on predefined roles", async () => {
    const wrapper = await mountPage();
    const rows = wrapper.findAll("tbody tr");
    const predefined = rows.find((row) =>
      row.text().includes("Workspace admin")
    );
    const custom = rows.find((row) => row.text().includes("Audit reader"));

    expect(predefined?.text()).toContain("Read-only");
    expect(predefined?.findAll("button").length).toBe(0);
    expect(custom?.find('button[aria-label="Edit role"]').exists()).toBe(true);
    expect(custom?.find('button[aria-label="Delete"]').exists()).toBe(true);
    expect(wrapper.find("thead").text()).toContain("Actions");
  });

  it("filters and collapses permission groups, then creates a role from the filtered selection", async () => {
    const wrapper = await mountPage();
    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Create role")
      ?.trigger("click");
    await flushPromises();

    const groups = dialog()?.querySelectorAll<HTMLButtonElement>(
      'button[aria-expanded="true"]'
    );
    expect(groups?.length).toBe(PERMISSION_GROUPS.length);

    // Collapsing a group hides its checkboxes.
    groups?.[0]?.click();
    await flushPromises();
    expect(
      dialog()?.querySelector('button[aria-expanded="false"]')
    ).not.toBeNull();

    setInput("#role-name", "roles/audit-reader");
    setInput('[role="dialog"] input[type="search"]', "getPolicy");
    await flushPromises();

    expect(dialog()?.textContent).toContain("iam");
    expect(dialog()?.textContent).toContain("getPolicy");
    expect(dialog()?.textContent).not.toContain("instances");

    dialogButton("Select all")?.click();
    await flushPromises();
    dialogButton("Save")?.click();
    await flushPromises();

    expect(mocks.createRole).toHaveBeenCalledTimes(1);
    expect(mocks.createRole).toHaveBeenCalledWith(
      expect.objectContaining({
        name: "roles/audit-reader",
        permissions: ["metaxisdata.iam.getPolicy"],
      })
    );
    expect(dialog()).toBeNull();
  });
});
