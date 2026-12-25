-- The first workspace of an installation made since 00038 was given no account, so a GitHub that was connected
-- showed no repository, and with one workspace nothing on the screen could change it. Where it is still the only
-- one and nobody chose its accounts, it uses all of them, as it does on older installations.

-- +goose Up
INSERT INTO github_access (workspace_id, account)
SELECT w.id, '*' FROM workspaces w
WHERE w.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM workspaces o WHERE o.id <> w.id AND (o.deleted_at IS NULL OR o.created_at < w.created_at))
  AND NOT EXISTS (SELECT 1 FROM audit_log a WHERE a.action = 'workspace.github' AND a.target_id = w.id)
  AND NOT EXISTS (SELECT 1 FROM github_access g WHERE g.workspace_id = w.id AND g.account NOT LIKE 'gitlab:%' AND g.account NOT LIKE 'gitea:%')
ON CONFLICT DO NOTHING;

-- +goose Down
SELECT 1;
