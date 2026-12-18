-- name: CreateClientChange :one
INSERT INTO client_change (
    id, workspace_id, project_id, text, created_by, status, proposal
) VALUES (
    COALESCE(sqlc.narg('id')::uuid, gen_random_uuid()),
    sqlc.arg('workspace_id'),
    sqlc.arg('project_id'),
    sqlc.arg('text'),
    sqlc.narg('created_by'),
    sqlc.arg('status'),
    sqlc.arg('proposal')
)
RETURNING *;

-- name: GetPendingClientChange :one
SELECT * FROM client_change
WHERE project_id = sqlc.arg('project_id')
  AND workspace_id = sqlc.arg('workspace_id')
  AND status = 'pending'
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: DismissPendingClientChanges :exec
UPDATE client_change
SET status = 'dismissed'
WHERE project_id = sqlc.arg('project_id')
  AND workspace_id = sqlc.arg('workspace_id')
  AND status = 'pending';

-- name: DeleteClientChangesByProject :exec
DELETE FROM client_change
WHERE project_id = sqlc.arg('project_id')
  AND workspace_id = sqlc.arg('workspace_id');

-- name: GetClientChange :one
SELECT * FROM client_change
WHERE id = sqlc.arg('id')
  AND workspace_id = sqlc.arg('workspace_id');

-- name: SetClientChangeStatus :one
UPDATE client_change
SET status = sqlc.arg('status')
WHERE id = sqlc.arg('id')
  AND workspace_id = sqlc.arg('workspace_id')
  AND status = 'pending'
RETURNING *;

-- name: GetLastAppliedClientChange :one
SELECT text FROM client_change
WHERE project_id = sqlc.arg('project_id')
  AND workspace_id = sqlc.arg('workspace_id')
  AND status = 'applied'
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: ListOpenProjectIssuesForClientChange :many
SELECT id, title, status, assignee_type, assignee_id
FROM issue
WHERE workspace_id = sqlc.arg('workspace_id')
  AND project_id = sqlc.arg('project_id')
  AND status NOT IN ('done', 'cancelled')
ORDER BY position ASC, created_at ASC;
