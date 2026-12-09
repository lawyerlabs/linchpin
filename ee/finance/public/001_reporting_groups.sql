-- Finance reporting groups (ADR-014): a group names two or more firms whose books an owner of every
-- firm may report on together. They never hold ledger data. Finance owns these tables, so only builds
-- that install Finance create them. Module migrations run on the host pool without a search_path
-- change, so every name is schema-qualified. Forward-only, like all module SQL.
CREATE TABLE IF NOT EXISTS public.finance_reporting_groups (
    id uuid DEFAULT gen_random_uuid() NOT NULL PRIMARY KEY,
    name character varying(255) NOT NULL CHECK (btrim(name) <> ''),
    reporting_currency character(3) NOT NULL CHECK (reporting_currency ~ '^[A-Z]{3}$'),
    created_by uuid REFERENCES public.users(id) ON DELETE SET NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE IF NOT EXISTS public.finance_reporting_group_firms (
    group_id uuid NOT NULL REFERENCES public.finance_reporting_groups(id) ON DELETE CASCADE,
    tenant_id uuid NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
    PRIMARY KEY (group_id, tenant_id)
);

CREATE INDEX IF NOT EXISTS idx_finance_reporting_group_firms_tenant ON public.finance_reporting_group_firms USING btree (tenant_id);
