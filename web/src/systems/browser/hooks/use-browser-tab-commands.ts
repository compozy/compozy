import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { normalizeComputerId } from "@/lib/computer-scope";

import { browserApi } from "../adapters/browser-api";
import type { BrowserTabUpdate } from "../adapters/browser-home-api";
import { pageCloses } from "../lib/browser-closing-pages";
import { orderBrowserTabs } from "../lib/browser-tab-order";
import { refreshBrowserCatalog, writeBrowserTab } from "../lib/query-catalog";
import { browserKeys } from "../lib/query-keys";
import {
  browserTabKey,
  browserTabViewStore,
  browserViewKey,
} from "../stores/browser-tab-view-store";
import type { BrowserHomeId, BrowserScope, BrowserTab } from "../types";

interface TabFailure {
  tab: BrowserTab;
  message: string;
}

function tabOwner(scope: BrowserScope, tab: Pick<BrowserTab, "workspace_id">): BrowserScope {
  return { ...scope, workspaceId: tab.workspace_id || scope.workspaceId };
}

/** The closes that no answer ended yet, each with its computer. */
const unanswered = new Map<Promise<unknown>, string>();

/** Which tab closed last is not known while its computer still closes one. */
async function closesAnswered({ computerId }: BrowserScope) {
  const computer = normalizeComputerId(computerId);
  await Promise.all([...unanswered].flatMap(([close, of]) => (of === computer ? [close] : [])));
}

function closeOwned(scope: BrowserScope, tabs: BrowserTab[]): Promise<TabFailure[]> {
  const close: Promise<TabFailure[]> = requestClose(scope, tabs).finally(() =>
    unanswered.delete(close)
  );
  unanswered.set(close, normalizeComputerId(scope.computerId));
  for (const tab of tabs) pageCloses(browserTabKey(scope, tab.tab_id), close);
  return close;
}

async function requestClose(scope: BrowserScope, tabs: BrowserTab[]): Promise<TabFailure[]> {
  try {
    const [only] = tabs;
    if (only && tabs.length === 1) {
      await browserApi.closeTab(scope, only);
      return [];
    }
    const failures = await browserApi.closeTabs(scope, tabs);
    return failures.flatMap(({ tab_id, message }) => {
      const tab = tabs.find(item => item.tab_id === tab_id);
      return tab ? [{ tab, message }] : [];
    });
  } catch (error) {
    const message = error instanceof Error ? error.message : "";
    return tabs.map(tab => ({ tab, message }));
  }
}

interface CloseOptions {
  /** The window goes with these tabs, so it cannot show that one stayed open. */
  leaving?: boolean;
}

/** Whether a view shows the failures of the Browser that holds this tab. */
function failureHasView(scope: BrowserScope, tab: BrowserTab) {
  const { failureViews } = browserTabViewStore.getSnapshot().context;
  return [scope.workspaceId, tabOwner(scope, tab).workspaceId, "global"].some(workspaceId =>
    [tab.home_session_id, undefined].some(
      home => failureViews[browserViewKey({ ...scope, workspaceId }, home)]
    )
  );
}

function toastFailures(failures: TabFailure[], retry: () => void) {
  const locale = getLocale();
  toast.error(
    failures.length === 1
      ? m.browser_1_tab_could_not_close({}, { locale })
      : m.browser_count_tabs_could_not_close({ count: failures.length }, { locale }),
    {
      description: failures.find(failure => failure.message)?.message,
      action: { label: m.browser_retry({}, { locale }), onClick: retry },
    }
  );
}

/**
 * Closes tabs for good. They leave every surface of this client now, and the daemon follows.
 * The daemon closes them one by one and lists them by id, so they go in strip order. Reopen then
 * starts with the last one of the strip.
 * A tab that stays open returns to its place, and one message offers to try again: in the window
 * that shows its Browser, else in a toast.
 */
async function closeBrowserTabs(
  client: QueryClient,
  scope: BrowserScope,
  closing: readonly BrowserTab[],
  { leaving = false }: CloseOptions = {}
) {
  if (!closing.length) return;
  const tabs = orderBrowserTabs(closing);
  browserTabViewStore.trigger.tabsClosed({
    tabs: tabs.map(tab => ({ key: browserTabKey(scope, tab.tab_id), life: tab.life })),
  });
  const owners = new Set(tabs.map(tab => tabOwner(scope, tab).workspaceId));
  const results = await Promise.all(
    [...owners].map(workspaceId =>
      closeOwned(
        { ...scope, workspaceId },
        tabs.filter(tab => tabOwner(scope, tab).workspaceId === workspaceId)
      )
    )
  );
  const failures = results.flat();
  const failed = new Set(failures.map(failure => failure.tab.tab_id));
  if (failures.length) {
    const hasView = (failure: TabFailure) => !leaving && failureHasView(scope, failure.tab);
    const shown = failures.filter(hasView);
    const unshown = failures.filter(failure => !hasView(failure));
    browserTabViewStore.trigger.closeFailed({
      keys: failures.map(({ tab }) => browserTabKey(scope, tab.tab_id)),
      shown: shown.map(({ tab }) => ({ key: browserTabKey(scope, tab.tab_id), life: tab.life })),
    });
    if (unshown.length) {
      toastFailures(unshown, () => {
        void closeBrowserTabs(
          client,
          scope,
          unshown.map(failure => failure.tab)
        );
      });
    }
  }
  for (const tab of tabs) {
    if (failed.has(tab.tab_id)) continue;
    client.removeQueries({
      queryKey: browserKeys.tab(tabOwner(scope, tab), tab.tab_id),
      type: "inactive",
    });
  }
  await refreshBrowserCatalog(client, scope);
}

function restored(client: QueryClient, scope: BrowserScope, tab: BrowserTab) {
  browserTabViewStore.trigger.tabReopened({
    key: browserTabKey(scope, tab.tab_id),
    life: tab.life,
  });
  // The answer of a closed tab is not true of the tab that returned.
  client.removeQueries({ queryKey: browserKeys.tab(tabOwner(scope, tab), tab.tab_id) });
  void refreshBrowserCatalog(client, scope);
  return tab;
}

/** Returns the newest closed tab of one Browser; null when it has none to return. */
export async function reopenLastBrowserTab(
  client: QueryClient,
  scope: BrowserScope,
  home: BrowserHomeId
) {
  await closesAnswered(scope);
  const tab = await browserApi.reopenLast(scope, home);
  return tab && restored(client, scope, tab);
}

/** Returns one closed tab, for the view that explains why it is not open. */
export function useReopenBrowserTab(scope: BrowserScope, tabId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => browserApi.reopenTab(scope, tabId),
    onSuccess: tab => restored(client, scope, tab),
  });
}

/** What an operator can do to tabs. Only a close reports its own failure. */
export function useBrowserTabCommands({ workspaceId, computerId, profile }: BrowserScope) {
  const client = useQueryClient();
  const scope = { workspaceId, computerId, profile };
  return {
    closeTabs: (tabs: readonly BrowserTab[]) => void closeBrowserTabs(client, scope, tabs),
    /** Closes a tab after its window. A window that stays open answers false and keeps the tab. */
    closeWithWindow: (tab: BrowserTab, window: Promise<boolean>) =>
      pageCloses(
        browserTabKey(scope, tab.tab_id),
        window.then(closed =>
          closed ? closeBrowserTabs(client, scope, [tab], { leaving: true }) : undefined
        )
      ),
    reopenTab: async (tabId: string) =>
      restored(client, scope, await browserApi.reopenTab(scope, tabId)),
    reopenLast: (home: BrowserHomeId) => reopenLastBrowserTab(client, scope, home),
    updateTab: async (tab: BrowserTab, update: BrowserTabUpdate) => {
      const owner = tabOwner(scope, tab);
      const updated = await browserApi.updateTab(owner, tab.tab_id, update);
      writeBrowserTab(client, owner, updated);
      void refreshBrowserCatalog(client, scope);
      return updated;
    },
  };
}
