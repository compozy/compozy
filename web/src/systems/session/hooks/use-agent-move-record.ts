import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { agentInstanceMoving, agentMoveOptions, type AgentInstancePayload } from "@/systems/agent";

import { agentMoveLastStep, agentMoveSubject } from "../lib/agent-move-place";

/** The record of the move that the dialog follows, and the last step that it saw. */
export function useAgentMoveRecord(instance: AgentInstancePayload, computerId: ComputerId) {
  const [started, setStarted] = useState("");
  const [lastStep, setLastStep] = useState<number | null>(null);
  // A failed move that the person left for a new plan.
  const [left, setLeft] = useState("");

  const moveId = started || (instance.move_id ?? "");
  const { data: move, isLoading } = useQuery(agentMoveOptions(moveId, computerId));
  // A move that ended before this dialog opened is history: the dialog offers a new plan.
  const seen = agentInstanceMoving(instance) || started !== "" || lastStep !== null;
  const step = agentMoveLastStep(move, lastStep);
  if (step !== lastStep) setLastStep(step);

  return {
    ...agentMoveSubject(move, seen && moveId !== left),
    move,
    lastStep,
    reading: isLoading,
    follow: (id: string) => {
      setLastStep(null);
      setStarted(id);
    },
    leave: () => setLeft(moveId),
  };
}
