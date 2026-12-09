-- Finance group consolidation configuration (ADR-014). These tables are group-owned public
-- metadata; they never alter a member firm's ledger. Per-firm account and contact references
-- have no cross-schema foreign keys and are checked by Finance inside WriteGroup.
CREATE TABLE IF NOT EXISTS public.finance_group_consolidation_settings (
    group_id uuid NOT NULL PRIMARY KEY REFERENCES public.finance_reporting_groups(id) ON DELETE CASCADE,
    unsupported_structure boolean NOT NULL DEFAULT false,
    unsupported_structure_reason text NOT NULL DEFAULT '',
    updated_at timestamp with time zone NOT NULL DEFAULT now(),
    CHECK (NOT unsupported_structure OR btrim(unsupported_structure_reason) <> '')
);

CREATE TABLE IF NOT EXISTS public.finance_group_account_maps (
    id uuid NOT NULL PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id uuid NOT NULL REFERENCES public.finance_reporting_groups(id) ON DELETE CASCADE,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    group_code character varying(64) NOT NULL CHECK (btrim(group_code) <> ''),
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    UNIQUE (group_id, tenant_id, account_id)
);

CREATE TABLE IF NOT EXISTS public.finance_group_contact_maps (
    group_id uuid NOT NULL REFERENCES public.finance_reporting_groups(id) ON DELETE CASCADE,
    tenant_id uuid NOT NULL,
    contact_id uuid NOT NULL,
    counterparty_tenant_id uuid NOT NULL,
    PRIMARY KEY (group_id, tenant_id, contact_id),
    CHECK (tenant_id <> counterparty_tenant_id)
);

CREATE TABLE IF NOT EXISTS public.finance_group_intercompany_accounts (
    group_id uuid NOT NULL REFERENCES public.finance_reporting_groups(id) ON DELETE CASCADE,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    kind character varying(24) NOT NULL CHECK (kind IN ('receivable', 'payable', 'revenue', 'expense', 'investment', 'equity')),
    PRIMARY KEY (group_id, tenant_id, account_id),
    UNIQUE (group_id, tenant_id, kind)
);

CREATE TABLE IF NOT EXISTS public.finance_group_translation_rates (
    id uuid NOT NULL PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id uuid NOT NULL REFERENCES public.finance_reporting_groups(id) ON DELETE CASCADE,
    from_currency character(3) NOT NULL CHECK (from_currency ~ '^[A-Z]{3}$'),
    to_currency character(3) NOT NULL CHECK (to_currency ~ '^[A-Z]{3}$'),
    rate_type character varying(16) NOT NULL CHECK (rate_type IN ('closing', 'average', 'historical')),
    rate_date date NOT NULL,
    rate numeric(24, 12) NOT NULL CHECK (rate > 0),
    source text NOT NULL CHECK (btrim(source) <> ''),
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    UNIQUE (group_id, from_currency, to_currency, rate_type, rate_date)
);

CREATE TABLE IF NOT EXISTS public.finance_group_adjustments (
    id uuid NOT NULL PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id uuid NOT NULL REFERENCES public.finance_reporting_groups(id) ON DELETE CASCADE,
    effective_date date NOT NULL,
    reason text NOT NULL CHECK (btrim(reason) <> ''),
    created_by uuid REFERENCES public.users(id) ON DELETE SET NULL,
    created_at timestamp with time zone NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS public.finance_group_adjustment_lines (
    id uuid NOT NULL PRIMARY KEY DEFAULT gen_random_uuid(),
    adjustment_id uuid NOT NULL REFERENCES public.finance_group_adjustments(id) ON DELETE CASCADE,
    account_code character varying(64) NOT NULL CHECK (btrim(account_code) <> ''),
    account_type character varying(32) NOT NULL,
    debit numeric(24, 4) NOT NULL DEFAULT 0 CHECK (debit >= 0),
    credit numeric(24, 4) NOT NULL DEFAULT 0 CHECK (credit >= 0),
    CHECK ((debit = 0) <> (credit = 0))
);

CREATE INDEX IF NOT EXISTS idx_finance_group_rates_lookup ON public.finance_group_translation_rates (group_id, from_currency, to_currency, rate_type, rate_date);
CREATE INDEX IF NOT EXISTS idx_finance_group_adjustments_date ON public.finance_group_adjustments (group_id, effective_date);
