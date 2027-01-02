-- Interruptions and notes can outlive the restart report that first listed them.
CREATE TABLE session_interruptions (
    id TEXT PRIMARY KEY NOT NULL,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    turn_id TEXT NOT NULL DEFAULT '',
    restart_id TEXT NOT NULL DEFAULT '',
    workspace_id TEXT NOT NULL,
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    interrupted_at TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('unchecked','held','asking','needs_you','claimed','continued','closed')),
    reason TEXT NOT NULL DEFAULT '',
    question_id TEXT NOT NULL DEFAULT '',
    claimed_by TEXT NOT NULL DEFAULT '',
    input_id TEXT NOT NULL DEFAULT '',
    retry_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    UNIQUE(session_id, turn_id)
);
CREATE UNIQUE INDEX idx_session_interruptions_open ON session_interruptions(session_id)
    WHERE state NOT IN ('continued','closed');
CREATE INDEX idx_session_interruptions_state ON session_interruptions(state, updated_at, session_id);

-- Only one interruption can be open for each session.
CREATE TRIGGER session_interruption_catalog_insert AFTER INSERT ON session_interruptions
WHEN NEW.state NOT IN ('continued','closed')
BEGIN
    UPDATE sessions SET open_interruption_state = NEW.state
    WHERE id = NEW.session_id AND open_interruption_state <> NEW.state;
END;

CREATE TRIGGER session_interruption_catalog_update AFTER UPDATE OF state, session_id ON session_interruptions
WHEN OLD.state <> NEW.state OR OLD.session_id <> NEW.session_id
BEGIN
    UPDATE sessions SET open_interruption_state = ''
    WHERE id = OLD.session_id AND OLD.state NOT IN ('continued','closed')
      AND (OLD.session_id <> NEW.session_id OR NEW.state IN ('continued','closed'))
      AND open_interruption_state <> '';
    UPDATE sessions SET open_interruption_state = NEW.state
    WHERE id = NEW.session_id AND NEW.state NOT IN ('continued','closed')
      AND open_interruption_state <> NEW.state;
END;

CREATE TRIGGER session_interruption_catalog_delete AFTER DELETE ON session_interruptions
WHEN OLD.state NOT IN ('continued','closed')
BEGIN
    UPDATE sessions SET open_interruption_state = ''
    WHERE id = OLD.session_id AND open_interruption_state <> '';
END;

CREATE TABLE daemon_restarts (
    id TEXT PRIMARY KEY NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('planned','system','crash','operator_stop')),
    cause TEXT NOT NULL DEFAULT '' CHECK (cause IN ('','update','settings','cli','signal')),
    from_version TEXT NOT NULL DEFAULT '',
    to_version TEXT NOT NULL DEFAULT '',
    stopped_at TEXT NOT NULL DEFAULT '',
    ready_at TEXT NOT NULL DEFAULT '',
    settled_at TEXT NOT NULL DEFAULT '',
    last_seen_at TEXT NOT NULL,
    live_terminals INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE daemon_restart_items (
    restart_id TEXT NOT NULL REFERENCES daemon_restarts(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('turn','terminal','question','permission','monitor','process')),
    item_id TEXT NOT NULL,
    session_id TEXT NOT NULL DEFAULT '',
    workspace_id TEXT NOT NULL DEFAULT '',
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    outcome TEXT NOT NULL CHECK (outcome IN ('continued','relaunched','reopened','ended','needs_you','pending')),
    reason TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    PRIMARY KEY(restart_id, kind, item_id)
);
CREATE INDEX idx_daemon_restart_items_session ON daemon_restart_items(session_id);

CREATE TABLE daemon_restart_notices (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    restart_id TEXT NOT NULL REFERENCES daemon_restarts(id) ON DELETE CASCADE,
    notice_id TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(profile_id, restart_id)
);

CREATE TABLE terminal_records (
    terminal_id TEXT PRIMARY KEY NOT NULL,
    run INTEGER NOT NULL CHECK (run > 0),
    workspace_id TEXT NOT NULL DEFAULT '',
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL DEFAULT '',
    home_session_id TEXT NOT NULL DEFAULT '',
    worktree_id TEXT NOT NULL DEFAULT '',
    mode TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    shell TEXT NOT NULL DEFAULT '',
    cols INTEGER NOT NULL DEFAULT 0,
    rows INTEGER NOT NULL DEFAULT 0,
    cwd TEXT NOT NULL DEFAULT '',
    command TEXT NOT NULL DEFAULT '',
    launch_json TEXT NOT NULL DEFAULT '',
    not_runnable_reason TEXT NOT NULL DEFAULT '',
    owner_kind TEXT NOT NULL CHECK (owner_kind IN ('operator','session','remote')),
    owner_ref TEXT NOT NULL DEFAULT '',
    instance_id TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('launching','live','ended')),
    end_reason TEXT NOT NULL DEFAULT '',
    pid INTEGER NOT NULL DEFAULT 0,
    process_started_at TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL DEFAULT '',
    ended_at TEXT NOT NULL DEFAULT '',
    seq_base INTEGER NOT NULL DEFAULT 0,
    seq_limit INTEGER NOT NULL DEFAULT 0,
    last_seq INTEGER NOT NULL DEFAULT 0,
    output_tail BLOB CHECK (length(output_tail) <= 65536),
    output_state TEXT NOT NULL DEFAULT 'none' CHECK (output_state IN ('none','saved','not_saved')),
    output_run INTEGER NOT NULL DEFAULT 0,
    restartable INTEGER NOT NULL DEFAULT 0 CHECK (restartable IN (0,1)),
    ready_json TEXT NOT NULL DEFAULT '',
    approved_digest TEXT NOT NULL DEFAULT '',
    relaunch TEXT NOT NULL DEFAULT 'none' CHECK (relaunch IN ('none','pending','starting','ready','unconfirmed','stopped')),
    relaunch_reason TEXT NOT NULL DEFAULT '',
    relaunch_attempts INTEGER NOT NULL DEFAULT 0,
    relaunch_first_at TEXT NOT NULL DEFAULT '',
    lost_at TEXT NOT NULL DEFAULT '',
    kernel_token TEXT NOT NULL DEFAULT '',
    output_clipped INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_terminal_records_workspace ON terminal_records(workspace_id, profile_id, state, ended_at);
CREATE INDEX idx_terminal_records_session ON terminal_records(session_id, state);
CREATE INDEX idx_terminal_records_home ON terminal_records(home_session_id);
CREATE INDEX idx_terminal_records_instance ON terminal_records(instance_id, state);
CREATE INDEX idx_terminal_records_pending ON terminal_records(relaunch) WHERE relaunch = 'pending';

CREATE TABLE session_restart_notes (
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    restart_id TEXT NOT NULL,
    items_json TEXT NOT NULL CHECK (json_valid(items_json)),
    state TEXT NOT NULL CHECK (state IN ('pending','attached','delivered')),
    turn_id TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    PRIMARY KEY(session_id, restart_id)
);

CREATE TABLE scheduled_restarts (
    id TEXT PRIMARY KEY NOT NULL,
    revision INTEGER NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('restart','update')),
    targets_json TEXT NOT NULL DEFAULT '[]',
    requested_by TEXT NOT NULL,
    requested_at TEXT NOT NULL,
    ask_at TEXT NOT NULL,
    immediate INTEGER NOT NULL DEFAULT 0 CHECK (immediate IN (0,1)),
    operation_id TEXT NOT NULL DEFAULT '',
    failure TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL CHECK (state IN ('waiting','asking','applying','applied','failed','canceled','superseded'))
);
CREATE UNIQUE INDEX idx_scheduled_restarts_open ON scheduled_restarts((1))
    WHERE state IN ('waiting','asking','applying');

-- Operator terminals and User scope have no session or project foreign key.
CREATE TRIGGER restart_session_deleted AFTER DELETE ON sessions
BEGIN
    DELETE FROM terminal_records WHERE session_id = OLD.id OR home_session_id = OLD.id;
    DELETE FROM daemon_restart_items WHERE session_id = OLD.id;
END;

CREATE TRIGGER restart_workspace_deleted AFTER DELETE ON workspaces
BEGIN
    DELETE FROM terminal_records WHERE workspace_id = OLD.id;
    DELETE FROM daemon_restart_items WHERE workspace_id = OLD.id;
    DELETE FROM session_interruptions WHERE workspace_id = OLD.id;
END;
