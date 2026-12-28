import { pendingAnswerCount } from "./session-seen";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { toast } from "@compozy/ui";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { isSingular } from "@/lib/plural";
import type { SessionPayload } from "../types";
import {
  batchActionLabel,
  sessionBatchFailureMessage,
  type SessionBatchResult,
} from "./session-batch";
import { BATCH_CHILD_SKIP, BATCH_SUBAGENT_SKIP, type BatchVerb } from "./session-batch-eligibility";
import { getSubagentParentArchivedSkip } from "./subagent-selection";
import { getSessionDisplayTitle } from "./session-display-title";
import { parseSessionRowKey, sessionComputerOf, sessionRowKeyFor } from "./session-row-ref";

type FeedbackVerb = BatchVerb | "mark-seen" | "make-top-level" | "move-under";

const sessionCount = (count: number, locale: Locale) =>
  `${count} ${isSingular(count, locale) ? m.session_list_session({}, { locale }) : m.session_list_sessions({}, { locale })}`;

/** One session and more sessions: Portuguese agrees with the number. */
const VERB_PAST = {
  "mark-seen": [m.session_list_marked_as_seen_one, m.session_list_marked_as_seen_other],
  "make-top-level": [m.session_list_made_top_level_one, m.session_list_made_top_level_other],
  "move-under": [m.session_list_moved_one, m.session_list_moved_other],
  later: [m.session_list_moved_to_later_one, m.session_list_moved_to_later_other],
  "back-from-later": [m.session_list_back_from_later_2, m.session_list_back_from_later_2],
  stop: [m.session_list_stopped_one, m.session_list_stopped_other],
  archive: [m.session_list_archived_past, m.session_list_archived_many],
  unarchive: [m.session_list_unarchived_past, m.session_list_unarchived_many],
} as const satisfies Record<FeedbackVerb, readonly unknown[]>;

export function batchVerbPast(action: FeedbackVerb, count = 1, locale: Locale): string {
  const [one, other] = VERB_PAST[action];
  return isSingular(count, locale) ? one({}, { locale }) : other({}, { locale });
}

/** "Couldn't move 2 sessions to Later". */
function batchFailureTitle(action: FeedbackVerb, failed: number, locale: Locale): string {
  if (action === "mark-seen") {
    return isSingular(failed, locale)
      ? m.session_list_couldnt_mark_as_seen_one({ count: failed }, { locale })
      : m.session_list_couldnt_mark_as_seen_other({ count: failed }, { locale });
  }
  const count = sessionCount(failed, locale);
  if (action === "make-top-level")
    return m.session_list_couldnt_make_count_top_level({ count }, { locale });
  if (action === "move-under") return m.session_list_couldnt_move_count({ count }, { locale });
  if (action === "later") return m.session_list_couldnt_move_count_to_later({ count }, { locale });
  if (action === "back-from-later")
    return m.session_list_couldnt_bring_count_back_from_later({ count }, { locale });
  return m.session_list_couldnt_action_count(
    { action: batchActionLabel(action, locale), count },
    { locale }
  );
}

/** The selection a verb skipped, by reason: "2 skipped: 1 already archived, 1 not running". */
function skipReasonText(reason: string, count: number, locale: Locale): string {
  if (reason === BATCH_CHILD_SKIP)
    return `${count} ${count === 1 ? m.session_list_child_session_follows_its_parent({}, { locale }) : m.session_list_children_follow_parent({}, { locale })}`;
  if (reason === BATCH_SUBAGENT_SKIP)
    return `${count} ${count === 1 ? m.session_list_subagent_follows_its_parent_session({}, { locale }) : m.session_list_subagents_follow_their_parent_session({}, { locale })}`;
  return `${count} ${reason}`;
}

export function batchSkipNote(
  skipped: ReadonlyMap<string, number>,
  locale: Locale
): string | undefined {
  const total = [...skipped.values()].reduce((sum, count) => sum + count, 0);
  if (total === 0) return undefined;
  const reasons = [...skipped]
    .map(([reason, count]) => skipReasonText(reason, count, locale))
    .join(", ");
  const next = skipped.has(getSubagentParentArchivedSkip({}, { locale }))
    ? m.session_list_unarchive_the_parent_session_first({}, { locale })
    : "";
  return m.session_list_total_skipped_reasons_next({ total, reasons, next }, { locale });
}

/** What the operator can still do about a settled batch, and what that does not give back. */
export interface SessionBatchFollowUp {
  note?: string;
  action: { label: string; onClick: () => void };
}

/**
 * Non-delete batches have no result dialog, so one toast carries the outcome:
 * the success count, each failed session by name with its own error, and the
 * selected sessions the verb does not apply to, by reason. `followUp` adds an
 * action to it, such as Undo.
 */
export function reportBatch(
  action: FeedbackVerb,
  results: readonly SessionBatchResult[],
  sessions: readonly SessionPayload[],
  skipped: ReadonlyMap<string, number>,
  computerNameOf?: (computerId: ComputerId) => string | undefined,
  titleOf: (session: SessionPayload) => string = getSessionDisplayTitle,
  locale: Locale = getLocale(),
  followUp?: SessionBatchFollowUp
): void {
  const done = results.filter(result => result.status === "done").length;
  const verb = batchVerbPast(action, done, locale);
  const failures = results.filter(result => result.status === "failed");
  const notes =
    [
      batchSkipNote(skipped, locale),
      followUp?.note,
      action === "mark-seen"
        ? pendingAnswerCount(
            results.filter(
              result =>
                result.status === "done" &&
                sessions.some(
                  session =>
                    sessionRowKeyFor(session) === result.id && session.attention_acknowledgeable
                )
            ).length,
            locale
          )
        : undefined,
    ]
      .filter(Boolean)
      .join(" ") || undefined;
  const button = followUp ? { action: followUp.action } : {};
  if (failures.length === 0) {
    toast.success(`${sessionCount(done, locale)} ${verb}`, { description: notes, ...button });
    return;
  }
  const byId = new Map(sessions.map(session => [sessionRowKeyFor(session), session]));
  const hasRemoteFailure = failures.some(result => {
    const session = byId.get(result.id);
    const computer =
      result.computerId ?? (session ? sessionComputerOf(session) : LOCAL_COMPUTER_ID);
    return isRemoteComputerId(computer);
  });
  let failureDetails: string;
  if (hasRemoteFailure) {
    // Group failures per computer so the operator sees which machine refused which session (R12).
    const grouped = new Map<ComputerId, string[]>();
    for (const result of failures) {
      const session = byId.get(result.id);
      const computer =
        result.computerId ?? (session ? sessionComputerOf(session) : LOCAL_COMPUTER_ID);
      const title = session ? titleOf(session) : parseSessionRowKey(result.id).sessionId;
      const entry = `${title}: ${result.error ?? sessionBatchFailureMessage(action, locale)}`;
      const bucket = grouped.get(computer) ?? [];
      bucket.push(entry);
      grouped.set(computer, bucket);
    }
    failureDetails = [...grouped.entries()]
      .map(([computerId, entries]) => {
        const name = isRemoteComputerId(computerId)
          ? (computerNameOf?.(computerId) ?? computerId)
          : m.session_list_this_computer({}, { locale });
        return `${name} — ${entries.join("; ")}`;
      })
      .join("; ");
  } else {
    failureDetails = failures
      .map(result => {
        const session = byId.get(result.id);
        const title = session ? titleOf(session) : parseSessionRowKey(result.id).sessionId;
        return `${title}: ${result.error ?? sessionBatchFailureMessage(action, locale)}`;
      })
      .join("; ");
  }
  const description = failureDetails.concat(notes ? ` ${notes}` : "");
  const title =
    done > 0
      ? m.session_list_value_verb_length_failed(
          {
            value: sessionCount(done, locale),
            verb,
            length: failures.length,
          },
          { locale }
        )
      : batchFailureTitle(action, failures.length, locale);
  toast.error(title, { description, ...button });
}
