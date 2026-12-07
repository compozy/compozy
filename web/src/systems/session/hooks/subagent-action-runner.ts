import type { QueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";

import { markSessionSeen } from "../adapters/session-mark-seen-api";
import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import {
  archiveSubagent,
  cancelSubagent,
  deleteSubagent,
  isSubagentRowGone,
  unarchiveSubagent,
} from "../adapters/subagent-api";
import { sessionKeys } from "../lib/query-keys";
import { runSessionBatch, type SessionBatchResult } from "../lib/session-batch";
import { invalidateWorkspaceSessionCatalog } from "../lib/session-query-invalidation";
import { applySubagentRemoved, type SubagentRoster } from "../lib/subagent-roster";
import {
  SUBAGENT_PARENT_ARCHIVED_SKIP,
  subagentActionErrorMessage,
  type SubagentActionScope,
  type SubagentSelectionEntry,
  type SubagentVerb,
} from "../lib/subagent-selection";

const remoteOf = (scope: SubagentActionScope) =>
  isRemoteComputerId(scope.computerId) ? scope.computerId : undefined;

/**
 * One verb on one delegated subagent, through the subagent routes (mark seen: its child session).
 * A delete carries the confirmed process answer; omitted keeps the daemon default.
 */
export function runSubagentVerb(
  verb: SubagentVerb,
  entry: SubagentSelectionEntry,
  processes?: SessionProcessPolicy
) {
  const { subagent, scope } = entry;
  const { workspaceId, profile } = scope;
  const computerId = remoteOf(scope);
  switch (verb) {
    case "stop":
      return cancelSubagent(workspaceId, subagent.id, profile, "", computerId);
    case "archive":
      return archiveSubagent(workspaceId, subagent.id, profile, computerId);
    case "unarchive":
      return unarchiveSubagent(workspaceId, subagent.id, profile, computerId);
    case "mark-seen":
      return subagent.child_session_id
        ? markSessionSeen(workspaceId, subagent.child_session_id, profile, undefined, computerId)
        : Promise.resolve(null);
    case "delete":
      return deleteSubagent(
        workspaceId,
        subagent.id,
        profile,
        undefined,
        computerId,
        processes ? { processes } : {}
      );
  }
}

/** Rereads every parent the entries belong to: its roster pages, branch, the catalogs and Needs you. */
export function refreshSubagentParents(
  queryClient: QueryClient,
  entries: readonly SubagentSelectionEntry[],
  removedIds: ReadonlySet<string> = new Set()
): void {
  const parents = new Map<string, SubagentActionScope>();
  for (const { scope } of entries) {
    parents.set(
      JSON.stringify([scope.computerId ?? "", scope.workspaceId, scope.sessionId]),
      scope
    );
  }
  for (const { workspaceId, sessionId, computerId } of parents.values()) {
    const keys = sessionKeys.forComputer(computerId);
    if (removedIds.size > 0) {
      queryClient.setQueryData<SubagentRoster>(
        keys.subagentRoster(workspaceId, sessionId),
        existing =>
          existing
            ? [...removedIds].reduce((roster, id) => applySubagentRemoved(roster, id), existing)
            : existing
      );
    }
    // The branch's pages share the list prefix, so one invalidation rereads both.
    void queryClient.invalidateQueries({ queryKey: keys.subagents(workspaceId, sessionId) });
    void invalidateWorkspaceSessionCatalog(queryClient, workspaceId, computerId);
    void queryClient.invalidateQueries({ queryKey: keys.attentionSummary() });
  }
}

/**
 * Runs one verb over the entries with the session batch runner's lanes and per-row receipts. A
 * `covered` row is done without a request: its parent's own verb already acted on it. A `goneIsDone`
 * row is done when the daemon no longer holds its roster row: an earlier verb already removed it.
 */
export function runSubagentBatch({
  verb,
  entries,
  previous = [],
  onProgress = () => {},
  covered,
  goneIsDone,
  processes,
}: {
  verb: SubagentVerb;
  entries: readonly SubagentSelectionEntry[];
  previous?: readonly SessionBatchResult[];
  onProgress?: (results: readonly SessionBatchResult[]) => void;
  covered?: (entry: SubagentSelectionEntry) => boolean;
  goneIsDone?: (entry: SubagentSelectionEntry) => boolean;
  /** A delete's confirmed process answer. */
  processes?: SessionProcessPolicy;
}): Promise<SessionBatchResult[]> {
  const byKey = new Map(entries.map(entry => [entry.key, entry]));
  return runSessionBatch({
    action: verb,
    ids: entries.map(entry => entry.key),
    previous,
    onProgress,
    execute: async key => {
      const entry = byKey.get(key)!;
      if (covered?.(entry)) return;
      try {
        await runSubagentVerb(verb, entry, processes);
      } catch (error) {
        if (goneIsDone?.(entry) && isSubagentRowGone(error)) return;
        throw new Error(subagentActionErrorMessage(error, SUBAGENT_FAILED[verb]));
      }
    },
  });
}

const SUBAGENT_FAILED: Record<SubagentVerb, string> = {
  stop: "Couldn't stop the subagent.",
  archive: "Couldn't archive the subagent.",
  unarchive: "Couldn't unarchive the subagent.",
  "mark-seen": "Couldn't mark the subagent as seen.",
  delete: "Couldn't delete the subagent.",
};

const PAST: Record<SubagentVerb, string> = {
  stop: "stopped",
  archive: "archived",
  unarchive: "unarchived",
  "mark-seen": "marked as seen",
  delete: "deleted",
};

export const subagentCount = (count: number) =>
  `${count} ${count === 1 ? "subagent" : "subagents"}`;

/** "2 skipped: 1 still running, 1 not archived." */
export function subagentSkipNote(skipped: ReadonlyMap<string, number>): string | undefined {
  const total = [...skipped.values()].reduce((sum, count) => sum + count, 0);
  if (total === 0) return undefined;
  const reasons = [...skipped].map(([reason, count]) => `${count} ${reason}`).join(", ");
  const next = skipped.has(SUBAGENT_PARENT_ARCHIVED_SKIP)
    ? " Unarchive the parent session first."
    : "";
  return `${total} skipped: ${reasons}.${next}`;
}

/** One toast per subagent batch: the done count, each failure by title, and the skipped rows. */
export function reportSubagentBatch(
  verb: SubagentVerb,
  results: readonly SessionBatchResult[],
  entries: readonly SubagentSelectionEntry[],
  skipped: ReadonlyMap<string, number> = new Map()
): void {
  const done = results.filter(result => result.status === "done").length;
  const failures = results.filter(result => result.status === "failed");
  const skipNote = subagentSkipNote(skipped);
  if (results.length === 0) {
    if (skipNote) toast.info(`No subagents ${PAST[verb]}`, { description: skipNote });
    return;
  }
  if (failures.length === 0) {
    toast.success(`${subagentCount(done)} ${PAST[verb]}`, { description: skipNote });
    return;
  }
  const titles = new Map(entries.map(entry => [entry.key, entry.subagent.title]));
  const details = failures
    .map(
      result => `${titles.get(result.id) ?? result.id}: ${result.error ?? SUBAGENT_FAILED[verb]}`
    )
    .join("; ");
  const title =
    done > 0
      ? `${subagentCount(done)} ${PAST[verb]}, ${failures.length} failed`
      : `Couldn't ${verb === "mark-seen" ? "mark" : verb} ${subagentCount(failures.length)}${verb === "mark-seen" ? " as seen" : ""}`;
  toast.error(title, { description: skipNote ? `${details} ${skipNote}` : details });
}
