-- Migration 005: banking tables
-- Currency DEFAULT removed per brief (service sets it from finance settings or caller-supplied value).

CREATE TABLE bank_accounts (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    name character varying(100) NOT NULL,
    account_number character varying(50) NOT NULL,
    bank_name character varying(100),
    swift_code character varying(11),
    currency character(3) NOT NULL,
    gl_account_id uuid,
    is_default boolean DEFAULT false NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT bank_accounts_pkey PRIMARY KEY (id),
    CONSTRAINT bank_accounts_gl_account_id_fkey FOREIGN KEY (gl_account_id) REFERENCES accounts(id)
);

CREATE INDEX idx_tenant_bank_accounts ON bank_accounts USING btree (tenant_id);

CREATE TABLE bank_statement_imports (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    bank_account_id uuid NOT NULL,
    file_name character varying(255) NOT NULL,
    file_format character varying(50) DEFAULT 'CSV',
    transactions_imported integer DEFAULT 0,
    transactions_matched integer DEFAULT 0,
    duplicates_skipped integer DEFAULT 0,
    import_errors text,
    status character varying(20) DEFAULT 'COMPLETED',
    created_by uuid,
    created_at timestamp with time zone DEFAULT now(),
    CONSTRAINT bank_statement_imports_pkey PRIMARY KEY (id),
    CONSTRAINT bank_statement_imports_status_check CHECK (((status)::text = ANY ((ARRAY['PROCESSING'::character varying, 'COMPLETED'::character varying, 'FAILED'::character varying])::text[]))),
    CONSTRAINT bank_statement_imports_bank_account_id_fkey FOREIGN KEY (bank_account_id) REFERENCES bank_accounts(id)
);

CREATE INDEX idx_bank_import_bank ON bank_statement_imports USING btree (bank_account_id);

CREATE TABLE bank_reconciliations (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    bank_account_id uuid NOT NULL,
    statement_date date NOT NULL,
    opening_balance numeric(28,8) NOT NULL,
    closing_balance numeric(28,8) NOT NULL,
    reconciled_balance numeric(28,8),
    status character varying(20) DEFAULT 'IN_PROGRESS',
    notes text,
    completed_at timestamp with time zone,
    completed_by uuid,
    created_by uuid,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now(),
    statement_proof jsonb,
    CONSTRAINT bank_reconciliations_pkey PRIMARY KEY (id),
    CONSTRAINT bank_reconciliations_status_check CHECK (((status)::text = ANY ((ARRAY['IN_PROGRESS'::character varying, 'COMPLETED'::character varying, 'CANCELLED'::character varying])::text[]))),
    CONSTRAINT bank_reconciliations_bank_account_id_fkey FOREIGN KEY (bank_account_id) REFERENCES bank_accounts(id)
);

CREATE INDEX idx_bank_recon_bank ON bank_reconciliations USING btree (bank_account_id);
CREATE INDEX idx_bank_recon_status ON bank_reconciliations USING btree (status) WHERE ((status)::text = 'IN_PROGRESS'::text);

CREATE TABLE bank_transactions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    bank_account_id uuid NOT NULL,
    transaction_date date NOT NULL,
    value_date date,
    amount numeric(28,8) NOT NULL,
    currency character(3) NOT NULL,
    description text,
    reference character varying(100),
    counterparty_name character varying(255),
    counterparty_account character varying(50),
    status character varying(20) DEFAULT 'UNMATCHED' NOT NULL,
    matched_payment_id uuid,
    journal_entry_id uuid,
    imported_at timestamp with time zone DEFAULT now() NOT NULL,
    external_id character varying(100),
    reconciliation_id uuid,
    match_status character varying(20) DEFAULT 'UNMATCHED',
    matched_at timestamp with time zone,
    import_id uuid,
    follow_up_status character varying(30) DEFAULT 'NONE' NOT NULL,
    review_note text,
    reviewed_by uuid,
    reviewed_at timestamp with time zone,
    CONSTRAINT bank_transactions_pkey PRIMARY KEY (id),
    CONSTRAINT bank_transactions_follow_up_status_check CHECK (((follow_up_status)::text = ANY ((ARRAY['NONE'::character varying, 'EVIDENCE_REQUIRED'::character varying, 'READY_TO_MATCH'::character varying])::text[]))),
    CONSTRAINT bank_transactions_match_status_check CHECK (((match_status)::text = ANY ((ARRAY['UNMATCHED'::character varying, 'MATCHED'::character varying, 'EXCLUDED'::character varying, 'MANUAL'::character varying])::text[]))),
    CONSTRAINT bank_transactions_status_check CHECK (((status)::text = ANY ((ARRAY['UNMATCHED'::character varying, 'MATCHED'::character varying, 'RECONCILED'::character varying])::text[]))),
    CONSTRAINT bank_transactions_bank_account_id_fkey FOREIGN KEY (bank_account_id) REFERENCES bank_accounts(id),
    CONSTRAINT bank_transactions_import_id_fkey FOREIGN KEY (import_id) REFERENCES bank_statement_imports(id),
    CONSTRAINT bank_transactions_journal_entry_id_fkey FOREIGN KEY (journal_entry_id) REFERENCES journal_entries(id),
    CONSTRAINT bank_transactions_matched_payment_id_fkey FOREIGN KEY (matched_payment_id) REFERENCES payments(id),
    CONSTRAINT bank_transactions_reconciliation_id_fkey FOREIGN KEY (reconciliation_id) REFERENCES bank_reconciliations(id)
);

CREATE INDEX idx_bank_transactions_bank ON bank_transactions USING btree (bank_account_id);
CREATE INDEX idx_bank_transactions_external_id ON bank_transactions USING btree (bank_account_id, external_id) WHERE (external_id IS NOT NULL);
CREATE INDEX idx_bank_transactions_date ON bank_transactions USING btree (transaction_date);
CREATE INDEX idx_bank_transactions_follow_up_status ON bank_transactions USING btree (follow_up_status);
CREATE INDEX idx_bank_transactions_status ON bank_transactions USING btree (status);
CREATE INDEX idx_bank_transactions_match_status ON bank_transactions USING btree (match_status) WHERE ((match_status)::text = 'UNMATCHED'::text);
CREATE INDEX idx_bank_transactions_recon ON bank_transactions USING btree (reconciliation_id);

CREATE TABLE bank_match_rules (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    bank_account_id uuid,
    name character varying(120) NOT NULL,
    priority integer DEFAULT 100 NOT NULL,
    match_field character varying(30) NOT NULL,
    pattern text NOT NULL,
    min_confidence double precision DEFAULT 0.7 NOT NULL,
    max_date_diff_days integer DEFAULT 7 NOT NULL,
    require_exact_amount boolean DEFAULT false NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT bank_match_rules_pkey PRIMARY KEY (id),
    CONSTRAINT bank_match_rules_confidence_check CHECK (((min_confidence >= (0)::double precision) AND (min_confidence <= (1)::double precision))),
    CONSTRAINT bank_match_rules_date_diff_check CHECK (((max_date_diff_days >= 0) AND (max_date_diff_days <= 90))),
    CONSTRAINT bank_match_rules_field_check CHECK (((match_field)::text = ANY ((ARRAY['DESCRIPTION'::character varying, 'REFERENCE'::character varying, 'COUNTERPARTY_NAME'::character varying, 'COUNTERPARTY_ACCOUNT'::character varying])::text[]))),
    CONSTRAINT bank_match_rules_bank_account_id_fkey FOREIGN KEY (bank_account_id) REFERENCES bank_accounts(id) ON DELETE CASCADE
);

CREATE INDEX idx_bank_match_rules_account ON bank_match_rules USING btree (bank_account_id);
CREATE INDEX idx_bank_match_rules_tenant ON bank_match_rules USING btree (tenant_id, is_active, priority);

CREATE TABLE bank_transfer_matches (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    transaction_id uuid NOT NULL,
    counterparty_transaction_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT bank_transfer_matches_pkey PRIMARY KEY (id),
    CONSTRAINT bank_transfer_matches_distinct CHECK ((transaction_id <> counterparty_transaction_id)),
    CONSTRAINT bank_transfer_matches_transaction_id_fkey FOREIGN KEY (transaction_id) REFERENCES bank_transactions(id) ON DELETE CASCADE,
    CONSTRAINT bank_transfer_matches_counterparty_transaction_id_fkey FOREIGN KEY (counterparty_transaction_id) REFERENCES bank_transactions(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_bank_transfer_matches_tx ON bank_transfer_matches USING btree (transaction_id);
CREATE UNIQUE INDEX idx_bank_transfer_matches_cp ON bank_transfer_matches USING btree (counterparty_transaction_id);
CREATE INDEX idx_bank_transfer_matches_tenant ON bank_transfer_matches USING btree (tenant_id);

CREATE TABLE bank_journal_matches (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    transaction_id uuid NOT NULL,
    journal_line_id uuid NOT NULL,
    matched_by uuid NOT NULL,
    matched_at timestamp with time zone DEFAULT now() NOT NULL,
    removed_by uuid,
    removed_at timestamp with time zone,
    removal_reason text,
    CONSTRAINT bank_journal_matches_pkey PRIMARY KEY (id),
    CONSTRAINT bank_journal_matches_check CHECK ((((removed_at IS NULL) AND (removed_by IS NULL) AND (removal_reason IS NULL)) OR ((removed_at IS NOT NULL) AND (removed_by IS NOT NULL) AND (removal_reason IS NOT NULL) AND (btrim(removal_reason) <> ''::text)))),
    CONSTRAINT bank_journal_matches_journal_line_id_fkey FOREIGN KEY (journal_line_id) REFERENCES journal_entry_lines(id),
    CONSTRAINT bank_journal_matches_transaction_id_fkey FOREIGN KEY (transaction_id) REFERENCES bank_transactions(id)
);

CREATE UNIQUE INDEX bank_journal_match_active_line ON bank_journal_matches USING btree (journal_line_id) WHERE (removed_at IS NULL);
CREATE UNIQUE INDEX bank_journal_match_active_row ON bank_journal_matches USING btree (transaction_id) WHERE (removed_at IS NULL);
CREATE INDEX bank_journal_match_history ON bank_journal_matches USING btree (transaction_id, matched_at DESC);

CREATE TABLE bank_categorization_idempotency (
    tenant_id uuid NOT NULL,
    operation character varying(32) NOT NULL,
    idempotency_key character varying(128) NOT NULL,
    request_fingerprint character varying(64) NOT NULL,
    response_status integer NOT NULL,
    response_body jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT bank_categorization_idempotency_pkey PRIMARY KEY (tenant_id, operation, idempotency_key),
    CONSTRAINT bank_categorization_idempotency_operation_check CHECK (((operation)::text = ANY ((ARRAY['categorize'::character varying, 'uncategorize'::character varying])::text[])))
);

CREATE INDEX idx_bank_categorization_idempotency_expires_at ON bank_categorization_idempotency USING btree (expires_at);
