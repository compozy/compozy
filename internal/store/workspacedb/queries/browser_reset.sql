-- name: RetireBrowserCheckpoints :exec
UPDATE browser_profiles SET cookie_sync_blob = NULL, cookie_synced_at = NULL WHERE profile_id = ?;

-- name: RetireBrowserVisits :exec
DELETE FROM browser_recent_urls WHERE profile_id = ?;
