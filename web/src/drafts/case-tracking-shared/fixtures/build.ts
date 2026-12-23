/**
 * Builds a synthetic `Case` from its attempts. Links, events, counts and idle spans come from the
 * same facts, as the read model derives them, so no fixture can contradict itself.
 */
import type {
  Attempt,
  AttemptRelation,
  AttemptStatus,
  Case,
  CaseEvent,
  CaseOutcome,
  Evidence,
  Link,
  LinkKind,
  RelationKind,
  SessionRef,
  Signal,
  Step,
} from "../model";
import { graphOf } from "./graph";

const WORKSPACE = "ws_demo";
const IDLE_AFTER_MS = 15 * 60_000;
export const PAGE_SIZE = 20;

/** A clock on the day of the case, or a full ISO time. */
type Clock = string;

export interface Cause {
  /** `null`: no record names the caller. */
  from: string | null;
  kind: LinkKind;
  evidence: Evidence;
  source_field?: string;
  rule?: string;
  sender?: Link["sender"];
}

export interface AttemptSeed extends Partial<Omit<Attempt, "step_id" | "session" | "status">> {
  id: string;
  title: string;
  status: AttemptStatus;
  /** Session id suffix. `null`: the session was deleted. Default: a session of its own. */
  session?: string | null;
  denied?: boolean;
  cause?: Cause;
  /** The attempt ends with a proposal, not with a reply. */
  proposes?: boolean;
}

export interface StepSeed extends Partial<Omit<Step, "attempts">> {
  id: string;
  label: string;
  agent: string;
  attempts: AttemptSeed[];
}

export interface CaseSeed extends Pick<Case, "id" | "title" | "state" | "origin" | "main_path"> {
  day: string;
  opened: Clock;
  updated: Clock;
  closed?: Clock;
  steps: StepSeed[];
  outcome?: CaseOutcome;
  /** Fields that a server read states and a fixture cannot compute from one page. */
  extra?: Partial<Case>;
}

const recorded = (from: string, kind: LinkKind, source_field: string): Cause => ({
  from,
  kind,
  evidence: "recorded",
  source_field,
});

export const collected = () => recorded("origin", "collected", "agent_instance_reports.payload");
export const picked = (from: string) =>
  recorded(from, "picked", "agent_instance_proposal_picks.queue_entry_id");
export const askedBy = (from: string) =>
  recorded(from, "delegated", "session_subagents.parent_turn_id");
export const messageFrom = (from: string) =>
  recorded(from, "prompted", "session_prompt_admissions.origin_json");
export const outsideMessage = (sender: NonNullable<Link["sender"]>): Cause => ({
  ...recorded(sender.title, "prompted", "session_prompt_admissions.origin_json"),
  sender,
});
export const noCaller = (): Cause => ({ from: null, kind: "delegated", evidence: "unknown" });

const RULE: Record<RelationKind, string | undefined> = {
  retry: "follows_failed_attempt",
  again: "follows_completed_attempt",
  separate: "overlaps_earlier",
  resumed: undefined,
};

export function after(to: string, kind: RelationKind): AttemptRelation {
  const rule = RULE[kind];
  return { kind, to, evidence: rule ? "derived" : "recorded", rule };
}

export function signal(
  key: string,
  title: string,
  seen: string,
  rest: Partial<Signal> = {}
): Signal {
  return {
    key,
    title,
    url: `https://signals.example.com/${encodeURIComponent(key)}`,
    first_seen_at: seen,
    last_seen_at: seen,
    ...rest,
  };
}

export function source(label: string, signals: Signal[], rest: Partial<Case["origin"]> = {}) {
  const source_id = label.toLowerCase().replaceAll(" ", "-");
  return {
    kind: "heartbeat_source",
    source_id,
    label,
    accessible: true,
    source_ref: `script:${source_id}`,
    agent_instance_id: "agi_demo",
    signals,
    ...rest,
  } satisfies Case["origin"];
}

export function pullRequest(
  number: number,
  state: "draft" | "open" | "merged" | "closed" | "unknown",
  at: string,
  attempt_id: string
): CaseOutcome {
  return {
    kind: "pull_request",
    artifact: { ref: `#${number}`, state },
    url: `https://code.example.com/demo/pull/${number}`,
    at,
    attempt_id,
    stated_by: "forge",
    evidence: "derived",
  };
}

const time = (day: string, clock: Clock) => (clock.includes("T") ? clock : `${day}T${clock}Z`);

/** A stated refusal ranks as a failure; without the statement it stays a completed attempt. */
const rank = (attempt: Pick<Attempt, "status" | "stated">): AttemptStatus =>
  attempt.stated?.kind === "rejected" ? "failed" : attempt.status;

const WORST: readonly AttemptStatus[] = [
  "failed",
  "stalled",
  "interrupted",
  "unknown",
  "canceled",
  "waiting",
  "running",
  "queued",
  "completed",
];

function sessionOf(seed: AttemptSeed, agent: string): SessionRef | null {
  if (seed.session === null) return null;
  return {
    session_id: `ses_demo_${seed.session ?? seed.id}`,
    workspace_id: WORKSPACE,
    title: seed.denied ? "" : seed.title,
    agent_name: agent,
    accessible: !seed.denied,
  };
}

function toAttempt(seed: AttemptSeed, step: StepSeed, day: string): Attempt {
  const { session: _session, denied: _denied, cause: _cause, proposes: _proposes, ...rest } = seed;
  return {
    ...rest,
    step_id: step.id,
    session: sessionOf(seed, step.agent),
    started_at: seed.started_at ? time(day, seed.started_at) : undefined,
    ended_at: seed.ended_at ? time(day, seed.ended_at) : undefined,
  };
}

function relationCounts(attempts: readonly Attempt[]): Step["relation_counts"] {
  const counts: Partial<Record<RelationKind, number>> = {};
  for (const { relation } of attempts) {
    if (relation) counts[relation.kind] = (counts[relation.kind] ?? 0) + 1;
  }
  return counts;
}

function statusTotals(attempts: readonly Attempt[]): Step["status_totals"] {
  const totals: Step["status_totals"] = {};
  for (const attempt of attempts) totals[rank(attempt)] = (totals[rank(attempt)] ?? 0) + 1;
  return totals;
}

function toStep(seed: StepSeed, main: ReadonlySet<string>, day: string): Step {
  const { agent, attempts: seeds, ...rest } = seed;
  const attempts = seeds.map(item => toAttempt(item, seed, day));
  const ranks = new Set(attempts.map(rank));
  const paged = attempts.length > PAGE_SIZE;
  return {
    kind: "agent",
    agent_name: agent,
    on_main_path: main.has(seed.id),
    chosen_attempt_id: attempts.at(-1)?.id,
    attached_to: null,
    attempts_total: attempts.length,
    next_cursor: paged ? String(PAGE_SIZE) : undefined,
    relation_counts: relationCounts(attempts),
    worst_status: WORST.find(status => ranks.has(status)) ?? "unknown",
    status_totals: statusTotals(attempts),
    first_started_at: attempts[0]?.started_at,
    last_ended_at: attempts.every(item => item.ended_at)
      ? attempts
          .flatMap(item => item.ended_at ?? [])
          .toSorted()
          .at(-1)
      : undefined,
    ...rest,
    attempts,
  };
}

function pointStep(id: "origin" | "outcome", label: string, main: ReadonlySet<string>): Step {
  return {
    id,
    kind: id,
    label,
    on_main_path: main.has(id),
    attached_to: null,
    attempts: [],
    attempts_total: 0,
    status_totals: {},
    worst_status: "completed",
  };
}

function linksOf(seed: CaseSeed): Link[] {
  const links = seed.steps.flatMap(step =>
    step.attempts.flatMap((item): Link[] => {
      const { cause } = item;
      if (!cause?.from) return [];
      const start: Link = {
        ...cause,
        id: `l_${item.id}`,
        from: cause.from,
        to: item.id,
        at: item.started_at ? time(seed.day, item.started_at) : undefined,
      };
      if (!item.returned || !item.ended_at || cause.kind !== "delegated") return [start];
      return [
        start,
        {
          id: `l_${item.id}_reply`,
          from: item.id,
          to: cause.from,
          kind: "returned",
          evidence: "recorded",
          source_field: "session_subagents.result",
          at: time(seed.day, item.ended_at),
        },
      ];
    })
  );
  const { outcome } = seed;
  if (!outcome?.attempt_id) return links;
  const branch = outcome.kind === "pull_request";
  return [
    ...links,
    {
      id: "l_outcome",
      from: outcome.attempt_id,
      to: "outcome",
      kind: "returned",
      evidence: outcome.evidence,
      rule: branch ? "session_branch" : undefined,
      at: outcome.at,
    },
  ];
}

const START_EVENT: Partial<Record<LinkKind, CaseEvent["kind"]>> = {
  collected: "signal_collected",
  picked: "picked",
};

function startKind(item: AttemptSeed): CaseEvent["kind"] {
  if (item.relation?.kind === "retry") return "retried";
  if (item.relation?.kind === "resumed") return "resumed";
  return START_EVENT[item.cause?.kind ?? "delegated"] ?? "delegated";
}

const END_EVENT: Partial<Record<AttemptStatus, CaseEvent["kind"]>> = {
  failed: "failed",
  stalled: "stalled",
  completed: "returned",
};

function eventsOf(seed: CaseSeed, outcomes: readonly CaseOutcome[]): CaseEvent[] {
  const events = seed.steps.flatMap(step =>
    step.attempts.flatMap((item): CaseEvent[] => {
      const base = { step_id: step.id, attempt_id: item.id };
      const own: CaseEvent[] = [];
      if (item.started_at) {
        own.push({
          ...base,
          id: `e_${item.id}_start`,
          at: time(seed.day, item.started_at),
          kind: startKind(item),
          summary: item.asked,
          evidence: item.cause?.evidence ?? "recorded",
        });
      }
      const kind = item.proposes
        ? "proposed"
        : item.stated?.kind === "rejected"
          ? "rejected"
          : END_EVENT[item.status];
      if (item.ended_at && kind) {
        own.push({
          ...base,
          id: `e_${item.id}_end`,
          at: time(seed.day, item.ended_at),
          kind,
          summary: item.error?.detail ?? item.returned,
          stated_by: item.stated?.by,
          evidence: "recorded",
        });
      }
      if (item.waiting_on === "operator" && item.started_at) {
        own.push({
          ...base,
          id: `e_${item.id}_wait`,
          at: new Date(Date.parse(time(seed.day, item.started_at)) + 16 * 60_000).toISOString(),
          kind: "waiting_operator",
          summary: item.returned,
          evidence: "recorded",
        });
      }
      return own;
    })
  );
  const results = outcomes.flatMap((outcome, index): CaseEvent[] =>
    outcome.at
      ? [
          {
            id: `e_outcome_${index}`,
            at: outcome.at,
            kind: "outcome",
            step_id: "outcome",
            stated_by: outcome.stated_by,
            outcome,
            evidence: outcome.evidence,
          },
        ]
      : []
  );
  return [...events, ...results].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
}

const LIVE = new Set<AttemptStatus>(["queued", "running"]);

/** Spans with no recorded work. A missing end leaves the length of its span unknown. */
function idleOf(steps: readonly Step[], from: string, to: string): Case["idle"] {
  const spans = steps
    .flatMap(step => step.attempts)
    .flatMap(item => {
      if (!item.started_at) return [];
      const start = Date.parse(item.started_at);
      const live = LIVE.has(item.status);
      const end = item.ended_at ? Date.parse(item.ended_at) : live ? Date.parse(to) : start;
      return [{ start, end, known: Boolean(item.ended_at) || live || item.status === "waiting" }];
    })
    .sort((a, b) => a.start - b.start);
  const idle: NonNullable<Case["idle"]> = [];
  let edge = Date.parse(from);
  let known = true;
  const push = (start: number) => {
    if (start - edge <= IDLE_AFTER_MS) return;
    idle.push({
      from: new Date(edge).toISOString(),
      to: new Date(start).toISOString(),
      complete: known,
    });
    known = true;
  };
  for (const span of spans) {
    push(span.start);
    if (!span.known) known = false;
    edge = Math.max(edge, span.end);
  }
  push(Date.parse(to));
  return idle;
}

function countsOf(steps: readonly Step[], gaps: number): Case["counts"] {
  const attempts = steps.flatMap(step => step.attempts);
  const count = (test: (attempt: Attempt) => boolean) => attempts.filter(test).length;
  return {
    sessions: new Set(attempts.map(item => item.session?.session_id ?? item.id)).size,
    attempts: attempts.length,
    failures: count(item => rank(item) === "failed"),
    retries: count(item => item.relation?.kind === "retry"),
    stalls: count(item => item.status === "stalled"),
    waiting_operator: count(item => item.waiting_on === "operator"),
    gaps,
  };
}

/** Cuts a step to its first page, always with the attempt that the path shows. */
function firstPage(step: Step): Step {
  if (step.attempts.length <= PAGE_SIZE) return step;
  const chosen = step.attempts.find(item => item.id === step.chosen_attempt_id);
  const page = step.attempts.slice(0, PAGE_SIZE);
  return { ...step, attempts: chosen && !page.includes(chosen) ? [...page, chosen] : page };
}

export function buildCase(seed: CaseSeed): Case {
  const { day, extra = {} } = seed;
  const main = new Set(seed.main_path);
  const opened_at = time(day, seed.opened);
  const updated_at = time(day, seed.updated);
  const steps = seed.steps.map(step => toStep(step, main, day));
  const outcomes = [...(seed.outcome ? [seed.outcome] : []), ...(extra.other_outcomes ?? [])];
  const links = linksOf(seed);
  return {
    id: seed.id,
    case_key: seed.origin.signals[0]?.key ?? "",
    key_evidence: "signal_key",
    title: seed.title,
    state: seed.state,
    needs_operator: seed.state === "needs_operator",
    origin: seed.origin,
    workspace_ids: [WORKSPACE],
    opened_at,
    updated_at,
    closed_at: seed.closed ? time(day, seed.closed) : undefined,
    path_kind: seed.outcome ? "main" : seed.closed ? "last_tried" : "current",
    main_path: seed.main_path,
    outcome: seed.outcome,
    idle: idleOf(steps, opened_at, updated_at),
    counts: countsOf(steps, extra.gaps?.length ?? 0),
    links,
    graph: graphOf({
      steps,
      links,
      outcomes,
      main_path: seed.main_path,
      signals: seed.origin.signals.length,
      origin: seed.origin.label,
      rank,
      worst: WORST,
    }),
    events: eventsOf(seed, outcomes),
    gaps: [],
    ...extra,
    steps: [
      pointStep("origin", seed.origin.label, main),
      ...steps.map(firstPage),
      ...(main.has("outcome") ? [pointStep("outcome", "", main)] : []),
    ],
  };
}

/** Every attempt of each step, for the pages that the first read leaves out. */
export function attemptPages(seed: CaseSeed): Record<string, Attempt[]> {
  return Object.fromEntries(
    seed.steps.map(step => [step.id, step.attempts.map(item => toAttempt(item, step, seed.day))])
  );
}
