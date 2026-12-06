-- The starting schema has no down migration. Restore a backup to undo it.
DO $$ BEGIN RAISE EXCEPTION 'the core schema cannot be migrated down; restore a backup instead'; END $$;
