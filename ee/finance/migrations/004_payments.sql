-- Payments received and made, and their allocations to invoices. Columns match legacy so dumps import as-is.

CREATE TABLE IF NOT EXISTS payments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  payment_number VARCHAR(50) NOT NULL,
  payment_type VARCHAR(20) NOT NULL CHECK (payment_type IN ('RECEIVED', 'MADE')),
  contact_id UUID REFERENCES contacts(id),
  payment_date DATE NOT NULL,
  amount NUMERIC(28,8) NOT NULL CHECK (amount > 0),
  currency CHAR(3) NOT NULL,
  exchange_rate NUMERIC(18,10) NOT NULL DEFAULT 1,
  base_amount NUMERIC(28,8) NOT NULL,
  payment_method VARCHAR(50),
  bank_account VARCHAR(50),
  reference VARCHAR(100),
  notes TEXT,
  journal_entry_id UUID REFERENCES journal_entries(id),
  reversal_of_payment_id UUID REFERENCES payments(id),
  reversed_by_payment_id UUID REFERENCES payments(id),
  reversed_at TIMESTAMPTZ,
  reversed_by UUID,
  reversal_reason TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by UUID NOT NULL,
  UNIQUE (tenant_id, payment_number)
);
CREATE INDEX IF NOT EXISTS idx_payments_tenant ON payments(tenant_id);
CREATE INDEX IF NOT EXISTS idx_payments_contact ON payments(contact_id);
CREATE INDEX IF NOT EXISTS idx_payments_date ON payments(payment_date);
CREATE INDEX IF NOT EXISTS idx_payments_journal_entry ON payments(journal_entry_id);
CREATE INDEX IF NOT EXISTS idx_payments_reversal_of ON payments(reversal_of_payment_id);

CREATE TABLE IF NOT EXISTS payment_allocations (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  payment_id UUID NOT NULL REFERENCES payments(id) ON DELETE CASCADE,
  invoice_id UUID NOT NULL REFERENCES invoices(id),
  amount NUMERIC(28,8) NOT NULL CHECK (amount > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  effective_date DATE -- NULL keeps unknown dates from older imports
);
CREATE INDEX IF NOT EXISTS idx_payment_allocations_payment ON payment_allocations(payment_id);
CREATE INDEX IF NOT EXISTS idx_payment_allocations_invoice ON payment_allocations(invoice_id);

-- Idempotency record for client-retried payment creation.
CREATE TABLE IF NOT EXISTS payment_creation_requests (
  tenant_id UUID NOT NULL,
  request_id UUID NOT NULL,
  fingerprint BYTEA NOT NULL,
  payment_id UUID NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (tenant_id, request_id)
);

-- Default account payments move money through.
INSERT INTO accounts (tenant_id, code, name, account_type, is_system)
SELECT t.id, '1100', 'Cash and Bank', 'ASSET', true
FROM public.tenants t
WHERE t.schema_name = current_schema()
ON CONFLICT (tenant_id, code) DO NOTHING;
