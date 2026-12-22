import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";
import { useEffect } from "react";

import {
  acquireCatalogStreamLease,
  defaultEventSourceFactory,
  factoryIdentity,
} from "@/lib/catalog-stream-lease";
import { isAutoComputerId, normalizeComputerId } from "@/lib/computer-scope";
import type { StreamEventSource } from "@/lib/ticketed-event-source";
import {
  BROWSER_CATALOG_EVENTS,
  browserCatalogStreamPath,
  parseBrowserCatalogEvent,
  type BrowserCatalogEvent,
  type BrowserRevealEvent,
} from "../adapters/browser-catalog-events";
import { refreshBrowserCatalog, rereadBrowserQuery } from "../lib/query-catalog";
import { browserKeys } from "../lib/query-keys";
import { browserCatalogStore } from "../stores/browser-catalog-store";
import type { BrowserScope, BrowserTab } from "../types";

export type BrowserCatalogEventSourceFactory = (url: string) => StreamEventSource;

/** A reveal as this client received it; `receivedAt` starts its expiry on the client's clock. */
export interface BrowserReveal extends BrowserRevealEvent {
  scope: BrowserScope;
  receivedAt: number;
}

const revealListeners = new WeakMap<QueryClient, Set<(reveal: BrowserReveal) => void>>();

/** Delivers each reveal once to the shell, whichever open stream carried it. */
export function subscribeBrowserReveals(
  client: QueryClient,
  listener: (reveal: BrowserReveal) => void
) {
  const listeners = revealListeners.get(client) ?? new Set();
  revealListeners.set(client, listeners);
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

function refreshTab(client: QueryClient, scope: BrowserScope, tabId: string) {
  // The detail and the sign-ins read again only where a page is on screen. A detail read wakes a
  // sleeping tab, so an unobserved one must stay untouched.
  const detail = { queryKey: browserKeys.tab(scope, tabId), exact: true };
  const query = client.getQueryCache().find(detail);
  // The first read of a page that wakes also reports a failed wake, so an event must not cancel it.
  if (query && client.getQueryData<BrowserTab>(detail.queryKey)?.state === "attaching")
    void rereadBrowserQuery(client, query);
  else void client.invalidateQueries(detail);
  void client.invalidateQueries({ queryKey: browserKeys.logins(scope) });
}

function refreshJournal(client: QueryClient, scope: BrowserScope) {
  for (const queryKey of [
    browserKeys.journal(scope, {}),
    browserKeys.facets(scope),
    browserKeys.recentVisits(scope),
  ])
    void client.invalidateQueries({ queryKey }, { cancelRefetch: false });
}

function openCatalogStream(
  client: QueryClient,
  scope: BrowserScope,
  key: string,
  createSource: BrowserCatalogEventSourceFactory
) {
  let closed = false;
  const lost = () => browserCatalogStore.trigger.streamLost({ key });
  function receive(event: BrowserCatalogEvent | null) {
    switch (event?.type) {
      case "ready":
        browserCatalogStore.trigger.streamReady({ key });
        void refreshBrowserCatalog(client, scope, { position: event.catalog });
        return;
      case "changed": {
        const owner = { ...scope, workspaceId: event.workspace_id };
        void refreshBrowserCatalog(client, scope, { change: event, position: event.catalog });
        refreshTab(client, owner, event.tab_id);
        refreshJournal(client, scope);
        return;
      }
      case "reveal": {
        const reveal = {
          ...event,
          scope: { ...scope, workspaceId: event.workspace_id },
          receivedAt: Date.now(),
        };
        for (const listener of revealListeners.get(client) ?? []) listener(reveal);
        return;
      }
      default:
        // A reset, or a frame that cannot be read: nothing here says what changed.
        void refreshBrowserCatalog(client, scope);
    }
  }
  const listeners = BROWSER_CATALOG_EVENTS.map(name => ({
    name,
    listener: ((event: Event) => {
      if (!closed && event instanceof MessageEvent) {
        receive(parseBrowserCatalogEvent(name, event.data));
      }
    }) as EventListener,
  }));
  const source = createSource(browserCatalogStreamPath(scope));
  source.addEventListener("error", lost);
  for (const { name, listener } of listeners) source.addEventListener(name, listener);
  return () => {
    closed = true;
    lost();
    source.removeEventListener("error", lost);
    for (const { name, listener } of listeners) source.removeEventListener(name, listener);
    source.close();
  };
}

/**
 * Keeps every tab list and count of a scope live, and reports whether it does. All surfaces of one
 * scope share one stream. The stream carries no page data: an event says what to read again.
 */
export function useBrowserCatalogStream(
  { workspaceId, computerId, profile }: BrowserScope,
  {
    enabled = true,
    eventSourceFactory,
  }: { enabled?: boolean; eventSourceFactory?: BrowserCatalogEventSourceFactory } = {}
) {
  const client = useQueryClient();
  const factory = eventSourceFactory ?? defaultEventSourceFactory;
  const key = JSON.stringify([
    factoryIdentity(factory),
    normalizeComputerId(computerId),
    profile ?? "",
    workspaceId,
  ]);
  const canConnect =
    enabled &&
    Boolean(workspaceId.trim()) &&
    !isAutoComputerId(computerId) &&
    typeof window !== "undefined" &&
    (eventSourceFactory !== undefined || typeof EventSource !== "undefined");
  useEffect(() => {
    if (!canConnect) return;
    return acquireCatalogStreamLease(client, "browser:" + key, () =>
      openCatalogStream(client, { workspaceId, computerId, profile }, key, factory)
    );
  }, [canConnect, client, computerId, factory, key, profile, workspaceId]);
  return useSelector(browserCatalogStore, state => canConnect && state.context.live[key] === true);
}
