-- name: InsertContentBlob :exec
-- The hash identifies the literal, so an equal row does not change. A write of the same output
-- replaces a damaged row.
INSERT INTO content_blobs (hash, encoding, size, data)
VALUES (sqlc.arg(hash), sqlc.arg(encoding), sqlc.arg(size), sqlc.arg(data))
ON CONFLICT(hash) DO UPDATE SET encoding = excluded.encoding, size = excluded.size, data = excluded.data
WHERE content_blobs.encoding <> excluded.encoding
   OR content_blobs.size <> excluded.size
   OR content_blobs.data <> excluded.data;

-- name: ListContentBlobs :many
SELECT hash, encoding, size, data FROM content_blobs
WHERE hash IN (sqlc.slice('hashes'));

-- name: ListContentBlobHashes :many
SELECT hash FROM content_blobs
WHERE hash IN (sqlc.slice('hashes'));

-- name: GetTranscriptEntryContentEncoding :one
SELECT content_encoding FROM transcript_entries WHERE entry_key = sqlc.arg(entry_key);

-- name: ClearContentBlobs :exec
DELETE FROM content_blobs;
