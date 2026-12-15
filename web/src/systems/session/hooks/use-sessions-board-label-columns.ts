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
  boardSourceStatusSummary,
  emptyBoardOwnerUiState,
  evaluateBoardLabelHeadQueries,
  focusMovedBoardLabelTarget,
  reconcileRemoteCreateRetry,
  resolveBoardLabelFacet,
  resolveBoardSourceBucketId,
  resolveBoardTargetBucketId,
  scopeLabelBoardFilters,
  type BoardOwnerUiState,
  type RemoteCreatePendingState,
} from "../lib/session-board-label-query";
import { sessionKeys } from "../lib/query-keys";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { sourceCatalogKey } from "../lib/session-labels-model";
import { compileLabelReadForSource } from "../lib/session-labels-query-model";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "../lib/session-labels-types";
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
  const profileId =
    "profile" in lens && lens.profile ? lens.profile : (groupRef?.profileId ?? "default");
  const sk = sourceCatalogKey(normalizedComputer, profileId);

  const [rawUi, setRawUi] = useState<BoardOwnerUiState>(() => emptyBoardOwnerUiState(sk));
  const ui = rawUi.ownerKey === sk ? rawUi : emptyBoardOwnerUiState(sk);
  const updateUi = (
    patch: Partial<BoardOwnerUiState> | ((prev: BoardOwnerUiState) => BoardOwnerUiState)
  ) => {
    setRawUi(prev => {
      const base = prev.ownerKey === sk ? prev : emptyBoardOwnerUiState(sk);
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
  const setRemoteCreate = (
    next:
      | RemoteCreatePendingState
      | null
      | ((prev: RemoteCreatePendingState | null) => RemoteCreatePendingState | null)
  ) =>
    updateUi(prev => ({
      ...prev,
      remoteCreate: typeof next === "function" ? next(prev.remoteCreate) : next,
    }));

  const pendingFocusFetches = useIsFetching({
    queryKey: ui.successFocus
      ? sessionKeys.forComputer(ui.successFocus.cardComputer).lists()
      : ["__board-focus-idle__"],
  });

  const ownerEpochRef = useRef(0);
  const focusSeqRef = useRef(0);
  const handledMoveFocusRef = useRef(0);
  const handledSuccessFocusRef = useRef(0);

  useLayoutEffect(() => {
    ownerEpochRef.current += 1;
  }, [sk]);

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
          prev.ownerKey === sk ? { ...prev, draggingCard: null, hoverColumnKey: null } : prev
        );
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [sk, ui.draggingCard]);
  const sourceCatalog = labelSources.bySourceKey.get(sk);
  const activeSources: readonly SessionLabelSourceCatalog[] = together
    ? labelSources.sources.filter(src => src.status === "ok" || src.status === "offline")
    : sourceCatalog
      ? [sourceCatalog]
      : [];
  const facet = resolveBoardLabelFacet({
    groupRef,
    facets: labelSources.facets,
    together,
    bandComputerId,
    sourceCatalog,
    sk,
  });

  const useCommonSort = together && activeSources.length > 1;
  const headSpecs = activeSources.map(src => {
    const compiled = compileLabelReadForSource({
      view: labelView,
      facets: labelSources.facets,
      source: src,
      mode: "board",
      useCommonSortOrder: useCommonSort,
    });
    const scoped = scopeLabelBoardFilters({
      source: src,
      scope,
      matchedWorkspaceIdsByComputer,
      baseFilters,
      compiled,
      extra: {
        limit: 1,
        label_view: "threads",
        ...(compiled.missingGroupingAxis ? { skip_total: false } : {}),
      },
    });
    return {
      src,
      sk: sourceCatalogKey(src.computerId, src.profileId),
      compiled,
      emptyRemoteMatch: scoped.emptyRemoteMatch,
      filters: scoped.filters,
      enabled:
        Boolean(groupRef && facet) &&
        src.status === "ok" &&
        !compiled.blockedByCatalog &&
        !compiled.impossible &&
        !scoped.emptyRemoteMatch &&
        scope !== null,
    };
  });
  const headQueries = useQueries({
    queries: headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, spec.src.computerId),
      enabled: spec.enabled,
    })),
  });

  const { sourceBuckets, missingAxisTotals, headStatusBySource, headFailedSources } =
    evaluateBoardLabelHeadQueries(headSpecs, headQueries);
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
      if (status?.error) void headQueries[index]?.refetch();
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
      setRemoteCreate({ card, plan });
      return;
    }
    const capturedEpoch = ownerEpochRef.current;
    const cardComputer = sessionComputerOf(card, normalizedComputer);
    const sourceBucketId = resolveBoardSourceBucketId({
      card,
      cardComputer,
      fallbackProfileId: profileId,
      facet,
      columns,
    });
    const targetBucketId = resolveBoardTargetBucketId({
      card,
      cardComputer,
      fallbackProfileId: profileId,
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
          profile: card.profile_name || profileId,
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
    if (!ui.remoteCreate) return;
    const capturedEpoch = ownerEpochRef.current;
    const { card, plan, createdLabelId, createdCatalogRevision } = ui.remoteCreate;
    const sourceBucketId = resolveBoardSourceBucketId({
      card,
      cardComputer: plan.computerId,
      fallbackProfileId: profileId,
      facet,
      columns,
    });
    const targetBucketId =
      columns.find(col => col.bucketId !== null && col.label === plan.proposedName)?.bucketId ??
      null;
    updateUi({ pendingCardId: card.id });

    if (createdLabelId && createdCatalogRevision) {
      try {
        const reconciled = await reconcileRemoteCreateRetry({
          workspaceId: card.workspace_id ?? "",
          sessionId: card.id,
          computerId: plan.computerId,
          computerName: plan.computerName,
          profileId: plan.profileId,
          groupId: plan.groupId,
          proposedName: plan.proposedName,
          createdLabelId,
          fallbackRootRevision: card.label_revision ?? "r0",
          fallbackCatalogRevision: createdCatalogRevision,
        });
        if (ownerEpochRef.current !== capturedEpoch) return;
        if (!reconciled.ok) {
          setRemoteCreate(prev => (prev ? { ...prev, error: reconciled.error } : null));
          return;
        }
        await mutations.patchRoot(
          {
            workspaceId: card.workspace_id ?? "",
            sessionId: card.id,
            profile: plan.profileId,
          },
          {
            expected_revision: reconciled.expectedRootRevision,
            catalog_revision: reconciled.expectedCatalogRevision,
            add: [reconciled.labelId],
          },
          plan.computerId
        );
        if (ownerEpochRef.current !== capturedEpoch) return;
        await refetchComputer(plan.computerId, true);
        if (ownerEpochRef.current !== capturedEpoch) return;
        completeMoveSuccess(
          `Moved to ${plan.proposedName} on ${plan.computerName}.`,
          { cardId: card.id, cardComputer: plan.computerId, targetBucketId, sourceBucketId },
          true
        );
      } catch (err) {
        if (ownerEpochRef.current !== capturedEpoch) return;
        const msg = err instanceof Error ? err.message : "Assignment failed. Try again.";
        setRemoteCreate(prev => (prev ? { ...prev, error: msg } : null));
      } finally {
        if (ownerEpochRef.current === capturedEpoch) updateUi({ pendingCardId: null });
      }
      return;
    }

    const result = await mutations.createAndApply({
      scope: { workspaceId: card.workspace_id ?? "", sessionId: card.id, profile: plan.profileId },
      computerId: plan.computerId,
      expectedCatalogRevision: plan.catalogRevision,
      expectedRootRevision: card.label_revision ?? "r0",
      name: plan.proposedName,
      color: plan.proposedColor,
      groupId: plan.groupId,
    });
    if (ownerEpochRef.current !== capturedEpoch) return;
    if (!result.createError && !result.applyError) {
      await refetchComputer(plan.computerId, true);
    }
    if (ownerEpochRef.current !== capturedEpoch) return;
    updateUi({ pendingCardId: null });

    if (result.createError) {
      setRemoteCreate(prev => (prev ? { ...prev, error: result.createError!.message } : null));
      return;
    }
    if (result.applyError && result.createdLabel && result.newCatalogRevision) {
      setRemoteCreate(prev =>
        prev
          ? {
              ...prev,
              createdLabelId: result.createdLabel!.id,
              createdCatalogRevision: result.newCatalogRevision!,
              error: `${result.createdLabel!.name} was created on ${plan.computerName}, but assigning it failed: ${result.applyError!.message}`,
            }
          : null
      );
      return;
    }
    completeMoveSuccess(
      `Created ${plan.proposedName} on ${plan.computerName} and moved session.`,
      { cardId: card.id, cardComputer: plan.computerId, targetBucketId, sourceBucketId },
      true
    );
  };

  const planFor = (
    card: SessionPayload,
    column: SessionBoardLabelColumnIdentity
  ): BoardLabelDropPlan => {
    if (!facet) return { kind: "noop" };
    const cardComputer = sessionComputerOf(card, normalizedComputer);
    const cardProfile = card.profile_name || profileId;
    const cardCatalog = labelSources.bySourceKey.get(sourceCatalogKey(cardComputer, cardProfile));
    return planBoardLabelDrop({
      card,
      cardComputerId: cardComputer,
      cardProfileId: cardProfile,
      sourceCatalog: cardCatalog,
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
    sourceStatus,
    retryFailedSources,
    draggingCard: ui.draggingCard,
    setDraggingCard,
    hoverColumnKey: ui.hoverColumnKey,
    setHoverColumnKey,
    pendingCardId: ui.pendingCardId,
    boardNotice: ui.boardNotice,
    setBoardNotice,
    remoteCreate: ui.remoteCreate,
    setRemoteCreate,
    planFor,
    executeTransition,
    handleConfirmRemoteCreate,
  };
}
