-- name: InsertBrowserProfile :exec
INSERT INTO browser_profiles (profile_id, id, name, kind, partition_hash, created_at, updated_at)
VALUES (sqlc.arg(profile_id), sqlc.arg(id), sqlc.arg(name), 'persistent', sqlc.arg(partition_hash),
        sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: GetBrowserProfile :one
SELECT * FROM browser_profiles WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: ListBrowserProfiles :many
SELECT * FROM browser_profiles WHERE profile_id = sqlc.arg(profile_id) ORDER BY id;

-- name: UpdateBrowserProfile :execrows
UPDATE browser_profiles
SET name = sqlc.arg(name), profile_gen = sqlc.arg(profile_gen),
    cookie_sync_blob = sqlc.narg(cookie_sync_blob), cookie_synced_at = sqlc.narg(cookie_synced_at),
    updated_at = sqlc.arg(updated_at)
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id) AND profile_gen = sqlc.arg(expected_gen);

-- name: DeleteBrowserProfile :execrows
DELETE FROM browser_profiles WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);
