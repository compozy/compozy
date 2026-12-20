import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { toast } from "@compozy/ui";

import type { SessionBatchResult } from "../lib/session-batch";
import { copySessionText } from "../lib/session-copy";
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
import type { SessionBatchSettled } from "./session-lifecycle-types";
import { subagentCount } from "./subagent-action-runner";
import type { SessionSubagentActionsModel } from "./use-session-subagent-actions";

/** The subagent verbs a selection can reach; the rail's subagent actions owner supplies them. */
export type SubagentSelectionActions = Pick<
  SessionSubagentActionsModel,
  "actOnMany" | "openDeleteMany" | "pending"
>;

type Handler = (() => void) | undefined;

/** A session half that may ask first; it reports its receipts only once the batch ran. */
type ConfirmedHalf = ((onSettled: SessionBatchSettled) => void) | undefined;

/** What the session half of a verb needs beyond its handler and its eligible count. */
export interface SessionHalves {
  /** Stop and Archive session halves, which can open the processes confirmation first. */
  stop?: (onSettled: SessionBatchSettled) => void;
  archive?: (onSettled: SessionBatchSettled) => void;
  /**
   * Selected sessions that sit Unarchive out under an archived parent. The session half still runs
   * for them, so its receipt names them.
   */
  unarchiveWaiting?: number;
}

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

/**
 * A verb whose session half can ask first. The subagent half joins only once the session batch
 * ran, so a canceled confirmation leaves both halves untouched; with no session half it runs at
 * once.
 */
function afterSessions(
  sessionHalf: ConfirmedHalf,
  sessions: number,
  subagentHalf: ((sessionResults: readonly SessionBatchResult[]) => void) | undefined
) {
  if (sessions > 0 && sessionHalf) return () => sessionHalf(results => subagentHalf?.(results));
  return subagentHalf && (() => subagentHalf([]));
}

/** A session-only verb: it runs on the session members and names the subagents it skipped. */
function skippingSubagents<T extends unknown[]>(
  handler: (...args: T) => void,
  subagents: number,
  locale: Locale = getLocale()
) {
  return (...args: T) => {
    handler(...args);
    toast.info(
      m.session_actions_value_skipped({ value: subagentCount(subagents, locale) }, { locale }),
      {
        description: m.session_actions_subagents_follow_their_parent_session({}, { locale }),
      }
    );
  };
}

function sessionsOnly<T extends unknown[]>(
  handler: ((...args: T) => void) | undefined,
  subagents: number,
  locale: Locale = getLocale()
) {
  return handler ? skippingSubagents(handler, subagents, locale) : undefined;
}

/**
 * The selection's verbs with its subagent members merged in: one count, one set of verbs. Delete
 * is the caller's; Stop, Archive, Unarchive and Mark as seen run each half through its own owner,
 * and the subagent half of Stop and Archive waits for the session half's confirmation;
 * Back from Later, Make top-level, Move under and folder moves apply to the session members and
 * skip the subagents with a receipt. Later's own receipt names them once its dialog confirms.
 */
export function withSubagentVerbs(
  verbs: SessionSelectionVerbs,
  sessions: readonly SessionPayload[],
  entries: readonly SubagentSelectionEntry[],
  actions: SubagentSelectionActions | undefined,
  titleOf: (session: SessionPayload) => string,
  halves: SessionHalves = {},
  locale: Locale = getLocale()
): SessionSelectionVerbs {
  if (entries.length === 0 || !actions) return verbs;
  const sub = subagentSelectionCounts(entries, locale);
  const run = (verb: "unarchive" | "mark-seen") => () => actions.actOnMany(verb, entries);
  const stopSubagents = sub.stoppable > 0 ? () => actions.actOnMany("stop", entries) : undefined;
  // A parent this batch archived took its own subagents with it. The rest, under a parent that
  // failed or was not selected, archive on their own; live ones are named as skipped.
  const archiveSubagents = (sessionResults: readonly SessionBatchResult[]) => {
    const archived = new Set(
      sessionResults.flatMap(result => (result.status === "done" ? [result.id] : []))
    );
    const rows = entries.filter(entry => !archived.has(subagentParentRowKey(entry.scope)));
    if (rows.length > 0) actions.actOnMany("archive", rows);
  };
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
    onStop: afterSessions(halves.stop, verbs.stoppable, stopSubagents),
    onArchive:
      verbs.archivable + sub.archivable > 0
        ? afterSessions(halves.archive, verbs.archivable, archiveSubagents)
        : undefined,
    onUnarchive: both(
      verbs.onUnarchive,
      verbs.unarchivable + (halves.unarchiveWaiting ?? 0),
      run("unarchive"),
      archived
    ),
    onMarkSeen: both(verbs.onMarkSeen, verbs.markSeenable, run("mark-seen"), sub.markSeenable),
    onMoveToLater: verbs.onMoveToLater,
    onBackFromLater: sessionsOnly(verbs.onBackFromLater, skip, locale),
    onMakeTopLevel: sessionsOnly(verbs.onMakeTopLevel, skip, locale),
    ...(moveUnder
      ? {
          moveUnder: {
            ...moveUnder,
            onMoveUnder: skippingSubagents(moveUnder.onMoveUnder, skip, locale),
          },
        }
      : {}),
    ...(folders
      ? { folders: { ...folders, onMove: skippingSubagents(folders.onMove, skip, locale) } }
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
