-- Fixed assets: categories, assets, depreciation entries.
-- Columns match legacy schema so legacy dumps import as-is.

CREATE TABLE IF NOT EXISTS asset_categories (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL PRIMARY KEY,
    tenant_id uuid NOT NULL,
    name character varying(100) NOT NULL,
    description text,
    depreciation_method character varying(20) DEFAULT 'STRAIGHT_LINE' NOT NULL,
    default_useful_life_months integer DEFAULT 60 NOT NULL,
    default_residual_value_percent numeric(5,2) DEFAULT 0 NOT NULL,
    asset_account_id uuid,
    depreciation_expense_account_id uuid,
    accumulated_depreciation_account_id uuid,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT asset_categories_depreciation_method_check
        CHECK (depreciation_method IN ('STRAIGHT_LINE','DECLINING_BALANCE','UNITS_OF_PRODUCTION')),
    UNIQUE (tenant_id, name)
);

CREATE INDEX IF NOT EXISTS idx_asset_categories_tenant ON asset_categories (tenant_id);

CREATE TABLE IF NOT EXISTS fixed_assets (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL PRIMARY KEY,
    tenant_id uuid NOT NULL,
    asset_number character varying(50) NOT NULL,
    name character varying(200) NOT NULL,
    description text,
    category_id uuid REFERENCES asset_categories(id),
    status character varying(20) DEFAULT 'DRAFT' NOT NULL,
    purchase_date date NOT NULL,
    purchase_cost numeric(28,8) NOT NULL,
    supplier_id uuid,
    invoice_id uuid,
    serial_number character varying(100),
    location character varying(200),
    depreciation_method character varying(20) DEFAULT 'STRAIGHT_LINE' NOT NULL,
    useful_life_months integer DEFAULT 60 NOT NULL,
    residual_value numeric(28,8) DEFAULT 0 NOT NULL,
    depreciation_start_date date,
    accumulated_depreciation numeric(28,8) DEFAULT 0 NOT NULL,
    book_value numeric(28,8) NOT NULL,
    last_depreciation_date date,
    disposal_date date,
    disposal_method character varying(20),
    disposal_proceeds numeric(28,8) DEFAULT 0,
    disposal_notes text,
    asset_account_id uuid,
    depreciation_expense_account_id uuid,
    accumulated_depreciation_account_id uuid,
    disposal_journal_entry_id uuid,
    created_at timestamptz DEFAULT now() NOT NULL,
    created_by uuid NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT fixed_assets_depreciation_method_check
        CHECK (depreciation_method IN ('STRAIGHT_LINE','DECLINING_BALANCE','UNITS_OF_PRODUCTION')),
    CONSTRAINT fixed_assets_disposal_method_check
        CHECK (disposal_method IS NULL OR disposal_method IN ('SOLD','SCRAPPED','DONATED','LOST')),
    CONSTRAINT fixed_assets_status_check
        CHECK (status IN ('DRAFT','ACTIVE','DISPOSED','SOLD')),
    UNIQUE (tenant_id, asset_number)
);

CREATE INDEX IF NOT EXISTS idx_fixed_assets_tenant ON fixed_assets (tenant_id);
CREATE INDEX IF NOT EXISTS idx_fixed_assets_category ON fixed_assets (category_id);
CREATE INDEX IF NOT EXISTS idx_fixed_assets_status ON fixed_assets (status);
CREATE INDEX IF NOT EXISTS idx_fixed_assets_purchase_date ON fixed_assets (purchase_date);

CREATE TABLE IF NOT EXISTS depreciation_entries (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL PRIMARY KEY,
    tenant_id uuid NOT NULL,
    asset_id uuid NOT NULL REFERENCES fixed_assets(id) ON DELETE CASCADE,
    depreciation_date date NOT NULL,
    period_start date NOT NULL,
    period_end date NOT NULL,
    depreciation_amount numeric(28,8) NOT NULL,
    accumulated_total numeric(28,8) NOT NULL,
    book_value_after numeric(28,8) NOT NULL,
    journal_entry_id uuid,
    notes text,
    created_at timestamptz DEFAULT now() NOT NULL,
    created_by uuid NOT NULL,
    UNIQUE (asset_id, period_start, period_end)
);

CREATE INDEX IF NOT EXISTS idx_depreciation_entries_asset ON depreciation_entries (asset_id);
