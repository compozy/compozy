import { hashKey, type QueryClient, type UseQueryResult } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionCatalogFacetsPayload } from "../hooks/use-computer-sessions-sources";
import type { SessionListFilters } from "../types";
import { emptyFacetsPayload } from "./computer-sessions-source-helpers";
import { isLabeledCatalogQuery } from "./session-labeled-catalog-gate-keys";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import { normalizeSessionListFilters } from "./session-list-query";
import { isComputerLinkDeniedError } from "./session-unlabeled-catalog-denial";

export type ClassifiedFacetSpec =
  | { kind: "healthy"; payload: SessionCatalogFacetsPayload }
  | { kind: "query_error"; query: UseQueryResult<SessionCatalogFacetsPayload> }
  | { kind: "denied"; computerWide: boolean }
  | { kind: "catalog_error" | "offline" | "unsupported" | "loading" };

export interface ClassifiableFacetSpec {
  catalogStatus: SessionLabelSourceCatalog["status"];
  archivedStatus: SessionLabelSourceCatalog["archivedLabelsStatus"];
  enabled: boolean;
  impossible: boolean;
}

/** True when a label-facet error indicates any 403/forbidden denial (link-wide or profile-scoped). */
export function isDeniedFacetError(error: unknown): boolean {
  if (isComputerLinkDeniedError(error)) return true;
  if (!error || typeof error !== "object") return false;
  const code = Reflect.get(error, "code") ?? Reflect.get(error, "labelCode");
  return Reflect.get(error, "status") === 403 || code === "session_label_forbidden";
}

/** Classifies a per-(computer, profile) label facet spec, keeping 403 denials sticky across 503s until 200. */
export function classifyFacetSpec(
  spec: ClassifiableFacetSpec,
  query: UseQueryResult<SessionCatalogFacetsPayload> | undefined,
  stickyDenied = false
): ClassifiedFacetSpec {
  if (spec.catalogStatus === "forbidden") return { kind: "denied", computerWide: false };
  if (spec.catalogStatus === "offline") return { kind: "offline" };
  if (spec.catalogStatus === "unsupported") return { kind: "unsupported" };
  if (spec.catalogStatus === "error") return { kind: "catalog_error" };
  if (spec.impossible) return { kind: "healthy", payload: emptyFacetsPayload() };
  if (!spec.enabled) {
    // Disabled specs must never read stale cached query data.
    return { kind: spec.archivedStatus === "error" ? "catalog_error" : "loading" };
  }
  if (!query) return { kind: "loading" };
  // Check error before data so failed background refreshes with stale cached data never count.
  if (query.isError) {
    if (isDeniedFacetError(query.error)) {
      return { kind: "denied", computerWide: isComputerLinkDeniedError(query.error) };
    }
    if (stickyDenied) return { kind: "denied", computerWide: false };
    return { kind: "query_error", query };
  }
  if (stickyDenied) return { kind: "denied", computerWide: false };
  if (query.isSuccess && query.data !== undefined) {
    return { kind: "healthy", payload: query.data };
  }
  return { kind: "loading" };
}

/** True when a label-facet error is a per-profile denial (`403` / `session_label_forbidden`, not link-wide). */
export function isProfileLabelFacetDeniedError(error: unknown): boolean {
  return isDeniedFacetError(error) && !isComputerLinkDeniedError(error);
}

/**
 * Stable revision-independent denial identity for a `(computer, profile, population, selector)`
 * label facet (`#662`, `#664`, `#701`, `#706`). Keeps every wire population parameter that
 * `sessionFacetsOptions` preserves (including `subagents`, `pinned`, `label_view`, etc.; never the
 * row-only `include_labels`) plus a boolean flag indicating whether `label_catalog_revision` was
 * requested (never the revision value itself) so plain facets and narrower populations cannot release a label-authorized or wider
 * population's `403`, while revision bumps and search text changes never grow store entries.
 */
export function canonicalLabelFacetDenialKey(
  computerId: ComputerId,
  filters: SessionListFilters
): string {
  const normalized = normalizeSessionListFilters(filters);
  const {
    q: _search,
    badge: _badge,
    attention: _attention,
    limit: _limit,
    skip_total: _skip,
    sort: _sort,
    include_health: _health,
    include_ancestors: _ancestors,
    ancestor_scope: _ancestorScope,
    search_fields: _fields,
    board_column: _column,
    folder: _folder,
    label_catalog_revision: labelCatalogRevision,
    label_sort_group: _labelSortGroup,
    label_sort_order: _labelSortOrder,
    label_bucket: _labelBucket,
    include_labels: _includeLabels,
    ...stableScope
  } = normalized;
  const requiresLabelAuth = Boolean(labelCatalogRevision) || stableScope.label_view !== undefined;
  return hashKey([
    "label-facet-denial",
    normalizeComputerId(computerId),
    stableScope.workspace_id ?? "",
    requiresLabelAuth,
    stableScope,
  ]);
}

function profileDenialKey(computerId: ComputerId, filters: SessionListFilters): string | null {
  const normalized = normalizeSessionListFilters(filters);
  if (normalized.all_profiles === true) return null;
  return `${normalizeComputerId(computerId)}\0${normalized.profile?.trim() ?? ""}`;
}

interface ParsedFacetDenialQuery {
  stableKey: string;
  profileKey: string | null;
  requiresLabelAuth: boolean;
}

function parseFacetDenialQueryKey(queryKey: readonly unknown[]): ParsedFacetDenialQuery | null {
  if (
    queryKey.length < 7 ||
    queryKey[0] !== "computer" ||
    typeof queryKey[1] !== "string" ||
    queryKey[2] !== "sessions" ||
    queryKey[3] !== "list" ||
    queryKey[5] !== "facets"
  ) {
    return null;
  }
  const filters = queryKey[6];
  if (!filters || typeof filters !== "object") return null;
  const typedFilters = filters as SessionListFilters;
  const normalized = normalizeSessionListFilters(typedFilters);
  return {
    stableKey: canonicalLabelFacetDenialKey(queryKey[1], normalized),
    profileKey: profileDenialKey(queryKey[1], normalized),
    requiresLabelAuth:
      Boolean(normalized.label_catalog_revision) || normalized.label_view !== undefined,
  };
}

/**
 * QueryClient-scoped sticky denial store for per-profile label facet 403s
 * (`#634`, `#662`, `#664`, `#701`, `#706`, `#715`, `#716`, `#739`, `#747`, `#753`, `#757`, `#770`).
 *
 * Online release is keyed by exact revision-independent `(computer, profile, population, selector)`
 * identity plus a label-authorization flag so neither narrower populations nor plain facets can
 * release a denial entry, while revision bumps and search text changes never grow entries.
 * While any denial exists for `(computer, profile)`, other label-authorized identities of that
 * `(computer, profile)` stay denied online unless they obtain their own post-denial 200 started
 * strictly after the monotonic `profileLatestDenialEpoch` (`#739`, `#747`). Only a transition into
 * denied (a newly denied identity or a previously released identity denied again) advances
 * `profileLatestDenialEpoch` and clears earlier authorizations for that `(computer, profile)`, so
 * repeated 403 polls on an already-denied identity never cause hide/show flicker in authorized
 * sibling identities (`#770-2`). Query GC drops authorizations whose facet queries are no longer
 * cached (`#757`). Offline fallback applies a coarse fail-closed `(computer, profile)` veto for
 * every label-constrained read (`isLabeledCatalogQuery`), leaving ordinary unfiltered reads
 * untouched (`#719`, `#751`).
 */
export class LabelFacetDenialStore {
  private readonly deniedEpoch = new Map<string, number>();
  private readonly deniedByProfile = new Map<string, Set<string>>();
  private readonly profileLatestDenialEpoch = new Map<string, number>();
  private readonly authorizedEpoch = new Map<string, number>();
  private readonly authorizedProfileKeys = new Map<string, string>();
  private readonly cachedHashesByKey = new Map<string, Set<string>>();
  private readonly hashToStableKey = new Map<string, string>();
  private readonly activeFetchEpoch = new Map<string, number>();
  private readonly listeners = new Set<() => void>();
  private eventEpoch = 0;
  private version = 0;

  constructor(queryClient: QueryClient) {
    queryClient.getQueryCache().subscribe(event => {
      if (event.type === "added") {
        const addedParsed = parseFacetDenialQueryKey(event.query.queryKey);
        if (addedParsed) {
          this.trackCachedQueryHash(event.query.queryHash, addedParsed.stableKey);
        }
        return;
      }
      if (event.type === "removed") {
        const hash = event.query.queryHash;
        this.activeFetchEpoch.delete(hash);
        const stableKey = this.hashToStableKey.get(hash);
        if (stableKey === undefined) return;
        this.hashToStableKey.delete(hash);
        const hashes = this.cachedHashesByKey.get(stableKey);
        if (hashes) {
          hashes.delete(hash);
          if (hashes.size > 0) return;
          this.cachedHashesByKey.delete(stableKey);
        }
        // No production path removes an observed facet query, so dropping an unobserved
        // authorization here changes no active subscriber's visible state and does not emit.
        this.authorizedEpoch.delete(stableKey);
        this.authorizedProfileKeys.delete(stableKey);
        return;
      }
      if (event.type !== "updated") return;
      const parsed = parseFacetDenialQueryKey(event.query.queryKey);
      if (!parsed) return;
      const { stableKey, profileKey, requiresLabelAuth } = parsed;
      const hash = event.query.queryHash;
      if (!this.hashToStableKey.has(hash)) {
        this.trackCachedQueryHash(hash, stableKey);
      }

      if (event.action.type === "fetch") {
        this.eventEpoch += 1;
        this.activeFetchEpoch.set(hash, this.eventEpoch);
        return;
      }

      if (event.action.type === "error") {
        if (isProfileLabelFacetDeniedError(event.action.error)) {
          this.eventEpoch += 1;
          if (this.recordDenial(stableKey, profileKey, this.eventEpoch)) {
            this.emit();
          }
        }
        return;
      }

      if (event.action.type === "success") {
        if (event.action.manual === true) return;
        const startedAt = this.activeFetchEpoch.get(hash) ?? 0;
        let changed = false;

        const deniedAt = this.deniedEpoch.get(stableKey);
        if (deniedAt !== undefined && startedAt > deniedAt) {
          this.clearDenial(stableKey, profileKey);
          changed = true;
        }

        if (requiresLabelAuth && profileKey) {
          const latestDenial = this.profileLatestDenialEpoch.get(profileKey);
          if (latestDenial !== undefined && startedAt > latestDenial) {
            const prevAuth = this.authorizedEpoch.get(stableKey) ?? 0;
            if (startedAt > prevAuth) {
              const wasAuthorized = prevAuth > latestDenial;
              this.authorizedEpoch.set(stableKey, startedAt);
              this.authorizedProfileKeys.set(stableKey, profileKey);
              if (!wasAuthorized) {
                changed = true;
              }
            }
          }
        }

        if (changed) this.emit();
      }
    });

    for (const query of queryClient.getQueryCache().getAll()) {
      const parsed = parseFacetDenialQueryKey(query.queryKey);
      if (!parsed) continue;
      this.trackCachedQueryHash(query.queryHash, parsed.stableKey);
      if (query.state.status === "error" && isProfileLabelFacetDeniedError(query.state.error)) {
        this.eventEpoch += 1;
        this.recordDenial(parsed.stableKey, parsed.profileKey, this.eventEpoch);
      }
    }
  }

  isDeniedKey(queryKey: readonly unknown[]): boolean {
    if (this.deniedEpoch.size === 0) return false;
    const parsed = parseFacetDenialQueryKey(queryKey);
    if (!parsed) return false;
    if (this.deniedEpoch.has(parsed.stableKey)) return true;
    if (!parsed.requiresLabelAuth || !parsed.profileKey) return false;
    const latestProfileDenial = this.profileLatestDenialEpoch.get(parsed.profileKey);
    if (latestProfileDenial === undefined) return false;
    const authorizedAt = this.authorizedEpoch.get(parsed.stableKey) ?? 0;
    return authorizedAt <= latestProfileDenial;
  }

  isDeniedFilters(computerId: ComputerId, filters: SessionListFilters): boolean {
    if (this.deniedEpoch.size === 0) return false;
    return this.deniedEpoch.has(canonicalLabelFacetDenialKey(computerId, filters));
  }

  hasDeniedProfile(computerId: ComputerId, filters: SessionListFilters): boolean {
    if (this.deniedByProfile.size === 0) return false;
    const profileKey = profileDenialKey(computerId, filters);
    return profileKey !== null && this.deniedByProfile.has(profileKey);
  }

  getDeniedCount(): number {
    return this.deniedEpoch.size;
  }

  getAuthorizedCount(): number {
    return this.authorizedEpoch.size;
  }

  getVersion = (): number => this.version;

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  private trackCachedQueryHash(hash: string, stableKey: string): void {
    this.hashToStableKey.set(hash, stableKey);
    let hashes = this.cachedHashesByKey.get(stableKey);
    if (!hashes) {
      hashes = new Set<string>();
      this.cachedHashesByKey.set(stableKey, hashes);
    }
    hashes.add(hash);
  }

  private clearProfileAuthorizations(profileKey: string): void {
    for (const [authKey, authProfile] of this.authorizedProfileKeys) {
      if (authProfile === profileKey) {
        this.authorizedProfileKeys.delete(authKey);
        this.authorizedEpoch.delete(authKey);
      }
    }
  }

  private recordDenial(stableKey: string, profileKey: string | null, epoch: number): boolean {
    const isTransitionIntoDenied = !this.deniedEpoch.has(stableKey);
    this.deniedEpoch.set(stableKey, epoch);
    if (!profileKey) return isTransitionIntoDenied;
    let entries = this.deniedByProfile.get(profileKey);
    if (!entries) {
      entries = new Set<string>();
      this.deniedByProfile.set(profileKey, entries);
    }
    entries.add(stableKey);
    if (isTransitionIntoDenied) {
      const prevLatest = this.profileLatestDenialEpoch.get(profileKey) ?? 0;
      if (epoch > prevLatest) {
        this.profileLatestDenialEpoch.set(profileKey, epoch);
      }
      this.clearProfileAuthorizations(profileKey);
    }
    return isTransitionIntoDenied;
  }

  private clearDenial(stableKey: string, profileKey: string | null): void {
    this.deniedEpoch.delete(stableKey);
    if (!profileKey) return;
    const entries = this.deniedByProfile.get(profileKey);
    if (!entries) return;
    entries.delete(stableKey);
    if (entries.size === 0) {
      this.deniedByProfile.delete(profileKey);
      this.profileLatestDenialEpoch.delete(profileKey);
      this.clearProfileAuthorizations(profileKey);
    }
  }

  private emit(): void {
    this.version += 1;
    for (const listener of this.listeners) listener();
  }
}

const labelFacetDenialStores = new WeakMap<QueryClient, LabelFacetDenialStore>();

export function getLabelFacetDenialStore(
  queryClient: QueryClient | undefined
): LabelFacetDenialStore | null {
  if (!queryClient) return null;
  let store = labelFacetDenialStores.get(queryClient);
  if (!store) {
    store = new LabelFacetDenialStore(queryClient);
    labelFacetDenialStores.set(queryClient, store);
  }
  return store;
}

export function isLabelFacetDeniedForOfflineFallback(
  queryClient: QueryClient | undefined,
  filters: SessionListFilters,
  computerId: ComputerId
): boolean {
  if (!queryClient) return false;
  const store = labelFacetDenialStores.get(queryClient);
  if (!store || store.getDeniedCount() === 0) return false;
  const normalized = normalizeSessionListFilters(filters);
  if (normalized.all_profiles === true || !isLabeledCatalogQuery(normalized)) return false;
  return store.hasDeniedProfile(computerId, normalized);
}
