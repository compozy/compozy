import { useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { loopsKeys } from "@/systems/loops";

import { sessionKeys } from "../lib/query-keys";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import { sessionStore } from "../stores/session-store";
import type { SessionGoalCommandResult, SessionGoalResponse } from "../types";

/** Installs the receipt of a Goal command in the cache and refreshes the reads that depend on it. */
export function useGoalCommandResult(workspaceId: string, sessionId: string) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const keys = sessionKeys.forComputer(computerId);
  return (next: SessionGoalCommandResult, report: boolean) => {
    if (report) {
      sessionStore.trigger.goalCommandReported({
        sessionId: sessionRowKeyFor({ id: sessionId, computerId }),
        result: next,
      });
    }
    if (next.snapshot !== null || next.outcome === "cleared") {
      queryClient.setQueryData<SessionGoalResponse>(keys.goal(workspaceId, sessionId), {
        goal: next.snapshot,
      });
    }
    if (!isRemoteComputerId(computerId)) {
      void queryClient.invalidateQueries({ queryKey: loopsKeys.runsByWorkspace(workspaceId) });
    }
    void queryClient.invalidateQueries({ queryKey: keys.detail(workspaceId, sessionId) });
  };
}
