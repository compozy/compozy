import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import type { SessionBatchResult } from "../lib/session-batch";
import type { SubagentSelectionEntry } from "../lib/subagent-selection";
import { refreshSubagentParents, runSubagentBatch } from "./subagent-action-runner";

const failedIds = (results: readonly SessionBatchResult[]) =>
  results.flatMap(result => (result.status === "failed" ? [result.id] : []));

/** The subagent half of a session delete confirmation, in the confirmation's own state. */
export interface SessionDeleteSubagents {
  entries: readonly SubagentSelectionEntry[];
  results: readonly SessionBatchResult[];
  running: boolean;
  /** Keys whose last delete failed; they stay in the dialog and in the selection. */
  failed: readonly string[];
  set: (entries: readonly SubagentSelectionEntry[]) => void;
  clear: () => void;
  /** Deletes the rows not yet deleted (only the failed ones after a partial run). */
  run: () => Promise<readonly SessionBatchResult[]>;
}

/**
 * A mixed selection's subagents ride the sessions' delete confirmation: the dialog counts them,
 * and they delete through `DELETE /subagents/:id` after the sessions, never as sessions (deleting
 * a child session alone orphans its roster row).
 */
export function useSessionDeleteSubagents(): SessionDeleteSubagents {
  const queryClient = useQueryClient();
  const [entries, setEntries] = useState<readonly SubagentSelectionEntry[]>([]);
  const [results, setResults] = useState<readonly SessionBatchResult[]>([]);
  const [running, setRunning] = useState(false);

  const run = async () => {
    const done = new Set(results.flatMap(result => (result.status === "done" ? [result.id] : [])));
    const targets = entries.filter(entry => !done.has(entry.key));
    if (targets.length === 0 || running) return results;
    setRunning(true);
    try {
      const next = await runSubagentBatch({
        verb: "delete",
        entries: targets,
        previous: results,
        onProgress: setResults,
      });
      const deleted = new Set(
        next.flatMap(result => (result.status === "done" ? [result.id] : []))
      );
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

  return {
    entries,
    results,
    running,
    failed: failedIds(results),
    set: next => {
      setEntries(next);
      setResults([]);
    },
    clear: () => {
      setEntries([]);
      setResults([]);
    },
    run,
  };
}
