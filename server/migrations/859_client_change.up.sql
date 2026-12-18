-- Pending client-scope changes for a project. Relationships are
-- application-managed: no foreign keys, matching later project tables.
CREATE TABLE IF NOT EXISTS client_change (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    project_id UUID NOT NULL,
    text TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'applied', 'dismissed')),
    proposal JSONB NOT NULL DEFAULT '{}'::jsonb
);
