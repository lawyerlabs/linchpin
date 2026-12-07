-- One row per approved Product Feedback send, so a retried request cannot email twice.
-- Definition moved from core 001_core (ADR-012).
CREATE TABLE IF NOT EXISTS public.product_feedback_receipts (
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    request_id uuid NOT NULL,
    fingerprint bytea NOT NULL,
    sent boolean DEFAULT false NOT NULL,
    CONSTRAINT product_feedback_receipts_pkey PRIMARY KEY (tenant_id, user_id, request_id),
    CONSTRAINT product_feedback_receipts_fingerprint_check CHECK ((octet_length(fingerprint) = 32)),
    CONSTRAINT product_feedback_receipts_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE,
    CONSTRAINT product_feedback_receipts_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE
);
