-- Snapshot the pricing terms that the invoice generator needs.
ALTER TABLE recurring_invoices
  ADD COLUMN exchange_rate NUMERIC(18,10) NOT NULL DEFAULT 1 CHECK (exchange_rate > 0);
ALTER TABLE recurring_invoice_lines
  ADD COLUMN tax_treatment VARCHAR(30) NOT NULL DEFAULT 'STANDARD'
    CHECK (tax_treatment IN ('STANDARD', 'REVERSE_CHARGE'));

UPDATE recurring_invoices r SET exchange_rate = i.exchange_rate
FROM invoices i WHERE r.source_invoice_id = i.id AND r.tenant_id = i.tenant_id AND r.currency = i.currency;

-- Templates can be edited after copying. Only match a legacy line when its terms still agree.
UPDATE recurring_invoice_lines l SET tax_treatment = 'REVERSE_CHARGE'
FROM recurring_invoices r JOIN invoices i ON i.id = r.source_invoice_id AND i.tenant_id = r.tenant_id
JOIN invoice_lines il ON il.invoice_id = i.id AND il.tenant_id = i.tenant_id
WHERE l.recurring_invoice_id = r.id AND il.tax_treatment = 'REVERSE_CHARGE'
  AND (l.line_number, l.description, l.quantity, l.unit_price, l.discount_percent, l.tax_code_id)
      IS NOT DISTINCT FROM (il.line_number, il.description, il.quantity, il.unit_price, il.discount_percent, il.tax_code_id);

-- An ambiguous edited reverse-charge line needs review before automated generation.
UPDATE recurring_invoices r SET source_state = 'held', matter_schedule_approved_by = NULL
WHERE EXISTS (
  SELECT FROM invoices i JOIN invoice_lines il ON il.invoice_id = i.id AND il.tenant_id = i.tenant_id
  WHERE i.id = r.source_invoice_id AND i.tenant_id = r.tenant_id AND il.tax_treatment = 'REVERSE_CHARGE'
    AND NOT EXISTS (SELECT FROM recurring_invoice_lines l WHERE l.recurring_invoice_id = r.id
      AND l.line_number = il.line_number AND l.tax_treatment = 'REVERSE_CHARGE')
);
