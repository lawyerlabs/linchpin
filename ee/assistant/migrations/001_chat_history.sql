-- Saved assistant conversations (ADR-012). The module owns these tables; core does not create them.
-- Module migrations run on the host pool without a search_path change, so every name is schema-qualified.
CREATE TABLE IF NOT EXISTS public.chat_conversations (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    agent text NOT NULL,
    title text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT chat_conversations_pkey PRIMARY KEY (id),
    CONSTRAINT chat_conversations_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE,
    CONSTRAINT chat_conversations_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS public.chat_turns (
    id bigint GENERATED ALWAYS AS IDENTITY (SEQUENCE NAME public.chat_turns_id_seq),
    conversation_id uuid NOT NULL,
    question text NOT NULL,
    answer text NOT NULL,
    attachments jsonb,
    CONSTRAINT chat_turns_pkey PRIMARY KEY (id),
    CONSTRAINT chat_turns_conversation_id_fkey FOREIGN KEY (conversation_id) REFERENCES public.chat_conversations(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS chat_history_expiry ON public.chat_conversations USING btree (expires_at);
CREATE INDEX IF NOT EXISTS chat_history_owner ON public.chat_conversations USING btree (tenant_id, user_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS chat_turn_order ON public.chat_turns USING btree (conversation_id, id);
