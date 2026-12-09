/**
 * Interactive local UI state for S7 Overview: panel open, pause toggle, header legend
 * bucket filter, and pulse ↔ attention cross-highlight. Answering a member's attention
 * item keeps member state and assignment state in sync across the header, rail, and list.
 */
import { useState } from "react";

import type { HeaderMemberBucket } from "../fixtures/selectors";
import type { SwarmSnapshot } from "../model";
import { useAttentionQueue } from "./use-attention-queue";

export function useOverviewState(swarm: SwarmSnapshot, startAttentionOpen: boolean) {
  const [pausedOverride, setPausedOverride] = useState<boolean | null>(null);
  const [selectedBucket, setSelectedBucket] = useState<HeaderMemberBucket | null>(null);
  const [highlightedAttentionId, setHighlightedAttentionId] = useState<string | null>(null);
  const [panelOpen, setPanelOpen] = useState(true);
  const queue = useAttentionQueue(swarm.attention, startAttentionOpen);

  const openAttentionMembers = new Set(
    queue.items
      .filter(
        item =>
          item.status !== "answered" &&
          (item.kind === "question" || item.kind === "approval") &&
          item.memberName
      )
      .map(item => item.memberName!)
  );

  const syncedMembers = swarm.members.map(member =>
    (member.state === "needs_answer" || member.state === "needs_approval") &&
    !openAttentionMembers.has(member.name)
      ? { ...member, state: "working" as const, statusLine: "Continuing with your answer" }
      : member
  );

  const syncedAssignments = swarm.assignments.map(assignment =>
    assignment.state === "needs_you" && !openAttentionMembers.has(assignment.memberName)
      ? { ...assignment, state: "open" as const, statusLine: "Continuing with your answer" }
      : assignment
  );

  const effectiveState =
    pausedOverride === null ? swarm.state : pausedOverride ? "paused" : "open";
  const liveSwarm: SwarmSnapshot = {
    ...swarm,
    state: effectiveState,
    pauseCause: effectiveState === "paused" ? (swarm.pauseCause ?? "operator") : undefined,
    members: syncedMembers,
    assignments: syncedAssignments,
    attention: queue.items,
  };

  return {
    liveSwarm,
    queue,
    panelOpen,
    setPanelOpen,
    selectedBucket,
    setSelectedBucket,
    highlightedAttentionId,
    setHighlightedAttentionId,
    togglePause: () => setPausedOverride(effectiveState !== "paused"),
  };
}
