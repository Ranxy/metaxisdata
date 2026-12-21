import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import {
  BindQualityAgentChannelRequestSchema,
  CreateQualityAgentChannelRequestSchema,
  CreateQualityAgentLinkCodeRequestSchema,
  DeleteQualityAgentChannelRequestSchema,
  GetQualityAgentChannelRequestSchema,
  ListQualityAgentChannelsRequestSchema,
  type QualityAgentChannel,
  QualityAgentChannelProvider,
  QualityAgentChannelSchema,
  QualityAgentChannelStatus,
  type QualityAgentLinkCode,
  TestQualityAgentChannelRequestSchema,
  UnbindQualityAgentChannelRequestSchema,
  UnlinkQualityAgentIdentityRequestSchema,
  UpdateQualityAgentChannelRequestSchema,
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

export {
  QualityAgentChannelProvider,
  QualityAgentChannelSchema,
  QualityAgentChannelStatus,
};
