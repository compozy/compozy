import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { useRelativeTick } from "@compozy/ui";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import {
  agentInstanceMoving,
  agentMoveOptions,
  agentMovePlanOptions,
  cancelAgentMove,
  invalidateAgentMove,
  startAgentMove,
  type AgentInstancePayload,
  type AgentMove,
} from "@/systems/agent";

import { agentMoveErrorCode, agentMoveErrorText } from "../lib/agent-move-error";
import { agentMovePlace, agentMoveStep } from "../lib/agent-move-place";
import { agentMoveTargets } from "../lib/agent-move-targets";
import { useSessionMoveComputers, type SessionMoveComputers } from "./use-session-move-computers";

function targetRows(
  computers: SessionMoveComputers,
  computerId: ComputerId,
  refused: { computerId: string; sentence: string } | null,
  now: number,
  locale: ReturnType<typeof useLocale>
) {
  const remote = isRemoteComputerId(computerId);
  return agentMoveTargets(
    {
      computers: computers.linked,
      sourceId: remote ? computerId : computers.localId,
      local:
        remote && computers.localId
          ? { id: computers.localId, computer: computers.computer(LOCAL_COMPUTER_ID) }
          : null,
      describe: id => {
        const status = computers.status(id);
        return {
          computer: computers.computer(id),
          status: status === "unlinked" ? "offline" : status,
        };
      },
      refused,
      now,
    },
    locale
  );
}

/**
 * The calls and the reads behind the move dialog. The chosen computer and the last seen step are
 * the only state here: the plan, the steps and the result come from the daemon.
 */
export function useAgentMoveDialog(instance: AgentInstancePayload, computerId: ComputerId) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const computers = useSessionMoveComputers();
  const now = useRelativeTick();
  const [chosen, setChosen] = useState<string | null>(null);
  const [started, setStarted] = useState("");
  const [lastStep, setLastStep] = useState<number | null>(null);
  // A failed move that the person left for a new plan.
  const [left, setLeft] = useState("");

  const moveId = started || (instance.move_id ?? "");
  const record = useQuery(agentMoveOptions(moveId, computerId));
  const move = record.data ?? null;
  const place = move ? agentMovePlace(move) : "here";
  // A move that ended before this dialog opened is history: the dialog offers a new plan.
  const seen = agentInstanceMoving(instance) || started !== "" || lastStep !== null;
  const live = seen && place !== "here" && moveId !== left;
  const running = place === "moving" || place === "confirmed" || place === "no-answer";
  if (running && move && lastStep !== agentMoveStep(move)) setLastStep(agentMoveStep(move));

  const open = targetRows(computers, computerId, null, now, locale);
  const selectedId = chosen ?? open.find(row => row.refusal === null)?.computerId ?? null;
  const reading = moveId !== "" && record.isLoading;
  const planQuery = useQuery(
    agentMovePlanOptions(instance, selectedId ?? "", computerId, !live && !reading)
  );
  const selectedName = open.find(row => row.computerId === selectedId)?.name ?? "";
  const planError = planQuery.isFetching
    ? null
    : agentMoveErrorText(planQuery.error, selectedName, locale);
  const targets =
    planError && selectedId
      ? targetRows(
          computers,
          computerId,
          { computerId: selectedId, sentence: planError },
          now,
          locale
        )
      : open;

  // Work that started after the plan refuses the move, so the person sees the new list.
  const showPlan = (targetId: string) => {
    setLeft(moveId);
    setChosen(targetId);
    return planQuery.refetch();
  };
  const settle = (next: AgentMove) => {
    queryClient.setQueryData(agentMoveOptions(next.move_id, computerId).queryKey, next);
    return invalidateAgentMove(queryClient, computerId);
  };
  const start = useMutation({
    mutationFn: (targetId: string) =>
      startAgentMove(instance, { target_computer_id: targetId }, computerId),
    onSuccess: (next, targetId) => {
      if (!next.move_id || next.blockers.length > 0) return showPlan(targetId);
      setLastStep(null);
      setStarted(next.move_id);
      return settle(next);
    },
    onError: (error, targetId) => {
      if (agentMoveErrorCode(error) === "move_blocked") return showPlan(targetId);
      return invalidateAgentMove(queryClient, computerId);
    },
  });
  const cancel = useMutation({
    mutationFn: (id: string) => cancelAgentMove(id, computerId),
    onSuccess: settle,
    onError: () => invalidateAgentMove(queryClient, computerId),
  });

  const otherName = live && move ? move.target.computer_name : selectedName;
  return {
    source: computers.computer(computerId),
    target:
      targets.find(
        row => row.computerId === (move && live ? move.target.computer_id : selectedId)
      ) ?? null,
    targets,
    targetsLoading: reading || !computers.listed,
    plan: planError ? null : (planQuery.data ?? null),
    planLoading: selectedId !== null && planQuery.isFetching,
    move: live ? move : null,
    lastStep,
    earlier: !live && place === "failed" ? move : null,
    error: agentMoveErrorText(start.error ?? cancel.error, otherName, locale),
    pending: start.isPending || cancel.isPending,
    entry: computers.entry,
    onSelect: (id: string) => {
      start.reset();
      setChosen(id);
    },
    onMove: () => {
      const targetId = live && move ? move.target.computer_id : selectedId;
      if (targetId) start.mutate(targetId);
    },
    onCheckAgain: () => {
      start.reset();
      void planQuery.refetch();
    },
    onCancelMove: () => {
      if (move) cancel.mutate(move.move_id);
    },
  };
}
