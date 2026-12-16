import type { QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "./session-board-label-columns";
import {
  isBoardOwnerSourceAccessible,
  resolveBoardCardOwnerProfile,
  resolveBoardLabelActiveSources,
  resolveBoardLabelOwnerKey,
} from "./session-board-label-owners";
import {
  resolveBoardSourceColumnKey,
  type BoardOwnerUiState,
  type HeadBucketStatus,
  type RemoteCreatePendingState,
} from "./session-board-label-query";
import { sessionKeys } from "./query-keys";
import { sourceCatalogKey, type SharedLabelFacet } from "./session-labels-model";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import { sessionComputerOf } from "./session-row-ref";
import type { SessionPayload } from "../types";

export interface BoardOwnerAccessContext {
  scope: DataScope | null;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  labelSources: SessionLabelSourcesModel;
  activeSources: readonly SessionLabelSourceCatalog[];
  headStatusBySource: ReadonlyMap<string, HeadBucketStatus>;
  deniedSourcesByColumn: ReadonlyMap<string, ReadonlySet<string>>;
  offline: boolean;
  canOperate: boolean;
}

export function resolveBoardLabelColumnsContext(input: {
  sources: readonly SessionLabelSourceCatalog[];
  computerId: ComputerId;
  lens: ProfileScopeParams;
  together: boolean;
}) {
  const { sources, computerId, lens, together } = input;
  const normalizedComputer = normalizeComputerId(computerId);
  const activeSources = resolveBoardLabelActiveSources({
    sources,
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
  return { normalizedComputer, activeSources, sourceCatalog, profileId, sk, ownerKey };
}

export function checkBoardLabelCardSourceAccessible(input: {
  card: SessionPayload;
  sourceColumnKey?: string;
  normalizedComputer: ComputerId;
  activeSources: readonly SessionLabelSourceCatalog[];
  facet: SharedLabelFacet | undefined;
  columns: readonly SessionBoardLabelColumnIdentity[];
  ownerAccessContext: BoardOwnerAccessContext;
}): boolean {
  const {
    card,
    sourceColumnKey,
    normalizedComputer,
    activeSources,
    facet,
    columns,
    ownerAccessContext,
  } = input;
  const cardComputer = sessionComputerOf(card, normalizedComputer);
  const cardProfile = resolveBoardCardOwnerProfile(card, cardComputer, activeSources);
  if (!cardProfile) return false;
  const resolvedSourceKey =
    sourceColumnKey ??
    resolveBoardSourceColumnKey({
      card,
      cardComputer,
      fallbackProfileId: cardProfile,
      facet,
      columns,
    });
  return isBoardOwnerSourceAccessible({
    ...ownerAccessContext,
    computerId: cardComputer,
    profileId: cardProfile,
    workspaceId: card.workspace_id ?? "",
    sourceColumnKey: resolvedSourceKey,
  });
}

export function resolveBoardOwnerUiValidity(input: {
  ui: BoardOwnerUiState;
  canConfirmRemoteCreate: (
    plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>,
    workspaceId: string,
    sourceColumnKey?: string
  ) => boolean;
  isCardSourceAccessible: (card: SessionPayload, sourceColumnKey?: string) => boolean;
}) {
  const { ui, canConfirmRemoteCreate, isCardSourceAccessible } = input;
  const activeRemoteCreate =
    ui.remoteCreate &&
    canConfirmRemoteCreate(
      ui.remoteCreate.plan,
      ui.remoteCreate.workspaceId,
      ui.remoteCreate.sourceColumnKey
    )
      ? ui.remoteCreate
      : null;
  const activeDraggingCard =
    ui.draggingCard &&
    isCardSourceAccessible(ui.draggingCard, ui.draggingSourceColumnKey ?? undefined)
      ? ui.draggingCard
      : null;
  const clearRemote = ui.remoteCreate !== null && activeRemoteCreate === null;
  const clearDrag = ui.draggingCard !== null && activeDraggingCard === null;
  const invalidatedCardId = clearRemote ? ui.remoteCreate?.card.id : undefined;
  return {
    activeRemoteCreate,
    activeDraggingCard,
    clearRemote,
    clearDrag,
    invalidatedCardId,
    needsClear: clearRemote || clearDrag,
  };
}

export function retryBoardLabelFailedSources(input: {
  labelSources: SessionLabelSourcesModel;
  errorSources: readonly SessionLabelSourceCatalog[];
  queryClient: QueryClient;
  headSpecs: ReadonlyArray<{ sk: string; enabled: boolean }>;
  headStatusBySource: ReadonlyMap<string, HeadBucketStatus>;
  headQueries: ReadonlyArray<{ refetch: () => Promise<unknown> } | undefined>;
}) {
  const { labelSources, errorSources, queryClient, headSpecs, headStatusBySource, headQueries } =
    input;
  const retryCatalog = (
    labelSources as SessionLabelSourcesModel & { retrySource?: (key: string) => void }
  ).retrySource;
  for (const src of errorSources) {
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
}

export function buildRemoteCreatePendingState(input: {
  card: SessionPayload;
  plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>;
  sourceColumn?: SessionBoardLabelColumnIdentity;
  draggedSourceKey?: string;
  facet: SharedLabelFacet | undefined;
  columns: readonly SessionBoardLabelColumnIdentity[];
}): RemoteCreatePendingState {
  const { card, plan, sourceColumn, draggedSourceKey, facet, columns } = input;
  const sourceColumnKey =
    sourceColumn?.key ??
    draggedSourceKey ??
    resolveBoardSourceColumnKey({
      card,
      cardComputer: plan.computerId,
      fallbackProfileId: plan.profileId,
      facet,
      columns,
    });
  return {
    card,
    rootId: card.id,
    workspaceId: card.workspace_id ?? "",
    sourceColumnKey,
    plan,
  };
}
