/** Deterministic reads over one `Case`: the path, its collapsed groups and every link end. */
import type { CountedStatus } from "./labels";
import type { Attempt, AttemptStatus, Case, Evidence, Gap, Link, Signal, Step } from "./model";

export interface GroupRow {
  step: Step;
  attempt: Attempt;
}

export interface OutcomeCount {
  status: CountedStatus;
  count: number;
}

export interface PathStop {
  step: Step;
  attempt: Attempt | null;
  /** The entry of this step: what first brought its session into the case. */
  inbound: Link | null;
  /** Loaded attempts of the collapsed group. `total` also counts the ones that are not loaded. */
  group: GroupRow[];
  total: number;
}

/** Worst first, in the order of BR-06. "Needs you" always has its own count beside the worst one. */
const SEVERITY: readonly AttemptStatus[] = [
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

/** A refusal that the agent stated ranks as a failure. */
export const rankOf = (attempt: Attempt): AttemptStatus =>
  attempt.stated?.kind === "rejected" ? "failed" : attempt.status;

/** The read names no agent for work that the reader cannot open. */
export const isDeniedStep = ({ accessible }: Pick<Step, "accessible">) => accessible === false;

const byStart = (a: GroupRow, b: GroupRow) =>
  (a.attempt.started_at ?? "").localeCompare(b.attempt.started_at ?? "");

export function allRows(data: Case): GroupRow[] {
  return data.steps
    .flatMap(step => step.attempts.map(attempt => ({ step, attempt })))
    .sort(byStart);
}

export function findRow(data: Case, attemptId: string | null | undefined): GroupRow | null {
  if (!attemptId) return null;
  for (const step of data.steps) {
    const attempt = step.attempts.find(item => item.id === attemptId);
    if (attempt) return { step, attempt };
  }
  return null;
}

/** The step that owns a link end: a step id, or the step of an attempt id. */
export function stepOf(data: Case, end: string): Step | null {
  return (
    data.steps.find(step => step.id === end || step.attempts.some(item => item.id === end)) ?? null
  );
}

const chosenOf = (step: Step) =>
  step.attempts.find(item => item.id === step.chosen_attempt_id) ?? null;

/** Every outcome behind a stop with its count, worst first. Nothing is left out of the sum. */
export function outcomesOf(
  steps: readonly Pick<Step, "status_totals" | "waiting_operator">[],
  except: Attempt | null
): OutcomeCount[] {
  const asking =
    steps.reduce((sum, step) => sum + step.waiting_operator, 0) -
    (except?.waiting_on === "operator" ? 1 : 0);
  const counts = SEVERITY.flatMap((status): OutcomeCount[] => {
    const all = steps.reduce((sum, step) => sum + (step.status_totals[status] ?? 0), 0);
    const own = except && rankOf(except) === status ? 1 : 0;
    const count = all - own - (status === "waiting" ? asking : 0);
    return count > 0 ? [{ status, count }] : [];
  });
  return asking > 0 ? [{ status: "needs_you", count: asking }, ...counts] : counts;
}

const attachedTo = (data: Case, step: Step) =>
  data.steps.filter(item => item.attached_to === step.id);

export const stopOutcomes = (data: Case, stop: PathStop) =>
  outcomesOf([stop.step, ...attachedTo(data, stop.step)], stop.attempt);

/** Outcomes that a reader must not miss on a closed group. */
export const badOutcomes = (outcomes: readonly OutcomeCount[]) =>
  outcomes.filter(item => item.status !== "completed" && item.status !== "running");

export function pathStops(data: Case): PathStop[] {
  return data.main_path.flatMap(id => {
    const step = data.steps.find(item => item.id === id);
    if (!step) return [];
    const attempt = chosenOf(step);
    const extra = attachedTo(data, step);
    const group = [
      ...step.attempts.flatMap(item => (item === attempt ? [] : [{ step, attempt: item }])),
      ...extra.flatMap(item => item.attempts.map(row => ({ step: item, attempt: row }))),
    ].sort(byStart);
    const total =
      step.attempts_total -
      (attempt ? 1 : 0) +
      extra.reduce((sum, item) => sum + item.attempts_total, 0);
    return [{ step, attempt, inbound: entryOf(data, step, attempt), group, total }];
  });
}

/** Steps with no known place on the path (BR-07). */
export const unlinkedSteps = (data: Case) =>
  data.steps.filter(
    step =>
      step.kind === "agent" &&
      !step.on_main_path &&
      step.attached_to === null &&
      step.period === undefined
  );

export const periodSteps = (data: Case, index: number) =>
  data.steps.filter(step => step.period === index);

/** A later message to the same session is a resume. It never replaces the entry (BR-02, rule 3). */
function entryOf(data: Case, step: Step, attempt: Attempt | null): Link | null {
  const inbound = data.links.filter(
    link =>
      stepOf(data, link.to)?.id === step.id &&
      stepOf(data, link.from)?.id !== step.id &&
      (link.kind !== "returned" || step.kind === "outcome")
  );
  const relation = attempt?.relation;
  const entry = relation?.kind === "resumed" ? relation.to : attempt?.id;
  const own = inbound.find(link => link.to === entry);
  return own ?? inbound[0] ?? null;
}

/** The reply that made the caller ask again. It stays readable on a closed group. */
export function repliesAskedAgain(stop: PathStop): GroupRow[] {
  const followed = new Set(
    stop.step.attempts.flatMap(item =>
      item.relation?.kind === "again" || item.relation?.kind === "retry" ? [item.relation.to] : []
    )
  );
  return stop.group.filter(row => followed.has(row.attempt.id) && row.attempt.returned);
}

export function inboundLinks(data: Case, attemptId: string): Link[] {
  return data.links.filter(link => link.to === attemptId && link.kind !== "returned");
}

/** The signals that one attempt handles. In a batch the match is a rule, not a record. */
export function signalsOf(data: Case, attempt: Attempt): Signal[] {
  const keys = new Set(attempt.signal_keys);
  return data.origin.signals.filter(signal => keys.has(signal.key));
}

export const gapsFor = (data: Case, attemptId: string): Gap[] =>
  data.gaps.filter(gap => gap.between?.[1] === attemptId);

export interface Resume {
  /** Time between the two turns of the same session. */
  pausedMs: number;
  /** Who sent the message that continued it. It can be a session outside the case. */
  sender: string | null;
}

export function resumeOf(data: Case, attempt: Attempt): Resume | null {
  if (attempt.relation?.kind !== "resumed" || !attempt.started_at) return null;
  const before = findRow(data, attempt.relation.to)?.attempt.ended_at;
  if (!before) return null;
  const message = data.links.find(link => link.to === attempt.id && link.kind === "prompted");
  const sender = message ? (message.sender?.title ?? stepOf(data, message.from)?.label) : null;
  return {
    pausedMs: Date.parse(attempt.started_at) - Date.parse(before),
    sender: sender ?? null,
  };
}

/** Attempts whose start has a missing record. They draw a loose end, never a line to a caller. */
export function looseEnds(data: Case): { attemptId: string; at?: string }[] {
  const lost = data.links.filter(link => link.evidence === "unknown");
  const gaps = data.gaps.filter(
    gap => gap.kind === "link_missing" || gap.kind === "creator_missing"
  );
  return [
    ...lost.map(link => ({ attemptId: link.to, at: link.at })),
    ...gaps.flatMap(gap => (gap.between ? [{ attemptId: gap.between[1], at: gap.at }] : [])),
  ];
}

/** The weakest evidence behind the start of an attempt. */
export function startEvidence(data: Case, attempt: Attempt): Evidence {
  const links = inboundLinks(data, attempt.id);
  if (links.length === 0 && attempt.relation?.kind !== "resumed") return "unknown";
  if (links.some(link => link.evidence === "unknown")) return "unknown";
  return links.some(link => link.evidence === "derived") ? "derived" : "recorded";
}

const LIVE: readonly AttemptStatus[] = ["queued", "running", "waiting"];

/** Agents with live work, without the one that `last_agent` names. A role counts as an agent of its own. */
export function otherLiveAgents(data: Case): { live: boolean; others: number } {
  const key = ({ agent_name, role }: Pick<Step, "agent_name" | "role">) =>
    `${agent_name}/${role ?? ""}`;
  const working = new Set(
    data.steps.flatMap(step =>
      LIVE.some(status => (step.status_totals[status] ?? 0) > 0) ? [key(step)] : []
    )
  );
  const live = working.size > 0;
  if (data.last_agent) working.delete(key(data.last_agent));
  return { live, others: working.size };
}
