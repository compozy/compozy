/** Deterministic reads over one `Case`: the path, its collapsed groups and every link end. */
import type { Attempt, AttemptStatus, Case, Evidence, Gap, Link, Signal, Step } from "./model";

export interface GroupRow {
  step: Step;
  attempt: Attempt;
}

export interface PathStop {
  step: Step;
  attempt: Attempt | null;
  /** How the work reached this stop from the one before it. */
  inbound: Link | null;
  /** Everything else that happened at this stop, collapsed by default. */
  group: GroupRow[];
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

/** Every outcome in a group with its count, worst first. Nothing is left out of the sum. */
export function outcomesOf(rows: readonly GroupRow[]): { status: AttemptStatus; count: number }[] {
  return SEVERITY.map(status => ({
    status,
    count: rows.filter(row => row.attempt.status === status).length,
  })).filter(item => item.count > 0);
}

export function allRows(data: Case): GroupRow[] {
  return data.steps
    .flatMap(step => step.attempts.map(attempt => ({ step, attempt })))
    .sort((a, b) => (a.attempt.started_at ?? "").localeCompare(b.attempt.started_at ?? ""));
}

export function findRow(data: Case, attemptId: string | null): GroupRow | null {
  return allRows(data).find(row => row.attempt.id === attemptId) ?? null;
}

/** The step id that owns a link end: a step id, or the step of an attempt id. */
export function stepOf(data: Case, end: string): string | null {
  return (
    data.steps.find(step => step.id === end || step.attempts.some(item => item.id === end))?.id ??
    null
  );
}

function chosen(step: Step): Attempt | null {
  return step.attempts.find(item => item.id === step.chosen_attempt_id) ?? null;
}

export function pathStops(data: Case): PathStop[] {
  const path = data.main_path
    .map(id => data.steps.find(step => step.id === id))
    .filter(step => step !== undefined);
  const rows = allRows(data);
  return path.map((step, index) => {
    const previous = path[index - 1];
    const attempt = chosen(step);
    return {
      step,
      attempt,
      inbound: previous ? pathLink(data, previous, step) : null,
      group: rows.filter(
        row =>
          (row.step.id === step.id && row.attempt.id !== step.chosen_attempt_id) ||
          row.step.attached_to === step.id
      ),
    };
  });
}

/** The first link that brought work to `to`; a path step may be fed by an earlier step. */
function pathLink(data: Case, from: Step, to: Step): Link | null {
  const inbound = data.links.filter(
    link =>
      link.kind !== "returned" &&
      link.kind !== "resumed" &&
      stepOf(data, link.to) === to.id &&
      stepOf(data, link.from) !== to.id
  );
  const direct = inbound.find(link => stepOf(data, link.from) === from.id);
  const outcome = data.links.find(link => link.to === to.id && stepOf(data, link.from) === from.id);
  return direct ?? inbound[0] ?? outcome ?? null;
}

/** Links that explain how one attempt started. A gap shows as an `unknown` link. */
export function inboundLinks(data: Case, attemptId: string): Link[] {
  return data.links.filter(link => link.to === attemptId && link.kind !== "returned");
}

/** The signals that one attempt handles. In a batch the match is a rule, not a record. */
export function signalsOf(data: Case, attempt: Attempt): Signal[] {
  const keys = new Set(attempt.signal_keys);
  return data.origin.signals.filter(signal => keys.has(signal.key));
}

export function gapFor(data: Case, attemptId: string): Gap | null {
  return data.gaps.find(gap => gap.between?.[1] === attemptId) ?? null;
}

export interface Resume {
  /** Idle time between the two turns of the same session. */
  pausedMs: number;
  /** Who sent the message that resumed it, when a record says so. */
  by: Step | null;
}

/** How a session that stopped came back: how long it waited and who sent the message. */
export function resumeOf(data: Case, attemptId: string): Resume | null {
  const inbound = data.links.filter(link => link.to === attemptId);
  const resume = inbound.find(link => link.kind === "resumed");
  const before = resume ? findRow(data, resume.from)?.attempt.ended_at : undefined;
  const after = findRow(data, attemptId)?.attempt.started_at;
  if (!before || !after) return null;
  const prompt = inbound.find(link => link.kind === "prompted" && link.evidence === "recorded");
  return {
    pausedMs: Date.parse(after) - Date.parse(before),
    by: prompt ? (findRow(data, prompt.from)?.step ?? null) : null,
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
export function startEvidence(data: Case, attemptId: string): Evidence {
  if (looseEnds(data).some(end => end.attemptId === attemptId)) return "unknown";
  const links = inboundLinks(data, attemptId).filter(link => link.kind !== "retried");
  return links.some(link => link.evidence === "derived") ? "derived" : "recorded";
}
