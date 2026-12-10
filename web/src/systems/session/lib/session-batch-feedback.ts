import { toast } from "@compozy/ui";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { SessionPayload } from "../types";
import { sessionBatchFailureMessage, type SessionBatchResult } from "./session-batch";
import { BATCH_CHILD_SKIP, BATCH_SUBAGENT_SKIP, type BatchVerb } from "./session-batch-eligibility";
import { SUBAGENT_PARENT_ARCHIVED_SKIP } from "./subagent-selection";
import { getSessionDisplayTitle } from "./session-display-title";
import { parseSessionRowKey, sessionComputerOf, sessionRowKeyFor } from "./session-row-ref";

type FeedbackVerb = BatchVerb | "mark-seen" | "make-top-level" | "move-under";

const sessionCount = (count: number) => `${count} ${count === 1 ? "session" : "sessions"}`;

export function batchVerbPast(action: FeedbackVerb): string {
  if (action === "mark-seen") return "marked as seen";
  if (action === "make-top-level") return "made top-level";
  if (action === "move-under") return "moved";
  if (action === "later") return "moved to Later";
  if (action === "back-from-later") return "back from Later";
  return action === "stop" ? "stopped" : `${action}d`;
}

/** "Couldn't move 2 sessions to Later". */
function batchFailureTitle(action: FeedbackVerb, count: string): string {
  if (action === "mark-seen") return `Couldn't mark ${count} as seen`;
  if (action === "make-top-level") return `Couldn't make ${count} top-level`;
  if (action === "move-under") return `Couldn't move ${count}`;
  if (action === "later") return `Couldn't move ${count} to Later`;
  if (action === "back-from-later") return `Couldn't bring ${count} back from Later`;
  return `Couldn't ${action} ${count}`;
}

/** The selection a verb skipped, by reason: "2 skipped: 1 already archived, 1 not running". */
function skipReasonText(reason: string, count: number): string {
  if (reason === BATCH_CHILD_SKIP)
    return `${count} ${count === 1 ? "child session follows its parent" : "child sessions follow their parent"}`;
  if (reason === BATCH_SUBAGENT_SKIP)
    return `${count} ${count === 1 ? "subagent follows its parent session" : "subagents follow their parent session"}`;
  return `${count} ${reason}`;
}

export function batchSkipNote(skipped: ReadonlyMap<string, number>): string | undefined {
  const total = [...skipped.values()].reduce((sum, count) => sum + count, 0);
  if (total === 0) return undefined;
  const reasons = [...skipped].map(([reason, count]) => skipReasonText(reason, count)).join(", ");
  const next = skipped.has(SUBAGENT_PARENT_ARCHIVED_SKIP)
    ? " Unarchive the parent session first."
    : "";
  return `${total} skipped: ${reasons}.${next}`;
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
  const verb = batchVerbPast(action);
  const done = results.filter(result => result.status === "done").length;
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
          : "This computer";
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
      ? `${sessionCount(done)} ${verb}, ${failures.length} failed`
      : batchFailureTitle(action, sessionCount(failures.length));
  toast.error(title, { description });
}
