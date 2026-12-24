-- Clean external identity core: drop the retired IM and IdP-binding tables and
-- replace them with provider-neutral external accounts, identifiers, link codes
-- and identity conflict reports. There is no compatibility layer and no
-- backfill: pre-release rows are discarded by design.
--
-- Mirrors migration/LATEST.sql. Every statement is idempotent so this file can
-- be replayed on top of LATEST.

DROP TABLE IF EXISTS im_identity_conflict;
DROP TABLE IF EXISTS im_link_code;
DROP TABLE IF EXISTS im_account_alias;
DROP TABLE IF EXISTS im_account;
DROP TABLE IF EXISTS principal_idp_binding;
DROP TABLE IF EXISTS quality_agent_link_code;
DROP TABLE IF EXISTS quality_agent_external_identity;

-- OAuth-created accounts can carry a generated placeholder email and may have
-- no password yet.
ALTER TABLE principal
    ADD COLUMN IF NOT EXISTS email_generated BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS password_set BOOLEAN NOT NULL DEFAULT TRUE;
COMMENT ON COLUMN principal.email_generated IS 'TRUE when the email is a generated OAuth placeholder that outbound mail must skip';
COMMENT ON COLUMN principal.password_set IS 'FALSE until an OAuth-created account sets its first password; the last-login guard counts it as a usable login method only when TRUE';

-- A Feishu self-built application now joins generic OAuth2 as an identity
-- provider type. Re-adding the constraint fails loudly on an unsupported row
-- rather than keeping a type the login path cannot serve.
ALTER TABLE idp DROP CONSTRAINT IF EXISTS idp_type_check;
ALTER TABLE idp ADD CONSTRAINT idp_type_check CHECK (type IN ('OAUTH2', 'FEISHU'));
COMMENT ON COLUMN idp.type IS '1 OAUTH2, 2 FEISHU (IdentityProviderType)';

-- The generic-OAuth2 email-claim signup toggle is retired: every OAuth login
-- uses the same account-resolution path. Remove only that key and keep the rest
-- of the stored profile.
UPDATE setting
SET value = (value::jsonb - 'ssoEmailIdentityIdps')::text
WHERE name = 'WORKSPACE_PROFILE'
  AND value LIKE '%ssoEmailIdentityIdps%';

-- A product user's external accounts: stable (provider, issuer, subject) key,
-- login capability and Agent recognition capability kept separately.
CREATE TABLE IF NOT EXISTS external_account (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL UNIQUE,
    principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    -- 1 FEISHU, 2 IDP (ExternalProvider).
    provider INT2 NOT NULL,
    -- Trust partition: Feishu tenant_key, or the generic IdP's resource_id.
    issuer TEXT NOT NULL,
    -- Feishu union_id, or the generic IdP's mapped subject.
    subject TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    -- 1 ACTIVE, 2 REVOKED (ExternalAccountStatus).
    status INT2 NOT NULL DEFAULT 1,
    login_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    -- 1 OAUTH_LOGIN, 2 OAUTH_CLAIM, 3 OAUTH_BIND, 4 OAUTH_CONNECT (ExternalLoginSource).
    login_source INT2,
    login_linked_at TIMESTAMPTZ,
    recognition_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    -- Same values as login_source plus 5 LINK_CODE (ExternalRecognitionSource).
    recognition_source INT2,
    recognition_linked_at TIMESTAMPTZ,
    linked_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    linked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- One active account per stable provider key; revoked rows do not occupy it.
CREATE UNIQUE INDEX IF NOT EXISTS idx_external_account_active_key
    ON external_account(provider, issuer, subject)
    WHERE status = 1;
CREATE INDEX IF NOT EXISTS idx_external_account_principal
    ON external_account(principal_id, provider);
COMMENT ON TABLE external_account IS 'User-linked external account; provider/issuer/subject identity, login and recognition capabilities';
COMMENT ON COLUMN external_account.provider IS 'Stored as ExternalProvider (proto/store/store/external_identity.proto); 1 FEISHU, 2 IDP';
COMMENT ON COLUMN external_account.issuer IS 'Trust partition: Feishu tenant_key or the generic OAuth2 IdP resource_id';
COMMENT ON COLUMN external_account.subject IS 'Stable platform subject: Feishu union_id or the generic OAuth2 IdP mapped subject';
COMMENT ON COLUMN external_account.status IS 'Stored as ExternalAccountStatus (proto/store/store/external_identity.proto); 1 ACTIVE, 2 REVOKED';
COMMENT ON COLUMN external_account.login_source IS 'Stored as ExternalLoginSource (proto/store/store/external_identity.proto); 1 OAUTH_LOGIN, 2 OAUTH_CLAIM, 3 OAUTH_BIND, 4 OAUTH_CONNECT';
COMMENT ON COLUMN external_account.recognition_source IS 'Stored as ExternalRecognitionSource (proto/store/store/external_identity.proto); 1 OAUTH_LOGIN, 2 OAUTH_CLAIM, 3 OAUTH_BIND, 4 OAUTH_CONNECT, 5 LINK_CODE';

-- App- or channel-scoped identifiers. An OAuth app open_id and a channel app
-- open_id are different scopes; exactly one of app_id and channel_id is set.
CREATE TABLE IF NOT EXISTS external_identifier (
    id BIGSERIAL PRIMARY KEY,
    account_id INT8 NOT NULL REFERENCES external_account(id) ON DELETE CASCADE,
    -- OAuth app scope (nullable).
    app_id TEXT,
    -- Channel scope (nullable).
    channel_id INT8 REFERENCES quality_agent_channel(id) ON DELETE CASCADE,
    -- Alias namespace: open_id today.
    alias_kind TEXT NOT NULL DEFAULT 'open_id',
    alias TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    -- 1 OAUTH_LOGIN, 2 OAUTH_CLAIM, 3 OAUTH_BIND, 4 OAUTH_CONNECT, 5 LINK_CODE, 6 OBSERVED (ExternalIdentifierOrigin).
    origin INT2 NOT NULL DEFAULT 1,
    -- 1 ACTIVE, 2 REVOKED (ExternalAccountStatus).
    status INT2 NOT NULL DEFAULT 1,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((app_id IS NOT NULL) <> (channel_id IS NOT NULL))
);
-- Active-only unique scopes: a revoked identifier must not block a later bind.
CREATE UNIQUE INDEX IF NOT EXISTS idx_external_identifier_app_active
    ON external_identifier(app_id, alias_kind, alias)
    WHERE status = 1 AND app_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_external_identifier_channel_active
    ON external_identifier(channel_id, alias_kind, alias)
    WHERE status = 1 AND channel_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_external_identifier_account_app
    ON external_identifier(account_id, app_id, alias_kind)
    WHERE status = 1 AND app_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_external_identifier_account_channel
    ON external_identifier(account_id, channel_id)
    WHERE status = 1 AND channel_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_external_identifier_account
    ON external_identifier(account_id);
CREATE INDEX IF NOT EXISTS idx_external_identifier_channel
    ON external_identifier(channel_id);
COMMENT ON TABLE external_identifier IS 'App- or channel-scoped external identifier resolved to one external account; deleting a channel deletes only its identifiers';
COMMENT ON COLUMN external_identifier.origin IS 'Stored as ExternalIdentifierOrigin (proto/store/store/external_identity.proto); 1 OAUTH_LOGIN, 2 OAUTH_CLAIM, 3 OAUTH_BIND, 4 OAUTH_CONNECT, 5 LINK_CODE, 6 OBSERVED';
COMMENT ON COLUMN external_identifier.status IS 'Stored as ExternalAccountStatus (proto/store/store/external_identity.proto); 1 ACTIVE, 2 REVOKED';

-- Provider-level one-time link codes: redeemable on any channel of the
-- provider and used only to establish Agent recognition.
CREATE TABLE IF NOT EXISTS external_link_code (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL UNIQUE,
    workspace_id TEXT COLLATE "C" NOT NULL,
    principal_id INT4 NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    -- 1 FEISHU, 2 IDP (ExternalProvider).
    provider INT2 NOT NULL,
    code TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    used_channel_id INT8 REFERENCES quality_agent_channel(id) ON DELETE SET NULL,
    used_account_id INT8 REFERENCES external_account(id) ON DELETE SET NULL,
    -- Set when a newer code replaces this unused code. A partial unique index
    -- cannot use "expires_at > NOW()" (NOW() is not immutable), so this column
    -- carries the one-live-code invariant with a DB-enforced partial unique.
    superseded_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- At most one unused, non-superseded code per principal and provider.
CREATE UNIQUE INDEX IF NOT EXISTS idx_external_link_code_live
    ON external_link_code(principal_id, provider)
    WHERE used_at IS NULL AND superseded_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_external_link_code_principal
    ON external_link_code(principal_id, provider, created_at DESC);
COMMENT ON TABLE external_link_code IS 'Provider-level one-time external identity link codes; redeemable only for Agent recognition';
COMMENT ON COLUMN external_link_code.provider IS 'Stored as ExternalProvider (proto/store/store/external_identity.proto); 1 FEISHU, 2 IDP';
COMMENT ON COLUMN external_link_code.superseded_at IS 'Set when a newer code replaces this unused code; keeps one live code per principal and provider';

-- Runtime identity conflicts for administrator inspection. Provenance only, no
-- foreign keys: the report survives channel deletion.
CREATE TABLE IF NOT EXISTS external_identity_conflict (
    id BIGSERIAL PRIMARY KEY,
    -- 1 ALIAS_ISSUER_MISMATCH, 2 ALIAS_STABLE_MISMATCH, 3 PRINCIPAL_ALIAS_CONFLICT (ExternalIdentityConflictKind).
    kind INT2 NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    channel_id INT8 NOT NULL,
    channel_resource_id TEXT NOT NULL DEFAULT '',
    principal_id INT4,
    alias_kind TEXT NOT NULL DEFAULT '',
    alias_account_id INT8 NOT NULL DEFAULT 0,
    stable_account_id INT8 NOT NULL DEFAULT 0,
    reason TEXT NOT NULL DEFAULT '',
    occurrences INT4 NOT NULL DEFAULT 1,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_external_identity_conflict_runtime
    ON external_identity_conflict(kind, channel_id, alias_account_id, stable_account_id, reason);
CREATE INDEX IF NOT EXISTS idx_external_identity_conflict_workspace
    ON external_identity_conflict(workspace_id, first_seen_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_external_identity_conflict_channel
    ON external_identity_conflict(channel_id);
COMMENT ON TABLE external_identity_conflict IS 'External identity conflicts for administrator inspection; runtime rows only, never raw platform identifiers';
COMMENT ON COLUMN external_identity_conflict.kind IS 'Stored as ExternalIdentityConflictKind (proto/store/store/external_identity.proto); 1 ALIAS_ISSUER_MISMATCH, 2 ALIAS_STABLE_MISMATCH, 3 PRINCIPAL_ALIAS_CONFLICT';
