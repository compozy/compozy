/**
 * The shared read-model shape of the case-tracking spec (`_fixture-shape.md`, v3), field for field.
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

export interface SessionRef {
  session_id: string;
  workspace_id: string;
  title: string;
  agent_name: string;
  accessible: boolean;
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
  started_at?: string;
  ended_at?: string;
  asked?: string;
  returned?: string;
  error?: { code?: string; detail: string };
  signal_keys?: string[];
  signal_evidence?: Evidence;
  shared_with_case_ids?: string[];
  native_subagents?: number;
}

export interface Step {
  id: string;
  kind: "origin" | "check" | "proposal" | "agent" | "outcome";
  label: string;
  agent_name?: string;
  on_main_path: boolean;
  chosen_attempt_id?: string;
  /** Off the path: the path step whose group shows this one. `null` there: not linked to a step. */
  attached_to: string | null;
  attempts: Attempt[];
  attempts_total: number;
  next_cursor?: string;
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
  detail: string;
}

export interface CaseEvent {
  id: string;
  at: string;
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
    | "outcome";
  step_id?: string;
  attempt_id?: string;
  summary: string;
  evidence: Evidence;
}

export interface CaseOutcome {
  kind: "pull_request" | "no_action" | "spec_recommended" | "failed" | (string & {});
  label: string;
  url?: string;
  at?: string;
  stated_by: "agent" | "operator" | "forge" | "origin";
  evidence: Evidence;
}

export interface CaseCounts {
  sessions: number;
  attempts: number;
  failures: number;
  retries: number;
  stalls: number;
  waiting_operator: number;
  gaps: number;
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
  path_kind: "main" | "current" | "last_tried";
  main_path: string[];
  outcome?: CaseOutcome;
  other_outcomes?: CaseOutcome[];
  periods?: CasePeriod[];
  seen_again?: { count: number; last_at: string };
  batch?: { signal_count: number; case_ids: string[] };
  counts: CaseCounts;
  steps: Step[];
  links: Link[];
  events: CaseEvent[];
  gaps: Gap[];
}
