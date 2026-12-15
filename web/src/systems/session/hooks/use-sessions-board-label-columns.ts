import { useEffect, useRef, useState } from "react";
import { useQueries, useQueryClient } from "@tanstack/react-query";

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
import { sessionKeys } from "../lib/query-keys";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  sourceCatalogKey,
} from "../lib/session-labels-model";
import { compileLabelReadForSource } from "../lib/session-labels-query-model";
import type {
  SessionLabelBucket,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../lib/session-labels-types";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionListFilters, SessionPayload } from "../types";

export interface RemoteCreatePendingState {
  card: SessionPayload;
  plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>;
  createdLabelId?: string;
  createdCatalogRevision?: string;
  error?: string;
}

export interface UseSessionsBoardLabelColumnsInput {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  computerId?: ComputerId;
  bandComputerId?: ComputerId;
  /** True in All computers + Together mode so every linked computer's catalogs merge into one row of columns. */
  together?: boolean;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  baseFilters: SessionListFilters;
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
  offline,
  canOperate,
}: UseSessionsBoardLabelColumnsInput) {
  const groupRef = labelView.columnGroup;
  const queryClient = useQueryClient();
  const mutations = useSessionRootLabelsMutation();
  const [draggingCard, setDraggingCard] = useState<SessionPayload | null>(null);
  const [hoverColumnKey, setHoverColumnKey] = useState<string | null>(null);
  const [pendingCardId, setPendingCardId] = useState<string | null>(null);
  const [focusMoveCardId, setFocusMoveCardId] = useState<string | null>(null);
  const [successFocus, setSuccessFocus] = useState<{
    cardId: string;
    targetBucketId: string | null;
    sourceBucketId: string | null;
  } | null>(null);
  const [boardNotice, setBoardNotice] = useState<{ tone: "error" | "status"; text: string } | null>(
    null
  );
  const [remoteCreate, setRemoteCreate] = useState<RemoteCreatePendingState | null>(null);

  const normalizedComputer = normalizeComputerId(computerId);
  const profileId =
    "profile" in lens && lens.profile ? lens.profile : (groupRef?.profileId ?? "default");
  const sk = sourceCatalogKey(normalizedComputer, profileId);
  const ownerEpochRef = useRef(0);
  const prevOwnerKeyRef = useRef(sk);
  if (prevOwnerKeyRef.current !== sk) {
    prevOwnerKeyRef.current = sk;
    ownerEpochRef.current += 1;
  }

  useEffect(() => {
    setDraggingCard(null);
    setHoverColumnKey(null);
    setPendingCardId(null);
    setFocusMoveCardId(null);
    setSuccessFocus(null);
    setRemoteCreate(null);
    setBoardNotice(null);
  }, [sk]);

  useEffect(() => {
    if (!focusMoveCardId || pendingCardId !== null) return;
    const targetId = focusMoveCardId;
    setFocusMoveCardId(null);
    const button = document.querySelector<HTMLElement>(
      `[data-testid="board-label-card-move-${targetId}"]`
    );
    button?.focus();
  }, [focusMoveCardId, pendingCardId]);

  useEffect(() => {
    if (!successFocus || pendingCardId !== null) return;
    const { cardId, targetBucketId, sourceBucketId } = successFocus;
    setSuccessFocus(null);
    const bandRoot = bandComputerId
      ? document.querySelector(`[data-testid="sessions-board-label-band-${bandComputerId}"]`)
      : document;
    const root = bandRoot ?? document;
    const destCol = root.querySelector(
      `[data-testid="board-label-column-${targetBucketId ?? "none"}"]`
    );
    const movedTarget =
      destCol?.querySelector<HTMLElement>(`[data-testid="board-label-card-move-${cardId}"]`) ??
      destCol?.querySelector<HTMLElement>(`[data-testid="session-board-card-${cardId}"]`);
    if (movedTarget) {
      movedTarget.focus();
      return;
    }
    const sourceHeading =
      root.querySelector<HTMLElement>(
        `[data-testid="board-label-column-heading-${sourceBucketId ?? "none"}"]`
      ) ??
      root.querySelector<HTMLElement>(
        `[data-testid="board-label-column-${sourceBucketId ?? "none"}"] header button`
      );
    sourceHeading?.focus();
  }, [bandComputerId, pendingCardId, successFocus]);

  useEffect(() => {
    if (!draggingCard) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        setDraggingCard(null);
        setHoverColumnKey(null);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [draggingCard]);
  const sourceCatalog = labelSources.bySourceKey.get(sk);
  const activeSources: readonly SessionLabelSourceCatalog[] = together
    ? labelSources.sources.filter(src => src.status === "ok" || src.status === "offline")
    : sourceCatalog
      ? [sourceCatalog]
      : [];
  const sharedFacet = groupRef ? findFacetByGroupRef(labelSources.facets, groupRef) : undefined;
  const ownerOnlyFacet =
    !together && bandComputerId !== undefined && sourceCatalog
      ? (() => {
          const ownGroupId = sharedFacet?.bySource.get(sk)?.group?.id ?? null;
          const ownFacets = buildSharedLabelFacets([sourceCatalog]);
          return (
            (ownGroupId
              ? ownFacets.find(candidate => candidate.group?.id === ownGroupId)
              : undefined) ?? findFacetByGroupRef(ownFacets, groupRef)
          );
        })()
      : undefined;
  const facet = ownerOnlyFacet ?? sharedFacet;

  const headSpecs = activeSources.map(src => {
    const compiled = compileLabelReadForSource({
      view: labelView,
      facets: labelSources.facets,
      source: src,
      mode: "board",
      useCommonSortOrder: false,
    });
    const headScope: DataScope | null =
      src.computerId === LOCAL_COMPUTER_ID
        ? scope
        : scope?.kind === "user"
          ? scope
          : { kind: "all" };
    const headFilters: SessionListFilters = sessionCatalogScopedFilters(
      headScope,
      { ...baseFilters, ...compiled.params, limit: 1, label_view: "threads" },
      { profile: src.profileId }
    );
    return {
      src,
      sk: sourceCatalogKey(src.computerId, src.profileId),
      filters: headFilters,
      enabled:
        Boolean(groupRef && facet) &&
        src.status === "ok" &&
        !compiled.blockedByCatalog &&
        !compiled.impossible &&
        scope !== null,
    };
  });
  const headQueries = useQueries({
    queries: headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, spec.src.computerId),
      enabled: spec.enabled,
    })),
  });

  const sourceBuckets = new Map<string, readonly SessionLabelBucket[]>();
  headSpecs.forEach((spec, index) => {
    const buckets = headQueries[index]?.data?.label_buckets;
    if (buckets) sourceBuckets.set(spec.sk, buckets);
  });
  const columns =
    groupRef && facet ? buildBoardLabelColumns({ facet, groupRef, sourceBuckets }) : [];

  const resolveSourceBucketId = (card: SessionPayload, cardComputer: ComputerId): string | null => {
    const cardSk = sourceCatalogKey(cardComputer, card.profile_name || profileId);
    const localGroupId = facet?.bySource.get(cardSk)?.group?.id ?? null;
    const currentInGroup = localGroupId
      ? (card.session_labels ?? []).find(label => label.group_id === localGroupId)
      : undefined;
    if (!currentInGroup) return null;
    const matchedCol = columns.find(
      col => col.bucketId !== null && col.sourceLabelId.get(cardSk) === currentInGroup.id
    );
    return matchedCol?.bucketId ?? currentInGroup.id;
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
    const sourceBucketId = resolveSourceBucketId(card, cardComputer);
    const targetBucketId =
      targetColumn !== undefined
        ? targetColumn.bucketId
        : plan.kind === "clear"
          ? null
          : (columns.find(
              col =>
                col.bucketId !== null &&
                col.sourceLabelId.get(
                  sourceCatalogKey(cardComputer, card.profile_name || profileId)
                ) === plan.labelId
            )?.bucketId ?? plan.labelId);
    setPendingCardId(card.id);
    setBoardNotice(null);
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
      await queryClient.refetchQueries({
        queryKey: sessionKeys.forComputer(cardComputer).lists(),
      });
      if (ownerEpochRef.current !== capturedEpoch) return;
      setBoardNotice({ tone: "status", text: `${plan.preview}.` });
      setSuccessFocus({ cardId: card.id, targetBucketId, sourceBucketId });
    } catch (err) {
      if (ownerEpochRef.current !== capturedEpoch) return;
      const message = err instanceof Error ? err.message : "Couldn't move session.";
      setBoardNotice({ tone: "error", text: message });
      void queryClient.invalidateQueries({
        queryKey: sessionKeys.forComputer(cardComputer).lists(),
      });
      setFocusMoveCardId(card.id);
    } finally {
      if (ownerEpochRef.current === capturedEpoch) {
        setPendingCardId(null);
      }
    }
  };

  const handleConfirmRemoteCreate = async () => {
    if (!remoteCreate) return;
    const capturedEpoch = ownerEpochRef.current;
    const { card, plan, createdLabelId, createdCatalogRevision } = remoteCreate;
    const sourceBucketId = resolveSourceBucketId(card, plan.computerId);
    const targetBucketId =
      columns.find(col => col.bucketId !== null && col.label === plan.proposedName)?.bucketId ??
      null;
    setPendingCardId(card.id);

    if (createdLabelId && createdCatalogRevision) {
      try {
        await mutations.patchRoot(
          {
            workspaceId: card.workspace_id ?? "",
            sessionId: card.id,
            profile: plan.profileId,
          },
          {
            expected_revision: card.label_revision ?? "r0",
            catalog_revision: createdCatalogRevision,
            add: [createdLabelId],
          },
          plan.computerId
        );
        if (ownerEpochRef.current !== capturedEpoch) return;
        await queryClient.refetchQueries({
          queryKey: sessionKeys.forComputer(plan.computerId).lists(),
        });
        if (ownerEpochRef.current !== capturedEpoch) return;
        setRemoteCreate(null);
        setBoardNotice({
          tone: "status",
          text: `Moved to ${plan.proposedName} on ${plan.computerName}.`,
        });
        setSuccessFocus({ cardId: card.id, targetBucketId, sourceBucketId });
      } catch (err) {
        if (ownerEpochRef.current !== capturedEpoch) return;
        setRemoteCreate(prev =>
          prev
            ? {
                ...prev,
                error: err instanceof Error ? err.message : "Assignment failed. Try again.",
              }
            : null
        );
      } finally {
        if (ownerEpochRef.current === capturedEpoch) {
          setPendingCardId(null);
        }
      }
      return;
    }

    const result = await mutations.createAndApply({
      scope: {
        workspaceId: card.workspace_id ?? "",
        sessionId: card.id,
        profile: plan.profileId,
      },
      computerId: plan.computerId,
      expectedCatalogRevision: plan.catalogRevision,
      expectedRootRevision: card.label_revision ?? "r0",
      name: plan.proposedName,
      color: plan.proposedColor,
      groupId: plan.groupId,
    });
    if (ownerEpochRef.current !== capturedEpoch) return;
    if (!result.createError && !result.applyError) {
      await queryClient.refetchQueries({
        queryKey: sessionKeys.forComputer(plan.computerId).labelCatalogs(),
      });
      await queryClient.refetchQueries({
        queryKey: sessionKeys.forComputer(plan.computerId).lists(),
      });
    }
    if (ownerEpochRef.current !== capturedEpoch) return;
    setPendingCardId(null);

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
    setRemoteCreate(null);
    setBoardNotice({
      tone: "status",
      text: `Created ${plan.proposedName} on ${plan.computerName} and moved session.`,
    });
    setSuccessFocus({ cardId: card.id, targetBucketId, sourceBucketId });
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
    draggingCard,
    setDraggingCard,
    hoverColumnKey,
    setHoverColumnKey,
    pendingCardId,
    boardNotice,
    setBoardNotice,
    remoteCreate,
    setRemoteCreate,
    planFor,
    executeTransition,
    handleConfirmRemoteCreate,
  };
}
