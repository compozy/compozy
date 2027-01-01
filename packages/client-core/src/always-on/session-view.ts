import type { components } from "@compozy/client";

import type { AgentAvatarState } from "../identity";

type SessionPayload = components["schemas"]["SessionPayload"];

export type SessionInstanceSummaryPayload = NonNullable<SessionPayload["instance_summary"]>;

export type AlwaysOnLineTone = "accent" | "warning" | "danger" | "subtle";

/** What the status line of an always-on agent says. Each app writes it in its own words. */
export type AlwaysOnLine = { tone: AlwaysOnLineTone } & (
  | {
      id:
        | "archived"
        | "paused-budget"
        | "paused-failures"
        | "paused-review"
        | "paused-unavailable"
        | "paused"
        | "incomplete-read"
        | "checking"
        | "working"
        | "checks-on"
        | "quiet";
    }
  | { id: "needs-you" | "skill-reviews" | "failed-checks" | "watches"; count: number }
  | { id: "next-check"; check: NextCheck }
);

/** A check in the future. On another day, its words name the weekday. */
export interface NextCheck {
  at: Date;
  sameDay: boolean;
}

export interface AlwaysOnRowSummary {
  avatarState: AgentAvatarState;
  attentionCount: number;
  line: AlwaysOnLine;
  paused: boolean;
  archived: boolean;
}

const ATTENTION_PAUSE_REASONS = new Set([
  "daily_budget",
  "daily_budget_recovery",
  "fatigue",
  "unattended",
  "definition_missing",
  "definition_not_always_on",
]);

/** True when a catalog session represents an authorized always-on agent main session. */
export function isAlwaysOnSession(
  session: Pick<SessionPayload, "instance_summary">
): session is Pick<SessionPayload, "instance_summary"> & {
  instance_summary: SessionInstanceSummaryPayload;
} {
  return session.instance_summary != null;
}

/** True when an always-on main session belongs to an archived instance or archived row. */
export function isArchivedAlwaysOnSession(
  session: Pick<SessionPayload, "archived_at" | "instance_summary">
): boolean {
  return Boolean(
    session.instance_summary &&
    (session.archived_at !== null || session.instance_summary.state === "archived")
  );
}

/** Resolves the instance id + concrete profile needed by `/api/agent-instances/{id}/*` routes. */
export function alwaysOnInstanceRef(
  session: Pick<SessionPayload, "instance_id" | "instance_summary" | "profile_name">
): { id: string; profile_name: string } | null {
  const id = session.instance_summary?.instance_id ?? session.instance_id;
  if (!id) return null;
  return { id, profile_name: session.profile_name };
}

/** The agent paused because it used its daily budget. */
export function isBudgetPause(summary: SessionInstanceSummaryPayload): boolean {
  return (
    summary.daily_budget_exceeded ||
    summary.pause_reason === "daily_budget" ||
    summary.pause_reason === "daily_budget_recovery"
  );
}

/** The agent paused by itself, and the person must decide. */
export function isAttentionPause(summary: SessionInstanceSummaryPayload): boolean {
  return (
    summary.state === "paused" &&
    (isBudgetPause(summary) || ATTENTION_PAUSE_REASONS.has(summary.pause_reason))
  );
}

type WaitingAsks = Pick<SessionPayload, "pending_interactions" | "pending_credential_count">;
type AlwaysOnSessionFields = keyof WaitingAsks | "archived_at" | "badge" | "board_column";

/** Questions, permissions and passwords that wait for the person. */
function pendingAskCount(session: WaitingAsks): number {
  return (session.pending_interactions?.length ?? 0) + (session.pending_credential_count ?? 0);
}

/** Total actionable attention items for the compact end-slot pill / Kanban badge. */
export function alwaysOnAttentionCount(
  session: WaitingAsks,
  summary: SessionInstanceSummaryPayload
): number {
  return (
    summary.pending_proposals_count +
    summary.pending_skill_reviews_count +
    summary.unread_failures_count +
    pendingAskCount(session)
  );
}

export function alwaysOnNextCheck(
  iso: string | null | undefined,
  now = new Date()
): NextCheck | null {
  if (!iso) return null;
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return null;
  const sameDay =
    at.getFullYear() === now.getFullYear() &&
    at.getMonth() === now.getMonth() &&
    at.getDate() === now.getDate();
  return { at, sameDay };
}

export function alwaysOnAvatarState(
  session: Pick<SessionPayload, AlwaysOnSessionFields>,
  summary: SessionInstanceSummaryPayload
): AgentAvatarState {
  if (session.archived_at !== null || summary.state === "archived") return "paused";
  if (isAttentionPause(summary)) return "needs-you";
  if (summary.state === "paused") return "paused";
  const pendingProposalsOrReviews =
    summary.pending_proposals_count > 0 ||
    summary.pending_skill_reviews_count > 0 ||
    pendingAskCount(session) > 0;
  if (pendingProposalsOrReviews) return "needs-you";
  if (session.badge === "failed" || summary.unread_failures_count > 0) return "failed";
  if (session.board_column === "needs_you" || session.badge === "needs-attention") {
    return "needs-you";
  }
  if (session.board_column === "working" || session.badge === "running") return "working";
  return "idle";
}

export function alwaysOnLine(
  session: Pick<SessionPayload, AlwaysOnSessionFields>,
  summary: SessionInstanceSummaryPayload,
  now?: Date
): AlwaysOnLine {
  if (session.archived_at !== null || summary.state === "archived") {
    return { id: "archived", tone: "subtle" };
  }
  if (isBudgetPause(summary)) return { id: "paused-budget", tone: "warning" };
  if (isAttentionPause(summary)) {
    if (summary.pause_reason === "fatigue") return { id: "paused-failures", tone: "warning" };
    if (summary.pause_reason === "unattended") return { id: "paused-review", tone: "warning" };
    return { id: "paused-unavailable", tone: "warning" };
  }
  if (summary.pending_proposals_count > 0) {
    return { id: "needs-you", count: summary.pending_proposals_count, tone: "warning" };
  }
  if (summary.pending_skill_reviews_count > 0) {
    return { id: "skill-reviews", count: summary.pending_skill_reviews_count, tone: "warning" };
  }
  const pendingAsks = pendingAskCount(session);
  if (pendingAsks > 0) return { id: "needs-you", count: pendingAsks, tone: "warning" };
  if (summary.last_check_status === "incomplete_read") {
    return { id: "incomplete-read", tone: "warning" };
  }
  if (summary.unread_failures_count > 0 || session.badge === "failed") {
    const count = Math.max(1, summary.unread_failures_count);
    return { id: "failed-checks", count, tone: "danger" };
  }
  if (summary.state === "paused") return { id: "paused", tone: "subtle" };
  if (session.board_column === "working" || session.badge === "running") {
    const id = summary.last_check_status === "running" ? "checking" : "working";
    return { id, tone: "accent" };
  }
  const check = alwaysOnNextCheck(summary.next_wake_at, now);
  if (check) return { id: "next-check", check, tone: "subtle" };
  if (summary.active_schedules_count > 0) {
    return { id: "watches", count: summary.active_schedules_count, tone: "subtle" };
  }
  return { id: summary.checks_enabled ? "checks-on" : "quiet", tone: "subtle" };
}

/** Everything that a row says about an always-on agent, without words. */
export function alwaysOnRowSummary(
  session: Pick<SessionPayload, AlwaysOnSessionFields>,
  summary: SessionInstanceSummaryPayload,
  now?: Date
): AlwaysOnRowSummary {
  const archived = session.archived_at !== null || summary.state === "archived";
  return {
    avatarState: alwaysOnAvatarState(session, summary),
    attentionCount: archived ? 0 : alwaysOnAttentionCount(session, summary),
    line: alwaysOnLine(session, summary, now),
    paused: summary.state === "paused",
    archived,
  };
}
