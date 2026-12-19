import * as m from "@compozy/i18n/messages/session_list";
import { toast } from "@compozy/ui";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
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

const sessionCount = (count: number) =>
  `${count} ${count === 1 ? m.session_list_session() : m.session_list_sessions()}`;

export function batchVerbPast(action: FeedbackVerb, count = 1): string {
  if (action === "mark-seen") return m.session_list_marked_as_seen();
  if (action === "make-top-level") return m.session_list_made_top_level();
  if (action === "move-under") return m.session_list_moved();
  if (action === "later") return m.session_list_moved_to_later();
  if (action === "back-from-later") return m.session_list_back_from_later_2();
  if (action === "stop") return m.session_list_stopped();
  if (action === "archive")
    return count === 1 ? m.session_list_archived_past() : m.session_list_archived_many();
  return count === 1 ? m.session_list_unarchived_past() : m.session_list_unarchived_many();
}

/** "Couldn't move 2 sessions to Later". */
function batchFailureTitle(action: FeedbackVerb, count: string): string {
  if (action === "mark-seen") return m.session_list_couldnt_mark_count_as_seen({ count });
  if (action === "make-top-level") return m.session_list_couldnt_make_count_top_level({ count });
  if (action === "move-under") return m.session_list_couldnt_move_count({ count });
  if (action === "later") return m.session_list_couldnt_move_count_to_later({ count });
  if (action === "back-from-later")
    return m.session_list_couldnt_bring_count_back_from_later({ count });
  return m.session_list_couldnt_action_count({ action: batchActionLabel(action), count });
}

/** The selection a verb skipped, by reason: "2 skipped: 1 already archived, 1 not running". */
function skipReasonText(reason: string, count: number): string {
  if (reason === BATCH_CHILD_SKIP)
    return `${count} ${count === 1 ? m.session_list_child_session_follows_its_parent() : m.session_list_children_follow_parent()}`;
  if (reason === BATCH_SUBAGENT_SKIP)
    return `${count} ${count === 1 ? m.session_list_subagent_follows_its_parent_session() : m.session_list_subagents_follow_their_parent_session()}`;
  return `${count} ${reason}`;
}

export function batchSkipNote(skipped: ReadonlyMap<string, number>): string | undefined {
  const total = [...skipped.values()].reduce((sum, count) => sum + count, 0);
  if (total === 0) return undefined;
  const reasons = [...skipped].map(([reason, count]) => skipReasonText(reason, count)).join(", ");
  const next = skipped.has(getSubagentParentArchivedSkip())
    ? m.session_list_unarchive_the_parent_session_first()
    : "";
  return m.session_list_total_skipped_reasons_next({ total, reasons, next });
}

/**
 * Non-delete batches have no result dialog, so one toast carries the outcome:
 * the success count, each failed session by name with its own error, and the
 * selected sessions the verb does not apply to, by reason.
 */
export function reportBatch(
  action: FeedbackVerb,
  results: readonly SessionBatchResult[],
  sessions: readonly SessionPayload[],
  skipped: ReadonlyMap<string, number>,
  computerNameOf?: (computerId: ComputerId) => string | undefined,
  titleOf: (session: SessionPayload) => string = getSessionDisplayTitle
): void {
  const done = results.filter(result => result.status === "done").length;
  const verb = batchVerbPast(action, done);
  const failures = results.filter(result => result.status === "failed");
  const skipNote = batchSkipNote(skipped);
  if (failures.length === 0) {
    toast.success(`${sessionCount(done)} ${verb}`, { description: skipNote });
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
      const entry = `${title}: ${result.error ?? sessionBatchFailureMessage(action)}`;
      const bucket = grouped.get(computer) ?? [];
      bucket.push(entry);
      grouped.set(computer, bucket);
    }
    failureDetails = [...grouped.entries()]
      .map(([computerId, entries]) => {
        const name = isRemoteComputerId(computerId)
          ? (computerNameOf?.(computerId) ?? computerId)
          : m.session_list_this_computer();
        return `${name} — ${entries.join("; ")}`;
      })
      .join("; ");
  } else {
    failureDetails = failures
      .map(result => {
        const session = byId.get(result.id);
        const title = session ? titleOf(session) : parseSessionRowKey(result.id).sessionId;
        return `${title}: ${result.error ?? sessionBatchFailureMessage(action)}`;
      })
      .join("; ");
  }
  const description = failureDetails.concat(skipNote ? ` ${skipNote}` : "");
  const title =
    done > 0
      ? m.session_list_value_verb_length_failed({
          value: sessionCount(done),
          verb,
          length: failures.length,
        })
      : batchFailureTitle(action, sessionCount(failures.length));
  toast.error(title, { description });
}
