-- Finance ledger tables, owned by the Finance module.
-- Core documents keep their entity_type constraint; evidence links live here.

CREATE TABLE IF NOT EXISTS accounts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  code VARCHAR(20) NOT NULL,
  name VARCHAR(255) NOT NULL,
  account_type VARCHAR(20) NOT NULL CHECK (account_type IN ('ASSET', 'LIABILITY', 'EQUITY', 'REVENUE', 'EXPENSE')),
  parent_id UUID REFERENCES accounts(id),
  is_active BOOLEAN NOT NULL DEFAULT true,
  is_system BOOLEAN NOT NULL DEFAULT false,
  description TEXT,
  default_tax_code_id UUID,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (tenant_id, code)
);
CREATE INDEX IF NOT EXISTS idx_accounts_tenant ON accounts(tenant_id);
CREATE INDEX IF NOT EXISTS idx_accounts_type ON accounts(account_type);
CREATE INDEX IF NOT EXISTS idx_accounts_parent ON accounts(parent_id);

CREATE TABLE IF NOT EXISTS journal_entries (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  entry_number VARCHAR(20) NOT NULL,
  entry_date DATE NOT NULL,
  description TEXT NOT NULL,
  reference VARCHAR(100),
  source_type VARCHAR(50),
  source_id UUID,
  requires_evidence BOOLEAN NOT NULL DEFAULT FALSE,
  status VARCHAR(20) NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'POSTED', 'VOIDED')),
  posted_at TIMESTAMPTZ,
  posted_by UUID,
  post_reason TEXT,
  voided_at TIMESTAMPTZ,
  voided_by UUID,
  void_reason TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by UUID NOT NULL,
  UNIQUE (tenant_id, entry_number)
);
CREATE INDEX IF NOT EXISTS idx_journal_entries_tenant ON journal_entries(tenant_id);
CREATE INDEX IF NOT EXISTS idx_journal_entries_date ON journal_entries(entry_date);
CREATE INDEX IF NOT EXISTS idx_journal_entries_status ON journal_entries(status);
CREATE INDEX IF NOT EXISTS idx_journal_entries_source ON journal_entries(source_type, source_id);
CREATE INDEX IF NOT EXISTS idx_journal_entries_report ON journal_entries(tenant_id, entry_date, id);

CREATE TABLE IF NOT EXISTS journal_entry_lines (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  journal_entry_id UUID NOT NULL REFERENCES journal_entries(id) ON DELETE CASCADE,
  account_id UUID NOT NULL REFERENCES accounts(id),
  description TEXT,
  debit_amount NUMERIC(28,8) NOT NULL DEFAULT 0,
  credit_amount NUMERIC(28,8) NOT NULL DEFAULT 0,
  currency CHAR(3) NOT NULL DEFAULT 'CAD',
  exchange_rate NUMERIC(18,10) NOT NULL DEFAULT 1,
  base_debit NUMERIC(28,8) NOT NULL DEFAULT 0,
  base_credit NUMERIC(28,8) NOT NULL DEFAULT 0,
  tax_rate NUMERIC(5,2) NOT NULL DEFAULT 0,
  is_tax_inclusive BOOLEAN NOT NULL DEFAULT false,
  tax_code_id UUID,
  CHECK (debit_amount >= 0 AND credit_amount >= 0),
  CHECK (NOT (debit_amount > 0 AND credit_amount > 0))
);
CREATE INDEX IF NOT EXISTS idx_journal_entry_lines_entry ON journal_entry_lines(journal_entry_id);
CREATE INDEX IF NOT EXISTS idx_journal_entry_lines_account ON journal_entry_lines(account_id);
CREATE INDEX IF NOT EXISTS idx_journal_entry_lines_report_entry_account ON journal_entry_lines(tenant_id, journal_entry_id, account_id);
CREATE INDEX IF NOT EXISTS idx_journal_entry_lines_report_account_entry ON journal_entry_lines(tenant_id, account_id, journal_entry_id);
CREATE INDEX IF NOT EXISTS idx_journal_entry_lines_tax_code ON journal_entry_lines(tax_code_id) WHERE tax_code_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS journal_entry_templates (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  name VARCHAR(120) NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  reference VARCHAR(100),
  requires_evidence BOOLEAN NOT NULL DEFAULT FALSE,
  is_active BOOLEAN NOT NULL DEFAULT TRUE,
  frequency VARCHAR(20),
  start_date DATE,
  end_date DATE,
  next_generation_date DATE,
  last_generated_at TIMESTAMPTZ,
  generated_count INTEGER NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by UUID NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (tenant_id, name)
);
CREATE INDEX IF NOT EXISTS idx_journal_entry_templates_tenant_active ON journal_entry_templates(tenant_id, is_active);
CREATE INDEX IF NOT EXISTS idx_journal_entry_templates_name ON journal_entry_templates(tenant_id, name);
CREATE INDEX IF NOT EXISTS idx_journal_entry_templates_next_generation ON journal_entry_templates(tenant_id, next_generation_date)
  WHERE is_active = TRUE AND frequency IS NOT NULL;

CREATE TABLE IF NOT EXISTS journal_entry_template_lines (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  template_id UUID NOT NULL REFERENCES journal_entry_templates(id) ON DELETE CASCADE,
  line_number INTEGER NOT NULL,
  account_id UUID NOT NULL REFERENCES accounts(id),
  description TEXT,
  debit_amount NUMERIC(28,8) NOT NULL DEFAULT 0,
  credit_amount NUMERIC(28,8) NOT NULL DEFAULT 0,
  currency CHAR(3) NOT NULL DEFAULT 'CAD',
  exchange_rate NUMERIC(18,10) NOT NULL DEFAULT 1,
  CHECK (debit_amount >= 0 AND credit_amount >= 0),
  CHECK (NOT (debit_amount > 0 AND credit_amount > 0))
);
CREATE INDEX IF NOT EXISTS idx_journal_entry_template_lines_template ON journal_entry_template_lines(template_id, line_number);

-- Evidence links point at core documents without changing core's entity_type constraint.
-- Post validates each linked document (ACTIVE, APPROVED, allowed document_type) in the same transaction.
CREATE TABLE IF NOT EXISTS finance_journal_evidence (
  tenant_id UUID NOT NULL,
  -- Matter the document is bound to. Evidence is only accepted for matter-bound documents.
  matter_id UUID NOT NULL,
  journal_entry_id UUID NOT NULL REFERENCES journal_entries(id) ON DELETE CASCADE,
  document_id UUID NOT NULL,
  linked_by UUID NOT NULL,
  linked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (journal_entry_id, document_id)
);
CREATE INDEX IF NOT EXISTS idx_finance_journal_evidence_document ON finance_journal_evidence(tenant_id, document_id);
CREATE INDEX IF NOT EXISTS idx_finance_journal_evidence_matter ON finance_journal_evidence(tenant_id, matter_id);

-- Finance-owned settings: one row per tenant. Writes take FOR SHARE on this row, and
-- period closes take UPDATE, so a close waits for in-flight writes and the first close
-- still serializes (the row exists even when no period has been closed yet).
CREATE TABLE IF NOT EXISTS finance_settings (
  tenant_id UUID PRIMARY KEY,
  default_currency CHAR(3) NOT NULL DEFAULT 'CAD',
  period_lock_date DATE,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Close and reopen history. The current lock is finance_settings.period_lock_date.
CREATE TABLE IF NOT EXISTS finance_period_closes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL,
  action VARCHAR(10) NOT NULL CHECK (action IN ('CLOSE', 'REOPEN')),
  lock_date_before DATE,
  lock_date_after DATE,
  note TEXT NOT NULL DEFAULT '',
  performed_by UUID NOT NULL,
  performed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_finance_period_closes_tenant ON finance_period_closes(tenant_id, performed_at);
