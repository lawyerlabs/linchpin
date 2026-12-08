-- Recurring invoice templates and their line items.
-- Column names match legacy so legacy dumps import as-is.

CREATE TABLE IF NOT EXISTS recurring_invoices (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  name VARCHAR(100) NOT NULL,
  contact_id UUID NOT NULL REFERENCES contacts(id),
  matter_id UUID,
  source_invoice_id UUID,
  source_state VARCHAR(20) NOT NULL DEFAULT 'independent' CHECK (source_state IN ('independent', 'held', 'invoice')),
  source_verified_by UUID,
  source_verified_at TIMESTAMPTZ,
  invoice_type VARCHAR(20) NOT NULL DEFAULT 'SALES' CHECK (invoice_type IN ('SALES', 'PURCHASE', 'CREDIT_NOTE', 'PURCHASE_CREDIT_NOTE')),
  currency CHAR(3) NOT NULL DEFAULT 'CAD',
  frequency VARCHAR(20) NOT NULL
    CHECK (frequency IN ('WEEKLY','BIWEEKLY','MONTHLY','QUARTERLY','YEARLY')),
  start_date DATE NOT NULL,
  end_date DATE,
  next_generation_date DATE NOT NULL,
  payment_terms_days INTEGER NOT NULL DEFAULT 14,
  reference TEXT,
  notes TEXT,
  is_active BOOLEAN NOT NULL DEFAULT TRUE,
  last_generated_at TIMESTAMPTZ,
  generated_count INTEGER NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by UUID NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  -- Email fields stored for future use; not sent in this release.
  send_email_on_generation BOOLEAN DEFAULT FALSE,
  email_template_type VARCHAR(50) DEFAULT 'INVOICE_SEND',
  recipient_email_override TEXT,
  attach_pdf_to_email BOOLEAN DEFAULT TRUE,
  email_subject_override TEXT,
  email_message TEXT,
  CONSTRAINT recurring_invoices_matter_owner_fk FOREIGN KEY (tenant_id, contact_id, matter_id) REFERENCES matters(tenant_id, contact_id, id)
);

CREATE INDEX IF NOT EXISTS idx_recurring_tenant ON recurring_invoices(tenant_id);
CREATE INDEX IF NOT EXISTS idx_recurring_matter ON recurring_invoices(tenant_id, matter_id) WHERE matter_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_recurring_next_date ON recurring_invoices(next_generation_date)
  WHERE is_active = TRUE;

CREATE TABLE IF NOT EXISTS recurring_invoice_lines (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  recurring_invoice_id UUID NOT NULL REFERENCES recurring_invoices(id) ON DELETE CASCADE,
  line_number INTEGER NOT NULL,
  description TEXT NOT NULL,
  quantity NUMERIC(18,6) NOT NULL DEFAULT 1,
  unit VARCHAR(20),
  unit_price NUMERIC(28,8) NOT NULL,
  discount_percent NUMERIC(5,2) NOT NULL DEFAULT 0,
  tax_rate NUMERIC(5,2) NOT NULL DEFAULT 0,
  account_id UUID,
  tax_code_id UUID
);

CREATE INDEX IF NOT EXISTS idx_recurring_lines ON recurring_invoice_lines(recurring_invoice_id);

-- Link generated invoices back to their template.
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS recurring_invoice_id UUID REFERENCES recurring_invoices(id);
