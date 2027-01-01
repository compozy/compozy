-- name: ListProjectCloneKeys :many
SELECT repository_key FROM project_clones ORDER BY repository_key;

-- name: GetProjectClone :one
SELECT * FROM project_clones WHERE repository_key = ?;

-- name: StartProjectClone :exec
INSERT INTO project_clones (repository_key, clone_id, staging_path, final_path, state, updated_at)
VALUES (?, ?, ?, '', 'cloning', ?);

-- name: CompleteProjectClone :execrows
UPDATE project_clones SET final_path = ?, state = 'complete', updated_at = ?
WHERE repository_key = ? AND clone_id = ?;

-- name: ForgetProjectClone :exec
DELETE FROM project_clones WHERE repository_key = ? AND clone_id = ?;
