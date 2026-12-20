import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AdvancedSearchBar from "@/components/common/AdvancedSearchBar.vue";
import { i18n } from "@/locales";
import {
  AuditLogSchema,
  AuditLogSeverity,
} from "@/types/proto-es/v1/audit_log_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import AuditLogsPage from "./AuditLogsPage.vue";

const mocks = vi.hoisted(() => ({
  listAuditLogs: vi.fn(),
  batchGetUsers: vi.fn(),
  listAllUsers: vi.fn(),
}));

vi.mock("@/api/audit", () => ({ listAuditLogs: mocks.listAuditLogs }));
vi.mock("@/api/user", () => ({
  batchGetUsers: mocks.batchGetUsers,
  listAllUsers: mocks.listAllUsers,
}));

// The shared search bar loads the workspace environments on mount.
vi.mock("@/api/environment", () => ({
  listAllEnvironments: vi.fn().mockResolvedValue([]),
  environmentId: (name: string) => name,
}));
vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
}));

async function mountPage() {
  const wrapper = mount(AuditLogsPage, {
    global: { plugins: [i18n, createPinia()] },
  });
  await flushPromises();
  return wrapper;
}

function lastFilter(): string {
  const calls = mocks.listAuditLogs.mock.calls;
  return calls[calls.length - 1]?.[0]?.filter ?? "";
}

function searchInput(wrapper: Awaited<ReturnType<typeof mountPage>>) {
  const input = wrapper.find('input[type="text"]').element as HTMLInputElement;
  return input;
}

describe("AuditLogsPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.listAuditLogs.mockResolvedValue({
      auditLogs: [],
      nextPageToken: "",
    });
    mocks.batchGetUsers.mockResolvedValue({ users: [] });
    mocks.listAllUsers.mockResolvedValue([]);
  });

  it("loads the first page with no method filter", async () => {
    await mountPage();

    expect(mocks.listAuditLogs).toHaveBeenCalledWith(
      expect.objectContaining({
        filter: expect.not.stringContaining("method.matches"),
      })
    );
  });

  // The bar's text box is a plain search input; typing restarts the walk with a
  // method substring filter rather than opening a filter-type menu.
  it("searches the event by the text in the box", async () => {
    const wrapper = await mountPage();
    mocks.listAuditLogs.mockClear();

    vi.useFakeTimers();
    try {
      await wrapper.find('input[type="text"]').setValue("Login");
      await vi.advanceTimersByTimeAsync(300);
      expect(lastFilter()).toContain('method.matches("Login")');
    } finally {
      vi.useRealTimers();
    }
  });

  // The Event column prints a localized name, so the search box has to accept
  // that name too instead of only the stored RPC path.
  it("searches an event by its localized name", async () => {
    const wrapper = await mountPage();
    mocks.listAuditLogs.mockClear();

    vi.useFakeTimers();
    try {
      await wrapper.find('input[type="text"]').setValue("Sign in");
      await vi.advanceTimersByTimeAsync(300);
      expect(lastFilter()).toContain('method.matches("AuthService/Login")');
    } finally {
      vi.useRealTimers();
    }
  });

  it("drops the filter when the bar is cleared", async () => {
    const wrapper = await mountPage();
    vi.useFakeTimers();
    try {
      await wrapper.find('input[type="text"]').setValue("Login");
      await vi.advanceTimersByTimeAsync(300);
      mocks.listAuditLogs.mockClear();

      const clearButton = wrapper
        .findAll("button")
        .find((button) => button.text() === "Clear filters");
      await clearButton?.trigger("click");
      await vi.advanceTimersByTimeAsync(300);

      expect(searchInput(wrapper).value).toBe("");
      expect(lastFilter()).not.toContain("method.matches");
    } finally {
      vi.useRealTimers();
    }
  });

  // The Resource column prints "E2E ETL runner", not `users/117`; a typed
  // display name has to resolve to the stored resource name or the filter
  // silently returns nothing.
  it("resolves a resource filter typed as the user name the column prints", async () => {
    mocks.listAllUsers.mockResolvedValue([
      create(UserSchema, {
        name: "users/117",
        title: "E2E ETL runner",
        email: "e2e-etl@example.com",
      }),
    ]);
    const wrapper = await mountPage();
    mocks.listAuditLogs.mockClear();

    vi.useFakeTimers();
    try {
      wrapper.findComponent(AdvancedSearchBar).vm.$emit("update:filters", [
        {
          id: "resource-1",
          type: "resource",
          label: "Resource",
          value: "E2E ETL runner",
          displayValue: "E2E ETL runner",
        },
      ]);
      await flushPromises();
      await vi.advanceTimersByTimeAsync(300);
      await flushPromises();
      await vi.advanceTimersByTimeAsync(300);
      await flushPromises();

      expect(lastFilter()).toContain('resource == "users/117"');
    } finally {
      vi.useRealTimers();
    }
  });

  it("uses the singular entry count and hides it when there are no rows", async () => {
    mocks.batchGetUsers.mockResolvedValue({
      users: [
        create(UserSchema, {
          name: "users/117",
          title: "E2E ETL runner",
          email: "e2e-etl@example.com",
        }),
        create(UserSchema, {
          name: "users/101",
          title: "E2E ETL runner",
          email: "e2e-etl@example.com",
        }),
      ],
    });
    mocks.listAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "auditLogs/1",
          method: "/metaxisdata.v1.AuthService/Login",
          resource: "users/117",
          user: "users/101",
          severity: AuditLogSeverity.INFO,
          status: { code: 0, message: "ok" },
          latencyMs: 42n,
        }),
      ],
      nextPageToken: "",
    });
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Showing 1 audit log entry on this page.");
    expect(wrapper.text()).not.toContain("Showing 1 audit log entries");
    // The Resource cell prints the short identity, with the full one in the title.
    expect(wrapper.text()).toContain("E2E ETL runner");
    expect(
      wrapper.find("table tbody td:nth-child(3) .truncate").attributes("title")
    ).toBe("E2E ETL runner (e2e-etl@example.com)");

    mocks.listAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });
    const empty = await mountPage();
    await flushPromises();
    expect(empty.text()).not.toContain("Showing 0 audit log entries");
    expect(empty.text()).not.toContain("Rows per page");
  });

  it("offers a retry on the list error and keeps the pager hidden", async () => {
    mocks.listAuditLogs.mockRejectedValueOnce(
      new ConnectError("The server hit an internal error.", Code.Internal)
    );
    const wrapper = await mountPage();
    await flushPromises();

    expect(wrapper.text()).toContain("Failed to load audit logs");
    expect(wrapper.text()).not.toContain("Showing 0 audit log entries");
    expect(wrapper.text()).not.toContain("Rows per page");

    const retry = wrapper
      .findAll("button")
      .find((button) => button.text() === "Retry");
    await retry?.trigger("click");
    await flushPromises();

    expect(mocks.listAuditLogs).toHaveBeenCalledTimes(2);
  });
});
