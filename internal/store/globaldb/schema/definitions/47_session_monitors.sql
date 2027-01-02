-- Daemon-native monitors survive a daemon restart: the definition, lifecycle status, and the owner
-- binding captured while the owner was live. Terminal output is never stored. A pull_request monitor
-- also keeps its forge target, its change cursor (JSON), and its fire sequence.
CREATE TABLE session_monitors (
  id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('terminal', 'timer', 'pull_request', 'session', 'browser')),
  description TEXT NOT NULL,
  terminal_id TEXT NOT NULL DEFAULT '',
  until TEXT NOT NULL DEFAULT '',
  pattern TEXT NOT NULL DEFAULT '',
  timeout_ms INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL CHECK (status IN ('active', 'delivering', 'fired', 'canceled', 'undelivered', 'interrupted')),
  created_at TEXT NOT NULL,
  deadline_at TEXT NOT NULL,
  fired_at TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  exit_code INTEGER,
  owner_binding TEXT NOT NULL DEFAULT '',
  -- First transient owner-resume failure of a recovering monitor; anchors the retry horizon across boots.
  owner_check_failed_at TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL,
  branch TEXT NOT NULL DEFAULT '',
  repo_key TEXT NOT NULL DEFAULT '',
  pr_cursor TEXT NOT NULL DEFAULT '',
  fire_count INTEGER NOT NULL DEFAULT 0,
  last_fired_at TEXT NOT NULL DEFAULT '',
  -- Session monitors: the watched sessions and accepted states, and each target's state when it fired.
  target_session_ids TEXT NOT NULL DEFAULT '[]',
  states TEXT NOT NULL DEFAULT '[]',
  targets TEXT NOT NULL DEFAULT '[]',
  -- Immutable target owners for access checks after deletion, private to the daemon.
  target_scopes TEXT NOT NULL DEFAULT '[]',
  browser_tab_id TEXT NOT NULL DEFAULT '',
  status_min INTEGER NOT NULL DEFAULT 0,
  computer_id TEXT NOT NULL DEFAULT '',
  terminal_command TEXT NOT NULL DEFAULT '',
  terminal_cwd TEXT NOT NULL DEFAULT '',
  awaiting_turn INTEGER NOT NULL DEFAULT 0,
  terminal_run INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX idx_session_monitors_session ON session_monitors (session_id);
CREATE INDEX idx_session_monitors_status ON session_monitors (status, fired_at);
