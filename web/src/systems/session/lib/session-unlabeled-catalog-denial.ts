import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type { Query, QueryClient } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { SESSION_CATALOG_ALL_PAGES, sessionKeys } from "./query-keys";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import { isLabeledCatalogQuery } from "./session-labeled-catalog-gate-keys";
import { isDeniedLabelReadError } from "./session-list-together-availability";

const DEFAULT_UNLABELED_DENIED_ERROR = (locale: Locale) =>
  new Error(m.session_status_session_catalog_access_denied({}, { locale }));

/**
 * Per-computer cooldown applied when a probe/sibling 200 releases a computer denial only for the
 * failing query to re-deny immediately (`#599`), bounding recovery to the 15s remote poll cadence.
 */
export const REMOTE_DENIAL_PROBE_COOLDOWN_MS = 15_000;

/**
 * Link-wide remote authorization error codes (`internal/remotehost/*`) that revoke the entire
 * computer's catalog scope (both labeled and unlabeled queries), distinct from label-selector-only
 * `session_label_forbidden`.
 */
const COMPUTER_LINK_DENIED_CODES = new Set([
  "remote_scope_denied",
  "device_revoked",
  "device_not_approved",
  "device_pending_approval",
  "device_approval_expired",
  "remote_bridge_browser_denied",
  "remote_bridge_not_transitive",
  "route_mismatch",
  "grant_replayed",
]);

/** True when an error revokes link-wide computer read scope (affects both labeled and unlabeled queries). */
export function isComputerLinkDeniedError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  const code = Reflect.get(error, "code") ?? Reflect.get(error, "labelCode");
  return typeof code === "string" && COMPUTER_LINK_DENIED_CODES.has(code);
}

interface CatalogListKeyInfo {
  computerId: string;
  isHead: boolean;
  isLabeled: boolean;
  isMultiPage: boolean;
  isFacets: boolean;
  filters: SessionListFilters;
}

function isSessionsListQueryKey(queryKey: readonly unknown[]): boolean {
  return (
    queryKey.length === 6 &&
    typeof queryKey[4] === "string" &&
    queryKey[5] !== null &&
    typeof queryKey[5] === "object" &&
    !Array.isArray(queryKey[5])
  );
}

function classifyCatalogListKey(queryKey: readonly unknown[]): CatalogListKeyInfo | null {
  if (
    queryKey.length < 6 ||
    queryKey[0] !== "computer" ||
    typeof queryKey[1] !== "string" ||
    queryKey[2] !== "sessions" ||
    queryKey[3] !== "list" ||
    typeof queryKey[4] !== "string"
  ) {
    return null;
  }
  if (isSessionsListQueryKey(queryKey)) {
    const typedFilters = queryKey[5] as SessionListFilters;
    return {
      computerId: normalizeComputerId(queryKey[1]),
      isHead: true,
      isLabeled: isLabeledCatalogQuery(typedFilters),
      isMultiPage: false,
      isFacets: false,
      filters: typedFilters,
    };
  }
  if (
    queryKey.length < 7 ||
    (queryKey[5] !== "page" && queryKey[5] !== "board" && queryKey[5] !== "facets")
  ) {
    return null;
  }
  const filters = queryKey[6];
  if (!filters || typeof filters !== "object") return null;
  const typedFilters = filters as SessionListFilters;
  const isFacets = queryKey[5] === "facets";
  // One query that reads every page is a head without other pages.
  const readsAllPages = queryKey[5] === "page" && queryKey[7] === SESSION_CATALOG_ALL_PAGES;
  const isMultiPage =
    !readsAllPages &&
    queryKey.length === 8 &&
    queryKey[5] === "page" &&
    typeof queryKey[7] === "string";
  if (isMultiPage) {
    const pageTag = queryKey[7] as string;
    if (pageTag !== "first-page" && !pageTag.startsWith("cursor:")) return null;
  }
  const isHead =
    isFacets ||
    readsAllPages ||
    queryKey[5] === "board" ||
    queryKey.length === 7 ||
    queryKey[7] === "first-page";
  return {
    computerId: normalizeComputerId(queryKey[1]),
    isHead,
    isLabeled: isLabeledCatalogQuery(typedFilters),
    isMultiPage,
    isFacets,
    filters: typedFilters,
  };
}

function purgeUnlabeledQuery(
  query: Query<unknown, Error, unknown, readonly unknown[]>,
  preserveError: Error
): void {
  const needsPurge =
    query.state.data !== undefined ||
    query.state.dataUpdatedAt !== 0 ||
    query.state.isInvalidated !== false ||
    query.state.status !== "error" ||
    query.state.error !== preserveError;
  if (!needsPurge) return;
  query.setState({
    data: undefined,
    dataUpdatedAt: 0,
    isInvalidated: false,
    status: "error",
    error: preserveError,
    errorUpdatedAt: query.state.errorUpdatedAt || Date.now(),
  });
}

/**
 * Shared QueryClient-scoped sticky denial store for computer-wide catalog access revocation across
 * List and Kanban (`_spec.md:225`, `_uiux.md:80`, `#538`/`#539`).
 *
 * - An unlabeled 403 or any link-wide 403 (`remote_scope_denied`, `device_revoked`, etc.) on
 *   either labeled or unlabeled pages immediately purges every cached `page`/`board`/`facets`/`list`
 *   query for that computer and keeps the source denied without Retry until a genuine post-403
 *   authorized head 200 settles on either family.
 * - Label-specific `session_label_forbidden` errors stay isolated in `LabeledCatalogGateStore`.
 * - Tracks a monotonic denial epoch per computer across both families so pre-403 in-flight 200s
 *   (labeled or unlabeled) are dropped even if they arrive after a later authorized 200.
 * - Leaves plain `200 -> 503` transient errors untouched so cached rows and Retry stay intact.
 */
export class UnlabeledCatalogDenialStore {
  private readonly deniedComputers = new Map<string, Error>();
  private readonly lastDeniedEpoch = new Map<string, number>();
  private readonly activeFetchEpoch = new Map<string, number>();
  private readonly purgedSiblingFacets = new Map<string, Set<string>>();
  private readonly deniedSourceHashes = new Map<string, Set<string>>();
  private readonly pendingRecovery = new Map<
    string,
    { failedQueryHashes: ReadonlySet<string>; releasedAt: number }
  >();
  private readonly probeCooldownUntil = new Map<string, number>();
  private readonly probeCooldownTimers = new Map<string, ReturnType<typeof setTimeout>>();
  private readonly listeners = new Set<() => void>();
  private readonly queryClient: QueryClient;
  private eventEpoch = 0;
  private version = 0;

  constructor(queryClient: QueryClient) {
    this.queryClient = queryClient;
    queryClient.getQueryCache().subscribe(event => {
      if (event.type === "removed") {
        this.activeFetchEpoch.delete(event.query.queryHash);
        for (const [cid, hashes] of this.purgedSiblingFacets) {
          hashes.delete(event.query.queryHash);
          if (hashes.size === 0) this.purgedSiblingFacets.delete(cid);
        }
        // Keep `deniedSourceHashes` across cache eviction (`#627`/`#628`): query removal is not
        // recovery, and a subsequent probe 200 still needs the failed hash to arm `pendingRecovery`.
        return;
      }
      if (event.type !== "updated") return;
      const info = classifyCatalogListKey(event.query.queryKey);
      if (!info) return;

      if (event.action.type === "fetch") {
        this.eventEpoch += 1;
        this.activeFetchEpoch.set(event.query.queryHash, this.eventEpoch);
        return;
      }

      if (event.action.type === "error") {
        const isComputerDenial =
          isComputerLinkDeniedError(event.action.error) ||
          (!info.isLabeled && isDeniedLabelReadError(event.action.error));
        if (isComputerDenial) {
          this.recordDenied(info.computerId, event.action.error, event.query.queryHash);
          return;
        }
        const deniedError = this.deniedComputers.get(info.computerId);
        if (deniedError) {
          // 200 -> 403 -> 503: keep cached data purged without advancing the denial epoch.
          purgeUnlabeledQuery(event.query, deniedError);
        }
        return;
      }

      if (event.action.type === "success") {
        const deniedError = this.deniedComputers.get(info.computerId);
        const lastDenial = this.lastDeniedEpoch.get(info.computerId) ?? 0;
        if (event.action.manual === true) {
          if (deniedError) purgeUnlabeledQuery(event.query, deniedError);
          return;
        }
        const startedEpoch = this.activeFetchEpoch.get(event.query.queryHash) ?? 0;
        if (lastDenial > 0 && startedEpoch <= lastDenial) {
          purgeUnlabeledQuery(
            event.query,
            deniedError ?? DEFAULT_UNLABELED_DENIED_ERROR(getLocale())
          );
          return;
        }
        if (!deniedError) {
          const pending = this.pendingRecovery.get(info.computerId);
          if (pending && pending.failedQueryHashes.has(event.query.queryHash)) {
            this.pendingRecovery.delete(info.computerId);
            this.clearProbeCooldown(info.computerId);
          }
          return;
        }
        if (!info.isHead) {
          purgeUnlabeledQuery(event.query, deniedError);
          return;
        }
        if (info.isLabeled && info.isMultiPage) {
          const pageData = event.action.data as SessionCatalogPageResponse | undefined;
          if (
            pageData !== undefined &&
            !isValidSessionCatalogPageLabelContract(info.filters, pageData, undefined, getLocale())
          ) {
            purgeUnlabeledQuery(event.query, deniedError);
            return;
          }
        }
        const failedHashes = this.deniedSourceHashes.get(info.computerId);
        this.deniedSourceHashes.delete(info.computerId);
        if (failedHashes && failedHashes.size > 0 && !failedHashes.has(event.query.queryHash)) {
          this.pendingRecovery.set(info.computerId, {
            failedQueryHashes: new Set(failedHashes),
            releasedAt: Date.now(),
          });
        } else {
          this.pendingRecovery.delete(info.computerId);
          this.clearProbeCooldown(info.computerId);
        }
        this.deniedComputers.delete(info.computerId);
        this.releasePurgedSiblingQueries(info.computerId, event.query, deniedError, failedHashes);
        this.emit();
      }
    });
    for (const query of queryClient.getQueryCache().getAll()) {
      const info = classifyCatalogListKey(query.queryKey);
      if (!info || query.state.status !== "error" || this.deniedComputers.has(info.computerId)) {
        continue;
      }
      const err = query.state.error;
      if (isComputerLinkDeniedError(err) || (!info.isLabeled && isDeniedLabelReadError(err))) {
        this.recordDenied(info.computerId, err, query.queryHash);
      }
    }
  }

  recordDenied(computerId: ComputerId, error: unknown, sourceQueryHash?: string): void {
    const cid = normalizeComputerId(computerId);
    this.eventEpoch += 1;
    this.lastDeniedEpoch.set(cid, this.eventEpoch);
    const err = error instanceof Error ? error : DEFAULT_UNLABELED_DENIED_ERROR(getLocale());
    const pending = this.pendingRecovery.get(cid);
    const reDeniedBeforeConfirmation =
      pending !== undefined && Date.now() - pending.releasedAt < REMOTE_DENIAL_PROBE_COOLDOWN_MS;
    if (pending !== undefined) {
      this.pendingRecovery.delete(cid);
    }
    if (reDeniedBeforeConfirmation) {
      this.scheduleProbeCooldown(cid);
    }
    const deniedHashes = this.deniedSourceHashes.get(cid) ?? new Set<string>();
    if (sourceQueryHash) {
      deniedHashes.add(sourceQueryHash);
      this.deniedSourceHashes.set(cid, deniedHashes);
    }
    const changed = !this.deniedComputers.has(cid) || reDeniedBeforeConfirmation;
    this.deniedComputers.set(cid, err);
    this.purgeComputerListQueries(cid, err, deniedHashes, sourceQueryHash);
    if (changed) this.emit();
  }

  isDenied(computerId: ComputerId): boolean {
    return this.deniedComputers.has(normalizeComputerId(computerId));
  }

  getLastDeniedEpoch(computerId: ComputerId): number {
    return this.lastDeniedEpoch.get(normalizeComputerId(computerId)) ?? 0;
  }

  canProbeRecovery(computerId: ComputerId): boolean {
    const until = this.probeCooldownUntil.get(normalizeComputerId(computerId));
    return until === undefined || Date.now() >= until;
  }

  hasAnyDenied(): boolean {
    return this.deniedComputers.size > 0;
  }

  isQueryPreDenial(computerId: ComputerId, queryHash: string): boolean {
    const lastDenial = this.lastDeniedEpoch.get(normalizeComputerId(computerId)) ?? 0;
    if (lastDenial <= 0) return false;
    return (this.activeFetchEpoch.get(queryHash) ?? 0) <= lastDenial;
  }

  getVersion = (): number => this.version;

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  private scheduleProbeCooldown(computerId: string): void {
    this.clearProbeCooldown(computerId);
    this.probeCooldownUntil.set(computerId, Date.now() + REMOTE_DENIAL_PROBE_COOLDOWN_MS);
    const timer = setTimeout(() => {
      this.probeCooldownTimers.delete(computerId);
      this.probeCooldownUntil.delete(computerId);
      if (this.deniedComputers.has(computerId)) this.emit();
    }, REMOTE_DENIAL_PROBE_COOLDOWN_MS);
    if (typeof timer === "object" && timer !== null && "unref" in timer) {
      (timer as { unref?: () => void }).unref?.();
    }
    this.probeCooldownTimers.set(computerId, timer);
  }

  private clearProbeCooldown(computerId: string): void {
    const existing = this.probeCooldownTimers.get(computerId);
    if (existing !== undefined) {
      clearTimeout(existing);
      this.probeCooldownTimers.delete(computerId);
    }
    this.probeCooldownUntil.delete(computerId);
  }

  private emit(): void {
    this.version += 1;
    for (const listener of this.listeners) listener();
  }

  private purgeComputerListQueries(
    computerId: string,
    err: Error,
    deniedHashes: ReadonlySet<string>,
    sourceQueryHash?: string
  ): void {
    const listPrefix = sessionKeys.forComputer(computerId).lists();
    const siblingFacets = this.purgedSiblingFacets.get(computerId) ?? new Set<string>();
    for (const hash of deniedHashes) siblingFacets.delete(hash);
    for (const query of this.queryClient.getQueryCache().findAll({ queryKey: listPrefix })) {
      const kind = query.queryKey[5];
      const isListObject = isSessionsListQueryKey(query.queryKey);
      if (kind !== "page" && kind !== "board" && kind !== "facets" && !isListObject) continue;
      if (deniedHashes.has(query.queryHash)) {
        // Keep an earlier denied query's own real error intact (#610); only clear stale data if any.
        if (
          query.queryHash !== sourceQueryHash &&
          query.state.status === "error" &&
          query.state.data === undefined &&
          query.state.dataUpdatedAt === 0
        ) {
          continue;
        }
        purgeUnlabeledQuery(query, err);
        continue;
      }
      if (kind === "facets") {
        siblingFacets.add(query.queryHash);
      }
      purgeUnlabeledQuery(query, err);
    }
    if (siblingFacets.size > 0) this.purgedSiblingFacets.set(computerId, siblingFacets);
    else this.purgedSiblingFacets.delete(computerId);
  }

  private releasePurgedSiblingQueries(
    computerId: string,
    recoveredQuery: Query<unknown, Error, unknown, readonly unknown[]>,
    deniedError: Error,
    deniedHashes?: ReadonlySet<string>
  ): void {
    const siblingFacets = this.purgedSiblingFacets.get(computerId);
    this.purgedSiblingFacets.delete(computerId);
    if (!siblingFacets || siblingFacets.size === 0) return;
    const listPrefix = sessionKeys.forComputer(computerId).lists();
    const releasedHashes = new Set<string>();
    for (const query of this.queryClient.getQueryCache().findAll({ queryKey: listPrefix })) {
      if (query === recoveredQuery || query.queryKey[5] !== "facets") continue;
      if (deniedHashes?.has(query.queryHash)) continue;
      if (!siblingFacets.has(query.queryHash)) continue;
      if (query.state.status !== "error" || query.state.error !== deniedError) continue;
      query.setState({
        status: "pending",
        error: null,
        errorUpdatedAt: 0,
        isInvalidated: true,
      });
      releasedHashes.add(query.queryHash);
    }
    if (releasedHashes.size > 0) {
      void this.queryClient.invalidateQueries({
        queryKey: listPrefix,
        predicate: query => releasedHashes.has(query.queryHash),
      });
    }
  }
}

const unlabeledDenialStores = new WeakMap<QueryClient, UnlabeledCatalogDenialStore>();

export function getUnlabeledCatalogDenialStore(
  queryClient: QueryClient | undefined
): UnlabeledCatalogDenialStore | null {
  if (!queryClient) return null;
  let store = unlabeledDenialStores.get(queryClient);
  if (!store) {
    store = new UnlabeledCatalogDenialStore(queryClient);
    unlabeledDenialStores.set(queryClient, store);
  }
  return store;
}

export function isUnlabeledCatalogDenied(
  queryClient: QueryClient | undefined,
  computerId: ComputerId
): boolean {
  const store = queryClient ? unlabeledDenialStores.get(queryClient) : undefined;
  return store ? store.isDenied(computerId) : false;
}

export function canProbeUnlabeledCatalogRecovery(
  queryClient: QueryClient | undefined,
  computerId: ComputerId
): boolean {
  const store = queryClient ? unlabeledDenialStores.get(queryClient) : undefined;
  return store ? store.canProbeRecovery(computerId) : true;
}
