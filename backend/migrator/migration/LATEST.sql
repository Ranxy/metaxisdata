-- idp stores generic identity provider.
CREATE TABLE idp (
  id serial PRIMARY KEY,
  resource_id text NOT NULL,
  name text NOT NULL,
  domain text NOT NULL,
  -- Only OAuth2 is implemented; the OIDC/LDAP config messages and enum values
  -- were deleted in the proto surface convergence.
  type text NOT NULL CONSTRAINT idp_type_check CHECK (type IN ('OAUTH2')),
  -- config stores the corresponding configuration of the IdP, which may vary depending on the type of the IdP.
  -- Stored as IdentityProviderConfig (proto/store/store/idp.proto)
  config jsonb NOT NULL DEFAULT '{}'
);

CREATE UNIQUE INDEX idx_idp_unique_resource_id ON idp(resource_id);

ALTER SEQUENCE idp_id_seq RESTART WITH 101;

-- principal
CREATE TABLE principal (
    id serial PRIMARY KEY,
    deleted boolean NOT NULL DEFAULT FALSE,
    created_at timestamptz NOT NULL DEFAULT now(),
    type text NOT NULL CHECK (type IN ('END_USER', 'SYSTEM_BOT', 'SERVICE_ACCOUNT')),
    name text NOT NULL,
    email text NOT NULL,
    password_hash text NOT NULL,
    phone text NOT NULL DEFAULT '',
    -- Stored as UserProfile (proto/store/store/user.proto)
    profile jsonb NOT NULL DEFAULT '{}',
    -- When this user last opened the inbox. The bell's badge counts unread
    -- messages created after this instant, so opening the inbox clears it
    -- without making anything read. NULL means the inbox was never opened,
    -- which reads as "everything unread is new".
    notification_seen_at timestamptz
);

-- Emails are lower-cased on write. The unique expression index is what rejects
-- a concurrent duplicate registration; soft-deleted rows are excluded so a
-- deleted account does not block reusing its address.
CREATE UNIQUE INDEX idx_principal_unique_email ON principal (LOWER(email)) WHERE deleted = FALSE;

-- The identity provider subjects an account may sign in with. A repeat SSO login
-- resolves against this binding, never against the email column, which is
-- mutable. An account can carry several: one workspace can configure more than
-- one provider, and a person (or a migration) may be enrolled in several.
CREATE TABLE principal_idp_binding (
    principal_id integer NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    idp_resource_id text NOT NULL,
    subject text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- One account per provider subject: a subject is one person at that provider.
    PRIMARY KEY (idp_resource_id, subject)
);

CREATE INDEX idx_principal_idp_binding_principal ON principal_idp_binding (principal_id);

-- Access tokens revoked before their expiry, so a logout survives a process-local
-- cache a caller can churn and is visible to every replica. The row is keyed by
-- the token's jti and lives until the token itself expires; the maintenance
-- runner prunes expired rows through idx_revoked_token_expires_at.
CREATE TABLE revoked_token (
    jti text PRIMARY KEY,
    -- The token's own expiry: past it the row can never refuse anything.
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_revoked_token_expires_at ON revoked_token (expires_at);

-- Setting
CREATE TABLE setting (
    id serial PRIMARY KEY,
    -- name: AUTH_SECRET, BRANDING_LOGO, WORKSPACE_ID, WORKSPACE_PROFILE,
    -- PASSWORD_RESTRICTION, ENVIRONMENT, ENCRYPTION_KEY, EMAIL
    -- Enum: SettingName (proto/store/store/setting.proto)
    name text NOT NULL,
    -- value is deliberately text, not JSONB: it is polymorphic per name.
    -- WORKSPACE_PROFILE, PASSWORD_RESTRICTION, ENVIRONMENT and EMAIL hold the
    -- protojson encoding of their store message, while AUTH_SECRET,
    -- BRANDING_LOGO and WORKSPACE_ID hold a bare string that is not valid
    -- JSON on its own. ENCRYPTION_KEY holds a bare base64 data key, or a
    -- "v1:"-prefixed AES-256-GCM ciphertext of it when the deployment
    -- configured METAXISDATA_ENCRYPTION_KEY.
    value text NOT NULL
);

CREATE UNIQUE INDEX idx_setting_unique_name ON setting(name);

ALTER SEQUENCE setting_id_seq RESTART WITH 101;


-- Policy
-- policy stores the workspace IAM policy; only the WORKSPACE/IAM row is used.
CREATE TABLE policy (
    id serial PRIMARY KEY,
    enforce boolean NOT NULL DEFAULT TRUE,
    updated_at timestamptz NOT NULL DEFAULT now(),
    -- resource_type: only WORKSPACE is produced now.
    resource_type text NOT NULL,
    -- resource: resource name in format like "environments/{environment}", "projects/{project}", etc.
    resource TEXT NOT NULL,
    -- type: only IAM is produced now.
    type text NOT NULL,
    -- Stored as IamPolicy (proto/store/store/policy.proto) for workspace IAM rows.
    payload jsonb NOT NULL DEFAULT '{}',
    inherit_from_parent boolean NOT NULL DEFAULT TRUE
);

CREATE UNIQUE INDEX idx_policy_unique_resource_type_resource_type ON policy(resource_type, resource, type);

ALTER SEQUENCE policy_id_seq RESTART WITH 101;


CREATE TABLE user_group (
  email text PRIMARY KEY,
  name text NOT NULL,
  description text NOT NULL DEFAULT '',
  -- Stored as GroupPayload (proto/store/store/group.proto)
  payload jsonb NOT NULL DEFAULT '{}'
);


-- Role
-- role stores custom IAM roles: the permission bundles an operator defines
-- alongside the predefined workspaceAdmin/workspaceMember roles, which live in
-- Go (backend/store/predefined_roles.go) and never get a row here.
CREATE TABLE role (
    resource_id text PRIMARY KEY,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    -- Stored as RolePermissions (proto/store/store/role.proto)
    permissions jsonb NOT NULL DEFAULT '{}'
);

-- Scoped IAM grants: a role bound to one principal at one resource subtree. The
-- workspace IAM policy remains the root; a grant here is additive and covers the
-- resource plus every descendant. Only time-only conditions are stored.
CREATE TABLE IF NOT EXISTS iam_grant (
    id BIGSERIAL PRIMARY KEY,
    -- workspace/instance/database/table/quality_rule/... (resource.Type name).
    resource_type TEXT COLLATE "C" NOT NULL,
    -- Empty for the workspace, a metadata GUID prefix for metadata, the resource id otherwise.
    resource_id TEXT COLLATE "C" NOT NULL DEFAULT '',
    -- Format: roles/{role}
    role TEXT COLLATE "C" NOT NULL,
    -- Format: users/{id}, groups/{email}, or allUsers.
    member TEXT COLLATE "C" NOT NULL CHECK (member <> 'allUsers'),
    -- CEL over request.time; empty is unconditional.
    condition TEXT NOT NULL DEFAULT '',
    created_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_iam_grant_unique
    ON iam_grant(resource_type, resource_id, role, member, condition);
CREATE INDEX IF NOT EXISTS idx_iam_grant_member_resource
    ON iam_grant(member, resource_type);
CREATE INDEX IF NOT EXISTS idx_iam_grant_resource
    ON iam_grant(resource_type, resource_id);
COMMENT ON TABLE iam_grant IS 'Resource-scoped IAM grant: a role bound to a member at one resource subtree; additive to the workspace policy';



-- Default system account id is 1.
INSERT INTO principal (id, type, name, email, password_hash) VALUES (1, 'SYSTEM_BOT', 'SYSTEM', 'support@example.com', '');

ALTER SEQUENCE principal_id_seq RESTART WITH 101;


-- Instance
CREATE TABLE instance (
    id serial PRIMARY KEY,
    deleted boolean NOT NULL DEFAULT FALSE,
    environment text,
    resource_id text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}'
);

CREATE UNIQUE INDEX idx_instance_unique_resource_id ON instance(resource_id);

ALTER SEQUENCE instance_id_seq RESTART WITH 101;


-- db stores the databases for a particular instance
-- data is synced periodically from the instance
CREATE TABLE db (
    id serial PRIMARY KEY,
    deleted boolean NOT NULL DEFAULT FALSE,
    instance text NOT NULL REFERENCES instance(resource_id),
    name text NOT NULL,
    environment text,
    metadata jsonb NOT NULL DEFAULT '{}'
);

CREATE UNIQUE INDEX idx_db_unique_instance_name ON db(instance, name);

ALTER SEQUENCE db_id_seq RESTART WITH 101;

-- meta registry for all metadata resources global_id and guid
-- meta_registry_resource holds one row per metadata object; metadata is the
-- protojson form of the proto/store message named by object_type.
--
-- search_text is a stored generated column holding exactly the name/title/
-- comment/userComment fields of the row's inner metadata object, so the search
-- predicate can be a plain `search_text ILIKE '%x%'` served by the trigram GIN
-- index below instead of a sequential scan over a LATERAL jsonb_each.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE OR REPLACE FUNCTION meta_registry_search_text(metadata jsonb) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT COALESCE(string_agg(field, ' '), '')
    FROM jsonb_each(metadata) AS e(key, inner_meta)
    CROSS JOIN LATERAL (
        VALUES (inner_meta->>'name'), (inner_meta->>'title'),
               (inner_meta->>'comment'), (inner_meta->>'userComment')
    ) AS fields(field)
    WHERE field IS NOT NULL
$$;

CREATE TABLE meta_registry_resource (
    id serial PRIMARY KEY,
    guid text COLLATE "C" NOT NULL,
    object_type int2 NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}',
    meta_hash bytea,
    search_text text GENERATED ALWAYS AS (meta_registry_search_text(metadata)) STORED
);

CREATE UNIQUE INDEX idx_meta_registry_resource_guid_object_type ON meta_registry_resource(guid,object_type);
-- Serves the lineage analyzer's scan by object_type; the unique index above is
-- led by guid and cannot.
CREATE INDEX idx_meta_registry_resource_object_type ON meta_registry_resource(object_type);
CREATE INDEX idx_meta_registry_resource_search_text ON meta_registry_resource USING GIN (search_text gin_trgm_ops);
-- Serves the lineage analyzer's lookup of the name a statement wrote against the
-- spelling the sync registered. guid is COLLATE "C", which lowers ASCII alone, so
-- the folding names the database default collation explicitly.
CREATE INDEX idx_meta_registry_resource_guid_folded ON meta_registry_resource (lower(guid COLLATE "default"));

CREATE TABLE meta_registry_resource_history (
    id BIGSERIAL PRIMARY KEY,
    guid TEXT COLLATE "C" NOT NULL,
    object_type INT2 NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}',
    meta_hash BYTEA,
    valid_from TIMESTAMPTZ NOT NULL,
    valid_to TIMESTAMPTZ
);

CREATE INDEX idx_meta_registry_resource_history_guid_object_type_from ON meta_registry_resource_history(guid, object_type, valid_from DESC);
CREATE UNIQUE INDEX idx_meta_registry_resource_history_open ON meta_registry_resource_history(guid, object_type) WHERE valid_to IS NULL;

ALTER SEQUENCE meta_registry_resource_id_seq RESTART WITH 101;
ALTER SEQUENCE meta_registry_resource_history_id_seq RESTART WITH 101;

-- meta_registry_resource_schema holds the engine's own DDL for a metadata
-- object, keyed by the same (guid, object_type) as meta_registry_resource. It is
-- written by the schema syncer (SHOW CREATE ...) so StarRocks/Doris DDL is
-- exact instead of reconstructed from metadata, and it is deleted in the same
-- transaction as the metadata row. A missing row is normal: the read path falls
-- back to reconstruction.
--
-- schema_hash lets the upsert skip rewriting an unchanged row. Deliberately a
-- separate table: meta_registry_resource is read on every metadata listing and
-- cached, so a wide DDL column there would be loaded (and held in memory) by
-- paths that never need it.
CREATE TABLE meta_registry_resource_schema (
    guid TEXT COLLATE "C" NOT NULL,
    object_type INT2 NOT NULL,
    schema TEXT NOT NULL,
    schema_hash BYTEA NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (guid, object_type)
);

-- meta_registry_schema_fingerprint holds the engine-independent structure
-- fingerprint of a table or view: its ordered columns (name, type, nullability),
-- its primary key, and a view's SQL body. Unlike meta_registry_resource_schema it
-- is written for every engine, because it is derived from the metadata snapshot
-- instead of the engine's DDL. Data quality compares it with the snapshot a check
-- was saved with, so "the shape you were written against has moved" is available
-- on every engine. It is keyed like the metadata row and deleted in the same
-- transaction as it.
CREATE TABLE meta_registry_schema_fingerprint (
    guid TEXT COLLATE "C" NOT NULL,
    object_type INT2 NOT NULL,
    fingerprint BYTEA NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (guid, object_type)
);


-- manual_sql stores user-maintained SQL definitions and their execution context.
CREATE TABLE manual_sql (
    id BIGSERIAL PRIMARY KEY,
    guid TEXT COLLATE "C" NOT NULL,
    deleted BOOLEAN NOT NULL DEFAULT FALSE,
    instance_resource_id TEXT NOT NULL REFERENCES instance(resource_id),
    database_name TEXT NOT NULL,
    schema_name TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    comment TEXT NOT NULL DEFAULT '',
    sql_text TEXT NOT NULL,
    content_search TEXT NOT NULL DEFAULT '',
    search_vector TSVECTOR NOT NULL DEFAULT ''::tsvector,
    created_by TEXT NOT NULL DEFAULT '',
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_manual_sql_database FOREIGN KEY (instance_resource_id, database_name) REFERENCES db(instance, name)
);

CREATE UNIQUE INDEX idx_manual_sql_guid ON manual_sql(guid);
CREATE UNIQUE INDEX idx_manual_sql_scope_name ON manual_sql(instance_resource_id, database_name, name);
CREATE INDEX idx_manual_sql_scope ON manual_sql(instance_resource_id, database_name, schema_name);
CREATE INDEX idx_manual_sql_search_vector ON manual_sql USING GIN(search_vector);

ALTER SEQUENCE manual_sql_id_seq RESTART WITH 101;


-- manual_sql_tag stores normalized tags for exact tag filtering.
CREATE TABLE manual_sql_tag (
    manual_sql_id BIGINT NOT NULL REFERENCES manual_sql(id) ON DELETE CASCADE,
    tag TEXT NOT NULL,
    tag_norm TEXT NOT NULL,
    PRIMARY KEY (manual_sql_id, tag_norm)
);

CREATE INDEX idx_manual_sql_tag_norm_manual_sql_id ON manual_sql_tag(tag_norm, manual_sql_id);


-- manual_sql_attribute stores normalized key/value attributes for exact filtering.
CREATE TABLE manual_sql_attribute (
    manual_sql_id BIGINT NOT NULL REFERENCES manual_sql(id) ON DELETE CASCADE,
    attr_key TEXT NOT NULL,
    attr_value TEXT NOT NULL DEFAULT '',
    attr_key_norm TEXT NOT NULL,
    attr_value_norm TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (manual_sql_id, attr_key_norm)
);

CREATE INDEX idx_manual_sql_attribute_norm ON manual_sql_attribute(attr_key_norm, attr_value_norm, manual_sql_id);


-- column_lineage stores individual column-level lineage edges.
CREATE TABLE column_lineage (
    id BIGSERIAL PRIMARY KEY,
    meta_guid TEXT COLLATE "C" NOT NULL,
    meta_type INT2 NOT NULL,
    source_guid TEXT COLLATE "C" NOT NULL,
    source_column TEXT COLLATE "C" NOT NULL,
    source_type INT2 NOT NULL DEFAULT 0,
    target_guid TEXT COLLATE "C" NOT NULL,
    target_column TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL DEFAULT 0,
    relation_type INT2 NOT NULL DEFAULT 0,
    transformation JSONB NOT NULL DEFAULT '[]',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_column_lineage_meta ON column_lineage(meta_guid, meta_type);
CREATE INDEX idx_column_lineage_source ON column_lineage(source_guid, source_column);
CREATE INDEX idx_column_lineage_target ON column_lineage(target_guid, target_column);
-- One row per distinct edge: two writers replacing the same object's edges at once
-- (the analyzer and OpenLineage revalidation) would otherwise duplicate them. The
-- insertion uses ON CONFLICT DO NOTHING; transformation is not part of the identity.
CREATE UNIQUE INDEX idx_column_lineage_edge ON column_lineage(
    meta_guid,
    meta_type,
    source_guid,
    source_column,
    target_guid,
    target_column,
    relation_type
);


-- column_lineage_version tracks the analysis state per object for change detection.
CREATE TABLE column_lineage_version (
    meta_guid TEXT COLLATE "C" NOT NULL,
    meta_type INT2 NOT NULL,
    meta_hash BYTEA,
    analyzed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    error_message TEXT,
    analyzer_version TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (meta_guid, meta_type)
);


-- external_dataset stores datasets discovered via OpenLineage that are not managed by any instance.
-- The dataset schema stays on the OpenLineage run payload; there is no schema_fields column.
CREATE TABLE external_dataset (
    id BIGSERIAL PRIMARY KEY,
    guid TEXT COLLATE "C" NOT NULL,
    namespace TEXT NOT NULL,
    name TEXT NOT NULL,
    dataset_type TEXT NOT NULL DEFAULT 'unknown',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_external_dataset_guid ON external_dataset(guid);
CREATE INDEX idx_external_dataset_ns_name ON external_dataset(namespace, name);

ALTER SEQUENCE external_dataset_id_seq RESTART WITH 101;


-- openlineage_run stores persisted OpenLineage runs and their raw payload. One
-- row holds one run's latest known state: COMPLETE for a run that finished, and
-- START or FAIL for one that is still going or never got there.
CREATE TABLE openlineage_run (
    id BIGSERIAL PRIMARY KEY,
    guid TEXT COLLATE "C" NOT NULL,
    task_guid TEXT COLLATE "C" NOT NULL,
    run_id TEXT NOT NULL,
    job_namespace TEXT NOT NULL,
    job_name TEXT NOT NULL,
    job_type TEXT NOT NULL DEFAULT '',
    event_type TEXT NOT NULL,
    event_time TIMESTAMPTZ,
    producer TEXT NOT NULL DEFAULT '',
    integration TEXT NOT NULL DEFAULT '',
    processing_type TEXT NOT NULL DEFAULT '',
    parent_job_namespace TEXT NOT NULL DEFAULT '',
    parent_job_name TEXT NOT NULL DEFAULT '',
    parent_run_id TEXT NOT NULL DEFAULT '',
    root_job_namespace TEXT NOT NULL DEFAULT '',
    root_job_name TEXT NOT NULL DEFAULT '',
    root_run_id TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT '',
    input_count INT4 NOT NULL DEFAULT 0,
    output_count INT4 NOT NULL DEFAULT 0,
    has_lineage BOOLEAN NOT NULL DEFAULT FALSE,
    raw_payload JSONB NOT NULL,
    -- The Airflow run log URL the payload's airflow facet advertised, already
    -- run through the http(s) whitelist at ingestion. Links are read from here
    -- so a list request never has to parse a raw payload.
    airflow_run_log_url TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_openlineage_run_guid ON openlineage_run(guid);
CREATE UNIQUE INDEX idx_openlineage_run_unique ON openlineage_run(job_namespace, job_name, job_type, run_id);
CREATE INDEX idx_openlineage_run_event_time ON openlineage_run(event_time DESC NULLS LAST);
CREATE INDEX idx_openlineage_run_job ON openlineage_run(job_namespace, job_name);
CREATE INDEX idx_openlineage_run_task_guid ON openlineage_run(task_guid);

ALTER SEQUENCE openlineage_run_id_seq RESTART WITH 101;


-- openlineage_run_dataset materializes the datasets each persisted run read or
-- wrote, so the dataset pages aggregate in SQL instead of JSON-parsing the raw
-- payload of every recent run. Rows belong to their run: deleting a run (the
-- retention prune, or a redelivery that replaces its row) takes its references
-- with it. schema_fields and column_lineage_fields hold the facet JSON itself,
-- like raw_payload on openlineage_run, not a proto/store message.
CREATE TABLE openlineage_run_dataset (
    id BIGSERIAL PRIMARY KEY,
    run_pk BIGINT NOT NULL REFERENCES openlineage_run(id) ON DELETE CASCADE,
    task_guid TEXT COLLATE "C" NOT NULL,
    namespace TEXT NOT NULL,
    name TEXT NOT NULL,
    -- 'input' for a dataset the run read, 'output' for one it wrote.
    direction TEXT NOT NULL,
    -- The dataset identity the ingestion resolver returned for this reference.
    -- The store derives the task's job->dataset lineage from these without
    -- re-running the resolver; legacy rows start empty and are backfilled.
    dataset_guid TEXT COLLATE "C" NOT NULL DEFAULT '',
    dataset_type INT2 NOT NULL DEFAULT 0,
    has_column_lineage BOOLEAN NOT NULL DEFAULT FALSE,
    schema_fields JSONB,
    column_lineage_fields JSONB,
    event_time TIMESTAMPTZ,
    integration TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_openlineage_run_dataset_unique ON openlineage_run_dataset(run_pk, namespace, name, direction);
CREATE INDEX idx_openlineage_run_dataset_group ON openlineage_run_dataset(namespace, name, event_time DESC NULLS LAST);
CREATE INDEX idx_openlineage_run_dataset_task ON openlineage_run_dataset(task_guid);
CREATE INDEX idx_openlineage_run_dataset_event_time ON openlineage_run_dataset(event_time DESC NULLS LAST);
-- Backfill scans references written before resolved identities were stored.
CREATE INDEX IF NOT EXISTS idx_openlineage_run_dataset_unresolved ON openlineage_run_dataset(namespace, name) WHERE dataset_guid = '';

ALTER SEQUENCE openlineage_run_dataset_id_seq RESTART WITH 101;


-- openlineage_dataset is the per-dataset aggregate, maintained as runs are
-- ingested so the dataset list, its filter menus and the detail's summary read
-- one small row per dataset instead of grouping every reference row on each
-- request. The row exists while the dataset has references: the store removes it
-- when the last reference goes away. ref_count and column_lineage_ref_count
-- count references, the job counts count distinct task GUIDs per direction, and
-- last_seen is the newest event time of the references.
CREATE TABLE openlineage_dataset (
    namespace TEXT NOT NULL,
    name TEXT NOT NULL,
    last_seen TIMESTAMPTZ,
    ref_count BIGINT NOT NULL DEFAULT 0,
    source_job_count INTEGER NOT NULL DEFAULT 0,
    target_job_count INTEGER NOT NULL DEFAULT 0,
    column_lineage_ref_count BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (namespace, name)
);

CREATE INDEX idx_openlineage_dataset_last_seen ON openlineage_dataset(last_seen DESC NULLS LAST);

-- openlineage_dataset_member holds one row per (dataset, kind, value) with the
-- number of references carrying it, which is what makes the aggregate exact
-- under a redelivery: kind is 'task:input' or 'task:output' (value is the task
-- GUID) or 'integration' or 'source' (value is what the runs reported). The job
-- counts are the number of task rows per direction and the arrays the list
-- shows are read from the value rows, so a reference that goes away takes its
-- contribution back out again. The primary key serves both the array reads and
-- the integration/source filters; the longest value it holds is a task GUID,
-- which ingestion already caps below PostgreSQL's index item size.
CREATE TABLE openlineage_dataset_member (
    namespace TEXT NOT NULL,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    value TEXT NOT NULL,
    ref_count BIGINT NOT NULL,
    PRIMARY KEY (namespace, name, kind, value),
    FOREIGN KEY (namespace, name) REFERENCES openlineage_dataset(namespace, name) ON DELETE CASCADE
);


-- openlineage_task stores aggregated task/job-level views derived from persisted runs.
CREATE TABLE openlineage_task (
    id BIGSERIAL PRIMARY KEY,
    guid TEXT COLLATE "C" NOT NULL,
    job_namespace TEXT NOT NULL,
    job_name TEXT NOT NULL,
    job_type TEXT NOT NULL DEFAULT '',
    integration TEXT NOT NULL DEFAULT '',
    processing_type TEXT NOT NULL DEFAULT '',
    parent_job_namespace TEXT NOT NULL DEFAULT '',
    parent_job_name TEXT NOT NULL DEFAULT '',
    root_job_namespace TEXT NOT NULL DEFAULT '',
    root_job_name TEXT NOT NULL DEFAULT '',
    latest_run_guid TEXT COLLATE "C" NOT NULL DEFAULT '',
    latest_run_id TEXT NOT NULL DEFAULT '',
    latest_event_time TIMESTAMPTZ,
    latest_producer TEXT NOT NULL DEFAULT '',
    latest_source TEXT NOT NULL DEFAULT '',
    run_count INT4 NOT NULL DEFAULT 0,
    lineage_run_count INT4 NOT NULL DEFAULT 0,
    -- Whether the task's job->dataset edges have been materialized from its
    -- resolved run references. Legacy tasks start false and are rebuilt once by
    -- the maintenance backfill; ingestion sets it when it rebuilds the edges.
    job_lineage_ready BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_openlineage_task_guid ON openlineage_task(guid);
CREATE UNIQUE INDEX idx_openlineage_task_unique ON openlineage_task(job_namespace, job_name, job_type);
CREATE INDEX idx_openlineage_task_latest_event_time ON openlineage_task(latest_event_time DESC NULLS LAST);
CREATE INDEX idx_openlineage_task_job ON openlineage_task(job_namespace, job_name, job_type);

ALTER SEQUENCE openlineage_task_id_seq RESTART WITH 101;


-- namespace_mapping maps OpenLineage namespaces to internal instances for auto-resolution.
CREATE TABLE namespace_mapping (
    id BIGSERIAL PRIMARY KEY,
    namespace TEXT NOT NULL,
    instance_resource_id TEXT NOT NULL,
    database_name TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_namespace_mapping_namespace ON namespace_mapping(namespace);

ALTER SEQUENCE namespace_mapping_id_seq RESTART WITH 101;


-- openlineage_api_key stores hashed API keys for authenticating OpenLineage event submissions.
-- key_digest is a SHA-256 lookup digest so validation does not have to bcrypt
-- every row; scope_namespace restricts a key to one OpenLineage namespace
-- ('' means unscoped).
CREATE TABLE openlineage_api_key (
    id BIGSERIAL PRIMARY KEY,
    key_hash TEXT NOT NULL,
    masked_key TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    key_digest TEXT,
    scope_namespace TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX idx_openlineage_api_key_hash ON openlineage_api_key(key_hash);
CREATE UNIQUE INDEX idx_openlineage_api_key_digest ON openlineage_api_key(key_digest) WHERE key_digest IS NOT NULL;

ALTER SEQUENCE openlineage_api_key_id_seq RESTART WITH 101;


-- audit_log stores append-only audit events for auditable API calls.
CREATE TABLE audit_log (
    id BIGSERIAL PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    payload JSONB NOT NULL DEFAULT '{}'
);

CREATE INDEX idx_audit_log_created_at ON audit_log(created_at DESC);
CREATE INDEX idx_audit_log_payload_parent ON audit_log((payload->>'parent'));
CREATE INDEX idx_audit_log_payload_method ON audit_log((payload->>'method'));
CREATE INDEX idx_audit_log_payload_resource ON audit_log((payload->>'resource'));
CREATE INDEX idx_audit_log_payload_user ON audit_log((payload->>'user'));
CREATE INDEX idx_audit_log_payload_severity ON audit_log((payload->>'severity'));


-- llm_provider_profile stores user-managed LLM provider profiles.
CREATE TABLE llm_provider_profile (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT UNIQUE NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER SEQUENCE llm_provider_profile_id_seq RESTART WITH 101;


-- explain_sql_cache stores cached LLM explanations for SQL objects.
CREATE TABLE explain_sql_cache (
    id BIGSERIAL PRIMARY KEY,
    cache_key TEXT UNIQUE NOT NULL,
    cache_type INT NOT NULL DEFAULT 0,
    meta_guid TEXT NOT NULL DEFAULT '',
    -- scope is the instance/object prefix the explanation was generated for;
    -- it is part of cache_key and stored separately for inspection.
    scope TEXT NOT NULL DEFAULT '',
    sql_text TEXT NOT NULL DEFAULT '',
    provider TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    explanation_json JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER SEQUENCE explain_sql_cache_id_seq RESTART WITH 101;

-- The maintenance runner prunes expired rows by created_at.
CREATE INDEX idx_explain_sql_cache_created_at ON explain_sql_cache(created_at);


-- llm_debug_log stores full LLM request/response bodies when RuntimeDebug is enabled.
CREATE TABLE llm_debug_log (
    id BIGSERIAL PRIMARY KEY,
    provider TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    -- The feature that made the call (for example explain_sql or dq_rule_draft).
    kind TEXT NOT NULL DEFAULT '',
    -- The caller's correlation id, echoed by the server log and the failure diagnostics.
    correlation_id TEXT NOT NULL DEFAULT '',
    -- The classifier code when the call failed; empty for a successful call.
    error_code TEXT NOT NULL DEFAULT '',
    request_body TEXT NOT NULL DEFAULT '',
    response_body TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER SEQUENCE llm_debug_log_id_seq RESTART WITH 101;

-- The maintenance runner prunes old debug entries by created_at.
CREATE INDEX idx_llm_debug_log_created_at ON llm_debug_log(created_at);
-- A failure's diagnostic carries only the correlation id; look the bodies up by it.
CREATE INDEX idx_llm_debug_log_correlation_id ON llm_debug_log(correlation_id);


-- oauth_client stores RFC 7591 dynamic client registrations for the MCP OAuth
-- 2.1 authorization server, plus the built-in `mxd` row the CLI device login
-- points at (inserted idempotently by EnsureCLIClient; it has no redirect URIs
-- because the device flow, not the browser flow, is its ceremony). A registration
-- is a governance object -- "which application has connected to this workspace" --
-- so it survives a restart, unlike the process-local pending authorization
-- requests.
--
-- client_id is the unique public identifier; the surrogate id is internal. The
-- column names follow the table conventions here: created_at, and last_used_at
-- as in openlineage_api_key. token_endpoint_auth_method stores what the
-- registration requested; only public clients ('none') are accepted today, and
-- the endpoint rather than a CHECK constraint enforces that.
--
-- redirect_uris is a JSON array of strings. It is deliberately not bound to a
-- proto/store message (see the column comment at the end of this file): there
-- is no message for a bare string list, and the value is server-built like
-- explain_sql_cache.explanation_json.
CREATE TABLE IF NOT EXISTS oauth_client (
    id BIGSERIAL PRIMARY KEY,
    client_id TEXT NOT NULL,
    client_name TEXT NOT NULL DEFAULT '',
    redirect_uris JSONB NOT NULL,
    token_endpoint_auth_method TEXT NOT NULL DEFAULT 'none',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_oauth_client_client_id ON oauth_client(client_id);


-- The two refresh-token tables. Both store only the SHA-256 hex digest of the
-- opaque token, never the plaintext, and both are single-use, so concurrent
-- refreshes race and a replayed token resolves to no row. The MCP grant rotates
-- in place (UPDATE ... RETURNING id) because its row id is the connection's
-- stable handle; the web session consumes its row with DELETE ... RETURNING and
-- inserts a replacement. user_id references principal(id) because an account is
-- identified by its principal id, not by its mutable address; deactivation is a
-- soft delete, so the refresh handlers re-read the principal and refuse a
-- deactivated one or a grant older than the last password change.
--
-- oauth_refresh_token is also the durable record of one connected app: one
-- user's authorization of one client. An MCP client is authorized through the
-- OAuth browser flow and a CLI through a device login; kind names which, and the
-- two rotate and revoke identically. resource pins an MCP grant to the
-- `<external_url>/mcp` the user consented to and is empty for a CLI session,
-- which targets the user API; scope is carried forward verbatim so a refresh
-- re-issues the grant as consented. last_tool_call_at is per authorization (the
-- MCP tool path updates it, throttled); client_version and request_ip are
-- display-only facts about the device that opened a CLI session. revoked_at is a
-- soft revocation the management page reads and no path may clear (authorizing
-- again creates a new row); revoked_by is who revoked it, or NULL when the
-- system ended it (a refresh refused for a gone/deactivated principal or a
-- password change).
CREATE TABLE IF NOT EXISTS oauth_refresh_token (
    id BIGSERIAL PRIMARY KEY,
    token_hash TEXT NOT NULL,
    client_id TEXT NOT NULL,
    user_id INTEGER NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    resource TEXT NOT NULL,
    scope TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_tool_call_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    revoked_by INTEGER REFERENCES principal(id) ON DELETE SET NULL,
    kind TEXT NOT NULL DEFAULT 'mcp' CHECK (kind IN ('mcp', 'cli')),
    client_version TEXT NOT NULL DEFAULT '',
    request_ip TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_oauth_refresh_token_hash ON oauth_refresh_token(token_hash);

-- Logout revokes every grant a user holds for one client.
CREATE INDEX IF NOT EXISTS idx_oauth_refresh_token_user_client ON oauth_refresh_token(user_id, client_id);

-- The maintenance runner's TTL prune.
CREATE INDEX IF NOT EXISTS idx_oauth_refresh_token_expires_at ON oauth_refresh_token(expires_at);

-- The connected-apps list is newest first, scoped by user for self-service.
CREATE INDEX IF NOT EXISTS idx_oauth_refresh_token_user_created ON oauth_refresh_token(user_id, created_at DESC);

-- web_refresh_token is the SPA session's rotation state. It carries only the
-- principal and the absolute expiry: the workspace is single tenant, and a
-- refreshed access token is minted from the reloaded principal.
CREATE TABLE IF NOT EXISTS web_refresh_token (
    id BIGSERIAL PRIMARY KEY,
    token_hash TEXT NOT NULL,
    user_id INTEGER NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_web_refresh_token_hash ON web_refresh_token(token_hash);

-- The maintenance runner's TTL prune.
CREATE INDEX IF NOT EXISTS idx_web_refresh_token_expires_at ON web_refresh_token(expires_at);


-- notification is one in-app message for one user: the outcome of a sync
-- operation they asked for, or an ingestion failure the workspace
-- administrators need to see. It is personal data, so unlike every other table
-- its reads are scoped by recipient_id rather than by the workspace.
CREATE TABLE IF NOT EXISTS notification (
    id BIGSERIAL PRIMARY KEY,
    recipient_id INTEGER NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- NULL means unread.
    read_at TIMESTAMPTZ,
    -- Deduplication key of a background notification, empty when the message is
    -- not deduplicated. Format: <event>:<target>:<bucket>.
    dedupe_key TEXT NOT NULL DEFAULT '',
    payload JSONB NOT NULL DEFAULT '{}'
);

-- The inbox lists one user's messages newest first.
CREATE INDEX IF NOT EXISTS idx_notification_recipient_created_at
    ON notification(recipient_id, created_at DESC, id DESC);

-- The unread badge counts without scanning read rows.
CREATE INDEX IF NOT EXISTS idx_notification_recipient_unread
    ON notification(recipient_id) WHERE read_at IS NULL;

-- Suppresses a repeated background notification within its window. Enforced
-- here rather than in process memory so that replicas and restarts share it.
CREATE UNIQUE INDEX IF NOT EXISTS idx_notification_dedupe
    ON notification(recipient_id, dedupe_key) WHERE dedupe_key <> '';


-- schema_migration_history records every applied schema version, one row per
-- migration (and one baseline row for a fresh install). It is the version
-- ledger the migrator (backend/migrator) reads to decide which incremental
-- files under migration/{MAJOR.MINOR}/ are still pending. Created by this file
-- on fresh installs and by the migrator when adopting a pre-framework
-- database; never written by application code.
CREATE TABLE IF NOT EXISTS schema_migration_history (
    id BIGSERIAL PRIMARY KEY,
    version TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_schema_migration_history_unique_version
    ON schema_migration_history (version);

-- JSONB → proto/store message bindings. AGENTS.md treats these column comments
-- as the contract between a JSONB column and the store message it holds, so the
-- cumulative schema carries them; migration/0.1/0009##jsonb_column_comments.sql
-- applies the same statements to existing deployments.
COMMENT ON COLUMN instance.metadata IS 'Stored as Instance (proto/store/store/instance.proto)';
COMMENT ON COLUMN db.metadata IS 'Stored as DatabaseMetadata (proto/store/store/database.proto)';
COMMENT ON COLUMN meta_registry_resource.metadata IS 'Stored as StoredMetadata (proto/store/store/database.proto)';
COMMENT ON COLUMN meta_registry_resource_history.metadata IS 'Stored as StoredMetadata (proto/store/store/database.proto)';
COMMENT ON COLUMN audit_log.payload IS 'Stored as AuditLog (proto/store/store/audit_log.proto)';
COMMENT ON COLUMN notification.payload IS 'Stored as Notification (proto/store/store/notification.proto)';
COMMENT ON COLUMN llm_provider_profile.metadata IS 'Stored as LlmProviderProfile (proto/store/store/llm.proto)';
COMMENT ON COLUMN explain_sql_cache.explanation_json IS 'Server-built JSON ({summary, sections}); not a proto message.';
COMMENT ON COLUMN oauth_client.redirect_uris IS 'Server-built JSON (array of strings); not a proto message.';
COMMENT ON COLUMN openlineage_api_key.key_digest IS 'SHA-256 hex digest of the plaintext key for lookup; key_hash (bcrypt) decides acceptance.';
COMMENT ON COLUMN openlineage_api_key.scope_namespace IS 'OpenLineage namespace this key is scoped to; empty means unrestricted.';

-- application is one application whose statements are reported to the workspace. It is
-- deliberately not a meta registry object: an application has no schema, no columns and
-- no lineage of its own, so it is a plain row rather than a GUID-addressed resource.
CREATE TABLE IF NOT EXISTS application (
    id BIGSERIAL PRIMARY KEY,
    application_id TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    -- Stopping an application rejects its keys and keeps every row it ever reported.
    disabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_application_application_id ON application(application_id);
-- The name is the handle a human uses, so two applications may not share one.
CREATE UNIQUE INDEX IF NOT EXISTS idx_application_name ON application(name);

-- application_sql_api_key is the machine credential an application reports with. One key
-- belongs to exactly one application, and the reported identity comes from the key rather
-- than from the payload: that is what makes it unforgeable. Several keys may be live at
-- once so one can be rotated without a gap.
CREATE TABLE IF NOT EXISTS application_sql_api_key (
    id BIGSERIAL PRIMARY KEY,
    application_id TEXT NOT NULL REFERENCES application(application_id) ON DELETE CASCADE,
    -- bcrypt hash; decides acceptance.
    key_hash TEXT NOT NULL,
    -- SHA-256 of the plaintext key, for an indexed lookup. The bcrypt hash still decides
    -- acceptance; without a lookup column every request would bcrypt-compare against
    -- every live key, and bcrypt is deliberately slow.
    key_digest TEXT NOT NULL,
    masked_key TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    -- Swallows one immediate client retry: a repeat of the last report id that landed whole
    -- is answered with the previous outcome instead of counting twice. A report with a
    -- refusal is not remembered here, because the application has to be able to send that
    -- report again. Empty means no report has landed whole yet.
    last_report_id TEXT NOT NULL DEFAULT '',
    -- Per-key counters, which is what this endpoint keeps instead of one audit row per
    -- request. audit_log is kept forever, so auditing machine traffic would make it grow
    -- with request volume rather than with distinct statements.
    request_count BIGINT NOT NULL DEFAULT 0,
    -- Statements, not entries: an entry carrying a script counts once per statement in it.
    -- The response counts entries, because its results are one per entry.
    statement_accepted_count BIGINT NOT NULL DEFAULT 0,
    statement_rejected_count BIGINT NOT NULL DEFAULT 0
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_application_sql_api_key_digest ON application_sql_api_key(key_digest);
CREATE INDEX IF NOT EXISTS idx_application_sql_api_key_application ON application_sql_api_key(application_id);

-- application_sql is one distinct reported statement. (instance, database, schema,
-- fingerprint) is its identity, so the same statement reported by two applications is one
-- row and one node; which applications ran it lives in application_sql_observation.
-- instance_resource_id carries a foreign key because the report names an existing
-- instance. database_name deliberately does not: an application commonly starts
-- reporting before the metadata sync has reached its database, and refusing those reports
-- would make the endpoint unusable during a rollout.
CREATE TABLE IF NOT EXISTS application_sql (
    id BIGSERIAL PRIMARY KEY,
    guid TEXT COLLATE "C" NOT NULL,
    -- Stable internal identifier. The object's GUID is built from it, so a change to the
    -- fingerprint rules can rewrite the fingerprint without detaching lineage or history.
    application_sql_id TEXT NOT NULL,
    instance_resource_id TEXT NOT NULL REFERENCES instance(resource_id),
    database_name TEXT NOT NULL,
    schema_name TEXT NOT NULL DEFAULT '',
    -- The engine of the reporting instance, cached so the runner and the list filters do
    -- not have to join. It follows the reporting instance's next report; nothing re-reads an
    -- instance's engine on its own.
    engine INT2 NOT NULL,
    -- sha256 of the canonical form. Stored as hex so it can be compared and debugged.
    fingerprint TEXT NOT NULL,
    -- The rule version that produced the fingerprint. A rule change splits one statement
    -- into rows fingerprinted under two versions, and this column is how a deployment finds
    -- out; reconciling them is that change's business, not this schema's.
    fingerprint_version INT2 NOT NULL,
    -- The parameterized statement: every literal is `?` and comments are gone. This is the
    -- only form of a statement that is ever stored.
    sql_text TEXT NOT NULL,
    -- 0 UNKNOWN, 1 READ, 2 WRITE. Written by the runner before the analysis writes the
    -- statement's edges; it is a filter cache, never the source of the classification, so a
    -- failed edge write leaves it set until the next analysis rewrites both.
    kind INT2 NOT NULL DEFAULT 0,
    execution_count BIGINT NOT NULL DEFAULT 0,
    first_seen_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    search_vector TSVECTOR NOT NULL DEFAULT ''::tsvector,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_application_sql_identity ON application_sql(instance_resource_id, database_name, schema_name, fingerprint);
CREATE UNIQUE INDEX IF NOT EXISTS idx_application_sql_guid ON application_sql(guid);
CREATE UNIQUE INDEX IF NOT EXISTS idx_application_sql_application_sql_id ON application_sql(application_sql_id);
CREATE INDEX IF NOT EXISTS idx_application_sql_last_seen ON application_sql(last_seen_at DESC);
CREATE INDEX IF NOT EXISTS idx_application_sql_search_vector ON application_sql USING GIN (search_vector);
CREATE INDEX IF NOT EXISTS idx_application_sql_scope ON application_sql(instance_resource_id, database_name, schema_name);

-- application_sql_observation is one application's own history with one statement: when
-- it first and last ran it, and how many times. The scope is not repeated here because the
-- statement row already fixes it.
CREATE TABLE IF NOT EXISTS application_sql_observation (
    application_sql_id BIGINT NOT NULL REFERENCES application_sql(id) ON DELETE CASCADE,
    application_id TEXT NOT NULL REFERENCES application(application_id) ON DELETE CASCADE,
    execution_count BIGINT NOT NULL DEFAULT 0,
    first_seen_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (application_sql_id, application_id)
);

CREATE INDEX IF NOT EXISTS idx_application_sql_observation_application ON application_sql_observation(application_id);

ALTER SEQUENCE application_id_seq RESTART WITH 101;
ALTER SEQUENCE application_sql_id_seq RESTART WITH 101;
ALTER SEQUENCE application_sql_api_key_id_seq RESTART WITH 101;

-- quality_number_seq allocates the public citation numbers an owner writes as
-- "#125". One sequence serves every numbered table (quality_rule, quality_issue,
-- quality_execution, quality_suggestion): a number is unique across them and is
-- never reused. It is deliberately separate from the row ids, so a citation is
-- not the API identity and does not change when a row is archived.
CREATE SEQUENCE IF NOT EXISTS quality_number_seq;

-- quality_rule is the mutable head of a rule: display metadata, current config,
-- target binding and state. The immutable definition history lives in
-- quality_rule_revision; both are written in one transaction on every edit.
-- Scheduling is not a rule property: quality_target_schedule owns the timer for
-- every enabled rule of one target.
CREATE TABLE IF NOT EXISTS quality_rule (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: the resource name carries this string, not the row id,
    -- and it is never reused.
    resource_id TEXT COLLATE "C" NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    dimension INT2 NOT NULL,
    rule_type INT2 NOT NULL,
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    target_path JSONB NOT NULL DEFAULT '{}',
    -- The target's structure fingerprint when the rule was saved (see
    -- meta_registry_schema_fingerprint). A different current fingerprint means the
    -- target's schema changed and the rule may need review.
    target_meta_hash BYTEA,
    config JSONB NOT NULL DEFAULT '{}',
    severity INT2 NOT NULL,
    -- What a failing result may do: 1 WARN_ONLY, 2 BLOCK. It is behavior, not part
    -- of the definition, so changing it does not bump the revision. The quality
    -- gate reads it; nothing else in the server acts on it.
    enforcement INT2 NOT NULL DEFAULT 1,
    -- 1 ENABLED, 2 PAUSED, 3 ARCHIVED. Only ENABLED rules run on the target schedule.
    state INT2 NOT NULL DEFAULT 1,
    -- How often this check needs to run inside the target's schedule: 0 follows
    -- the target (every cycle), 1 is at most hourly, 2 at most daily, 3 at most
    -- weekly. It is scheduling metadata, not part of the definition, so it is
    -- not revisioned. The target tick stays the floor.
    frequency_tier INT2 NOT NULL DEFAULT 0,
    owner_id INT4 REFERENCES principal(id) ON DELETE SET NULL,
    tags TEXT[] NOT NULL DEFAULT '{}',
    -- Rule-level mute of issue notifications. A muted rule is still executed and
    -- its results are still recorded; only the notifications stop.
    mute_until TIMESTAMPTZ,
    revision INT4 NOT NULL DEFAULT 1,
    created_by INT4,
    updated_by INT4,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted BOOLEAN NOT NULL DEFAULT FALSE,
    -- The public citation number an owner writes as "#42"; allocated from
    -- quality_number_seq, never reused, and not the row id.
    number BIGINT NOT NULL DEFAULT nextval('quality_number_seq')
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_rule_resource_id ON quality_rule(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_rule_number ON quality_rule(number);
CREATE INDEX IF NOT EXISTS idx_quality_rule_target ON quality_rule(target_guid, target_type);
CREATE INDEX IF NOT EXISTS idx_quality_rule_owner ON quality_rule(owner_id);
CREATE INDEX IF NOT EXISTS idx_quality_rule_tags ON quality_rule USING GIN(tags);

-- quality_target_schedule is the one timer for a target's checks. Scheduling is
-- per target, not per rule: when next_run_at comes due, every enabled rule of
-- the target is planned into one dispatch batch. A target row is created with
-- the first rule and stays while the target has rules; next_run_at is NULL while
-- the target has no enabled rule.
CREATE TABLE IF NOT EXISTS quality_target_schedule (
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    -- 15 minutes..7 days. The API validates the range; the runner keeps a minimum
    -- backstop for a malformed row. It is also the value a target falls back to
    -- when it returns from cron to interval mode.
    schedule_interval_seconds INT4 NOT NULL,
    -- A standard five-field cron expression evaluated in schedule_timezone, e.g.
    -- "0 2 * * *". Empty means the target runs on schedule_interval_seconds
    -- instead. When set, the occurrence gap must be at least 15 minutes (no upper
    -- bound).
    schedule_cron TEXT NOT NULL DEFAULT '',
    -- The IANA time zone the cron expression is evaluated in, e.g.
    -- "Asia/Shanghai". Stored resolved, so a later change of the workspace check
    -- time zone does not move an existing target's schedule.
    schedule_timezone TEXT NOT NULL DEFAULT '',
    -- When the scheduler next considers the target due; NULL means its checks are
    -- all paused or archived.
    next_run_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (target_guid, target_type)
);
CREATE INDEX IF NOT EXISTS idx_quality_target_schedule_due ON quality_target_schedule(next_run_at)
    WHERE next_run_at IS NOT NULL;

-- quality_rule_revision is append-only: every semantic edit snapshots target,
-- type, dimension, severity and config, so a result can always be explained by
-- the definition that produced it.
CREATE TABLE IF NOT EXISTS quality_rule_revision (
    id BIGSERIAL PRIMARY KEY,
    rule_id BIGINT NOT NULL REFERENCES quality_rule(id),
    revision INT4 NOT NULL,
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    target_path JSONB NOT NULL DEFAULT '{}',
    target_meta_hash BYTEA,
    dimension INT2 NOT NULL,
    rule_type INT2 NOT NULL,
    severity INT2 NOT NULL,
    config JSONB NOT NULL DEFAULT '{}',
    created_by INT4,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_rule_revision_rule_rev ON quality_rule_revision(rule_id, revision);

-- quality_run is an internal dispatch batch that belongs to one target: the
-- target's checks that became due in one scheduler tick, or a manual selection
-- grouped by target. It is never exposed through the API as a write path; it
-- exists to admit one connection lease per instance, aggregate a storm
-- notification, and cascade retention. target_path is the display snapshot the
-- plan used, so the batch stays readable if the target is later orphaned.
CREATE TABLE IF NOT EXISTS quality_run (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    instance_resource_id TEXT COLLATE "C" NOT NULL DEFAULT '',
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    target_path JSONB NOT NULL DEFAULT '{}',
    -- 1 MANUAL, 2 SCHEDULED.
    trigger INT2 NOT NULL,
    -- Lifecycle: 1 PENDING, 2 RUNNING, 3 COMPLETED, 4 ABANDONED (a batch whose
    -- process was lost across a restart).
    status INT2 NOT NULL,
    -- Rollup of the batch's terminal executions: the worst QualityStatus any of
    -- them reported (1 PASS ... 6 NOT_EVALUATED). NULL while the batch has not
    -- finished.
    outcome INT2,
    counts JSONB NOT NULL DEFAULT '{}',
    -- Principal id of the user who started the batch; NULL for a scheduled one.
    initiator_id INT4,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_run_resource_id ON quality_run(resource_id);
CREATE INDEX IF NOT EXISTS idx_quality_run_started_at ON quality_run(started_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_run_instance_started ON quality_run(instance_resource_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_run_target_started ON quality_run(target_guid, target_type, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_run_status ON quality_run(status);
CREATE INDEX IF NOT EXISTS idx_quality_run_outcome ON quality_run(outcome) WHERE outcome IS NOT NULL;

-- quality_execution is one rule checked once: the durable, user-facing unit of
-- the data quality engine. A batch plans one row per rule (PENDING); the runner
-- marks it RUNNING, then writes the verdict and evidence and marks it COMPLETED.
CREATE TABLE IF NOT EXISTS quality_execution (
    id BIGSERIAL PRIMARY KEY,
    run_id BIGINT NOT NULL REFERENCES quality_run(id) ON DELETE CASCADE,
    rule_id BIGINT NOT NULL REFERENCES quality_rule(id),
    -- The revision that produced this execution, so editing a rule never
    -- rewrites its history.
    rule_revision INT4 NOT NULL,
    rule_engine_version TEXT NOT NULL DEFAULT '',
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    target_path JSONB NOT NULL DEFAULT '{}',
    -- The instance the target lives in; empty for a target that could not be
    -- attributed to one.
    instance_resource_id TEXT COLLATE "C" NOT NULL DEFAULT '',
    -- 1 MANUAL, 2 SCHEDULED.
    trigger INT2 NOT NULL DEFAULT 0,
    -- The scheduled attempt number in the target's current due cycle: 1 for the
    -- first attempt, 2+ for a retry after an abandoned attempt. Manual
    -- executions always use 1.
    attempt INT2 NOT NULL DEFAULT 1,
    -- Principal id of the user who asked for a manual execution; NULL for a
    -- scheduled one.
    initiator_id INT4,
    -- Lifecycle: 1 PENDING, 2 RUNNING, 3 COMPLETED, 4 ABANDONED.
    state INT2 NOT NULL DEFAULT 3,
    -- The quality verdict (1 PASS ... 6 NOT_EVALUATED). 0 until the execution
    -- finishes; an ABANDONED execution never produces one.
    status INT2 NOT NULL DEFAULT 0,
    -- NULL when the check could not produce a value (ERROR or NOT_EVALUATED).
    observed_value DOUBLE PRECISION,
    -- Unit of observed_value: 1 COUNT, 2 RATIO, 3 SECONDS, 4 TIMESTAMP,
    -- 5 NUMBER.
    observed_kind INT2 NOT NULL DEFAULT 0,
    thresholds JSONB NOT NULL DEFAULT '{}',
    failed_rows BIGINT NOT NULL DEFAULT 0,
    total_rows BIGINT NOT NULL DEFAULT 0,
    sampled BOOLEAN NOT NULL DEFAULT FALSE,
    sample_rows BIGINT NOT NULL DEFAULT 0,
    truncated BOOLEAN NOT NULL DEFAULT FALSE,
    sample JSONB NOT NULL DEFAULT '{}',
    executed_sql TEXT NOT NULL DEFAULT '',
    -- The statement that read a cross-table reconciliation's reference side when
    -- that side needed its own connection; empty otherwise.
    reference_executed_sql TEXT NOT NULL DEFAULT '',
    error_code TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    duration_ms INT4 NOT NULL DEFAULT 0,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    -- The target due slot a scheduled execution belongs to; NULL for a manual
    -- execution. A check's run cadence compares slots, not start times, so a tier
    -- equal to the target's own period never skips a cycle.
    scheduled_at TIMESTAMPTZ,
    -- The row count a row_count_change check compared against, and when that
    -- count was measured. NULL for every other rule type and for a first
    -- observation that had no recent baseline to compare with.
    baseline_value DOUBLE PRECISION,
    baseline_time TIMESTAMPTZ,
    -- The public citation number an owner writes as "#4339"; allocated from
    -- quality_number_seq, never reused, and deliberately not the row id the
    -- resource name carries.
    number BIGINT NOT NULL DEFAULT nextval('quality_number_seq')
);
CREATE INDEX IF NOT EXISTS idx_quality_execution_run ON quality_execution(run_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_execution_number ON quality_execution(number);
CREATE INDEX IF NOT EXISTS idx_quality_execution_rule_time ON quality_execution(rule_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_execution_rule_slot ON quality_execution(rule_id, scheduled_at);
CREATE INDEX IF NOT EXISTS idx_quality_execution_target_time ON quality_execution(target_guid, target_type, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_execution_started_at ON quality_execution(started_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_execution_state ON quality_execution(state);
CREATE INDEX IF NOT EXISTS idx_quality_execution_trigger ON quality_execution(trigger);

-- quality_issue is the persistent problem for one rule. The partial unique index
-- is what makes "at most one unresolved issue per rule" true under concurrent
-- runs, retries and notification writes.
CREATE TABLE IF NOT EXISTS quality_issue (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    rule_id BIGINT NOT NULL REFERENCES quality_rule(id),
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    -- 1 OPEN, 2 ACKNOWLEDGED, 3 RESOLVED. The partial unique index below uses
    -- "<> 3" so at most one unresolved issue exists per rule.
    status INT2 NOT NULL,
    severity INT2 NOT NULL,
    first_seen_execution_id BIGINT,
    last_seen_execution_id BIGINT,
    first_seen_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    resolved_at TIMESTAMPTZ,
    resolution_reason INT2,
    resolution_note TEXT NOT NULL DEFAULT '',
    acknowledged_by INT4,
    acknowledged_at TIMESTAMPTZ,
    muted_until TIMESTAMPTZ,
    occurrence_count INT4 NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- The public citation number an owner writes as "#125"; allocated from
    -- quality_number_seq, never reused, and not the row id.
    number BIGINT NOT NULL DEFAULT nextval('quality_number_seq')
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_issue_resource_id ON quality_issue(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_issue_number ON quality_issue(number);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_issue_open_rule ON quality_issue(rule_id) WHERE status <> 3;
CREATE INDEX IF NOT EXISTS idx_quality_issue_status_severity ON quality_issue(status, severity);
CREATE INDEX IF NOT EXISTS idx_quality_issue_target ON quality_issue(target_guid, target_type);

-- column_profile caches the deterministic statistics of the latest profiling of
-- one column. It is an upsert (one row per column), pruned after 7 days.
CREATE TABLE IF NOT EXISTS column_profile (
    id BIGSERIAL PRIMARY KEY,
    table_guid TEXT COLLATE "C" NOT NULL,
    table_type INT2 NOT NULL,
    column_name TEXT COLLATE "C" NOT NULL,
    profile JSONB NOT NULL DEFAULT '{}',
    sample_method TEXT NOT NULL DEFAULT '',
    sample_rows BIGINT NOT NULL DEFAULT 0,
    truncated BOOLEAN NOT NULL DEFAULT FALSE,
    engine_version TEXT NOT NULL DEFAULT '',
    profiled_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_column_profile_target ON column_profile(table_guid, table_type, column_name);
CREATE INDEX IF NOT EXISTS idx_column_profile_profiled_at ON column_profile(profiled_at);

-- column_semantic_label is product data, not synced metadata: it must survive
-- schema sync and is keyed by the table GUID plus the column name (views/MVs
-- have no COLUMN registry row). Only ACCEPTED/manual labels are stored here;
-- pending suggestions live in quality_suggestion.
CREATE TABLE IF NOT EXISTS column_semantic_label (
    id BIGSERIAL PRIMARY KEY,
    table_guid TEXT COLLATE "C" NOT NULL,
    table_type INT2 NOT NULL,
    column_name TEXT COLLATE "C" NOT NULL,
    label INT2 NOT NULL,
    -- 1 MANUAL, 2 LLM.
    source INT2 NOT NULL,
    status INT2 NOT NULL,
    confidence DOUBLE PRECISION NOT NULL DEFAULT 0,
    evidence JSONB NOT NULL DEFAULT '{}',
    accepted_by INT4,
    accepted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_column_semantic_label_target ON column_semantic_label(table_guid, table_type, column_name);
CREATE INDEX IF NOT EXISTS idx_column_semantic_label_label ON column_semantic_label(label);

-- quality_suggestion is the review queue for L1 natural-language drafts and L3
-- profile-driven drafts. Nothing here is a rule: acceptance edits and saves a
-- rule through the normal rule path.
CREATE TABLE IF NOT EXISTS quality_suggestion (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    -- 1 RULE_DRAFT, 2 LABEL.
    kind INT2 NOT NULL,
    -- 1 NATURAL_LANGUAGE, 2 PROFILE.
    source INT2 NOT NULL,
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}',
    -- Deterministic proposal identity. Rows from before identity-keyed queueing
    -- carry a unique "legacy:" value and are never deduplicated.
    signature TEXT COLLATE "C" NOT NULL DEFAULT '',
    -- 1 PENDING, 2 ACCEPTED, 3 REJECTED, 4 SUPERSEDED, 5 WITHDRAWN.
    status INT2 NOT NULL DEFAULT 1,
    provider TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    created_by INT4,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    refreshed_at TIMESTAMPTZ,
    decided_by INT4,
    decided_at TIMESTAMPTZ,
    decision_note TEXT NOT NULL DEFAULT '',
    -- The public citation number an owner writes as "#87"; allocated from
    -- quality_number_seq, never reused, and not the row id.
    number BIGINT NOT NULL DEFAULT nextval('quality_number_seq')
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_suggestion_resource_id ON quality_suggestion(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_suggestion_number ON quality_suggestion(number);
CREATE INDEX IF NOT EXISTS idx_quality_suggestion_status_time ON quality_suggestion(status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_suggestion_target ON quality_suggestion(target_guid, target_type);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_suggestion_pending_signature
    ON quality_suggestion(target_guid, target_type, signature)
    WHERE status = 1;
COMMENT ON COLUMN quality_suggestion.status IS '1 PENDING, 2 ACCEPTED, 3 REJECTED, 4 SUPERSEDED, 5 WITHDRAWN (retracted by its proposing agent)';
COMMENT ON COLUMN quality_suggestion.signature IS 'Deterministic proposal identity: label|<column> or rule|<type>|<sorted columns>|<discriminator>; one PENDING row per (target, signature)';
COMMENT ON COLUMN quality_suggestion.refreshed_at IS 'When a later generation pass refreshed this pending proposal';

-- quality_numbered_entity is the one read of "what is citation number N?". It is
-- a view, not a table: the number lives on the entity row, so there is nothing to
-- write, reconcile or prune, and a deleted entity simply stops resolving. Every
-- numbered table must appear here; adding a kind means adding a branch and the
-- matching QualityReferenceKind value (1 ISSUE, 2 EXECUTION, 3 SUGGESTION,
-- 4 RULE).
CREATE OR REPLACE VIEW quality_numbered_entity AS
    SELECT 1::int2 AS kind, number, id AS entity_id, resource_id,
           target_guid, target_type, first_seen_at AS created_at
      FROM quality_issue
    UNION ALL
    SELECT 2::int2, number, id, NULL::text, target_guid, target_type, started_at
      FROM quality_execution
    UNION ALL
    SELECT 3::int2, number, id, resource_id, target_guid, target_type, created_at
      FROM quality_suggestion
    UNION ALL
    SELECT 4::int2, number, id, resource_id, target_guid, target_type, created_at
      FROM quality_rule;
COMMENT ON VIEW quality_numbered_entity IS
    'Read-only mapping from a public citation number to its entity kind and row id.';

-- quality_suggestion_job is one background AI drafting job. The job fans out over
-- its targets, one LLM analysis per target, and leaves the queued suggestions for
-- human review. It is durable on purpose: the job outlives the browser tab that
-- submitted it, and clients poll it for progress.
CREATE TABLE IF NOT EXISTS quality_suggestion_job (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    -- 1 PENDING, 2 RUNNING, 3 COMPLETED, 4 FAILED, 5 CANCELED.
    status INT2 NOT NULL DEFAULT 1,
    intent TEXT NOT NULL,
    language TEXT NOT NULL DEFAULT '',
    provider TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    targets JSONB NOT NULL DEFAULT '{}',
    -- Hash of intent, language, target snapshot and force flag. One active job per
    -- fingerprint, so re-submitting an identical request is idempotent.
    request_fingerprint TEXT COLLATE "C" NOT NULL DEFAULT '',
    force_regenerate BOOLEAN NOT NULL DEFAULT FALSE,
    cancel_requested BOOLEAN NOT NULL DEFAULT FALSE,
    created_by INT4,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    error TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_suggestion_job_resource_id ON quality_suggestion_job(resource_id);
CREATE INDEX IF NOT EXISTS idx_quality_suggestion_job_status_id ON quality_suggestion_job(status, id);
CREATE INDEX IF NOT EXISTS idx_quality_suggestion_job_created_at ON quality_suggestion_job(created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_suggestion_job_active_fingerprint
    ON quality_suggestion_job(request_fingerprint)
    WHERE status IN (1, 2);
COMMENT ON TABLE quality_suggestion_job IS 'Background AI drafting jobs; each fans out over its targets and queues quality_suggestion rows';
COMMENT ON COLUMN quality_suggestion_job.status IS 'Lifecycle: 1 PENDING, 2 RUNNING, 3 COMPLETED, 4 FAILED, 5 CANCELED';
COMMENT ON COLUMN quality_suggestion_job.request_fingerprint IS 'Hash of intent, language, target snapshot and force flag; one active job per fingerprint';
COMMENT ON COLUMN quality_suggestion_job.force_regenerate IS 'Whether the job re-proposes already decided suggestions';
COMMENT ON COLUMN quality_suggestion_job.targets IS 'Stored as QualitySuggestionJobTargets (proto/store/store/data_quality.proto)';

-- data_quality_llm_cache keeps validated LLM outputs. It is separate from
-- explain_sql_cache because its invalidation axis is rule revision / prompt
-- version / data snapshot, not SQL text.
CREATE TABLE IF NOT EXISTS data_quality_llm_cache (
    cache_key TEXT COLLATE "C" PRIMARY KEY,
    kind INT2 NOT NULL,
    target_guid TEXT COLLATE "C" NOT NULL DEFAULT '',
    provider TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    language TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    result_json JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_data_quality_llm_cache_created_at ON data_quality_llm_cache(created_at);

-- JSONB → proto/store message bindings. AGENTS.md treats a column comment as the
-- contract for what protojson writes into the column, so each JSONB column here
-- names its message.
COMMENT ON COLUMN quality_rule.target_path IS 'Stored as QualityTargetPath (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_rule.config IS 'Stored as QualityRuleConfig (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_rule_revision.target_path IS 'Stored as QualityTargetPath (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_rule_revision.config IS 'Stored as QualityRuleConfig (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_run.counts IS 'Stored as QualityStatusCounts (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_run.target_path IS 'Stored as QualityTargetPath (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_execution.target_path IS 'Stored as QualityTargetPath (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_execution.thresholds IS 'Stored as QualityThresholds (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_execution.sample IS 'Stored as QualityExecutionEvidence (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_execution.state IS 'Lifecycle: 1 PENDING, 2 RUNNING, 3 COMPLETED, 4 ABANDONED';
COMMENT ON COLUMN quality_rule.enforcement IS 'What a failing result may do: 1 WARN_ONLY, 2 BLOCK. Read by the quality gate only';
COMMENT ON COLUMN quality_run.status IS 'Internal dispatch batch lifecycle: 1 PENDING, 2 RUNNING, 3 COMPLETED, 4 ABANDONED';
COMMENT ON COLUMN column_profile.profile IS 'Stored as ColumnProfile (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN column_semantic_label.evidence IS 'Stored as SemanticLabelEvidence (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_suggestion.payload IS 'Stored as QualitySuggestionPayload (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN data_quality_llm_cache.result_json IS 'Stored as DataQualityLLMResult (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_issue.number IS 'Public citation number (#125) from quality_number_seq; unique across the numbered quality tables, never reused, not the resource or row id';
COMMENT ON COLUMN quality_execution.number IS 'Public citation number (#125) from quality_number_seq; unique across the numbered quality tables, never reused, not the resource or row id';
COMMENT ON COLUMN quality_suggestion.number IS 'Public citation number (#125) from quality_number_seq; unique across the numbered quality tables, never reused, not the resource or row id';
COMMENT ON COLUMN quality_rule.number IS 'Public citation number (#125) from quality_number_seq; unique across the numbered quality tables, never reused, not the resource or row id';

ALTER SEQUENCE quality_rule_id_seq RESTART WITH 101;
ALTER SEQUENCE quality_rule_revision_id_seq RESTART WITH 101;
ALTER SEQUENCE quality_run_id_seq RESTART WITH 101;
ALTER SEQUENCE quality_execution_id_seq RESTART WITH 101;
ALTER SEQUENCE quality_issue_id_seq RESTART WITH 101;
ALTER SEQUENCE column_profile_id_seq RESTART WITH 101;
ALTER SEQUENCE column_semantic_label_id_seq RESTART WITH 101;
ALTER SEQUENCE quality_suggestion_id_seq RESTART WITH 101;
ALTER SEQUENCE quality_suggestion_job_id_seq RESTART WITH 101;

-- Contracts add a target-level layer above quality rules: defaults for authoring
-- and a filter every rule on the target is checked with, plus published versions
-- that record what a person promised. The rules stay the mutable source of truth;
-- a contract revision is a snapshot, never a second definition store.
CREATE TABLE IF NOT EXISTS quality_contract (
    id BIGSERIAL PRIMARY KEY,
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    -- Stored as QualityContractSettings (proto/store/store/data_quality.proto)
    settings JSONB NOT NULL DEFAULT '{}',
    -- Newest published version; 0 means the target has never been published.
    published_version INT4 NOT NULL DEFAULT 0,
    -- Stored as QualityContractPlan (proto/store/store/data_quality.proto); the
    -- current plan declaration (published or not).
    staged JSONB NOT NULL DEFAULT '{}',
    -- Newest published version the declaration is aligned to; equals
    -- published_version when nothing is staged.
    staged_base_version INT4 NOT NULL DEFAULT 0,
    staged_updated_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    staged_updated_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_contract_target
    ON quality_contract(target_guid, target_type);

CREATE TABLE IF NOT EXISTS quality_contract_revision (
    id BIGSERIAL PRIMARY KEY,
    contract_id BIGINT NOT NULL REFERENCES quality_contract(id) ON DELETE CASCADE,
    version INT4 NOT NULL,
    -- Stored as QualityContractSnapshot (proto/store/store/data_quality.proto)
    snapshot JSONB NOT NULL DEFAULT '{}',
    check_count INT4 NOT NULL DEFAULT 0,
    added_count INT4 NOT NULL DEFAULT 0,
    modified_count INT4 NOT NULL DEFAULT 0,
    removed_count INT4 NOT NULL DEFAULT 0,
    note TEXT NOT NULL DEFAULT '',
    published_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    published_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    change_kind INT2 NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_contract_revision_version
    ON quality_contract_revision(contract_id, version);
CREATE INDEX IF NOT EXISTS idx_quality_contract_revision_published
    ON quality_contract_revision(contract_id, published_at DESC);

COMMENT ON TABLE quality_contract IS 'Target-level quality contract settings and newest published version';
COMMENT ON COLUMN quality_contract.settings IS 'Stored as QualityContractSettings (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_contract.published_version IS 'Newest published version; 0 means never published';
COMMENT ON COLUMN quality_contract.staged IS 'Stored as QualityContractPlan (proto/store/store/data_quality.proto); the current plan declaration';
COMMENT ON COLUMN quality_contract.staged_base_version IS 'Newest published version the declaration is aligned to; equals published_version when nothing is staged';
COMMENT ON COLUMN quality_contract.staged_updated_by IS 'Principal id of the last declaration writer';
COMMENT ON TABLE quality_contract_revision IS 'Append-only published quality contract versions';
COMMENT ON COLUMN quality_contract_revision.snapshot IS 'Stored as QualityContractSnapshot (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_contract_revision.published_by IS 'Principal id of the publisher';
COMMENT ON COLUMN quality_contract_revision.change_kind IS 'Stored as QualityContractChangeKind (proto/store/store/data_quality.proto)';

ALTER SEQUENCE quality_contract_id_seq RESTART WITH 101;
ALTER SEQUENCE quality_contract_revision_id_seq RESTART WITH 101;


-- A quality agent is one built-in agent: an internal principal (its IAM and audit
-- actor) plus the runtime configuration an administrator edits. State is the only
-- lifecycle truth; there is no separate enabled flag and no config side table.
CREATE TABLE IF NOT EXISTS quality_agent (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    principal_id INT4 NOT NULL UNIQUE REFERENCES principal(id) ON DELETE CASCADE,
    display_name TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    -- BCP-47 tag for owner-visible agent prose; empty follows the owner's profile.
    language TEXT NOT NULL DEFAULT '',
    -- The LLM provider profile the agent runs on; set with provider_model and
    -- validated against the profile's enabled models.
    provider_profile TEXT NOT NULL DEFAULT '',
    -- The model the agent runs on; the profile must enable it. Empty means not
    -- configured.
    provider_model TEXT NOT NULL DEFAULT '',
    -- 1 DRAFT, 2 ACTIVE, 3 PAUSED, 4 DISABLED (QualityAgentState); DISABLED is terminal.
    state INT2 NOT NULL DEFAULT 1,
    -- The owner is the only human who may talk to the agent. A deleted owner leaves
    -- NULL; the notification falls back to workspace admins.
    owner_principal_id INT4 REFERENCES principal(id) ON DELETE SET NULL,
    -- JSON array of capability ids: "suggest", "adopt", "patrol", ...
    capabilities JSONB NOT NULL DEFAULT '[]',
    -- 0 UNSPECIFIED, 1 OFF, 2 DAILY, 3 WEEKLY (QualityAgentReportFrequency).
    report_frequency INT2 NOT NULL DEFAULT 0,
    -- "HH:MM" in report_timezone.
    report_time TEXT NOT NULL DEFAULT '',
    report_timezone TEXT NOT NULL DEFAULT '',
    -- DayOfWeek for WEEKLY: 1 Monday .. 7 Sunday; 0 while unused.
    report_weekday INT2 NOT NULL DEFAULT 0,
    -- 0 UNSPECIFIED, 1 OFF, 2 PAUSED, 3 ACTIVE (QualityAgentAdoptionMode). PAUSED
    -- creates an adopted check disabled for the owner to enable.
    adoption_mode INT2 NOT NULL DEFAULT 2,
    -- JSON array of QualityRuleType numbers eligible for auto-adoption; empty means
    -- the server default low-risk set.
    adoption_rule_types JSONB NOT NULL DEFAULT '[]',
    adoption_confidence_threshold DOUBLE PRECISION NOT NULL DEFAULT 0.7,
    adoption_allow_critical BOOLEAN NOT NULL DEFAULT FALSE,
    adoption_max_per_day INT4 NOT NULL DEFAULT 10,
    conversation_messages_per_hour INT4 NOT NULL DEFAULT 60,
    -- Per-agent budgets; zero means the server default. The server hard caps still
    -- apply.
    tokens_per_hour INT8 NOT NULL DEFAULT 0,
    wakes_per_hour INT4 NOT NULL DEFAULT 0,
    max_concurrent_sessions INT4 NOT NULL DEFAULT 0,
    max_new_sessions_per_hour INT4 NOT NULL DEFAULT 0,
    max_active_sessions INT4 NOT NULL DEFAULT 0,
    created_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_resource
    ON quality_agent(resource_id);
COMMENT ON TABLE quality_agent IS 'Built-in quality agents: the internal principal plus its runtime configuration';
COMMENT ON COLUMN quality_agent.principal_id IS 'The internal principal the agent acts as (type SERVICE_ACCOUNT); never an API caller';
COMMENT ON COLUMN quality_agent.state IS 'Stored as QualityAgentState (v1 QualityAgentState); the only lifecycle truth';
COMMENT ON COLUMN quality_agent.language IS 'BCP-47 language for owner-visible agent prose; empty follows the owner profile';
COMMENT ON COLUMN quality_agent.provider_profile IS 'LLM provider profile resource name; set with provider_model and validated against the enabled models of the allowed profiles';
COMMENT ON COLUMN quality_agent.provider_model IS 'Model the agent runs on; the profile must enable it. Empty means not configured';
COMMENT ON COLUMN quality_agent.capabilities IS 'JSON array of capability ids; validated against the server capability catalog';
COMMENT ON COLUMN quality_agent.adoption_rule_types IS 'JSON array of QualityRuleType numbers; empty means the default low-risk set';
ALTER SEQUENCE quality_agent_id_seq RESTART WITH 101;

-- A: TRIAGE and MONITOR are separate workloads. max_active_sessions/max_new_sessions_per_hour
-- remain for now but no longer gate session existence after the A refactor; the triage pair
-- below is the independent budget for uncovered targets.
ALTER TABLE quality_agent
    ADD COLUMN IF NOT EXISTS max_triage_sessions INT4 NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS max_new_triage_sessions_per_hour INT4 NOT NULL DEFAULT 0;
COMMENT ON COLUMN quality_agent.max_triage_sessions IS 'Concurrent TRIAGE targets; 0 means the server default';
COMMENT ON COLUMN quality_agent.max_new_triage_sessions_per_hour IS 'TRIAGE sessions created per hour; 0 means the server default';


-- An asset fact is what the agent knows deterministically about one target. A fact is
-- written confirmed; a newer fact supersedes the previous one of the same subject, and
-- an expired fact is reported expired on read rather than deleted.
CREATE TABLE IF NOT EXISTS quality_memory (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    -- Stored as QualityMemoryKind (proto/store/store/data_quality.proto); only ASSET_FACT is written.
    kind INT2 NOT NULL DEFAULT 1,
    subject TEXT NOT NULL DEFAULT '',
    statement TEXT NOT NULL DEFAULT '',
    -- Stored as QualityMemorySource (proto/store/store/data_quality.proto); agent facts are AGENT.
    source INT2 NOT NULL DEFAULT 1,
    -- Stored as QualityMemoryStatus (proto/store/store/data_quality.proto); CONFIRMED, then SUPERSEDED.
    status INT2 NOT NULL DEFAULT 2,
    -- Stored as QualityMemoryEvidenceList (proto/store/store/data_quality.proto); references only, never sample payloads
    evidence JSONB NOT NULL DEFAULT '{}',
    expires_at TIMESTAMPTZ,
    superseded_by TEXT NOT NULL DEFAULT '',
    created_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_memory_resource
    ON quality_memory(resource_id);
CREATE INDEX IF NOT EXISTS idx_quality_memory_subject
    ON quality_memory(subject, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_memory_status
    ON quality_memory(status, created_at DESC);
COMMENT ON TABLE quality_memory IS 'Confirmed asset facts kept across wakes; superseded and expired rows stay for the correction path';
COMMENT ON COLUMN quality_memory.kind IS 'Stored as QualityMemoryKind (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_memory.source IS 'Stored as QualityMemorySource (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_memory.status IS 'Stored as QualityMemoryStatus (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_memory.evidence IS 'Stored as QualityMemoryEvidenceList (proto/store/store/data_quality.proto); references only, never sample payloads';
ALTER SEQUENCE quality_memory_id_seq RESTART WITH 101;


-- A quality agent session is one durable agent conversation. LEAD is the
-- owner-facing coordinator; SUBAGENT owns exactly one target. Every target gets
-- one SUBAGENT when it is discovered, and the daily review is deterministic until
-- actionable evidence calls the model. "Running" is expressed by the lease, never
-- by the state.
CREATE TABLE IF NOT EXISTS quality_agent_session (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/qualityAgentSessions/{resource_id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    target_guid TEXT COLLATE "C" NOT NULL DEFAULT '',
    target_type INT2 NOT NULL DEFAULT 0,
    -- The database allowlist entry this session is scoped to.
    database_ref TEXT NOT NULL DEFAULT '',
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    -- 1 LEAD, 2 SUBAGENT (QualityAgentSessionRole).
    role INT2 NOT NULL DEFAULT 2,
    -- The lead session a SUBAGENT belongs to; NULL for LEAD.
    parent_session_id INT8 REFERENCES quality_agent_session(id) ON DELETE CASCADE,
    -- Model-facing unique name of a SUBAGENT; empty for LEAD.
    subagent_name TEXT NOT NULL DEFAULT '',
    -- 1 ENABLED, 3 BLOCKED, 4 ARCHIVED (QualityAgentSessionState).
    state INT2 NOT NULL DEFAULT 1,
    blocked_code TEXT NOT NULL DEFAULT '',
    blocked_reason TEXT NOT NULL DEFAULT '',
    revision INT4 NOT NULL DEFAULT 1,
    wake_count INT4 NOT NULL DEFAULT 0,
    -- The rolling checkpoint summary and the message seq it replaces in model context.
    summary TEXT NOT NULL DEFAULT '',
    summary_through_seq INT8 NOT NULL DEFAULT 0,
    -- The largest message seq the last wake consumed; a newer seq is a pending event.
    processed_seq INT8 NOT NULL DEFAULT 0,
    -- Stored as QualityAgentSessionEngineState (proto/store/store/data_quality.proto)
    engine_state JSONB NOT NULL DEFAULT '{}',
    next_wake_at TIMESTAMPTZ,
    lease_until TIMESTAMPTZ,
    restart_count INT4 NOT NULL DEFAULT 0,
    -- The last deterministic daily review that found nothing actionable.
    last_reviewed_at TIMESTAMPTZ,
    -- Runtime activity snapshot: observability only, never a decision input.
    -- 1 IDLE, 2 STARTING, 3 THINKING, 4 ACTING, 5 REVIEWING (QualityAgentActivityState).
    activity_state INT2 NOT NULL DEFAULT 1,
    activity_detail TEXT NOT NULL DEFAULT '',
    activity_turn INT4 NOT NULL DEFAULT 0,
    activity_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    archived_at TIMESTAMPTZ,
    -- 1 MONITOR, 2 TRIAGE (QualityAgentSessionMode).
    mode INT2 NOT NULL DEFAULT 1,
    -- The last model-input sample the session engine measured; observability only.
    context_usage JSONB NOT NULL DEFAULT '{}',
    CONSTRAINT quality_agent_session_role_check
        CHECK ((role = 1 AND target_guid = '' AND parent_session_id IS NULL)
            OR (role = 2 AND target_guid <> '' AND parent_session_id IS NOT NULL AND subagent_name <> ''))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_resource
    ON quality_agent_session(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_target
    ON quality_agent_session(agent_id, target_guid)
    WHERE archived_at IS NULL AND role = 2;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_lead
    ON quality_agent_session(agent_id)
    WHERE archived_at IS NULL AND role = 1;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_subagent_name
    ON quality_agent_session(agent_id, subagent_name)
    WHERE archived_at IS NULL AND role = 2 AND subagent_name <> '';
CREATE INDEX IF NOT EXISTS idx_quality_agent_session_agent_due
    ON quality_agent_session(agent_id, state, next_wake_at)
    WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_quality_agent_session_due
    ON quality_agent_session(state, next_wake_at) WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_quality_agent_session_workspace
    ON quality_agent_session(workspace_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_session_database
    ON quality_agent_session(database_ref) WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_quality_agent_session_active
    ON quality_agent_session(agent_id)
    WHERE archived_at IS NULL AND role = 2 AND lease_until IS NOT NULL;
COMMENT ON TABLE quality_agent_session IS 'One durable agent conversation per lead or target; the A architecture materializes a SUBAGENT for every discovered target';
COMMENT ON COLUMN quality_agent_session.role IS '1 LEAD coordinator, 2 SUBAGENT one target (QualityAgentSessionRole)';
COMMENT ON COLUMN quality_agent_session.parent_session_id IS 'The lead session a SUBAGENT reports to';
COMMENT ON COLUMN quality_agent_session.subagent_name IS 'Model-facing unique name of a SUBAGENT; empty for LEAD';
COMMENT ON COLUMN quality_agent_session.state IS 'Stored as QualityAgentSessionState (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_agent_session.mode IS 'Stored as QualityAgentSessionMode (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_agent_session.engine_state IS 'Stored as QualityAgentSessionEngineState (proto/store/store/data_quality.proto); deterministic wake bookkeeping';
COMMENT ON COLUMN quality_agent_session.summary IS 'Rolling checkpoint summary that replaces messages up to summary_through_seq in model context';
COMMENT ON COLUMN quality_agent_session.last_reviewed_at IS 'Last deterministic daily review that found nothing actionable';
COMMENT ON COLUMN quality_agent_session.activity_state IS 'Stored as QualityAgentActivityState (proto/store/store/data_quality.proto); 1 IDLE, 2 STARTING, 3 THINKING, 4 ACTING, 5 REVIEWING';
COMMENT ON COLUMN quality_agent_session.activity_detail IS 'The tool names of the current wake''s batch; empty otherwise';
COMMENT ON COLUMN quality_agent_session.activity_turn IS 'The model turn the activity belongs to; 0 outside a model call';
COMMENT ON COLUMN quality_agent_session.activity_at IS 'The last activity heartbeat; preserved when the session goes idle so it doubles as the last active time';
COMMENT ON COLUMN quality_agent_session.context_usage IS 'Stored as QualityAgentSessionContextUsage (proto/store/store/data_quality.proto); last measured model-input size and the pinned model capacities at that moment';
ALTER SEQUENCE quality_agent_session_id_seq RESTART WITH 101;

-- One row per message in a session's conversation. assistant rows carry their
-- tool_calls JSON so the row maps 1:1 to a provider assistant message; tool rows carry
-- the result the model actually saw. engine rows are runner/UI notes and are never sent
-- back to the model. sender_* and audience distinguish owner-facing prose from
-- agent-to-agent traffic.
CREATE TABLE IF NOT EXISTS quality_agent_message (
    id BIGSERIAL PRIMARY KEY,
    session_id INT8 NOT NULL REFERENCES quality_agent_session(id) ON DELETE CASCADE,
    workspace_id TEXT COLLATE "C" NOT NULL,
    -- Monotonic within one session; the read API pages and polls with after_seq.
    seq INT8 NOT NULL,
    -- The wake and LLM turn the message belongs to, for grouping and debugging.
    wake INT4 NOT NULL DEFAULT 0,
    turn INT4 NOT NULL DEFAULT 0,
    -- 1 SYSTEM, 2 USER, 3 ASSISTANT, 4 TOOL, 5 ENGINE, 6 COMPACTION (QualityAgentMessageRole).
    role INT2 NOT NULL,
    -- 1 WAKE, 2 EVENT, 3 ASK, 4 RUNNER, 5 MODEL, 6 COMPACTION, 7 AGENT, 8 NOTICE
    -- (QualityAgentMessageOrigin).
    origin INT2 NOT NULL DEFAULT 0,
    content TEXT NOT NULL DEFAULT '',
    -- Display-only model reasoning; never sent back to the provider.
    reasoning TEXT NOT NULL DEFAULT '',
    -- Stored as QualityToolCallList (proto/store/store/data_quality.proto)
    tool_calls JSONB NOT NULL DEFAULT '{}',
    tool_call_id TEXT NOT NULL DEFAULT '',
    tool_name TEXT NOT NULL DEFAULT '',
    -- The object an event or wake is about (for example a quality execution
    -- resource name); empty for model and runner messages.
    reference TEXT NOT NULL DEFAULT '',
    -- Only the total token count is stored; prompt/completion splits are not.
    tokens INT4 NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    truncated BOOLEAN NOT NULL DEFAULT FALSE,
    -- The store returns the existing row for a retried key, so a repeated wake or a
    -- retried effect cannot duplicate the conversation.
    idempotency_key TEXT NOT NULL DEFAULT '',
    sender_session_id INT8 REFERENCES quality_agent_session(id) ON DELETE SET NULL,
    sender_name TEXT NOT NULL DEFAULT '',
    -- 1 MESSAGE, 2 REPORT, 3 QUESTION, 4 ANSWER, 5 ASSIGN, 6 NOTICE (QualityAgentMessageIntent).
    intent INT2 NOT NULL DEFAULT 1,
    -- 1 OWNER, 2 INTERNAL (QualityAgentMessageAudience).
    audience INT2 NOT NULL DEFAULT 2,
    reply_to TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_message_seq
    ON quality_agent_message(session_id, seq);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_message_key
    ON quality_agent_message(session_id, idempotency_key) WHERE idempotency_key <> '';
-- The agent usage read pre-aggregates one session's transcript per session-day and
-- answers from an index-only scan: tokens and origin are its only heap columns.
CREATE INDEX IF NOT EXISTS idx_quality_agent_message_session_created
    ON quality_agent_message(session_id, created_at) INCLUDE (tokens, origin);
CREATE INDEX IF NOT EXISTS idx_quality_agent_message_workspace
    ON quality_agent_message(workspace_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_message_audience
    ON quality_agent_message(session_id, audience, seq);
COMMENT ON TABLE quality_agent_message IS 'Transcript of one quality agent session; append-only except the SYSTEM prompt row, rewritten when its rendered content changes';
COMMENT ON COLUMN quality_agent_message.role IS 'Stored as QualityAgentMessageRole (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_agent_message.origin IS 'Stored as QualityAgentMessageOrigin (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_agent_message.reasoning IS 'Display-only model reasoning; never sent back to the provider';
COMMENT ON COLUMN quality_agent_message.tool_calls IS 'Stored as QualityToolCallList (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_agent_message.sender_session_id IS 'Agent session that sent this message; NULL for owner and runner rows';
COMMENT ON COLUMN quality_agent_message.sender_name IS 'Model-facing sender name: lead or a subagent name';
COMMENT ON COLUMN quality_agent_message.intent IS 'Stored as QualityAgentMessageIntent (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_agent_message.audience IS '1 OWNER front office, 2 INTERNAL agent traffic (QualityAgentMessageAudience)';
COMMENT ON COLUMN quality_agent_message.reply_to IS 'Ask or request resource id this message answers';
ALTER SEQUENCE quality_agent_message_id_seq RESTART WITH 101;


-- One row per monitorable object in the runner's database scope: the desired
-- enrollment state, the admission priority and the session the queue created. The
-- session row stays the execution state; this table is the queue.
CREATE TABLE IF NOT EXISTS quality_agent_enrollment (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/qualityAgentEnrollments/{resource_id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    -- instances/{instance}/databases/{database}.
    database_ref TEXT NOT NULL,
    -- 1 PENDING, 2 ACTIVE, 3 DORMANT, 5 OUT_OF_SCOPE, 6 GONE
    -- (QualityAgentEnrollmentState).
    state INT2 NOT NULL DEFAULT 1,
    -- 1 MONITOR, 2 TRIAGE (QualityAgentSessionMode): what admission will create.
    mode INT2 NOT NULL DEFAULT 1,
    -- 0..1000; larger is admitted first.
    priority INT4 NOT NULL DEFAULT 0,
    -- Human-readable signals behind the score, for example "rules,failing".
    priority_reason TEXT NOT NULL DEFAULT '',
    -- Why the row is not progressing: a budget, a person or a missing dependency.
    blocked_reason TEXT NOT NULL DEFAULT '',
    session_id INT8 REFERENCES quality_agent_session(id) ON DELETE SET NULL,
    triage_count INT4 NOT NULL DEFAULT 0,
    last_triaged_at TIMESTAMPTZ,
    -- When a dormant row is due for another look; NULL while pending or active.
    next_review_at TIMESTAMPTZ,
    -- When this target last entered triage; the hourly triage rate's counter.
    triage_started_at TIMESTAMPTZ,
    discovered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revision INT4 NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uk_quality_agent_enrollment_target_agent UNIQUE (agent_id, target_guid)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_enrollment_resource
    ON quality_agent_enrollment(resource_id);
CREATE INDEX IF NOT EXISTS idx_quality_agent_enrollment_agent_admit
    ON quality_agent_enrollment(agent_id, state, priority DESC, target_guid);
CREATE INDEX IF NOT EXISTS idx_quality_agent_enrollment_agent_database
    ON quality_agent_enrollment(agent_id, database_ref);
CREATE INDEX IF NOT EXISTS idx_quality_agent_enrollment_review
    ON quality_agent_enrollment(state, next_review_at);
COMMENT ON TABLE quality_agent_enrollment IS 'One target''s place in the quality agent runner''s queue: desired state, priority and session link';
COMMENT ON COLUMN quality_agent_enrollment.state IS 'Stored as QualityAgentEnrollmentState (proto/store/store/data_quality.proto)';
COMMENT ON COLUMN quality_agent_enrollment.mode IS 'Stored as QualityAgentSessionMode (proto/store/store/data_quality.proto)';
ALTER SEQUENCE quality_agent_enrollment_id_seq RESTART WITH 101;


CREATE TABLE IF NOT EXISTS notification_channel (
    id SERIAL PRIMARY KEY,
    resource_id TEXT NOT NULL,
    -- Stored as NotificationChannel (proto/store/store/notification.proto)
    payload JSONB NOT NULL DEFAULT '{}',
    -- The v1: AES-256-GCM ciphertext of NotificationChannelSecret
    -- (proto/store/store/notification.proto). Write-only: no read returns it.
    secret TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uk_notification_channel_resource_id UNIQUE (resource_id)
);

CREATE TABLE IF NOT EXISTS notification_delivery (
    id BIGSERIAL PRIMARY KEY,
    -- One Send call is one event; every inbox row it wrote shares this id, so a
    -- channel cannot receive the same event twice.
    event_id TEXT NOT NULL,
    channel_id INT4 NOT NULL REFERENCES notification_channel(id) ON DELETE CASCADE,
    -- 1 PENDING, 2 SENDING, 3 SENT, 4 DEAD (NotificationDeliveryState).
    state INT4 NOT NULL CHECK (state IN (1, 2, 3, 4)),
    attempts INT4 NOT NULL DEFAULT 0,
    -- Also the lease deadline while SENDING: an expired lease is reclaimed.
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_error TEXT NOT NULL DEFAULT '',
    -- Stored as NotificationDeliveryEvent (proto/store/store/notification.proto)
    payload JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    sent_at TIMESTAMPTZ,
    -- TRUE while the workspace quiet-hours schedule is holding this row, so a
    -- schedule change can release it early.
    quiet_deferred BOOLEAN NOT NULL DEFAULT FALSE,
    CONSTRAINT uk_notification_delivery_event_channel UNIQUE (event_id, channel_id)
);
CREATE INDEX IF NOT EXISTS idx_notification_delivery_due
    ON notification_delivery(next_attempt_at) WHERE state IN (1, 2);
CREATE INDEX IF NOT EXISTS idx_notification_delivery_channel_created
    ON notification_delivery(channel_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_notification_delivery_created
    ON notification_delivery(created_at DESC, id DESC);

COMMENT ON TABLE notification_channel IS 'Administrator-configured outbound notification destinations';
COMMENT ON COLUMN notification_channel.payload IS 'Stored as NotificationChannel (proto/store/store/notification.proto)';
COMMENT ON COLUMN notification_channel.secret IS 'Encrypted NotificationChannelSecret (v1: AES-256-GCM); never returned by a read';
COMMENT ON TABLE notification_delivery IS 'Queued and attempted outbound deliveries, one per (event, channel)';
COMMENT ON COLUMN notification_delivery.payload IS 'Stored as NotificationDeliveryEvent (proto/store/store/notification.proto)';
COMMENT ON COLUMN notification_delivery.next_attempt_at IS 'Next automatic attempt, or the SENDING lease deadline';

-- Notification routing
CREATE TABLE IF NOT EXISTS notification_route (
    id SERIAL PRIMARY KEY,
    resource_id TEXT NOT NULL,
    -- Stored as NotificationRoute (proto/store/store/notification.proto)
    payload JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uk_notification_route_resource_id UNIQUE (resource_id)
);

COMMENT ON TABLE notification_route IS 'Owner/team routing rules for outbound notifications';
COMMENT ON COLUMN notification_route.payload IS 'Stored as NotificationRoute (proto/store/store/notification.proto)';

-- One row per weekly data quality digest period the runner has finished. The
-- unique period key is what makes a second tick in the schedule window skip a
-- period it already handled; it does not make enqueue atomic with this insert.
-- The runner enqueues first and records the period second, so a crash between
-- the two re-enqueues the same period with the same deterministic event id,
-- which the delivery unique index absorbs (a repeated enqueue is harmless), or
-- leaves the period unrecorded so the next tick retries it. A period row therefore
-- means "handled", not "delivered exactly once".
CREATE TABLE IF NOT EXISTS quality_digest_send (
    id BIGSERIAL PRIMARY KEY,
    period_key TEXT COLLATE "C" NOT NULL,
    -- How many outbound channels the digest was queued for. Zero records a week
    -- that had no channel subscribed, which is still a finished period.
    channel_count INT4 NOT NULL DEFAULT 0,
    sent_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_digest_send_period ON quality_digest_send(period_key);

COMMENT ON TABLE quality_digest_send IS 'Weekly data quality digest periods the runner has handled';
COMMENT ON COLUMN quality_digest_send.period_key IS 'ISO week key in the digest schedule time zone, for example 2026-W44';
COMMENT ON COLUMN quality_digest_send.channel_count IS 'Outbound channels the digest was queued for; 0 means none subscribed';

-- A rule template is a reusable check definition: a check type with its
-- parameters, without a target. Applying one prefills the check editor; the
-- check itself is still created by the normal save path.
CREATE TABLE IF NOT EXISTS quality_rule_template (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: the resource name carries this string, not the row id,
    -- and it is never reused.
    resource_id TEXT COLLATE "C" NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    dimension INT2 NOT NULL,
    rule_type INT2 NOT NULL,
    -- QualityRuleConfig JSONB. Target-bound fields are empty: a template names no
    -- table and no column.
    config JSONB NOT NULL DEFAULT '{}',
    severity INT2 NOT NULL,
    created_by INT4,
    updated_by INT4,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_rule_template_resource_id ON quality_rule_template(resource_id);

-- A code table is a workspace-defined set of accepted codes used by a
-- standard-code check (for example a code set that is not bundled with the
-- server). value_count keeps list reads from parsing the values payload.
CREATE TABLE IF NOT EXISTS quality_code_table (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: the resource name carries this string, not the row id,
    -- and it is never reused.
    resource_id TEXT COLLATE "C" NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    -- QualityCodeTableValues JSONB: the sorted, de-duplicated accepted codes.
    codes JSONB NOT NULL DEFAULT '{}',
    value_count INT4 NOT NULL DEFAULT 0,
    created_by INT4,
    updated_by INT4,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_code_table_resource_id ON quality_code_table(resource_id);


COMMENT ON TABLE quality_rule_template IS 'Reusable check definitions: a check type and its target-independent parameters';
COMMENT ON COLUMN quality_rule_template.resource_id IS 'API-facing identity; the resource name carries this string and it is never reused';
COMMENT ON COLUMN quality_rule_template.config IS 'QualityRuleConfig JSONB with target-bound fields cleared';
COMMENT ON TABLE quality_code_table IS 'Workspace-defined accepted code lists a standard-code check validates against';
COMMENT ON COLUMN quality_code_table.resource_id IS 'API-facing identity; the resource name carries this string and it is never reused';
COMMENT ON COLUMN quality_code_table.codes IS 'QualityCodeTableValues JSONB: sorted, de-duplicated accepted codes';
COMMENT ON COLUMN quality_code_table.value_count IS 'len(codes); list reads report the size without parsing the payload';
-- One row per database in one agent's scope. The same database may belong to
-- multiple agents; the settings page warns about the duplicate cost.
CREATE TABLE IF NOT EXISTS quality_agent_database (
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    database_ref TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (agent_id, database_ref)
);
CREATE INDEX IF NOT EXISTS idx_quality_agent_database_ref
    ON quality_agent_database(database_ref);
COMMENT ON TABLE quality_agent_database IS 'Database resource names in one quality agent''s scope';
COMMENT ON COLUMN quality_agent_database.database_ref IS 'instances/{instance}/databases/{database}';
-- Suggestions: an agent's proposals belong to that agent. Two agents covering the
-- same target each keep their own pending draft; a refresh may only touch its own
-- agent's row. Human/other proposals keep the old workspace-wide identity.
ALTER TABLE quality_suggestion
    ADD COLUMN IF NOT EXISTS agent_id INT4 REFERENCES quality_agent(id) ON DELETE SET NULL;
DROP INDEX IF EXISTS idx_quality_suggestion_pending_signature;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_suggestion_pending_signature_agent
    ON quality_suggestion(agent_id, target_guid, target_type, signature)
    WHERE status = 1 AND agent_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_suggestion_pending_signature
    ON quality_suggestion(target_guid, target_type, signature)
    WHERE status = 1 AND agent_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_quality_suggestion_agent_status
    ON quality_suggestion(agent_id, status, created_at DESC);
COMMENT ON COLUMN quality_suggestion.agent_id IS 'The proposing quality agent; NULL for human/external proposals';
-- Per-agent patrol reports. A report is a synchronous deterministic snapshot over the
-- agent's database scope for one scheduled DAILY/WEEKLY period; the body is rendered
-- markdown so the report can be read in the conversation and copied out, while the
-- columns keep the counts queryable without parsing the body.
CREATE TABLE IF NOT EXISTS quality_agent_report (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/qualityAgentReports/{resource_id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    -- 1 DAILY, 2 WEEKLY (QualityAgentReportPeriod); every report is scheduled.
    period_kind INT2 NOT NULL DEFAULT 1,
    period_key TEXT NOT NULL DEFAULT '',
    period_start TIMESTAMPTZ NOT NULL,
    period_end TIMESTAMPTZ NOT NULL,
    -- Database resource names the report covers.
    scope TEXT[] NOT NULL DEFAULT '{}',
    target_count INT4 NOT NULL DEFAULT 0,
    covered_target_count INT4 NOT NULL DEFAULT 0,
    rule_count INT4 NOT NULL DEFAULT 0,
    execution_count INT4 NOT NULL DEFAULT 0,
    passed_count INT4 NOT NULL DEFAULT 0,
    warned_count INT4 NOT NULL DEFAULT 0,
    failed_count INT4 NOT NULL DEFAULT 0,
    errored_count INT4 NOT NULL DEFAULT 0,
    new_issue_count INT4 NOT NULL DEFAULT 0,
    open_issue_count INT4 NOT NULL DEFAULT 0,
    pending_proposal_count INT4 NOT NULL DEFAULT 0,
    body_markdown TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    generated_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_report_resource
    ON quality_agent_report(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_report_period
    ON quality_agent_report(agent_id, period_key);
CREATE INDEX IF NOT EXISTS idx_quality_agent_report_agent_created
    ON quality_agent_report(agent_id, created_at DESC);
COMMENT ON TABLE quality_agent_report IS 'Per-agent deterministic patrol report over the agent database scope';
COMMENT ON COLUMN quality_agent_report.scope IS 'Database resource names the report covers';
COMMENT ON COLUMN quality_agent_report.body_markdown IS 'Rendered report body; counts are also stored as columns';

-- One owner-facing question the lead asked. It may cover several requests.
CREATE TABLE IF NOT EXISTS quality_agent_ask (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    conversation_session_id INT8 REFERENCES quality_agent_session(id) ON DELETE CASCADE,
    -- 1 QUESTION, 2 ANOMALY, 3 APPROVAL.
    kind INT2 NOT NULL DEFAULT 1,
    -- The seq of the owner-visible assistant message that states the question.
    message_seq INT8 NOT NULL DEFAULT 0,
    title TEXT NOT NULL DEFAULT '',
    question TEXT NOT NULL DEFAULT '',
    -- Stored as QualityAgentAskQuestionList (proto/store/store/data_quality.proto).
    -- The structured form of the question; a legacy ask has none and falls back to question.
    questions JSONB NOT NULL DEFAULT '{}',
    -- Stored as QualityAgentAskAnswerList (proto/store/store/data_quality.proto).
    -- Empty until the owner answers.
    answers JSONB NOT NULL DEFAULT '{}',
    -- The target an approval ask is about; empty for an agent-level ask.
    target_guid TEXT COLLATE "C" NOT NULL DEFAULT '',
    target_type INT2 NOT NULL DEFAULT 0,
    -- One active ask per (agent, dedupe key); empty when the ask is not deduped.
    dedupe_key TEXT NOT NULL DEFAULT '',
    -- 1 OPEN, 2 ANSWERED, 3 RESOLVED, 4 DISMISSED.
    status INT2 NOT NULL DEFAULT 1,
    answered_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    answered_at TIMESTAMPTZ,
    answer_message_seq INT8 NOT NULL DEFAULT 0,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_ask_resource
    ON quality_agent_ask(resource_id);
CREATE INDEX IF NOT EXISTS idx_quality_agent_ask_agent_status
    ON quality_agent_ask(agent_id, status, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_ask_dedupe
    ON quality_agent_ask(agent_id, dedupe_key)
    WHERE dedupe_key <> '' AND status = 1;
CREATE INDEX IF NOT EXISTS idx_quality_agent_ask_target
    ON quality_agent_ask(agent_id, target_guid);
COMMENT ON TABLE quality_agent_ask IS 'One owner-facing question from the lead; it can cover several subagent requests';
COMMENT ON COLUMN quality_agent_ask.status IS '1 OPEN, 2 ANSWERED, 3 RESOLVED, 4 DISMISSED, 5 CANCELLED';
COMMENT ON COLUMN quality_agent_ask.questions IS 'Stored as QualityAgentAskQuestionList (proto/store/store/data_quality.proto); empty on a legacy ask';
COMMENT ON COLUMN quality_agent_ask.answers IS 'Stored as QualityAgentAskAnswerList (proto/store/store/data_quality.proto); empty until the owner answers';

-- A subagent request for a decision from the lead. It is the durable hand-off
-- between one target's subagent and the lead; an ask carries one or more requests
-- to the owner when the lead cannot decide.
CREATE TABLE IF NOT EXISTS quality_agent_request (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    -- The subagent that raised the request.
    origin_session_id INT8 REFERENCES quality_agent_session(id) ON DELETE SET NULL,
    target_guid TEXT COLLATE "C" NOT NULL DEFAULT '',
    target_type INT2 NOT NULL DEFAULT 0,
    -- 1 DECISION, 2 PROPOSAL, 3 BLOCKED, 4 FROZEN, 5 ANOMALY, 6 QUESTION.
    kind INT2 NOT NULL DEFAULT 1,
    -- 1 OPEN, 2 FORWARDED, 3 ANSWERED, 4 RESOLVED, 5 DISMISSED.
    status INT2 NOT NULL DEFAULT 1,
    title TEXT NOT NULL DEFAULT '',
    question TEXT NOT NULL DEFAULT '',
    -- Stored as QualityAgentRequestChoice (proto/store/store/data_quality.proto).
    -- The choices a subagent offered with a QUESTION, empty for other kinds.
    options JSONB NOT NULL DEFAULT '{}',
    case_resource_id TEXT COLLATE "C" NOT NULL DEFAULT '',
    -- Stored as QualityAgentFieldPatch (proto/store/store/data_quality.proto)
    suggested_patch JSONB,
    dedupe_key TEXT NOT NULL DEFAULT '',
    -- The subagent-chosen slug for a QUESTION; empty when the case or wording identifies it.
    question_key TEXT NOT NULL DEFAULT '',
    -- Hash of target, case, kind and normalized question: the same question retried
    -- under a drifted key still resolves to the existing active request.
    question_fingerprint TEXT NOT NULL DEFAULT '',
    ask_id INT8 REFERENCES quality_agent_ask(id) ON DELETE SET NULL,
    resolution TEXT NOT NULL DEFAULT '',
    resolved_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    forwarded_at TIMESTAMPTZ,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_request_resource
    ON quality_agent_request(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_request_active_dedupe
    ON quality_agent_request(agent_id, dedupe_key) WHERE status IN (1, 2);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_request_fingerprint
    ON quality_agent_request(agent_id, question_fingerprint)
    WHERE question_fingerprint <> '' AND status IN (1, 2);
CREATE INDEX IF NOT EXISTS idx_quality_agent_request_agent_status
    ON quality_agent_request(agent_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_request_target
    ON quality_agent_request(agent_id, target_guid, status);
COMMENT ON TABLE quality_agent_request IS 'One subagent decision request to the lead; OPEN/FORWARDED are active, ANSWERED/RESOLVED/DISMISSED are closed';
COMMENT ON COLUMN quality_agent_request.status IS '1 OPEN, 2 FORWARDED, 3 ANSWERED, 4 RESOLVED, 5 DISMISSED';
COMMENT ON COLUMN quality_agent_request.suggested_patch IS 'protojson of store.QualityAgentFieldPatch; NULL when the request carries no single change';
COMMENT ON COLUMN quality_agent_request.question_key IS 'The subagent-chosen question_key slug; empty when the case or wording identifies the question';
COMMENT ON COLUMN quality_agent_request.options IS 'Stored as QualityAgentRequestChoice (proto/store/store/data_quality.proto); the choices a subagent offered with a QUESTION';
COMMENT ON COLUMN quality_agent_request.question_fingerprint IS 'Hash of target, case, kind and normalized question; catches a retry with a drifted dedupe key';

-- The manual AI drafting job is retired: drafting is now the agent's triage work and
-- its suggestions go through the same review queue. Drop the job table; suggestions
-- already queued are kept.
DROP TABLE IF EXISTS quality_suggestion_job;
-- A model-drafted suggestion's confidence is now part of the review record: the
-- adoption guardrail compares it with the agent's configured threshold, and the
-- reviewer sees it in the queue. Existing rows keep 0, which is below every
-- threshold and therefore never auto-adopted.
ALTER TABLE quality_suggestion ADD COLUMN IF NOT EXISTS confidence DOUBLE PRECISION NOT NULL DEFAULT 0;
COMMENT ON COLUMN quality_suggestion.confidence IS 'Confidence the drafting model reported (0..1); 0 for older rows';

-- The adoption ledger: one row per suggestion the agent adopted (or tried to). It is
-- the audit trail behind the count the daily guardrail enforces, and it keeps the
-- decision attributable to an agent rather than to a person.
CREATE TABLE IF NOT EXISTS quality_agent_adoption (
    id BIGSERIAL PRIMARY KEY,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    suggestion_id INT8 NOT NULL REFERENCES quality_suggestion(id) ON DELETE CASCADE,
    -- 1 ADOPTED, 2 SKIPPED, 3 FAILED (QualityAgentAdoptionOutcome); 0 is unset.
    outcome INT2 NOT NULL DEFAULT 0 CHECK (outcome IN (0, 1, 2, 3)),
    -- 1 AUTO (wake pass), 2 TOOL (owner-requested tool), 3 APPROVAL (a person
    -- approving drafts from the agent page). Only the first two spend the daily
    -- autonomous ceiling.
    origin INT2 NOT NULL DEFAULT 1 CHECK (origin IN (1, 2, 3)),
    rule_resource_id TEXT COLLATE "C" NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_adoption_agent_suggestion
    ON quality_agent_adoption(agent_id, suggestion_id);
CREATE INDEX IF NOT EXISTS idx_quality_agent_adoption_agent_created
    ON quality_agent_adoption(agent_id, created_at DESC);
COMMENT ON TABLE quality_agent_adoption IS 'One row per suggestion an agent adopted or skipped, or a person approved: the daily-cap audit trail and the approval record';
COMMENT ON COLUMN quality_agent_adoption.outcome IS '1 ADOPTED, 2 SKIPPED, 3 FAILED; 0 is unset and never written by the code';
COMMENT ON COLUMN quality_agent_adoption.origin IS '1 AUTO wake pass, 2 TOOL owner-requested tool, 3 APPROVAL a person''s decision';
-- One case per problem the agent is working on: a check that cannot produce a verdict
-- turns into durable work whose state survives a restart, a model change and a
-- compaction. A case is not an issue: a FAIL is a conclusion about the data and stays in
-- the issue ledger, so no case ever carries FAIL.
CREATE TABLE IF NOT EXISTS quality_agent_case (
    id BIGSERIAL PRIMARY KEY,
    -- workspaces/{workspace}/qualityAgentCases/{resource_id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    target_guid TEXT COLLATE "C" NOT NULL,
    target_type INT2 NOT NULL,
    -- The check the case is about; NULL for a target-level case.
    rule_id INT8 REFERENCES quality_rule(id) ON DELETE CASCADE,
    -- The subject identity an open case claims: target, rule and kind. It exists as a
    -- column because a partial unique index over COALESCE(rule_id, 0) cannot be named as
    -- an ON CONFLICT target, and the upsert is what makes opening a case idempotent.
    subject_key TEXT COLLATE "C" NOT NULL DEFAULT '',
    -- The target's instance at open time, for the connection budget and for reporting.
    instance TEXT NOT NULL DEFAULT '',
    -- EXECUTION for a check that cannot conclude; COVERAGE and STRUCTURE are reserved.
    kind TEXT NOT NULL DEFAULT 'EXECUTION',
    -- The closed FailureClass; empty until the case is diagnosed.
    failure_class TEXT NOT NULL DEFAULT '',
    -- The config field a CONFIG_VALUE_INVALID diagnosis names, in dotted form.
    field TEXT NOT NULL DEFAULT '',
    -- 1 OPEN, 2 DIAGNOSED, 3 ACTED, 4 AWAITING_VERIFICATION, 5 RESOLVED, 6 FROZEN,
    -- 7 ESCALATED (store.QualityAgentCaseState). 5-7 are terminal and release the
    -- subject, so a later occurrence opens a new case instead of staying invisible.
    state INT2 NOT NULL DEFAULT 1 CHECK (state BETWEEN 1 AND 7),
    attempts INT2 NOT NULL DEFAULT 0,
    max_attempts INT2 NOT NULL DEFAULT 2,
    -- The execution the case was opened on: the evidence a repair starts from.
    execution_id INT8 REFERENCES quality_execution(id) ON DELETE SET NULL,
    summary TEXT NOT NULL DEFAULT '',
    -- When the next look is due. A case waiting for a verification run sets this instead
    -- of sleeping until the session's idle cadence.
    next_action_at TIMESTAMPTZ,
    resolution TEXT NOT NULL DEFAULT '',
    -- The case this one supersedes; a terminal case releases its subject, so the next
    -- occurrence links back instead of reopening history.
    previous_case INT8 REFERENCES quality_agent_case(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_case_resource
    ON quality_agent_case(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_case_open_subject
    ON quality_agent_case(agent_id, subject_key) WHERE state BETWEEN 1 AND 4;
CREATE INDEX IF NOT EXISTS idx_quality_agent_case_agent_state
    ON quality_agent_case(agent_id, state, next_action_at);
CREATE INDEX IF NOT EXISTS idx_quality_agent_case_target
    ON quality_agent_case(target_guid, state);
COMMENT ON TABLE quality_agent_case IS 'One durable agent work item: the state a wake resumes from, separate from the issue ledger which holds data conclusions';
COMMENT ON COLUMN quality_agent_case.state IS '1 OPEN, 2 DIAGNOSED, 3 ACTED, 4 AWAITING_VERIFICATION, 5 RESOLVED, 6 FROZEN, 7 ESCALATED; 5-7 release the subject';
COMMENT ON COLUMN quality_agent_case.subject_key IS 'target|rule|kind: the identity an open case claims; one open case per agent and subject';
COMMENT ON COLUMN quality_agent_case.kind IS 'EXECUTION for a check that cannot conclude; COVERAGE and STRUCTURE are reserved';
-- How far one agent may go on one target. The agent row is the delegation, the database row
-- is what the operator chose when they delegated, and the enrollment row is an explicit
-- per-target exception; NULL inherits from the level above, so a narrower level is an
-- addition rather than a rewrite. 2 (REPAIR) is the delegation default: the agent maintains
-- the target, while changing what a check considers acceptable is an opt-in.
ALTER TABLE quality_agent
    ADD COLUMN IF NOT EXISTS participation INT2 NOT NULL DEFAULT 2
    CHECK (participation BETWEEN 1 AND 3);
ALTER TABLE quality_agent_database
    ADD COLUMN IF NOT EXISTS participation INT2
    CHECK (participation IS NULL OR participation BETWEEN 1 AND 3);
ALTER TABLE quality_agent_enrollment
    ADD COLUMN IF NOT EXISTS participation INT2
    CHECK (participation IS NULL OR participation BETWEEN 1 AND 3);
COMMENT ON COLUMN quality_agent.participation IS '1 OBSERVE, 2 REPAIR, 3 TUNE: the delegation default for this agent';
COMMENT ON COLUMN quality_agent_database.participation IS 'Optional override at the moment the database was delegated; NULL inherits the agent';
COMMENT ON COLUMN quality_agent_enrollment.participation IS 'Optional per-target exception; NULL inherits the database';
-- A pin is the only way to take a check out of an agent's reach. It is explicit and
-- revocable, and editing a check never creates one: the alternative (authorship) made one
-- human edit disable the agent forever, which is the opposite of delegating a database.
--
-- manual_lock pins the whole check; pinned_fields pins only the listed config fields, so
-- "this number is mine, the rest is yours" is expressible. Both are head-only metadata like
-- frequency_tier: they are not part of the definition and write no revision.
ALTER TABLE quality_rule ADD COLUMN IF NOT EXISTS manual_lock BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE quality_rule ADD COLUMN IF NOT EXISTS pinned_fields TEXT[] NOT NULL DEFAULT '{}';
COMMENT ON COLUMN quality_rule.manual_lock IS 'A person manages this check; the agent may only propose changes to it';
COMMENT ON COLUMN quality_rule.pinned_fields IS 'Config fields a person pinned, in dotted form (range.min); the agent may not rewrite them';
-- A patrol report answers the two questions a person asks about an agent: what did it fix, and what
-- is waiting for me. The work-item counts sit beside the execution counts so a later reader can
-- follow the agent's autonomy without re-reading the rendered body.
--
-- repaired_count counts the work items the agent closed by itself in the period (RESOLVED);
-- escalated_count the ones it handed over (ESCALATED or FROZEN); open_case_count is a snapshot of
-- the work still in progress at generation time, which is why it is not period-bounded.
ALTER TABLE quality_agent_report
    ADD COLUMN IF NOT EXISTS repaired_count INT4 NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS escalated_count INT4 NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS open_case_count INT4 NOT NULL DEFAULT 0;
COMMENT ON COLUMN quality_agent_report.repaired_count IS 'Work items the agent closed by itself inside the period';
COMMENT ON COLUMN quality_agent_report.escalated_count IS 'Work items the agent escalated or froze inside the period';
COMMENT ON COLUMN quality_agent_report.open_case_count IS 'Work items still in progress when the report was generated';

-- A model that drafts a check can also distrust it: "this will report a structural false positive on
-- an audit table", "the column is usually NULL". Until now that doubt had nowhere to go, and the
-- adoption gate could not read it — the draft was adopted on type, confidence and criticality alone.
-- The concern is head-only metadata beside the payload, never part of the definition: a refresh pass
-- rewrites the payload and must not erase the doubt that was raised about it.
ALTER TABLE quality_suggestion ADD COLUMN IF NOT EXISTS concern TEXT NOT NULL DEFAULT '';
COMMENT ON COLUMN quality_suggestion.concern IS 'The agent''s own objection to its draft; a draft carrying one is never adopted automatically';
-- One row per write an agent made to a check. The ledger answers two questions the case table
-- cannot: how many writes this agent has spent (the budget), and what it did to which check months
-- later (the audit supplement). It is append-only: a row records a write that happened, never a
-- write that was refused.
CREATE TABLE IF NOT EXISTS quality_agent_case_action (
    id BIGSERIAL PRIMARY KEY,
    -- The work item the write belonged to. A write without one (an owner-requested run) keeps NULL.
    case_id INT8 REFERENCES quality_agent_case(id) ON DELETE CASCADE,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    -- The check's target and instance are copied rather than joined: the budget reads by rule and by
    -- instance, and the ledger stays readable after a rule is archived.
    target_guid TEXT COLLATE "C" NOT NULL DEFAULT '',
    -- The target's registry type, copied with the GUID so the row renders without a join.
    target_type INT2 NOT NULL DEFAULT 0,
    rule_id INT8 REFERENCES quality_rule(id) ON DELETE SET NULL,
    instance TEXT NOT NULL DEFAULT '',
    -- 1 REVISE, 2 CONTROL, 3 RUN, 4 PROPOSE (store.QualityAgentCaseActionKind).
    action INT2 NOT NULL,
    -- The config field a REVISE/PROPOSE named, in dotted form.
    field TEXT NOT NULL DEFAULT '',
    -- The definition revision the write produced; both are equal for an action that wrote none.
    from_revision INT4 NOT NULL DEFAULT 0,
    to_revision INT4 NOT NULL DEFAULT 0,
    execution_id INT8 REFERENCES quality_execution(id) ON DELETE SET NULL,
    -- 1 APPLIED (store.QualityAgentCaseActionOutcome). Only applied writes are recorded.
    outcome INT2 NOT NULL DEFAULT 1,
    reason TEXT NOT NULL DEFAULT '',
    -- The principal that asked for the write when it was not the agent's own wake (an owner's
    -- request); NULL when the agent acted on its own.
    requested_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_quality_agent_case_action_agent_time
    ON quality_agent_case_action(agent_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_case_action_budget
    ON quality_agent_case_action(agent_id, action, rule_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_case_action_case
    ON quality_agent_case_action(case_id, created_at);
COMMENT ON TABLE quality_agent_case_action IS 'Append-only ledger of the writes an agent made to checks: the budget arithmetic and the audit supplement';
COMMENT ON COLUMN quality_agent_case_action.action IS '1 REVISE, 2 CONTROL, 3 RUN, 4 PROPOSE; only writes that happened are recorded';
COMMENT ON COLUMN quality_agent_case_action.outcome IS '1 APPLIED; a refused write is a metric, not a ledger row';

-- The two write budgets an operator can raise or lower. They sit beside the other per-agent budgets
-- and keep the same convention: zero means the server default.
ALTER TABLE quality_agent
    ADD COLUMN IF NOT EXISTS repair_max_per_day INT4 NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS run_max_per_rule_per_day INT4 NOT NULL DEFAULT 0;
COMMENT ON COLUMN quality_agent.repair_max_per_day IS 'Writes to checks the agent may make per rolling day; zero means the server default';
COMMENT ON COLUMN quality_agent.run_max_per_rule_per_day IS 'Immediate runs the agent may request per check per rolling day; zero means the server default';
-- The redesign moved "needs a person" from the session to the case. A parked session silenced every
-- target it covered, nothing could wake it (no event, no case, no failing check), and the only way
-- out was a person finding it in a list. Sessions parked on a decision code are released here: they
-- wake, re-diagnose from evidence, and either act or hand one case to the owner.
--
-- Infrastructure blocks are untouched. A budget window or a transient internal error really does stop
-- everything in the session, and those blocks are retryable by design.
UPDATE quality_agent_session
SET state = 1, blocked_code = '', blocked_reason = '', next_wake_at = NOW(), updated_at = NOW()
WHERE state = 3
    AND blocked_code <> ''
    AND blocked_code NOT IN ('token-budget', 'wake-budget', 'internal-error', 'concurrency-limit');
-- A person resuming a blocked session is a decision the budget must not silently overrule: the
-- runner used to grant the resume and then re-block the session seconds later, so the button looked
-- broken. The marker records that a person asked for a wake, and the next budget check spends it
-- instead of refusing the wake. It is cleared as soon as it is used, so it buys exactly one wake.
ALTER TABLE quality_agent_session ADD COLUMN IF NOT EXISTS manual_resume_at TIMESTAMPTZ;
COMMENT ON COLUMN quality_agent_session.manual_resume_at IS 'Set when a person resumed the session; the next wake bypasses the hourly budget once and clears it';

-- One durable file an agent uploaded out of its sandbox workspace. The row is the
-- metadata and lifecycle record; the bytes live behind the filestore interface
-- (file_blob for the PostgreSQL backend) and are addressed by blob_store + blob_key.
-- A row is downloadable only after ready_at is set, and only while an
-- owner-visible message attaches it.
CREATE TABLE IF NOT EXISTS quality_agent_file (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/qualityAgentFiles/{resource_id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    -- The lead session that uploaded it; an upload can be attached only inside it.
    session_id INT8 NOT NULL REFERENCES quality_agent_session(id) ON DELETE CASCADE,
    -- The name a person sees. Sanitized at upload: basename only, no control
    -- characters or path separators, at most 120 runes.
    display_name TEXT NOT NULL,
    content_type TEXT NOT NULL DEFAULT '',
    size_bytes INT8 NOT NULL DEFAULT 0,
    -- SHA-256 of the stored bytes; part of the upload idempotency key.
    sha256 BYTEA NOT NULL DEFAULT '',
    -- Which filestore backend holds the bytes: 'pg' (file_blob) today; an S3
    -- backend adds a second name without reshaping this table.
    blob_store TEXT COLLATE "C" NOT NULL DEFAULT 'pg',
    blob_key TEXT COLLATE "C" NOT NULL,
    -- The upload tool's retry key; see D10. Empty for a row written by a future
    -- non-tool path.
    idempotency_key TEXT NOT NULL DEFAULT '',
    -- NULL until the bytes are durably stored. A PENDING row is never downloadable
    -- and is reclaimed by the maintenance pass.
    ready_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_file_resource
    ON quality_agent_file(resource_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_file_blob
    ON quality_agent_file(blob_store, blob_key);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_file_idempotent
    ON quality_agent_file(session_id, idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS idx_quality_agent_file_agent_created
    ON quality_agent_file(agent_id, created_at);
-- The FK cascade on agent/session delete probes this column; without the index a
-- session deletion scans every file row.
CREATE INDEX IF NOT EXISTS idx_quality_agent_file_session
    ON quality_agent_file(session_id);
-- The reclaimer reads both windows by age: PENDING rows and unreferenced READY rows.
CREATE INDEX IF NOT EXISTS idx_quality_agent_file_created
    ON quality_agent_file(created_at);
COMMENT ON TABLE quality_agent_file IS 'One uploaded file of a quality agent conversation; metadata and lifecycle, bytes behind filestore';
COMMENT ON COLUMN quality_agent_file.blob_store IS 'Filestore backend name; pg in this release';
COMMENT ON COLUMN quality_agent_file.ready_at IS 'NULL while the blob is not durably stored; a PENDING row is not downloadable';

-- The bytes of one stored file, keyed by an opaque string. This is the PostgreSQL
-- backend of filestore.Store; a deployment using another backend writes no rows.
CREATE TABLE IF NOT EXISTS file_blob (
    key TEXT COLLATE "C" PRIMARY KEY,
    data BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
COMMENT ON TABLE file_blob IS 'File bytes for the PostgreSQL filestore backend; addressed by quality_agent_file.blob_key';

-- The files one transcript message carries. A join table rather than a JSONB list
-- so "is this file referenced?" is an index lookup for the reclaimer and a file
-- cannot be deleted while a message shows it.
CREATE TABLE IF NOT EXISTS quality_agent_message_attachment (
    message_id INT8 NOT NULL REFERENCES quality_agent_message(id) ON DELETE CASCADE,
    file_id INT8 NOT NULL REFERENCES quality_agent_file(id) ON DELETE CASCADE,
    -- Rendering order as the model supplied it.
    ordinal INT4 NOT NULL,
    PRIMARY KEY (message_id, ordinal),
    UNIQUE (message_id, file_id)
);
CREATE INDEX IF NOT EXISTS idx_quality_agent_message_attachment_file
    ON quality_agent_message_attachment(file_id);
COMMENT ON TABLE quality_agent_message_attachment IS 'Files a transcript message delivers; only ASSISTANT/OWNER rows carry rows here';

-- Durable reports an agent publishes to its owner. The row is metadata only; the
-- bytes live behind filestore exactly like quality_agent_file, so a later object
-- storage backend moves them without changing this table.
CREATE TABLE IF NOT EXISTS report (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/reports/{resource_id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    -- The owner the report was published for. A principal is soft-deleted, so the
    -- row is never cascaded; an ownerless report is manageable by an administrator.
    owner_principal_id INT4 REFERENCES principal(id),
    -- The writer: the agent's service account, or the system for a rendered report.
    created_by_principal_id INT4 REFERENCES principal(id),
    -- The agent that published it; NULL for a system/user report.
    agent_id INT4 REFERENCES quality_agent(id) ON DELETE SET NULL,
    -- The owner conversation it was published from; NULL for a system report.
    session_id INT8 REFERENCES quality_agent_session(id) ON DELETE SET NULL,
    -- AGENT | SYSTEM | USER, validated by the store.
    source TEXT NOT NULL,
    title TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    content_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL,
    -- SHA-256 of the stored bytes (hex-encoded text is the API projection).
    sha256 BYTEA NOT NULL,
    blob_store TEXT NOT NULL,
    blob_key TEXT NOT NULL,
    period_start TIMESTAMPTZ,
    period_end TIMESTAMPTZ,
    -- TRUE makes the report visible to every signed-in workspace member.
    workspace_visible BOOLEAN NOT NULL DEFAULT FALSE,
    -- FALSE closes new annotations but keeps the existing conversation.
    comments_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    -- NULL while the bytes are not durably stored; a PENDING report is unreadable.
    ready_at TIMESTAMPTZ,
    -- Set for an agent publish so a retried wake converges on the same report.
    idempotency_key TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_resource ON report(resource_id);
-- One physical blob belongs to one report; the key space is shared with
-- quality_agent_file, so a report must not reuse a file's key.
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_blob ON report(blob_store, blob_key);
-- An agent publish is idempotent per session: wake is a per-session counter, so
-- the session is part of the key.
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_session_idempotency
    ON report(session_id, idempotency_key) WHERE idempotency_key <> '';
-- A SYSTEM/USER report has no session; its idempotency key is workspace-scoped.
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_workspace_idempotency
    ON report(workspace_id, idempotency_key)
    WHERE source <> 'AGENT' AND idempotency_key <> '';
CREATE INDEX IF NOT EXISTS idx_report_owner_created ON report(owner_principal_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_report_agent_created ON report(agent_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_report_workspace_visible
    ON report(workspace_id, created_at DESC) WHERE workspace_visible AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_report_deleted ON report(deleted_at) WHERE deleted_at IS NOT NULL;
-- Every list view pages the live set newest first; only the workspace-visible slice
-- had an index, so an owner's and an administrator's list sorted a sequential scan
-- of a table with no retention window.
CREATE INDEX IF NOT EXISTS idx_report_workspace_live
    ON report(workspace_id, created_at DESC, id DESC)
    WHERE ready_at IS NOT NULL AND deleted_at IS NULL;
-- Both undelivered-report reclaimers filter one source by age over the live set.
CREATE INDEX IF NOT EXISTS idx_report_source_live
    ON report(source, created_at)
    WHERE ready_at IS NOT NULL AND deleted_at IS NULL;
-- The stale-PENDING reclaimer scans incomplete two-phase writes by age.
CREATE INDEX IF NOT EXISTS idx_report_pending
    ON report(created_at)
    WHERE ready_at IS NULL;
COMMENT ON TABLE report IS 'One durable report an agent published; bytes live behind filestore';
COMMENT ON COLUMN report.sha256 IS 'SHA-256 of the stored bytes';
COMMENT ON COLUMN report.ready_at IS 'NULL while the blob is not durably stored; a PENDING report is unreadable';
COMMENT ON COLUMN report.idempotency_key IS 'Per-session key for an agent publish; workspace-scoped for SYSTEM/USER';

-- The reports one transcript message delivers. A join table rather than JSONB so
-- the message read is one query and a report deletion is a cascade.
CREATE TABLE IF NOT EXISTS quality_agent_message_report (
    message_id BIGINT NOT NULL REFERENCES quality_agent_message(id) ON DELETE CASCADE,
    report_id BIGINT NOT NULL REFERENCES report(id) ON DELETE CASCADE,
    -- Rendering order as the model supplied it.
    ordinal INT2 NOT NULL,
    PRIMARY KEY (message_id, ordinal),
    UNIQUE (message_id, report_id)
);
CREATE INDEX IF NOT EXISTS idx_quality_agent_message_report_report
    ON quality_agent_message_report(report_id);
COMMENT ON TABLE quality_agent_message_report IS 'Reports a transcript message delivers; only owner-visible assistant rows carry rows here';

-- The patrol report row points at its durable artifact; legacy rows keep only
-- body_markdown and the frontend renders the old dialog for them.
ALTER TABLE quality_agent_report
    ADD COLUMN IF NOT EXISTS report_id BIGINT REFERENCES report(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_quality_agent_report_report ON quality_agent_report(report_id);
COMMENT ON COLUMN quality_agent_report.report_id IS 'Durable report artifact; NULL for a legacy row that only carries body_markdown';
-- The members a report is shared with. The member strings are canonical
-- (users/{id} or groups/{email}) and match the IAM grant convention, so group
-- expansion uses the same membership source as authorization.
CREATE TABLE IF NOT EXISTS report_share (
    id BIGSERIAL PRIMARY KEY,
    report_id BIGINT NOT NULL REFERENCES report(id) ON DELETE CASCADE,
    member TEXT NOT NULL,
    -- USER or GROUP, derived at write time from the member prefix.
    member_type TEXT NOT NULL,
    created_by_principal_id INT4 REFERENCES principal(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (report_id, member)
);
CREATE INDEX IF NOT EXISTS idx_report_share_member ON report_share(member);
COMMENT ON TABLE report_share IS 'Users and groups a report is shared with; workspace visibility is report.workspace_visible';
COMMENT ON COLUMN report_share.member IS 'Canonical member string users/{id} or groups/{email}';
-- The anonymous public link of a report. Only the SHA-256 digest of the token is
-- stored: the plaintext is shown to the owner once and can never be recovered, so
-- a database read cannot mint a working link. Rotating a link inserts a new row
-- and revokes the previous one; the history stays for the audit trail.
CREATE TABLE IF NOT EXISTS report_share_link (
    id BIGSERIAL PRIMARY KEY,
    report_id BIGINT NOT NULL REFERENCES report(id) ON DELETE CASCADE,
    -- SHA-256 of the token bytes, never the token itself.
    token_hash BYTEA NOT NULL,
    -- A short display/audit fingerprint; deliberately not a token prefix.
    token_fingerprint TEXT NOT NULL,
    created_by_principal_id INT4 REFERENCES principal(id),
    -- NULL means the link does not expire.
    expires_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_share_link_token ON report_share_link(token_hash);
CREATE INDEX IF NOT EXISTS idx_report_share_link_report ON report_share_link(report_id);
COMMENT ON TABLE report_share_link IS 'Anonymous public links to a report; only the token digest and a fingerprint are stored';
COMMENT ON COLUMN report_share_link.token_hash IS 'SHA-256 of the token bytes; the plaintext token is returned once at creation and never stored';
COMMENT ON COLUMN report_share_link.token_fingerprint IS 'A short display/audit fingerprint, not a token prefix';
COMMENT ON COLUMN report_share_link.expires_at IS 'NULL means the link does not expire';
-- Anchored comments on a report. A comment is one thread root or one reply; the
-- anchor is typed (format-specific kind plus a selector JSONB) and the row also
-- snapshots the report content hash so a future versioned report can say which
-- revision a comment was written against.
CREATE TABLE IF NOT EXISTS report_comment (
    id BIGSERIAL PRIMARY KEY,
    -- API-facing identity: workspaces/{workspace}/reports/{report}/comments/{id}.
    resource_id TEXT COLLATE "C" NOT NULL,
    report_id BIGINT NOT NULL REFERENCES report(id) ON DELETE CASCADE,
    -- NULL for a thread root; replies point at their root (v1 allows two levels).
    parent_id BIGINT REFERENCES report_comment(id) ON DELETE CASCADE,
    author_principal_id INT4 NOT NULL REFERENCES principal(id),
    body TEXT NOT NULL,
    -- The format-specific anchor kind ("markdown", "html"); empty on a reply,
    -- which inherits its thread's anchor instead of carrying its own.
    anchor_kind TEXT NOT NULL DEFAULT '',
    -- protojson of metaxisdata.store.ReportAnchor: the format-specific coordinates.
    anchor_selector JSONB NOT NULL DEFAULT '{}',
    -- The normalized selected text, bounded by the API.
    quoted_text TEXT NOT NULL DEFAULT '',
    -- SHA-256 of the report content the comment targets; content is immutable in
    -- v1, so this matches the report row.
    content_sha256 BYTEA NOT NULL,
    resolved_at TIMESTAMPTZ,
    resolved_by_principal_id INT4 REFERENCES principal(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_report_comment_resource ON report_comment(resource_id);
CREATE INDEX IF NOT EXISTS idx_report_comment_report_created ON report_comment(report_id, created_at);
CREATE INDEX IF NOT EXISTS idx_report_comment_parent ON report_comment(parent_id) WHERE parent_id IS NOT NULL;
COMMENT ON TABLE report_comment IS 'Anchored comments and replies on a report; the body is never copied to the audit ledger';
COMMENT ON COLUMN report_comment.anchor_selector IS 'protojson of metaxisdata.store.ReportAnchor';
COMMENT ON COLUMN report_comment.quoted_text IS 'The normalized selected text the comment points at';
COMMENT ON COLUMN report_comment.content_sha256 IS 'SHA-256 of the report content the comment was written against';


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

-- Give each quality agent its one Owner DM conversation, link the existing LEAD
-- sessions to it, and add the third session role (COLLAB) used by the group
-- collaboration lane. Existing LEAD/SUBAGENT behaviour is unchanged.

ALTER TABLE quality_agent_session
    ADD COLUMN IF NOT EXISTS conversation_id INT8 REFERENCES quality_agent_conversation(id) ON DELETE SET NULL;

-- Backfill one OWNER_DM room per agent. The workspace comes from the agent's
-- existing sessions when there is one, otherwise from the workspace setting.
INSERT INTO quality_agent_conversation (resource_id, workspace_id, agent_id, kind, title)
SELECT substr(md5('quality-agent-owner-dm:' || qa.id::text), 1, 16),
       COALESCE(
           (SELECT s.workspace_id FROM quality_agent_session s
             WHERE s.agent_id = qa.id AND s.role = 1
             ORDER BY s.id LIMIT 1),
           (SELECT value FROM setting WHERE name = 'WORKSPACE_ID'),
           ''
       ),
       qa.id,
       1,
       ''
FROM quality_agent qa
WHERE NOT EXISTS (
    SELECT 1 FROM quality_agent_conversation c
    WHERE c.agent_id = qa.id AND c.kind = 1 AND c.archived_at IS NULL
);

-- Every existing LEAD session (including archived ones) belongs to that room;
-- the partial unique index below only constrains active sessions.
UPDATE quality_agent_session s
SET conversation_id = c.id
FROM quality_agent_conversation c
WHERE s.role = 1
  AND s.conversation_id IS NULL
  AND c.agent_id = s.agent_id
  AND c.kind = 1
  AND c.archived_at IS NULL;

ALTER TABLE quality_agent_session
    DROP CONSTRAINT IF EXISTS quality_agent_session_role_check;
ALTER TABLE quality_agent_session
    ADD CONSTRAINT quality_agent_session_role_check CHECK (
        (role = 1 AND target_guid = '' AND parent_session_id IS NULL AND conversation_id IS NOT NULL)
        OR (role = 2 AND target_guid <> '' AND parent_session_id IS NOT NULL AND subagent_name <> '')
        OR (role = 3 AND target_guid = '' AND parent_session_id IS NULL AND subagent_name = '' AND conversation_id IS NOT NULL)
    );

CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_collab
    ON quality_agent_session(agent_id)
    WHERE archived_at IS NULL AND role = 3;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_conversation
    ON quality_agent_session(conversation_id)
    WHERE archived_at IS NULL AND conversation_id IS NOT NULL;

COMMENT ON COLUMN quality_agent_session.role IS '1 LEAD, 2 SUBAGENT, 3 COLLAB group lane (QualityAgentSessionRole)';
COMMENT ON COLUMN quality_agent_session.conversation_id IS 'Room of a LEAD or COLLAB session; NULL for a SUBAGENT';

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

-- Group-lane support: one COLLAB session per agent handles every bound group,
-- so it has no single conversation to point at. The session keeps its own
-- transcript and reads rooms through the per-room cursor and thread
-- subscriptions instead. Also adds the retention cleanup indexes.
ALTER TABLE quality_agent_session
    DROP CONSTRAINT IF EXISTS quality_agent_session_role_check;
UPDATE quality_agent_session SET conversation_id = NULL WHERE role = 3;
ALTER TABLE quality_agent_session
    ADD CONSTRAINT quality_agent_session_role_check CHECK (
        (role = 1 AND target_guid = '' AND parent_session_id IS NULL AND conversation_id IS NOT NULL)
        OR (role = 2 AND target_guid <> '' AND parent_session_id IS NOT NULL AND subagent_name <> '')
        OR (role = 3 AND target_guid = '' AND parent_session_id IS NULL AND subagent_name = '' AND conversation_id IS NULL)
    );

DROP INDEX IF EXISTS idx_quality_agent_session_conversation;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_session_lead_conversation
    ON quality_agent_session(conversation_id)
    WHERE archived_at IS NULL AND role = 1 AND conversation_id IS NOT NULL;

COMMENT ON COLUMN quality_agent_session.conversation_id IS 'Owner DM room of a LEAD session; NULL for a SUBAGENT or the agent-wide COLLAB session';

-- Retention sweeps delete terminal inbox/outbox rows by age; a partial index keeps
-- the sweep off the pending queue's hot path.
CREATE INDEX IF NOT EXISTS idx_quality_agent_channel_event_processed
    ON quality_agent_channel_event(status, processed_at)
    WHERE processed_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_quality_agent_outbound_message_terminal
    ON quality_agent_outbound_message(state, updated_at)
    WHERE state IN (3, 4, 5);

-- Action approvals: a group member's publish request is frozen into a plan and
-- waits for the agent owner's decision. The independent executor applies the
-- frozen plan once, re-validating it and recording STALE/FAILED without
-- bypassing run/repair budgets. The table also links the request message and
-- the owner-visible decision, and its revision is the CAS token for decisions.
CREATE TABLE IF NOT EXISTS quality_agent_action_approval (
    id BIGSERIAL PRIMARY KEY,
    resource_id TEXT COLLATE "C" NOT NULL,
    workspace_id TEXT COLLATE "C" NOT NULL,
    agent_id INT4 NOT NULL REFERENCES quality_agent(id) ON DELETE CASCADE,
    conversation_id INT8 NOT NULL REFERENCES quality_agent_conversation(id) ON DELETE CASCADE,
    -- The request message id stays on the approval after room retention prunes the
    -- message, so it is provenance rather than a foreign key.
    request_room_message_id INT8,
    requester_principal_id INT4 REFERENCES principal(id) ON DELETE SET NULL,
    requester_name TEXT NOT NULL DEFAULT '',
    -- The owner the approval is addressed to; ownership transfer updates it.
    approver_principal_id INT4 REFERENCES principal(id) ON DELETE SET NULL,
    -- 1 RUN_CHECK, 2 REPAIR_CHECK, 3 CONTROL_CHECK, 4 ADOPT_PENDING_DRAFTS.
    action INT2 NOT NULL CHECK (action BETWEEN 1 AND 4),
    -- Stored as QualityAgentActionPlan (proto/store/store/agent_im.proto).
    plan JSONB NOT NULL DEFAULT '{}',
    plan_hash TEXT NOT NULL DEFAULT '',
    -- Dedupe identity: conversation, requester, action and frozen plan hash.
    dedupe_key TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    risk TEXT NOT NULL DEFAULT '',
    -- 1 PENDING, 2 APPROVED, 3 EXECUTING, 4 EXECUTED, 5 FAILED, 6 STALE,
    -- 7 DENIED, 8 EXPIRED, 9 CANCELLED (QualityAgentActionApprovalStatus).
    status INT2 NOT NULL DEFAULT 1 CHECK (status BETWEEN 1 AND 9),
    -- Row revision for compare-and-set decisions and execution claims.
    revision INT4 NOT NULL DEFAULT 1,
    decided_by INT4 REFERENCES principal(id) ON DELETE SET NULL,
    decided_at TIMESTAMPTZ,
    execution_started_at TIMESTAMPTZ,
    executed_at TIMESTAMPTZ,
    -- Stored as QualityAgentActionExecutionResult (proto/store/store/agent_im.proto).
    execution_result JSONB NOT NULL DEFAULT '{}',
    error TEXT NOT NULL DEFAULT '',
    status_reason TEXT NOT NULL DEFAULT '',
    attempts INT2 NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_action_approval_resource
    ON quality_agent_action_approval(resource_id);
-- One active approval per frozen plan: a repeated publish call returns the
-- existing row while it is pending, approved or executing.
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_agent_action_approval_dedupe
    ON quality_agent_action_approval(agent_id, dedupe_key)
    WHERE dedupe_key <> '' AND status IN (1, 2, 3);
CREATE INDEX IF NOT EXISTS idx_quality_agent_action_approval_agent_status
    ON quality_agent_action_approval(agent_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_action_approval_conversation
    ON quality_agent_action_approval(conversation_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quality_agent_action_approval_expiry
    ON quality_agent_action_approval(status, expires_at)
    WHERE status = 1;
CREATE INDEX IF NOT EXISTS idx_quality_agent_action_approval_claim
    ON quality_agent_action_approval(status, updated_at)
    WHERE status IN (2, 3);
COMMENT ON TABLE quality_agent_action_approval IS 'Frozen publish plans waiting for or decided by a quality agent owner';
COMMENT ON COLUMN quality_agent_action_approval.action IS 'Stored as QualityAgentActionKind (proto/store/store/agent_im.proto); 1 RUN_CHECK, 2 REPAIR_CHECK, 3 CONTROL_CHECK, 4 ADOPT_PENDING_DRAFTS';
COMMENT ON COLUMN quality_agent_action_approval.plan IS 'Stored as QualityAgentActionPlan (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_action_approval.status IS 'Stored as QualityAgentActionApprovalStatus (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_action_approval.execution_result IS 'Stored as QualityAgentActionExecutionResult (proto/store/store/agent_im.proto)';
COMMENT ON COLUMN quality_agent_action_approval.approver_principal_id IS 'The current owner the pending approval is addressed to; ownership transfer updates it';
COMMENT ON COLUMN quality_agent_action_approval.dedupe_key IS 'Conversation, requester, action and plan hash of the active request';
COMMENT ON COLUMN quality_agent_action_approval.revision IS 'Compare-and-set token for decisions and execution claims';

-- Agent pause suspends active group bindings; START resumes only the bindings the
-- pause suspended, leaving a binding the owner suspended manually suspended.
ALTER TABLE quality_agent_conversation_binding
    ADD COLUMN IF NOT EXISTS suspended_by_agent BOOLEAN NOT NULL DEFAULT FALSE;
COMMENT ON COLUMN quality_agent_conversation_binding.suspended_by_agent IS 'TRUE when an agent PAUSE suspended this binding; START resumes only these bindings';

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
