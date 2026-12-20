import { create } from "@bufbuild/protobuf";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent } from "vue";
import { createMemoryHistory, createRouter, RouterView } from "vue-router";
import { Select } from "@/components/ui/select";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  BindingSchema,
  IamPolicySchema,
} from "@/types/proto-es/v1/iam_service_pb";
import { RoleSchema } from "@/types/proto-es/v1/role_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import IamPage from "./IamPage.vue";

const mocks = vi.hoisted(() => ({
  getWorkspaceIamPolicy: vi.fn(),
  setWorkspaceIamPolicy: vi.fn(),
  listIamGrants: vi.fn(),
  createIamGrant: vi.fn(),
  deleteIamGrant: vi.fn(),
  listRoles: vi.fn(),
  listAllUsers: vi.fn(),
  batchGetUsers: vi.fn(),
  listGroups: vi.fn(),
  listAllInstances: vi.fn(),
  listDatabases: vi.fn(),
}));

vi.mock("@/api/iam", () => ({
  getWorkspaceIamPolicy: mocks.getWorkspaceIamPolicy,
  setWorkspaceIamPolicy: mocks.setWorkspaceIamPolicy,
  listIamGrants: mocks.listIamGrants,
  createIamGrant: mocks.createIamGrant,
  deleteIamGrant: mocks.deleteIamGrant,
}));
vi.mock("@/api/role", () => ({ listRoles: mocks.listRoles }));
vi.mock("@/api/user", () => ({
  listAllUsers: mocks.listAllUsers,
  batchGetUsers: mocks.batchGetUsers,
}));
vi.mock("@/api/group", () => ({ listGroups: mocks.listGroups }));
vi.mock("@/api/instance", () => ({ listAllInstances: mocks.listAllInstances }));
vi.mock("@/api/database", () => ({ listDatabases: mocks.listDatabases }));
vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
}));

const USERS = [
  { name: "users/1", email: "admin@example.com" },
  { name: "users/2", email: "e2e-etl@example.com" },
  { name: "users/3", email: "test1@example.com" },
];
const ROLES = [
  { name: "roles/workspaceMember", title: "Workspace member" },
  { name: "roles/workspaceAdmin", title: "Workspace admin" },
  { name: "roles/qualityAgent", title: "Quality agent" },
  { name: "roles/qualityOwner", title: "Quality owner" },
];

function policy() {
  return {
    etag: "etag-1",
    policy: create(IamPolicySchema, {
      bindings: [
        create(BindingSchema, {
          role: "roles/workspaceMember",
          members: ["allUsers"],
        }),
        create(BindingSchema, {
          role: "roles/workspaceAdmin",
          members: ["users/1", "users/2"],
        }),
      ],
    }),
  };
}

async function mountPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    permissions: ["metaxisdata.iam.setPolicy"],
  });
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/settings/iam", component: IamPage },
      { path: "/:pathMatch(.*)*", component: { template: "<div />" } },
    ],
  });
  await router.push("/settings/iam");
  await router.isReady();
  const Root = defineComponent({
    components: { RouterView },
    template: "<RouterView />",
  });
  const wrapper = mount(Root, {
    global: { plugins: [i18n, pinia, router] },
  });
  await flushPromises();
  return wrapper;
}

function dialog(): HTMLElement | null {
  return document.body.querySelector<HTMLElement>('[role="dialog"]');
}

function dialogButton(text: string): HTMLButtonElement | undefined {
  return [
    ...(dialog()?.querySelectorAll<HTMLButtonElement>("button") ?? []),
  ].find((button) => button.textContent?.trim() === text);
}

function pageButton(
  wrapper: Awaited<ReturnType<typeof mountPage>>,
  text: string
) {
  return wrapper.findAll("button").find((button) => button.text() === text);
}

function saveButton(wrapper: Awaited<ReturnType<typeof mountPage>>) {
  return pageButton(wrapper, "Save")?.element as HTMLButtonElement | undefined;
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.getWorkspaceIamPolicy.mockResolvedValue(policy());
  mocks.listIamGrants.mockResolvedValue([]);
  mocks.listRoles.mockResolvedValue({
    roles: ROLES.map((role) => create(RoleSchema, role)),
  });
  mocks.listAllUsers.mockResolvedValue(
    USERS.map((user) => create(UserSchema, user))
  );
  mocks.batchGetUsers.mockResolvedValue({ users: [] });
  mocks.listGroups.mockResolvedValue({ groups: [] });
  mocks.listAllInstances.mockResolvedValue([]);
  mocks.listDatabases.mockResolvedValue({ databases: [], nextPageToken: "" });
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("IamPage", () => {
  it("names each member remove target and the binding remove action", async () => {
    const wrapper = await mountPage();

    expect(
      wrapper.find('button[aria-label="Remove admin@example.com"]').exists()
    ).toBe(true);
    expect(
      wrapper.find('button[aria-label="Remove role binding"]').exists()
    ).toBe(true);
  });

  it("keeps the add-member dialog open when an existing member is submitted", async () => {
    const wrapper = await mountPage();
    const adminRow = wrapper
      .findAll("tbody tr")
      .find((row) => row.text().includes("roles/workspaceAdmin"));
    await adminRow?.find('button[aria-label="Add member"]').trigger("click");
    await flushPromises();

    const userPicker = wrapper
      .findAllComponents(Select)
      .find(
        (select) =>
          select.props("modelValue") === "" &&
          select.find('[role="combobox"]').exists()
      );
    // The existing members are offered nowhere: the picker is empty until a
    // candidate is chosen, and a programmatic stale value is refused in place.
    userPicker?.vm.$emit("update:modelValue", "users/1");
    await flushPromises();
    dialogButton("Add member")?.click();
    await flushPromises();

    expect(dialog()?.textContent).toContain(
      "Already a member of this binding."
    );
    expect(dialog()).not.toBeNull();
    expect(saveButton(wrapper)?.disabled).toBe(true);
  });

  it("keeps the add-binding dialog open when an already-bound role is submitted", async () => {
    const wrapper = await mountPage();
    await pageButton(wrapper, "Add role binding")?.trigger("click");
    await flushPromises();

    const rolePicker = wrapper
      .findAllComponents(Select)
      .find(
        (select) =>
          select.props("modelValue") === "" &&
          select.find('[role="combobox"]').exists()
      );
    rolePicker?.vm.$emit("update:modelValue", "roles/workspaceAdmin");
    await flushPromises();
    dialogButton("Add role binding")?.click();
    await flushPromises();

    expect(dialog()?.textContent).toContain("This role is already bound.");
    expect(dialog()).not.toBeNull();
    expect(saveButton(wrapper)?.disabled).toBe(true);
  });

  it("asks before Reload discards a dirty draft and keeps it on stay", async () => {
    const wrapper = await mountPage();
    expect(mocks.getWorkspaceIamPolicy).toHaveBeenCalledTimes(1);

    await wrapper
      .find('button[aria-label="Remove admin@example.com"]')
      .trigger("click");
    await flushPromises();
    expect(saveButton(wrapper)?.disabled).toBe(false);
    expect(wrapper.text()).toContain("Unsaved changes");

    await pageButton(wrapper, "Reload")?.trigger("click");
    await flushPromises();
    expect(mocks.getWorkspaceIamPolicy).toHaveBeenCalledTimes(1);
    expect(dialog()?.textContent).toContain("Discard unsaved changes?");

    dialogButton("Keep editing")?.click();
    await flushPromises();
    expect(dialog()).toBeNull();
    expect(saveButton(wrapper)?.disabled).toBe(false);
    expect(mocks.getWorkspaceIamPolicy).toHaveBeenCalledTimes(1);

    await pageButton(wrapper, "Reload")?.trigger("click");
    await flushPromises();
    dialogButton("Discard changes")?.click();
    await flushPromises();
    await flushPromises();

    expect(mocks.getWorkspaceIamPolicy).toHaveBeenCalledTimes(2);
    expect(saveButton(wrapper)?.disabled).toBe(true);
    const rowText = wrapper
      .findAll("tbody tr")
      .find((row) => row.text().includes("roles/workspaceAdmin"))
      ?.text();
    expect(rowText).toContain("admin@example.com");
    expect(rowText).toContain("e2e-etl@example.com");
  });
});
