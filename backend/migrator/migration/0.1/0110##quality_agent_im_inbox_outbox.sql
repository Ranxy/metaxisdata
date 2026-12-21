-- Durable inbound event inbox and outbound message queue for agent channels.
-- The inbox accepts a retried event once; the outbox assigns each logical
-- message chunk a deterministic uuid so a retry cannot duplicate a send.
CREATE TABLE IF NOT EXISTS quality_agent_channel_event (
    id BIGSERIAL PRIMARY KEY,
    channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
    event_id TEXT NOT NULL,
    event_type TEXT NOT NULL DEFAULT '',
    external_message_id TEXT NOT NULL DEFAULT '',
    external_chat_id TEXT NOT NULL DEFAULT '',
    external_open_id TEXT NOT NULL DEFAULT '',
    -- The raw event payload as received (bounded by the adapter before insert).
    payload JSONB NOT NULL DEFAULT '{}',
    -- 1 RECEIVED, 2 PROCESSING, 3 PROCESSED, 4 IGNORED, 5 FAILED (QualityAgentChannelEventStatus).
    status INT2 NOT NULL DEFAULT 1,
    attempts INT4 NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_error TEXT NOT NULL DEFAULT '',
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_channel_event_event
    ON quality_agent_channel_event(channel_id, event_id);
CREATE INDEX IF NOT EXISTS idx_quality_agent_channel_event_pending
    ON quality_agent_channel_event(status, next_attempt_at);
CREATE INDEX IF NOT EXISTS idx_quality_agent_channel_event_received
    ON quality_agent_channel_event(channel_id, received_at DESC);
COMMENT ON TABLE quality_agent_channel_event IS 'Inbound channel event inbox and deduplication record';
COMMENT ON COLUMN quality_agent_channel_event.status IS 'Stored as QualityAgentChannelEventStatus (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_channel_event.payload IS 'Raw event JSON; contains no token in the stored form';

CREATE TABLE IF NOT EXISTS quality_agent_outbound_message (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    conversation_id INT8 REFERENCES quality_agent_conversation(id) ON DELETE CASCADE,
    transcript_message_id INT8 REFERENCES quality_agent_message(id) ON DELETE SET NULL,
    room_message_id INT8 REFERENCES quality_agent_room_message(id) ON DELETE SET NULL,
    channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
    conversation_binding_id INT8 REFERENCES quality_agent_conversation_binding(id) ON DELETE SET NULL,
    external_chat_id TEXT NOT NULL,
    -- Reply target (external message id); empty sends a new chat message.
    reply_to_external_id TEXT NOT NULL DEFAULT '',
    reply_in_thread BOOLEAN NOT NULL DEFAULT FALSE,
    -- 1 TEXT, 2 CARD (QualityAgentOutboundKind).
    kind INT2 NOT NULL DEFAULT 1,
    content TEXT NOT NULL,
    chunk_index INT4 NOT NULL DEFAULT 0,
    chunk_count INT4 NOT NULL DEFAULT 1,
    idempotency_key TEXT NOT NULL,
    -- Feishu's uuid idempotency key; unique per chunk and retry-stable.
    uuid TEXT NOT NULL,
    include_owner_link BOOLEAN NOT NULL DEFAULT FALSE,
    -- 1 PENDING, 2 SENDING, 3 SENT, 4 FAILED, 5 CANCELLED (QualityAgentOutboundState).
    state INT2 NOT NULL DEFAULT 1,
    attempts INT4 NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_error TEXT NOT NULL DEFAULT '',
    external_message_id TEXT NOT NULL DEFAULT '',
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_outbound_message_resource
    ON quality_agent_outbound_message(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_outbound_message_idempotency
    ON quality_agent_outbound_message(idempotency_key, chunk_index);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_outbound_message_uuid
    ON quality_agent_outbound_message(uuid);
CREATE INDEX IF NOT EXISTS idx_quality_agent_outbound_message_due
    ON quality_agent_outbound_message(state, next_attempt_at);
CREATE INDEX IF NOT EXISTS idx_quality_agent_outbound_message_conversation
    ON quality_agent_outbound_message(conversation_id, id);
CREATE INDEX IF NOT EXISTS idx_quality_agent_outbound_message_external
    ON quality_agent_outbound_message(channel_id, external_message_id)
    WHERE external_message_id <> '';
CREATE INDEX IF NOT EXISTS idx_quality_agent_outbound_message_transcript
    ON quality_agent_outbound_message(transcript_message_id)
    WHERE transcript_message_id IS NOT NULL;
COMMENT ON TABLE quality_agent_outbound_message IS 'Durable outbound message queue for external channels';
COMMENT ON COLUMN quality_agent_outbound_message.state IS 'Stored as QualityAgentOutboundState (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_outbound_message.kind IS 'Stored as QualityAgentOutboundKind (proto/store/store/agent_im.proto)';
