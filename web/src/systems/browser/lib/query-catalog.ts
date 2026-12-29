import {
  replaceEqualDeep,
  type InfiniteData,
  type Query,
  type QueryClient,
} from "@tanstack/react-query";

import type { BrowserCatalogChange } from "../adapters/browser-catalog-events";
import type { BrowserCatalogPosition, BrowserScope, BrowserTab, BrowserTabPage } from "../types";
import { browserKeys } from "./query-keys";

/** Whether `held` already includes everything up to `position`. */
export function catalogCovers(
  held: BrowserCatalogPosition | undefined,
  position: BrowserCatalogPosition
) {
  return held !== undefined && held.epoch === position.epoch && held.seq >= position.seq;
}

/** The pages of a list or of a count. Both live under the tab keys. */
function heldPages(data: unknown): BrowserTabPage[] {
  if (!data || typeof data !== "object") return [];
  if ("pages" in data) return (data as InfiniteData<BrowserTabPage>).pages;
  return [data as BrowserTabPage];
}

/** A list of many pages is only as fresh as its first page. Older computers send no position. */
function heldPosition(data: unknown): BrowserCatalogPosition | undefined {
  return heldPages(data)[0]?.catalog;
}

/** Drops a list read that is older than the one on screen; epochs of two daemons never compare. */
export function keepNewerTabPages(held: unknown, next: unknown): unknown {
  const before = heldPosition(held);
  const after = heldPosition(next);
  if (before && after && before.epoch === after.epoch && after.seq < before.seq) return held;
  return replaceEqualDeep(held, next);
}

interface TabList {
  workspaceId: string;
  /** The list holds closed tabs. */
  closed: boolean;
  /** The Browser a list is limited to; null when it holds every Browser of the workspace. */
  home: string | null;
  /** The home that the held tabs name. */
  holds: string | undefined;
}

/** Reads a cached tab list or count back into the Browsers it covers. */
function tabList(query: Query, scope: BrowserScope): TabList | undefined {
  const prefix = browserKeys.profile(scope);
  const key = query.queryKey;
  if (prefix.some((part, index) => key[index] !== part)) return;
  const [kind, workspaceId, tabs, list, home] = key.slice(prefix.length);
  const pages = heldPages(query.state.data);
  if (kind !== "workspace" || tabs !== "tabs" || typeof workspaceId !== "string") return;
  return {
    workspaceId,
    closed: list === "closed",
    home: typeof home === "string" ? home : null,
    holds: pages.flatMap(page => page.tabs ?? [])[0]?.home_session_id,
  };
}

type BrowserCatalogTarget = Pick<
  BrowserCatalogChange,
  "workspace_id" | "home_session_id" | "previous_home_session_id"
>;

function reads(list: TabList, scope: BrowserScope, change?: BrowserCatalogTarget) {
  if (!change) return scope.workspaceId === "global" || list.workspaceId === scope.workspaceId;
  if (list.workspaceId !== "global" && list.workspaceId !== change.workspace_id) return false;
  const homes = [change.home_session_id, change.previous_home_session_id];
  if (list.home === null || homes.includes(list.home)) return true;
  // A list asked for by a child session holds the Browser of its parent. Its tabs name it.
  // An empty list cannot, so it reads again when any session Browser changes.
  if (!list.home) return false;
  return list.holds === undefined ? homes.some(Boolean) : homes.includes(list.holds);
}

/** Reads a query again after an event, and never cancels a read in progress. */
export async function rereadBrowserQuery(
  client: QueryClient,
  query: Query,
  position?: BrowserCatalogPosition
) {
  // A read that began before the event can answer without it. One more read always includes it.
  for (let attempt = 0; attempt < 2; attempt += 1) {
    if (position && attempt > 0 && catalogCovers(heldPosition(query.state.data), position)) return;
    const joined = query.state.fetchStatus !== "idle";
    await client.invalidateQueries(
      { queryKey: query.queryKey, exact: true },
      { cancelRefetch: false }
    );
    if (!joined || !query.isActive() || query.state.status === "error") return;
  }
}

/**
 * Rereads the lists and counts that an event can change. A home change names two Browsers, and
 * both reread. Without an event, every list of the stream's scope that is behind `position` does.
 */
export function refreshBrowserCatalog(
  client: QueryClient,
  scope: BrowserScope,
  { change, position }: { change?: BrowserCatalogTarget; position?: BrowserCatalogPosition } = {}
): Promise<unknown> {
  const stale = client.getQueryCache().findAll({
    predicate: query => {
      const list = tabList(query, scope);
      if (!list || !reads(list, scope, change)) return false;
      return !position || !catalogCovers(heldPosition(query.state.data), position);
    },
  });
  return Promise.all(stale.map(query => rereadBrowserQuery(client, query, position)));
}

/** What this client last read of a tab, from its detail or a list. Never asks the daemon. */
export function cachedBrowserTab(
  client: QueryClient,
  scope: BrowserScope,
  tabId: string
): BrowserTab | undefined {
  const detail = client.getQueryState<BrowserTab>(browserKeys.tab(scope, tabId));
  let tab = detail?.data;
  let readAt = tab ? (detail?.dataUpdatedAt ?? 0) : -1;
  for (const query of client.getQueryCache().findAll()) {
    if (query.state.dataUpdatedAt <= readAt) continue;
    const list = tabList(query, scope);
    if (!list || list.closed) continue;
    const listed = heldPages(query.state.data)
      .flatMap(page => page.tabs ?? [])
      .find(item => item.tab_id === tabId);
    if (!listed) continue;
    tab = listed;
    readAt = query.state.dataUpdatedAt;
  }
  return tab;
}

/** Writes a tab the daemon just returned into each list that holds it, page set intact. */
export function writeBrowserTab(client: QueryClient, scope: BrowserScope, tab: BrowserTab) {
  for (const query of client.getQueryCache().findAll({
    predicate: query => tabList(query, scope) !== undefined,
  })) {
    client.setQueryData<InfiniteData<BrowserTabPage>>(query.queryKey, data => {
      if (!data || !("pages" in data)) return data;
      if (!data.pages.some(page => page.tabs?.some(item => item.tab_id === tab.tab_id)))
        return data;
      return {
        ...data,
        pages: data.pages.map(page => ({
          ...page,
          tabs: page.tabs?.map(item => (item.tab_id === tab.tab_id ? tab : item)) ?? null,
        })),
      };
    });
  }
}
