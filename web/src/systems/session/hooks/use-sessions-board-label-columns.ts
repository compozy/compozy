import { useCallback, useEffect, useRef, useState } from "react";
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
import { findFacetByGroupRef, sourceCatalogKey } from "../lib/session-labels-model";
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
  const facet = groupRef ? findFacetByGroupRef(labelSources.facets, groupRef) : undefined;
  const activeSources: readonly SessionLabelSourceCatalog[] = together
    ? labelSources.sources.filter(src => src.status === "ok" || src.status === "offline")
    : sourceCatalog
      ? [sourceCatalog]
      : [];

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

  const executeTransition = useCallback(
    async (card: SessionPayload, plan: BoardLabelDropPlan) => {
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
        setBoardNotice({ tone: "status", text: `${plan.preview}.` });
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
    },
    [mutations, normalizedComputer, profileId, queryClient]
  );

  const handleConfirmRemoteCreate = useCallback(async () => {
    if (!remoteCreate) return;
    const capturedEpoch = ownerEpochRef.current;
    const { card, plan, createdLabelId, createdCatalogRevision } = remoteCreate;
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
        setRemoteCreate(null);
        setBoardNotice({
          tone: "status",
          text: `Moved to ${plan.proposedName} on ${plan.computerName}.`,
        });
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
  }, [mutations, remoteCreate]);

  const sourceBuckets = new Map<string, readonly SessionLabelBucket[]>();
  headSpecs.forEach((spec, index) => {
    const buckets = headQueries[index]?.data?.label_buckets;
    if (buckets) sourceBuckets.set(spec.sk, buckets);
  });
  const columns =
    groupRef && facet ? buildBoardLabelColumns({ facet, groupRef, sourceBuckets }) : [];

  const planFor = (
    card: SessionPayload,
    column: SessionBoardLabelColumnIdentity
  ): BoardLabelDropPlan =>
    facet
      ? planBoardLabelDrop({
          card,
          cardComputerId: sessionComputerOf(card, normalizedComputer),
          cardProfileId: card.profile_name || profileId,
          sourceCatalog: labelSources.bySourceKey.get(
            sourceCatalogKey(
              sessionComputerOf(card, normalizedComputer),
              card.profile_name || profileId
            )
          ),
          destinationGroupFacet: facet,
          targetColumn: column,
          targetBandComputerId: bandComputerId,
          offline,
          canOperate,
        })
      : { kind: "noop" };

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
