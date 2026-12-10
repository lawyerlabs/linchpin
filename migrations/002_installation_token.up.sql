-- The credential this installation sends to the licensing authority, generated on first start when
-- LINCHPIN_INSTALLATION_TOKEN is not set. The environment value wins when it is.
ALTER TABLE public.module_installation ADD COLUMN installation_token text;
