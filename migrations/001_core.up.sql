-- Linchpin core schema: practice management (contacts, matters, tasks, files, email, agents, plugins and modules).
-- Paid modules create their own tables through the module migration runner.

CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

CREATE OR REPLACE FUNCTION public.next_matter_reference(s text)
 RETURNS text
 LANGUAGE plpgsql
AS $function$
DECLARE seq bigint; candidate text; taken boolean;
BEGIN
    LOOP
        seq := nextval(format('%I.matter_reference_seq',s)::regclass);
        candidate := 'MAT-' || lpad(seq::text, greatest(5,length(seq::text)), '0');
        EXECUTE format('SELECT EXISTS(SELECT FROM %I.matters WHERE lower(reference)=lower($1))',s)
            INTO taken USING candidate;
        IF NOT taken THEN RETURN candidate; END IF;
    END LOOP;
END $function$;


CREATE OR REPLACE FUNCTION public.audit_removed_member_matter_access()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
DECLARE
    tenant_schema TEXT;
    affected RECORD;
BEGIN
    SELECT schema_name INTO tenant_schema FROM public.tenants WHERE id = OLD.tenant_id;
    IF tenant_schema IS NULL THEN RETURN OLD; END IF;
    IF to_regclass(format('%I.matter_access', tenant_schema)) IS NULL THEN RETURN OLD; END IF;
    FOR affected IN EXECUTE format(
        'SELECT m.id, m.restricted FROM %1$I.matters m JOIN %1$I.matter_access a
         ON a.matter_id = m.id AND a.tenant_id = m.tenant_id
         WHERE a.tenant_id = $1 AND a.user_id = $2 ORDER BY m.id FOR UPDATE OF m', tenant_schema)
        USING OLD.tenant_id, OLD.user_id
    LOOP
        EXECUTE format(
            'INSERT INTO %1$I.matter_access_events (tenant_id, matter_id, actor_user_id, restricted, user_ids)
             SELECT $1, $2, $3, $4, COALESCE(jsonb_agg(user_id ORDER BY user_id), ''[]''::jsonb)
             FROM %1$I.matter_access WHERE tenant_id = $1 AND matter_id = $2 AND user_id <> $5', tenant_schema)
            USING OLD.tenant_id, affected.id, NULLIF(current_setting('app.matter_access_actor', true), '')::uuid, affected.restricted, OLD.user_id;
    END LOOP;
    RETURN OLD;
END;
$function$;


CREATE OR REPLACE FUNCTION public.cancel_disabled_agent_runs()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
BEGIN
    IF TG_TABLE_NAME = 'tenants' THEN
        UPDATE public.agent_runs SET status='cancelled',secret_hash=NULL
        WHERE tenant_id=NEW.id AND status='claimed';
    ELSE
        UPDATE public.agent_runs SET status='cancelled',secret_hash=NULL
        WHERE tenant_id=NEW.tenant_id AND agent_id=NEW.user_id AND status IN ('claimed','queued');
        UPDATE public.agent_runner_credentials SET revoked=true WHERE tenant_id=NEW.tenant_id AND agent_id=NEW.user_id;
    END IF;
    RETURN NEW;
END $function$;


CREATE OR REPLACE FUNCTION public.reject_sample_tag_change()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
BEGIN
    IF ('sample'=ANY(OLD.tags)) IS DISTINCT FROM ('sample'=ANY(NEW.tags)) THEN
        RAISE EXCEPTION 'the sample tag cannot be added or removed' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $function$;


CREATE OR REPLACE FUNCTION public.reject_task_history_mutation()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
BEGIN
    RAISE EXCEPTION 'Task history is append only';
END $function$;

CREATE TABLE public.agent_model_assignments (
    tenant_id uuid NOT NULL,
    agent_id character varying(50) NOT NULL,
    provider character varying(100) NOT NULL,
    model character varying(200) NOT NULL,
    updated_by uuid,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.agent_runner_credentials (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    secret_hash text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone DEFAULT (now() + '90 days'::interval) NOT NULL,
    revoked boolean DEFAULT false NOT NULL,
    CONSTRAINT agent_runner_credentials_check CHECK ((expires_at <= (created_at + '90 days'::interval)))
);

CREATE TABLE public.agent_runs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    task_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    instructions text NOT NULL,
    review_column_id uuid NOT NULL,
    approved_column_id uuid NOT NULL,
    changes_column_id uuid NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    progress text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    credential_id uuid,
    secret_hash text,
    claimed_at timestamp with time zone,
    expires_at timestamp with time zone,
    heartbeat_at timestamp with time zone,
    draft_attempts smallint DEFAULT 0 NOT NULL,
    CONSTRAINT agent_runs_check CHECK (((status = 'claimed'::text) = (secret_hash IS NOT NULL))),
    CONSTRAINT agent_runs_check1 CHECK (((status <> 'claimed'::text) OR ((credential_id IS NOT NULL) AND (claimed_at IS NOT NULL) AND (expires_at IS NOT NULL) AND (expires_at <= (claimed_at + '24:00:00'::interval))))),
    CONSTRAINT agent_runs_draft_attempts_check CHECK (((draft_attempts >= 0) AND (draft_attempts <= 2))),
    CONSTRAINT agent_runs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'claimed'::text, 'finished'::text, 'failed'::text, 'cancelled'::text])))
);

CREATE TABLE public.api_tokens (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    name character varying(255) NOT NULL,
    token_hash character(64) NOT NULL,
    token_prefix character varying(24) NOT NULL,
    last_used_at timestamp with time zone,
    expires_at timestamp with time zone,
    revoked_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.chat_conversations (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    agent text NOT NULL,
    title text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL
);

CREATE TABLE public.chat_turns (
    id bigint NOT NULL,
    conversation_id uuid NOT NULL,
    question text NOT NULL,
    answer text NOT NULL,
    attachments jsonb
);

ALTER TABLE public.chat_turns ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.chat_turns_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.module_installation (
    singleton boolean NOT NULL,
    installation_id uuid NOT NULL,
    CONSTRAINT module_installation_singleton_check CHECK (singleton)
);

CREATE TABLE public.module_migrations (
    module_id text NOT NULL,
    migration text NOT NULL,
    applied_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.module_operation_results (
    tenant_id uuid NOT NULL,
    module_id text NOT NULL,
    operation_id text NOT NULL,
    result jsonb NOT NULL
);

CREATE TABLE public.module_requirements (
    module_id text NOT NULL
);

CREATE TABLE public.passkey_ceremonies (
    id uuid NOT NULL,
    purpose character varying(16) NOT NULL,
    user_id uuid,
    browser_binding character(64) NOT NULL,
    session_data jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT passkey_ceremonies_check CHECK ((((purpose)::text = 'registration'::text) = (user_id IS NOT NULL))),
    CONSTRAINT passkey_ceremonies_purpose_check CHECK (((purpose)::text = ANY ((ARRAY['registration'::character varying, 'login'::character varying])::text[])))
);

CREATE TABLE public.passkey_credentials (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    user_id uuid NOT NULL,
    credential_id bytea NOT NULL,
    credential jsonb NOT NULL,
    label character varying(100) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_used_at timestamp with time zone,
    CONSTRAINT passkey_credentials_label_check CHECK ((length(btrim((label)::text)) > 0))
);

CREATE TABLE public.password_reset_tokens (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    user_id uuid NOT NULL,
    token_hash character(64) NOT NULL,
    requested_email character varying(255) NOT NULL,
    request_ip text,
    user_agent text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    used_at timestamp with time zone
);

CREATE TABLE public.plugin_migrations (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    plugin_id uuid NOT NULL,
    version character varying(50) NOT NULL,
    filename character varying(255) NOT NULL,
    applied_at timestamp with time zone DEFAULT now(),
    checksum character varying(64)
);

CREATE TABLE public.plugin_registries (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name character varying(255) NOT NULL,
    url character varying(500) NOT NULL,
    description text,
    is_official boolean DEFAULT false,
    is_active boolean DEFAULT true,
    last_synced_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now()
);

CREATE TABLE public.plugins (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name character varying(100) NOT NULL,
    display_name character varying(255) NOT NULL,
    description text,
    version character varying(50) NOT NULL,
    repository_url character varying(500) NOT NULL,
    repository_type character varying(20) DEFAULT 'github'::character varying,
    author character varying(255),
    license character varying(50),
    homepage_url character varying(500),
    state character varying(20) DEFAULT 'installed'::character varying NOT NULL,
    granted_permissions text[] DEFAULT '{}'::text[],
    manifest jsonb NOT NULL,
    installed_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now(),
    CONSTRAINT valid_plugin_state CHECK (((state)::text = ANY ((ARRAY['installed'::character varying, 'enabled'::character varying, 'disabled'::character varying, 'failed'::character varying])::text[])))
);

CREATE TABLE public.product_feedback_receipts (
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    request_id uuid NOT NULL,
    fingerprint bytea NOT NULL,
    sent boolean DEFAULT false NOT NULL,
    CONSTRAINT product_feedback_receipts_fingerprint_check CHECK ((octet_length(fingerprint) = 32))
);

CREATE TABLE public.provider_call_audit (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    tenant_id uuid NOT NULL,
    user_id uuid,
    provider character varying(100) NOT NULL,
    feature character varying(100) NOT NULL,
    outcome character varying(32) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.refresh_sessions (
    id uuid NOT NULL,
    user_id uuid NOT NULL,
    token_hash character(64) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_used_at timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone
);

CREATE TABLE public.registry_releases (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    registry_id uuid NOT NULL,
    name character varying(100) NOT NULL,
    version character varying(50) NOT NULL,
    commit_sha character varying(64) NOT NULL,
    commit_digest character varying(64),
    artifact_sha256 character varying(64) NOT NULL,
    artifact_url text NOT NULL,
    manifest_path character varying(500) NOT NULL,
    description text,
    is_latest boolean DEFAULT false NOT NULL,
    is_trusted boolean DEFAULT false NOT NULL,
    published_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    repository_url text DEFAULT ''::text NOT NULL,
    is_verified boolean DEFAULT false NOT NULL,
    min_app_version text DEFAULT ''::text NOT NULL,
    dependencies jsonb DEFAULT '[]'::jsonb NOT NULL
);

CREATE TABLE public.security_audit_events (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    actor_user_id uuid,
    actor_email character varying(255),
    action character varying(64) NOT NULL,
    target_user_id uuid,
    target_email character varying(255),
    request_ip text,
    user_agent text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.tenant_audit_events (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    tenant_id uuid NOT NULL,
    actor_user_id uuid,
    action character varying(64) NOT NULL,
    target_type character varying(64) NOT NULL,
    target_id text NOT NULL,
    target_email text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.tenant_credentials (
    tenant_id uuid NOT NULL,
    provider character varying(100) NOT NULL,
    field character varying(100) NOT NULL,
    ciphertext bytea NOT NULL,
    nonce bytea NOT NULL,
    last4 character varying(4) DEFAULT ''::character varying NOT NULL,
    updated_by uuid,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.tenant_data_keys (
    tenant_id uuid NOT NULL,
    wrapped_key bytea NOT NULL,
    wrap_nonce bytea NOT NULL,
    master_key_version integer NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT tenant_data_keys_master_key_version_check CHECK ((master_key_version > 0))
);

CREATE TABLE public.tenant_modules (
    tenant_id uuid NOT NULL,
    module_id text NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    enabled_by uuid,
    enabled_at timestamp with time zone,
    revision bigint DEFAULT 0 NOT NULL,
    issued_at bigint DEFAULT 0 NOT NULL,
    receipt text DEFAULT ''::text NOT NULL
);

CREATE TABLE public.tenant_plugins (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    plugin_id uuid NOT NULL,
    is_enabled boolean DEFAULT false,
    settings jsonb DEFAULT '{}'::jsonb,
    enabled_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now()
);

CREATE TABLE public.tenant_provider_acknowledgements (
    tenant_id uuid NOT NULL,
    provider character varying(100) NOT NULL,
    acknowledged_by uuid,
    acknowledged_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.tenant_users (
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    role character varying(50) DEFAULT 'user'::character varying NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    invited_by uuid,
    invited_at timestamp with time zone,
    is_active boolean DEFAULT true NOT NULL,
    CONSTRAINT tenant_users_role_check CHECK (((role)::text = ANY ((ARRAY['owner'::character varying, 'admin'::character varying, 'accountant'::character varying, 'viewer'::character varying, 'agent'::character varying])::text[])))
);

CREATE TABLE public.tenants (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    name character varying(255) NOT NULL,
    slug character varying(100) NOT NULL,
    schema_name character varying(100) NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    onboarding_completed boolean DEFAULT false NOT NULL,
    vertical text,
    chat_retention_days integer DEFAULT 30 NOT NULL,
    agents_paused boolean DEFAULT false NOT NULL,
    CONSTRAINT tenants_chat_retention_days_check CHECK (((chat_retention_days >= 1) AND (chat_retention_days <= 3650)))
);

CREATE TABLE public.user_invitations (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    email character varying(255) NOT NULL,
    role character varying(50) NOT NULL,
    invited_by uuid NOT NULL,
    token character varying(255) NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    accepted_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now(),
    CONSTRAINT user_invitations_role_check CHECK (((role)::text = ANY ((ARRAY['admin'::character varying, 'accountant'::character varying, 'viewer'::character varying])::text[])))
);

CREATE TABLE public.users (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    email character varying(255) NOT NULL,
    password_hash character varying(255) NOT NULL,
    name character varying(255) NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    phone character varying(50) DEFAULT ''::character varying NOT NULL,
    jurisdiction character varying(3) DEFAULT ''::character varying NOT NULL,
    license_type text DEFAULT 'none'::text NOT NULL,
    license_number character varying(20) DEFAULT ''::character varying NOT NULL,
    CONSTRAINT users_license_number_needs_license CHECK (((license_type <> 'none'::text) OR ((license_number)::text = ''::text))),
    CONSTRAINT users_license_type_check CHECK ((license_type = ANY (ARRAY['none'::text, 'lawyer'::text, 'paralegal'::text])))
);

CREATE TABLE public.webhook_deliveries (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    tenant_id uuid NOT NULL,
    endpoint_id uuid NOT NULL,
    event_id text NOT NULL,
    event_type character varying(128) NOT NULL,
    status character varying(16) NOT NULL,
    status_code integer,
    attempt_number integer DEFAULT 1 NOT NULL,
    request_body jsonb DEFAULT '{}'::jsonb NOT NULL,
    response_body text DEFAULT ''::text NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    delivered_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT webhook_deliveries_attempt_check CHECK ((attempt_number > 0)),
    CONSTRAINT webhook_deliveries_status_check CHECK (((status)::text = ANY ((ARRAY['SUCCEEDED'::character varying, 'FAILED'::character varying])::text[])))
);

CREATE TABLE public.webhook_endpoints (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    tenant_id uuid NOT NULL,
    name character varying(255) NOT NULL,
    url text NOT NULL,
    events text[] DEFAULT '{}'::text[] NOT NULL,
    secret text DEFAULT ''::text NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    last_delivery_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT webhook_endpoints_events_not_empty CHECK ((COALESCE(array_length(events, 1), 0) > 0))
);

ALTER TABLE ONLY public.agent_model_assignments
    ADD CONSTRAINT agent_model_assignments_pkey PRIMARY KEY (tenant_id, agent_id);

ALTER TABLE ONLY public.agent_runner_credentials
    ADD CONSTRAINT agent_runner_credentials_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.agent_runner_credentials
    ADD CONSTRAINT agent_runner_credentials_secret_hash_key UNIQUE (secret_hash);

ALTER TABLE ONLY public.agent_runner_credentials
    ADD CONSTRAINT agent_runner_credentials_tenant_id_agent_id_id_key UNIQUE (tenant_id, agent_id, id);

ALTER TABLE ONLY public.agent_runs
    ADD CONSTRAINT agent_runs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.agent_runs
    ADD CONSTRAINT agent_runs_secret_hash_key UNIQUE (secret_hash);

ALTER TABLE ONLY public.api_tokens
    ADD CONSTRAINT api_tokens_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.api_tokens
    ADD CONSTRAINT api_tokens_token_hash_key UNIQUE (token_hash);

ALTER TABLE ONLY public.chat_conversations
    ADD CONSTRAINT chat_conversations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.chat_turns
    ADD CONSTRAINT chat_turns_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.module_installation
    ADD CONSTRAINT module_installation_installation_id_key UNIQUE (installation_id);

ALTER TABLE ONLY public.module_installation
    ADD CONSTRAINT module_installation_pkey PRIMARY KEY (singleton);

ALTER TABLE ONLY public.module_migrations
    ADD CONSTRAINT module_migrations_pkey PRIMARY KEY (module_id, migration);

ALTER TABLE ONLY public.module_operation_results
    ADD CONSTRAINT module_operation_results_pkey PRIMARY KEY (tenant_id, module_id, operation_id);

ALTER TABLE ONLY public.module_requirements
    ADD CONSTRAINT module_requirements_pkey PRIMARY KEY (module_id);

ALTER TABLE ONLY public.passkey_ceremonies
    ADD CONSTRAINT passkey_ceremonies_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.passkey_credentials
    ADD CONSTRAINT passkey_credentials_credential_id_key UNIQUE (credential_id);

ALTER TABLE ONLY public.passkey_credentials
    ADD CONSTRAINT passkey_credentials_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.password_reset_tokens
    ADD CONSTRAINT password_reset_tokens_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.password_reset_tokens
    ADD CONSTRAINT password_reset_tokens_token_hash_key UNIQUE (token_hash);

ALTER TABLE ONLY public.plugin_migrations
    ADD CONSTRAINT plugin_migrations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.plugin_migrations
    ADD CONSTRAINT plugin_migrations_plugin_id_filename_key UNIQUE (plugin_id, filename);

ALTER TABLE ONLY public.plugin_registries
    ADD CONSTRAINT plugin_registries_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.plugin_registries
    ADD CONSTRAINT plugin_registries_url_key UNIQUE (url);

ALTER TABLE ONLY public.plugins
    ADD CONSTRAINT plugins_name_key UNIQUE (name);

ALTER TABLE ONLY public.plugins
    ADD CONSTRAINT plugins_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.product_feedback_receipts
    ADD CONSTRAINT product_feedback_receipts_pkey PRIMARY KEY (tenant_id, user_id, request_id);

ALTER TABLE ONLY public.provider_call_audit
    ADD CONSTRAINT provider_call_audit_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.refresh_sessions
    ADD CONSTRAINT refresh_sessions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.refresh_sessions
    ADD CONSTRAINT refresh_sessions_token_hash_key UNIQUE (token_hash);

ALTER TABLE ONLY public.registry_releases
    ADD CONSTRAINT registry_releases_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.registry_releases
    ADD CONSTRAINT registry_releases_unique_version UNIQUE (registry_id, name, version);

ALTER TABLE ONLY public.security_audit_events
    ADD CONSTRAINT security_audit_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tenant_audit_events
    ADD CONSTRAINT tenant_audit_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tenant_credentials
    ADD CONSTRAINT tenant_credentials_pkey PRIMARY KEY (tenant_id, provider, field);

ALTER TABLE ONLY public.tenant_data_keys
    ADD CONSTRAINT tenant_data_keys_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY public.tenant_modules
    ADD CONSTRAINT tenant_modules_pkey PRIMARY KEY (tenant_id, module_id);

ALTER TABLE ONLY public.tenant_plugins
    ADD CONSTRAINT tenant_plugins_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tenant_plugins
    ADD CONSTRAINT tenant_plugins_tenant_id_plugin_id_key UNIQUE (tenant_id, plugin_id);

ALTER TABLE ONLY public.tenant_provider_acknowledgements
    ADD CONSTRAINT tenant_provider_acknowledgements_pkey PRIMARY KEY (tenant_id, provider);

ALTER TABLE ONLY public.tenant_users
    ADD CONSTRAINT tenant_users_pkey PRIMARY KEY (tenant_id, user_id);

ALTER TABLE ONLY public.tenants
    ADD CONSTRAINT tenants_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tenants
    ADD CONSTRAINT tenants_schema_name_key UNIQUE (schema_name);

ALTER TABLE ONLY public.tenants
    ADD CONSTRAINT tenants_slug_key UNIQUE (slug);

ALTER TABLE ONLY public.user_invitations
    ADD CONSTRAINT user_invitations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.user_invitations
    ADD CONSTRAINT user_invitations_tenant_id_email_key UNIQUE (tenant_id, email);

ALTER TABLE ONLY public.user_invitations
    ADD CONSTRAINT user_invitations_token_key UNIQUE (token);

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_email_key UNIQUE (email);

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.webhook_endpoints
    ADD CONSTRAINT webhook_endpoints_pkey PRIMARY KEY (id);

CREATE UNIQUE INDEX agent_runs_active_task ON public.agent_runs USING btree (tenant_id, task_id) WHERE (status = ANY (ARRAY['queued'::text, 'claimed'::text]));

CREATE INDEX agent_runs_agent_history ON public.agent_runs USING btree (tenant_id, agent_id, created_at DESC);

CREATE INDEX agent_runs_agent_queue ON public.agent_runs USING btree (tenant_id, agent_id, created_at, id) WHERE (status = 'queued'::text);

CREATE INDEX agent_runs_task_history ON public.agent_runs USING btree (tenant_id, task_id, created_at DESC, id DESC);

CREATE INDEX chat_history_expiry ON public.chat_conversations USING btree (expires_at);

CREATE INDEX chat_history_owner ON public.chat_conversations USING btree (tenant_id, user_id, updated_at DESC);

CREATE INDEX chat_turn_order ON public.chat_turns USING btree (conversation_id, id);

CREATE INDEX idx_api_tokens_active ON public.api_tokens USING btree (token_hash, revoked_at, expires_at);

CREATE INDEX idx_api_tokens_tenant_user ON public.api_tokens USING btree (tenant_id, user_id);

CREATE INDEX idx_invitations_email ON public.user_invitations USING btree (email);

CREATE INDEX idx_invitations_token ON public.user_invitations USING btree (token) WHERE (accepted_at IS NULL);

CREATE INDEX idx_passkey_ceremonies_expires ON public.passkey_ceremonies USING btree (expires_at);

CREATE INDEX idx_passkey_ceremonies_user ON public.passkey_ceremonies USING btree (user_id) WHERE (user_id IS NOT NULL);

CREATE INDEX idx_passkey_credentials_user ON public.passkey_credentials USING btree (user_id);

CREATE INDEX idx_password_reset_tokens_email_created ON public.password_reset_tokens USING btree (lower((requested_email)::text), created_at DESC);

CREATE INDEX idx_password_reset_tokens_user_active ON public.password_reset_tokens USING btree (user_id, expires_at) WHERE (used_at IS NULL);

CREATE INDEX idx_plugin_migrations_plugin_id ON public.plugin_migrations USING btree (plugin_id);

CREATE INDEX idx_plugin_registries_active ON public.plugin_registries USING btree (is_active);

CREATE INDEX idx_plugins_name ON public.plugins USING btree (name);

CREATE INDEX idx_plugins_state ON public.plugins USING btree (state);

CREATE INDEX idx_provider_call_audit_tenant_created ON public.provider_call_audit USING btree (tenant_id, created_at DESC);

CREATE INDEX idx_refresh_sessions_user_active ON public.refresh_sessions USING btree (user_id, expires_at) WHERE (revoked_at IS NULL);

CREATE INDEX idx_registry_releases_registry ON public.registry_releases USING btree (registry_id);

CREATE INDEX idx_registry_releases_trusted_repo ON public.registry_releases USING btree (repository_url) WHERE (is_trusted AND is_verified);

CREATE INDEX idx_security_audit_events_action ON public.security_audit_events USING btree (action);

CREATE INDEX idx_security_audit_events_actor_created ON public.security_audit_events USING btree (actor_user_id, created_at DESC);

CREATE INDEX idx_security_audit_events_target_created ON public.security_audit_events USING btree (target_user_id, created_at DESC);

CREATE INDEX idx_tenant_audit_events_action ON public.tenant_audit_events USING btree (action);

CREATE INDEX idx_tenant_audit_events_tenant_created ON public.tenant_audit_events USING btree (tenant_id, created_at DESC);

CREATE INDEX idx_tenant_plugins_enabled ON public.tenant_plugins USING btree (tenant_id, is_enabled);

CREATE INDEX idx_tenant_plugins_plugin_id ON public.tenant_plugins USING btree (plugin_id);

CREATE INDEX idx_tenant_plugins_tenant_id ON public.tenant_plugins USING btree (tenant_id);

CREATE INDEX idx_webhook_deliveries_endpoint_created ON public.webhook_deliveries USING btree (endpoint_id, delivered_at DESC);

CREATE INDEX idx_webhook_deliveries_tenant_event ON public.webhook_deliveries USING btree (tenant_id, event_type, delivered_at DESC);

CREATE INDEX idx_webhook_endpoints_events ON public.webhook_endpoints USING gin (events);

CREATE INDEX idx_webhook_endpoints_tenant_active ON public.webhook_endpoints USING btree (tenant_id, is_active);

CREATE UNIQUE INDEX idx_webhook_endpoints_tenant_name ON public.webhook_endpoints USING btree (tenant_id, lower((name)::text));

CREATE UNIQUE INDEX tenant_agent_user ON public.tenant_users USING btree (user_id) WHERE ((role)::text = 'agent'::text);

CREATE TRIGGER audit_removed_member_matter_access BEFORE DELETE ON public.tenant_users FOR EACH ROW EXECUTE FUNCTION public.audit_removed_member_matter_access();

CREATE TRIGGER cancel_paused_agent_runs AFTER UPDATE OF agents_paused ON public.tenants FOR EACH ROW WHEN ((new.agents_paused AND (NOT old.agents_paused))) EXECUTE FUNCTION public.cancel_disabled_agent_runs();

CREATE TRIGGER cancel_revoked_agent_runs AFTER UPDATE OF is_active ON public.tenant_users FOR EACH ROW WHEN ((((old.role)::text = 'agent'::text) AND old.is_active AND (NOT new.is_active))) EXECUTE FUNCTION public.cancel_disabled_agent_runs();

ALTER TABLE ONLY public.agent_model_assignments
    ADD CONSTRAINT agent_model_assignments_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.agent_model_assignments
    ADD CONSTRAINT agent_model_assignments_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.agent_runner_credentials
    ADD CONSTRAINT agent_runner_credentials_tenant_id_agent_id_fkey FOREIGN KEY (tenant_id, agent_id) REFERENCES public.tenant_users(tenant_id, user_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.agent_runs
    ADD CONSTRAINT agent_runs_tenant_id_agent_id_credential_id_fkey FOREIGN KEY (tenant_id, agent_id, credential_id) REFERENCES public.agent_runner_credentials(tenant_id, agent_id, id) ON DELETE CASCADE;

ALTER TABLE ONLY public.agent_runs
    ADD CONSTRAINT agent_runs_tenant_id_agent_id_fkey FOREIGN KEY (tenant_id, agent_id) REFERENCES public.tenant_users(tenant_id, user_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.api_tokens
    ADD CONSTRAINT api_tokens_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.api_tokens
    ADD CONSTRAINT api_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_conversations
    ADD CONSTRAINT chat_conversations_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_conversations
    ADD CONSTRAINT chat_conversations_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_turns
    ADD CONSTRAINT chat_turns_conversation_id_fkey FOREIGN KEY (conversation_id) REFERENCES public.chat_conversations(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.module_operation_results
    ADD CONSTRAINT module_operation_results_module_id_fkey FOREIGN KEY (module_id) REFERENCES public.module_requirements(module_id);

ALTER TABLE ONLY public.module_operation_results
    ADD CONSTRAINT module_operation_results_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id);

ALTER TABLE ONLY public.passkey_ceremonies
    ADD CONSTRAINT passkey_ceremonies_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.passkey_credentials
    ADD CONSTRAINT passkey_credentials_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.password_reset_tokens
    ADD CONSTRAINT password_reset_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.plugin_migrations
    ADD CONSTRAINT plugin_migrations_plugin_id_fkey FOREIGN KEY (plugin_id) REFERENCES public.plugins(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.product_feedback_receipts
    ADD CONSTRAINT product_feedback_receipts_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.product_feedback_receipts
    ADD CONSTRAINT product_feedback_receipts_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.provider_call_audit
    ADD CONSTRAINT provider_call_audit_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.provider_call_audit
    ADD CONSTRAINT provider_call_audit_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.refresh_sessions
    ADD CONSTRAINT refresh_sessions_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.registry_releases
    ADD CONSTRAINT registry_releases_registry_id_fkey FOREIGN KEY (registry_id) REFERENCES public.plugin_registries(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.security_audit_events
    ADD CONSTRAINT security_audit_events_actor_user_id_fkey FOREIGN KEY (actor_user_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.security_audit_events
    ADD CONSTRAINT security_audit_events_target_user_id_fkey FOREIGN KEY (target_user_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tenant_audit_events
    ADD CONSTRAINT tenant_audit_events_actor_user_id_fkey FOREIGN KEY (actor_user_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tenant_audit_events
    ADD CONSTRAINT tenant_audit_events_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenant_credentials
    ADD CONSTRAINT tenant_credentials_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenant_credentials
    ADD CONSTRAINT tenant_credentials_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tenant_data_keys
    ADD CONSTRAINT tenant_data_keys_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenant_modules
    ADD CONSTRAINT tenant_modules_enabled_by_fkey FOREIGN KEY (enabled_by) REFERENCES public.users(id);

ALTER TABLE ONLY public.tenant_modules
    ADD CONSTRAINT tenant_modules_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id);

ALTER TABLE ONLY public.tenant_plugins
    ADD CONSTRAINT tenant_plugins_plugin_id_fkey FOREIGN KEY (plugin_id) REFERENCES public.plugins(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenant_plugins
    ADD CONSTRAINT tenant_plugins_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenant_provider_acknowledgements
    ADD CONSTRAINT tenant_provider_acknowledgements_acknowledged_by_fkey FOREIGN KEY (acknowledged_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tenant_provider_acknowledgements
    ADD CONSTRAINT tenant_provider_acknowledgements_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenant_users
    ADD CONSTRAINT tenant_users_invited_by_fkey FOREIGN KEY (invited_by) REFERENCES public.users(id);

ALTER TABLE ONLY public.tenant_users
    ADD CONSTRAINT tenant_users_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenant_users
    ADD CONSTRAINT tenant_users_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.user_invitations
    ADD CONSTRAINT user_invitations_invited_by_fkey FOREIGN KEY (invited_by) REFERENCES public.users(id);

ALTER TABLE ONLY public.user_invitations
    ADD CONSTRAINT user_invitations_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_endpoint_id_fkey FOREIGN KEY (endpoint_id) REFERENCES public.webhook_endpoints(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.webhook_endpoints
    ADD CONSTRAINT webhook_endpoints_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

-- create_tenant_schema creates one firm's schema with the core tables.
CREATE OR REPLACE FUNCTION public.create_tenant_schema(schema_name text)
 RETURNS void
 LANGUAGE plpgsql
AS $function$
BEGIN
    EXECUTE format('CREATE SCHEMA IF NOT EXISTS %I', schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.contacts (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    code character varying(20),
    name character varying(255) NOT NULL,
    contact_type character varying(20) NOT NULL,
    reg_code character varying(50),
    email character varying(255),
    phone character varying(50),
    address_line1 character varying(255),
    address_line2 character varying(255),
    city character varying(100),
    postal_code character varying(20),
    country_code character(2) DEFAULT 'CA'::bpchar NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    notes text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    tags text[] DEFAULT '{}'::text[] NOT NULL,
    CONSTRAINT contacts_contact_type_check CHECK (((contact_type)::text = ANY ((ARRAY['CUSTOMER'::character varying, 'SUPPLIER'::character varying, 'BOTH'::character varying])::text[]))),
    CONSTRAINT contacts_tags_check CHECK ((cardinality(tags) <= 20))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.documents (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    entity_type character varying(50) NOT NULL,
    entity_id uuid NOT NULL,
    document_type character varying(50) DEFAULT 'supporting_document'::character varying NOT NULL,
    file_name character varying(255) NOT NULL,
    content_type character varying(255) NOT NULL,
    file_size bigint NOT NULL,
    storage_key text NOT NULL,
    review_status character varying(20) DEFAULT 'PENDING'::character varying NOT NULL,
    uploaded_by uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    lifecycle_status character varying(20) DEFAULT 'ACTIVE'::character varying NOT NULL,
    lifecycle_actioned_at timestamp with time zone,
    CONSTRAINT documents_entity_type_check CHECK (((entity_type)::text = ANY ((ARRAY['matter'::character varying, 'task'::character varying])::text[]))),
    CONSTRAINT documents_lifecycle_status_check CHECK (((lifecycle_status)::text = ANY ((ARRAY['ACTIVE'::character varying, 'SUPERSEDED'::character varying, 'ARCHIVED'::character varying, 'DISPOSED'::character varying])::text[]))),
    CONSTRAINT documents_review_status_check CHECK (((review_status)::text = ANY ((ARRAY['PENDING'::character varying, 'REVIEWED'::character varying, 'APPROVED'::character varying, 'REJECTED'::character varying])::text[])))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.email_log (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    email_type character varying(50) NOT NULL,
    recipient_email character varying(255) NOT NULL,
    recipient_name character varying(255),
    subject text NOT NULL,
    status character varying(20) DEFAULT 'PENDING'::character varying,
    sent_at timestamp with time zone,
    error_message text,
    created_at timestamp with time zone DEFAULT now()
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.matter_access (
    tenant_id uuid NOT NULL,
    matter_id uuid NOT NULL,
    user_id uuid NOT NULL
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.matter_access_events (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    matter_id uuid NOT NULL,
    actor_user_id uuid NOT NULL,
    restricted boolean NOT NULL,
    user_ids jsonb NOT NULL,
    occurred_at timestamp with time zone DEFAULT now() NOT NULL
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE SEQUENCE %1$I.matter_reference_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.matter_task_events (
    id bigint NOT NULL,
    tenant_id uuid NOT NULL,
    task_id uuid NOT NULL,
    actor_user_id uuid NOT NULL,
    occurred_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    field text NOT NULL,
    old_value jsonb,
    new_value jsonb,
    CONSTRAINT matter_task_events_field_check CHECK ((field = ANY (ARRAY['creation'::text, 'column'::text, 'assignee'::text, 'due_date'::text, 'whole_matter'::text, 'high_priority'::text, 'handoff'::text])))
)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE %1$I.matter_task_events ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME %1$I.matter_task_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.matter_tasks (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    contact_id uuid NOT NULL,
    matter_id uuid NOT NULL,
    board_id uuid NOT NULL,
    column_id uuid NOT NULL,
    title text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    assignee_user_id uuid,
    due_date date,
    created_by uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    whole_matter boolean DEFAULT false NOT NULL,
    high_priority boolean DEFAULT false NOT NULL,
    CONSTRAINT matter_tasks_title_check CHECK (((length(TRIM(BOTH FROM title)) >= 1) AND (length(TRIM(BOTH FROM title)) <= 255)))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.matters (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    contact_id uuid NOT NULL,
    name text NOT NULL,
    restricted boolean DEFAULT false NOT NULL,
    reference character varying(64) DEFAULT public.next_matter_reference(%1$L::text) NOT NULL,
    responsible_lawyer_id uuid,
    next_key_date date,
    practice_area character varying(2),
    tags text[] DEFAULT '{}'::text[] NOT NULL,
    CONSTRAINT matters_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 255))),
    CONSTRAINT matters_practice_area_check CHECK (((practice_area)::text ~ '^[0-9]{2}$'::text)),
    CONSTRAINT matters_reference_check CHECK ((length(TRIM(BOTH FROM reference)) > 0)),
    CONSTRAINT matters_tags_check CHECK ((cardinality(tags) <= 20))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.task_drafts (
    tenant_id uuid NOT NULL,
    task_id uuid NOT NULL,
    version integer NOT NULL,
    body text NOT NULL,
    source_refs jsonb NOT NULL,
    board_id uuid NOT NULL,
    review_column_id uuid NOT NULL,
    approved_column_id uuid NOT NULL,
    changes_column_id uuid NOT NULL,
    created_by uuid NOT NULL,
    created_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT task_drafts_check CHECK (((review_column_id <> approved_column_id) AND (review_column_id <> changes_column_id) AND (changes_column_id <> approved_column_id))),
    CONSTRAINT task_drafts_source_refs_check CHECK ((jsonb_typeof(source_refs) = 'array'::text)),
    CONSTRAINT task_drafts_version_check CHECK ((version > 0))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.task_review_decisions (
    tenant_id uuid NOT NULL,
    task_id uuid NOT NULL,
    version integer NOT NULL,
    decision text NOT NULL,
    reviewer_id uuid NOT NULL,
    decided_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT task_review_decisions_decision_check CHECK ((decision = ANY (ARRAY['approve'::text, 'request_changes'::text])))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE VIEW %1$I.pending_task_reviews AS
 SELECT t.tenant_id,
    t.matter_id,
    t.id AS task_id
   FROM (%1$I.matter_tasks t
     JOIN LATERAL ( SELECT d.version
           FROM %1$I.task_drafts d
          WHERE ((d.tenant_id = t.tenant_id) AND (d.task_id = t.id))
          ORDER BY d.version DESC
         LIMIT 1) latest ON (true))
  WHERE (NOT (EXISTS ( SELECT
           FROM %1$I.task_review_decisions x
          WHERE ((x.tenant_id = t.tenant_id) AND (x.task_id = t.id) AND (x.version = latest.version)))))$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.task_boards (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    CONSTRAINT task_boards_name_check CHECK (((length(TRIM(BOTH FROM name)) >= 1) AND (length(TRIM(BOTH FROM name)) <= 255)))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.task_column_handoffs (
    tenant_id uuid NOT NULL,
    board_id uuid NOT NULL,
    column_id uuid NOT NULL,
    handler_id uuid NOT NULL,
    instructions text DEFAULT ''::text NOT NULL,
    review_column_id uuid,
    next_column_id uuid,
    back_column_id uuid
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.task_columns (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    board_id uuid NOT NULL,
    name text NOT NULL,
    "position" integer NOT NULL,
    completed boolean DEFAULT false NOT NULL,
    CONSTRAINT task_columns_name_check CHECK (((length(TRIM(BOTH FROM name)) >= 1) AND (length(TRIM(BOTH FROM name)) <= 255)))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.task_pins (
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    task_id uuid NOT NULL
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.task_template_items (
    tenant_id uuid NOT NULL,
    board_id uuid NOT NULL,
    template_id uuid NOT NULL,
    "position" integer NOT NULL,
    column_id uuid NOT NULL,
    title text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    CONSTRAINT task_template_items_title_check CHECK (((length(TRIM(BOTH FROM title)) >= 1) AND (length(TRIM(BOTH FROM title)) <= 255)))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.task_templates (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    board_id uuid NOT NULL,
    name text NOT NULL,
    CONSTRAINT task_templates_name_check CHECK (((length(TRIM(BOTH FROM name)) >= 1) AND (length(TRIM(BOTH FROM name)) <= 255)))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE VIEW %1$I.workspace_file_destinations AS
 SELECT matters.tenant_id,
    'matter'::text AS kind,
    matters.id,
    matters.name,
    matters.id AS matter_id
   FROM %1$I.matters
UNION ALL
 SELECT matter_tasks.tenant_id,
    'task'::text AS kind,
    matter_tasks.id,
    matter_tasks.title AS name,
    matter_tasks.matter_id
   FROM %1$I.matter_tasks$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TABLE %1$I.workspace_file_shares (
    tenant_id uuid NOT NULL,
    document_id uuid NOT NULL,
    scope_type text NOT NULL,
    scope_id uuid NOT NULL,
    shared_by uuid NOT NULL,
    shared_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT workspace_file_shares_scope_type_check CHECK ((scope_type = ANY (ARRAY['matter'::text, 'task'::text])))
)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE VIEW %1$I.workspace_file_placements AS
 SELECT documents.tenant_id,
    documents.id AS document_id,
    documents.entity_type AS scope_type,
    documents.entity_id AS scope_id
   FROM %1$I.documents
UNION ALL
 SELECT workspace_file_shares.tenant_id,
    workspace_file_shares.document_id,
    workspace_file_shares.scope_type,
    workspace_file_shares.scope_id
   FROM %1$I.workspace_file_shares$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.contacts
    ADD CONSTRAINT contacts_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.documents
    ADD CONSTRAINT documents_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.documents
    ADD CONSTRAINT documents_workspace_identity UNIQUE (tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.email_log
    ADD CONSTRAINT email_log_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_access_events
    ADD CONSTRAINT matter_access_events_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_access
    ADD CONSTRAINT matter_access_pkey PRIMARY KEY (tenant_id, matter_id, user_id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_task_events
    ADD CONSTRAINT matter_task_events_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_tasks
    ADD CONSTRAINT matter_tasks_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_tasks
    ADD CONSTRAINT matter_tasks_tenant_id_id_key UNIQUE (tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matters
    ADD CONSTRAINT matters_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matters
    ADD CONSTRAINT matters_tenant_id_contact_id_id_key UNIQUE (tenant_id, contact_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_boards
    ADD CONSTRAINT task_boards_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_boards
    ADD CONSTRAINT task_boards_tenant_id_id_key UNIQUE (tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_column_handoffs
    ADD CONSTRAINT task_column_handoffs_pkey PRIMARY KEY (column_id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_columns
    ADD CONSTRAINT task_columns_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_columns
    ADD CONSTRAINT task_columns_tenant_id_board_id_id_key UNIQUE (tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_drafts
    ADD CONSTRAINT task_drafts_pkey PRIMARY KEY (tenant_id, task_id, version)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_pins
    ADD CONSTRAINT task_pins_pkey PRIMARY KEY (tenant_id, user_id, task_id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_review_decisions
    ADD CONSTRAINT task_review_decisions_pkey PRIMARY KEY (tenant_id, task_id, version)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_template_items
    ADD CONSTRAINT task_template_items_pkey PRIMARY KEY (template_id, "position")$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_templates
    ADD CONSTRAINT task_templates_pkey PRIMARY KEY (id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_templates
    ADD CONSTRAINT task_templates_tenant_id_board_id_id_key UNIQUE (tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.workspace_file_shares
    ADD CONSTRAINT workspace_file_shares_pkey PRIMARY KEY (tenant_id, document_id, scope_type, scope_id)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE UNIQUE INDEX contacts_matter_owner ON %1$I.contacts USING btree (tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX idx_email_log_status ON %1$I.email_log USING btree (status)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX idx_email_log_tenant ON %1$I.email_log USING btree (tenant_id)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX idx_contacts_reg ON %1$I.contacts USING btree (reg_code)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX idx_contacts_tenant ON %1$I.contacts USING btree (tenant_id)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX idx_contacts_type ON %1$I.contacts USING btree (contact_type)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX idx_documents_entity ON %1$I.documents USING btree (tenant_id, entity_type, entity_id, created_at DESC)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX idx_documents_lifecycle_status ON %1$I.documents USING btree (lifecycle_status, lifecycle_actioned_at DESC)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE UNIQUE INDEX idx_documents_storage_key ON %1$I.documents USING btree (storage_key)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX matter_task_events_tenant_id_task_id_id_idx ON %1$I.matter_task_events USING btree (tenant_id, task_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX matter_tasks_tenant_id_assignee_user_id_due_date_id_idx ON %1$I.matter_tasks USING btree (tenant_id, assignee_user_id, due_date, id) WHERE (due_date IS NOT NULL)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX matter_tasks_tenant_id_board_id_column_id_id_idx ON %1$I.matter_tasks USING btree (tenant_id, board_id, column_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX matter_tasks_tenant_id_matter_id_id_idx ON %1$I.matter_tasks USING btree (tenant_id, matter_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE UNIQUE INDEX matter_tasks_whole_matter_unique ON %1$I.matter_tasks USING btree (tenant_id, matter_id, board_id) WHERE whole_matter$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX matters_practice_area ON %1$I.matters USING btree (tenant_id, practice_area) WHERE (practice_area IS NOT NULL)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE UNIQUE INDEX matters_reference_unique ON %1$I.matters USING btree (tenant_id, lower((reference)::text))$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX matters_sample ON %1$I.matters USING btree (tenant_id) WHERE ('sample'::text = ANY (tags))$ddl$, schema_name);
    EXECUTE format($ddl$CREATE UNIQUE INDEX matters_tenant_id_id ON %1$I.matters USING btree (tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE INDEX workspace_file_shares_tenant_id_scope_type_scope_id_idx ON %1$I.workspace_file_shares USING btree (tenant_id, scope_type, scope_id)$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TRIGGER immutable_decisions BEFORE DELETE OR UPDATE OR TRUNCATE ON %1$I.task_review_decisions FOR EACH STATEMENT EXECUTE FUNCTION public.reject_task_history_mutation()$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TRIGGER immutable_drafts BEFORE DELETE OR UPDATE OR TRUNCATE ON %1$I.task_drafts FOR EACH STATEMENT EXECUTE FUNCTION public.reject_task_history_mutation()$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TRIGGER immutable_task_history BEFORE DELETE OR UPDATE OR TRUNCATE ON %1$I.matter_task_events FOR EACH STATEMENT EXECUTE FUNCTION public.reject_task_history_mutation()$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TRIGGER reject_sample_tag_change BEFORE UPDATE OF tags ON %1$I.contacts FOR EACH ROW EXECUTE FUNCTION public.reject_sample_tag_change()$ddl$, schema_name);
    EXECUTE format($ddl$CREATE TRIGGER reject_sample_tag_change BEFORE UPDATE OF tags ON %1$I.matters FOR EACH ROW EXECUTE FUNCTION public.reject_sample_tag_change()$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_access_events
    ADD CONSTRAINT matter_access_events_tenant_id_matter_id_fkey FOREIGN KEY (tenant_id, matter_id) REFERENCES %1$I.matters(tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_access
    ADD CONSTRAINT matter_access_tenant_id_matter_id_fkey FOREIGN KEY (tenant_id, matter_id) REFERENCES %1$I.matters(tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_access
    ADD CONSTRAINT matter_access_tenant_id_user_id_fkey FOREIGN KEY (tenant_id, user_id) REFERENCES public.tenant_users(tenant_id, user_id) ON DELETE CASCADE$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_task_events
    ADD CONSTRAINT matter_task_events_actor_user_id_fkey FOREIGN KEY (actor_user_id) REFERENCES public.users(id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_task_events
    ADD CONSTRAINT matter_task_events_tenant_id_task_id_fkey FOREIGN KEY (tenant_id, task_id) REFERENCES %1$I.matter_tasks(tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_tasks
    ADD CONSTRAINT matter_tasks_assignee_user_id_fkey FOREIGN KEY (assignee_user_id) REFERENCES public.users(id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_tasks
    ADD CONSTRAINT matter_tasks_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_tasks
    ADD CONSTRAINT matter_tasks_tenant_id_board_id_column_id_fkey FOREIGN KEY (tenant_id, board_id, column_id) REFERENCES %1$I.task_columns(tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matter_tasks
    ADD CONSTRAINT matter_tasks_tenant_id_contact_id_matter_id_fkey FOREIGN KEY (tenant_id, contact_id, matter_id) REFERENCES %1$I.matters(tenant_id, contact_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matters
    ADD CONSTRAINT matters_tenant_id_contact_id_fkey FOREIGN KEY (tenant_id, contact_id) REFERENCES %1$I.contacts(tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.matters
    ADD CONSTRAINT matters_tenant_id_responsible_lawyer_id_fkey FOREIGN KEY (tenant_id, responsible_lawyer_id) REFERENCES public.tenant_users(tenant_id, user_id) ON DELETE SET NULL (responsible_lawyer_id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_boards
    ADD CONSTRAINT task_boards_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_column_handoffs
    ADD CONSTRAINT task_column_handoffs_tenant_id_board_id_back_column_id_fkey FOREIGN KEY (tenant_id, board_id, back_column_id) REFERENCES %1$I.task_columns(tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_column_handoffs
    ADD CONSTRAINT task_column_handoffs_tenant_id_board_id_column_id_fkey FOREIGN KEY (tenant_id, board_id, column_id) REFERENCES %1$I.task_columns(tenant_id, board_id, id) ON DELETE CASCADE$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_column_handoffs
    ADD CONSTRAINT task_column_handoffs_tenant_id_board_id_next_column_id_fkey FOREIGN KEY (tenant_id, board_id, next_column_id) REFERENCES %1$I.task_columns(tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_column_handoffs
    ADD CONSTRAINT task_column_handoffs_tenant_id_board_id_review_column_id_fkey FOREIGN KEY (tenant_id, board_id, review_column_id) REFERENCES %1$I.task_columns(tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_column_handoffs
    ADD CONSTRAINT task_column_handoffs_tenant_id_handler_id_fkey FOREIGN KEY (tenant_id, handler_id) REFERENCES public.tenant_users(tenant_id, user_id) ON DELETE CASCADE$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_columns
    ADD CONSTRAINT task_columns_tenant_id_board_id_fkey FOREIGN KEY (tenant_id, board_id) REFERENCES %1$I.task_boards(tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_drafts
    ADD CONSTRAINT task_drafts_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_drafts
    ADD CONSTRAINT task_drafts_tenant_id_board_id_approved_column_id_fkey FOREIGN KEY (tenant_id, board_id, approved_column_id) REFERENCES %1$I.task_columns(tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_drafts
    ADD CONSTRAINT task_drafts_tenant_id_board_id_changes_column_id_fkey FOREIGN KEY (tenant_id, board_id, changes_column_id) REFERENCES %1$I.task_columns(tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_drafts
    ADD CONSTRAINT task_drafts_tenant_id_board_id_review_column_id_fkey FOREIGN KEY (tenant_id, board_id, review_column_id) REFERENCES %1$I.task_columns(tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_drafts
    ADD CONSTRAINT task_drafts_tenant_id_task_id_fkey FOREIGN KEY (tenant_id, task_id) REFERENCES %1$I.matter_tasks(tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_pins
    ADD CONSTRAINT task_pins_tenant_id_task_id_fkey FOREIGN KEY (tenant_id, task_id) REFERENCES %1$I.matter_tasks(tenant_id, id) ON DELETE CASCADE$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_pins
    ADD CONSTRAINT task_pins_tenant_id_user_id_fkey FOREIGN KEY (tenant_id, user_id) REFERENCES public.tenant_users(tenant_id, user_id) ON DELETE CASCADE$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_review_decisions
    ADD CONSTRAINT task_review_decisions_reviewer_id_fkey FOREIGN KEY (reviewer_id) REFERENCES public.users(id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_review_decisions
    ADD CONSTRAINT task_review_decisions_tenant_id_task_id_version_fkey FOREIGN KEY (tenant_id, task_id, version) REFERENCES %1$I.task_drafts(tenant_id, task_id, version)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_template_items
    ADD CONSTRAINT task_template_items_tenant_id_board_id_column_id_fkey FOREIGN KEY (tenant_id, board_id, column_id) REFERENCES %1$I.task_columns(tenant_id, board_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_template_items
    ADD CONSTRAINT task_template_items_tenant_id_board_id_template_id_fkey FOREIGN KEY (tenant_id, board_id, template_id) REFERENCES %1$I.task_templates(tenant_id, board_id, id) ON DELETE CASCADE$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.task_templates
    ADD CONSTRAINT task_templates_tenant_id_board_id_fkey FOREIGN KEY (tenant_id, board_id) REFERENCES %1$I.task_boards(tenant_id, id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.workspace_file_shares
    ADD CONSTRAINT workspace_file_shares_shared_by_fkey FOREIGN KEY (shared_by) REFERENCES public.users(id)$ddl$, schema_name);
    EXECUTE format($ddl$ALTER TABLE ONLY %1$I.workspace_file_shares
    ADD CONSTRAINT workspace_file_shares_tenant_id_document_id_fkey FOREIGN KEY (tenant_id, document_id) REFERENCES %1$I.documents(tenant_id, id) ON DELETE CASCADE$ddl$, schema_name);
END
$function$;

CREATE OR REPLACE FUNCTION public.drop_tenant_schema(schema_name text)
 RETURNS void
 LANGUAGE plpgsql
AS $function$
BEGIN
    EXECUTE format('DROP SCHEMA IF EXISTS %I CASCADE', schema_name);
END;
$function$;
