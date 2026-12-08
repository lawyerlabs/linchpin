-- 007_quotes: quotes and quote_lines tables (columns match legacy so legacy dumps import as-is)

CREATE TABLE IF NOT EXISTS quotes (
    id              uuid        DEFAULT public.uuid_generate_v4() PRIMARY KEY,
    tenant_id       uuid        NOT NULL,
    quote_number    varchar(50) NOT NULL,
    contact_id      uuid        NOT NULL REFERENCES contacts(id),
    matter_id       uuid,
    quote_date      date        NOT NULL,
    valid_until     date,
    status          varchar(20) NOT NULL DEFAULT 'DRAFT'
                    CONSTRAINT quotes_status_check CHECK (status IN ('DRAFT','SENT','ACCEPTED','REJECTED','EXPIRED','CONVERTED')),
    currency        char(3)     NOT NULL DEFAULT 'CAD',
    exchange_rate   numeric(18,10) NOT NULL DEFAULT 1,
    subtotal        numeric(28,8)  NOT NULL DEFAULT 0,
    vat_amount      numeric(28,8)  NOT NULL DEFAULT 0,
    total           numeric(28,8)  NOT NULL DEFAULT 0,
    notes           text,
    converted_to_order_id   uuid, -- legacy column, kept so legacy dumps import as-is
    converted_to_invoice_id uuid REFERENCES invoices(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    created_by      uuid        NOT NULL,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, quote_number),
    CONSTRAINT quotes_matter_owner_fk FOREIGN KEY (tenant_id, contact_id, matter_id) REFERENCES matters(tenant_id, contact_id, id)
);

CREATE INDEX IF NOT EXISTS idx_quotes_tenant      ON quotes (tenant_id);
CREATE INDEX IF NOT EXISTS idx_quotes_contact     ON quotes (contact_id);
CREATE INDEX IF NOT EXISTS idx_quotes_matter      ON quotes (matter_id);
CREATE INDEX IF NOT EXISTS idx_quotes_date        ON quotes (quote_date);
CREATE INDEX IF NOT EXISTS idx_quotes_status      ON quotes (status);

CREATE TABLE IF NOT EXISTS quote_lines (
    id               uuid          DEFAULT public.uuid_generate_v4() PRIMARY KEY,
    tenant_id        uuid          NOT NULL,
    quote_id         uuid          NOT NULL REFERENCES quotes(id) ON DELETE CASCADE,
    line_number      integer       NOT NULL,
    description      text          NOT NULL,
    quantity         numeric(18,6) NOT NULL DEFAULT 1,
    unit             varchar(20),
    unit_price       numeric(28,8) NOT NULL,
    discount_percent numeric(5,2)  NOT NULL DEFAULT 0,
    vat_rate         numeric(5,2)  NOT NULL,
    line_subtotal    numeric(28,8) NOT NULL,
    line_vat         numeric(28,8) NOT NULL,
    line_total       numeric(28,8) NOT NULL,
    product_id       uuid, -- legacy column, kept so legacy dumps import as-is
    tax_code_id      uuid REFERENCES tax_codes(id),
    UNIQUE (quote_id, line_number)
);

CREATE INDEX IF NOT EXISTS idx_quote_lines_quote ON quote_lines (quote_id);
