EXISTS (
  WITH visible_matters AS (?),
  sources AS (
    SELECT src FROM jsonb_array_elements(hst_workpapers.snapshot->'sources') src
  ),
  bank_refs AS (
    SELECT src->>'source_id' AS id FROM sources WHERE src->>'source_type' IN ('BANK_TRANSACTION','UNRESOLVED_BANK')
    UNION SELECT src->>'settlement_bank_transaction_id' FROM sources WHERE src->>'settlement_bank_transaction_id' <> ''
  ),
  banks AS (
    SELECT ref.id AS ref_id, b.id, b.journal_entry_id, b.matched_payment_id
    FROM bank_refs ref LEFT JOIN %.bank_transactions b
      ON b.id::text = ref.id AND b.tenant_id = hst_workpapers.tenant_id
  ),
  invoice_refs AS (
    SELECT src->>'source_id' AS id FROM sources WHERE src->>'source_type' = 'INVOICE'
    UNION SELECT jsonb_array_elements_text(hst_workpapers.snapshot->'flagged_invoice_ids')
    UNION SELECT substring(flag FROM '\(([0-9a-f-]{36})\)$')
      FROM jsonb_array_elements_text(hst_workpapers.snapshot->'flags') flag
      WHERE flag LIKE 'Unposted invoice %' AND hst_workpapers.snapshot->'flagged_invoice_ids' IS NULL
  ),
  payment_refs AS (
    SELECT src->>'source_id' AS id FROM sources WHERE src->>'source_type' = 'PAYMENT'
    UNION SELECT matched_payment_id::text FROM banks WHERE matched_payment_id IS NOT NULL
  ),
  journal_refs AS (
    SELECT src->>'journal_entry_id' AS id FROM sources WHERE src->>'journal_entry_id' <> ''
    UNION SELECT src->>'source_id' FROM sources WHERE src->>'source_type' = 'VOID'
    UNION SELECT journal_entry_id::text FROM banks WHERE journal_entry_id IS NOT NULL
    UNION SELECT rev->>'journal_entry_id' FROM jsonb_array_elements(hst_workpapers.snapshot->'non_tax_reviews') rev
    UNION SELECT rev->>'journal_entry_id' FROM jsonb_array_elements(hst_workpapers.snapshot->'settlement_reviews') rev
  )
  SELECT 1 FROM banks WHERE id IS NULL
  UNION ALL
  SELECT 1 FROM invoice_refs ref LEFT JOIN %.invoices i
    ON i.id::text = ref.id AND i.tenant_id = hst_workpapers.tenant_id
    WHERE i.id IS NULL OR (i.matter_id IS NOT NULL AND i.matter_id NOT IN (SELECT id FROM visible_matters))
  UNION ALL
  SELECT 1 FROM payment_refs ref LEFT JOIN %.payments p
    ON p.id::text = ref.id AND p.tenant_id = hst_workpapers.tenant_id
    WHERE p.id IS NULL OR EXISTS (
      SELECT 1 FROM %.payment_allocations a JOIN %.invoices i
        ON i.id = a.invoice_id AND i.tenant_id = a.tenant_id
      WHERE a.payment_id = p.id AND a.tenant_id = p.tenant_id
        AND i.matter_id IS NOT NULL AND i.matter_id NOT IN (SELECT id FROM visible_matters)
    )
  UNION ALL
  SELECT 1 FROM journal_refs ref LEFT JOIN %.journal_entries entry
    ON entry.id::text = ref.id AND entry.tenant_id = hst_workpapers.tenant_id
    WHERE entry.id IS NULL OR EXISTS (
      SELECT 1 FROM (%entry_matters%) m WHERE m.matter_id NOT IN (SELECT id FROM visible_matters)
    )
)

