-- name: ReadLabelRevision :one
SELECT CAST(COALESCE(c.revision,0) AS INTEGER) AS revision FROM profiles p
LEFT JOIN session_label_catalogs c ON c.profile_id=p.id WHERE p.id=? AND p.state='active';

-- name: AdvanceLabelRevision :exec
INSERT INTO session_label_catalogs(profile_id, revision) VALUES (?,1)
ON CONFLICT(profile_id) DO UPDATE SET revision=revision+1;

-- name: ReadLabelGroups :many
SELECT * FROM session_label_groups WHERE profile_id=? ORDER BY position,id;

-- name: ReadActiveLabels :many
SELECT l.* FROM session_labels l LEFT JOIN session_label_groups g ON g.id=l.group_id
WHERE l.profile_id=? AND l.archived_at IS NULL ORDER BY g.position IS NULL,g.position,l.position,l.id;

-- name: ReadArchivedLabels :many
SELECT * FROM session_labels WHERE profile_id=? AND archived_at IS NOT NULL AND id>? ORDER BY id LIMIT ?;

-- name: ReadLabelByID :one
SELECT * FROM session_labels WHERE profile_id=? AND id=?;

-- name: WriteLabelGroup :exec
INSERT INTO session_label_groups(id,profile_id,name,name_key,mode,position) VALUES(?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name,name_key=excluded.name_key,mode=excluded.mode,position=excluded.position
WHERE session_label_groups.profile_id=excluded.profile_id;

-- name: WriteLabel :exec
INSERT INTO session_labels(id,profile_id,group_id,name,name_key,color,position,archived_at) VALUES(?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name,name_key=excluded.name_key,group_id=excluded.group_id,
 color=excluded.color,position=excluded.position,archived_at=excluded.archived_at WHERE session_labels.profile_id=excluded.profile_id;

-- name: UnGroupLabels :execrows
UPDATE session_labels SET group_id=NULL,position=position+sqlc.arg(shift) WHERE profile_id=sqlc.arg(profile_id) AND group_id=sqlc.arg(group_id);

-- name: DeleteLabelGroup :exec
DELETE FROM session_label_groups WHERE profile_id=? AND id=?;

-- name: LabelConflicts :many
WITH selections AS (
 SELECT session_id,label_id FROM session_label_assignments AS v WHERE v.profile_id=sqlc.arg(profile_id)
 UNION ALL SELECT session_id,label_id FROM session_label_detached_values AS v WHERE v.profile_id=sqlc.arg(profile_id)
)
SELECT s.session_id,COUNT(*) OVER() AS total FROM selections s JOIN session_labels l ON l.id=s.label_id
WHERE l.group_id=sqlc.arg(group_id)
GROUP BY s.session_id HAVING COUNT(DISTINCT s.label_id)>1 ORDER BY s.session_id LIMIT 5;

-- name: AdvanceRootRevision :exec
INSERT INTO session_label_state(session_id,profile_id,workspace_id,revision)
SELECT id,profile_id,workspace_id,1 FROM sessions WHERE id=?
ON CONFLICT(session_id) DO UPDATE SET revision=revision+1;

-- name: TransferRootSelection :execrows
UPDATE session_label_state SET session_id=sqlc.arg(child_id),revision=revision+1 WHERE session_id=sqlc.arg(source_id);

-- name: SuspendRootSelection :exec
INSERT INTO session_label_detached_values SELECT * FROM session_label_assignments AS v WHERE v.session_id=?;

-- name: ResumeRootSelection :exec
INSERT INTO session_label_assignments SELECT * FROM session_label_detached_values AS v WHERE v.session_id=?;

-- name: ClearRootSnapshot :exec
DELETE FROM session_label_detached_values WHERE session_id=?;

-- name: ClearRootSelection :exec
DELETE FROM session_label_assignments WHERE session_id=?;

-- name: RemoveRootLabel :exec
DELETE FROM session_label_assignments WHERE session_id=? AND label_id=?;

-- name: AssignRootLabel :exec
INSERT INTO session_label_assignments(profile_id,session_id,label_id) VALUES(?,?,?);

-- name: ReadSelectedLabels :many
SELECT a.session_id,l.* FROM session_label_assignments a JOIN session_labels l ON a.label_id=l.id
LEFT JOIN session_label_groups g ON g.id=l.group_id
WHERE a.session_id IN (SELECT value FROM json_each(sqlc.arg(ids)))
ORDER BY g.position IS NULL,g.position,l.archived_at IS NOT NULL,l.position,l.id;
