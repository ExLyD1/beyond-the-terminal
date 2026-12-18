-- Client identity for a project. Both columns are nullable so existing
-- projects stay valid and Phase 3 can read them without a second migration.
ALTER TABLE project ADD COLUMN IF NOT EXISTS client_name TEXT;
ALTER TABLE project ADD COLUMN IF NOT EXISTS client_request TEXT;
