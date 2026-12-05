import { toast } from "@compozy/ui";

import { copySessionText } from "../lib/session-copy";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionSelectionVerbs } from "../lib/session-selection-verbs";
import {
  isSubagentArchived,
  isSubagentSelectable,
  subagentBranchName,
  subagentParentRowKey,
  subagentSelectionCounts,
  type SubagentSelectionEntry,
} from "../lib/subagent-selection";
import type { SessionPayload } from "../types";
import { subagentCount } from "./subagent-action-runner";
import type { SessionSubagentActionsModel } from "./use-session-subagent-actions";

/** The subagent verbs a selection can reach; the rail's subagent actions owner supplies them. */
export type SubagentSelectionActions = Pick<
  SessionSubagentActionsModel,
  "actOnMany" | "openDeleteMany" | "pending"
>;

type Handler = (() => void) | undefined;

/**
 * Runs the session half and the subagent half of one verb. A half with no eligible member stays
 * quiet; the subagent half names its own skipped rows in its receipt.
 */
function both(
  sessionHandler: Handler,
  sessions: number,
  subagentHandler: Handler,
  subagents: number
) {
  const runSessions = sessions > 0 ? sessionHandler : undefined;
  const runSubagents = subagents > 0 ? subagentHandler : undefined;
  if (!runSessions && !runSubagents) return undefined;
  return () => {
    runSessions?.();
    runSubagents?.();
  };
}

/** A session-only verb: it runs on the session members and names the subagents it skipped. */
function skippingSubagents<T extends unknown[]>(handler: (...args: T) => void, subagents: number) {
  return (...args: T) => {
    handler(...args);
    toast.info(`${subagentCount(subagents)} skipped`, {
      description: "Subagents follow their parent session.",
    });
  };
}

function sessionsOnly<T extends unknown[]>(
  handler: ((...args: T) => void) | undefined,
  subagents: number
) {
  return handler ? skippingSubagents(handler, subagents) : undefined;
}

/**
 * The selection's verbs with its subagent members merged in: one count, one set of verbs. Delete
 * is the caller's; Stop, Archive, Unarchive and Mark as seen run each half through its own owner;
 * Back from Later, Make top-level, Move under and folder moves apply to the session members and
 * skip the subagents with a receipt. Later's own receipt names them once its dialog confirms.
 */
export function withSubagentVerbs(
  verbs: SessionSelectionVerbs,
  sessions: readonly SessionPayload[],
  entries: readonly SubagentSelectionEntry[],
  actions: SubagentSelectionActions | undefined,
  titleOf: (session: SessionPayload) => string
): SessionSelectionVerbs {
  if (entries.length === 0 || !actions) return verbs;
  const sub = subagentSelectionCounts(entries);
  // A selected parent's archive takes its own subagents with it: the subagent half leaves them.
  const parents = new Set(sessions.map(session => sessionRowKeyFor(session)));
  const own = (verb: string) =>
    verb === "archive"
      ? entries.filter(entry => !parents.has(subagentParentRowKey(entry.scope)))
      : entries;
  const run = (verb: "stop" | "archive" | "unarchive" | "mark-seen") => () =>
    actions.actOnMany(verb, own(verb));
  const skip = entries.length;
  // Archived subagents under an archived parent sit Unarchive out, but they count and the half
  // still runs, so the verb shows and its receipt names them.
  const archived = entries.filter(
    entry => isSubagentSelectable(entry.subagent) && isSubagentArchived(entry.subagent)
  ).length;
  const { moveUnder, folders } = verbs;
  return {
    ...verbs,
    count: verbs.count + entries.length,
    stoppable: verbs.stoppable + sub.stoppable,
    archivable: verbs.archivable + sub.archivable,
    unarchivable: verbs.unarchivable + archived,
    markSeenable: verbs.markSeenable + sub.markSeenable,
    disabled: verbs.disabled || actions.pending,
    onStop: both(verbs.onStop, verbs.stoppable, run("stop"), sub.stoppable),
    onArchive: both(verbs.onArchive, verbs.archivable, run("archive"), sub.archivable),
    onUnarchive: both(verbs.onUnarchive, verbs.unarchivable, run("unarchive"), archived),
    onMarkSeen: both(verbs.onMarkSeen, verbs.markSeenable, run("mark-seen"), sub.markSeenable),
    onMoveToLater: verbs.onMoveToLater,
    onBackFromLater: sessionsOnly(verbs.onBackFromLater, skip),
    onMakeTopLevel: sessionsOnly(verbs.onMakeTopLevel, skip),
    ...(moveUnder
      ? { moveUnder: { ...moveUnder, onMoveUnder: skippingSubagents(moveUnder.onMoveUnder, skip) } }
      : {}),
    ...(folders
      ? { folders: { ...folders, onMove: skippingSubagents(folders.onMove, skip) } }
      : {}),
    onCopyIds: () =>
      void copySessionText(
        [...sessions.map(session => session.id), ...entries.map(entry => entry.subagent.id)].join(
          "\n"
        ),
        "IDs"
      ),
    onCopyTitles: () =>
      void copySessionText(
        [...sessions.map(titleOf), ...entries.map(entry => entry.subagent.title)].join("\n"),
        "Titles"
      ),
    branches: verbs.branches + sub.branches,
    subagents: { count: entries.length, ...sub },
    onCopyBranches: () =>
      void copySessionText(
        [
          ...sessions.flatMap(session => (session.branch ? [session.branch] : [])),
          ...entries.flatMap(entry => {
            const branch = subagentBranchName(entry.subagent);
            return branch ? [branch] : [];
          }),
        ].join("\n"),
        "Branch names"
      ),
  };
}
