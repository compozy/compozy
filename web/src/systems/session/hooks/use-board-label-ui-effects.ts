import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useEffect, useRef, useState } from "react";
import { useIsFetching, useQueryClient, type QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { useSessionRootLabelsMutation } from "./use-session-label-catalog";
import { sessionKeys } from "../lib/query-keys";
import { boardLabelMovePatch } from "../lib/session-board-label-move-plan";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "../lib/session-board-label-columns";
import { resolveBoardCardOwnerProfile } from "../lib/session-board-label-owners";
import {
  focusMovedBoardLabelTarget,
  resolveBoardSourceBucketId,
  resolveBoardTargetBucketId,
  updateDeniedSourcesByColumn,
  type BoardOwnerUiState,
} from "../lib/session-board-label-query";
import type { SharedLabelFacet } from "../lib/session-labels-model";
import type { SessionLabelSourceCatalog } from "../lib/session-labels-types";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

const EMPTY_DENIED_SOURCES_BY_COLUMN: ReadonlyMap<string, ReadonlySet<string>> = new Map();

export function clearInvalidatedBoardOwnerUi(
  prev: BoardOwnerUiState,
  ownerKey: string,
  clearRemote: boolean,
  clearDrag: boolean,
  invalidatedCardId: string | undefined
): BoardOwnerUiState {
  if (prev.ownerKey !== ownerKey) return prev;
  const nextRemote = clearRemote && prev.remoteCreate !== null;
  const nextDrag = clearDrag && prev.draggingCard !== null;
  if (!nextRemote && !nextDrag) return prev;
  return {
    ...prev,
    ...(nextRemote
      ? {
          remoteCreate: null,
          pendingCardId: prev.pendingCardId === invalidatedCardId ? null : prev.pendingCardId,
        }
      : {}),
    ...(nextDrag
      ? { draggingCard: null, draggingSourceColumnKey: null, hoverColumnKey: null }
      : {}),
  };
}

export function useBoardLabelDeniedPanes(ownerKey: string) {
  const [deniedPaneState, setDeniedPaneState] = useState<{
    ownerKey: string;
    byColumn: ReadonlyMap<string, ReadonlySet<string>>;
  }>(() => ({ ownerKey, byColumn: EMPTY_DENIED_SOURCES_BY_COLUMN }));
  if (deniedPaneState.ownerKey !== ownerKey) {
    setDeniedPaneState({ ownerKey, byColumn: EMPTY_DENIED_SOURCES_BY_COLUMN });
  }
  const deniedSourcesByColumn =
    deniedPaneState.ownerKey === ownerKey
      ? deniedPaneState.byColumn
      : EMPTY_DENIED_SOURCES_BY_COLUMN;
  const reportPaneDeniedSources = (columnKey: string, deniedSks: readonly string[]) => {
    setDeniedPaneState(prev => {
      const base = prev.ownerKey === ownerKey ? prev.byColumn : EMPTY_DENIED_SOURCES_BY_COLUMN;
      const next = updateDeniedSourcesByColumn(base, columnKey, deniedSks);
      if (next === base && prev.ownerKey === ownerKey) return prev;
      return { ownerKey, byColumn: next };
    });
  };
  return { deniedSourcesByColumn, reportPaneDeniedSources };
}

export function useBoardLabelUiEffects(options: {
  ownerKey: string;
  bandComputerId?: ComputerId;
  ui: BoardOwnerUiState;
  clearDragging: () => void;
}) {
  const { ownerKey, bandComputerId, ui, clearDragging } = options;
  const queryClient = useQueryClient();
  const pendingFocusFetches = useIsFetching({
    queryKey: ui.successFocus
      ? sessionKeys.forComputer(ui.successFocus.cardComputer).lists()
      : ["__board-focus-idle__"],
  });
  const handledMoveFocusRef = useRef(0);
  const handledSuccessFocusRef = useRef(0);

  useEffect(() => {
    const target = ui.focusMoveCard;
    if (!target || ui.pendingCardId !== null) return;
    if (handledMoveFocusRef.current === target.seq) return;
    handledMoveFocusRef.current = target.seq;
    focusMovedBoardLabelTarget({
      ...target,
      targetBucketId: target.sourceBucketId,
      bandComputerId,
    });
  }, [bandComputerId, ui.focusMoveCard, ui.pendingCardId]);

  useEffect(() => {
    const target = ui.successFocus;
    if (!target || ui.pendingCardId !== null || pendingFocusFetches > 0) return;
    if (handledSuccessFocusRef.current === target.seq) return;
    const listKey = sessionKeys.forComputer(target.cardComputer).lists();
    if (queryClient.isFetching({ queryKey: listKey }) > 0) return;
    handledSuccessFocusRef.current = target.seq;
    focusMovedBoardLabelTarget({ ...target, bandComputerId });
  }, [bandComputerId, pendingFocusFetches, queryClient, ui.pendingCardId, ui.successFocus]);

  useEffect(() => {
    if (!ui.draggingCard) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        clearDragging();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [clearDragging, ownerKey, ui.draggingCard]);
}

export async function runDirectBoardLabelMove(options: {
  card: SessionPayload;
  plan: Exclude<BoardLabelDropPlan, { kind: "noop" | "refuse" | "remote_create" }>;
  targetColumn?: SessionBoardLabelColumnIdentity;
  /** Column the card leaves; a Multiple-group root shows in one column per value. */
  sourceColumn?: SessionBoardLabelColumnIdentity;
  normalizedComputer: ComputerId;
  activeSources: readonly SessionLabelSourceCatalog[];
  isSourceAccessible: boolean;
  facet: SharedLabelFacet | undefined;
  columns: readonly SessionBoardLabelColumnIdentity[];
  mutations: ReturnType<typeof useSessionRootLabelsMutation>;
  queryClient: QueryClient;
  isSameEpoch: () => boolean;
  refetchComputer: (targetComputer: ComputerId, includeCatalogs?: boolean) => Promise<void>;
  updateUi: (patch: Partial<BoardOwnerUiState>) => void;
  setBoardNotice: (notice: { tone: "error" | "status"; text: string } | null) => void;
  nextFocusSeq: () => number;
  completeMoveSuccess: (
    text: string,
    focus: {
      cardId: string;
      cardComputer: ComputerId;
      targetBucketId: string | null;
      sourceBucketId: string | null;
    }
  ) => void;
}): Promise<void> {
  const {
    card,
    plan,
    targetColumn,
    sourceColumn,
    normalizedComputer,
    activeSources,
    isSourceAccessible,
    facet,
    columns,
    mutations,
    queryClient,
    isSameEpoch,
    refetchComputer,
    updateUi,
    setBoardNotice,
    nextFocusSeq,
    completeMoveSuccess,
  } = options;
  const cardComputer = sessionComputerOf(card, normalizedComputer);
  const cardProfile = resolveBoardCardOwnerProfile(card, cardComputer, activeSources);
  if (!cardProfile || !isSourceAccessible) {
    setBoardNotice({
      tone: "error",
      text: m.session_actions_cannot_update_labels_for_this_session_owner(
        {},
        { locale: getLocale() }
      ),
    });
    return;
  }
  const sourceBucketId = sourceColumn
    ? sourceColumn.bucketId
    : resolveBoardSourceBucketId({
        card,
        cardComputer,
        fallbackProfileId: cardProfile,
        facet,
        columns,
      });
  const targetBucketId = resolveBoardTargetBucketId({
    card,
    cardComputer,
    fallbackProfileId: cardProfile,
    plan,
    columns,
    targetColumn,
  });
  updateUi({ pendingCardId: card.id, boardNotice: null });
  try {
    await mutations.patchRoot(
      { workspaceId: card.workspace_id ?? "", sessionId: card.id, profile: cardProfile },
      boardLabelMovePatch(plan, card.label_revision ?? "r0"),
      cardComputer
    );
    if (!isSameEpoch()) return;
    await refetchComputer(cardComputer);
    if (!isSameEpoch()) return;
    completeMoveSuccess(`${plan.preview}.`, {
      cardId: card.id,
      cardComputer,
      targetBucketId,
      sourceBucketId,
    });
  } catch (err) {
    if (!isSameEpoch()) return;
    const message =
      err instanceof Error
        ? err.message
        : m.session_actions_couldnt_move_session({}, { locale: getLocale() });
    updateUi({
      boardNotice: { tone: "error", text: message },
      focusMoveCard: { seq: nextFocusSeq(), cardId: card.id, cardComputer, sourceBucketId },
    });
    void queryClient.invalidateQueries({
      queryKey: sessionKeys.forComputer(cardComputer).lists(),
    });
  } finally {
    if (isSameEpoch()) updateUi({ pendingCardId: null });
  }
}
