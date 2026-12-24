/** Synthetic cases for tests and stories. Every id, key and URL here is made up. */
import type {
  Attempt,
  Case,
  CaseEvent,
  CasesPage,
  CaseSummary,
  EventsPage,
  QuietGroup,
  QuietRead,
  Step,
} from "../types";

export const FIXTURE_NOW = Date.parse("2026-03-10T12:00:00Z");

export function attemptFixture(overrides: Partial<Attempt> = {}): Attempt {
  return {
    id: "attempt-1",
    step_id: "step-agent",
    title: "Look at the failing job",
    status: "completed",
    started_at: "2026-03-10T10:00:00Z",
    ended_at: "2026-03-10T10:20:00Z",
    session: {
      accessible: true,
      session_id: "session-1",
      workspace_id: "workspace-1",
      agent_name: "triage",
      title: "Triage the failing job",
    },
    signal_evidence: "recorded",
    ...overrides,
  };
}

export function stepFixture(overrides: Partial<Step> = {}): Step {
  const attempts = overrides.attempts ?? [attemptFixture()];
  return {
    id: "step-agent",
    kind: "agent",
    label: "Triage",
    agent_name: "triage",
    attached_to: null,
    on_main_path: true,
    chosen_attempt_id: attempts[0]?.id,
    attempts,
    attempts_total: attempts.length,
    status_totals: { completed: attempts.length },
    waiting_operator: 0,
    worst_status: "completed",
    ...overrides,
  };
}

const ORIGIN_STEP: Step = stepFixture({
  id: "step-origin",
  kind: "origin",
  label: "Build monitor",
  agent_name: undefined,
  attempts: [],
  attempts_total: 0,
  chosen_attempt_id: undefined,
  status_totals: {},
});

export function caseFixture(overrides: Partial<Case> = {}): Case {
  const steps = overrides.steps ?? [ORIGIN_STEP, stepFixture()];
  return {
    id: "case-1",
    profile_id: "profile-consulting",
    profile_name: "consulting",
    case_key: "build-1042",
    title: "Nightly build fails on the test job",
    state: "in_progress",
    worked: true,
    needs_operator: false,
    path_kind: "current",
    key_evidence: "recorded",
    opened_at: "2026-03-10T09:58:00Z",
    updated_at: "2026-03-10T10:20:00Z",
    workspace_ids: ["workspace-1"],
    counts: {
      again: 0,
      attempts: 1,
      failures: 0,
      gaps: 0,
      retries: 0,
      sessions: 1,
      stalls: 0,
      waiting_operator: 0,
    },
    origin: {
      accessible: true,
      kind: "heartbeat_source",
      label: "Build monitor",
      source_id: "source-builds",
      signals: [
        {
          key: "build-1042",
          title: "Nightly build fails on the test job",
          first_seen_at: "2026-03-10T09:58:00Z",
          last_seen_at: "2026-03-10T09:58:00Z",
          untrusted: true,
          url: "https://ci.example.test/builds/1042",
        },
      ],
    },
    main_path: steps.filter(step => step.on_main_path).map(step => step.id),
    steps,
    links: [
      {
        id: "link-1",
        from: "step-origin",
        to: "attempt-1",
        kind: "collected",
        evidence: "recorded",
      },
    ],
    gaps: [],
    events: [],
    graph: { nodes: [], edges: [] },
    ...overrides,
  };
}

export function caseSummaryFixture(overrides: Partial<CaseSummary> = {}): CaseSummary {
  const {
    steps: _steps,
    links: _links,
    gaps: _gaps,
    graph: _graph,
    events: _events,
    ...summary
  } = caseFixture();
  return { ...summary, ...overrides };
}

export function casesPageFixture(overrides: Partial<CasesPage> = {}): CasesPage {
  const cases = overrides.cases ?? [caseSummaryFixture()];
  return {
    cases,
    total: cases.length,
    no_work_total: 0,
    next_cursor: "",
    stage: "worked",
    changed_since: 0,
    ...overrides,
  };
}

/** An attempt that waits for the operator since a given time. */
export function waitingAttempt(id: string, since: string, sessionId: string): Attempt {
  return attemptFixture({
    id,
    status: "waiting",
    ended_at: undefined,
    waiting_on: "operator",
    waiting_for: { kind: "permission", since, title: `Allow the change of ${id}` },
    session: { accessible: true, session_id: sessionId, workspace_id: "workspace-1" },
  });
}

export function quietGroupFixture(overrides: Partial<QuietGroup> = {}): QuietGroup {
  return {
    id: "grp-nothing",
    agent_instance_id: "inst-1",
    agent_name: "triage",
    reason: "nothing_found",
    evidence: "recorded",
    count: 3,
    first_at: "2026-03-10T08:00:00Z",
    last_at: "2026-03-10T11:00:00Z",
    sources: [{ source_id: "issues", items: 0 }],
    ...overrides,
  };
}

/** A day with one failed source and one quiet group. */
export function quietReadFixture(overrides: Partial<QuietRead> = {}): QuietRead {
  const error = { code: "source_timeout", detail: "The alarm API timed out" };
  return {
    agents: [
      {
        agent_instance_id: "inst-1",
        agent_name: "triage",
        workspace_id: "",
        profile_name: "default",
        state: "active",
        checks_enabled: true,
      },
    ],
    groups: [
      quietGroupFixture(),
      quietGroupFixture({
        id: "grp-failed",
        reason: "source_failed",
        count: 2,
        sources: [{ source_id: "alarms", items: 0, error }],
      }),
    ],
    source_failures: [
      {
        agent_instance_id: "inst-1",
        agent_name: "triage",
        source_id: "alarms",
        count: 3,
        called_model_count: 1,
        first_at: "2026-03-10T08:00:00Z",
        last_at: "2026-03-10T11:00:00Z",
        error,
      },
    ],
    history_from: "2026-03-01T00:00:00Z",
    recorded_total: 6,
    called_model_total: 1,
    unknown_total: 0,
    ...overrides,
  };
}

export function caseEventFixture(overrides: Partial<CaseEvent> = {}): CaseEvent {
  return {
    id: "event-1",
    kind: "delegated",
    at: "2026-03-10T10:00:00Z",
    attempt_id: "attempt-1",
    step_id: "step-agent",
    summary: "Look at the failing job",
    evidence: "recorded",
    ...overrides,
  };
}

export function eventsPageFixture(overrides: Partial<EventsPage> = {}): EventsPage {
  const events = overrides.events ?? [caseEventFixture()];
  return {
    events,
    total: events.length,
    total_unfiltered: events.length,
    next_cursor: "",
    ...overrides,
  };
}
