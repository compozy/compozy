import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useIsFetching, useQueries, useQueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { useSessionRootLabelsMutation } from "./use-session-label-catalog";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import {
  buildBoardLabelColumns,
  planBoardLabelDrop,
  type BoardLabelDropPlan,
  type SessionBoardLabelColumnIdentity,
} from "../lib/session-board-label-columns";
import {
  isRemoteCreateOwnerAccessible,
  resolveBoardCardOwnerProfile,
  resolveBoardLabelActiveSources,
  resolveBoardLabelFacet,
  resolveBoardLabelOwnerKey,
  runRemoteCreateConfirmation,
} from "../lib/session-board-label-owners";
import {
  boardSourceStatusSummary,
  buildBoardLabelHeadSpecs,
  emptyBoardOwnerUiState,
  evaluateBoardLabelHeadQueries,
  focusMovedBoardLabelTarget,
  resolveBoardSourceBucketId,
  resolveBoardTargetBucketId,
  type BoardOwnerUiState,
  type RemoteCreatePendingState,
} from "../lib/session-board-label-query";
import { sessionKeys } from "../lib/query-keys";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { sourceCatalogKey } from "../lib/session-labels-model";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionListFilters, SessionPayload } from "../types";

export type { RemoteCreatePendingState };

export interface UseSessionsBoardLabelColumnsInput {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  computerId?: ComputerId;
  bandComputerId?: ComputerId;
  together?: boolean;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  baseFilters: SessionListFilters;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  offline: boolean;
  canOperate: boolean;
}

export function useSessionsBoardLabelColumns({
  scope,
  lens,
  computerId = LOCAL_COMPUTER_ID,
  bandComputerId,
  together = false,
  labelView,
  labelSources,
  baseFilters,
  matchedWorkspaceIdsByComputer,
  offline,
  canOperate,
}: UseSessionsBoardLabelColumnsInput) {
  const groupRef = labelView.columnGroup;
  const queryClient = useQueryClient();
  const mutations = useSessionRootLabelsMutation();
  const normalizedComputer = normalizeComputerId(computerId);
  const activeSources = resolveBoardLabelActiveSources({
    sources: labelSources.sources,
    computerId: normalizedComputer,
    lens,
    together,
  });
  const sourceCatalog = activeSources.length === 1 ? activeSources[0] : undefined;
  const profileId =
    sourceCatalog?.profileId ??
    (!together && normalizedComputer === LOCAL_COMPUTER_ID && "profile" in lens && lens.profile
      ? lens.profile
      : "");
  const sk = sourceCatalog ? sourceCatalogKey(normalizedComputer, sourceCatalog.profileId) : "";
  const ownerKey = resolveBoardLabelOwnerKey({
    together,
    computerId: normalizedComputer,
    lens,
    activeSources,
  });

  const [rawUi, setRawUi] = useState<BoardOwnerUiState>(() => emptyBoardOwnerUiState(ownerKey));
  // Permanently clear owner-scoped UI state on scope/profile change so reconnect cannot resurrect it.
  if (rawUi.ownerKey !== ownerKey) {
    setRawUi(emptyBoardOwnerUiState(ownerKey));
  }
  const ui = rawUi.ownerKey === ownerKey ? rawUi : emptyBoardOwnerUiState(ownerKey);
  const updateUi = (
    patch: Partial<BoardOwnerUiState> | ((prev: BoardOwnerUiState) => BoardOwnerUiState)
  ) => {
    setRawUi(prev => {
      const base = prev.ownerKey === ownerKey ? prev : emptyBoardOwnerUiState(ownerKey);
      return typeof patch === "function" ? patch(base) : { ...base, ...patch };
    });
  };
  const setDraggingCard = (draggingCard: SessionPayload | null) => updateUi({ draggingCard });
  const setHoverColumnKey = (next: string | null | ((prev: string | null) => string | null)) =>
    updateUi(prev => ({
      ...prev,
      hoverColumnKey: typeof next === "function" ? next(prev.hoverColumnKey) : next,
    }));
  const setBoardNotice = (boardNotice: { tone: "error" | "status"; text: string } | null) =>
    updateUi({ boardNotice });
  const ownerEpochRef = useRef(0);
  const remoteCreateOpIdRef = useRef(0);
  const activeRemoteCreateOpRef = useRef<{
    id: number;
    plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>;
    ownerKey: string;
  } | null>(null);
  const setRemoteCreate = (
    next:
      | RemoteCreatePendingState
      | null
      | ((prev: RemoteCreatePendingState | null) => RemoteCreatePendingState | null)
  ) => {
    if (next === null) {
      remoteCreateOpIdRef.current += 1;
      activeRemoteCreateOpRef.current = null;
    }
    updateUi(prev => {
      const resolved = typeof next === "function" ? next(prev.remoteCreate) : next;
      const clearingId = resolved === null ? prev.remoteCreate?.card.id : undefined;
      return {
        ...prev,
        remoteCreate: resolved,
        ...(clearingId && prev.pendingCardId === clearingId ? { pendingCardId: null } : {}),
      };
    });
  };

  const pendingFocusFetches = useIsFetching({
    queryKey: ui.successFocus
      ? sessionKeys.forComputer(ui.successFocus.cardComputer).lists()
      : ["__board-focus-idle__"],
  });

  const focusSeqRef = useRef(0);
  const handledMoveFocusRef = useRef(0);
  const handledSuccessFocusRef = useRef(0);

  useLayoutEffect(() => {
    ownerEpochRef.current += 1;
    remoteCreateOpIdRef.current += 1;
    activeRemoteCreateOpRef.current = null;
  }, [ownerKey]);

  useEffect(() => {
    const target = ui.focusMoveCard;
    if (!target || ui.pendingCardId !== null) return;
    if (handledMoveFocusRef.current === target.seq) return;
    handledMoveFocusRef.current = target.seq;
    const button = document.querySelector<HTMLElement>(
      `[data-testid="board-label-card-move-${target.cardId}"]`
    );
    button?.focus();
  }, [ui.focusMoveCard, ui.pendingCardId]);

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
        setRawUi(prev =>
          prev.ownerKey === ownerKey ? { ...prev, draggingCard: null, hoverColumnKey: null } : prev
        );
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [ownerKey, ui.draggingCard]);
  const facet = resolveBoardLabelFacet({
    groupRef,
    facets: labelSources.facets,
    together,
    bandComputerId,
    sourceCatalog,
    activeSources,
    sk,
  });

  const headSpecs = buildBoardLabelHeadSpecs({
    activeSources,
    labelView,
    facets: labelSources.facets,
    useCommonSort: together && activeSources.length > 1,
    scope,
    matchedWorkspaceIdsByComputer,
    baseFilters,
    groupRef,
    facet,
  });
  const headQueries = useQueries({
    queries: headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, spec.src.computerId),
      enabled: spec.enabled,
    })),
  });

  const {
    sourceBuckets,
    missingAxisTotals,
    headStatusBySource,
    headFailedSources,
    headDeniedSources,
  } = evaluateBoardLabelHeadQueries(headSpecs, headQueries);
  const canConfirmRemoteCreate = (plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>) =>
    isRemoteCreateOwnerAccessible({
      plan,
      labelSources,
      activeSources,
      headStatusBySource,
      offline,
      canOperate,
    });
  const latestAccessRef = useRef(canConfirmRemoteCreate);
  useLayoutEffect(() => {
    latestAccessRef.current = canConfirmRemoteCreate;
    const op = activeRemoteCreateOpRef.current;
    if (op && (op.ownerKey !== ownerKey || !canConfirmRemoteCreate(op.plan))) {
      remoteCreateOpIdRef.current += 1;
      activeRemoteCreateOpRef.current = null;
    }
  });
  const activeRemoteCreate =
    ui.remoteCreate && canConfirmRemoteCreate(ui.remoteCreate.plan) ? ui.remoteCreate : null;
  // Permanently clear an invalidated confirmation and its pending card state so reconnect or
  // re-grant cannot resurrect the dialog or leave busy state stuck.
  if (ui.remoteCreate !== null && activeRemoteCreate === null) {
    const invalidatedCardId = ui.remoteCreate.card.id;
    setRawUi(prev =>
      prev.ownerKey === ownerKey && prev.remoteCreate !== null
        ? {
            ...prev,
            remoteCreate: null,
            pendingCardId: prev.pendingCardId === invalidatedCardId ? null : prev.pendingCardId,
          }
        : prev
    );
  }
  const columns =
    groupRef && facet
      ? buildBoardLabelColumns({ facet, groupRef, sourceBuckets, missingAxisTotals })
      : [];

  const sourceStatus = boardSourceStatusSummary(
    labelSources.sources,
    together ? undefined : (bandComputerId ?? normalizedComputer)
  );
  const retryFailedSources = () => {
    const retryCatalog = (
      labelSources as SessionLabelSourcesModel & { retrySource?: (key: string) => void }
    ).retrySource;
    for (const src of sourceStatus.errorSources) {
      const key = sourceCatalogKey(src.computerId, src.profileId);
      retryCatalog?.(key);
      void queryClient.refetchQueries({
        queryKey: sessionKeys.forComputer(src.computerId).labelCatalogForProfile(src.profileId),
      });
    }
    headSpecs.forEach((spec, index) => {
      const status = headStatusBySource.get(spec.sk);
      if (spec.enabled && status?.error && !status.denied) void headQueries[index]?.refetch();
    });
  };

  const refetchComputer = async (targetComputer: ComputerId, includeCatalogs = false) => {
    if (includeCatalogs) {
      await queryClient.refetchQueries({
        queryKey: sessionKeys.forComputer(targetComputer).labelCatalogs(),
      });
    }
    await queryClient.refetchQueries({
      queryKey: sessionKeys.forComputer(targetComputer).lists(),
    });
  };

  const completeMoveSuccess = (
    text: string,
    focus: {
      cardId: string;
      cardComputer: ComputerId;
      targetBucketId: string | null;
      sourceBucketId: string | null;
    },
    clearRemoteCreate = false
  ) => {
    focusSeqRef.current += 1;
    updateUi({
      ...(clearRemoteCreate ? { remoteCreate: null } : {}),
      boardNotice: { tone: "status", text },
      successFocus: { seq: focusSeqRef.current, ...focus },
    });
  };

  const executeTransition = async (
    card: SessionPayload,
    plan: BoardLabelDropPlan,
    targetColumn?: SessionBoardLabelColumnIdentity
  ) => {
    if (plan.kind === "noop") return;
    if (plan.kind === "refuse") {
      setBoardNotice({ tone: "error", text: plan.reason });
      return;
    }
    if (plan.kind === "remote_create") {
      setRemoteCreate({
        card,
        rootId: card.id,
        workspaceId: card.workspace_id ?? "",
        plan,
      });
      return;
    }
    const capturedEpoch = ownerEpochRef.current;
    const cardComputer = sessionComputerOf(card, normalizedComputer);
    const cardProfile = resolveBoardCardOwnerProfile(card, cardComputer, activeSources);
    const cardSk = cardProfile ? sourceCatalogKey(cardComputer, cardProfile) : "";
    const cardCatalog = cardSk ? labelSources.bySourceKey.get(cardSk) : undefined;
    const isAuthorizedOwner =
      Boolean(cardProfile) &&
      Boolean(cardCatalog) &&
      cardCatalog!.status === "ok" &&
      cardCatalog!.canManage !== false &&
      activeSources.some(src => sourceCatalogKey(src.computerId, src.profileId) === cardSk);
    if (!cardProfile || !isAuthorizedOwner) {
      setBoardNotice({ tone: "error", text: "Cannot update labels for this session owner." });
      return;
    }
    const sourceBucketId = resolveBoardSourceBucketId({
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
        {
          workspaceId: card.workspace_id ?? "",
          sessionId: card.id,
          profile: cardProfile,
        },
        plan.kind === "clear"
          ? {
              expected_revision: card.label_revision ?? "r0",
              catalog_revision: plan.catalogRevision,
              clear_group: plan.groupId,
            }
          : {
              expected_revision: card.label_revision ?? "r0",
              catalog_revision: plan.catalogRevision,
              add: [plan.labelId],
            },
        cardComputer
      );
      if (ownerEpochRef.current !== capturedEpoch) return;
      await refetchComputer(cardComputer);
      if (ownerEpochRef.current !== capturedEpoch) return;
      completeMoveSuccess(`${plan.preview}.`, {
        cardId: card.id,
        cardComputer,
        targetBucketId,
        sourceBucketId,
      });
    } catch (err) {
      if (ownerEpochRef.current !== capturedEpoch) return;
      const message = err instanceof Error ? err.message : "Couldn't move session.";
      focusSeqRef.current += 1;
      updateUi({
        boardNotice: { tone: "error", text: message },
        focusMoveCard: { seq: focusSeqRef.current, cardId: card.id },
      });
      void queryClient.invalidateQueries({
        queryKey: sessionKeys.forComputer(cardComputer).lists(),
      });
    } finally {
      if (ownerEpochRef.current === capturedEpoch) {
        updateUi({ pendingCardId: null });
      }
    }
  };

  const handleConfirmRemoteCreate = async () => {
    if (!activeRemoteCreate || activeRemoteCreateOpRef.current !== null) return;
    const capturedEpoch = ownerEpochRef.current;
    const opId = ++remoteCreateOpIdRef.current;
    activeRemoteCreateOpRef.current = { id: opId, plan: activeRemoteCreate.plan, ownerKey };
    try {
      await runRemoteCreateConfirmation({
        activeRemoteCreate,
        facet,
        columns,
        mutations,
        isStillCurrent: () =>
          ownerEpochRef.current === capturedEpoch && remoteCreateOpIdRef.current === opId,
        isOwnerStillAccessible: plan => latestAccessRef.current(plan),
        refetchComputer,
        updateUi,
        setRemoteCreate,
        completeMoveSuccess,
      });
    } finally {
      if (activeRemoteCreateOpRef.current?.id === opId) {
        activeRemoteCreateOpRef.current = null;
      }
    }
  };

  const planFor = (
    card: SessionPayload,
    column: SessionBoardLabelColumnIdentity
  ): BoardLabelDropPlan => {
    if (!facet) return { kind: "noop" };
    const cardComputer = sessionComputerOf(card, normalizedComputer);
    const cardProfile = resolveBoardCardOwnerProfile(card, cardComputer, activeSources);
    if (!cardProfile) {
      return { kind: "refuse", reason: "Session profile owner is unavailable." };
    }
    const cardSk = sourceCatalogKey(cardComputer, cardProfile);
    const cardCatalog = labelSources.bySourceKey.get(cardSk);
    const inScope = activeSources.some(
      src => sourceCatalogKey(src.computerId, src.profileId) === cardSk
    );
    return planBoardLabelDrop({
      card,
      cardComputerId: cardComputer,
      cardProfileId: cardProfile,
      sourceCatalog: inScope ? cardCatalog : undefined,
      destinationGroupFacet: facet,
      targetColumn: column,
      targetBandComputerId: bandComputerId,
      offline: offline || cardCatalog?.status === "offline",
      canOperate: canOperate && cardCatalog?.canManage !== false,
    });
  };

  return {
    groupRef,
    normalizedComputer,
    profileId,
    sourceCatalog,
    activeSources,
    facet,
    columns,
    headStatusBySource,
    headFailedSources,
    headDeniedSources,
    sourceStatus,
    retryFailedSources,
    draggingCard: ui.draggingCard,
    setDraggingCard,
    hoverColumnKey: ui.hoverColumnKey,
    setHoverColumnKey,
    pendingCardId: ui.pendingCardId,
    boardNotice: ui.boardNotice,
    setBoardNotice,
    remoteCreate: activeRemoteCreate,
    setRemoteCreate,
    planFor,
    executeTransition,
    handleConfirmRemoteCreate,
  };
}
