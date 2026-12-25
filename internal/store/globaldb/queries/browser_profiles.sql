-- name: InsertBrowserProfile :exec
INSERT INTO browser_profiles (
  profile_id, id, name, kind, partition_hash, created_at, updated_at, profile_gen, cleared_at
)
VALUES (
  sqlc.arg(profile_id), sqlc.arg(id), sqlc.arg(name), 'persistent', sqlc.arg(partition_hash),
  sqlc.arg(created_at), sqlc.arg(updated_at),
  COALESCE((SELECT last_generation + 1 FROM browser_profile_retirements
            WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id)), 1),
  COALESCE((SELECT retired_at FROM browser_profile_retirements
            WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id)), 0)
);

-- name: RetireBrowserProfile :exec
INSERT INTO browser_profile_retirements (profile_id, id, retired_at, last_generation)
SELECT p.profile_id, p.id, p.cleared_at, p.profile_gen FROM browser_profiles AS p
WHERE p.profile_id = sqlc.arg(profile_id) AND p.id = sqlc.arg(id)
ON CONFLICT (profile_id, id) DO UPDATE SET
  retired_at = max(retired_at, excluded.retired_at),
  last_generation = max(last_generation + 1, excluded.last_generation);

-- name: GetBrowserProfile :one
SELECT * FROM browser_profiles WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: ListBrowserProfiles :many
SELECT * FROM browser_profiles WHERE profile_id = sqlc.arg(profile_id) ORDER BY id;

-- name: UpdateBrowserProfile :execrows
UPDATE browser_profiles
SET requested_runtime = CASE
      WHEN CAST(sqlc.arg(clear_time) AS INTEGER) > 0 THEN ''
      WHEN CAST(sqlc.arg(runtime) AS TEXT) = '' THEN requested_runtime
      ELSE CAST(sqlc.arg(runtime) AS TEXT) END,
    runtime_switched_at = CASE
      WHEN CAST(sqlc.arg(runtime) AS TEXT) = '' THEN runtime_switched_at
      ELSE max(sqlc.arg(updated_at), cleared_at + 1, runtime_switched_at + 1) END,
    cleared_at = CASE
      WHEN CAST(sqlc.arg(clear_time) AS INTEGER) = 0 THEN cleared_at
      ELSE max(CAST(sqlc.arg(clear_time) AS INTEGER), cleared_at + 1, runtime_switched_at + 1) END,
    profile_gen = sqlc.arg(profile_gen),
    cookie_sync_blob = sqlc.narg(cookie_sync_blob), cookie_synced_at = sqlc.narg(cookie_synced_at),
    updated_at = sqlc.arg(updated_at)
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id) AND profile_gen = sqlc.arg(expected_gen);

-- name: DeleteBrowserProfile :execrows
DELETE FROM browser_profiles WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: UpsertBrowserVisit :exec
INSERT INTO browser_recent_urls (profile_id, browser_profile, url, title, visited_at)
SELECT p.profile_id, p.id, CAST(sqlc.arg(url) AS TEXT), CAST(sqlc.arg(title) AS TEXT), CAST(sqlc.arg(visited_at) AS INTEGER)
FROM browser_profiles AS p
WHERE p.profile_id = sqlc.arg(profile_id) AND p.id = sqlc.arg(browser_profile) AND p.profile_gen = sqlc.arg(profile_gen)
ON CONFLICT (profile_id, url) DO UPDATE SET title = excluded.title,
  visited_at = excluded.visited_at, browser_profile = excluded.browser_profile
WHERE excluded.visited_at >= browser_recent_urls.visited_at;

-- name: ListBrowserVisits :many
SELECT * FROM browser_recent_urls WHERE profile_id = ? ORDER BY visited_at DESC, url LIMIT 32;

-- name: ClearBrowserVisits :exec
DELETE FROM browser_recent_urls WHERE profile_id = ? AND browser_profile = ?;

-- name: BrowserResetDone :one
SELECT EXISTS (SELECT 1 FROM browser_profile_resets WHERE profile_id = ? AND storage_id = ?);

-- name: MarkBrowserReset :exec
INSERT INTO browser_profile_resets (profile_id, storage_id, completed_at) VALUES (?, ?, ?);

-- name: SeedBrowserProfile :exec
INSERT INTO browser_profiles (profile_id, id, name, kind, partition_hash, created_at, updated_at)
SELECT sqlc.arg(profile_id), sqlc.arg(id), sqlc.arg(name), 'persistent',
       sqlc.arg(partition_hash), sqlc.arg(created_at), sqlc.arg(updated_at)
WHERE NOT EXISTS (
  SELECT 1 FROM browser_profile_retirements WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id)
)
ON CONFLICT (profile_id, id) DO UPDATE SET name = excluded.name, updated_at = excluded.updated_at
WHERE excluded.updated_at > browser_profiles.updated_at OR
      (excluded.updated_at = browser_profiles.updated_at AND excluded.name < browser_profiles.name);

-- name: EnqueueHeadlessPurge :exec
INSERT INTO pending_headless_profile_purges (profile_id, id) VALUES (?, ?)
ON CONFLICT (profile_id, id) DO NOTHING;

-- name: ListHeadlessPurges :many
SELECT * FROM pending_headless_profile_purges ORDER BY profile_id, id;

-- name: HasHeadlessPurge :one
SELECT EXISTS (SELECT 1 FROM pending_headless_profile_purges WHERE profile_id = ? AND id = ?);

-- name: FinishHeadlessPurge :exec
DELETE FROM pending_headless_profile_purges WHERE profile_id = ? AND id = ?;

-- name: HasBrowserCertificateTrust :one
SELECT EXISTS (SELECT 1 FROM browser_certificate_trusts
 WHERE profile_id = ? AND browser_profile = ? AND origin = ? AND fingerprint = ? AND error_code = ?);

-- name: AddBrowserCertificateTrust :execrows
INSERT INTO browser_certificate_trusts (profile_id, browser_profile, origin, fingerprint, error_code, created_at)
SELECT p.profile_id, p.id, CAST(sqlc.arg(origin) AS TEXT), CAST(sqlc.arg(fingerprint) AS TEXT),
       CAST(sqlc.arg(error_code) AS TEXT), CAST(sqlc.arg(created_at) AS INTEGER)
FROM browser_profiles AS p WHERE p.profile_id = sqlc.arg(profile_id) AND p.id = sqlc.arg(browser_profile)
AND p.profile_gen = sqlc.arg(profile_gen)
ON CONFLICT (profile_id, browser_profile, origin, fingerprint, error_code) DO UPDATE SET created_at = excluded.created_at;

-- name: ClearBrowserCertificateTrusts :exec
DELETE FROM browser_certificate_trusts WHERE profile_id = ? AND browser_profile = ?;
