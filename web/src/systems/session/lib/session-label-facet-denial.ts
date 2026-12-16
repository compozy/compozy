import { hashKey, type QueryClient, type UseQueryResult } from "@tanstack/react-query";

import type { SessionCatalogFacetsPayload } from "../hooks/use-computer-sessions-sources";
import { emptyFacetsPayload } from "./computer-sessions-source-helpers";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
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

function isFacetQueryKey(queryKey: readonly unknown[]): boolean {
  return (
    queryKey.length >= 7 &&
    queryKey[0] === "computer" &&
    typeof queryKey[1] === "string" &&
    queryKey[2] === "sessions" &&
    queryKey[3] === "list" &&
    queryKey[5] === "facets"
  );
}

/**
 * QueryClient-scoped sticky denial store for per-profile label facet 403s (`#634`).
 *
 * Keeps a `(computer, profile, selector)` facet query denied across subsequent 503 or transport
 * errors until a genuine post-denial 200 settles for that exact facet query key. Plain 503s with
 * no prior 403 remain ordinary retryable failures, and independent Kanban observers are untouched.
 */
export class LabelFacetDenialStore {
  private readonly deniedEpoch = new Map<string, number>();
  private readonly activeFetchEpoch = new Map<string, number>();
  private readonly listeners = new Set<() => void>();
  private eventEpoch = 0;
  private version = 0;

  constructor(queryClient: QueryClient) {
    queryClient.getQueryCache().subscribe(event => {
      if (event.type === "removed") {
        this.activeFetchEpoch.delete(event.query.queryHash);
        return;
      }
      if (event.type !== "updated" || !isFacetQueryKey(event.query.queryKey)) return;
      const hash = event.query.queryHash;

      if (event.action.type === "fetch") {
        this.eventEpoch += 1;
        this.activeFetchEpoch.set(hash, this.eventEpoch);
        return;
      }

      if (event.action.type === "error") {
        if (isProfileLabelFacetDeniedError(event.action.error)) {
          this.eventEpoch += 1;
          this.deniedEpoch.set(hash, this.eventEpoch);
          this.emit();
        }
        return;
      }

      if (event.action.type === "success") {
        if (event.action.manual === true) return;
        const deniedAt = this.deniedEpoch.get(hash);
        if (deniedAt === undefined) return;
        const startedAt = this.activeFetchEpoch.get(hash) ?? 0;
        if (startedAt <= deniedAt) return;
        this.deniedEpoch.delete(hash);
        this.emit();
      }
    });

    for (const query of queryClient.getQueryCache().getAll()) {
      if (!isFacetQueryKey(query.queryKey) || query.state.status !== "error") continue;
      if (isProfileLabelFacetDeniedError(query.state.error)) {
        this.eventEpoch += 1;
        this.deniedEpoch.set(query.queryHash, this.eventEpoch);
      }
    }
  }

  isDeniedKey(queryKey: readonly unknown[]): boolean {
    if (this.deniedEpoch.size === 0) return false;
    return this.deniedEpoch.has(hashKey(queryKey));
  }

  getVersion = (): number => this.version;

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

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
