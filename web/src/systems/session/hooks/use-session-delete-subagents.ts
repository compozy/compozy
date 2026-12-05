import { useQueryClient } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";

import type { SessionBatchResult } from "../lib/session-batch";
import type { SessionTrees } from "../lib/session-tree";
import { subagentParentRowKey, type SubagentSelectionEntry } from "../lib/subagent-selection";
import { sessionDeleteSubagentsLogic } from "../stores/session-delete-subagents-store";
import { refreshSubagentParents, runSubagentBatch } from "./subagent-action-runner";

const failedIds = (results: readonly SessionBatchResult[]) =>
  results.flatMap(result => (result.status === "failed" ? [result.id] : []));

const doneIds = (results: readonly SessionBatchResult[]) =>
  new Set(results.flatMap(result => (result.status === "done" ? [result.id] : [])));

type EntryTest = (entry: SubagentSelectionEntry) => boolean;

/** Why a selected parent stays when one of its selected subagents did not delete. */
export const SUBAGENT_DELETE_WITHHELD =
  "A selected subagent of this session was not deleted. Retry to delete both.";

interface DeleteRunOptions {
  skip?: EntryTest;
  covered?: EntryTest;
}

/** The subagent half of a session delete confirmation; its state lives in the owning store. */
export interface SessionDeleteSubagents {
  entries: readonly SubagentSelectionEntry[];
  results: readonly SessionBatchResult[];
  running: boolean;
  /** Keys whose last delete failed; they stay in the dialog and in the selection. */
  failed: readonly string[];
  set: (entries: readonly SubagentSelectionEntry[]) => void;
  clear: () => void;
  /**
   * Deletes the rows not yet deleted (only the failed ones after a partial run). `skip` rows wait
   * for a later run; a `covered` row is done without a request.
   */
  run: (options?: DeleteRunOptions) => Promise<SessionBatchResult[]>;
  /**
   * A mixed delete in dependency order: each subagent goes before its parent, since a parent's
   * delete cascades its roster rows and leaves their child sessions behind. A subagent whose child
   * session is in its selected parent's included tree goes with that family delete instead.
   * `withheld` names the parents whose subagent delete failed: they must not delete, since their
   * cascade would drop the row a retry needs.
   */
  aroundSessions: (
    trees: SessionTrees | undefined,
    runSessions: (
      withheld: ReadonlyMap<string, Error>
    ) => Promise<readonly SessionBatchResult[] | null | undefined>
  ) => Promise<{
    results: readonly SessionBatchResult[];
    subagentResults: readonly SessionBatchResult[];
  } | null>;
}

/**
 * A mixed selection's subagents ride the sessions' delete confirmation: the dialog counts them,
 * and they delete through `DELETE /subagents/:id`, never as sessions (deleting a child session
 * alone orphans its roster row).
 */
export function useSessionDeleteSubagents(): SessionDeleteSubagents {
  const queryClient = useQueryClient();
  const store = useStore(sessionDeleteSubagentsLogic);
  const { entries, results, running } = useSelector(store, snapshot => snapshot.context);
  // Two runs in one confirmation read the first run's receipts before a render shows them.
  const current = () => store.getSnapshot().context;
  const publish = (next: readonly SessionBatchResult[]) =>
    store.trigger.resultsChanged({ results: next });

  const run = async ({ skip, covered }: DeleteRunOptions = {}): Promise<SessionBatchResult[]> => {
    const latest = current();
    const done = doneIds(latest.results);
    const targets = latest.entries.filter(entry => !done.has(entry.key) && !skip?.(entry));
    if (targets.length === 0 || latest.running) return [...latest.results];
    store.trigger.runStarted();
    try {
      const next = await runSubagentBatch({
        verb: "delete",
        entries: targets,
        previous: latest.results,
        onProgress: publish,
        covered,
      });
      publish(next);
      const deleted = doneIds(next);
      const removed = targets.filter(entry => deleted.has(entry.key));
      refreshSubagentParents(
        queryClient,
        removed,
        new Set(removed.map(entry => entry.subagent.id))
      );
      return next;
    } finally {
      store.trigger.runSettled();
    }
  };

  const aroundSessions: SessionDeleteSubagents["aroundSessions"] = async (trees, runSessions) => {
    const inFamily: EntryTest = entry =>
      (trees?.get(subagentParentRowKey(entry.scope)) ?? []).some(
        session => session.id === entry.subagent.child_session_id
      );
    const failed = new Set(failedIds(await run({ skip: inFamily })));
    const withheld = new Map(
      current().entries.flatMap(entry =>
        failed.has(entry.key) && !inFamily(entry)
          ? [[subagentParentRowKey(entry.scope), new Error(SUBAGENT_DELETE_WITHHELD)] as const]
          : []
      )
    );
    const sessionResults = await runSessions(withheld);
    if (!sessionResults) return null;
    const deletedParents = doneIds(sessionResults);
    // A family member whose parent failed still has its parent: it deletes on its own route.
    // A row that just failed waits for the operator's Retry, beside its withheld parent.
    const subagentResults = await run({
      skip: entry => failed.has(entry.key),
      covered: entry => inFamily(entry) && deletedParents.has(subagentParentRowKey(entry.scope)),
    });
    return { results: sessionResults, subagentResults };
  };

  return {
    entries,
    results,
    running,
    failed: failedIds(results),
    set: next => store.trigger.entriesSet({ entries: next }),
    clear: () => store.trigger.entriesSet({ entries: [] }),
    run,
    aroundSessions,
  };
}
