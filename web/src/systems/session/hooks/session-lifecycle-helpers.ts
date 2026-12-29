import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { readArchivedDescendants } from "@/systems/session/lib/session-tree";
import { toast } from "@compozy/ui";
import type { QueryClient } from "@tanstack/react-query";

import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import type { SessionBatchResult } from "../lib/session-batch";
import { isSessionUnavailable } from "../adapters/session-api-errors";
import {
  sessionChildrenChoice,
  sessionChildrenScope,
  readSessionChoiceTargets,
  SessionTreeReadError,
  type SessionTrees,
} from "../lib/session-tree";
import { selectionMembersLabel } from "../lib/session-selection-verbs";
import type { SessionPayload } from "../types";
import type { SessionLifecycleAction, SessionProcessChoice } from "./session-lifecycle-types";
import type { SessionDeleteSubagents } from "./use-session-delete-subagents";
import type { SessionDeleteTarget } from "./use-session-delete-target";
import { sessionsRunningProcesses } from "../lib/session-processes";
import { sessionComputerOf, sessionRowKeyFor } from "../lib/session-row-ref";

/**
 * Archive always uses the daemon's stop-first operation: a live session stops
 * first, and a stopped parent whose subagent session is still live (until the
 * reaper stops it) archives too. A fully stopped family archives as before.
 */
export function archiveTarget<T extends SessionPayload>(
  session: T,
  processes?: SessionProcessPolicy,
  trees?: SessionTrees
) {
  return {
    ...session,
    stop: true,
    ...(processes ? { processes } : {}),
    ...descendantsOf(session, trees),
  };
}

/** Trees mean the operator included children, even if this target's read found none. */
export function descendantsOf(session: SessionPayload, trees?: SessionTrees) {
  return trees ? { descendants: trees.get(sessionRowKeyFor(session)) ?? [] } : {};
}

/** Rename and delete keep their dialog open while they run. */
export function pendingDialogAction(
  renaming: boolean,
  deleting: boolean
): "rename" | "delete" | null {
  if (renaming) return "rename";
  return deleting ? "delete" : null;
}

/** What the delete dialog shows of its target. Without a target the dialog is closed. */
export function deleteDialogTarget(
  target: SessionDeleteTarget | null,
  results: readonly SessionBatchResult[],
  subagents: Pick<SessionDeleteSubagents, "entries" | "results">
) {
  return {
    open: target?.open ?? false,
    sessions: target?.sessions,
    results: target?.bulk ? results : undefined,
    ...(subagents.entries.length > 0
      ? { subagents: { entries: subagents.entries, results: subagents.results } }
      : {}),
    sideChats: target?.sideChats ?? false,
    processCount: target?.processCount ?? 0,
  };
}

/** Its root target's tree may have taken a covered target, even if that root then failed. */
export async function settleTreeTarget(
  action: "archive" | "delete",
  covered: boolean,
  run: () => Promise<void>
): Promise<void> {
  try {
    await run();
  } catch (error) {
    if (action !== "delete" || !covered || !isSessionUnavailable(error)) throw error;
  }
}

/** A host callback failing does not undo an archive the daemon confirmed. */
export async function notifyArchivedSessions(
  queryClient: QueryClient,
  session: SessionPayload,
  trees: SessionTrees | undefined,
  onSuccess?: (session: SessionPayload) => void | Promise<void>
): Promise<void> {
  const children = await readArchivedDescendants(
    queryClient,
    trees?.get(sessionRowKeyFor(session)) ?? []
  );
  const results = await Promise.allSettled(
    [session, ...children].map(target => onSuccess?.(target))
  );
  for (const result of results) {
    if (result.status === "rejected") reportActionError("archive", result.reason, getLocale());
  }
}

/** The process dialog's child choice, and the sessions its process count covers. */
export function sessionArchiveChoiceState(
  processChoice: SessionProcessChoice | null,
  included: boolean,
  onIncludedChange: (included: boolean) => void
) {
  const scope = processChoice?.scope;
  const archiveChoice = scope
    ? sessionChildrenChoice(scope, included, onIncludedChange, processChoice?.read)
    : undefined;
  const processTargets = [
    ...(processChoice?.sessions ?? []),
    ...(archiveChoice?.included ? (scope?.reached ?? []) : []),
  ];
  return { archiveChoice, processTargets };
}

/** An unreadable tree remains a retryable confirmation, never an empty tree. */
export async function loadSessionProcessChoice(
  queryClient: QueryClient,
  action: "stop" | "archive",
  sessions: readonly SessionPayload[],
  run: (
    processes?: SessionProcessPolicy,
    errors?: ReadonlyMap<string, unknown>,
    trees?: SessionTrees
  ) => void,
  onChoice: (choice: SessionProcessChoice | null) => void,
  isCurrent: () => boolean
): Promise<void> {
  try {
    const { current, trees } = await readSessionChoiceTargets(queryClient, sessions);
    if (!isCurrent()) return;
    const runChecked = (processes?: SessionProcessPolicy, withChildren = false) =>
      run(processes, current.errors, withChildren ? trees : undefined);
    const scope = sessionChildrenScope(action, current.sessions, trees);
    if (sessionsRunningProcesses(current.sessions) === 0 && scope.members.length === 0) {
      onChoice(null);
      runChecked();
    } else {
      onChoice({ action, sessions: current.sessions, scope, run: runChecked });
    }
  } catch (error) {
    if (!isCurrent()) return;
    if (!(error instanceof SessionTreeReadError)) {
      reportActionError(action, error, getLocale());
      return;
    }
    const failed: SessionProcessChoice = {
      action,
      sessions,
      scope: sessionChildrenScope(action, sessions, new Map()),
      read: { pending: true },
      // The daemon stops the bound children itself, so an unread tree cannot hold a stop.
      run: action === "stop" ? processes => run(processes) : () => {},
    };
    onChoice({
      ...failed,
      read: {
        pending: true,
        onRetry: () => {
          onChoice(failed);
          void loadSessionProcessChoice(queryClient, action, sessions, run, onChoice, isCurrent);
        },
      },
    });
  }
}

const actionLabels = {
  "mark-seen": m.session_actions_mark_seen,
  "make-top-level": m.session_actions_make_top_level,
  "move-under": m.session_actions_move_under,
  rename: m.session_actions_rename,
  stop: m.session_actions_stop,
  archive: m.session_actions_archive,
  unarchive: m.session_actions_unarchive,
  delete: m.session_actions_delete,
  later: m.session_actions_later,
  "back-from-later": m.session_actions_back_from_later,
  pin: m.session_actions_pin,
  unpin: m.session_actions_unpin,
};
/** Preserve the daemon message, falling back only when the failure has no useful text. */
export function reportActionError(
  action: SessionLifecycleAction,
  error: unknown,
  locale: Locale
): void {
  const fallback = m.session_actions_failed_to_action_session(
    { action: actionLabels[action]({}, { locale }) },
    { locale }
  );
  toast.error(error instanceof Error && error.message ? error.message : fallback);
}

/** Report all successful deletes once, when the result dialog closes. */
/** One receipt for a delete batch that names its members: "1 session and 3 subagents deleted". */
export function reportDeletedSessions(
  results: readonly SessionBatchResult[],
  subagentResults: readonly SessionBatchResult[] = [],
  locale: Locale
): void {
  const done = (rows: readonly SessionBatchResult[]) =>
    rows.filter(result => result.status === "done").length;
  const subagents = done(subagentResults);
  const count = done(results) + subagents;
  if (count > 0)
    toast.success(
      m.session_actions_value_deleted(
        { value: selectionMembersLabel(count, subagents, locale) },
        { locale }
      )
    );
}

export function lifecycleComputerScope(
  computerOf?: (session: SessionPayload) => ComputerId | undefined
) {
  const rowComputerId = (session: SessionPayload): ComputerId | undefined => {
    const resolved = computerOf?.(session) ?? sessionComputerOf(session);
    return isRemoteComputerId(resolved) ? resolved : undefined;
  };
  const withComputer = <T extends SessionPayload>(session: T): T & { computerId?: ComputerId } => {
    const targetComputer = rowComputerId(session);
    return targetComputer ? { ...session, computerId: targetComputer } : session;
  };
  return { rowComputerId, withComputer };
}
