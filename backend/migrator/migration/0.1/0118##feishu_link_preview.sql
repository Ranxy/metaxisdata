-- Feishu link preview: per-workspace app preview tokens, refresh bookkeeping
-- and the viewers a refresh targets. A preview token is stored hashed as the
-- lookup key and encrypted with the deployment data key, because a
-- preview_token is a capability to update the preview. Viewers are capped at
-- the 100 most recent per token by the store so a group message cannot grow the
-- row without bound. Tokens are pruned by created_at.
--
-- Mirrors migration/LATEST.sql. Every statement is idempotent so this file can
-- be replayed on top of LATEST.

CREATE TABLE IF NOT EXISTS feishu_link_preview (
    id BIGSERIAL PRIMARY KEY,
    workspace_id TEXT COLLATE "C" NOT NULL,
    -- The Feishu app that received the preview callback; token scope.
    app_id TEXT NOT NULL,
    -- The resource whose preview is refreshed: issue or report.
    resource_kind TEXT NOT NULL CHECK (resource_kind IN ('issue', 'report')),
    -- Bare resource id, without the workspace prefix.
    resource_id TEXT COLLATE "C" NOT NULL,
    -- Hex SHA-256 of the preview_token: lookup key and part of the encryption AAD.
    token_hash TEXT NOT NULL,
    -- preview_token encrypted with the deployment data key; AAD is
    -- "feishuLinkPreview/" + app_id + "/" + token_hash.
    token_ciphertext TEXT NOT NULL,
    refresh_requested_at TIMESTAMPTZ,
    last_refresh_at TIMESTAMPTZ,
    last_refresh_attempt_at TIMESTAMPTZ,
    refresh_attempts INT4 NOT NULL DEFAULT 0,
    last_refresh_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_feishu_link_preview_token
    ON feishu_link_preview(app_id, token_hash);
CREATE INDEX IF NOT EXISTS idx_feishu_link_preview_resource
    ON feishu_link_preview(resource_kind, resource_id);
-- The refresh worker scans requested rows oldest request first.
CREATE INDEX IF NOT EXISTS idx_feishu_link_preview_refresh
    ON feishu_link_preview(refresh_requested_at, id)
    WHERE refresh_requested_at IS NOT NULL;
-- Retention prunes by created_at.
CREATE INDEX IF NOT EXISTS idx_feishu_link_preview_created
    ON feishu_link_preview(created_at);
COMMENT ON TABLE feishu_link_preview IS 'Feishu inline link preview tokens and refresh bookkeeping per workspace app and resource';
COMMENT ON COLUMN feishu_link_preview.resource_kind IS 'Resource whose preview is refreshed: issue or report';
COMMENT ON COLUMN feishu_link_preview.token_hash IS 'Hex SHA-256 of the preview_token; lookup key and AAD binding';
COMMENT ON COLUMN feishu_link_preview.token_ciphertext IS 'preview_token encrypted with the deployment data key; AAD feishuLinkPreview/{app_id}/{token_hash}';
COMMENT ON COLUMN feishu_link_preview.refresh_requested_at IS 'When the resource changed; cleared by a successful refresh that started at or after it';
COMMENT ON COLUMN feishu_link_preview.last_refresh_attempt_at IS 'Start time of the last refresh attempt; gates the 5s/30s retry backoff';
COMMENT ON COLUMN feishu_link_preview.refresh_attempts IS 'Consecutive attempts since the last state change or successful refresh';
COMMENT ON COLUMN feishu_link_preview.last_refresh_error IS 'Last batch_update failure; empty after a success or a new state change';

CREATE TABLE IF NOT EXISTS feishu_link_preview_viewer (
    id BIGSERIAL PRIMARY KEY,
    preview_id BIGINT NOT NULL REFERENCES feishu_link_preview(id) ON DELETE CASCADE,
    -- Feishu open_id of the viewer within the preview app; never logged.
    open_id TEXT NOT NULL,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_feishu_link_preview_viewer_open
    ON feishu_link_preview_viewer(preview_id, open_id);
CREATE INDEX IF NOT EXISTS idx_feishu_link_preview_viewer_recent
    ON feishu_link_preview_viewer(preview_id, last_seen_at DESC, open_id);
COMMENT ON TABLE feishu_link_preview_viewer IS 'Viewers who saw one Feishu link preview; the store keeps the 100 most recent per preview';
COMMENT ON COLUMN feishu_link_preview_viewer.open_id IS 'Feishu open_id of the viewer within the preview app; never logged';
