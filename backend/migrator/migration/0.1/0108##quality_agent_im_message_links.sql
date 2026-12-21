-- Link an Owner-lane transcript row back to the room message it consumes or
-- produces, and retain the external sender identifier for rows whose sender has
-- no product principal (guests/external users). Existing rows stay valid with
-- both columns NULL/empty.
ALTER TABLE quality_agent_message
    ADD COLUMN IF NOT EXISTS room_message_id INT8 REFERENCES quality_agent_room_message(id) ON DELETE SET NULL;
ALTER TABLE quality_agent_message
    ADD COLUMN IF NOT EXISTS sender_external_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_quality_agent_message_room
    ON quality_agent_message(room_message_id)
    WHERE room_message_id IS NOT NULL;

COMMENT ON COLUMN quality_agent_message.room_message_id IS 'The room message this context row was derived from; NULL for internal model/runner rows';
COMMENT ON COLUMN quality_agent_message.sender_external_id IS 'External platform sender id (e.g. Feishu open_id) for a guest/external row; empty when the sender has a principal';
COMMENT ON COLUMN quality_agent_message.audience IS '1 OWNER, 2 INTERNAL, 3 CONVERSATION (QualityAgentMessageAudience)';
COMMENT ON COLUMN quality_agent_message.origin IS 'Stored as QualityAgentMessageOrigin (proto/store/store/data_quality.proto); CHANNEL = 9';
