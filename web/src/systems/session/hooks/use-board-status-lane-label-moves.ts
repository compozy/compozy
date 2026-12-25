import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { createStoreLogic } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { useStoreBinding } from "@/hooks/use-store-binding";
import { useEffect, useRef, type DragEvent } from "react";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";

import { useSessionRootLabelsMutation } from "./use-session-label-catalog";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import { boardOccurrenceSectionKey } from "../lib/session-board-occurrence";
import { sessionKeys } from "../lib/query-keys";
import {
  buildBoardLabelColumns,
  type BoardLabelDropPlan,
  type SessionBoardLabelColumnIdentity,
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
import {
  isMultipleLabelGrouping,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../lib/session-labels-model";
import type { SessionLabelRef } from "../lib/session-labels-types";
import {
  sessionComputerOf,
  sessionOccurrenceKey,
  sessionOwnerKeyFor,
} from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

interface LaneFocus {
  key: string;
  lane: string;
  source: string;
}

interface StatusLaneMoveState {
  focus: LaneFocus | null;
  dragging: { card: SessionPayload; laneKey: string } | null;
  hoverLaneKey: string | null;
  pendingCardId: string | null;
}

const laneMoveLogic = createStoreLogic({
  context: (): StatusLaneMoveState => ({
    dragging: null,
    hoverLaneKey: null,
    pendingCardId: null,
    focus: null,
  }),
  on: {
    dragStarted: (state, { card, laneKey }: { card: SessionPayload; laneKey: string }) => ({
      ...state,
      dragging: { card, laneKey },
      hoverLaneKey: null,
      focus: null,
    }),
    hovered: (state, { laneKey }: { laneKey: string | null }) =>
      state.dragging ? { ...state, hoverLaneKey: laneKey } : state,
    dragEnded: state => ({ ...state, dragging: null, hoverLaneKey: null }),
    moveStarted: (state, { owner }: { owner: string }) => ({
      ...state,
      pendingCardId: owner,
      focus: null,
    }),
    moveFinished: (state, { owner, focus }: { owner: string; focus: LaneFocus }) =>
      state.pendingCardId === owner ? { ...state, pendingCardId: null, focus } : state,
    focusHandled: state => ({ ...state, focus: null }),
  },
});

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
  multiple: boolean;
  focus: LaneFocus | null;
  focusHandled: () => void;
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
  const locale = useLocale();

  const viewKey = JSON.stringify([
    groupRef?.id,
    groupRef?.profileId,
    groupRef?.computerId,
    computerId,
    bandComputerId,
    facet?.mode,
  ]);
  const { store } = useStoreBinding(viewKey, () => laneMoveLogic.createStore());
  const { dragging, hoverLaneKey, pendingCardId, focus } = useSelector(
    store,
    snapshot => snapshot.context
  );
  const activeView = useRef<typeof store | null>(store);
  useEffect(() => {
    activeView.current = store;
    return () => {
      activeView.current = null;
    };
  }, [store]);
  const queryClient = useQueryClient();
  const mutations = useSessionRootLabelsMutation();
  const normalizedComputer = normalizeComputerId(computerId);
  const multiple = isMultipleLabelGrouping(groupRef, facet);
  const enabled = groupRef !== null && multiple && !!facet;
  // Empty lanes stay hidden. Their values and No {group} remain available in the move menu.
  const targets = enabled ? buildBoardLabelColumns({ facet, groupRef }, locale) : [];
  const sources = new Map(lanes.map(lane => [lane.key, lane]));
  const targetByKey = new Map(targets.map(target => [target.key, target]));

  const planFor = (
    card: SessionPayload,
    targetLaneKey: string,
    sourceLaneKey: string
  ): BoardLabelDropPlan => {
    const target = targetByKey.get(targetLaneKey);
    const source = sources.get(sourceLaneKey);
    if (!enabled || !target || !source) return { kind: "noop" };
    const cardComputer = sessionComputerOf(card, normalizedComputer);
    const writable =
      !isRemoteComputerId(cardComputer) || writableComputers?.has(cardComputer) !== false;
    return planBoardLabelDropForCard(
      {
        card,
        column: target,
        sourceColumn: boardStatusLaneMoveTarget(source, groupRef),
        normalizedComputer,
        bandComputerId,
        facet,
        activeSources: labelSources.sources,
        labelSources,
        offline,
        canOperate: writable,
      },
      locale
    );
  };

  const move = async (card: SessionPayload, targetLaneKey: string, sourceLaneKey: string) => {
    const plan = planFor(card, targetLaneKey, sourceLaneKey);
    if (plan.kind === "noop") return;
    if (plan.kind === "refuse" || plan.kind === "remote_create") {
      notifyUser({
        message:
          plan.kind === "refuse"
            ? plan.reason
            : m.session_actions_this_label_does_not_exist_here({}, { locale }),
        tone: "error",
      });
      return;
    }
    const cardComputer = sessionComputerOf(card, normalizedComputer);
    const profile = resolveBoardCardOwnerProfile(card, cardComputer, labelSources.sources);
    if (!profile) {
      notifyUser({
        message: m.session_actions_cannot_update_labels_for_this_session_owner({}, { locale }),
        tone: "error",
      });
      return;
    }
    const owner = sessionOwnerKeyFor(card, cardComputer);
    const finish = (lane: string) => {
      const section = boardOccurrenceSectionKey(true, "lane", bandComputerId, lane);
      store.trigger.moveFinished({
        owner,
        focus: { lane, source: sourceLaneKey, key: sessionOccurrenceKey(owner, section) },
      });
    };
    const save = () =>
      mutations.patchRoot(
        { workspaceId: card.workspace_id ?? "", sessionId: card.id, profile },
        boardLabelMovePatch(plan, card.label_revision ?? "r0"),
        cardComputer
      );
    store.trigger.moveStarted({ owner });
    try {
      const updated = await save();
      await queryClient.refetchQueries({ queryKey: sessionKeys.forComputer(cardComputer).lists() });
      if (activeView.current !== store) return;
      // A drop on No {group} can leave the card in a sibling lane.
      if (plan.kind === "clear") {
        const sourceKey = sourceCatalogKey(cardComputer, profile);
        const remaining = new Set(updated.label_ids);
        const sibling = lanes.find(lane => {
          const id = lane.bucket.labelIdBySource.get(sourceKey);
          return id && remaining.has(id);
        });
        if (sibling) finish(sibling.key);
        else finish(targetLaneKey);
      } else {
        finish(targetLaneKey);
      }
      notifyUser({ message: `${plan.preview}.`, tone: "success" });
    } catch (err) {
      if (activeView.current !== store) return;
      finish(sourceLaneKey);
      notifyUser({
        message:
          err instanceof Error
            ? err.message
            : m.session_actions_couldnt_move_session({}, { locale }),
        tone: "error",
      });
      void queryClient.invalidateQueries({
        queryKey: sessionKeys.forComputer(cardComputer).lists(),
      });
    }
  };

  const endDrag = () => store.trigger.dragEnded();

  return {
    focus: focus && !sources.has(focus.lane) ? { ...focus, lane: focus.source } : focus,
    focusHandled: () => store.trigger.focusHandled(),
    multiple,
    enabled,
    targets,
    draggingCardId: dragging?.card.id ?? null,
    hoverLaneKey,
    pendingCardId,
    planFor,
    dragPlanFor: targetLaneKey =>
      dragging ? planFor(dragging.card, targetLaneKey, dragging.laneKey) : null,
    startDrag: (card, sourceLaneKey) => {
      if (enabled) store.trigger.dragStarted({ card, laneKey: sourceLaneKey });
    },
    endDrag,
    setHoverLaneKey: laneKey => store.trigger.hovered({ laneKey }),
    move,
    dropOn: async targetLaneKey => {
      const active = dragging;
      endDrag();
      if (active) await move(active.card, targetLaneKey, active.laneKey);
    },
  };
}

/**
 * A newly populated lane starts its Status queries after the bucket count changes.
 * Keep its focus request until the card mounts or the lane settles without the card.
 */
export function useStatusLaneMoveFocus(
  moves: BoardStatusLaneLabelMoves,
  laneKey: string,
  loading: boolean
) {
  const ref = useRef<HTMLElement>(null);
  const target = moves.focus?.lane === laneKey ? moves.focus : null;
  const { focusHandled } = moves;
  useEffect(() => {
    const lane = ref.current;
    if (!target || !lane) return;
    const card = Array.from(lane.querySelectorAll<HTMLElement>("[data-session-row-key]")).find(
      element =>
        element.dataset.sessionRowKey === target.key && !element.closest('[data-collapsed="true"]')
    );
    if (!card && loading) return;
    (card ?? lane.querySelector<HTMLElement>("header button"))?.focus();
    focusHandled();
  }, [target, loading, focusHandled]);
  return ref;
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
