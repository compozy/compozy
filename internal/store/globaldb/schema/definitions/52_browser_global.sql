CREATE TABLE vault_browser_policies (
  profile_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  ref TEXT NOT NULL REFERENCES vault_secrets(ref) ON DELETE CASCADE,
  allowed_origins_json TEXT NOT NULL CHECK (json_valid(allowed_origins_json)),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (profile_id, workspace_id, ref)
);

CREATE INDEX idx_vault_browser_policies_ref ON vault_browser_policies (ref);
CREATE INDEX idx_vault_browser_policies_workspace ON vault_browser_policies (workspace_id);

-- A pending purge must survive removal of its workspace.
CREATE TABLE pending_desktop_partition_purges (
  purge_id TEXT PRIMARY KEY,
  partition TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  profile_gen INTEGER NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('staged','pending','acknowledged')) DEFAULT 'staged',
  requested_at INTEGER NOT NULL,
  acknowledged_at INTEGER
);

CREATE INDEX idx_desktop_partition_purges_status
  ON pending_desktop_partition_purges (status, requested_at, purge_id);
CREATE INDEX idx_desktop_partition_purges_partition
  ON pending_desktop_partition_purges (partition) WHERE status = 'pending';
