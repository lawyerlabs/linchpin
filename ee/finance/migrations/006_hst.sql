-- Canadian HST workpapers: immutable versioned snapshots of GST/HST source data.
-- Columns match legacy public.hst_workpapers so dumps import as-is.
-- No FK to public.tenants or public.users; tenant schema search_path is set.

ALTER TABLE invoice_lines ADD COLUMN IF NOT EXISTS itc_percent NUMERIC(5,2) CHECK (itc_percent BETWEEN 0 AND 100);

UPDATE invoice_lines l
SET itc_percent = c.itc_percent
FROM invoices i, tax_codes c
WHERE l.invoice_id = i.id
  AND l.tenant_id = i.tenant_id
  AND c.id = l.tax_code_id
  AND c.tenant_id = l.tenant_id
  AND i.status = 'DRAFT'
  AND i.invoice_type IN ('PURCHASE', 'PURCHASE_CREDIT_NOTE')
  AND l.itc_percent IS NULL;

CREATE TABLE IF NOT EXISTS hst_workpapers (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID        NOT NULL,
    period_start DATE       NOT NULL,
    period_end   DATE       NOT NULL CHECK (period_end >= period_start),
    version      INTEGER    NOT NULL CHECK (version > 0),
    method       TEXT       NOT NULL,
    prepared_by  UUID       NOT NULL,
    prepared_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    snapshot     JSONB      NOT NULL,
    reviewed_by  UUID,
    reviewed_at  TIMESTAMPTZ,
    review_note  TEXT,
    CHECK (
        (reviewed_by IS NULL AND reviewed_at IS NULL AND review_note IS NULL)
        OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL AND length(trim(review_note)) > 0)
    ),
    UNIQUE (tenant_id, period_start, period_end, version)
);

CREATE INDEX IF NOT EXISTS idx_hst_workpapers_tenant ON hst_workpapers (tenant_id);
CREATE INDEX IF NOT EXISTS idx_hst_workpapers_period ON hst_workpapers (tenant_id, period_start, period_end);
