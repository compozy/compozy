import { useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";

import type { SessionBatchResult } from "../lib/session-batch";
import type { SessionTrees } from "../lib/session-tree";
import { subagentParentRowKey, type SubagentSelectionEntry } from "../lib/subagent-selection";
import { refreshSubagentParents, runSubagentBatch } from "./subagent-action-runner";

const failedIds = (results: readonly SessionBatchResult[]) =>
  results.flatMap(result => (result.status === "failed" ? [result.id] : []));

const doneIds = (results: readonly SessionBatchResult[]) =>
  new Set(results.flatMap(result => (result.status === "done" ? [result.id] : [])));

type EntryTest = (entry: SubagentSelectionEntry) => boolean;

interface DeleteRunOptions {
  skip?: EntryTest;
  covered?: EntryTest;
}

/** The subagent half of a session delete confirmation, in the confirmation's own state. */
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
   */
  aroundSessions: (
    trees: SessionTrees | undefined,
    runSessions: () => Promise<readonly SessionBatchResult[] | null | undefined>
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
  const [entries, setEntries] = useState<readonly SubagentSelectionEntry[]>([]);
  const [results, setResults] = useState<readonly SessionBatchResult[]>([]);
  const [running, setRunning] = useState(false);
  // Two runs in one confirmation read the first run's receipts before a render shows them.
  const latest = useRef<readonly SessionBatchResult[]>([]);

  const publish = (next: readonly SessionBatchResult[]) => {
    latest.current = next;
    setResults(next);
  };

  const run = async ({ skip, covered }: DeleteRunOptions = {}): Promise<SessionBatchResult[]> => {
    const done = doneIds(latest.current);
    const targets = entries.filter(entry => !done.has(entry.key) && !skip?.(entry));
    if (targets.length === 0 || running) return [...latest.current];
    setRunning(true);
    try {
      const next = await runSubagentBatch({
        verb: "delete",
        entries: targets,
        previous: latest.current,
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
      setRunning(false);
    }
  };

  const aroundSessions: SessionDeleteSubagents["aroundSessions"] = async (trees, runSessions) => {
    const inFamily: EntryTest = entry =>
      (trees?.get(subagentParentRowKey(entry.scope)) ?? []).some(
        session => session.id === entry.subagent.child_session_id
      );
    await run({ skip: inFamily });
    const sessionResults = await runSessions();
    if (!sessionResults) return null;
    const deletedParents = doneIds(sessionResults);
    // A family member whose parent failed still has its parent: it deletes on its own route.
    const subagentResults = await run({
      covered: entry => inFamily(entry) && deletedParents.has(subagentParentRowKey(entry.scope)),
    });
    return { results: sessionResults, subagentResults };
  };

  return {
    entries,
    results,
    running,
    failed: failedIds(results),
    set: next => {
      setEntries(next);
      publish([]);
    },
    clear: () => {
      setEntries([]);
      publish([]);
    },
    run,
    aroundSessions,
  };
}
