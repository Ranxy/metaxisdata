import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import {
  ApproveQualityAgentGroupBindingRequestSchema,
  BindQualityAgentChannelRequestSchema,
  CreateQualityAgentChannelRequestSchema,
  CreateQualityAgentLinkCodeRequestSchema,
  DeleteQualityAgentChannelRequestSchema,
  GetQualityAgentChannelRequestSchema,
  GetQualityAgentGroupBindingRequestSchema,
  ListQualityAgentChannelsRequestSchema,
  ListQualityAgentGroupBindingsRequestSchema,
  type QualityAgentChannel,
  QualityAgentChannelProvider,
  QualityAgentChannelSchema,
  QualityAgentChannelStatus,
  QualityAgentConversationBindingStatus,
  QualityAgentConversationPolicy,
  QualityAgentConversationStoragePolicy,
  QualityAgentConversationWakePolicy,
  type QualityAgentGroupBinding,
  QualityAgentGroupBindingSchema,
  type QualityAgentLinkCode,
  RevokeQualityAgentGroupBindingRequestSchema,
  SuspendQualityAgentGroupBindingRequestSchema,
  TestQualityAgentChannelRequestSchema,
  UnbindQualityAgentChannelRequestSchema,
  UnlinkQualityAgentIdentityRequestSchema,
  UpdateQualityAgentChannelRequestSchema,
  UpdateQualityAgentGroupBindingRequestSchema,
} from "@/types/proto-es/v1/agent_channel_service_pb";
import { agentChannelClient } from "./client";

const WORKSPACE_PARENT = "workspaces/-";

/** Every configured agent channel with the caller's own link state. */
export async function listQualityAgentChannels(
  parent = WORKSPACE_PARENT,
  signal?: AbortSignal
): Promise<QualityAgentChannel[]> {
  const response = await agentChannelClient.listQualityAgentChannels(
    create(ListQualityAgentChannelsRequestSchema, { parent }),
    { signal }
  );
  return response.qualityAgentChannels;
}

/** Read one channel. */
export async function getQualityAgentChannel(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgentChannel> {
  return await agentChannelClient.getQualityAgentChannel(
    create(GetQualityAgentChannelRequestSchema, { name }),
    { signal }
  );
}

/** Create a disabled Feishu channel; it must be tested before it can be enabled. */
export async function createQualityAgentChannel(options: {
  displayName: string;
  appId: string;
  appSecret: string;
}): Promise<QualityAgentChannel> {
  return await agentChannelClient.createQualityAgentChannel(
    create(CreateQualityAgentChannelRequestSchema, {
      parent: WORKSPACE_PARENT,
      channel: create(QualityAgentChannelSchema, {
        provider: QualityAgentChannelProvider.FEISHU,
        displayName: options.displayName,
        appId: options.appId,
      }),
      appSecret: options.appSecret,
    })
  );
}

/** Update a masked set of channel fields; appSecret is write-only. */
export async function updateQualityAgentChannel(options: {
  channel: QualityAgentChannel;
  paths: string[];
  appSecret?: string;
}): Promise<QualityAgentChannel> {
  return await agentChannelClient.updateQualityAgentChannel(
    create(UpdateQualityAgentChannelRequestSchema, {
      channel: options.channel,
      updateMask: create(FieldMaskSchema, { paths: options.paths }),
      appSecret: options.appSecret ?? "",
    })
  );
}

export async function deleteQualityAgentChannel(name: string): Promise<void> {
  await agentChannelClient.deleteQualityAgentChannel(
    create(DeleteQualityAgentChannelRequestSchema, { name })
  );
}

/** Read the bot identity with the stored credentials. */
export async function testQualityAgentChannel(
  name: string
): Promise<QualityAgentChannel> {
  return await agentChannelClient.testQualityAgentChannel(
    create(TestQualityAgentChannelRequestSchema, { name })
  );
}

/** Bind one channel to one agent. */
export async function bindQualityAgentChannel(
  name: string,
  agent: string
): Promise<QualityAgentChannel> {
  return await agentChannelClient.bindQualityAgentChannel(
    create(BindQualityAgentChannelRequestSchema, { name, agent })
  );
}

/** Unbind the channel and revoke its conversation bindings and pending messages. */
export async function unbindQualityAgentChannel(
  name: string
): Promise<QualityAgentChannel> {
  return await agentChannelClient.unbindQualityAgentChannel(
    create(UnbindQualityAgentChannelRequestSchema, { name })
  );
}

/** Create a one-time link code for the calling member. */
export async function createQualityAgentLinkCode(
  name: string
): Promise<QualityAgentLinkCode> {
  return await agentChannelClient.createQualityAgentLinkCode(
    create(CreateQualityAgentLinkCodeRequestSchema, { name })
  );
}

/** Unlink the caller's own Feishu identity from a channel. */
export async function unlinkQualityAgentIdentity(name: string): Promise<void> {
  await agentChannelClient.unlinkQualityAgentIdentity(
    create(UnlinkQualityAgentIdentityRequestSchema, { name })
  );
}

/** Every group chat binding of one agent; revoked rows stay for history. */
export async function listQualityAgentGroupBindings(
  parent: string,
  options: {
    channel?: string;
    includeInactive?: boolean;
    signal?: AbortSignal;
  } = {}
): Promise<QualityAgentGroupBinding[]> {
  const response = await agentChannelClient.listQualityAgentGroupBindings(
    create(ListQualityAgentGroupBindingsRequestSchema, {
      parent,
      channel: options.channel ?? "",
      includeInactive: options.includeInactive ?? false,
    }),
    { signal: options.signal }
  );
  return response.qualityAgentGroupBindings;
}

/** Read one group chat binding. */
export async function getQualityAgentGroupBinding(
  name: string,
  signal?: AbortSignal
): Promise<QualityAgentGroupBinding> {
  return await agentChannelClient.getQualityAgentGroupBinding(
    create(GetQualityAgentGroupBindingRequestSchema, { name }),
    { signal }
  );
}

/** Approve a pending group binding, or resume a suspended one. */
export async function approveQualityAgentGroupBinding(
  name: string
): Promise<QualityAgentGroupBinding> {
  return await agentChannelClient.approveQualityAgentGroupBinding(
    create(ApproveQualityAgentGroupBindingRequestSchema, { name })
  );
}

/**
 * The update request for a group binding. Exported so its mask can be asserted
 * without a transport: only the named policy paths may be written.
 */
export function buildUpdateQualityAgentGroupBindingRequest(
  groupBinding: QualityAgentGroupBinding,
  paths: string[]
) {
  return create(UpdateQualityAgentGroupBindingRequestSchema, {
    groupBinding,
    updateMask: create(FieldMaskSchema, { paths }),
  });
}

/** Write a masked set of group binding policy fields. */
export async function updateQualityAgentGroupBinding(options: {
  groupBinding: QualityAgentGroupBinding;
  paths: string[];
}): Promise<QualityAgentGroupBinding> {
  return await agentChannelClient.updateQualityAgentGroupBinding(
    buildUpdateQualityAgentGroupBindingRequest(
      options.groupBinding,
      options.paths
    )
  );
}

/** Pause a group binding: it stops storing and answering until resumed. */
export async function suspendQualityAgentGroupBinding(
  name: string
): Promise<QualityAgentGroupBinding> {
  return await agentChannelClient.suspendQualityAgentGroupBinding(
    create(SuspendQualityAgentGroupBindingRequestSchema, { name })
  );
}

/** Revoke a group binding: the room is archived and the bot must be added again. */
export async function revokeQualityAgentGroupBinding(
  name: string
): Promise<QualityAgentGroupBinding> {
  return await agentChannelClient.revokeQualityAgentGroupBinding(
    create(RevokeQualityAgentGroupBindingRequestSchema, { name })
  );
}

export {
  QualityAgentChannelProvider,
  QualityAgentChannelSchema,
  QualityAgentChannelStatus,
  QualityAgentConversationBindingStatus,
  QualityAgentConversationPolicy,
  QualityAgentConversationStoragePolicy,
  QualityAgentConversationWakePolicy,
  QualityAgentGroupBindingSchema,
};
