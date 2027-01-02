import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";
import { agentMoveOptions, invalidateAgentMove, restoreAgentMove } from "@/systems/agent";

import {
  agentMoveErrorCode,
  agentMoveErrorOwner,
  agentMoveErrorText,
} from "../lib/agent-move-error";
import { agentMoveOtherSide } from "../lib/agent-move-place";

/** What a refused restore shows in the place of its warning. */
export type AgentMoveRestoreRefusal =
  | { kind: "elsewhere"; owner: { id: string; name: string } }
  | { kind: "unfinished" };

function refusalOf(error: unknown): AgentMoveRestoreRefusal | null {
  const owner = agentMoveErrorOwner(error);
  if (owner) return { kind: "elsewhere", owner };
  return agentMoveErrorCode(error) === "move_in_progress" ? { kind: "unfinished" } : null;
}

/** **Restore here**: gives the agent back to the copy on `computerId`, when the account agrees. */
export function useAgentMoveRestore({
  moveId,
  agent,
  computerId,
  onRestored,
}: {
  moveId: string;
  agent: string;
  computerId: ComputerId;
  onRestored: () => void;
}) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const record = useQuery(agentMoveOptions(moveId, computerId));
  const move = record.data ?? null;
  const restore = useMutation({
    mutationFn: () => restoreAgentMove(moveId, computerId),
    onSuccess: next => {
      queryClient.setQueryData(agentMoveOptions(moveId, computerId).queryKey, next);
      // A restore that still runs shows its own row, so only a finished one is announced.
      if (next.phase === "completed") {
        toast.success(m.agent_moves_restored({ agent }, { locale }));
      }
      onRestored();
    },
    onSettled: () => invalidateAgentMove(queryClient, computerId),
  });
  const refusal = refusalOf(restore.error);
  const other = move ? agentMoveOtherSide(move).computer_name : "";
  return {
    move,
    refusal,
    error: refusal ? null : agentMoveErrorText(restore.error, other, locale),
    pending: restore.isPending,
    onRestore: () => restore.mutate(),
  };
}
