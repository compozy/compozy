import { useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { fetchTerminal, TerminalApiError } from "../adapters/terminal-api";
import { runTerminalAgain } from "../adapters/terminal-runs-api";
import { terminalKeys } from "../lib/query-keys";
import type { TerminalRunAgainRefusal } from "../lib/terminal-ended";
import { terminalRunAgainRefusal } from "../lib/terminal-run-again-refusal";
import { terminalRun } from "../lib/terminal-run";
import type { TerminalInfo } from "../types";

export interface UseTerminalRunAgainOptions {
  workspaceId: string;
  computerId?: ComputerId;
  onStarted?: (terminal: TerminalInfo) => void;
  onRefused?: (refusal: TerminalRunAgainRefusal, terminal: TerminalInfo) => void;
}

/** Shows the new run before its catalog event arrives. A newer row wins. */
function showRun(client: QueryClient, next: TerminalInfo, computerId?: ComputerId) {
  const keys = terminalKeys.forComputer(computerId);
  for (const queryKey of [keys.catalogs(next.workspace_id), keys.aggregates()]) {
    client.setQueriesData<TerminalInfo[]>({ queryKey }, rows =>
      rows?.map(row => (row.id === next.id && terminalRun(row) < terminalRun(next) ? next : row))
    );
  }
}

/**
 * Another client or CompozyOS starts it already, so the row on screen is old. A refusal kept here
 * would hide the action if that start fails.
 */
function startedElsewhere(error: unknown): boolean {
  if (!(error instanceof TerminalApiError)) return false;
  return (
    error.domainCode === "terminal_run_changed" ||
    error.domainCode === "terminal_running" ||
    (error.domainCode === "run_again_unavailable" && error.details?.reason === "relaunch_active")
  );
}

/** Starts an ended terminal again under the same id. */
export function useTerminalRunAgain({
  workspaceId,
  computerId,
  onStarted,
  onRefused,
}: UseTerminalRunAgainOptions) {
  const client = useQueryClient();
  const keys = terminalKeys.forComputer(computerId);
  function refreshRows() {
    void client.invalidateQueries({ queryKey: keys.catalogs(workspaceId) });
    void client.invalidateQueries({ queryKey: keys.aggregates() });
  }
  const mutation = useMutation({
    mutationFn: async (terminal: TerminalInfo) => {
      const scope = { profile: terminal.profile_name };
      try {
        return await runTerminalAgain(
          workspaceId,
          terminal.id,
          terminalRun(terminal),
          scope,
          undefined,
          computerId
        );
      } catch (error) {
        // That start is the answer to this click too.
        if (startedElsewhere(error)) {
          return fetchTerminal(workspaceId, terminal.id, scope, undefined, computerId);
        }
        throw error;
      }
    },
    onSuccess: (next, terminal) => {
      showRun(client, next, computerId);
      // The automatic start has no new run yet, only a new state.
      if (terminalRun(next) === terminalRun(terminal)) refreshRows();
      onStarted?.(next);
    },
    onError: (error, terminal) => {
      const refusal = terminalRunAgainRefusal(error);
      // The record can have a new reason now, or it can be gone.
      if (refusal.kind === "unavailable" || refusal.kind === "failed") refreshRows();
      onRefused?.(refusal, terminal);
    },
  });

  return {
    runAgain: mutation.mutate,
    refusal: mutation.error ? terminalRunAgainRefusal(mutation.error) : null,
    /** True until the catalog shows the new run. */
    isStarting(terminal: TerminalInfo): boolean {
      if (mutation.variables?.id !== terminal.id) return false;
      if (mutation.isPending) return true;
      const next = mutation.data;
      return next !== undefined && terminalRun(next) > terminalRun(terminal);
    },
  };
}
