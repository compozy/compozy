import type { QueryClient } from "@tanstack/react-query";

import { sessionKeys } from "./query-keys";

function parseDeniedRowTargets(deniedRowTargets: string): Map<string, Set<string>> {
  const byComputer = new Map<string, Set<string>>();
  for (const line of deniedRowTargets.split("\n")) {
    if (!line) continue;
    const [cid, profileId = ""] = line.split("\u0000");
    if (!cid) continue;
    const profiles = byComputer.get(cid) ?? new Set<string>();
    profiles.add(profileId);
    byComputer.set(cid, profiles);
  }
  return byComputer;
}

function listRowQueryFilters(
  key: readonly unknown[],
  listsPrefixLength: number
): Record<string, unknown> | null {
  if (typeof key[listsPrefixLength] !== "string") return null;
  const segment = key[listsPrefixLength + 1];
  if (segment === "page") {
    if (key.length !== listsPrefixLength + 3 && key.length !== listsPrefixLength + 4) return null;
    const filters = key[listsPrefixLength + 2];
    return filters !== null && typeof filters === "object"
      ? (filters as Record<string, unknown>)
      : null;
  }
  if (key.length === listsPrefixLength + 2 && segment !== null && typeof segment === "object") {
    return segment as Record<string, unknown>;
  }
  return null;
}

function matchesDeniedListRowQuery(
  key: readonly unknown[],
  listsPrefix: readonly unknown[],
  profiles: ReadonlySet<string>
): boolean {
  if (key.length < listsPrefix.length + 2) return false;
  for (let i = 0; i < listsPrefix.length; i++) {
    if (key[i] !== listsPrefix[i]) return false;
  }
  const filters = listRowQueryFilters(key, listsPrefix.length);
  if (!filters) return false;
  if (profiles.has("")) return true;
  if (Reflect.get(filters, "all_profiles") === true) return true;
  const profile = Reflect.get(filters, "profile");
  return typeof profile === "string" && profiles.has(profile);
}

/**
 * Cancels and evicts ONLY List row queries (`lists()/[ws]/page|filters`) belonging to profiles
 * denied by the API (403), leaving healthy sibling profiles, facets, board, folders, launch
 * previews, details, and label catalogs intact.
 */
export function evictDeniedProfileSessionRows(
  queryClient: QueryClient,
  deniedRowTargets: string
): void {
  const byComputer = parseDeniedRowTargets(deniedRowTargets);
  for (const [cid, profiles] of byComputer) {
    const listsPrefix = sessionKeys.forComputer(cid).lists();
    const predicate = (query: { queryKey: readonly unknown[] }) =>
      matchesDeniedListRowQuery(query.queryKey, listsPrefix, profiles);
    void queryClient.cancelQueries({ queryKey: listsPrefix, predicate });
    queryClient.removeQueries({ queryKey: listsPrefix, predicate });
  }
}

/**
 * Continuously enforces List row cache eviction for denied profiles until unsubscribed
 * (preventing late in-flight row responses or manual cache writes from resurrecting denied rows).
 */
export function guardDeniedProfileSessionRows(
  queryClient: QueryClient,
  deniedRowTargets: string
): () => void {
  evictDeniedProfileSessionRows(queryClient, deniedRowTargets);
  const targets = [...parseDeniedRowTargets(deniedRowTargets)].map(([cid, profiles]) => ({
    listsPrefix: sessionKeys.forComputer(cid).lists(),
    profiles,
  }));
  if (targets.length === 0) return () => undefined;
  return queryClient.getQueryCache().subscribe(event => {
    if (event.type !== "added" && (event.type !== "updated" || event.action.type !== "success")) {
      return;
    }
    const key = event.query.queryKey;
    if (targets.some(t => matchesDeniedListRowQuery(key, t.listsPrefix, t.profiles))) {
      void queryClient.cancelQueries({ queryKey: key, exact: true });
      queryClient.removeQueries({ queryKey: key, exact: true });
    }
  });
}
