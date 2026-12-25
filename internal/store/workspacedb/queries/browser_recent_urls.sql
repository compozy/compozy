-- name: UpsertBrowserRecentURL :exec
INSERT INTO browser_recent_urls (profile_id, url, title, favicon_url, visited_at)
VALUES (sqlc.arg(profile_id), sqlc.arg(url), sqlc.arg(title), sqlc.narg(favicon_url), sqlc.arg(visited_at))
ON CONFLICT (profile_id, url) DO UPDATE
SET title = excluded.title, favicon_url = excluded.favicon_url, visited_at = excluded.visited_at
WHERE excluded.visited_at >= browser_recent_urls.visited_at;

-- name: ListBrowserRecentURLs :many
SELECT * FROM browser_recent_urls
WHERE profile_id = sqlc.arg(profile_id) ORDER BY visited_at DESC, url;

-- name: DeleteBrowserRecentURL :execrows
DELETE FROM browser_recent_urls WHERE profile_id = sqlc.arg(profile_id) AND url = sqlc.arg(url);
