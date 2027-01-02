import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { agentMoveOptions, invalidateAgentMove, startAgentMove } from "@/systems/agent";

import {
  requestAgentMoveDialog,
  requestAgentPausedDialog,
} from "../../hooks/use-agent-move-dialog-store";
import { useAgentMoveOpenThere, type AgentMoveOwner } from "../../hooks/use-agent-move-open-there";
import type { AgentMoveState } from "../../hooks/use-agent-move-state";
import type { AgentMoveAction } from "../../lib/agent-move-copy";
import { agentMoveErrorText } from "../../lib/agent-move-error";
import type { SessionPayload } from "../../types";
import { AgentMoveRowView } from "./agent-move-row-view";

export interface AgentMoveRowProps {
  state: AgentMoveState;
  computerId: ComputerId;
  openInThisWindow?: (session: SessionPayload) => void;
}

/** The computer that **Open there** goes to. */
function ownerOf({ instance, move }: AgentMoveState): AgentMoveOwner {
  return {
    id: move?.owner_computer_id || instance?.moved_to_computer_id || move?.target.computer_id || "",
    name:
      move?.owner_computer_name ||
      instance?.moved_to_computer_name ||
      move?.target.computer_name ||
      "",
  };
}

/** Takes the place of the composer while a move holds the agent, and after the agent left. */
export function AgentMoveRow({ state, computerId, openInThisWindow }: AgentMoveRowProps) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const { instance, move, row } = state;
  const agent = instance ? instance.label || instance.agent_name : "";
  const there = useAgentMoveOpenThere({
    instanceId: instance?.id ?? "",
    agent,
    openInThisWindow,
    onPaused: paused => requestAgentPausedDialog(paused.instance.id, paused, computerId),
  });
  const again = useMutation({
    mutationFn: async () => {
      if (!instance || !move) return null;
      const target = { target_computer_id: move.target.computer_id };
      return startAgentMove(instance, target, computerId);
    },
    onSuccess: next => {
      if (next?.move_id) {
        queryClient.setQueryData(agentMoveOptions(next.move_id, computerId).queryKey, next);
      }
    },
    onSettled: () => invalidateAgentMove(queryClient, computerId),
  });
  if (!instance || !row) return null;
  const act = (action: AgentMoveAction) => {
    switch (action) {
      case "show":
        requestAgentMoveDialog("move", instance.id, computerId);
        return;
      case "restore":
        requestAgentMoveDialog("restore", instance.id, computerId);
        return;
      case "retry":
        again.mutate();
        return;
      case "open":
        there.open(ownerOf(state));
    }
  };
  return (
    <AgentMoveRowView
      error={agentMoveErrorText(again.error, move?.target.computer_name ?? "", locale)}
      onAction={act}
      pending={again.isPending || there.pending}
      row={row}
    />
  );
}
