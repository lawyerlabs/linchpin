-- Tax codes, their rate history, finance-owned contact billing terms, and the control accounts
-- that invoice posting uses. Runs with search_path set to the firm schema only.

CREATE TABLE IF NOT EXISTS tax_codes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  code VARCHAR(30) NOT NULL,
  name VARCHAR(100) NOT NULL,
  kind VARCHAR(20) NOT NULL CHECK (kind IN ('TAXABLE', 'ZERO_RATED', 'EXEMPT', 'OUT_OF_SCOPE')),
  rate NUMERIC(5,2) NOT NULL DEFAULT 0 CHECK (rate >= 0 AND rate <= 100),
  applies_to VARCHAR(10) NOT NULL DEFAULT 'BOTH' CHECK (applies_to IN ('SALES', 'PURCHASE', 'BOTH')),
  itc_percent NUMERIC(5,2) NOT NULL DEFAULT 100 CHECK (itc_percent >= 0 AND itc_percent <= 100),
  is_active BOOLEAN NOT NULL DEFAULT true,
  is_system BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (kind = 'TAXABLE' OR rate = 0)
);
-- Codes are unique per firm regardless of case.
CREATE UNIQUE INDEX IF NOT EXISTS idx_tax_codes_tenant_code ON tax_codes(tenant_id, upper(code));

-- Earlier rates of a code. tax_codes.rate is the current rate; each row is one that applied before it.
CREATE TABLE IF NOT EXISTS tax_code_rates (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  tax_code_id UUID NOT NULL REFERENCES tax_codes(id),
  rate NUMERIC(5,2) NOT NULL CHECK (rate >= 0 AND rate <= 100),
  valid_from DATE,
  valid_to DATE NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (valid_from IS NULL OR valid_from <= valid_to),
  UNIQUE (tax_code_id, valid_to)
);

-- NOT VALID: ledger lines written before this migration may carry unchecked IDs; new rows are checked.
ALTER TABLE accounts ADD CONSTRAINT accounts_default_tax_code_fk FOREIGN KEY (default_tax_code_id) REFERENCES tax_codes(id) NOT VALID;
ALTER TABLE journal_entry_lines ADD CONSTRAINT journal_entry_lines_tax_code_fk FOREIGN KEY (tax_code_id) REFERENCES tax_codes(id) NOT VALID;

-- Billing terms for a core contact. Finance owns them so core contacts carry no finance columns.
-- contact_id has no foreign key to the core table; the service checks the contact exists.
CREATE TABLE IF NOT EXISTS finance_contact_terms (
  contact_id UUID PRIMARY KEY,
  tenant_id UUID NOT NULL,
  tax_number VARCHAR(50) NOT NULL DEFAULT '',
  payment_terms_days INTEGER CHECK (payment_terms_days >= 0 AND payment_terms_days <= 365),
  credit_limit NUMERIC(18,2) CHECK (credit_limit >= 0),
  default_account_id UUID REFERENCES accounts(id),
  default_tax_code_id UUID REFERENCES tax_codes(id),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Seed this firm: the four standard codes and the control accounts. The firm row is found by
-- the schema this migration runs in; an existing account with the same code is kept as is.
INSERT INTO tax_codes (tenant_id, code, name, kind, rate, is_system)
SELECT t.id, v.code, v.name, v.kind, v.rate, true
FROM public.tenants t
CROSS JOIN (VALUES
  ('HST13', 'HST 13%', 'TAXABLE', 13),
  ('ZERO', 'Zero-rated', 'ZERO_RATED', 0),
  ('EXEMPT', 'Exempt', 'EXEMPT', 0),
  ('OUT', 'Out of scope', 'OUT_OF_SCOPE', 0)
) AS v(code, name, kind, rate)
WHERE t.schema_name = current_schema()
ON CONFLICT DO NOTHING;

INSERT INTO accounts (tenant_id, code, name, account_type, is_system)
SELECT t.id, v.code, v.name, v.account_type, true
FROM public.tenants t
CROSS JOIN (VALUES
  ('1200', 'Accounts Receivable', 'ASSET'),
  ('2200', 'HST Payable', 'LIABILITY')
) AS v(code, name, account_type)
WHERE t.schema_name = current_schema()
ON CONFLICT (tenant_id, code) DO NOTHING;
