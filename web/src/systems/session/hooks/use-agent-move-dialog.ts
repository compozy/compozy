import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import {
  agentMoveOptions,
  cancelAgentMove,
  invalidateAgentMove,
  startAgentMove,
  type AgentInstancePayload,
  type AgentMove,
} from "@/systems/agent";

import { agentMoveErrorCode, agentMoveErrorText } from "../lib/agent-move-error";
import { useAgentMoveRecord } from "./use-agent-move-record";
import { useAgentMoveTarget } from "./use-agent-move-target";
import { useSessionMoveComputers } from "./use-session-move-computers";

interface AgentMoveCallsInput {
  instance: AgentInstancePayload;
  computerId: ComputerId;
  /** The daemon started the move with this ID. */
  onStarted: (moveId: string) => void;
  /** Something stops the move, so the plan for this computer shows again. */
  onBlocked: (targetId: string) => Promise<unknown>;
}

function useAgentMoveCalls({ instance, computerId, onStarted, onBlocked }: AgentMoveCallsInput) {
  const queryClient = useQueryClient();
  const settle = (next: AgentMove) => {
    queryClient.setQueryData(agentMoveOptions(next.move_id, computerId).queryKey, next);
    return invalidateAgentMove(queryClient, computerId);
  };
  const start = useMutation({
    mutationFn: (targetId: string) =>
      startAgentMove(instance, { target_computer_id: targetId }, computerId),
    onSuccess: (next, targetId) => {
      if (!next.move_id || next.blockers.length > 0) return onBlocked(targetId);
      onStarted(next.move_id);
      return settle(next);
    },
    onError: (error, targetId) => {
      if (agentMoveErrorCode(error) === "move_blocked") return onBlocked(targetId);
      return invalidateAgentMove(queryClient, computerId);
    },
  });
  const cancel = useMutation({
    mutationFn: (id: string) => cancelAgentMove(id, computerId),
    onSuccess: settle,
    onError: () => invalidateAgentMove(queryClient, computerId),
  });
  return {
    start: start.mutate,
    resetStart: start.reset,
    cancel: cancel.mutate,
    error: start.error ?? cancel.error,
    pending: start.isPending || cancel.isPending,
  };
}

/**
 * The calls and the reads behind the move dialog. The chosen computer and the last seen step are
 * the only state here: the plan, the steps and the result come from the daemon.
 */
export function useAgentMoveDialog(instance: AgentInstancePayload, computerId: ComputerId) {
  const locale = useLocale();
  const computers = useSessionMoveComputers();
  const record = useAgentMoveRecord(instance, computerId);
  const { move, current, reading } = record;
  const choice = useAgentMoveTarget(instance, computers, computerId, !current && !reading);
  const calls = useAgentMoveCalls({
    instance,
    computerId,
    onStarted: record.follow,
    // Work that started after the plan refuses the move, so the person sees the new list.
    onBlocked: targetId => {
      record.leave();
      choice.choose(targetId);
      return choice.readPlan();
    },
  });

  const targetId = current?.target.computer_id ?? choice.selectedId;
  const targetName = current?.target.computer_name ?? choice.selectedName;
  return {
    source: computers.computer(computerId),
    target: choice.targets.find(row => row.computerId === targetId) ?? null,
    targets: choice.targets,
    targetsLoading: reading || !computers.listed,
    plan: choice.plan,
    planLoading: choice.planLoading,
    move: current,
    lastStep: record.lastStep,
    earlier: record.earlier,
    error: agentMoveErrorText(calls.error, targetName, locale),
    pending: calls.pending,
    entry: computers.entry,
    onSelect: (id: string) => {
      calls.resetStart();
      choice.choose(id);
    },
    onMove: () => {
      if (targetId) calls.start(targetId);
    },
    onCheckAgain: () => {
      calls.resetStart();
      void choice.readPlan();
    },
    onCancelMove: () => {
      if (move) calls.cancel(move.move_id);
    },
  };
}
