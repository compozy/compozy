-- name: GetBrowserLoginImport :one
SELECT * FROM browser_login_imports WHERE profile_id = sqlc.arg(profile_id);

-- name: ListActiveBrowserLoginImports :many
SELECT * FROM browser_login_imports WHERE state = 'active' AND keep_in_sync = 1 ORDER BY profile_id;

-- name: InsertBrowserLoginImport :execrows
INSERT INTO browser_login_imports (
  profile_id, source, source_profile, source_profile_name, all_sites, chosen_sites, keep_in_sync, state,
  paused_reason, last_error_code, offer_dismissed_at, last_synced_at, created_at, updated_at
) VALUES (
  sqlc.arg(profile_id), sqlc.arg(source), sqlc.arg(source_profile), sqlc.arg(source_profile_name),
  sqlc.arg(all_sites), sqlc.arg(chosen_sites), sqlc.arg(keep_in_sync), sqlc.arg(state), sqlc.arg(paused_reason),
  sqlc.arg(last_error_code), sqlc.arg(offer_dismissed_at), sqlc.arg(last_synced_at),
  sqlc.arg(now), sqlc.arg(now)
)
ON CONFLICT (profile_id) DO NOTHING;

-- name: UpdateBrowserLoginImport :execrows
UPDATE browser_login_imports SET
  source = sqlc.arg(source), source_profile = sqlc.arg(source_profile),
  source_profile_name = sqlc.arg(source_profile_name), all_sites = sqlc.arg(all_sites),
  chosen_sites = sqlc.arg(chosen_sites),
  keep_in_sync = sqlc.arg(keep_in_sync), state = sqlc.arg(state), paused_reason = sqlc.arg(paused_reason),
  last_error_code = sqlc.arg(last_error_code), offer_dismissed_at = sqlc.arg(offer_dismissed_at),
  last_synced_at = sqlc.arg(last_synced_at),
  updated_at = max(CAST(sqlc.arg(now) AS INTEGER), updated_at + 1)
WHERE profile_id = sqlc.arg(profile_id) AND updated_at = sqlc.arg(expected_updated_at);

-- A clear keeps a lost key visible, because only a new import ends it.
-- name: StopBrowserLoginSync :exec
UPDATE browser_login_imports SET
  keep_in_sync = 0,
  state = CASE WHEN paused_reason = 'key_lost' THEN state ELSE 'imported' END,
  paused_reason = CASE WHEN paused_reason = 'key_lost' THEN paused_reason ELSE '' END,
  updated_at = max(CAST(sqlc.arg(now) AS INTEGER), updated_at + 1)
WHERE profile_id = sqlc.arg(profile_id) AND state <> 'none';

-- name: PauseBrowserLoginImportForLostKey :exec
UPDATE browser_login_imports SET
  state = 'paused', paused_reason = 'key_lost',
  updated_at = max(CAST(sqlc.arg(now) AS INTEGER), updated_at + 1)
WHERE profile_id = sqlc.arg(profile_id) AND state <> 'none';

-- The count is not a change of the import, so it keeps the version of the row.
-- name: RefreshBrowserLoginKeptCount :exec
UPDATE browser_login_imports SET kept_count = (
  SELECT count(DISTINCT s.site) FROM browser_login_import_sites AS s
  WHERE s.profile_id = browser_login_imports.profile_id AND s.status = 'kept'
)
WHERE browser_login_imports.profile_id = sqlc.arg(profile_id) AND browser_login_imports.state <> 'none';

-- name: ListBrowserLoginSites :many
SELECT * FROM browser_login_import_sites
WHERE profile_id = sqlc.arg(profile_id) AND browser_profile = sqlc.arg(browser_profile)
ORDER BY site, runtime;

-- name: ListProfileBrowserLoginSites :many
SELECT * FROM browser_login_import_sites
WHERE profile_id = sqlc.arg(profile_id)
ORDER BY browser_profile, site, runtime;

-- name: ListBrowserLoginProfiles :many
SELECT browser_profile FROM browser_login_import_sites AS s WHERE s.profile_id = sqlc.arg(profile_id)
UNION
SELECT browser_profile FROM browser_login_records AS r WHERE r.profile_id = sqlc.arg(profile_id)
ORDER BY browser_profile;

-- name: CountBrowserLoginSites :one
SELECT count(DISTINCT site) FROM browser_login_import_sites
WHERE profile_id = sqlc.arg(profile_id) AND status IN ('waiting', 'applying', 'imported');

-- name: ListPendingBrowserLoginJars :many
SELECT browser_profile, runtime,
  CAST(max(status <> 'removing') AS INTEGER) AS receives,
  CAST(max(status = 'removing') AS INTEGER) AS removes
FROM browser_login_import_sites
WHERE profile_id = sqlc.arg(profile_id) AND status IN ('waiting', 'applying', 'removing')
GROUP BY browser_profile, runtime
ORDER BY browser_profile, runtime;

-- name: UpsertBrowserLoginSite :exec
INSERT INTO browser_login_import_sites (
  profile_id, browser_profile, runtime, site, status, replace, updated_at
) VALUES (
  sqlc.arg(profile_id), sqlc.arg(browser_profile), sqlc.arg(runtime), sqlc.arg(site),
  sqlc.arg(status), sqlc.arg(replace), sqlc.arg(updated_at)
)
ON CONFLICT (profile_id, browser_profile, runtime, site) DO UPDATE SET
  status = excluded.status, replace = excluded.replace, updated_at = excluded.updated_at;

-- name: DeleteBrowserLoginSite :exec
DELETE FROM browser_login_import_sites
WHERE profile_id = sqlc.arg(profile_id) AND browser_profile = sqlc.arg(browser_profile)
  AND runtime = sqlc.arg(runtime) AND site = sqlc.arg(site);

-- name: DeleteBrowserProfileLoginSites :execrows
DELETE FROM browser_login_import_sites
WHERE profile_id = sqlc.arg(profile_id) AND browser_profile = sqlc.arg(browser_profile);

-- name: DeleteWaitingBrowserLoginSites :exec
DELETE FROM browser_login_import_sites WHERE profile_id = sqlc.arg(profile_id) AND status = 'waiting';

-- The desktop jar keeps its logins after the key is lost. A headless jar has no other copy of them.
-- name: DetachBrowserLoginSites :exec
UPDATE browser_login_import_sites SET
  status = CASE WHEN runtime = 'headless' THEN 'removing' ELSE 'imported' END, replace = 0,
  updated_at = sqlc.arg(updated_at)
WHERE profile_id = sqlc.arg(profile_id) AND status IN ('applying', 'imported');

-- The join leaves out a record of a cleared profile.
-- name: ListBrowserLoginRecords :many
SELECT r.* FROM browser_login_records AS r
JOIN browser_profiles AS p
  ON p.profile_id = r.profile_id AND p.id = r.browser_profile AND p.profile_gen = r.profile_gen
WHERE r.profile_id = sqlc.arg(profile_id) AND r.browser_profile = sqlc.arg(browser_profile)
ORDER BY r.site;

-- name: ListBrowserLoginRevisions :many
SELECT r.site, r.revision, r.fingerprint, r.source_profile, r.profile_gen, r.updated_at
FROM browser_login_records AS r
JOIN browser_profiles AS p
  ON p.profile_id = r.profile_id AND p.id = r.browser_profile AND p.profile_gen = r.profile_gen
WHERE r.profile_id = sqlc.arg(profile_id) AND r.browser_profile = sqlc.arg(browser_profile)
ORDER BY r.site;

-- name: ListBrowserLoginRecordOwners :many
SELECT DISTINCT profile_id FROM browser_login_records ORDER BY profile_id;

-- name: UpsertBrowserLoginRecord :exec
INSERT INTO browser_login_records (
  profile_id, browser_profile, site, sealed, revision, fingerprint, source_profile, profile_gen, updated_at
) VALUES (
  sqlc.arg(profile_id), sqlc.arg(browser_profile), sqlc.arg(site), sqlc.arg(sealed),
  sqlc.arg(revision), sqlc.arg(fingerprint), sqlc.arg(source_profile), sqlc.arg(profile_gen),
  sqlc.arg(updated_at)
)
ON CONFLICT (profile_id, browser_profile, site) DO UPDATE SET
  sealed = excluded.sealed, revision = excluded.revision, fingerprint = excluded.fingerprint,
  source_profile = excluded.source_profile, profile_gen = excluded.profile_gen, updated_at = excluded.updated_at;

-- A runtime switch changes the generation of the profile. The associated data has no generation.
-- name: MoveBrowserLoginRecords :exec
UPDATE browser_login_records SET profile_gen = sqlc.arg(profile_gen)
WHERE profile_id = sqlc.arg(profile_id) AND browser_profile = sqlc.arg(browser_profile)
  AND profile_gen = sqlc.arg(expected_gen);

-- name: DeleteBrowserLoginRecord :exec
DELETE FROM browser_login_records
WHERE profile_id = sqlc.arg(profile_id) AND browser_profile = sqlc.arg(browser_profile) AND site = sqlc.arg(site);

-- name: DeleteBrowserProfileLoginRecords :execrows
DELETE FROM browser_login_records
WHERE profile_id = sqlc.arg(profile_id) AND browser_profile = sqlc.arg(browser_profile);

-- name: DeleteProfileBrowserLoginRecords :exec
DELETE FROM browser_login_records WHERE profile_id = sqlc.arg(profile_id);

-- name: DeleteUnusedBrowserLoginRecords :exec
DELETE FROM browser_login_records
WHERE browser_login_records.profile_id = sqlc.arg(profile_id)
  AND browser_login_records.browser_profile = sqlc.arg(browser_profile)
  AND NOT EXISTS (
    SELECT 1 FROM browser_login_import_sites AS s
    WHERE s.profile_id = browser_login_records.profile_id
      AND s.browser_profile = browser_login_records.browser_profile
      AND s.site = browser_login_records.site AND s.status NOT IN ('kept', 'excluded')
  );
