import { useWindowQuery } from "@/hooks/use-window-query";
import { useSelector } from "@xstate/store-react";

import type { BrowserAgentRef, BrowserHomeId, BrowserScope, BrowserTab } from "../types";
import { normalizeComputerId } from "@/lib/computer-scope";
import { browserPageNeed, browserPageNeeds } from "../lib/browser-page-need";
import { browserQueries } from "../lib/query-options";
import { browserTabKey, browserTabViewStore } from "../stores/browser-tab-view-store";
import { useBrowserTabPages } from "./use-browser-tabs";

interface HomeOptions {
  enabled?: boolean;
}

/** The tabs of one Browser in wire order. A child session selects the Browser of its parent. */
export function useBrowserHomeTabs(
  scope: BrowserScope,
  home: BrowserHomeId,
  { enabled = true }: HomeOptions = {}
) {
  const { tabs, data, dataUpdatedAt, error, hasNextPage, isFetching, refetch } = useBrowserTabPages(
    scope,
    home,
    enabled
  );
  return {
    tabs,
    /** The list is whole. Before that it can miss tabs. */
    ready: data !== undefined && !hasNextPage,
    supportsWindowClose: data?.pages[0]?.window_close === true,
    /** When this client last read the list. A list that is not enabled can be old. */
    readAt: dataUpdatedAt,
    reading: isFetching,
    error,
    retry: () => void refetch(),
  };
}

/** The newest closed tabs of one Browser that can return, newest first. */
export function useBrowserRecentlyClosed(
  scope: BrowserScope,
  home: BrowserHomeId,
  { enabled = true }: HomeOptions = {}
): BrowserTab[] {
  const options = browserQueries.closedTabs(scope, home);
  const { data } = useWindowQuery({ ...options, enabled: enabled && options.enabled });
  // A computer on an older release answers with its open tabs.
  return data?.tabs?.filter(tab => tab.closed_at) ?? [];
}

/** Tabs that an agent showed and that this client has not looked at. */
export function useBrowserUnseen(scope: Pick<BrowserScope, "computerId">): ReadonlySet<string> {
  const unseen = useSelector(browserTabViewStore, state => state.context.unseen);
  const prefix = normalizeComputerId(scope.computerId) + "/";
  return new Set(
    Object.keys(unseen).flatMap(key => (key.startsWith(prefix) ? [key.slice(prefix.length)] : []))
  );
}

function actingAgents(tabs: readonly BrowserTab[]) {
  const agents = new Map<string, BrowserAgentRef>();
  for (const tab of tabs) {
    for (const agent of tab.use.acting ?? []) agents.set(agent.session_id, agent);
  }
  return [...agents.values()];
}

/** What a closed door shows of one Browser: how many pages, who works there, what needs you. */
export function useBrowserHomeSummary(
  scope: BrowserScope,
  home: BrowserHomeId,
  options: HomeOptions = {}
) {
  const { tabs, ready, error } = useBrowserHomeTabs(scope, home, options);
  const unseen = useSelector(browserTabViewStore, state => state.context.unseen);
  return {
    /** Undefined while the whole list is not known. */
    count: ready ? tabs.length : undefined,
    error,
    acting: actingAgents(tabs),
    needs: browserPageNeeds(tabs.map(browserPageNeed)),
    audible: tabs.some(tab => tab.audible && !tab.muted),
    unseen: tabs.some(tab => unseen[browserTabKey(scope, tab.tab_id)]),
  };
}
