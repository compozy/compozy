ALTER TABLE sessions ADD COLUMN annotation_namespace TEXT;
ALTER TABLE sessions ADD COLUMN annotation_key TEXT;
ALTER TABLE sessions ADD COLUMN annotation_kind TEXT;
ALTER TABLE sessions ADD COLUMN annotation_name TEXT;
ALTER TABLE sessions ADD COLUMN annotation_fold BOOLEAN NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN annotation_intent TEXT;
ALTER TABLE sessions ADD COLUMN annotation_outcome TEXT;
ALTER TABLE sessions ADD COLUMN annotation_left INTEGER NOT NULL DEFAULT 0;

CREATE UNIQUE INDEX idx_sessions_annotation_identity
    ON sessions (workspace_id, profile_id, annotation_namespace, annotation_key, annotation_name)
    WHERE annotation_namespace IS NOT NULL;

CREATE INDEX idx_sessions_annotation_group ON sessions (annotation_namespace, annotation_key);
