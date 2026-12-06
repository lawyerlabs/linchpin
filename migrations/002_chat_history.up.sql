-- Chat history for the AI assistant. Kept apart from 001_core so it can be retired when the
-- assistant module takes ownership of these tables (ADR-012 amendment 2026-12-06).

CREATE TABLE public.chat_conversations (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    agent text NOT NULL,
    title text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL
);

CREATE TABLE public.chat_turns (
    id bigint NOT NULL,
    conversation_id uuid NOT NULL,
    question text NOT NULL,
    answer text NOT NULL,
    attachments jsonb
);

ALTER TABLE public.chat_turns ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.chat_turns_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

ALTER TABLE ONLY public.chat_conversations
    ADD CONSTRAINT chat_conversations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.chat_turns
    ADD CONSTRAINT chat_turns_pkey PRIMARY KEY (id);

CREATE INDEX chat_history_expiry ON public.chat_conversations USING btree (expires_at);

CREATE INDEX chat_history_owner ON public.chat_conversations USING btree (tenant_id, user_id, updated_at DESC);

CREATE INDEX chat_turn_order ON public.chat_turns USING btree (conversation_id, id);

ALTER TABLE ONLY public.chat_conversations
    ADD CONSTRAINT chat_conversations_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_conversations
    ADD CONSTRAINT chat_conversations_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_turns
    ADD CONSTRAINT chat_turns_conversation_id_fkey FOREIGN KEY (conversation_id) REFERENCES public.chat_conversations(id) ON DELETE CASCADE;
