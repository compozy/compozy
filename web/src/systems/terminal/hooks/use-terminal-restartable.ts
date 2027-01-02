import { useMutation, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { fetchTerminal, TerminalApiError } from "../adapters/terminal-api";
import { setTerminalRestartable } from "../adapters/terminal-runs-api";
import { terminalKeys } from "../lib/query-keys";
import { terminalRun } from "../lib/terminal-run";
import type { TerminalInfo } from "../types";

export interface TerminalRestartableChange {
  terminal: TerminalInfo;
  restartable: boolean;
}

export interface UseTerminalRestartableOptions {
  workspaceId: string;
  computerId?: ComputerId;
  /** The terminal started again first. The list shows its present mark, and nothing changed. */
  onRunChanged?: () => void;
  onError?: (error: Error) => void;
}

/** Turns the automatic start of one terminal on or off. */
export function useTerminalRestartable({
  workspaceId,
  computerId,
  onRunChanged,
  onError,
}: UseTerminalRestartableOptions) {
  const client = useQueryClient();
  const keys = terminalKeys.forComputer(computerId);
  const catalogs = [keys.catalogs(workspaceId), keys.aggregates()];
  const mutation = useMutation({
    mutationFn: async ({ terminal, restartable }: TerminalRestartableChange) => {
      const scope = { profile: terminal.profile_name };
      try {
        const next = await setTerminalRestartable(
          workspaceId,
          terminal.id,
          { run: terminalRun(terminal), restartable },
          scope,
          undefined,
          computerId
        );
        return { next, changed: true };
      } catch (error) {
        // The choice was for the run that the person saw, so it is not sent for the new one.
        if (error instanceof TerminalApiError && error.domainCode === "terminal_run_changed") {
          const next = await fetchTerminal(workspaceId, terminal.id, scope, undefined, computerId);
          return { next, changed: false };
        }
        throw error;
      }
    },
    onSuccess: ({ next, changed }) => {
      for (const queryKey of catalogs) {
        client.setQueriesData<TerminalInfo[]>({ queryKey }, rows =>
          rows?.map(row => (row.id === next.id ? withMark(row, next) : row))
        );
      }
      if (!changed) onRunChanged?.();
    },
    onError: error => {
      for (const queryKey of catalogs) void client.invalidateQueries({ queryKey });
      onError?.(error);
    },
  });
  return { setRestartable: mutation.mutate };
}

/** The catalog stream can be ahead of the answer, so the same run takes only its mark. */
function withMark(row: TerminalInfo, next: TerminalInfo): TerminalInfo {
  if (terminalRun(row) > terminalRun(next)) return row;
  if (terminalRun(row) < terminalRun(next)) return next;
  return { ...row, restartable: next.restartable, relaunch: next.relaunch };
}
