-- name: InsertBrowserArtifact :exec
INSERT INTO browser_artifacts (
  id, tab_id, profile_id, kind, filename, mime_type, digest, path, bytes, created_at, expires_at
) VALUES (
  sqlc.arg(id), sqlc.narg(tab_id), sqlc.arg(profile_id), sqlc.arg(kind), sqlc.arg(filename),
  sqlc.arg(mime_type), sqlc.arg(digest), sqlc.arg(path), sqlc.arg(bytes), sqlc.arg(created_at), sqlc.arg(expires_at)
);

-- name: GetBrowserArtifact :one
SELECT * FROM browser_artifacts WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: ListBrowserArtifacts :many
SELECT * FROM browser_artifacts
WHERE profile_id = sqlc.arg(profile_id)
ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(page_size);

-- name: UpdateBrowserArtifactExpiry :execrows
UPDATE browser_artifacts SET expires_at = sqlc.arg(expires_at)
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: DeleteBrowserArtifact :execrows
DELETE FROM browser_artifacts WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: DismissBrowserDownload :execrows
UPDATE browser_artifacts SET dismissed_at = sqlc.arg(now_ms)
WHERE profile_id = sqlc.arg(profile_id) AND tab_id = sqlc.narg(tab_id) AND id = sqlc.arg(id)
  AND kind = 'download' AND dismissed_at IS NULL AND expires_at > sqlc.arg(now_ms);
