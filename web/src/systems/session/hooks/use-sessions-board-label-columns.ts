import { useLocale } from "@compozy/i18n/react";
import { useLayoutEffect, useRef, useState } from "react";
import { useQueries, useQueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import {
  clearInvalidatedBoardOwnerUi,
  runDirectBoardLabelMove,
  useBoardLabelDeniedPanes,
  useBoardLabelUiEffects,
} from "./use-board-label-ui-effects";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useAcceptValidatedLabeledHeads } from "./use-labeled-head-acceptance";
import { useSessionRootLabelsMutation } from "./use-session-label-catalog";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import {
  buildBoardLabelColumns,
  type BoardLabelDropPlan,
  type SessionBoardLabelColumnIdentity,
} from "../lib/session-board-label-columns";
import {
  buildRemoteCreatePendingState,
  checkBoardLabelCardSourceAccessible,
  resolveBoardLabelColumnsContext,
  resolveBoardOwnerUiValidity,
  retryBoardLabelFailedSources,
} from "../lib/session-board-label-columns-helpers";
import {
  isRemoteCreateOwnerAccessible,
  planBoardLabelDropForCard,
  resolveBoardLabelFacet,
  runRemoteCreateConfirmation,
} from "../lib/session-board-label-owners";
import {
  boardSourceStatusSummary,
  buildBoardLabelHeadSpecs,
  emptyBoardOwnerUiState,
  evaluateBoardLabelHeadQueries,
  type BoardOwnerUiState,
  type RemoteCreatePendingState,
} from "../lib/session-board-label-query";
import { sessionKeys } from "../lib/query-keys";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { labeledHeadRecoveryQueryOptions } from "../lib/session-labeled-head-denial";
import type { SessionLabelViewState } from "../lib/session-labels-types";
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
  const locale = useLocale();

  const groupRef = labelView.columnGroup;
  const queryClient = useQueryClient();
  const gateStore = useLabeledCatalogGateStore(queryClient, Boolean(groupRef));
  const mutations = useSessionRootLabelsMutation();
  const { normalizedComputer, activeSources, sourceCatalog, profileId, sk, ownerKey } =
    resolveBoardLabelColumnsContext({
      sources: labelSources.sources,
      computerId,
      lens,
      together,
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
  const { deniedSourcesByColumn, reportPaneDeniedSources } = useBoardLabelDeniedPanes(ownerKey);
  const setDraggingCard = (
    draggingCard: SessionPayload | null,
    sourceColumn?: SessionBoardLabelColumnIdentity | null
  ) => {
    updateUi({
      draggingCard,
      draggingSourceColumnKey: draggingCard && sourceColumn ? sourceColumn.key : null,
    });
  };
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
    workspaceId: string;
    sourceColumnKey?: string;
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

  const focusSeqRef = useRef(0);

  useLayoutEffect(() => {
    const invalidate = () => {
      ownerEpochRef.current += 1;
      remoteCreateOpIdRef.current += 1;
      activeRemoteCreateOpRef.current = null;
    };
    invalidate();
    return invalidate;
  }, [ownerKey]);

  useBoardLabelUiEffects({
    ownerKey,
    bandComputerId,
    ui,
    clearDragging: () => {
      setRawUi(prev =>
        prev.ownerKey === ownerKey
          ? { ...prev, draggingCard: null, draggingSourceColumnKey: null, hoverColumnKey: null }
          : prev
      );
    },
  });
  const facet = resolveBoardLabelFacet(
    {
      groupRef,
      facets: labelSources.facets,
      together,
      bandComputerId,
      sourceCatalog,
      activeSources,
      sk,
    },
    locale
  );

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
      ...labeledHeadRecoveryQueryOptions(
        Boolean(gateStore?.isHeadQueryDenied(spec.filters, spec.src.computerId, spec.src.profileId))
      ),
      enabled: spec.enabled,
    })),
  });

  const headEval = evaluateBoardLabelHeadQueries(
    headSpecs,
    headQueries,
    (cid, pid, filters) => gateStore?.evaluateHeadRead(filters, cid, pid) ?? "ok",
    locale
  );
  useAcceptValidatedLabeledHeads(gateStore, headEval.acceptedHeads);
  const { headStatusBySource } = headEval;
  const columns =
    groupRef && facet
      ? buildBoardLabelColumns(
          {
            facet,
            groupRef,
            sourceBuckets: headEval.sourceBuckets,
            missingAxisTotals: headEval.missingAxisTotals,
          },
          locale
        )
      : [];
  const ownerAccessContext = {
    scope,
    matchedWorkspaceIdsByComputer,
    labelSources,
    activeSources,
    headStatusBySource,
    deniedSourcesByColumn,
    offline,
    canOperate,
  };
  const isCardSourceAccessible = (card: SessionPayload, sourceColumnKey?: string) =>
    checkBoardLabelCardSourceAccessible({
      card,
      sourceColumnKey,
      normalizedComputer,
      activeSources,
      facet,
      columns,
      ownerAccessContext,
    });
  const canConfirmRemoteCreate = (
    plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>,
    workspaceId: string,
    sourceColumnKey?: string
  ) =>
    isRemoteCreateOwnerAccessible({
      ...ownerAccessContext,
      plan,
      workspaceId,
      sourceColumnKey,
    });
  const latestAccessRef = useRef(canConfirmRemoteCreate);
  useLayoutEffect(() => {
    latestAccessRef.current = canConfirmRemoteCreate;
    const op = activeRemoteCreateOpRef.current;
    if (
      op &&
      (op.ownerKey !== ownerKey ||
        !canConfirmRemoteCreate(op.plan, op.workspaceId, op.sourceColumnKey))
    ) {
      remoteCreateOpIdRef.current += 1;
      activeRemoteCreateOpRef.current = null;
    }
  });
  const validity = resolveBoardOwnerUiValidity({
    ui,
    canConfirmRemoteCreate,
    isCardSourceAccessible,
  });
  const { activeRemoteCreate, activeDraggingCard } = validity;
  // Permanently clear an invalidated confirmation, drag, and pending card state so reconnect or
  // re-grant cannot resurrect the dialog, active drag, or stuck busy state.
  if (validity.needsClear) {
    setRawUi(prev =>
      clearInvalidatedBoardOwnerUi(
        prev,
        ownerKey,
        validity.clearRemote,
        validity.clearDrag,
        validity.invalidatedCardId
      )
    );
  }

  const sourceStatus = boardSourceStatusSummary(
    labelSources.sources,
    together ? undefined : (bandComputerId ?? normalizedComputer)
  );
  const retryFailedSources = () =>
    retryBoardLabelFailedSources({
      labelSources,
      errorSources: sourceStatus.errorSources,
      queryClient,
      headSpecs,
      headStatusBySource,
      headQueries,
    });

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
    targetColumn?: SessionBoardLabelColumnIdentity,
    sourceColumn?: SessionBoardLabelColumnIdentity
  ) => {
    if (plan.kind === "noop") return;
    if (plan.kind === "refuse") {
      setBoardNotice({ tone: "error", text: plan.reason });
      return;
    }
    const draggedSourceKey =
      ui.draggingCard?.id === card.id ? (ui.draggingSourceColumnKey ?? undefined) : undefined;
    if (plan.kind === "remote_create") {
      setRemoteCreate(
        buildRemoteCreatePendingState({
          card,
          plan,
          sourceColumn,
          draggedSourceKey,
          facet,
          columns,
        })
      );
      return;
    }
    const sourceColumnKey = sourceColumn?.key ?? draggedSourceKey;
    const capturedEpoch = ownerEpochRef.current;
    await runDirectBoardLabelMove({
      card,
      plan,
      targetColumn,
      sourceColumn: sourceColumn ?? columns.find(col => col.key === sourceColumnKey),
      normalizedComputer,
      activeSources,
      isSourceAccessible: isCardSourceAccessible(card, sourceColumnKey),
      facet,
      columns,
      mutations,
      queryClient,
      isSameEpoch: () => ownerEpochRef.current === capturedEpoch,
      refetchComputer,
      updateUi,
      setBoardNotice,
      nextFocusSeq: () => {
        focusSeqRef.current += 1;
        return focusSeqRef.current;
      },
      completeMoveSuccess,
    });
  };

  const handleConfirmRemoteCreate = async () => {
    if (!activeRemoteCreate || activeRemoteCreateOpRef.current !== null) return;
    const capturedEpoch = ownerEpochRef.current;
    const opId = ++remoteCreateOpIdRef.current;
    activeRemoteCreateOpRef.current = {
      id: opId,
      plan: activeRemoteCreate.plan,
      workspaceId: activeRemoteCreate.workspaceId,
      sourceColumnKey: activeRemoteCreate.sourceColumnKey,
      ownerKey,
    };
    try {
      await runRemoteCreateConfirmation({
        activeRemoteCreate,
        facet,
        columns,
        mutations,
        isStillCurrent: () =>
          ownerEpochRef.current === capturedEpoch && remoteCreateOpIdRef.current === opId,
        isOwnerStillAccessible: (plan, workspaceId, sourceColumnKey) =>
          latestAccessRef.current(plan, workspaceId, sourceColumnKey),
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

  /**
   * Plans a move of `card` to `column`. Multiple groups remove only the value of `sourceColumn`;
   * a drag uses the column its card left when no source is given.
   */
  const planFor = (
    card: SessionPayload,
    column: SessionBoardLabelColumnIdentity,
    sourceColumn?: SessionBoardLabelColumnIdentity
  ) =>
    planBoardLabelDropForCard(
      {
        card,
        column,
        sourceColumn:
          sourceColumn ??
          (ui.draggingCard?.id === card.id && ui.draggingSourceColumnKey
            ? columns.find(col => col.key === ui.draggingSourceColumnKey)
            : undefined),
        normalizedComputer,
        bandComputerId,
        facet,
        activeSources,
        labelSources,
        offline,
        canOperate,
      },
      locale
    );

  return {
    groupRef,
    normalizedComputer,
    profileId,
    sourceCatalog,
    activeSources,
    facet,
    columns,
    headStatusBySource,
    headFailedSources: headEval.headFailedSources,
    headDeniedSources: headEval.headDeniedSources,
    sourceStatus,
    retryFailedSources,
    draggingCard: activeDraggingCard,
    setDraggingCard,
    hoverColumnKey: activeDraggingCard ? ui.hoverColumnKey : null,
    setHoverColumnKey,
    pendingCardId: ui.pendingCardId,
    boardNotice: ui.boardNotice,
    setBoardNotice,
    remoteCreate: activeRemoteCreate,
    setRemoteCreate,
    reportPaneDeniedSources,
    planFor,
    executeTransition,
    handleConfirmRemoteCreate,
  };
}
