import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type { AgentAvatarState, PillTone } from "@compozy/ui";

import type { AgentInstanceRef } from "@/systems/agent";

import type { SessionPayload } from "../types";
import { needsYouCountLabel } from "./session-needs-you-count";
import { pendingCredentialCount } from "./session-pending-interactions";

export type SessionInstanceSummaryPayload = NonNullable<SessionPayload["instance_summary"]>;

export type AlwaysOnLineTone = "accent" | "warning" | "danger" | "subtle";

export interface AlwaysOnRowSummaryView {
  avatarState: AgentAvatarState;
  attentionCount: number;
  line2Text: string;
  line2Tone: AlwaysOnLineTone;
  paused: boolean;
  archived: boolean;
}

export interface AlwaysOnBoardStatusView {
  label: string;
  tone: PillTone;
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
): AgentInstanceRef | null {
  const id = session.instance_summary?.instance_id ?? session.instance_id;
  if (!id) return null;
  return { id, profile_name: session.profile_name };
}

function isBudgetPause(summary: SessionInstanceSummaryPayload): boolean {
  return (
    summary.daily_budget_exceeded ||
    summary.pause_reason === "daily_budget" ||
    summary.pause_reason === "daily_budget_recovery"
  );
}

function isAttentionPause(summary: SessionInstanceSummaryPayload): boolean {
  return (
    summary.state === "paused" &&
    (isBudgetPause(summary) || ATTENTION_PAUSE_REASONS.has(summary.pause_reason))
  );
}

type WaitingAsks = Pick<SessionPayload, "pending_interactions" | "pending_credential_count">;
type AlwaysOnSessionFields = keyof WaitingAsks | "archived_at" | "badge" | "board_column";

/** Questions, permissions and passwords that wait for the person. */
function pendingAskCount(session: WaitingAsks): number {
  return (session.pending_interactions?.length ?? 0) + pendingCredentialCount(session);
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

/** Formats a future ISO timestamp into a calm clock string (`Next check 08:00` / `Tue 08:00`). */
export function formatNextCheckLabel(
  iso: string | null | undefined,
  now = new Date(),
  locale: Locale
): string | null {
  if (!iso) return null;
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return null;
  const hh = String(date.getHours()).padStart(2, "0");
  const mm = String(date.getMinutes()).padStart(2, "0");
  const sameDay =
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate();
  if (sameDay) return m.session_status_next_check_hh_mm({ hh, mm }, { locale });
  const weekday = date.toLocaleDateString(locale, { weekday: "short" });
  return `${weekday} ${hh}:${mm}`;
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

export function alwaysOnLine2(
  session: Pick<SessionPayload, AlwaysOnSessionFields>,
  summary: SessionInstanceSummaryPayload,
  now?: Date,
  locale: Locale = getLocale()
): { text: string; tone: AlwaysOnLineTone } {
  if (session.archived_at !== null || summary.state === "archived") {
    return { text: m.session_status_archived_read_only({}, { locale }), tone: "subtle" };
  }
  if (isBudgetPause(summary)) {
    return { text: m.session_status_paused_daily_budget({}, { locale }), tone: "warning" };
  }
  if (isAttentionPause(summary)) {
    if (summary.pause_reason === "fatigue")
      return { text: m.session_status_paused_repeated_failures({}, { locale }), tone: "warning" };
    if (summary.pause_reason === "unattended")
      return { text: m.session_status_paused_needs_review({}, { locale }), tone: "warning" };
    return { text: m.session_status_paused_agent_unavailable({}, { locale }), tone: "warning" };
  }
  if (summary.pending_proposals_count > 0) {
    return {
      text: needsYouCountLabel(summary.pending_proposals_count, locale),
      tone: "warning",
    };
  }
  if (summary.pending_skill_reviews_count > 0) {
    const count = summary.pending_skill_reviews_count;
    return {
      text: m.session_status_count_skill_detail1(
        {
          count,
          detail1:
            count === 1
              ? m.session_status_review({}, { locale })
              : m.session_status_reviews({}, { locale }),
        },
        { locale }
      ),
      tone: "warning",
    };
  }
  const pendingAsks = pendingAskCount(session);
  if (pendingAsks > 0) {
    return {
      text: needsYouCountLabel(pendingAsks, locale),
      tone: "warning",
    };
  }
  if (summary.last_check_status === "incomplete_read") {
    return { text: m.session_status_incomplete_read({}, { locale }), tone: "warning" };
  }
  if (summary.unread_failures_count > 0 || session.badge === "failed") {
    return {
      text:
        summary.unread_failures_count > 1
          ? m.session_status_unread_failures_count_failed_checks(
              {
                unread_failures_count: summary.unread_failures_count,
              },
              { locale }
            )
          : m.session_status_check_failed({}, { locale }),
      tone: "danger",
    };
  }
  if (summary.state === "paused") {
    return { text: m.session_status_paused({}, { locale }), tone: "subtle" };
  }
  if (session.board_column === "working" || session.badge === "running") {
    return {
      text:
        summary.last_check_status === "running"
          ? m.session_status_checking({}, { locale })
          : m.session_status_working({}, { locale }),
      tone: "accent",
    };
  }
  const nextCheck = formatNextCheckLabel(summary.next_wake_at, now, locale);
  if (nextCheck) return { text: nextCheck, tone: "subtle" };
  if (summary.active_schedules_count > 0) {
    const count = summary.active_schedules_count;
    return {
      text: m.session_status_count_detail1_quiet(
        {
          count,
          detail1:
            count === 1
              ? m.session_status_watch({}, { locale })
              : m.session_status_watches({}, { locale }),
        },
        { locale }
      ),
      tone: "subtle",
    };
  }
  if (summary.checks_enabled)
    return { text: m.session_status_checks_on_quiet({}, { locale }), tone: "subtle" };
  return { text: m.session_status_quiet({}, { locale }), tone: "subtle" };
}

/** Complete pure view model for an always-on row in the Session List. */
export function alwaysOnRowSummary(
  session: Pick<SessionPayload, AlwaysOnSessionFields>,
  summary: SessionInstanceSummaryPayload,
  now?: Date,
  locale: Locale = getLocale()
): AlwaysOnRowSummaryView {
  const archived = session.archived_at !== null || summary.state === "archived";
  const line2 = alwaysOnLine2(session, summary, now, locale);
  return {
    avatarState: alwaysOnAvatarState(session, summary),
    attentionCount: archived ? 0 : alwaysOnAttentionCount(session, summary),
    line2Text: line2.text,
    line2Tone: line2.tone,
    paused: summary.state === "paused",
    archived,
  };
}

/** Single concise status pill for the always-on Kanban board card (`_uiux.md` S2). */
export function alwaysOnBoardStatusPill(
  session: Pick<SessionPayload, AlwaysOnSessionFields>,
  summary: SessionInstanceSummaryPayload,
  locale: Locale = getLocale()
): AlwaysOnBoardStatusView {
  if (session.archived_at !== null || summary.state === "archived") {
    return { label: m.session_status_archived({}, { locale }), tone: "neutral" };
  }
  if (isBudgetPause(summary))
    return { label: m.session_status_budget_paused({}, { locale }), tone: "warning" };
  if (isAttentionPause(summary))
    return { label: m.session_status_needs_you({}, { locale }), tone: "attn" };
  if (summary.state === "paused")
    return { label: m.session_status_paused({}, { locale }), tone: "neutral" };
  if (session.board_column === "needs_you" || alwaysOnAttentionCount(session, summary) > 0) {
    return { label: m.session_status_needs_you({}, { locale }), tone: "attn" };
  }
  if (session.board_column === "working" || session.badge === "running") {
    return { label: m.session_status_checking_2({}, { locale }), tone: "info" };
  }
  if (summary.checks_enabled || summary.active_schedules_count > 0) {
    return { label: m.session_status_watching({}, { locale }), tone: "neutral" };
  }
  return { label: m.session_status_quiet({}, { locale }), tone: "neutral" };
}
