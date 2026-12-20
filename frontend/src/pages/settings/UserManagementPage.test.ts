import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { State } from "@/types/proto-es/v1/common_pb";
import { UserSchema, UserType } from "@/types/proto-es/v1/user_service_pb";
import UserManagementPage from "./UserManagementPage.vue";

const mocks = vi.hoisted(() => ({
  listAllUsers: vi.fn(),
  createUser: vi.fn(),
  updateUser: vi.fn(),
  deleteUser: vi.fn(),
  undeleteUser: vi.fn(),
}));

vi.mock("@/api/user", () => ({
  listAllUsers: mocks.listAllUsers,
  createUser: mocks.createUser,
  updateUser: mocks.updateUser,
  deleteUser: mocks.deleteUser,
  undeleteUser: mocks.undeleteUser,
}));
vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
}));

const LAST_LOGIN = timestampFromDate(new Date("2026-12-20T12:00:00Z"));

function user(overrides: {
  name: string;
  email: string;
  title: string;
  state?: State;
  userType?: UserType;
  lastLogin?: boolean;
}) {
  return create(UserSchema, {
    name: overrides.name,
    email: overrides.email,
    title: overrides.title,
    state: overrides.state ?? State.ACTIVE,
    userType: overrides.userType ?? UserType.END_USER,
    profile: overrides.lastLogin ? { lastLoginTime: LAST_LOGIN } : undefined,
  });
}

async function mountPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    email: "admin@example.com",
    permissions: ["metaxisdata.users.list", "metaxisdata.users.update"],
  });
  const wrapper = mount(UserManagementPage, {
    global: { plugins: [i18n, pinia] },
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  i18n.global.locale.value = "en-US";
  mocks.listAllUsers.mockResolvedValue([
    user({
      name: "users/1",
      email: "admin@example.com",
      title: "admin",
    }),
    user({
      name: "users/2",
      email: "e2e-etl@example.com",
      title: "E2E ETL runner",
      lastLogin: true,
    }),
    user({
      name: "users/3",
      email: "agent-xp0nmkumrrmd@agents.metaxisdata.local",
      title: "rei",
      state: State.DELETED,
      userType: UserType.SERVICE_ACCOUNT,
    }),
  ]);
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("UserManagementPage", () => {
  it("describes the page, names row actions, and keeps disabled placeholders accessible", async () => {
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      "People who can sign in to this workspace"
    );
    expect(
      wrapper.find('button[aria-label="Edit e2e-etl@example.com"]').exists()
    ).toBe(true);
    expect(
      wrapper.find('button[aria-label="Delete e2e-etl@example.com"]').exists()
    ).toBe(true);
    expect(
      wrapper
        .find('button[disabled][aria-label="Cannot delete yourself"]')
        .exists()
    ).toBe(true);
  });

  it("shows Last Login as a date with the exact timestamp in the title", async () => {
    const wrapper = await mountPage();
    const row = wrapper
      .findAll("tbody tr")
      .find((candidate) => candidate.text().includes("e2e-etl@example.com"));
    const cells = row?.findAll("td") ?? [];
    const lastLogin = cells[cells.length - 2];

    expect(lastLogin.text()).toBe("12/20/2026");
    expect(lastLogin.attributes("title")).toMatch(
      /^12\/20\/2026, \d{2}:\d{2}:\d{2}$/
    );
  });

  it("offers a matching-empty state with a Clear search action", async () => {
    const wrapper = await mountPage();
    const search = wrapper.find('input[type="text"]');
    await search.setValue("zzzz-no-match");
    await flushPromises();

    expect(wrapper.text()).toContain("No users match your search");
    expect(wrapper.text()).toContain(
      "Try a different email or name, or clear the search."
    );

    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Clear search")
      ?.trigger("click");
    await flushPromises();

    expect((search.element as HTMLInputElement).value).toBe("");
    expect(wrapper.findAll("tbody tr").length).toBe(2);
  });

  it("names the recycle-bin Restore action after the deleted account", async () => {
    const wrapper = await mountPage();
    await wrapper
      .findAll("button")
      .find((button) => button.text().includes("Recycle Bin"))
      ?.trigger("click");
    await flushPromises();

    expect(
      wrapper
        .find(
          'button[aria-label="Restore agent-xp0nmkumrrmd@agents.metaxisdata.local"]'
        )
        .exists()
    ).toBe(true);
  });
});
