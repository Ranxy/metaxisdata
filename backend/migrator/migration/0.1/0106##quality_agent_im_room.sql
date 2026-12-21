-- Quality-agent IM rooms: one conversation per Owner DM and per bound group, its
-- append-only room history, the per-agent read cursor and thread subscriptions.
-- The room history is what an external channel (Feishu) and the product UI show;
-- the agent's model context stays in quality_agent_message and links to a room
-- message through room_message_id.
CREATE TABLE IF NOT EXISTS quality_agent_conversation (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/qualityAgentConversations/{resource_id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    -- 1 OWNER_DM, 2 GROUP (QualityAgentConversationKind).
    kind INT2 NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    -- Monotonic room version; bumped in the same transaction as its room message.
    version INT8 NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    archived_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_conversation_resource
    ON quality_agent_conversation(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_conversation_owner_dm
    ON quality_agent_conversation(agent_id)
    WHERE archived_at IS NULL AND kind = 1;
CREATE INDEX IF NOT EXISTS idx_quality_agent_conversation_agent
    ON quality_agent_conversation(agent_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_conversation_workspace
    ON quality_agent_conversation(workspace_id, updated_at DESC);
COMMENT ON TABLE quality_agent_conversation IS 'One quality-agent room: the owner DM or one bound external group';
COMMENT ON COLUMN quality_agent_conversation.kind IS 'Stored as QualityAgentConversationKind (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_conversation.version IS 'Monotonic room version, bumped in the room-message insert transaction';
COMMENT ON COLUMN quality_agent_conversation.resource_id IS 'API-facing identity used by conversation APIs';

-- Append-only room history. A room message is the external/user-visible message;
-- the agent transcript row that consumes it points back through room_message_id.
CREATE TABLE IF NOT EXISTS quality_agent_room_message (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    conversation_id INT8 NOT NULL REFERENCES quality_agent_conversation(id) ON DELETE CASCADE,
    workspace_id TEXT COLLATE "C" NOT NULL,
    room_version INT8 NOT NULL,
    -- 1 USER, 2 AGENT, 3 SYSTEM, 4 GUEST, 5 EXTERNAL (QualityAgentRoomSenderKind).
    sender_kind INT2 NOT NULL,
    sender_principal_id INT4 REFERENCES principal(id) ON DELETE SET NULL,
    sender_external_id TEXT NOT NULL DEFAULT '',
    sender_name TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL DEFAULT '',
    -- Stored as QualityAgentRoomMentionList (proto/store/store/agent_im.proto).
    mentions JSONB NOT NULL DEFAULT '{}',
    -- True when the conversation's agent bot was @mentioned in this message.
    mentioned_bot BOOLEAN NOT NULL DEFAULT FALSE,
    -- WEB, FEISHU, ... (channel adapters add values).
    source TEXT NOT NULL DEFAULT 'WEB',
    -- External platform identifiers; empty for product-originated messages.
    external_message_id TEXT NOT NULL DEFAULT '',
    external_thread_id TEXT NOT NULL DEFAULT '',
    external_root_id TEXT NOT NULL DEFAULT '',
    external_reply_to TEXT NOT NULL DEFAULT '',
    -- Canonical thread root (a room message id); NULL for a top-level message.
    thread_root_message_id INT8 REFERENCES quality_agent_room_message(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_room_message_resource
    ON quality_agent_room_message(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_room_message_version
    ON quality_agent_room_message(conversation_id, room_version);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_room_message_external
    ON quality_agent_room_message(conversation_id, external_message_id)
    WHERE external_message_id <> '';
CREATE INDEX IF NOT EXISTS idx_quality_agent_room_message_conversation
    ON quality_agent_room_message(conversation_id, room_version);
CREATE INDEX IF NOT EXISTS idx_quality_agent_room_message_workspace
    ON quality_agent_room_message(workspace_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_room_message_thread
    ON quality_agent_room_message(conversation_id, thread_root_message_id)
    WHERE thread_root_message_id IS NOT NULL;
COMMENT ON TABLE quality_agent_room_message IS 'Append-only room history for one quality-agent conversation';
COMMENT ON COLUMN quality_agent_room_message.sender_kind IS 'Stored as QualityAgentRoomSenderKind (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_room_message.mentions IS 'Stored as QualityAgentRoomMentionList (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_room_message.thread_root_message_id IS 'Canonical root room message of a thread; NULL for a top-level message';

-- How far one agent has processed one room. A missing row is treated as caught
-- up to the conversation's current version (COALESCE to conversation.version),
-- so a newly bound agent does not replay history. The cursor is monotonic.
CREATE TABLE IF NOT EXISTS quality_agent_room_cursor (
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    conversation_id INT8 NOT NULL REFERENCES quality_agent_conversation(id) ON DELETE CASCADE,
    processed_version INT8 NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (agent_id, conversation_id)
);
CREATE INDEX IF NOT EXISTS idx_quality_agent_room_cursor_conversation
    ON quality_agent_room_cursor(conversation_id);
COMMENT ON TABLE quality_agent_room_cursor IS 'Per-agent processed room version; monotonic and the source of truth for unread work';
COMMENT ON COLUMN quality_agent_room_cursor.processed_version IS 'Largest room version the agent has processed; missing row means caught up';

-- Thread subscription + per-thread read cursor. An agent subscribes when it is
-- @mentioned in a thread, replies in it, or starts its root; later replies are
-- relevant and wake it without another @mention. ack_thread advances this cursor.
CREATE TABLE IF NOT EXISTS quality_agent_thread_participant (
    conversation_id INT8 NOT NULL REFERENCES quality_agent_conversation(id) ON DELETE CASCADE,
    thread_root_message_id INT8 NOT NULL REFERENCES quality_agent_room_message(id) ON DELETE CASCADE,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    processed_version INT8 NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (conversation_id, thread_root_message_id, agent_id)
);
CREATE INDEX IF NOT EXISTS idx_quality_agent_thread_participant_agent
    ON quality_agent_thread_participant(agent_id, updated_at DESC);
COMMENT ON TABLE quality_agent_thread_participant IS 'Agent subscriptions to room threads and their per-thread processed cursor';
COMMENT ON COLUMN quality_agent_thread_participant.processed_version IS 'Largest room version the agent has processed in this thread';
