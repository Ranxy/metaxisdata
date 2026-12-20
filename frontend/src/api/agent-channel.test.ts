import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  QualityAgentConversationBindingStatus,
  QualityAgentConversationWakePolicy,
  QualityAgentGroupBindingSchema,
} from "@/types/proto-es/v1/agent_channel_service_pb";

const mocks = vi.hoisted(() => ({
  approveQualityAgentGroupBinding: vi.fn(),
  listQualityAgentGroupBindings: vi.fn(),
  revokeQualityAgentGroupBinding: vi.fn(),
  suspendQualityAgentGroupBinding: vi.fn(),
  updateQualityAgentGroupBinding: vi.fn(),
}));

vi.mock("./client", () => ({
  agentChannelClient: {
    approveQualityAgentGroupBinding: mocks.approveQualityAgentGroupBinding,
    listQualityAgentGroupBindings: mocks.listQualityAgentGroupBindings,
    revokeQualityAgentGroupBinding: mocks.revokeQualityAgentGroupBinding,
    suspendQualityAgentGroupBinding: mocks.suspendQualityAgentGroupBinding,
    updateQualityAgentGroupBinding: mocks.updateQualityAgentGroupBinding,
  },
}));

import {
  approveQualityAgentGroupBinding,
  buildUpdateQualityAgentGroupBindingRequest,
  listQualityAgentGroupBindings,
  revokeQualityAgentGroupBinding,
  suspendQualityAgentGroupBinding,
  updateQualityAgentGroupBinding,
} from "./agent-channel";

const PARENT = "workspaces/ws/qualityAgents/agent-1";
const BINDING = `${PARENT}/groupBindings/gb-1`;

function bindingFixture() {
  return create(QualityAgentGroupBindingSchema, {
    name: BINDING,
    agent: PARENT,
    chatTitle: "Orders room",
    status: QualityAgentConversationBindingStatus.PENDING,
    wakePolicy: QualityAgentConversationWakePolicy.ALL,
  });
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("quality agent group bindings", () => {
  it("writes only the masked policy paths in an update", () => {
    const binding = create(QualityAgentGroupBindingSchema, {
      ...bindingFixture(),
      wakePolicy: QualityAgentConversationWakePolicy.OWNER_ALL,
      allowGuests: true,
    });
    const request = buildUpdateQualityAgentGroupBindingRequest(binding, [
      "wake_policy",
      "allow_guests",
    ]);

    expect(request.updateMask?.paths).toEqual(["wake_policy", "allow_guests"]);
    expect(request.groupBinding?.wakePolicy).toBe(
      QualityAgentConversationWakePolicy.OWNER_ALL
    );
    expect(request.groupBinding?.allowGuests).toBe(true);
  });

  it("lists group bindings with the inactive filter the page asks for", async () => {
    const rows = [bindingFixture()];
    mocks.listQualityAgentGroupBindings.mockResolvedValue({
      qualityAgentGroupBindings: rows,
    });

    await expect(
      listQualityAgentGroupBindings(PARENT, { includeInactive: true })
    ).resolves.toEqual(rows);
    expect(
      mocks.listQualityAgentGroupBindings.mock.calls[0]?.[0]
    ).toMatchObject({ parent: PARENT, includeInactive: true });
  });

  it("sends the update mask to the RPC", async () => {
    const updated = bindingFixture();
    mocks.updateQualityAgentGroupBinding.mockResolvedValue(updated);

    await expect(
      updateQualityAgentGroupBinding({
        groupBinding: updated,
        paths: ["storage_policy"],
      })
    ).resolves.toBe(updated);
    expect(
      mocks.updateQualityAgentGroupBinding.mock.calls[0]?.[0].updateMask?.paths
    ).toEqual(["storage_policy"]);
  });

  it("approves, suspends and revokes one binding by name", async () => {
    mocks.approveQualityAgentGroupBinding.mockResolvedValue(bindingFixture());
    mocks.suspendQualityAgentGroupBinding.mockResolvedValue(bindingFixture());
    mocks.revokeQualityAgentGroupBinding.mockResolvedValue(bindingFixture());

    await approveQualityAgentGroupBinding(BINDING);
    await suspendQualityAgentGroupBinding(BINDING);
    await revokeQualityAgentGroupBinding(BINDING);

    expect(mocks.approveQualityAgentGroupBinding.mock.calls[0]?.[0].name).toBe(
      BINDING
    );
    expect(mocks.suspendQualityAgentGroupBinding.mock.calls[0]?.[0].name).toBe(
      BINDING
    );
    expect(mocks.revokeQualityAgentGroupBinding.mock.calls[0]?.[0].name).toBe(
      BINDING
    );
  });
});
