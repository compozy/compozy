/**
 * Every fixed word of the directions, in one place. Phase 3 moves the chosen direction to the
 * message catalog in every locale.
 */
import type { StateGlyphState } from "@compozy/ui";

import type {
  Attempt,
  AttemptStatus,
  Case,
  CaseEvent,
  CaseOutcome,
  CaseState,
  Evidence,
  LinkKind,
} from "./model";

/**
 * `mark` borrows an attempt mark where the case state must not look like a success: a merged pull
 * request delivers a change, it does not prove that the problem stopped.
 */
export const CASE_STATE: Record<
  CaseState,
  { label: string; glyph?: StateGlyphState; mark?: AttemptStatus }
> = {
  in_progress: { label: "In progress", glyph: "running" },
  needs_operator: { label: "Needs you", glyph: "attention" },
  stalled: { label: "Stuck", mark: "stalled" },
  delivered: { label: "Delivered", mark: "completed" },
  resolved: { label: "Resolved", glyph: "done" },
  no_action: { label: "No action needed", mark: "completed" },
  failed: { label: "Failed", glyph: "failed" },
  regressed: { label: "Came back", mark: "stalled" },
  settled: { label: "Ended, no result recorded", glyph: "idle" },
  unknown: { label: "Unknown", mark: "unknown" },
};

/** What the path proves: a result, live work, or only the last try (BR-02). */
export const PATH_TITLE: Record<Case["path_kind"], string> = {
  main: "Main path",
  current: "Current path",
  last_tried: "Last path tried",
};

export const STATED_BY: Record<CaseOutcome["stated_by"], string> = {
  agent: "Stated by an agent",
  operator: "Stated by you",
  forge: "Stated by the code host",
  origin: "Stated by the source of the signal",
};

export const ATTEMPT_GLYPH: Record<AttemptStatus, StateGlyphState> = {
  queued: "queued",
  running: "running",
  waiting: "attention",
  completed: "done",
  failed: "failed",
  canceled: "stopped",
  interrupted: "stopped",
  stalled: "failed",
  unknown: "idle",
};

const ATTEMPT_LABEL: Record<AttemptStatus, string> = {
  queued: "Queued",
  running: "Running",
  waiting: "Waiting",
  completed: "Done",
  failed: "Failed",
  canceled: "Canceled",
  interrupted: "Stopped",
  stalled: "Stuck",
  unknown: "Unknown",
};

const ERROR_LABEL: Record<string, string> = {
  task_rejected: "Rejected the task",
  provider_capacity: "No provider capacity",
};

export function attemptLabel(attempt: Attempt): string {
  if (attempt.status === "waiting" && attempt.waiting_on === "operator") return "Needs you";
  const code = attempt.error?.code;
  if (code && ERROR_LABEL[code]) return ERROR_LABEL[code];
  return ATTEMPT_LABEL[attempt.status];
}

/** Counted outcomes of a collapsed group: `2 failed`, `1 needs you`. */
export function outcomeCount(status: AttemptStatus, count: number): string {
  const total = count.toLocaleString("en");
  if (status === "waiting") return count === 1 ? `${total} needs you` : `${total} need you`;
  return `${total} ${ATTEMPT_LABEL[status].toLowerCase()}`;
}

export const EVIDENCE: Record<Evidence, { label: string; help: string }> = {
  recorded: { label: "Recorded", help: "CompozyOS stored this link." },
  derived: { label: "Derived", help: "A fixed rule found this link. No record confirms it." },
  unknown: { label: "Missing record", help: "The record is missing, deleted or expired." },
};

/** Whole sentences, so a translation can reorder both names. */
const LINK_TEXT: Record<LinkKind, (from: string, to: string) => string> = {
  collected: from => `Collected from ${from}`,
  proposed: from => `${from} proposed this`,
  picked: from => `Proposed by ${from}, then accepted`,
  queued: from => `${from} queued this`,
  delegated: (from, to) => `${from} asked ${to}`,
  prompted: (from, to) => `${from} sent a message to ${to}`,
  returned: from => `${from} replied`,
  retried: () => "Another attempt after the one that failed",
  resumed: () => "Same session, continued",
};

export const linkText = (kind: LinkKind, from: string, to: string) => LINK_TEXT[kind](from, to);

export const RULE_LABEL: Record<string, string> = {
  same_parent_later_turn: "Same Triage session, in a later turn",
  session_branch_pull_request: "Pull request on the branch of this session",
  same_caller_same_agent: "Same caller and same agent, after a failure",
};

export const EVENT_LABEL: Record<CaseEvent["kind"], string> = {
  signal_collected: "Signal found",
  proposed: "Proposed",
  picked: "Accepted",
  delegated: "Asked",
  returned: "Replied",
  failed: "Failed",
  retried: "Tried again",
  stalled: "Stuck",
  resumed: "Continued",
  waiting_operator: "Needs you",
  outcome: "Result",
};

export function plural(count: number, one: string, many: string): string {
  return `${count.toLocaleString("en")} ${count === 1 ? one : many}`;
}

const CLOCK = new Intl.DateTimeFormat("en", {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
  timeZone: "UTC",
});
const DAY = new Intl.DateTimeFormat("en", { day: "numeric", month: "short", timeZone: "UTC" });

export const clock = (iso: string) => CLOCK.format(new Date(iso));
export const day = (iso: string) => DAY.format(new Date(iso));

export function duration(ms: number): string {
  const minutes = Math.max(1, Math.round(ms / 60_000));
  if (minutes < 60) return `${minutes}m`;
  return `${Math.floor(minutes / 60)}h ${String(minutes % 60).padStart(2, "0")}m`;
}

export function attemptDuration(attempt: Attempt): string | null {
  if (!attempt.started_at || !attempt.ended_at) return null;
  return duration(Date.parse(attempt.ended_at) - Date.parse(attempt.started_at));
}
