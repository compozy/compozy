CREATE TABLE cases (
    id TEXT PRIMARY KEY,
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL DEFAULT '',
    origin_kind TEXT NOT NULL,
    origin_label TEXT NOT NULL DEFAULT '',
    source_id TEXT NOT NULL DEFAULT '',
    source_ref TEXT NOT NULL DEFAULT '',
    instance_id TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'settled' CHECK (state IN ('in_progress', 'needs_operator', 'stalled', 'delivered', 'resolved', 'no_action', 'failed', 'regressed', 'settled', 'unknown')),
    worked INTEGER NOT NULL DEFAULT 0 CHECK (worked IN (0, 1)),
    needs_operator INTEGER NOT NULL DEFAULT 0 CHECK (needs_operator IN (0, 1)),
    sessions INTEGER NOT NULL DEFAULT 0,
    attempts INTEGER NOT NULL DEFAULT 0,
    failures INTEGER NOT NULL DEFAULT 0,
    retries INTEGER NOT NULL DEFAULT 0,
    again INTEGER NOT NULL DEFAULT 0,
    stalls INTEGER NOT NULL DEFAULT 0,
    waiting_operator INTEGER NOT NULL DEFAULT 0,
    gaps INTEGER NOT NULL DEFAULT 0,
    last_agent TEXT NOT NULL DEFAULT '',
    last_agent_role TEXT NOT NULL DEFAULT '',
    outcome_kind TEXT NOT NULL DEFAULT '',
    opened_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    observed_at TEXT NOT NULL DEFAULT '',
    closed_at TEXT,
    revision INTEGER NOT NULL DEFAULT 1,
    summarized_revision INTEGER NOT NULL DEFAULT 0,
    backfilled INTEGER NOT NULL DEFAULT 0 CHECK (backfilled IN (0, 1))
);
CREATE INDEX idx_cases_catalog ON cases(profile_id, needs_operator DESC, updated_at DESC, id DESC);
CREATE INDEX idx_cases_workspace ON cases(workspace_id, profile_id);
CREATE INDEX idx_cases_retention ON cases(closed_at) WHERE closed_at IS NOT NULL;
CREATE INDEX idx_cases_dirty ON cases(id) WHERE revision <> summarized_revision;

-- case_changes orders the committed changes of cases. A reader of the case stream keeps the last seq that it saw.
CREATE TABLE case_changes (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    case_id TEXT NOT NULL UNIQUE REFERENCES cases(id) ON DELETE CASCADE
);

CREATE TRIGGER case_changes_insert AFTER INSERT ON cases
BEGIN
    DELETE FROM case_changes WHERE case_id = NEW.id;
    INSERT INTO case_changes (case_id) VALUES (NEW.id);
END;

CREATE TRIGGER case_changes_update AFTER UPDATE OF revision ON cases
WHEN NEW.revision <> OLD.revision
BEGIN
    DELETE FROM case_changes WHERE case_id = NEW.id;
    INSERT INTO case_changes (case_id) VALUES (NEW.id);
END;

CREATE TABLE case_keys (
    profile_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL DEFAULT '',
    origin_kind TEXT NOT NULL,
    source_id TEXT NOT NULL DEFAULT '',
    source_ref TEXT NOT NULL DEFAULT '',
    key_kind TEXT NOT NULL CHECK (key_kind IN ('explicit', 'signal_key')),
    key TEXT NOT NULL,
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    PRIMARY KEY (profile_id, workspace_id, origin_kind, source_id, source_ref, key_kind, key)
);
CREATE INDEX idx_case_keys_case ON case_keys(case_id);

CREATE TABLE case_signals (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    signal_key TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    url TEXT NOT NULL DEFAULT '',
    attributes TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(attributes)),
    first_seen_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    present INTEGER NOT NULL DEFAULT 1 CHECK (present IN (0, 1)),
    occurrences INTEGER NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    UNIQUE (case_id, signal_key)
);
CREATE INDEX idx_case_signals_url ON case_signals(url);

CREATE TABLE case_attempts (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('check', 'pick', 'delegated', 'prompted')),
    caller_attempt_id TEXT,
    caller_session_id TEXT NOT NULL DEFAULT '',
    caller_title TEXT NOT NULL DEFAULT '',
    caller_agent_name TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL DEFAULT '',
    workspace_id TEXT NOT NULL DEFAULT '',
    profile_id TEXT NOT NULL,
    whole_session INTEGER NOT NULL DEFAULT 0 CHECK (whole_session IN (0, 1)),
    subagent_id TEXT NOT NULL DEFAULT '',
    report_id TEXT NOT NULL DEFAULT '',
    proposal_index TEXT NOT NULL DEFAULT '',
    admission_id TEXT NOT NULL DEFAULT '',
    agent_name TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    prior_attempt_id TEXT,
    shared INTEGER NOT NULL DEFAULT 0 CHECK (shared IN (0, 1)),
    last_status TEXT NOT NULL DEFAULT 'unknown',
    started_at TEXT NOT NULL DEFAULT '',
    ended_at TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    session_deleted_at TEXT,
    session_seq INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX idx_case_attempts_subagent ON case_attempts(case_id, subagent_id) WHERE subagent_id <> '' AND kind = 'delegated';
CREATE UNIQUE INDEX idx_case_attempts_proposal ON case_attempts(case_id, report_id, proposal_index) WHERE report_id <> '' AND proposal_index <> '';
CREATE INDEX idx_case_attempts_session ON case_attempts(session_id);
CREATE INDEX idx_case_attempts_session_case ON case_attempts(session_id, case_id, started_at, id);
CREATE INDEX idx_case_attempts_whole_session_case ON case_attempts(session_id, case_id) WHERE whole_session = 1;
CREATE INDEX idx_case_attempts_time ON case_attempts(case_id, started_at);
CREATE INDEX idx_case_attempts_workspace ON case_attempts(workspace_id);
CREATE INDEX idx_case_attempts_admission ON case_attempts(admission_id);
CREATE INDEX idx_case_attempts_by_subagent ON case_attempts(subagent_id);

CREATE INDEX idx_case_attempts_membership ON case_attempts(session_id, case_id, session_seq);
CREATE INDEX idx_case_attempts_stalled ON case_attempts(session_id, case_id, started_at, id) WHERE ended_at = '' AND last_status = 'stalled';

-- A forge save reads this single counter before it releases the writer. Case deletion cannot reuse a sequence.
CREATE TABLE case_attempt_clock (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    last_seq INTEGER NOT NULL
);

CREATE TRIGGER case_attempt_session_insert AFTER INSERT ON case_attempts
WHEN NEW.session_id <> ''
BEGIN
    UPDATE case_attempt_clock SET last_seq = last_seq + 1 WHERE id = 1;
    UPDATE case_attempts SET session_seq = (SELECT last_seq FROM case_attempt_clock WHERE id = 1) WHERE id = NEW.id;
END;

CREATE TRIGGER case_attempt_session_link AFTER UPDATE OF session_id ON case_attempts
WHEN NEW.session_id <> '' AND OLD.session_id <> NEW.session_id
BEGIN
    UPDATE case_attempt_clock SET last_seq = last_seq + 1 WHERE id = 1;
    UPDATE case_attempts SET session_seq = (SELECT last_seq FROM case_attempt_clock WHERE id = 1) WHERE id = NEW.id;
END;

CREATE TABLE case_attempt_turns (
    session_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    attempt_id TEXT NOT NULL REFERENCES case_attempts(id) ON DELETE CASCADE,
    rule TEXT NOT NULL,
    started_at TEXT NOT NULL DEFAULT '',
    ended_at TEXT NOT NULL DEFAULT '',
    outcome TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (session_id, turn_id, attempt_id)
);
CREATE INDEX idx_case_attempt_turns_attempt ON case_attempt_turns(attempt_id);
CREATE INDEX idx_case_attempt_turns_session_start ON case_attempt_turns(session_id, started_at DESC, turn_id DESC);
CREATE INDEX idx_case_attempt_turns_turn ON case_attempt_turns(turn_id, attempt_id);

CREATE TABLE case_attempt_signals (
    attempt_id TEXT NOT NULL REFERENCES case_attempts(id) ON DELETE CASCADE,
    signal_id TEXT NOT NULL REFERENCES case_signals(id) ON DELETE CASCADE,
    evidence TEXT NOT NULL CHECK (evidence IN ('recorded', 'derived', 'unknown')),
    rule TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (attempt_id, signal_id)
);
CREATE INDEX idx_case_attempt_signals_signal ON case_attempt_signals(signal_id);

CREATE TABLE case_facts (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    attempt_id TEXT,
    signal_id TEXT,
    kind TEXT NOT NULL,
    at TEXT NOT NULL,
    stated_by TEXT NOT NULL DEFAULT '',
    outcome_kind TEXT NOT NULL DEFAULT '',
    label TEXT NOT NULL DEFAULT '',
    url TEXT NOT NULL DEFAULT '',
    strength INTEGER NOT NULL DEFAULT 0 CHECK (strength BETWEEN 0 AND 3),
    note TEXT NOT NULL DEFAULT '',
    author_session_id TEXT NOT NULL DEFAULT '',
    request_key TEXT,
    detail TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(detail))
);
CREATE UNIQUE INDEX idx_case_facts_request ON case_facts(case_id, stated_by, request_key, COALESCE(attempt_id, ''), COALESCE(signal_id, '')) WHERE request_key IS NOT NULL;
CREATE INDEX idx_case_facts_time ON case_facts(case_id, at, id);
CREATE INDEX idx_case_facts_attempt ON case_facts(attempt_id);
CREATE INDEX idx_case_facts_pull_request ON case_facts(case_id, url, at) WHERE kind = 'outcome' AND outcome_kind = 'pull_request';
CREATE INDEX idx_case_facts_missing ON case_facts(at, id) WHERE kind = 'write_missing';

-- One observation can cover several sessions. Keep the membership as it was when the observation arrived.
CREATE TABLE case_pull_request_links (
    fact_id TEXT NOT NULL REFERENCES case_facts(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL,
    case_id TEXT NOT NULL,
    url TEXT NOT NULL,
    attempt_id TEXT NOT NULL,
    evidence TEXT NOT NULL,
    through_seq INTEGER NOT NULL,
    origin_only INTEGER NOT NULL,
    PRIMARY KEY (fact_id, session_id)
);
CREATE INDEX idx_case_pull_request_links_latest ON case_pull_request_links(case_id, url, session_id);

-- A case can receive the same URL from independent branches or from a numbered origin.
-- Keep the latest membership for each source even when a refresh adds no fact.
CREATE TABLE case_pull_request_sources (
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    source_id TEXT NOT NULL,
    origin_only INTEGER NOT NULL,
    url TEXT NOT NULL,
    observed_at TEXT NOT NULL,
    through_seq INTEGER NOT NULL,
    PRIMARY KEY (case_id, source_id, origin_only, url)
);
