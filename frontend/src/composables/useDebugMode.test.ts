import { create } from "@bufbuild/protobuf";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { useAuthStore } from "@/store/modules/auth";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { useDebugMode } from "./useDebugMode";

const mocks = vi.hoisted(() => ({ getDebugConfig: vi.fn() }));

vi.mock("@/api/setting", () => ({ getDebugConfig: mocks.getDebugConfig }));

function signIn(permissions: string[]) {
  useAuthStore().user = create(UserSchema, {
    name: "users/u1",
    permissions,
  });
}

beforeEach(() => {
  setActivePinia(createPinia());
  mocks.getDebugConfig.mockReset();
});

describe("useDebugMode", () => {
  it("stays off without the settings read permission and sends no request", async () => {
    signIn([]);
    const { enabled, loaded, refresh } = useDebugMode();
    await refresh();
    expect(enabled.value).toBe(false);
    expect(loaded.value).toBe(true);
    expect(mocks.getDebugConfig).not.toHaveBeenCalled();
  });

  it("follows the workspace switch on every refresh", async () => {
    signIn(["metaxisdata.settings.get"]);
    mocks.getDebugConfig.mockResolvedValue({ enabled: true });
    const { enabled, refresh } = useDebugMode();
    await refresh();
    expect(enabled.value).toBe(true);
    expect(mocks.getDebugConfig).toHaveBeenCalledTimes(1);

    mocks.getDebugConfig.mockResolvedValue({ enabled: false });
    await refresh();
    expect(enabled.value).toBe(false);
  });

  it("fails closed when the switch cannot be read", async () => {
    signIn(["metaxisdata.settings.get"]);
    mocks.getDebugConfig.mockRejectedValue(new Error("permission denied"));
    const { enabled, loaded, refresh } = useDebugMode();
    await refresh();
    expect(enabled.value).toBe(false);
    expect(loaded.value).toBe(true);
  });
});
