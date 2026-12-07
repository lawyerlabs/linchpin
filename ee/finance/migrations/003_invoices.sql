-- Invoices, bills and credit notes. Column names use tax_* (legacy dumps say vat_*; the import maps them).
-- Out of scope here (added by later migrations if needed): recurring, e-invoice and email-tracking columns.

CREATE TABLE IF NOT EXISTS invoices (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  invoice_number VARCHAR(50) NOT NULL,
  invoice_type VARCHAR(20) NOT NULL CHECK (invoice_type IN ('SALES', 'PURCHASE', 'CREDIT_NOTE', 'PURCHASE_CREDIT_NOTE')),
  contact_id UUID NOT NULL REFERENCES contacts(id),
  matter_id UUID,
  issue_date DATE NOT NULL,
  due_date DATE NOT NULL,
  currency CHAR(3) NOT NULL,
  exchange_rate NUMERIC(18,10) NOT NULL DEFAULT 1,
  subtotal NUMERIC(28,8) NOT NULL DEFAULT 0,
  tax_amount NUMERIC(28,8) NOT NULL DEFAULT 0,
  total NUMERIC(28,8) NOT NULL DEFAULT 0,
  base_subtotal NUMERIC(28,8) NOT NULL DEFAULT 0,
  base_tax_amount NUMERIC(28,8) NOT NULL DEFAULT 0,
  base_total NUMERIC(28,8) NOT NULL DEFAULT 0,
  amount_paid NUMERIC(28,8) NOT NULL DEFAULT 0,
  status VARCHAR(20) NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'SENT', 'PARTIALLY_PAID', 'PAID', 'OVERDUE', 'VOIDED')),
  reference VARCHAR(100),
  notes TEXT,
  journal_entry_id UUID REFERENCES journal_entries(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by UUID NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (tenant_id, invoice_number, invoice_type),
  -- A matter must belong to the invoice's contact.
  CONSTRAINT invoices_matter_owner_fk FOREIGN KEY (tenant_id, contact_id, matter_id) REFERENCES matters(tenant_id, contact_id, id)
);
CREATE INDEX IF NOT EXISTS idx_invoices_tenant ON invoices(tenant_id);
CREATE INDEX IF NOT EXISTS idx_invoices_contact ON invoices(contact_id);
CREATE INDEX IF NOT EXISTS idx_invoices_issue_date ON invoices(issue_date);
CREATE INDEX IF NOT EXISTS idx_invoices_due_date ON invoices(due_date);
CREATE INDEX IF NOT EXISTS idx_invoices_status ON invoices(status);
CREATE INDEX IF NOT EXISTS idx_invoices_matter ON invoices(tenant_id, matter_id) WHERE matter_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS invoice_lines (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  invoice_id UUID NOT NULL REFERENCES invoices(id) ON DELETE CASCADE,
  line_number INTEGER NOT NULL,
  description TEXT NOT NULL,
  quantity NUMERIC(18,6) NOT NULL DEFAULT 1,
  unit VARCHAR(20),
  unit_price NUMERIC(28,8) NOT NULL,
  discount_percent NUMERIC(5,2) NOT NULL DEFAULT 0,
  tax_rate NUMERIC(5,2) NOT NULL,
  line_subtotal NUMERIC(28,8) NOT NULL,
  line_tax NUMERIC(28,8) NOT NULL,
  line_total NUMERIC(28,8) NOT NULL,
  account_id UUID REFERENCES accounts(id),
  tax_treatment VARCHAR(30) NOT NULL DEFAULT 'STANDARD' CHECK (tax_treatment IN ('STANDARD', 'REVERSE_CHARGE')),
  tax_code_id UUID REFERENCES tax_codes(id),
  itc_percent NUMERIC(5,2) CHECK (itc_percent >= 0 AND itc_percent <= 100),
  UNIQUE (invoice_id, line_number)
);
CREATE INDEX IF NOT EXISTS idx_invoice_lines_invoice ON invoice_lines(invoice_id);

-- Credit applications move no money in the ledger; they only settle balances between documents.
CREATE TABLE IF NOT EXISTS credit_note_applications (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  credit_note_id UUID NOT NULL REFERENCES invoices(id),
  invoice_id UUID NOT NULL REFERENCES invoices(id),
  amount NUMERIC(28,8) NOT NULL CHECK (amount > 0),
  applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  applied_by UUID,
  reversed_at TIMESTAMPTZ,
  reversed_by UUID
);
CREATE INDEX IF NOT EXISTS idx_credit_applications_credit_note ON credit_note_applications(credit_note_id);
CREATE INDEX IF NOT EXISTS idx_credit_applications_invoice ON credit_note_applications(invoice_id);

-- Idempotency record for client-retried credit applications.
CREATE TABLE IF NOT EXISTS credit_application_requests (
  tenant_id UUID NOT NULL,
  request_id UUID NOT NULL,
  payload JSONB NOT NULL,
  applications JSONB,
  PRIMARY KEY (tenant_id, request_id)
);

-- Control accounts invoice posting resolves by code.
INSERT INTO accounts (tenant_id, code, name, account_type, is_system)
SELECT t.id, v.code, v.name, v.account_type, true
FROM public.tenants t
CROSS JOIN (VALUES
  ('1210', 'HST Receivable (ITC)', 'ASSET'),
  ('2100', 'Accounts Payable', 'LIABILITY'),
  ('4100', 'Sales Revenue', 'REVENUE'),
  ('5900', 'Other Expenses', 'EXPENSE')
) AS v(code, name, account_type)
WHERE t.schema_name = current_schema()
ON CONFLICT (tenant_id, code) DO NOTHING;
