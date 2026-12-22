-- Provider-neutral user IM accounts, channel aliases, provider-level link codes
-- and identity conflict records. Legacy quality_agent_external_identity and
-- quality_agent_link_code are not modified or read by the new paths.

CREATE TABLE IF NOT EXISTS im_account (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    -- 1 FEISHU, 2 DINGTALK, 3 WECOM, 4 SLACK, 5 MSTEAMS (ImProvider).
    provider INT2 NOT NULL,
    -- Trust partition: Feishu tenant_key for STABLE; tenant/app:<app_id> or
    -- app:<app_id> for OPEN_ID_FALLBACK (imidentity.FallbackIssuer).
    issuer TEXT NOT NULL,
    -- Feishu union_id for STABLE; channel open_id for OPEN_ID_FALLBACK.
    subject TEXT NOT NULL,
    -- 1 STABLE, 2 OPEN_ID_FALLBACK (ImAccountSubjectKind).
    subject_kind INT2 NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    -- 1 DM_CODE, 2 MIGRATED, 3 OAUTH (ImAccountLinkMethod).
    link_method INT2 NOT NULL,
    -- 1 ACTIVE, 2 REVOKED (ImAccountStatus).
    status INT2 NOT NULL DEFAULT 1,
    linked_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    linked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_account_resource
    ON im_account(resource_id);
-- One active account per provider/issuer/subject key. Revoked accounts do not
-- occupy the key, so rebinding into a new row keeps the old row for audit.
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_account_active_key
    ON im_account(provider, issuer, subject_kind, subject)
    WHERE status = 1;
CREATE INDEX IF NOT EXISTS idx_im_account_principal
    ON im_account(principal_id, provider);
COMMENT ON TABLE im_account IS 'User-linked IM account; provider/issuer/subject binding, never a login or permission grant';
COMMENT ON COLUMN im_account.provider IS 'Stored as ImProvider (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN im_account.issuer IS 'Trust partition: Feishu tenant_key, or app-scoped tenant/app:<app_id> / app:<app_id> for fallback accounts';
COMMENT ON COLUMN im_account.subject_kind IS 'Stored as ImAccountSubjectKind (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN im_account.link_method IS 'Stored as ImAccountLinkMethod (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN im_account.status IS 'Stored as ImAccountStatus (proto/store/store/agent_im.proto)';

CREATE TABLE IF NOT EXISTS im_account_alias (
    id BIGSERIAL PRIMARY KEY,
    account_id INT8 NOT NULL REFERENCES im_account(id) ON DELETE CASCADE,
    channel_id INT8 NOT NULL REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
    -- Alias namespace. A string like quality_agent_room_message.source, because
    -- provider adapters add kinds; imidentity.AliasKindOpenID is "open_id".
    alias_kind TEXT NOT NULL DEFAULT 'open_id',
    alias TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    -- 1 LINK, 2 OBSERVED, 3 MIGRATED (ImAccountAliasOrigin).
    origin INT2 NOT NULL DEFAULT 1,
    -- 1 ACTIVE, 2 REVOKED (ImAccountAliasStatus).
    status INT2 NOT NULL DEFAULT 1,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- Active-only: a revoked alias must not block a later rebind.
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_account_alias_active
    ON im_account_alias(channel_id, alias_kind, alias)
    WHERE status = 1;
-- One active alias per account per channel. The cross-account "one principal per
-- channel" rule stays transactional in the link/resolver, because principal_id
-- lives on im_account.
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_account_alias_account_channel
    ON im_account_alias(account_id, channel_id)
    WHERE status = 1;
CREATE INDEX IF NOT EXISTS idx_im_account_alias_account
    ON im_account_alias(account_id);
CREATE INDEX IF NOT EXISTS idx_im_account_alias_channel
    ON im_account_alias(channel_id);
COMMENT ON TABLE im_account_alias IS 'Channel-local external user id resolved to one IM account; deleting a channel deletes only its aliases';
COMMENT ON COLUMN im_account_alias.alias_kind IS 'Alias namespace: open_id today; future providers may use staff_id, user_id or channel_user_id';
COMMENT ON COLUMN im_account_alias.origin IS 'Stored as ImAccountAliasOrigin (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN im_account_alias.status IS 'Stored as ImAccountAliasStatus (proto/store/store/agent_im.proto)';

CREATE TABLE IF NOT EXISTS im_link_code (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    -- Provider-level code: redeemable on any channel of this provider.
    provider INT2 NOT NULL,
    code TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    used_channel_id INT8 REFERENCES quality_agent_channel(id) ON DELETE SET NULL,
    used_account_id INT8 REFERENCES im_account(id) ON DELETE SET NULL,
    -- Set when a newer code replaces this unused code. A partial unique index
    -- cannot use "expires_at > NOW()" (NOW() is not immutable), so this column
    -- carries the one-live-code invariant with a DB-enforced partial unique.
    superseded_at TIMESTAMPTZ,
    -- Optional D1-B / channel-scoped narrowing; NULL for the D1 provider-level flow.
    target_channel_id INT8 REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
    target_issuer TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_link_code_resource ON im_link_code(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_link_code_code ON im_link_code(code);
-- At most one unused, non-superseded code per principal and provider.
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_link_code_live
    ON im_link_code(principal_id, provider)
    WHERE used_at IS NULL AND superseded_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_im_link_code_principal
    ON im_link_code(principal_id, provider, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_im_link_code_target_channel
    ON im_link_code(target_channel_id)
    WHERE target_channel_id IS NOT NULL;
COMMENT ON TABLE im_link_code IS 'Provider-level one-time IM link codes; only this table is redeemable after P1a-2';
COMMENT ON COLUMN im_link_code.provider IS 'Stored as ImProvider (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN im_link_code.superseded_at IS 'Set when a newer code replaces this unused code; keeps one live code per principal and provider';
COMMENT ON COLUMN im_link_code.target_channel_id IS 'Optional channel restriction for channel-scoped codes; NULL means any channel of the provider';

CREATE TABLE IF NOT EXISTS im_identity_conflict (
    id BIGSERIAL PRIMARY KEY,
    -- 1 MIGRATION_CROSS_PRINCIPAL, 2 ALIAS_STABLE_MISMATCH,
    -- 3 PRINCIPAL_ALIAS_CONFLICT (ImIdentityConflictKind).
    kind INT2 NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    -- Provenance only, no FKs: the report survives channel deletion and the
    -- legacy tables being dropped.
    channel_id INT8 NOT NULL,
    channel_resource_id TEXT NOT NULL DEFAULT '',
    principal_id INT4,
    legacy_identity_id INT8,
    legacy_identity_resource_id TEXT NOT NULL DEFAULT '',
    tenant_key TEXT NOT NULL DEFAULT '',
    union_id TEXT NOT NULL DEFAULT '',
    -- Runtime resolution evidence; empty/zero for a migration conflict.
    alias_kind TEXT NOT NULL DEFAULT '',
    alias_account_id INT8 NOT NULL DEFAULT 0,
    stable_account_id INT8 NOT NULL DEFAULT 0,
    reason TEXT NOT NULL DEFAULT '',
    occurrences INT4 NOT NULL DEFAULT 1,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- Idempotency for migration rows. Runtime rows carry an empty legacy resource
-- id and are deduplicated by the resolver's upsert key below.
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_identity_conflict_legacy
    ON im_identity_conflict(kind, legacy_identity_resource_id)
    WHERE legacy_identity_resource_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_identity_conflict_runtime
    ON im_identity_conflict(kind, channel_id, alias_account_id, stable_account_id, reason)
    WHERE legacy_identity_resource_id = '';
CREATE INDEX IF NOT EXISTS idx_im_identity_conflict_workspace
    ON im_identity_conflict(workspace_id, first_seen_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_im_identity_conflict_channel
    ON im_identity_conflict(channel_id);
COMMENT ON TABLE im_identity_conflict IS 'Identity conflicts for administrator inspection: legacy cross-principal migration conflicts and runtime resolver conflicts';
COMMENT ON COLUMN im_identity_conflict.kind IS '1 MIGRATION_CROSS_PRINCIPAL, 2 ALIAS_STABLE_MISMATCH, 3 PRINCIPAL_ALIAS_CONFLICT (ImIdentityConflictKind)';

-- Transcript speaker for owner-lane ASK/CHANNEL rows (design 3.10/3.13 P1b-1).
-- Nullable; pre-upgrade and ownerless-admin rows cannot be recovered reliably.
ALTER TABLE quality_agent_message
    ADD COLUMN IF NOT EXISTS sender_principal_id INT4 REFERENCES principal(id) ON DELETE SET NULL;
COMMENT ON COLUMN quality_agent_message.sender_principal_id IS 'Product principal who spoke this ASK/CHANNEL human row; NULL for model/runner/subagent rows and rows whose speaker was not recorded';
-- Data backfill for existing deployments. Kept out of LATEST.sql: a fresh
-- install has no legacy rows. The statements are idempotent so the file can be
-- rerun manually after a rollback.

-- Conservative transcript speaker backfill: only rows already linked to a room
-- USER message that recorded the speaker principal (Feishu owner lane, and
-- product owner turns while an owner pointer existed). Never infer a speaker
-- from the current owner pointer: a transfer or an ownerless-admin turn would
-- be mislabelled.
UPDATE quality_agent_message m
SET sender_principal_id = r.sender_principal_id
FROM quality_agent_room_message r
WHERE m.room_message_id = r.id
  AND m.sender_principal_id IS NULL
  AND m.role = 2
  AND m.origin IN (3, 9)
  AND r.sender_kind = 1
  AND r.sender_principal_id IS NOT NULL;

-- Capture the channel issuer from agreeing legacy identity rows so tenant/
-- issuer validation is effective before the first new event. Do not bump
-- updated_at: the runner restarts a connection when updated_at changes.
UPDATE quality_agent_channel c
SET tenant_key = agg.tenant_key
FROM (
    SELECT e.channel_id, min(btrim(e.tenant_key)) AS tenant_key
    FROM quality_agent_external_identity e
    JOIN principal p ON p.id = e.principal_id
    WHERE e.status = 1 AND p.deleted = FALSE AND btrim(e.tenant_key) <> ''
    GROUP BY e.channel_id
    HAVING count(DISTINCT btrim(e.tenant_key)) = 1
) agg
WHERE c.id = agg.channel_id
  AND btrim(c.tenant_key) = ''
  -- A channel that already has alias rows has been through the new flow (or had
  -- its credentials rotated). Replaying the migration must not re-freeze an old
  -- legacy tenant after a credential change cleared tenant_key.
  AND NOT EXISTS (
      SELECT 1 FROM im_account_alias al WHERE al.channel_id = c.id
  );

-- No ON COMMIT DROP: the file may be rerun manually (psql autocommit would drop
-- an ON COMMIT DROP table between statements). The explicit DROP makes the
-- sequence repeatable inside the migration transaction and in a manual rerun.
DROP TABLE IF EXISTS pg_temp._im_legacy_identity_backfill;
CREATE TEMP TABLE _im_legacy_identity_backfill AS
WITH base AS (
    SELECT e.id,
           e.resource_id,
           e.channel_id,
           c.workspace_id,
           c.resource_id AS channel_resource_id,
           c.provider,
           btrim(c.app_id) AS app_id,
           e.principal_id,
           btrim(e.tenant_key) AS tenant_key,
           btrim(e.union_id) AS union_id,
           btrim(e.open_id) AS open_id,
           e.display_name,
           e.linked_by,
           e.linked_at,
           p.name AS principal_name,
           (p.deleted = FALSE AND p.type = 'END_USER') AS principal_active,
           (btrim(e.tenant_key) <> '' AND btrim(e.union_id) <> '') AS has_stable_key,
           -- Must equal imidentity.FallbackIssuer(tenant, app): empty app yields
           -- empty even when the legacy row carried a tenant.
           (CASE WHEN btrim(c.app_id) = '' THEN ''
                 WHEN btrim(e.tenant_key) <> '' THEN btrim(e.tenant_key) || '/app:' || btrim(c.app_id)
                 ELSE 'app:' || btrim(c.app_id) END) AS fallback_issuer
    FROM quality_agent_external_identity e
    JOIN principal p ON p.id = e.principal_id
    JOIN quality_agent_channel c ON c.id = e.channel_id
    WHERE e.status = 1
      AND e.identity_kind = 1
      AND btrim(e.open_id) <> ''
),
group_counts AS (
    -- Count every legacy principal for the key, including deleted ones: a
    -- deleted user's old link must not silently merge into a live user's
    -- stable account.
    SELECT provider, tenant_key, union_id,
           count(DISTINCT principal_id) AS group_principals
    FROM base
    WHERE has_stable_key
    GROUP BY provider, tenant_key, union_id
)
SELECT b.*, COALESCE(g.group_principals, 1) AS group_principals
FROM base b
LEFT JOIN group_counts g
  ON b.has_stable_key
 AND g.provider = b.provider
 AND g.tenant_key = b.tenant_key
 AND g.union_id = b.union_id;

-- One STABLE account per (provider, issuer, union_id) group. The account's
-- resource id is anchored to the group's smallest legacy row id so a rerun maps
-- to the same resource id (resource ids accept lowercase letters and digits).
WITH stable_groups AS (
    SELECT provider, tenant_key, union_id, principal_id,
           min(id) AS anchor_id,
           max(linked_at) AS linked_at
    FROM _im_legacy_identity_backfill
    WHERE principal_active AND has_stable_key AND group_principals = 1
    GROUP BY provider, tenant_key, union_id, principal_id
),
stable_rep AS (
    SELECT DISTINCT ON (provider, tenant_key, union_id)
           provider, tenant_key, union_id, display_name, principal_name, linked_by
    FROM _im_legacy_identity_backfill
    WHERE principal_active AND has_stable_key AND group_principals = 1
    ORDER BY provider, tenant_key, union_id, linked_at DESC, id DESC
)
INSERT INTO im_account (resource_id, principal_id, provider, issuer, subject,
                        subject_kind, display_name, link_method, status,
                        linked_by, linked_at)
SELECT 'imacct' || g.anchor_id::text,
       g.principal_id, g.provider, g.tenant_key, g.union_id,
       1, COALESCE(NULLIF(btrim(r.display_name), ''), r.principal_name, ''),
       2, 1, r.linked_by, g.linked_at
FROM stable_groups g
JOIN stable_rep r
  ON r.provider = g.provider AND r.tenant_key = g.tenant_key AND r.union_id = g.union_id
ON CONFLICT DO NOTHING;

-- Every remaining live row (empty tenant, empty union, or a cross-principal
-- shared union_id) stays app-scoped and channel-only.
INSERT INTO im_account (resource_id, principal_id, provider, issuer, subject,
                        subject_kind, display_name, link_method, status,
                        linked_by, linked_at)
SELECT 'imacct' || id::text,
       principal_id, provider, fallback_issuer, open_id,
       2, COALESCE(NULLIF(btrim(display_name), ''), principal_name, ''),
       2, 1, linked_by, linked_at
FROM _im_legacy_identity_backfill
WHERE principal_active
  AND NOT (has_stable_key AND group_principals = 1)
  AND fallback_issuer <> ''
ON CONFLICT DO NOTHING;

-- Aliases: one per legacy row. Resolve the account by active key and the same
-- principal. The NOT EXISTS guard keeps a manual rerun from reviving an alias
-- an administrator revoked after the first run.
INSERT INTO im_account_alias (account_id, channel_id, alias_kind, alias,
                              display_name, origin, status, first_seen_at, last_seen_at)
SELECT a.id, e.channel_id, 'open_id', e.open_id,
       COALESCE(NULLIF(btrim(e.display_name), ''), e.principal_name, ''),
       3, 1, e.linked_at, e.linked_at
FROM _im_legacy_identity_backfill e
JOIN im_account a
  ON a.provider = e.provider
 AND a.issuer = e.tenant_key
 AND a.subject_kind = 1
 AND a.subject = e.union_id
 AND a.principal_id = e.principal_id
 AND a.status = 1
WHERE e.principal_active
  AND e.has_stable_key
  AND e.group_principals = 1
  AND NOT EXISTS (
      SELECT 1 FROM im_account_alias existing
      WHERE existing.channel_id = e.channel_id
        AND existing.alias_kind = 'open_id'
        AND existing.alias = e.open_id
  )
ON CONFLICT DO NOTHING;

INSERT INTO im_account_alias (account_id, channel_id, alias_kind, alias,
                              display_name, origin, status, first_seen_at, last_seen_at)
SELECT a.id, e.channel_id, 'open_id', e.open_id,
       COALESCE(NULLIF(btrim(e.display_name), ''), e.principal_name, ''),
       3, 1, e.linked_at, e.linked_at
FROM _im_legacy_identity_backfill e
JOIN im_account a
  ON a.provider = e.provider
 AND a.issuer = e.fallback_issuer
 AND a.subject_kind = 2
 AND a.subject = e.open_id
 AND a.principal_id = e.principal_id
 AND a.status = 1
WHERE e.principal_active
  AND NOT (e.has_stable_key AND e.group_principals = 1)
  AND e.fallback_issuer <> ''
  AND NOT EXISTS (
      SELECT 1 FROM im_account_alias existing
      WHERE existing.channel_id = e.channel_id
        AND existing.alias_kind = 'open_id'
        AND existing.alias = e.open_id
  )
ON CONFLICT DO NOTHING;

-- Cross-principal conflicts: only groups with a trusted (tenant, union) key.
-- One report row per legacy identity row, matching v1 ImIdentityConflict.
INSERT INTO im_identity_conflict (kind, workspace_id, channel_id, channel_resource_id,
                                  principal_id, legacy_identity_id, legacy_identity_resource_id,
                                  tenant_key, union_id, reason)
SELECT 1, e.workspace_id, e.channel_id, e.channel_resource_id,
       e.principal_id, e.id, e.resource_id,
       e.tenant_key, e.union_id, 'migration_cross_principal'
FROM _im_legacy_identity_backfill e
WHERE e.tenant_key <> ''
  AND e.union_id <> ''
  AND e.group_principals > 1
ON CONFLICT DO NOTHING;

DROP TABLE IF EXISTS pg_temp._im_legacy_identity_backfill;
