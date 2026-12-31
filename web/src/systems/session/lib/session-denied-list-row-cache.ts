import type { Query, QueryClient } from "@tanstack/react-query";

import { sessionKeys } from "./query-keys";

interface DeniedComputerRule {
  computerWide: boolean;
  profiles: Set<string>;
}

function parseDeniedRowTargets(deniedRowTargets: string): Map<string, DeniedComputerRule> {
  const byComputer = new Map<string, DeniedComputerRule>();
  for (const line of deniedRowTargets.split("\n")) {
    if (!line) continue;
    const [cid, profileId = "", scope = ""] = line.split("\u0000");
    if (!cid) continue;
    const rule = byComputer.get(cid) ?? { computerWide: false, profiles: new Set<string>() };
    if (!profileId || scope === "computer") {
      rule.computerWide = true;
    } else {
      rule.profiles.add(profileId);
    }
    byComputer.set(cid, rule);
  }
  return byComputer;
}

function catalogRowQueryFilters(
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

function isBoardCatalogFilters(filters: Record<string, unknown>): boolean {
  const boardColumn = Reflect.get(filters, "board_column");
  if (Array.isArray(boardColumn) && boardColumn.length > 0) return true;
  if (typeof boardColumn === "string" && boardColumn.length > 0) return true;
  // A grouped Pinned list read pages rows too (the daemon refuses threads with pins); it is a list.
  if (Reflect.get(filters, "pinned") === "only") return false;
  return Reflect.get(filters, "label_view") === "rows";
}

function matchesDeniedListRowQuery(
  query: Pick<Query, "queryKey" | "isActive">,
  listsPrefix: readonly unknown[],
  rule: DeniedComputerRule
): boolean {
  const key = query.queryKey;
  if (key.length < listsPrefix.length + 2) return false;
  for (let i = 0; i < listsPrefix.length; i++) {
    if (key[i] !== listsPrefix[i]) return false;
  }
  const filters = catalogRowQueryFilters(key, listsPrefix.length);
  if (!filters || query.isActive()) return false;
  if (rule.computerWide) return true;
  // List-specific per-profile facet denial never cancels or evicts Kanban queries (`board_column`
  // or `label_view: "rows"`) or queries with an active independent observer (e.g. a permitted
  // Kanban label column or second window). The denied List window's own observers unmount or
  // disable via `applyDeniedLabelFacets` and are evicted as soon as `query.isActive()` is false.
  if (isBoardCatalogFilters(filters)) return false;
  if (Reflect.get(filters, "all_profiles") === true) return true;
  const profile = Reflect.get(filters, "profile");
  return typeof profile === "string" && rule.profiles.has(profile);
}

/**
 * Cancels and evicts List row queries (`lists()/[ws]/page|filters`) belonging to profiles denied
 * by the API (403), leaving healthy sibling profiles, independently observed Kanban/other-window
 * queries, facets, board, folders, launch previews, details, and label catalogs intact.
 */
export function evictDeniedProfileSessionRows(
  queryClient: QueryClient,
  deniedRowTargets: string
): void {
  const byComputer = parseDeniedRowTargets(deniedRowTargets);
  for (const [cid, rule] of byComputer) {
    const listsPrefix = sessionKeys.forComputer(cid).lists();
    const predicate = (query: Query) => matchesDeniedListRowQuery(query, listsPrefix, rule);
    void queryClient.cancelQueries({ queryKey: listsPrefix, predicate });
    queryClient.removeQueries({ queryKey: listsPrefix, predicate });
  }
}

/**
 * Continuously enforces List row cache eviction for denied profiles until unsubscribed:
 * - Cleans unobserved or disabled List row caches (on `observerRemoved` / `observerOptionsUpdated`,
 *   or if a late unobserved fetch/write lands via `updated` `"fetch"` / `"success"`).
 * - Does not evict on `"added"` before `observerAdded` attaches, so newly mounted permitted Kanban
 *   or second-window observers on the same profile start and refresh cleanly.
 * - Still clears catalog page caches on computer-wide loss of access (`computerWide`).
 */
export function guardDeniedProfileSessionRows(
  queryClient: QueryClient,
  deniedRowTargets: string
): () => void {
  evictDeniedProfileSessionRows(queryClient, deniedRowTargets);
  const targets = [...parseDeniedRowTargets(deniedRowTargets)].map(([cid, rule]) => ({
    listsPrefix: sessionKeys.forComputer(cid).lists(),
    rule,
  }));
  if (targets.length === 0) return () => undefined;
  return queryClient.getQueryCache().subscribe(event => {
    const shouldCheck =
      event.type === "observerRemoved" ||
      event.type === "observerOptionsUpdated" ||
      (event.type === "updated" &&
        (event.action.type === "success" || event.action.type === "fetch"));
    if (!shouldCheck) return;
    const query = event.query;
    if (targets.some(t => matchesDeniedListRowQuery(query, t.listsPrefix, t.rule))) {
      void queryClient.cancelQueries({ queryKey: query.queryKey, exact: true });
      queryClient.removeQueries({ queryKey: query.queryKey, exact: true });
    }
  });
}
