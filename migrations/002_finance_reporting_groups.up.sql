-- Finance reporting groups (ADR-014). The host owns these tables: a group names two or more firms
-- whose books an owner of every firm may report on together. They never hold ledger data.
CREATE TABLE public.finance_reporting_groups (
    id uuid DEFAULT gen_random_uuid() NOT NULL PRIMARY KEY,
    name character varying(255) NOT NULL CHECK (btrim(name) <> ''),
    reporting_currency character(3) NOT NULL CHECK (reporting_currency ~ '^[A-Z]{3}$'),
    created_by uuid REFERENCES public.users(id) ON DELETE SET NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.finance_reporting_group_firms (
    group_id uuid NOT NULL REFERENCES public.finance_reporting_groups(id) ON DELETE CASCADE,
    tenant_id uuid NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
    PRIMARY KEY (group_id, tenant_id)
);

CREATE INDEX idx_finance_reporting_group_firms_tenant ON public.finance_reporting_group_firms USING btree (tenant_id);
