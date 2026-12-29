-- name: AddSessionContentMark :exec
INSERT INTO session_content_marks(session_id, rule) VALUES (?, ?)
ON CONFLICT(session_id) DO NOTHING;

-- name: AddSessionResultURLs :exec
INSERT OR IGNORE INTO session_result_urls(session_id, digest)
SELECT CAST(sqlc.arg(session_id) AS TEXT), value
FROM json_each(CAST(sqlc.arg(digests) AS TEXT));

-- name: ClearSessionContentMark :exec
DELETE FROM session_content_marks WHERE session_id = ?;

-- name: SessionContentFacts :one
SELECT COUNT(*) AS marked,
 (SELECT COUNT(*) FROM session_result_urls u WHERE u.session_id = sqlc.arg(session_id) AND digest = sqlc.arg(digest)) AS known_url
FROM session_content_marks m WHERE m.session_id = sqlc.arg(session_id);
