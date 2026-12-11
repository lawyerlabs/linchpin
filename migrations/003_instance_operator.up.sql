-- Instance operators administer the whole installation (plugins, registries, backups). Firm roles never
-- grant it, because anyone who can create a firm owns it. Single-firm installs keep their owners as operators;
-- multi-firm installs start with none and grant it with `migrate operator grant <email>`.
ALTER TABLE public.users ADD COLUMN is_instance_operator boolean DEFAULT false NOT NULL;

UPDATE public.users u SET is_instance_operator = true
WHERE u.is_active
  AND (SELECT count(*) FROM public.tenants) = 1
  AND EXISTS (SELECT 1 FROM public.tenant_users tu WHERE tu.user_id = u.id AND tu.role = 'owner' AND tu.is_active);
