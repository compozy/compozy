-- name: InsertBrowserTab :exec
INSERT INTO browser_tabs (
  id, profile_id, browser_profile, creator_kind, creator_id, owner_session_id, owner_loop_run_id,
  autonomous, vault_tainted, tainted_secret_refs_json, last_url, title, viewport_json, zoom,
  color_scheme, opener_tab_id, created_at, updated_at, background, last_url_failed, requested_runtime,
  anchor_session_id, home_session_id, position, pinned, muted, favicon_url, shelved_at, position_json
) VALUES (
  sqlc.arg(id), sqlc.arg(profile_id), sqlc.arg(browser_profile), sqlc.arg(creator_kind), sqlc.arg(creator_id),
  sqlc.arg(owner_session_id), sqlc.arg(owner_loop_run_id), sqlc.arg(autonomous), sqlc.arg(vault_tainted),
  sqlc.arg(tainted_secret_refs_json), sqlc.arg(last_url), sqlc.arg(title), sqlc.arg(viewport_json),
  sqlc.arg(zoom), sqlc.arg(color_scheme), sqlc.narg(opener_tab_id), sqlc.arg(created_at), sqlc.arg(updated_at),
  sqlc.narg(background), sqlc.narg(last_url_failed), sqlc.narg(requested_runtime),
  sqlc.arg(anchor_session_id), sqlc.narg(home_session_id), sqlc.arg(position), sqlc.arg(pinned),
  sqlc.arg(muted), sqlc.arg(favicon_url), sqlc.narg(shelved_at), sqlc.arg(position_json)
);

-- name: GetBrowserTab :one
SELECT * FROM browser_tabs WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: ListOpenBrowserTabs :many
SELECT * FROM browser_tabs
WHERE profile_id = sqlc.arg(profile_id) AND closed_at IS NULL AND shelved_at IS NULL
ORDER BY updated_at DESC, id DESC;

-- name: UpdateBrowserTab :execrows
UPDATE browser_tabs
SET revision = revision + 1, favicon_url = sqlc.arg(favicon_url), last_url = sqlc.arg(last_url), last_url_failed = sqlc.narg(last_url_failed),
    title = sqlc.arg(title), position_json = sqlc.arg(position_json), viewport_json = sqlc.arg(viewport_json),
    zoom = sqlc.arg(zoom), color_scheme = sqlc.arg(color_scheme), updated_at = sqlc.arg(updated_at)
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id)
  AND revision = sqlc.arg(revision) AND closed_at IS NULL;

-- name: SetBrowserTabRuntime :execrows
UPDATE browser_tabs SET revision = revision + 1, requested_runtime = sqlc.narg(requested_runtime)
WHERE profile_id = sqlc.arg(profile_id) AND browser_profile = sqlc.arg(browser_profile)
  AND id = sqlc.arg(id)
  AND revision = sqlc.arg(revision) AND closed_at IS NULL;

-- name: TaintBrowserTab :execrows
UPDATE browser_tabs
SET revision = revision + 1, vault_tainted = 1, tainted_secret_refs_json = sqlc.arg(tainted_secret_refs_json), updated_at = sqlc.arg(updated_at)
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id)
  AND revision = sqlc.arg(revision) AND closed_at IS NULL;

-- name: CloseBrowserTab :execrows
UPDATE browser_tabs SET closed_at = sqlc.arg(closed_at), updated_at = sqlc.arg(closed_at),
    revision = revision + 1, life = life + 1, close_reason = sqlc.arg(close_reason)
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id)
  AND revision = sqlc.arg(revision) AND closed_at IS NULL;

-- name: CloseLoopRunBrowserTabs :execrows
UPDATE browser_tabs SET closed_at = sqlc.arg(closed_at), updated_at = sqlc.arg(closed_at),
    revision = revision + 1, life = life + 1, close_reason = 'loop_ended'
WHERE profile_id = sqlc.arg(profile_id) AND owner_loop_run_id = sqlc.arg(owner_loop_run_id)
  AND owner_loop_run_id != '' AND closed_at IS NULL;

-- name: DeleteBrowserTab :execrows
DELETE FROM browser_tabs WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: PruneClosedBrowserTabs :execrows
DELETE FROM browser_tabs
WHERE profile_id = sqlc.arg(profile_id) AND closed_at < CAST(sqlc.arg(cutoff) AS INTEGER);

-- name: ListBrowserTabs :many
SELECT * FROM browser_tabs WHERE profile_id = sqlc.arg(profile_id) ORDER BY created_at, id;

-- name: UpdateBrowserTabPlacement :execrows
UPDATE browser_tabs
SET anchor_session_id = sqlc.arg(anchor_session_id), home_session_id = sqlc.narg(home_session_id),
    position = sqlc.arg(position), pinned = sqlc.arg(pinned), muted = sqlc.arg(muted),
    shelved_at = sqlc.narg(shelved_at), revision = revision + 1
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id) AND revision = sqlc.arg(revision);

-- name: ReopenBrowserTab :execrows
UPDATE browser_tabs
SET closed_at = NULL, close_reason = '', revision = revision + 1, life = life + 1,
    updated_at = sqlc.arg(updated_at)
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id) AND revision = sqlc.arg(revision)
  AND closed_at IS NOT NULL AND shelved_at IS NULL;

-- name: ListBrowserTabGroups :many
SELECT * FROM browser_tab_groups WHERE profile_id = sqlc.arg(profile_id) ORDER BY home_session_id, seq, creator_key;

-- name: PutBrowserTabGroup :exec
INSERT INTO browser_tab_groups (profile_id, home_session_id, creator_key, color, seq)
VALUES (sqlc.arg(profile_id), sqlc.arg(home_session_id), sqlc.arg(creator_key), sqlc.arg(color), sqlc.arg(seq))
ON CONFLICT(profile_id, home_session_id, creator_key) DO UPDATE SET color = excluded.color, seq = excluded.seq;

-- name: PruneUnusedBrowserTabGroups :exec
-- Listed and shelved tabs always keep their group. A closed tab keeps it
-- only while it is within the reopen window of its home.
DELETE FROM browser_tab_groups
WHERE browser_tab_groups.profile_id = sqlc.arg(profile_id) AND NOT EXISTS (
    SELECT 1 FROM browser_tabs AS t
    WHERE t.profile_id = browser_tab_groups.profile_id
      AND t.home_session_id = browser_tab_groups.home_session_id
      AND (t.closed_at IS NULL OR (
          t.closed_at >= (unixepoch('now') - 604800) * 1000 AND t.id IN (
              SELECT candidate.id FROM browser_tabs AS candidate
              WHERE candidate.profile_id = t.profile_id
                AND candidate.home_session_id = t.home_session_id
                AND candidate.closed_at >= (unixepoch('now') - 604800) * 1000
              ORDER BY candidate.closed_at DESC, candidate.id DESC LIMIT 50
          )
      ))
      AND browser_tab_groups.creator_key = CASE
        WHEN t.background IS NULL OR t.creator_kind IN ('human', 'system', '') THEN 'operator'
        WHEN t.creator_kind = 'agent' AND t.owner_loop_run_id <> '' THEN 'loop:' || t.owner_loop_run_id
        WHEN t.creator_kind = 'agent' THEN 'agent:' || coalesce(nullif(t.owner_session_id, ''), t.creator_id)
        ELSE t.creator_kind || ':' || t.creator_id
      END
);
