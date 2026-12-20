import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { type ComputerId } from "@/lib/computer-scope";

import { fetchSessionLabelCatalog, fetchSessionRootLabels } from "../adapters/session-labels-api";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import {
  LABELED_CATALOG_GATED_QUERY_OPTIONS,
  labeledCatalogPageHeadHash,
  type LabeledCatalogGateStore,
} from "./session-labeled-catalog-gate";
import type {
  SessionLabelCatalogResponse,
  SessionRootLabelsResponse,
} from "./session-labels-types";

export function isBoardForbiddenError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  const status = Reflect.get(error, "status");
  if (status === 403) return true;
  const code = Reflect.get(error, "code");
  return code === "session_label_forbidden" || code === "forbidden";
}

export function isLabelConstrainedBoardFilters(filters: SessionListFilters | undefined): boolean {
  if (!filters) return false;
  return Boolean(
    filters.label_catalog_revision ||
    filters.label_sort_group ||
    filters.label_group_by ||
    filters.label_bucket ||
    filters.unlabeled ||
    filters.label?.length ||
    filters.exclude_label?.length ||
    filters.without_label_group?.length ||
    filters.label_sort_order?.length ||
    filters.label_view === "threads" ||
    filters.label_view === "rows" ||
    filters.sort === "label"
  );
}

export function pruneMultiBoardCursors(
  prev: { resetKey: string; cursors: Record<string, string[]> },
  resetKey: string,
  keysToPrune: Iterable<string>
): { resetKey: string; cursors: Record<string, string[]> } {
  if (prev.resetKey !== resetKey) return prev;
  const next = { ...prev.cursors };
  let changed = false;
  for (const key of keysToPrune) {
    if (key in next) {
      delete next[key];
      changed = true;
    }
  }
  return changed ? { resetKey, cursors: next } : prev;
}

export interface BoardSpecFailureState {
  kind: "error" | "denied";
  /** True when the page-1 query itself entered an error/invalid state (eligible for background recovery). */
  page1WasFailed: boolean;
}

export interface BoardLabelPagingState {
  resetKey: string;
  cursors: Record<string, string[]>;
  failed: Record<string, BoardSpecFailureState>;
}

export function emptyBoardLabelPagingState(resetKey: string): BoardLabelPagingState {
  return { resetKey, cursors: {}, failed: {} };
}

export function serializeMatchedWorkspaces(
  map: ReadonlyMap<ComputerId, readonly string[] | undefined> | undefined
): Array<[string, readonly string[] | null]> {
  if (!map || map.size === 0) return [];
  return [...map.entries()]
    .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([cid, ids]) => [cid, ids ? [...ids] : null]);
}

export interface BoardReconcileSlotInput {
  key: string;
  cursor: string | undefined;
  filters: SessionListFilters;
  active: boolean;
  /** True when the slot is temporarily paused (e.g. a folded column) and must preserve existing failure state. */
  paused?: boolean;
  labelConstrained: boolean;
}

export interface BoardReconcileQueryInput {
  data?: SessionCatalogPageResponse;
  isError: boolean;
  isFetching?: boolean;
  error?: unknown;
}

/**
 * Reconciles per-profile failure gating for label-constrained board reads:
 * - Any failed or invalid head/continuation page immediately drops that profile's saved
 *   continuation cursors (unmounting failed listeners so background invalidation cannot replay
 *   them) and excludes the profile from live merge/counts.
 * - While a profile is failed from a continuation error (`page1WasFailed: false`), stale cached
 *   page-1 data never clears the failure or leaks cards/counts during deferred retries.
 * - Recovery occurs via explicit `applyBoardLabelRetryResult` (handling byte-identical page-1
 *   responses without relying on reference changes) or when an errored page-1 settles cleanly.
 */
export function reconcileBoardLabelPagingFailures(
  options: {
    slots: readonly BoardReconcileSlotInput[];
    queries: readonly (BoardReconcileQueryInput | undefined)[];
    previousFailed: Readonly<Record<string, BoardSpecFailureState>>;
    previousCursors: Readonly<Record<string, string[]>>;
    gatedKeys?: ReadonlySet<string>;
  },
  locale: Locale = getLocale()
): {
  failed: Record<string, BoardSpecFailureState>;
  cursors: Record<string, string[]>;
  changed: boolean;
} {
  const { slots, queries, previousFailed, previousCursors, gatedKeys } = options;
  const headByKey = new Map<
    string,
    { slot: BoardReconcileSlotInput; query: BoardReconcileQueryInput | undefined }
  >();
  const detectedByKey = new Map<string, { kind: "error" | "denied"; fromPage1: boolean }>();

  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const query = queries[index];
    if (slot.cursor === undefined) headByKey.set(slot.key, { slot, query });
    if (!slot.active || !slot.labelConstrained || !query) continue;
    if (gatedKeys?.has(slot.key)) continue;
    const invalid =
      !query.isError &&
      query.data !== undefined &&
      !isValidSessionCatalogPageLabelContract(slot.filters, query.data, undefined, locale);
    if (!query.isError && !invalid) continue;
    const kind: "error" | "denied" =
      query.isError && isBoardForbiddenError(query.error) ? "denied" : "error";
    const existing = detectedByKey.get(slot.key);
    detectedByKey.set(slot.key, {
      kind: existing?.kind === "denied" || kind === "denied" ? "denied" : "error",
      fromPage1: Boolean(existing?.fromPage1) || slot.cursor === undefined,
    });
  }

  const nextFailed: Record<string, BoardSpecFailureState> = {};
  const nextCursors: Record<string, string[]> = { ...previousCursors };
  let changed = false;

  for (const [key, prev] of Object.entries(previousFailed)) {
    if (gatedKeys?.has(key)) {
      changed = true;
      if (key in nextCursors) delete nextCursors[key];
      continue;
    }
    const head = headByKey.get(key);
    if (!head || (!head.slot.active && !head.slot.paused) || !head.slot.labelConstrained) {
      changed = true;
      continue;
    }
    const detected = detectedByKey.get(key);
    if (detected) {
      const nextEntry: BoardSpecFailureState = {
        kind: detected.kind,
        page1WasFailed: prev.page1WasFailed || detected.fromPage1,
      };
      nextFailed[key] = nextEntry;
      if (nextEntry.kind !== prev.kind || nextEntry.page1WasFailed !== prev.page1WasFailed) {
        changed = true;
      }
      if (key in nextCursors) {
        delete nextCursors[key];
        changed = true;
      }
      continue;
    }
    nextFailed[key] = prev;
    if (key in nextCursors) {
      delete nextCursors[key];
      changed = true;
    }
  }

  for (const [key, detected] of detectedByKey) {
    if (key in nextFailed) continue;
    nextFailed[key] = { kind: detected.kind, page1WasFailed: detected.fromPage1 };
    changed = true;
    if (key in nextCursors) {
      delete nextCursors[key];
      changed = true;
    }
  }

  if (gatedKeys) {
    for (const key of gatedKeys) {
      if (key in nextCursors) {
        delete nextCursors[key];
        changed = true;
      }
    }
  }

  return {
    failed: changed ? nextFailed : (previousFailed as Record<string, BoardSpecFailureState>),
    cursors: changed ? nextCursors : (previousCursors as Record<string, string[]>),
    changed,
  };
}

/** Drops continuation cursor slots whose canonical head or selector is gated in `LabeledCatalogGateStore`. */
export function filterGatedBoardContinuationSlots<
  TSlot extends { cursor: string | undefined; filters: SessionListFilters },
>(
  slots: readonly TSlot[],
  gateStore: LabeledCatalogGateStore | null,
  computerIdOf: (slot: TSlot) => ComputerId
): TSlot[] {
  if (!gateStore) return [...slots];
  return slots.filter(
    slot =>
      slot.cursor === undefined ||
      gateStore.getForFilters(slot.filters, computerIdOf(slot)) === null
  );
}

/** Returns gated TanStack Query options for a board page-1 slot (`#846`: retryable only; denied keeps main triggers). */
export function boardHeadGateQueryOptions(
  gateStore: LabeledCatalogGateStore | null,
  filters: SessionListFilters,
  cursor: string | undefined,
  computerId: ComputerId
): typeof LABELED_CATALOG_GATED_QUERY_OPTIONS | undefined {
  if (cursor !== undefined || !gateStore) return undefined;
  return gateStore.getForFilters(filters, computerId)?.kind === "retryable"
    ? LABELED_CATALOG_GATED_QUERY_OPTIONS
    : undefined;
}

/**
 * Overlays `QueryClient`-scoped `LabeledCatalogGateStore` entries onto local board paging failures
 * so denials and continuation failures survive remounts, second windows, filter/sort toggles,
 * and offline transitions (`#340`, `#421`).
 */
export function mergeBoardGateStoreFailures(options: {
  localFailed: Readonly<Record<string, BoardSpecFailureState>>;
  gateStore: LabeledCatalogGateStore | null;
  heads: readonly {
    key: string;
    computerId: ComputerId;
    filters: SessionListFilters;
    active: boolean;
    paused?: boolean;
    offline?: boolean;
  }[];
}): {
  failed: Record<string, BoardSpecFailureState>;
  gatedKeys: Set<string>;
  restartingKeys: Set<string>;
} {
  const { localFailed, gateStore, heads } = options;
  const gatedKeys = new Set<string>();
  const restartingKeys = new Set<string>();
  if (!gateStore) return { failed: { ...localFailed }, gatedKeys, restartingKeys };
  const merged: Record<string, BoardSpecFailureState> = { ...localFailed };
  for (const head of heads) {
    if (head.offline) {
      if (!gateStore.isDeniedForOfflineFallback(head.filters, head.computerId)) continue;
      gatedKeys.add(head.key);
      merged[head.key] = { kind: "denied", page1WasFailed: true };
      continue;
    }
    if (!head.active && !head.paused) continue;
    const gate = gateStore.getForFilters(head.filters, head.computerId);
    if (!gate) continue;
    gatedKeys.add(head.key);
    if (gate.staleRestart) {
      restartingKeys.add(head.key);
      delete merged[head.key];
      continue;
    }
    const prev = merged[head.key];
    const kind: "error" | "denied" =
      prev?.kind === "denied" || gate.kind === "denied" ? "denied" : "error";
    merged[head.key] = {
      kind,
      page1WasFailed: Boolean(prev?.page1WasFailed) || gate.fromHead,
    };
  }
  return { failed: merged, gatedKeys, restartingKeys };
}

/**
 * Retries a failed label-constrained board head query, keeping `LabeledCatalogGateStore` and local
 * `BoardLabelPagingState` in lockstep (no-op when denied).
 */
export function retryGatedBoardLabelHead(
  options: {
    gateStore: LabeledCatalogGateStore | null;
    computerId: ComputerId;
    key: string;
    filters: SessionListFilters;
    capturedResetKey: string;
    refetch: () => Promise<{
      isError: boolean;
      error?: unknown;
      data?: SessionCatalogPageResponse;
    }>;
    setPagingState: (updater: (prev: BoardLabelPagingState) => BoardLabelPagingState) => void;
  },
  locale: Locale = getLocale()
): void {
  const { gateStore, computerId, key, filters, capturedResetKey, refetch, setPagingState } =
    options;
  const headHash = labeledCatalogPageHeadHash(filters, computerId);
  if (headHash && gateStore) {
    if (gateStore.getForFilters(filters, computerId)?.kind === "denied") return;
    gateStore.markRetrying(headHash);
  }
  void refetch().then(result => {
    if (headHash && gateStore) {
      gateStore.applyRetryOutcome(headHash, result, filters);
    }
    setPagingState(prev =>
      applyBoardLabelRetryResult(
        {
          prev,
          capturedResetKey,
          key,
          filters,
          result,
        },
        locale
      )
    );
  });
}

/**
 * Applies the settled outcome of an explicit page-1 `refetch()` keyed to `capturedResetKey`.
 * Clears failure even when the recovered page-1 payload is byte-identical to cached data.
 */
export function applyBoardLabelRetryResult(
  options: {
    prev: BoardLabelPagingState;
    capturedResetKey: string;
    key: string;
    filters: SessionListFilters;
    result: { isError: boolean; error?: unknown; data?: SessionCatalogPageResponse };
  },
  locale: Locale = getLocale()
): BoardLabelPagingState {
  const { prev, capturedResetKey, key, filters, result } = options;
  if (prev.resetKey !== capturedResetKey) return prev;
  const nextCursors = { ...prev.cursors };
  delete nextCursors[key];
  const valid =
    !result.isError &&
    result.data !== undefined &&
    isValidSessionCatalogPageLabelContract(filters, result.data, undefined, locale);
  if (valid) {
    if (!(key in prev.failed)) return prev;
    const nextFailed = { ...prev.failed };
    delete nextFailed[key];
    return { resetKey: prev.resetKey, cursors: nextCursors, failed: nextFailed };
  }
  const kind: "error" | "denied" =
    result.isError && isBoardForbiddenError(result.error) ? "denied" : "error";
  return {
    resetKey: prev.resetKey,
    cursors: nextCursors,
    failed: { ...prev.failed, [key]: { kind, page1WasFailed: true } },
  };
}

/**
 * Refreshes current root & catalog snapshots before retrying a partially failed `Create and move`
 * assignment. Requires both reads to succeed with matching revisions and verifies that the exact
 * created label ID is still active in its original compatible Single group for the same root.
 * Never falls back to stale revisions or matches a recreated label by name.
 */
export async function reconcileRemoteCreateRetry(input: {
  workspaceId: string;
  sessionId: string;
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  groupId: string;
  proposedName: string;
  createdLabelId: string;
}): Promise<
  | {
      ok: true;
      labelId: string;
      expectedRootRevision: string;
      expectedCatalogRevision: string;
    }
  | { ok: false; error: string }
> {
  const rootScope = {
    workspaceId: input.workspaceId,
    sessionId: input.sessionId,
    profile: input.profileId,
  };
  let freshRoot: SessionRootLabelsResponse;
  let freshCatalog: SessionLabelCatalogResponse;
  try {
    [freshRoot, freshCatalog] = await Promise.all([
      fetchSessionRootLabels(rootScope, undefined, input.computerId),
      fetchSessionLabelCatalog(
        { profile: input.profileId, archived: false },
        undefined,
        input.computerId
      ),
    ]);
  } catch (err) {
    const detail = err instanceof Error && err.message.trim() ? ` (${err.message.trim()})` : "";
    return {
      ok: false,
      error: m.session_list_couldnt_refresh_computer_name_labels_before_retrying_detail(
        {
          computer_name: input.computerName,
          detail,
        },
        { locale: getLocale() }
      ),
    };
  }

  const freshRootId = typeof freshRoot?.root_id === "string" ? freshRoot.root_id.trim() : "";
  const freshRootRev = typeof freshRoot?.revision === "string" ? freshRoot.revision.trim() : "";
  const rootCatRev =
    typeof freshRoot?.catalog_revision === "string" ? freshRoot.catalog_revision.trim() : "";
  const freshCatRev =
    typeof freshCatalog?.revision === "string" ? freshCatalog.revision.trim() : "";

  if (!freshRootRev || !freshCatRev || !rootCatRev) {
    return {
      ok: false,
      error: m.session_list_couldnt_verify_current_revisions_on_computer_name_refresh(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  if (freshRootId !== input.sessionId) {
    return {
      ok: false,
      error: m.session_list_this_session_is_no_longer_the_same_label(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  if (rootCatRev !== freshCatRev) {
    return {
      ok: false,
      error: m.session_list_labels_changed_on_computer_name_while_refreshing_refresh(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  const freshGroups = Array.isArray(freshCatalog?.groups) ? freshCatalog.groups : null;
  const freshLabels = Array.isArray(freshCatalog?.labels) ? freshCatalog.labels : null;
  if (!freshGroups || !freshLabels) {
    return {
      ok: false,
      error: m.session_list_couldnt_verify_the_computer_name_label_catalog_refresh(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  const originalGroup = freshGroups.find(group => group.id === input.groupId);
  if (!originalGroup || originalGroup.mode !== "single") {
    return {
      ok: false,
      error: m.session_list_the_original_single_select_group_is_no_longer(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  const exactLabel = freshLabels.find(item => item.id === input.createdLabelId);
  if (!exactLabel || exactLabel.archived) {
    return {
      ok: false,
      error: m.session_list_proposed_name_is_no_longer_active_on_computer(
        {
          proposed_name: input.proposedName,
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  if (exactLabel.group_id !== input.groupId) {
    return {
      ok: false,
      error: m.session_list_proposed_name_moved_out_of_name_on_computer(
        {
          proposed_name: input.proposedName,
          name: originalGroup.name,
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  return {
    ok: true,
    labelId: exactLabel.id,
    expectedRootRevision: freshRootRev,
    expectedCatalogRevision: freshCatRev,
  };
}
