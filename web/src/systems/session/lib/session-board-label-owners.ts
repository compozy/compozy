import * as m from "@compozy/i18n/messages/session_list";
import {
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import { USER_SCOPE_SELECTOR, type DataScope } from "@/systems/workspace";

import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type { useSessionRootLabelsMutation } from "../hooks/use-session-label-catalog";
import {
  planBoardLabelDrop,
  type BoardLabelDropPlan,
  type SessionBoardLabelColumnIdentity,
} from "./session-board-label-columns";
import { sessionComputerOf } from "./session-row-ref";
import {
  reconcileRemoteCreateRetry,
  resolveBoardSourceBucketId,
  type BoardOwnerUiState,
  type HeadBucketStatus,
  type RemoteCreatePendingState,
} from "./session-board-label-query";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "./session-labels-model";
import type { SessionLabelRef, SessionLabelSourceCatalog } from "./session-labels-types";
import type { SessionPayload } from "../types";

/**
 * Resolves the authorized label catalogs participating in a Kanban label-column view:
 * - Together mode includes every eligible (`ok` or `offline`) profile across all computers.
 * - A concrete local profile lens (`{ profile }`) restricts local strictly to that profile
 *   without synthesizing a missing local profile.
 * - Remote bands, peer-scoped views, and local `All profiles` include every authorized profile
 *   on that computer so distinct remote profiles (e.g. `work`) and sibling local profiles are
 *   never silently dropped (`_spec.md` §Combined reads).
 */
export function resolveBoardLabelActiveSources(options: {
  sources: readonly SessionLabelSourceCatalog[];
  computerId: ComputerId;
  lens: ProfileScopeParams;
  together: boolean;
}): SessionLabelSourceCatalog[] {
  const { sources, computerId, lens, together } = options;
  const eligible = sources.filter(
    src => src.status === "ok" || src.status === "offline" || src.status === "loading"
  );
  if (together) return eligible;
  const normalizedComputer = normalizeComputerId(computerId);
  const forComputer = eligible.filter(
    src => normalizeComputerId(src.computerId) === normalizedComputer
  );
  if (normalizedComputer === LOCAL_COMPUTER_ID && "profile" in lens && lens.profile) {
    return forComputer.filter(src => src.profileId === lens.profile);
  }
  return forComputer;
}

/**
 * Computes a deterministic owner identity key for stale-profile and scope-change invalidation.
 * Includes active `(computerId, profileId)` membership (not catalog revisions) so profile/scope
 * changes invalidate stale dialogs/drags while own label writes keep focus recovery intact.
 */
export function resolveBoardLabelOwnerKey(options: {
  together: boolean;
  computerId: ComputerId;
  lens: ProfileScopeParams;
  activeSources: readonly SessionLabelSourceCatalog[];
}): string {
  const { together, computerId, lens, activeSources } = options;
  const activeProfileKeys = activeSources
    .map(src => sourceCatalogKey(src.computerId, src.profileId))
    .join(",");
  if (together) return `together:${activeProfileKeys}`;
  const normalizedComputer = normalizeComputerId(computerId);
  const lensTag =
    !isRemoteComputerId(normalizedComputer) && "profile" in lens && lens.profile
      ? `profile:${lens.profile}`
      : "all";
  return `${normalizedComputer}:${lensTag}:${activeProfileKeys}`;
}

/**
 * Resolves a card's exact owning profile without ever synthesizing a local profile fallback
 * when multiple profiles participate or when the computer has no matching single owner.
 */
export function resolveBoardCardOwnerProfile(
  card: Pick<SessionPayload, "profile_name">,
  cardComputerId: ComputerId,
  activeSources: readonly SessionLabelSourceCatalog[]
): string | null {
  const explicit = card.profile_name?.trim();
  if (explicit) return explicit;
  const normalized = normalizeComputerId(cardComputerId);
  const forComputer = activeSources.filter(
    src => normalizeComputerId(src.computerId) === normalized
  );
  if (forComputer.length === 1) return forComputer[0]!.profileId;
  return null;
}

/**
 * Resolves the grouping facet for Kanban label columns while preserving axis identity and each
 * computer's own original label ordering in Separate/scoped/local-All-profiles views.
 * When none of a computer's authorized profiles defines the group, returns a missing-axis facet
 * so `No {group}` renders with exact `missingAxisTotals` instead of ghost columns.
 */
export function resolveBoardLabelFacet(options: {
  groupRef: SessionLabelRef | null;
  facets: readonly SharedLabelFacet[];
  together: boolean;
  bandComputerId: ComputerId | undefined;
  sourceCatalog: SessionLabelSourceCatalog | undefined;
  activeSources?: readonly SessionLabelSourceCatalog[];
  sk: string;
}): SharedLabelFacet | undefined {
  const { groupRef, facets, together, bandComputerId, sourceCatalog, activeSources, sk } = options;
  if (!groupRef) return undefined;
  const sharedFacet = findFacetByGroupRef(facets, groupRef);
  if (together || bandComputerId === undefined) return sharedFacet;
  const scopedSources = activeSources ?? (sourceCatalog ? [sourceCatalog] : []);
  if (scopedSources.length === 0) return undefined;

  const ownFacets = buildSharedLabelFacets(scopedSources);
  const exactRefMatch = findFacetByGroupRef(ownFacets, groupRef);
  if (exactRefMatch) return exactRefMatch;

  const ownGroupIds = new Set<string>();
  const directMapped = sharedFacet?.bySource.get(sk)?.group?.id;
  if (directMapped) ownGroupIds.add(directMapped);
  for (const src of scopedSources) {
    const mapped = sharedFacet?.bySource.get(sourceCatalogKey(src.computerId, src.profileId))?.group
      ?.id;
    if (mapped) ownGroupIds.add(mapped);
  }
  if (ownGroupIds.size > 0) {
    const mappedFacet = ownFacets.find(
      candidate => candidate.group !== null && ownGroupIds.has(candidate.group.id)
    );
    if (mappedFacet) return mappedFacet;
  }

  if (sharedFacet?.group && !sharedFacet.ambiguousOnComputer) {
    const tupleMatch = ownFacets.find(
      candidate =>
        !candidate.ambiguousOnComputer &&
        candidate.group !== null &&
        candidate.group.name_key === sharedFacet.group!.name_key &&
        candidate.group.mode === sharedFacet.group!.mode
    );
    if (tupleMatch) return tupleMatch;
  }

  // None of this computer's authorized profiles defines the selected group:
  // preserve axis identity so `No {group}` aggregates every profile's missingAxisTotal.
  return {
    key: sharedFacet?.key ?? `${groupRef.computerId}:${groupRef.profileId}:${groupRef.id}`,
    anchor: sharedFacet?.anchor ?? groupRef,
    group: sharedFacet?.group ?? {
      id: groupRef.id,
      name: groupRef.fallbackGroupName ?? m.session_list_label_2(),
      name_key: groupRef.fallbackGroupNameKey ?? "",
      mode: groupRef.fallbackGroupMode ?? "single",
      position: 0,
    },
    mode: sharedFacet?.mode ?? groupRef.fallbackGroupMode ?? "single",
    bySource: new Map(),
    options: [],
    ambiguousOnComputer: false,
  };
}

/**
 * True while the target card's workspace remains inside the active Kanban scope (including
 * remote project `matchedWorkspaceIdsByComputer` so `emptyRemoteMatch` / project switches
 * invalidate pending or in-flight `Create and move` transitions immediately).
 */
export function isRemoteCreateWorkspaceInScope(options: {
  computerId: ComputerId;
  workspaceId: string;
  scope: DataScope | null;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
}): boolean {
  const { computerId, workspaceId, scope, matchedWorkspaceIdsByComputer } = options;
  if (!scope) return false;
  if (scope.kind === "all") return true;
  const targetWorkspace = workspaceId.trim();
  if (scope.kind === "user") {
    return targetWorkspace === "" || targetWorkspace === USER_SCOPE_SELECTOR;
  }
  if (!targetWorkspace) return false;
  const normalized = normalizeComputerId(computerId);
  if (isRemoteComputerId(normalized)) {
    const matched = matchedWorkspaceIdsByComputer?.get(normalized);
    if (matched !== undefined) return matched.includes(targetWorkspace);
    if (matchedWorkspaceIdsByComputer !== undefined) return false;
  }
  return targetWorkspace === scope.workspaceId;
}

export interface BoardOwnerSourceAccessContext {
  scope: DataScope | null;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  labelSources: SessionLabelSourcesModel;
  activeSources: readonly SessionLabelSourceCatalog[];
  headStatusBySource: ReadonlyMap<string, HeadBucketStatus>;
  deniedSourcesByColumn?: ReadonlyMap<string, ReadonlySet<string>>;
  offline: boolean;
  canOperate: boolean;
}

/**
 * Verifies live authorization, workspace scope membership, online availability, and source-column
 * access for a Kanban label-column write (direct set/clear, drag-and-drop, or `Create and move`).
 */
export function isBoardOwnerSourceAccessible(
  options: BoardOwnerSourceAccessContext & {
    computerId: ComputerId;
    profileId: string;
    workspaceId: string;
    sourceColumnKey?: string;
  }
): boolean {
  if (options.offline || !options.canOperate) return false;
  if (!isRemoteCreateWorkspaceInScope(options)) return false;
  const ownerSk = sourceCatalogKey(options.computerId, options.profileId);
  const catalog = options.labelSources.bySourceKey.get(ownerSk);
  if (!catalog || catalog.status !== "ok" || catalog.canManage === false) return false;
  if (
    !options.activeSources.some(src => sourceCatalogKey(src.computerId, src.profileId) === ownerSk)
  ) {
    return false;
  }
  const head = options.headStatusBySource.get(ownerSk);
  // Only an explicit 403 access denial on the owner's head or source column invalidates a drag
  // or `Create and move`; transient 409 revision conflicts (`session_label_stale`) or 503 read
  // errors while the catalog refreshes must not abort the write before PATCH completes.
  if (head?.denied) return false;
  return !(
    options.sourceColumnKey &&
    options.deniedSourcesByColumn?.get(options.sourceColumnKey)?.has(ownerSk)
  );
}

/**
 * Verifies live authorization, workspace scope membership, and online availability for the owner
 * targeted by a Kanban `Create and move` confirmation dialog (initial, retry, and async steps).
 */
export function isRemoteCreateOwnerAccessible(
  options: BoardOwnerSourceAccessContext & {
    plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>;
    workspaceId: string;
    sourceColumnKey?: string;
  }
): boolean {
  const { plan, ...rest } = options;
  return isBoardOwnerSourceAccessible({
    ...rest,
    computerId: plan.computerId,
    profileId: plan.profileId,
  });
}

/**
 * Executes a confirmed Kanban `Create and move` transition (initial create+assign or
 * partial-create retry) while re-checking live owner authorization and epoch across every async step.
 */
export async function runRemoteCreateConfirmation(options: {
  activeRemoteCreate: RemoteCreatePendingState;
  facet: SharedLabelFacet | undefined;
  columns: readonly SessionBoardLabelColumnIdentity[];
  mutations: ReturnType<typeof useSessionRootLabelsMutation>;
  isStillCurrent: () => boolean;
  isOwnerStillAccessible: (
    plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>,
    workspaceId: string,
    sourceColumnKey?: string
  ) => boolean;
  refetchComputer: (computerId: ComputerId, includeCatalogs?: boolean) => Promise<void>;
  updateUi: (patch: Partial<BoardOwnerUiState>) => void;
  setRemoteCreate: (
    next:
      | RemoteCreatePendingState
      | null
      | ((prev: RemoteCreatePendingState | null) => RemoteCreatePendingState | null)
  ) => void;
  completeMoveSuccess: (
    text: string,
    focus: {
      cardId: string;
      cardComputer: ComputerId;
      targetBucketId: string | null;
      sourceBucketId: string | null;
    },
    clearRemoteCreate?: boolean
  ) => void;
}): Promise<void> {
  const {
    activeRemoteCreate,
    facet,
    columns,
    mutations,
    isStillCurrent,
    isOwnerStillAccessible,
    refetchComputer,
    updateUi,
    setRemoteCreate,
    completeMoveSuccess,
  } = options;
  const {
    card,
    rootId,
    workspaceId,
    sourceColumnKey,
    plan,
    createdLabelId,
    createdCatalogRevision,
  } = activeRemoteCreate;
  const canContinue = () =>
    isStillCurrent() && isOwnerStillAccessible(plan, workspaceId, sourceColumnKey);
  if (!canContinue()) {
    if (isStillCurrent()) updateUi({ pendingCardId: null, remoteCreate: null });
    return;
  }
  if (card.id !== rootId || (card.workspace_id ?? "") !== workspaceId) {
    setRemoteCreate(prev =>
      prev ? { ...prev, error: m.session_list_target_session_changed_cancel_and_try_again() } : null
    );
    return;
  }
  const sourceBucketId = resolveBoardSourceBucketId({
    card,
    cardComputer: plan.computerId,
    fallbackProfileId: plan.profileId,
    facet,
    columns,
  });
  const targetBucketId =
    columns.find(col => col.bucketId !== null && col.label === plan.proposedName)?.bucketId ?? null;
  updateUi({ pendingCardId: card.id });

  if (createdLabelId && createdCatalogRevision) {
    try {
      const reconciled = await reconcileRemoteCreateRetry({
        workspaceId,
        sessionId: rootId,
        computerId: plan.computerId,
        computerName: plan.computerName,
        profileId: plan.profileId,
        groupId: plan.groupId,
        proposedName: plan.proposedName,
        createdLabelId,
      });
      if (!canContinue()) {
        if (isStillCurrent()) updateUi({ pendingCardId: null, remoteCreate: null });
        return;
      }
      if (!reconciled.ok) {
        setRemoteCreate(prev => (prev ? { ...prev, error: reconciled.error } : null));
        return;
      }
      if (!canContinue()) {
        if (isStillCurrent()) updateUi({ pendingCardId: null, remoteCreate: null });
        return;
      }
      await mutations.patchRoot(
        { workspaceId, sessionId: rootId, profile: plan.profileId },
        {
          expected_revision: reconciled.expectedRootRevision,
          catalog_revision: reconciled.expectedCatalogRevision,
          add: [reconciled.labelId],
        },
        plan.computerId
      );
      if (!canContinue()) return;
      await refetchComputer(plan.computerId, true);
      if (!canContinue()) return;
      completeMoveSuccess(
        m.session_list_moved_to_proposed_name_on_computer_name({
          proposed_name: plan.proposedName,
          computer_name: plan.computerName,
        }),
        { cardId: card.id, cardComputer: plan.computerId, targetBucketId, sourceBucketId },
        true
      );
    } catch (err) {
      if (!canContinue()) return;
      const msg = err instanceof Error ? err.message : m.session_list_assignment_failed_try_again();
      setRemoteCreate(prev => (prev ? { ...prev, error: msg } : null));
    } finally {
      if (isStillCurrent()) updateUi({ pendingCardId: null });
    }
    return;
  }

  try {
    const result = await mutations.createAndApply({
      scope: { workspaceId: card.workspace_id ?? "", sessionId: card.id, profile: plan.profileId },
      computerId: plan.computerId,
      expectedCatalogRevision: plan.catalogRevision,
      expectedRootRevision: card.label_revision ?? "r0",
      name: plan.proposedName,
      color: plan.proposedColor,
      groupId: plan.groupId,
      shouldContinue: canContinue,
    });
    if (result.aborted || !canContinue()) {
      if (isStillCurrent()) updateUi({ pendingCardId: null, remoteCreate: null });
      return;
    }
    if (!result.createError && !result.applyError) {
      await refetchComputer(plan.computerId, true);
    }
    if (!canContinue()) return;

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
              error: m.session_list_name_was_created_on_computer_name_but_assigning({
                name: result.createdLabel!.name,
                computer_name: plan.computerName,
                message: result.applyError!.message,
              }),
            }
          : null
      );
      return;
    }
    completeMoveSuccess(
      m.session_list_created_proposed_name_on_computer_name_and_moved({
        proposed_name: plan.proposedName,
        computer_name: plan.computerName,
      }),
      { cardId: card.id, cardComputer: plan.computerId, targetBucketId, sourceBucketId },
      true
    );
  } finally {
    if (isStillCurrent()) updateUi({ pendingCardId: null });
  }
}

/** Plans a Kanban label-column drop for one card using its live resolved owner catalog. */
export function planBoardLabelDropForCard(options: {
  card: SessionPayload;
  column: SessionBoardLabelColumnIdentity;
  sourceColumn?: SessionBoardLabelColumnIdentity;
  normalizedComputer: ComputerId;
  bandComputerId?: ComputerId;
  facet: SharedLabelFacet | undefined;
  activeSources: readonly SessionLabelSourceCatalog[];
  labelSources: SessionLabelSourcesModel;
  offline: boolean;
  canOperate: boolean;
}): BoardLabelDropPlan {
  const {
    card,
    column,
    sourceColumn,
    normalizedComputer,
    bandComputerId,
    facet,
    activeSources,
    labelSources,
    offline,
    canOperate,
  } = options;
  if (!facet) return { kind: "noop" };
  const cardComputer = sessionComputerOf(card, normalizedComputer);
  const cardProfile = resolveBoardCardOwnerProfile(card, cardComputer, activeSources);
  if (!cardProfile) {
    return { kind: "refuse", reason: m.session_list_session_profile_owner_is_unavailable() };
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
    sourceColumn,
    targetBandComputerId: bandComputerId,
    offline: offline || cardCatalog?.status === "offline",
    canOperate: canOperate && cardCatalog?.canManage !== false,
  });
}
