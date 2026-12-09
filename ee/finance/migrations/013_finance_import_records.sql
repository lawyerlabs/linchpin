-- 013_finance_import_records.sql: idempotency ledger for finance CSV imports.
-- A replay with the same import_key and content_hash returns the original record;
-- the same key with different content is a conflict.

CREATE TABLE IF NOT EXISTS finance_import_records (
    id           uuid DEFAULT gen_random_uuid() NOT NULL PRIMARY KEY,
    tenant_id    uuid NOT NULL,
    entity_type  varchar(30) NOT NULL,
    import_key   varchar(200) NOT NULL,
    content_hash char(64) NOT NULL,
    entity_id    uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT finance_import_records_entity_type_check
        CHECK (entity_type IN ('asset','expense','recurring_invoice')),
    UNIQUE (tenant_id, entity_type, import_key)
);
