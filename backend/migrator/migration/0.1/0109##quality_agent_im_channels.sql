-- External agent channels, their one-to-one agent bindings, external chat
-- bindings, linked Feishu identities and one-time link codes. The channel
-- credential is stored encrypted and is write-only; every other column is
-- operational metadata.
CREATE TABLE IF NOT EXISTS quality_agent_channel (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    -- 1 FEISHU (QualityAgentChannelProvider).
    provider INT2 NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    app_id TEXT NOT NULL,
    app_secret_ciphertext TEXT NOT NULL DEFAULT '',
    bot_open_id TEXT NOT NULL DEFAULT '',
    bot_name TEXT NOT NULL DEFAULT '',
    tenant_key TEXT NOT NULL DEFAULT '',
    -- 1 DISABLED, 2 ENABLED (QualityAgentChannelStatus).
    status INT2 NOT NULL DEFAULT 1,
    last_event_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_channel_resource
    ON quality_agent_channel(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_channel_app
    ON quality_agent_channel(workspace_id, provider, app_id)
    WHERE app_id <> '';
CREATE INDEX IF NOT EXISTS idx_quality_agent_channel_workspace
    ON quality_agent_channel(workspace_id, id);
COMMENT ON TABLE quality_agent_channel IS 'One external chat application configured for quality agents';
COMMENT ON COLUMN quality_agent_channel.provider IS 'Stored as QualityAgentChannelProvider (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_channel.status IS 'Stored as QualityAgentChannelStatus (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_channel.app_secret_ciphertext IS 'v1: AES-256-GCM ciphertext of the app secret; write-only';

-- V1 is one-to-one: one active channel per agent and one active agent per
-- channel. Revoked rows stay for audit.
CREATE TABLE IF NOT EXISTS quality_agent_channel_binding (
    id BIGSERIAL PRIMARY KEY,
    channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    -- 1 ACTIVE, 2 REVOKED (QualityAgentChannelBindingStatus).
    status INT2 NOT NULL DEFAULT 1,
    bound_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    bound_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_channel_binding_channel
    ON quality_agent_channel_binding(channel_id)
    WHERE status = 1;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_channel_binding_agent
    ON quality_agent_channel_binding(agent_id)
    WHERE status = 1;
CREATE INDEX IF NOT EXISTS idx_quality_agent_channel_binding_agent_all
    ON quality_agent_channel_binding(agent_id, id DESC);
COMMENT ON TABLE quality_agent_channel_binding IS 'One active channel application per agent and one active agent per channel';
COMMENT ON COLUMN quality_agent_channel_binding.status IS 'Stored as QualityAgentChannelBindingStatus (proto/store/store/agent_im.proto)';

-- One external chat bound to one quality-agent conversation. PENDING and
-- SUSPENDED bindings never process messages; the row is also the routing
-- authority for outbound messages. The owner DM's p2p chat is one of these
-- rows; group chats are added by the group lifecycle.
CREATE TABLE IF NOT EXISTS quality_agent_conversation_binding (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    conversation_id INT8 NOT NULL REFERENCES quality_agent_conversation(id) ON DELETE CASCADE,
    channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
    external_chat_id TEXT NOT NULL,
    -- 1 P2P, 2 GROUP (QualityAgentConversationBindingChatType).
    external_chat_type INT2 NOT NULL DEFAULT 2,
    external_chat_mode TEXT NOT NULL DEFAULT '',
    external_tenant_key TEXT NOT NULL DEFAULT '',
    -- 1 PENDING, 2 ACTIVE, 3 SUSPENDED, 4 REVOKED (QualityAgentConversationBindingStatus).
    status INT2 NOT NULL DEFAULT 1,
    -- 1 READ_ONLY, 2 COLLABORATE (QualityAgentConversationBindingPolicy).
    policy INT2 NOT NULL DEFAULT 1,
    -- 1 ALL, 2 OWNER_ALL, 3 MENTION_ONLY (QualityAgentConversationWakePolicy).
    wake_policy INT2 NOT NULL DEFAULT 1,
    -- 1 FULL_ROOM, 2 RELEVANT_ONLY (QualityAgentConversationStoragePolicy).
    storage_policy INT2 NOT NULL DEFAULT 1,
    allow_guests BOOLEAN NOT NULL DEFAULT FALSE,
    added_by_external_id TEXT NOT NULL DEFAULT '',
    approved_by_principal_id INT4 REFERENCES principal(id) ON DELETE SET NULL,
    approved_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    last_event_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_conversation_binding_resource
    ON quality_agent_conversation_binding(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_conversation_binding_conversation
    ON quality_agent_conversation_binding(conversation_id)
    WHERE status IN (1, 2, 3);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_conversation_binding_external
    ON quality_agent_conversation_binding(channel_id, external_chat_id)
    WHERE status IN (1, 2, 3);
CREATE INDEX IF NOT EXISTS idx_quality_agent_conversation_binding_channel
    ON quality_agent_conversation_binding(channel_id, status);
COMMENT ON TABLE quality_agent_conversation_binding IS 'External chat to quality-agent conversation binding and its access policy';
COMMENT ON COLUMN quality_agent_conversation_binding.status IS 'Stored as QualityAgentConversationBindingStatus (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_conversation_binding.policy IS 'Stored as QualityAgentConversationBindingPolicy (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_conversation_binding.wake_policy IS 'Stored as QualityAgentConversationWakePolicy (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_conversation_binding.storage_policy IS 'Stored as QualityAgentConversationStoragePolicy (proto/store/store/agent_im.proto)';

-- The only identity resolution path: (channel_id, open_id) -> principal_id.
-- union_id is stored as an auxiliary fact and never grants access by itself.
CREATE TABLE IF NOT EXISTS quality_agent_external_identity (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
    tenant_key TEXT NOT NULL DEFAULT '',
    open_id TEXT NOT NULL,
    union_id TEXT NOT NULL DEFAULT '',
    principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    -- Reserved for the guest extension; V1 links only workspace members.
    identity_kind INT2 NOT NULL DEFAULT 1,
    -- 1 ACTIVE, 2 REVOKED (QualityAgentExternalIdentityStatus).
    status INT2 NOT NULL DEFAULT 1,
    display_name TEXT NOT NULL DEFAULT '',
    linked_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    linked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_external_identity_resource
    ON quality_agent_external_identity(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_external_identity_open
    ON quality_agent_external_identity(channel_id, open_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_external_identity_principal
    ON quality_agent_external_identity(channel_id, principal_id)
    WHERE status = 1;
CREATE INDEX IF NOT EXISTS idx_quality_agent_external_identity_principal_all
    ON quality_agent_external_identity(principal_id);
COMMENT ON TABLE quality_agent_external_identity IS 'Feishu identity to product principal mapping; resolved only by channel and open_id';
COMMENT ON COLUMN quality_agent_external_identity.status IS 'Stored as QualityAgentExternalIdentityStatus (proto/store/store/agent_im.proto)';

-- One-time DM link codes. The code is short-lived, single-use, and bound to the
-- channel and principal that requested it. A used code keeps its consumption
-- facts for the audit trail.
CREATE TABLE IF NOT EXISTS quality_agent_link_code (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
    principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    code TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    used_open_id TEXT NOT NULL DEFAULT '',
    used_union_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_link_code_resource
    ON quality_agent_link_code(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_link_code_code
    ON quality_agent_link_code(code);
CREATE INDEX IF NOT EXISTS idx_quality_agent_link_code_principal
    ON quality_agent_link_code(principal_id, channel_id, created_at DESC);
COMMENT ON TABLE quality_agent_link_code IS 'One-time direct-message identity link codes';
