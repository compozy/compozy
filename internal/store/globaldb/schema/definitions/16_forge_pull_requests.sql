CREATE TABLE forge_pull_requests (
 workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 repo_key TEXT NOT NULL CHECK (length(repo_key) > 0),
 branch TEXT NOT NULL CHECK (length(branch) > 0),
 provider TEXT NOT NULL DEFAULT '',
 pr_number INTEGER CHECK (pr_number IS NULL OR pr_number > 0),
 title TEXT NOT NULL DEFAULT '',
 pr_url TEXT NOT NULL DEFAULT '',
 pr_state TEXT CHECK (pr_state IS NULL OR pr_state IN ('open', 'closed', 'merged')),
 merged INTEGER CHECK (merged IS NULL OR merged IN (0, 1)),
 draft INTEGER CHECK (draft IS NULL OR draft IN (0, 1)),
 head_sha TEXT NOT NULL DEFAULT '',
 base_ref TEXT NOT NULL DEFAULT '',
 checks_state TEXT NOT NULL DEFAULT 'unknown' CHECK (checks_state IN ('passing', 'failing', 'pending', 'none', 'unknown')),
 checks_passed INTEGER NOT NULL DEFAULT 0 CHECK (checks_passed >= 0),
 checks_failed INTEGER NOT NULL DEFAULT 0 CHECK (checks_failed >= 0),
 checks_pending INTEGER NOT NULL DEFAULT 0 CHECK (checks_pending >= 0),
 checks_failed_names TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(checks_failed_names)),
 review_decision TEXT NOT NULL DEFAULT 'unknown',
 mergeable TEXT NOT NULL DEFAULT 'unknown',
 pr_updated_at TEXT,
 observed_at TEXT,
 lookup_state TEXT NOT NULL DEFAULT 'pending' CHECK (lookup_state IN ('ok', 'pending', 'error', 'incomplete')),
 lookup_cause TEXT NOT NULL DEFAULT '',
 attempt_at TEXT,
 failure_count INTEGER NOT NULL DEFAULT 0 CHECK (failure_count >= 0),
 retry_after TEXT,
 origin_observation TEXT CHECK (origin_observation IS NULL OR json_valid(origin_observation)),
 -- Each slot keeps its membership even when an unchanged refresh emits no new fact.
 branch_case_cutoff INTEGER,
 origin_case_cutoff INTEGER,
 PRIMARY KEY (workspace_id, repo_key, branch)
);

-- Keep the observation until the last case batch commits. A later refresh can replace the forge row.
CREATE TABLE case_pull_request_pending (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id TEXT NOT NULL,
    repo_key TEXT NOT NULL,
    branch TEXT NOT NULL,
    origin_only INTEGER NOT NULL,
    canonical_origin TEXT NOT NULL,
    pr_number INTEGER,
    url TEXT NOT NULL,
    title TEXT NOT NULL,
    state TEXT NOT NULL,
    observed_at TEXT,
    recorded_at TEXT NOT NULL,
    through_seq INTEGER NOT NULL DEFAULT 9223372036854775807,
    FOREIGN KEY (workspace_id, repo_key, branch)
        REFERENCES forge_pull_requests(workspace_id, repo_key, branch) ON DELETE CASCADE
);
CREATE INDEX idx_case_pull_request_pending_source ON case_pull_request_pending(workspace_id, repo_key, branch);
CREATE INDEX idx_case_pull_request_pending_slot ON case_pull_request_pending(workspace_id, repo_key, branch, origin_only);
