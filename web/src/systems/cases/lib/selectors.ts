/** Deterministic reads over one `Case`: the path, its collapsed groups and every link end. */
import type { AgentIdentityScope } from "@/systems/agent/lib/agent-identity-context";

import {
  attemptStatusOf,
  evidenceOf,
  type Attempt,
  type AttemptStatus,
  type Case,
  type CaseSummary,
  type CaseLink,
  type Evidence,
  type Gap,
  type Signal,
  type Step,
} from "../types";
import type { CountedStatus } from "./labels";

/** Where the agents of a case are defined. The list can show other projects and profiles. */
export function caseAgentScope({
  workspace_ids: [workspace],
  profile_name: profile,
}: Pick<CaseSummary, "workspace_ids" | "profile_name">): AgentIdentityScope {
  return { ...(workspace ? { workspace } : {}), ...(profile ? { profile } : {}) };
}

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
  inbound: CaseLink | null;
  /** Loaded attempts of the collapsed group. `total` also counts the ones that are not loaded. */
  group: GroupRow[];
  total: number;
}

/** Worst first, in the order of BR-06. "Needs you" always has its own count beside the worst one. */
export const SEVERITY: readonly AttemptStatus[] = [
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
  attempt.stated?.kind === "rejected" ? "failed" : attemptStatusOf(attempt.status);

export const markOf = (attempt: Attempt): CountedStatus =>
  attempt.waiting_on === "operator" ? "needs_you" : rankOf(attempt);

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

/** The attempt of one session. A session can serve several steps; the latest one wins. */
export function rowOfSession(data: Case, sessionId: string): GroupRow | null {
  const rows = allRows(data).filter(row => row.attempt.session?.session_id === sessionId);
  return rows[rows.length - 1] ?? null;
}

/** The step that owns a link end: a step id, or the step of an attempt id. */
export function stepOf(data: Case, end: string): Step | null {
  return (
    data.steps.find(step => step.id === end || step.attempts.some(item => item.id === end)) ?? null
  );
}

const chosenOf = (step: Step) =>
  step.attempts.find(item => item.id === step.chosen_attempt_id) ?? null;

const total = (steps: readonly Pick<Step, "status_totals">[], status: string) =>
  steps.reduce((sum, step) => sum + (step.status_totals[status] ?? 0), 0);

/** Every outcome behind a stop with its count, worst first, from the server totals of its steps. */
export function outcomesOf(
  steps: readonly Pick<Step, "status_totals" | "waiting_operator">[],
  except: Attempt | null
): OutcomeCount[] {
  const asking =
    steps.reduce((sum, step) => sum + step.waiting_operator, 0) -
    (except?.waiting_on === "operator" ? 1 : 0);
  const counts = SEVERITY.flatMap((status): OutcomeCount[] => {
    const own = except && rankOf(except) === status ? 1 : 0;
    const count = total(steps, status) - own - (status === "waiting" ? asking : 0);
    return count > 0 ? [{ status, count }] : [];
  });
  return asking > 0 ? [{ status: "needs_you", count: asking }, ...counts] : counts;
}

const attachedTo = (data: Case, step: Step) =>
  data.steps.filter(item => item.attached_to === step.id);

/** The steps whose attempts a stop's group holds. */
export const stopSteps = (data: Case, step: Step) => [step, ...attachedTo(data, step)];

export const stopOutcomes = (data: Case, stop: PathStop) =>
  outcomesOf(stopSteps(data, stop.step), stop.attempt);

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
    const count =
      step.attempts_total -
      (attempt ? 1 : 0) +
      extra.reduce((sum, item) => sum + item.attempts_total, 0);
    return [{ step, attempt, inbound: entryOf(data, step, attempt), group, total: count }];
  });
}

/**
 * The period of a step. The read omits period 0, so a case with several periods reads a missing
 * value as 0. A case with one period has no period on its steps.
 */
const periodOf = (data: Case, step: Step) =>
  (data.periods?.length ?? 0) > 1 ? (step.period ?? 0) : undefined;

/** The period that the path shows: the latest one. */
const latestPeriod = (data: Case) =>
  (data.periods ?? []).reduce<number | undefined>(
    (latest, period) => (latest === undefined || period.index > latest ? period.index : latest),
    undefined
  );

/** A step of an earlier period. Its attempts fold into that period's group (BR-04). */
export function earlierPeriodOf(data: Case, step: Step): number | undefined {
  const period = periodOf(data, step);
  return period !== undefined && period !== latestPeriod(data) ? period : undefined;
}

/** Steps with no known place on the path (BR-07). */
export const unlinkedSteps = (data: Case) =>
  data.steps.filter(
    step =>
      step.kind === "agent" &&
      !step.on_main_path &&
      step.attached_to === null &&
      earlierPeriodOf(data, step) === undefined
  );

export const periodSteps = (data: Case, index: number) =>
  data.steps.filter(step => !step.on_main_path && earlierPeriodOf(data, step) === index);

/** A later message to the same session is a resume. It never replaces the entry (BR-02, rule 3). */
function entryOf(data: Case, step: Step, attempt: Attempt | null): CaseLink | null {
  const inbound = data.links.filter(
    link =>
      stepOf(data, link.to)?.id === step.id &&
      stepOf(data, link.from)?.id !== step.id &&
      (link.kind !== "returned" || step.kind === "outcome")
  );
  // A session can resume several times. Its entry is at the start of that chain.
  const attempts = new Map(step.attempts.map(item => [item.id, item]));
  let current = attempt;
  let entry = attempt?.id;
  while (current?.relation?.kind === "resumed") {
    const prior: string = current.relation.to;
    entry = prior;
    current = attempts.get(prior) ?? null;
  }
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

export function inboundLinks(data: Case, attemptId: string): CaseLink[] {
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
}

export function resumeOf(data: Case, attempt: Attempt): Resume | null {
  if (attempt.relation?.kind !== "resumed" || !attempt.started_at) return null;
  const before = findRow(data, attempt.relation.to)?.attempt.ended_at;
  if (!before) return null;
  return { pausedMs: Date.parse(attempt.started_at) - Date.parse(before) };
}

/** The weakest evidence behind the start of an attempt. */
export function startEvidence(data: Case, attempt: Attempt): Evidence {
  const links = inboundLinks(data, attempt.id);
  if (links.length === 0 && attempt.relation?.kind !== "resumed") return "unknown";
  const all = links.map(link => evidenceOf(link.evidence));
  if (all.includes("unknown")) return "unknown";
  return all.includes("derived") ? "derived" : "recorded";
}

const LIVE: readonly AttemptStatus[] = ["queued", "running", "waiting"];

/** Agents with live work, without the one that `last_agent` names. A role counts as an agent of its own. */
export function otherLiveAgents(data: Case): { live: boolean; others: number } {
  const key = ({ agent_name, role }: { agent_name?: string; role?: string }) =>
    `${agent_name ?? ""}/${role ?? ""}`;
  const working = new Set(
    data.steps.flatMap(step =>
      LIVE.some(status => (step.status_totals[status] ?? 0) > 0) ? [key(step)] : []
    )
  );
  const live = working.size > 0;
  if (data.last_agent) working.delete(key(data.last_agent));
  return { live, others: working.size };
}
