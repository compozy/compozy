import { pendingAnswerCount } from "../lib/session-seen";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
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
import { patchCatalogRows } from "../lib/session-catalog-patch";
import {
  cancelCatalogReads,
  invalidateWorkspaceSessionCatalog,
} from "../lib/session-query-invalidation";
import { withdrawSessionSearches } from "../lib/session-search-removal";
import { patchSubagentReads } from "../lib/subagent-cache-patch";
import { applySubagentRemoved, type SubagentRoster } from "../lib/subagent-roster";
import {
  getSubagentParentArchivedSkip,
  subagentActionErrorMessage,
  type SubagentActionScope,
  type SubagentSelectionEntry,
  type SubagentVerb,
} from "../lib/subagent-selection";
import type { SessionPayload } from "../types";

const remoteOf = (scope: SubagentActionScope) =>
  isRemoteComputerId(scope.computerId) ? scope.computerId : undefined;

/** Marks the child session of a subagent. The answer is null for a row without one. */
export function markSubagentSeen({
  subagent,
  scope,
}: SubagentSelectionEntry): Promise<SessionPayload | null> {
  const { workspaceId, profile } = scope;
  return subagent.child_session_id
    ? markSessionSeen(workspaceId, subagent.child_session_id, profile, undefined, remoteOf(scope))
    : Promise.resolve(null);
}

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
      return markSubagentSeen(entry);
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

/** What a confirmed verb changed. The cache shows it before the rereads end. */
export interface SettledSubagents {
  /** The rows that the daemon deleted. */
  removedIds?: ReadonlySet<string>;
  /** The new archive time, or null after an unarchive. The child sessions show it too. */
  archivedAt?: string | null;
  title?: string;
}

function showSettledSubagents(
  queryClient: QueryClient,
  entries: readonly SubagentSelectionEntry[],
  { removedIds, archivedAt, title }: SettledSubagents
): void {
  if (!removedIds?.size && archivedAt === undefined && title === undefined) return;
  for (const computerId of new Set(entries.map(({ scope }) => scope.computerId))) {
    const ids = new Set(
      entries.flatMap(({ scope, subagent }) => (scope.computerId === computerId ? subagent.id : []))
    );
    patchSubagentReads(queryClient, computerId, (row, branch) => {
      if (!ids.has(row.id)) return row;
      if (removedIds?.has(row.id) || (archivedAt && branch)) return null;
      return {
        ...row,
        ...(archivedAt === undefined ? {} : { archived_at: archivedAt }),
        ...(title === undefined ? {} : { title }),
      };
    });
  }
}

/** Shows the archive, the unarchive or the delete on the child sessions of one workspace. */
async function settleSubagentSessions(
  queryClient: QueryClient,
  entries: readonly SubagentSelectionEntry[],
  { computerId, workspaceId }: SubagentActionScope,
  { removedIds, archivedAt }: SettledSubagents
): Promise<void> {
  const removed = new Map(
    entries.flatMap(({ scope, subagent }) =>
      scope.computerId === computerId &&
      scope.workspaceId === workspaceId &&
      subagent.child_session_id
        ? [[subagent.child_session_id, removedIds?.has(subagent.id) === true] as const]
        : []
    )
  );
  if (removed.size === 0) return;
  await cancelCatalogReads(queryClient, workspaceId, computerId);
  patchCatalogRows(queryClient, computerId, row => {
    const gone = removed.get(row.id);
    if (gone) return null;
    return gone === undefined || archivedAt === undefined
      ? row
      : { ...row, archived_at: archivedAt };
  });
}

/** Rereads every parent the entries belong to: its roster pages, branch, the catalogs and Needs you. */
export function refreshSubagentParents(
  queryClient: QueryClient,
  entries: readonly SubagentSelectionEntry[],
  settled: SettledSubagents = {}
): void {
  const { removedIds = new Set<string>(), archivedAt } = settled;
  const leaves = removedIds.size > 0 || archivedAt !== undefined;
  const parents = new Map<string, SubagentActionScope>();
  for (const { scope } of entries) {
    parents.set(
      JSON.stringify([scope.computerId ?? "", scope.workspaceId, scope.sessionId]),
      scope
    );
  }
  if (removedIds.size > 0) {
    const computers = new Set([...parents.values()].map(({ computerId }) => computerId));
    for (const computerId of computers) withdrawSessionSearches(queryClient, computerId);
  }
  for (const scope of parents.values()) {
    const { workspaceId, sessionId, computerId } = scope;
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
    const shown = leaves
      ? settleSubagentSessions(queryClient, entries, scope, settled)
      : Promise.resolve();
    void shown.then(() => invalidateWorkspaceSessionCatalog(queryClient, workspaceId, computerId));
    void queryClient.invalidateQueries({ queryKey: keys.attentionSummary() });
  }
  showSettledSubagents(queryClient, entries, settled);
}

/**
 * Runs one verb over the entries with the session batch runner's lanes and per-row receipts. A
 * `covered` row is done without a request: its parent's own verb already acted on it. A `goneIsDone`
 * row is done when the daemon no longer holds its roster row: an earlier verb already removed it.
 */
export function runSubagentBatch(
  {
    verb,
    entries,
    previous = [],
    onProgress = () => {},
    covered,
    goneIsDone,
    processes,
    onSeen,
  }: {
    verb: SubagentVerb;
    entries: readonly SubagentSelectionEntry[];
    previous?: readonly SessionBatchResult[];
    onProgress?: (results: readonly SessionBatchResult[]) => void;
    covered?: (entry: SubagentSelectionEntry) => boolean;
    goneIsDone?: (entry: SubagentSelectionEntry) => boolean;
    /** A delete's confirmed process answer. */
    processes?: SessionProcessPolicy;
    /** Takes each child session as the daemon left it after its mark. */
    onSeen?: (session: SessionPayload, entry: SubagentSelectionEntry) => void;
  },
  locale: Locale
): Promise<SessionBatchResult[]> {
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
        if (verb === "mark-seen") {
          const session = await markSubagentSeen(entry);
          if (session) onSeen?.(session, entry);
        } else await runSubagentVerb(verb, entry, processes);
      } catch (error) {
        if (goneIsDone?.(entry) && isSubagentRowGone(error)) return;
        throw new Error(
          subagentActionErrorMessage(error, SUBAGENT_FAILED[verb]({}, { locale }), locale)
        );
      }
    },
  });
}

const SUBAGENT_FAILED: Record<SubagentVerb, typeof m.session_actions_couldnt_stop_the_subagent> = {
  stop: m.session_actions_couldnt_stop_the_subagent,
  archive: m.session_actions_couldnt_archive_the_subagent,
  unarchive: m.session_actions_couldnt_unarchive_the_subagent,
  "mark-seen": m.session_actions_couldnt_mark_the_subagent_as_seen,
  delete: m.session_actions_couldnt_delete_the_subagent,
};

const actions = {
  stop: m.session_actions_stop,
  archive: m.session_actions_archive,
  unarchive: m.session_actions_unarchive,
  delete: m.session_actions_delete,
  "mark-seen": m.session_actions_mark,
};
function past(verb: SubagentVerb, count: number, locale: Locale) {
  const labels = {
    stop: count === 1 ? m.session_actions_stopped : m.session_actions_stopped_many,
    archive: count === 1 ? m.session_actions_archived : m.session_actions_archived_many,
    unarchive: count === 1 ? m.session_actions_unarchived : m.session_actions_unarchived_many,
    delete: count === 1 ? m.session_actions_deleted : m.session_actions_deleted_many,
    "mark-seen":
      count === 1 ? m.session_actions_marked_as_seen : m.session_actions_marked_as_seen_many,
  };
  return labels[verb]({}, { locale });
}
export const subagentCount = (count: number, locale: Locale) =>
  `${count} ${count === 1 ? m.session_actions_subagent({}, { locale }) : m.session_actions_subagents({}, { locale })}`;

/** "2 skipped: 1 still running, 1 not archived." */
export function subagentSkipNote(
  skipped: ReadonlyMap<string, number>,
  locale: Locale
): string | undefined {
  const total = [...skipped.values()].reduce((sum, count) => sum + count, 0);
  if (total === 0) return undefined;
  const reasons = [...skipped].map(([reason, count]) => `${count} ${reason}`).join(", ");
  const next = skipped.has(getSubagentParentArchivedSkip({}, { locale }))
    ? m.session_actions_unarchive_the_parent_session_first({}, { locale })
    : "";
  return m.session_actions_total_skipped_reasons_next({ total, reasons, next }, { locale });
}

/** One toast per subagent batch: the done count, each failure by title, and the skipped rows. */
export function reportSubagentBatch(
  verb: SubagentVerb,
  results: readonly SessionBatchResult[],
  entries: readonly SubagentSelectionEntry[],
  skipped: ReadonlyMap<string, number> = new Map(),
  locale: Locale
): void {
  const done = results.filter(result => result.status === "done").length;
  const failures = results.filter(result => result.status === "failed");
  const skipNote =
    [
      subagentSkipNote(skipped, locale),
      verb === "mark-seen"
        ? pendingAnswerCount(
            results.filter(
              result =>
                result.status === "done" &&
                entries.some(
                  entry => entry.key === result.id && entry.subagent.attention_acknowledgeable
                )
            ).length,
            locale
          )
        : undefined,
    ]
      .filter(Boolean)
      .join(" ") || undefined;
  if (results.length === 0) {
    if (skipNote)
      toast.info(
        m.session_actions_no_subagents_value({ value: past(verb, 1, locale) }, { locale }),
        {
          description: skipNote,
        }
      );
    return;
  }
  if (failures.length === 0) {
    toast.success(`${subagentCount(done, locale)} ${past(verb, done, locale)}`, {
      description: skipNote,
    });
    return;
  }
  const titles = new Map(entries.map(entry => [entry.key, entry.subagent.title]));
  const details = failures
    .map(
      result =>
        `${titles.get(result.id) ?? result.id}: ${result.error ?? SUBAGENT_FAILED[verb]({}, { locale })}`
    )
    .join("; ");
  const title =
    done > 0
      ? m.session_actions_value_detail1_length_failed(
          {
            value: subagentCount(done, locale),
            detail1: past(verb, done, locale),
            length: failures.length,
          },
          { locale }
        )
      : m.session_actions_couldnt_verb_count_suffix(
          {
            verb: actions[verb]({}, { locale }),
            count: subagentCount(failures.length, locale),
            suffix: verb === "mark-seen" ? m.session_actions_as_seen({}, { locale }) : "",
          },
          { locale }
        );
  toast.error(title, { description: skipNote ? `${details} ${skipNote}` : details });
}
