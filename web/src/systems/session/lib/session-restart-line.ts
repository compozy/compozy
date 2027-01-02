import { restartReason, type RestartReason } from "@compozy/client-core";
import type { RestartRecord } from "@compozy/client-core/transcript";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";

import type { SessionPayload } from "../types";
import { formatMessageTimestamp } from "./format-timestamp";

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;

const SENTENCES: Record<RestartReason, Message> = {
  interruption_too_old: m.transcript_restart_why_interruption_too_old,
  operator_stop: m.transcript_restart_why_operator_stop,
  crash_loop: m.transcript_restart_why_crash_loop,
  attempt_limit: m.transcript_restart_why_attempt_limit,
  disabled: m.transcript_restart_why_disabled,
  archived: m.transcript_restart_why_archived,
  permissions_changed: m.transcript_restart_why_permissions_changed,
  directory_missing: m.transcript_restart_why_directory_missing,
  worktree_missing: m.transcript_restart_why_worktree_missing,
  provider_unavailable: m.transcript_restart_why_provider_unavailable,
  question_expired: m.transcript_restart_why_question_expired,
  continuation_failed: m.transcript_restart_why_continuation_failed,
  unknown: m.transcript_restart_why_unknown,
};

interface RestartReasonContext {
  /** An older daemon names no folder. */
  missingFolder?: string;
  /** The Continue button shows next to the sentence. */
  hasContinue?: boolean;
}

/** Why an interrupted turn did not continue, and what to do about it. */
export function restartReasonSentence(
  reason: string | undefined,
  locale: Locale,
  { missingFolder, hasContinue = false }: RestartReasonContext = {}
): string {
  const known = restartReason(reason);
  if (missingFolder && known === "directory_missing")
    return m.transcript_restart_why_directory_missing_path({ path: missingFolder }, { locale });
  // A message closes the interruption, so the text sends the operator to the button.
  if (hasContinue && known === "unknown")
    return m.transcript_restart_why_unknown_can_continue({}, { locale });
  return SENTENCES[known]({}, { locale });
}

const DAY_MS = 24 * 60 * 60 * 1_000;

/** The time alone today, the weekday in the last week, and the date before that. */
export function restartWhen(atMs: number, nowMs: number, locale: Locale): string {
  const at = new Date(atMs);
  const time = formatMessageTimestamp(atMs, locale);
  if (at.toDateString() === new Date(nowMs).toDateString())
    return m.transcript_restart_when_today({ time }, { locale });
  const midnight = new Date(nowMs).setHours(0, 0, 0, 0);
  // Before the last six days, a weekday can name two dates.
  const day = at.toLocaleDateString(
    locale,
    midnight - atMs < 6 * DAY_MS ? { weekday: "long" } : { day: "numeric", month: "long" }
  );
  return m.transcript_restart_when_day({ day, time }, { locale });
}

/** A quiet line of history, or the notice of a turn that waits for the operator. */
export type RestartLineView =
  | { kind: "line"; text: string }
  | {
      kind: "notice";
      title: string;
      /** The reason of the daemon. `restartReasonSentence` gives its text. */
      reason: string | undefined;
      /** The absolute path of the folder that the daemon did not find. */
      missingFolder: string | undefined;
      interruptionId: string | null;
    };

interface RestartLineInput {
  record: RestartRecord;
  /** The session as the daemon reports it now. It wins over the record in the transcript. */
  restart: SessionPayload["restart"];
  /** The turn whose question still waits for an answer. */
  questionTurnId: string | undefined;
  nowMs: number;
  locale: Locale;
}

function noticeTitle(reason: RestartReason, when: string | null, locale: Locale): string {
  if (reason === "operator_stop") return m.transcript_restart_operator_cut({}, { locale });
  if (reason === "question_expired") return m.transcript_restart_question_cut({}, { locale });
  if (when === null) return m.transcript_interrupted_by_compozy_os_restart({}, { locale });
  return reason === "crash_loop"
    ? m.transcript_restart_crash_cut({ when }, { locale })
    : m.transcript_restart_cut({ when }, { locale });
}

/** What the transcript says about one interrupted turn. Null when another row says it. */
export function restartLineView({
  record,
  restart,
  questionTurnId,
  nowMs,
  locale,
}: RestartLineInput): RestartLineView | null {
  const at = record.interruptedAtMs;
  const when = at === null ? null : restartWhen(at, nowMs, locale);
  // Nothing continues before the answer, so the open question wins over the state of the restart.
  if (record.turnId && record.turnId === questionTurnId) {
    if (!record.interrupted) return null;
    return {
      kind: "line",
      text: when
        ? m.transcript_restart_question_waits({ when }, { locale })
        : m.transcript_interrupted_by_compozy_os_restart({}, { locale }),
    };
  }
  const current = Boolean(restart && record.turnId && restart.turn_id === record.turnId);
  if (current && restart && restart.state !== "idle") {
    // The row with the interruption speaks for the turn, so a later event of it adds no second one.
    if (!record.interrupted) return null;
    if (restart.state === "interrupted") {
      return {
        kind: "notice",
        title: noticeTitle(restartReason(restart.reason), when, locale),
        reason: restart.reason,
        missingFolder: restart.missing_path,
        interruptionId: (restart.can_continue && restart.interruption_id) || null,
      };
    }
    return {
      kind: "line",
      text: when
        ? m.transcript_restart_continuing({ when }, { locale })
        : m.transcript_restart_continuing_action({}, { locale }),
    };
  }
  if (record.outcome === "continued") {
    return {
      kind: "line",
      text: when
        ? m.transcript_restart_continued({ when }, { locale })
        : m.transcript_resumed_after_compozy_os_restart({}, { locale }),
    };
  }
  if (record.outcome === "skipped") {
    return {
      kind: "line",
      text: when
        ? m.transcript_restart_not_continued({ when }, { locale })
        : m.transcript_automatic_continuation_paused_review_this_session({}, { locale }),
    };
  }
  return {
    kind: "line",
    text: when
      ? m.transcript_restart_cut({ when }, { locale })
      : m.transcript_interrupted_by_compozy_os_restart({}, { locale }),
  };
}
