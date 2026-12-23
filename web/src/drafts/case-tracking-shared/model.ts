/**
 * The shared read-model shape of the case-tracking spec (`_fixture-shape.md`, v9), field for field. The
 * envelope of a paged read is not part of a `Case`; the two fields that come from one say so.
 */
export type Evidence = "recorded" | "derived" | "unknown";

export interface Signal {
  key: string;
  title: string;
  summary?: string;
  url?: string;
  attributes?: Record<string, unknown>;
  first_seen_at: string;
  last_seen_at: string;
  /** Result for this signal when a case has several. Absent: not known. */
  state?: CaseState;
  state_evidence?: Evidence;
  outcome?: CaseOutcome;
}

export interface CaseOrigin {
  kind: "heartbeat_source" | (string & {});
  source_id: string;
  label: string;
  accessible: boolean;
  source_ref?: string;
  agent_instance_id?: string;
  signals: Signal[];
}

export type CaseState =
  | "in_progress"
  | "needs_operator"
  | "stalled"
  | "delivered"
  | "resolved"
  | "no_action"
  | "failed"
  | "regressed"
  | "settled"
  | "unknown";

export type AttemptStatus =
  | "queued"
  | "running"
  | "waiting"
  | "completed"
  | "failed"
  | "canceled"
  | "interrupted"
  | "stalled"
  | "unknown";

/** Without access the server sends only `{ accessible: false }` (BR-12). */
export interface SessionRef {
  accessible: boolean;
  session_id?: string;
  workspace_id?: string;
  title?: string;
  agent_name?: string;
}

export type RelationKind = "retry" | "separate" | "resumed" | "again";

export interface AttemptRelation {
  kind: RelationKind;
  to: string;
  evidence: Evidence;
  rule?: string;
}

export interface Attempt {
  id: string;
  step_id: string;
  session: SessionRef | null;
  turn_id?: string;
  idempotency_key?: string;
  title: string;
  status: AttemptStatus;
  waiting_on?: "child" | "operator";
  /** What the operator is asked. An attempt that waits has not returned, so `returned` is not the question. */
  waiting_for?: { kind: "permission" | "clarify"; title?: string; since: string };
  started_at?: string;
  ended_at?: string;
  asked?: string;
  returned?: string;
  error?: { code?: string; detail: string };
  signal_keys?: string[];
  signal_evidence?: Evidence;
  shared_with_case_ids?: string[];
  native_subagents?: number;
  relation?: AttemptRelation;
  /** Without it a refusal reads as a completed attempt. With it, every count ranks it as failed. */
  stated?: { kind: "rejected" | (string & {}); by: "agent"; at: string; note?: string };
}

export type Role = "implementation" | "research" | "review" | "design" | "test";

export interface Step {
  id: string;
  kind: "origin" | "check" | "proposal" | "agent" | "outcome";
  label: string;
  /** Set only as `false`: attempts without access form a step of their own, with no agent and no role. */
  accessible?: false;
  agent_name?: string;
  /** A step is one agent in one role. Absent: the general role. */
  role?: Role | (string & {});
  on_main_path: boolean;
  chosen_attempt_id?: string;
  /** Off the path: the path step whose group shows this one. `null` there: not linked to a step. */
  attached_to: string | null;
  attempts: Attempt[];
  attempts_total: number;
  next_cursor?: string;
  relation_counts?: Partial<Record<RelationKind, number>>;
  /** Over all pages, so a group is complete before its attempts load. */
  status_totals: Partial<Record<AttemptStatus, number>>;
  /** Over all pages too. Each of these attempts is also in the first page. */
  waiting_operator: number;
  first_started_at?: string;
  /** Absent while an attempt is live, or when the end is unknown. */
  last_ended_at?: string;
  /** `index` of the period that this step belongs to. Absent: the latest one. */
  period?: number;
  worst_status: AttemptStatus;
}

export type LinkKind =
  | "collected"
  | "proposed"
  | "picked"
  | "queued"
  | "delegated"
  | "prompted"
  | "returned"
  | "retried"
  | "resumed";

export interface Link {
  id: string;
  from: string;
  to: string;
  kind: LinkKind;
  evidence: Evidence;
  source_field?: string;
  rule?: string;
  sender?: { session: SessionRef | null; title: string };
  at?: string;
}

export interface Gap {
  id: string;
  kind:
    | "session_deleted"
    | "event_expired"
    | "journal_cleared"
    | "link_missing"
    | "creator_missing"
    | "not_recorded"
    | "access_denied";
  between?: [string, string];
  at?: string;
  /** Verbatim text only. The client writes the sentence from `kind`. */
  detail?: string;
}

export interface CaseEvent {
  id: string;
  /** Absent: no time was recorded. The event follows its cause in the list. */
  at?: string;
  kind:
    | "signal_collected"
    | "proposed"
    | "picked"
    | "delegated"
    | "returned"
    | "failed"
    | "retried"
    | "stalled"
    | "resumed"
    | "waiting_operator"
    | "interrupted"
    | "canceled"
    | "prompted"
    | "rejected"
    | "withdrawn"
    | "outcome";
  step_id?: string;
  attempt_id?: string;
  /** Verbatim text only. The client writes the sentence from `kind`. */
  summary?: string;
  /** On `signal_collected`: which signal. Absent without access to the origin. */
  signal_key?: string;
  stated_by?: CaseOutcome["stated_by"];
  /** The result that an `outcome` or `withdrawn` event is about. */
  outcome?: CaseOutcome;
  evidence: Evidence;
}

export interface CaseOutcome {
  kind: "pull_request" | "no_action" | "spec_recommended" | "failed" | (string & {});
  /** The server decides it, and 0 is not a success. The client never infers it from `kind` (BR-01). */
  strength: 0 | 1 | 2 | 3;
  /** Words of the origin, for a kind that the client does not know. */
  label?: string;
  artifact?: { ref: string; state: "draft" | "open" | "merged" | "closed" | "unknown" };
  url?: string;
  at?: string;
  /** Absent for a result that the operator or the origin stated. */
  attempt_id?: string;
  note?: string;
  stated_by: "agent" | "operator" | "forge" | "origin";
  evidence: Evidence;
}

export interface CaseCounts {
  sessions: number;
  attempts: number;
  failures: number;
  retries: number;
  /** Attempts asked again after a normal end. */
  again: number;
  stalls: number;
  waiting_operator: number;
  gaps: number;
}

/** The graph counts every attempt, also the ones that are not loaded (BR-13). */
export interface GraphNode {
  id: string;
  kind: "origin" | "agent" | "outcome" | "outside" | "no_access";
  label?: string;
  agent_name?: string;
  role?: Step["role"];
  workspace_id?: string;
  step_ids: string[];
  /** Positions on the main path. They never prove a connection. */
  path_positions: number[];
  attempts_total: number;
  status_totals: Step["status_totals"];
  worst_status?: AttemptStatus;
  self_requests: number;
  operator_requests: number;
  /** Attempts with no recorded caller. They draw a loose end. */
  unknown_callers: number;
  /** Over all pages. */
  waiting_operator: number;
  outcome?: CaseOutcome;
}

export interface GraphEdge {
  id: string;
  kind: "signals" | "requests" | "result";
  from: string;
  to: string;
  /** Requests, not replies. */
  count: number;
  /** `recorded` only when every request in the edge is recorded. */
  evidence: "recorded" | "derived";
  evidence_counts: Partial<Record<"recorded" | "derived", number>>;
  rules?: string[];
  on_main_path: boolean;
  step_ids: string[];
}

export interface AgentRef {
  agent_name: string;
  role?: Step["role"];
}

export interface CasePeriod {
  index: number;
  started_at: string;
  ended_at?: string;
  outcome_kind?: string;
}

export interface Case {
  id: string;
  case_key: string;
  key_evidence: "explicit" | "signal_key";
  title: string;
  state: CaseState;
  needs_operator: boolean;
  origin: CaseOrigin;
  workspace_ids: string[];
  opened_at: string;
  updated_at: string;
  closed_at?: string;
  current_step_id?: string;
  /** The live attempt that started last. Without live work, the agent at the end of the path. */
  last_agent?: AgentRef;
  /** `false`: signals were collected and no work started. A heartbeat that ran a model is not work. */
  worked: boolean;
  path_kind: "main" | "current" | "last_tried";
  main_path: string[];
  outcome?: CaseOutcome;
  other_outcomes?: CaseOutcome[];
  periods?: CasePeriod[];
  seen_again?: { count: number; last_at: string };
  batch?: { signal_count: number; cases: { case_id: string; title: string; state: CaseState }[] };
  /** `complete: false`: an end is not recorded, so the span has no known length. */
  idle?: { from: string; to?: string; complete: boolean }[];
  counts: CaseCounts;
  steps: Step[];
  graph: { nodes: GraphNode[]; edges: GraphEdge[] };
  links: Link[];
  events: CaseEvent[];
  /** `total_unfiltered` in the envelope of the events read. Absent: `events` is complete. */
  events_total?: number;
  /** `complete_from` in the same envelope: older events expired. */
  events_complete_from?: string;
  gaps: Gap[];
}

/** A row of the list. `origin.signals` holds only the first signal. */
export type CaseSummary = Omit<Case, "steps" | "graph" | "links" | "events" | "gaps"> & {
  signals_total?: number;
  /** The signal that a search matched. */
  matched_signal?: { key: string; title: string };
};

export type QuietReason =
  | "nothing_found"
  | "nothing_changed"
  | "outside_active_window"
  | "source_failed"
  | "not_run";

export interface QuietSource {
  source_id: string;
  items: number;
  error?: { code: string; detail: string };
  last_success_at?: string;
}

/** Heartbeats of one agent that called no model and ended for the same reason. */
export interface QuietCheckGroup {
  id: string;
  agent_instance_id: string;
  agent_name: string;
  reason: QuietReason;
  /** Stored reason code. Always present when the heartbeat did not run. */
  raw_reason?: string;
  count: number;
  first_at: string;
  last_at: string;
  sources?: QuietSource[];
  /** `unknown`: the result of each source was not recorded. */
  evidence: Evidence;
}

/** An always-on agent as it is now. Its past pauses and past hours are not stored. */
export interface QuietAgentState {
  agent_instance_id: string;
  agent_name: string;
  state: "active" | "paused";
  checks_enabled: boolean;
  active_hours?: { start: string; end: string; timezone: string }[];
}

/** One heartbeat of the check-ins read, with the fields that quiet heartbeats add. */
export interface CheckInRow {
  id: string;
  created_at: string;
  reason?: string;
  quiet_reason?: QuietReason;
  called_model: boolean;
  evidence: Evidence;
  sources?: QuietSource[];
}

export interface CheckInsRead {
  check_ins: CheckInRow[];
  next_cursor?: string;
}

/** A source that failed in any recorded heartbeat of the period, also in one that called a model. */
export interface SourceFailure {
  agent_instance_id: string;
  agent_name: string;
  source_id: string;
  count: number;
  called_model_count: number;
  first_at: string;
  last_at: string;
  /** Of the latest failure. */
  error: { code: string; detail: string };
  last_success_at?: string;
}

export interface QuietRead {
  groups: QuietCheckGroup[];
  source_failures: SourceFailure[];
  agents: QuietAgentState[];
  recorded_total: number;
  called_model_total: number;
  /** Heartbeats whose source results were not all stored, also the ones that called a model. */
  unknown_total: number;
  /** Set when the period starts before the oldest record. */
  history_from?: string;
}
