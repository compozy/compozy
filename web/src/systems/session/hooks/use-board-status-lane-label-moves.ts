import { useQueryClient } from "@tanstack/react-query";
import { useState, type DragEvent } from "react";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";

import { useSessionRootLabelsMutation } from "./use-session-label-catalog";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import { sessionKeys } from "../lib/query-keys";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "../lib/session-board-label-columns";
import {
  boardLabelMovePatch,
  boardStatusLaneMoveTarget,
} from "../lib/session-board-label-move-plan";
import {
  planBoardLabelDropForCard,
  resolveBoardCardOwnerProfile,
} from "../lib/session-board-label-owners";
import type { BoardStatusLabelLane } from "../lib/session-board-status-label-lanes";
import type { SharedLabelFacet } from "../lib/session-labels-model";
import type { SessionLabelRef } from "../lib/session-labels-types";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

export interface UseBoardStatusLaneLabelMovesInput {
  groupRef: SessionLabelRef | null;
  facet: SharedLabelFacet | undefined;
  lanes: readonly BoardStatusLabelLane[];
  labelSources: SessionLabelSourcesModel;
  computerId: ComputerId;
  bandComputerId?: ComputerId;
  writableComputers?: ReadonlySet<ComputerId>;
  offline: boolean;
}

export interface BoardStatusLaneLabelMoves {
  /** False keeps the swimlanes read-only (Single groups keep their earlier behavior). */
  enabled: boolean;
  targets: readonly SessionBoardLabelColumnIdentity[];
  draggingCardId: string | null;
  hoverLaneKey: string | null;
  pendingCardId: string | null;
  planFor: (
    card: SessionPayload,
    targetLaneKey: string,
    sourceLaneKey: string
  ) => BoardLabelDropPlan;
  /** Plan of the active drag over `targetLaneKey`, or `null` without a drag. */
  dragPlanFor: (targetLaneKey: string) => BoardLabelDropPlan | null;
  startDrag: (card: SessionPayload, sourceLaneKey: string) => void;
  endDrag: () => void;
  setHoverLaneKey: (laneKey: string | null) => void;
  move: (card: SessionPayload, targetLaneKey: string, sourceLaneKey: string) => Promise<void>;
  dropOn: (targetLaneKey: string) => Promise<void>;
}

/**
 * Label moves between Kanban Status label swimlanes of a Multiple group (`_uiux.md` §F).
 * A drag or a `Move to lane` action removes only the value of the lane the card leaves and
 * adds the target value through the root label compare-and-swap write. The runtime Status
 * column of the session never changes.
 */
export function useBoardStatusLaneLabelMoves({
  groupRef,
  facet,
  lanes,
  labelSources,
  computerId,
  bandComputerId,
  writableComputers,
  offline,
}: UseBoardStatusLaneLabelMovesInput): BoardStatusLaneLabelMoves {
  const queryClient = useQueryClient();
  const mutations = useSessionRootLabelsMutation();
  const [dragging, setDragging] = useState<{ card: SessionPayload; laneKey: string } | null>(null);
  const [hoverLaneKey, setHoverLaneKey] = useState<string | null>(null);
  const [pendingCardId, setPendingCardId] = useState<string | null>(null);
  const normalizedComputer = normalizeComputerId(computerId);
  const enabled = groupRef !== null && facet?.mode === "multiple";
  const targets = enabled ? lanes.map(lane => boardStatusLaneMoveTarget(lane, groupRef)) : [];
  const targetByKey = new Map(targets.map(target => [target.key, target]));

  const planFor = (
    card: SessionPayload,
    targetLaneKey: string,
    sourceLaneKey: string
  ): BoardLabelDropPlan => {
    const target = targetByKey.get(targetLaneKey);
    if (!enabled || !target) return { kind: "noop" };
    const cardComputer = sessionComputerOf(card, normalizedComputer);
    const writable =
      !isRemoteComputerId(cardComputer) || writableComputers?.has(cardComputer) !== false;
    return planBoardLabelDropForCard({
      card,
      column: target,
      sourceColumn: targetByKey.get(sourceLaneKey),
      allowRemoteCreate: false,
      normalizedComputer,
      bandComputerId,
      facet,
      activeSources: labelSources.sources,
      labelSources,
      offline,
      canOperate: writable,
    });
  };

  const move = async (card: SessionPayload, targetLaneKey: string, sourceLaneKey: string) => {
    const plan = planFor(card, targetLaneKey, sourceLaneKey);
    if (plan.kind === "noop") return;
    if (plan.kind === "refuse" || plan.kind === "remote_create") {
      notifyUser({
        message: plan.kind === "refuse" ? plan.reason : "This label does not exist here.",
        tone: "error",
      });
      return;
    }
    const cardComputer = sessionComputerOf(card, normalizedComputer);
    const profile = resolveBoardCardOwnerProfile(card, cardComputer, labelSources.sources);
    if (!profile) {
      notifyUser({ message: "Cannot update labels for this session owner.", tone: "error" });
      return;
    }
    setPendingCardId(card.id);
    try {
      await mutations.patchRoot(
        { workspaceId: card.workspace_id ?? "", sessionId: card.id, profile },
        boardLabelMovePatch(plan, card.label_revision ?? "r0"),
        cardComputer
      );
      await queryClient.refetchQueries({ queryKey: sessionKeys.forComputer(cardComputer).lists() });
    } catch (err) {
      notifyUser({
        message: err instanceof Error ? err.message : "Couldn't move session.",
        tone: "error",
      });
      void queryClient.invalidateQueries({
        queryKey: sessionKeys.forComputer(cardComputer).lists(),
      });
    } finally {
      setPendingCardId(prev => (prev === card.id ? null : prev));
    }
  };

  const endDrag = () => {
    setDragging(null);
    setHoverLaneKey(null);
  };

  return {
    enabled,
    targets,
    draggingCardId: dragging?.card.id ?? null,
    hoverLaneKey: dragging ? hoverLaneKey : null,
    pendingCardId,
    planFor,
    dragPlanFor: targetLaneKey =>
      dragging ? planFor(dragging.card, targetLaneKey, dragging.laneKey) : null,
    startDrag: (card, sourceLaneKey) => {
      if (enabled) setDragging({ card, laneKey: sourceLaneKey });
    },
    endDrag,
    setHoverLaneKey,
    move,
    dropOn: async targetLaneKey => {
      const active = dragging;
      endDrag();
      if (active) await move(active.card, targetLaneKey, active.laneKey);
    },
  };
}

/** Drop-target handlers and hover tone for one Status label swimlane section. */
export function statusLaneDropTarget(moves: BoardStatusLaneLabelMoves, laneKey: string) {
  const hoverPlan = moves.hoverLaneKey === laneKey ? moves.dragPlanFor(laneKey) : null;
  if (!moves.enabled) return { hoverPlan: null, props: {} };
  return {
    hoverPlan,
    props: {
      "data-drop-target": hoverPlan && hoverPlan.kind !== "noop" ? hoverPlan.kind : undefined,
      onDragOver: (event: DragEvent<HTMLElement>) => {
        if (moves.draggingCardId === null) return;
        const plan = moves.dragPlanFor(laneKey);
        if (plan && plan.kind !== "refuse") event.preventDefault();
        if (moves.hoverLaneKey !== laneKey) moves.setHoverLaneKey(laneKey);
      },
      onDragLeave: (event: DragEvent<HTMLElement>) => {
        if (event.currentTarget.contains(event.relatedTarget as Node | null)) return;
        if (moves.hoverLaneKey === laneKey) moves.setHoverLaneKey(null);
      },
      onDrop: (event: DragEvent<HTMLElement>) => {
        event.preventDefault();
        void moves.dropOn(laneKey);
      },
    },
  };
}

/** Hover tone for a lane under a drag: brand for a valid move, destructive for a refusal. */
export function statusLaneDropClassName(hoverPlan: BoardLabelDropPlan | null) {
  if (!hoverPlan || hoverPlan.kind === "noop") return undefined;
  return hoverPlan.kind === "refuse"
    ? "rounded-md ring-2 ring-destructive/60"
    : "rounded-md ring-2 ring-brand/60 bg-brand-tint/20";
}
