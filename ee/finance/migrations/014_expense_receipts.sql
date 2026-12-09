-- Receipts link core documents to expenses, as finance_journal_evidence links them to entries.
-- Only matter-bound documents are accepted; matter_id records the matter the document belongs to,
-- so an expense (and its posted entry) follows that matter's visibility.
CREATE TABLE IF NOT EXISTS finance_expense_receipts (
  tenant_id UUID NOT NULL,
  matter_id UUID NOT NULL,
  expense_id UUID NOT NULL REFERENCES expenses(id) ON DELETE CASCADE,
  document_id UUID NOT NULL,
  linked_by UUID NOT NULL,
  linked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (expense_id, document_id)
);
CREATE INDEX IF NOT EXISTS idx_finance_expense_receipts_document ON finance_expense_receipts(tenant_id, document_id);
CREATE INDEX IF NOT EXISTS idx_finance_expense_receipts_matter ON finance_expense_receipts(tenant_id, matter_id);
