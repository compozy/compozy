import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useRef } from "react";

import { notifyUser } from "@/lib/user-feedback";
import {
  browserQueries,
  browserTabKey,
  browserTabViewStore,
  cachedBrowserTab,
  nextBrowserTab,
  orderBrowserTabs,
  useBrowserHomeTabs,
  useBrowserTabCommands,
  type BrowserScope,
  type BrowserTab,
} from "@/systems/browser";
import { GLOBAL_DESKTOP_WORKSPACE_ID } from "@/systems/workspace";

import { useDesktop } from "../../../hooks/use-desktop";
import { useOsShell } from "../../../hooks/use-os-shell";
import { registerBrowserWindowCommands } from "../../../lib/browser-window-commands";
import {
  BROWSER_JOURNAL_PATH,
  browserHomeKey,
  browserHomeRoute,
  browserRouteHome,
  browserRouteSession,
  type BrowserHome,
} from "../../../lib/browser-window-identity";
import type { OsWindowRoute } from "../../../lib/os-types";
import { sameOsWindowRoute } from "../../../lib/window-manager-route";
import { browserWindowsStore } from "../../../stores/browser-windows-store";

interface BrowserWindowTabsOptions {
  windowId: string;
  route: OsWindowRoute;
  scope: BrowserScope;
  activeTabId: string | undefined;
  visible: boolean;
  readOnly: boolean;
}

function reopenFailed() {
  notifyUser({
    message: m.browser_could_not_reopen_the_tab({}, { locale: getLocale() }),
    tone: "error",
  });
}

/** Follows the page on screen: it is seen here, and the next one shows when it closes elsewhere. */
function usePageOnScreen({
  tabs,
  ready,
  scope,
  browser,
  activeTabId,
  visible,
  onGone,
}: {
  tabs: readonly BrowserTab[];
  ready: boolean;
  scope: BrowserScope;
  browser: string | null;
  activeTabId: string | undefined;
  visible: boolean;
  onGone: (next: string | undefined) => void;
}) {
  const { computerId } = scope;
  useEffect(() => {
    if (!visible || !activeTabId || browser === null) return;
    browserWindowsStore.trigger.pageSeen({ browser, tabId: activeTabId });
    browserTabViewStore.trigger.tabSeen({ key: browserTabKey({ computerId }, activeTabId) });
  }, [activeTabId, browser, computerId, visible]);

  const held = useRef<readonly BrowserTab[]>([]);
  const gone = useEffectEvent(onGone);
  useEffect(() => {
    if (!ready) return;
    const before = held.current;
    held.current = tabs;
    // A page this window never listed is a link to a closed page. Its own view says so.
    const left =
      activeTabId !== undefined &&
      before.some(tab => tab.tab_id === activeTabId) &&
      !tabs.some(tab => tab.tab_id === activeTabId);
    if (!left) return;
    const open = new Set(tabs.map(tab => tab.tab_id));
    const closed = before.flatMap(tab => (open.has(tab.tab_id) ? [] : [tab.tab_id]));
    gone(nextBrowserTab(before, closed, activeTabId)?.tab_id);
  }, [activeTabId, ready, tabs]);
}

/** The pages of the Browser in one window, and what the operator does with them there. */
export function useBrowserWindowTabs({
  windowId,
  route,
  scope,
  activeTabId,
  visible,
  readOnly,
}: BrowserWindowTabsOptions) {
  const { coordinator, manager } = useOsShell();
  const client = useQueryClient();
  const partition = useDesktop(state => state.client?.workspaceId ?? null);
  const journal = route.pathname === BROWSER_JOURNAL_PATH;
  const home = browserRouteHome(route, partition);
  const sessionId = browserRouteSession(route);
  const list = useBrowserHomeTabs(scope, sessionId, {
    enabled: visible && !journal && home !== null,
  });
  const tabs = orderBrowserTabs(list.tabs);
  const commands = useBrowserTabCommands(scope);
  const leaving = useRef(false);

  function select(tabId?: string) {
    if (!home || journal) return;
    browserWindowsStore.trigger.pageSelected({ windowId });
    const next = browserHomeRoute(home, tabId);
    if (!sameOsWindowRoute(route, next)) manager.navigateWindow(windowId, next, "replace");
  }

  function openTab(tabId: string, owner?: string) {
    const workspaceId = owner ?? scope.workspaceId;
    if (!home || workspaceId === GLOBAL_DESKTOP_WORKSPACE_ID) return;
    const ownerScope = { ...scope, workspaceId };
    const tab = cachedBrowserTab(client, ownerScope, tabId);
    const target: BrowserHome = {
      ...home,
      workspaceId,
      sessionId: tab?.home_session_id ?? sessionId,
    };
    if (tab?.state === "dormant" && !readOnly) {
      // Wake the page at once. A window that shows it already has no other sign of the choice.
      void client.prefetchQuery({ ...browserQueries.tab(ownerScope, tabId), staleTime: 0 });
    }
    if (!journal && browserHomeKey(target) === browserHomeKey(home)) select(tabId);
    else void coordinator.userOpen({ app: "browser", route: browserHomeRoute(target, tabId) });
  }

  function openStart() {
    if (!home) return;
    if (journal) void coordinator.userOpen({ app: "browser", route: browserHomeRoute(home) });
    else select();
  }

  function closeTabs(closing: readonly BrowserTab[]) {
    if (readOnly || !closing.length) return;
    const ids = closing.map(tab => tab.tab_id);
    if (activeTabId && ids.includes(activeTabId))
      select(nextBrowserTab(tabs, ids, activeTabId)?.tab_id);
    commands.closeTabs(closing);
  }

  function closePage(): boolean {
    if (!home || journal || !activeTabId || readOnly) return false;
    const page = tabs.find(tab => tab.tab_id === activeTabId);
    const last = list.ready && tabs.every(tab => tab.tab_id === activeTabId);
    if (!last) {
      if (page) closeTabs([page]);
      else select(tabs[0]?.tab_id);
      return true;
    }
    // The window goes with its last page, so it must not turn to Start on the way.
    leaving.current = true;
    if (page) commands.closeTabs([page]);
    void coordinator.userClose(windowId).then(closed => {
      leaving.current = false;
      if (!closed) select();
      else if (page) browserWindowsStore.trigger.browserEmptied({ home });
    });
    return true;
  }

  function reopenPage() {
    if (!home || journal || readOnly || home.workspaceId === GLOBAL_DESKTOP_WORKSPACE_ID) return;
    void commands
      .reopenLast(sessionId)
      .then(tab => tab && select(tab.tab_id))
      .catch(reopenFailed);
  }

  const onClosePage = useEffectEvent(closePage);
  const onReopenPage = useEffectEvent(reopenPage);
  useEffect(() => {
    if (journal) return;
    return registerBrowserWindowCommands(windowId, {
      closePage: () => onClosePage(),
      reopenPage: () => onReopenPage(),
    });
  }, [journal, windowId]);

  usePageOnScreen({
    tabs,
    ready: list.ready,
    scope,
    browser: home && !journal ? browserHomeKey(home) : null,
    activeTabId,
    visible,
    onGone: next => {
      if (!leaving.current) select(next);
    },
  });
  useLinkedPageHome({ windowId, scope, home, tabId: journal ? undefined : activeTabId });

  return {
    home: sessionId,
    onSelectTab: select,
    onNewTab: openStart,
    onOpenStart: openStart,
    onOpenTab: openTab,
    onCloseTabs: closeTabs,
    onReopenLast: reopenPage,
    onClose: () => {
      if (!closePage()) void coordinator.userClose(windowId);
    },
  };
}

/** A link names a page and not its Browser. The page's first answer says where it belongs. */
function useLinkedPageHome({
  windowId,
  scope,
  home,
  tabId,
}: {
  windowId: string;
  scope: BrowserScope;
  home: BrowserHome | null;
  tabId: string | undefined;
}) {
  const { coordinator } = useOsShell();
  const pageHome = useQuery({
    ...browserQueries.tab(scope, tabId ?? ""),
    enabled: false,
    subscribed: Boolean(tabId),
    select: tab => tab.home_session_id,
  }).data;
  const settled = useRef<string>(undefined);
  const move = useEffectEvent((page: string, sessionId: string) => {
    if (!home || home.sessionId === sessionId) return;
    const target = { ...home, sessionId };
    void coordinator.userRetarget(windowId, {
      app: "browser",
      instanceKey: browserHomeKey(target),
      route: browserHomeRoute(target, page),
    });
  });
  useEffect(() => {
    if (!tabId || pageHome === undefined || settled.current === tabId) return;
    // Later the page can move to another Browser. This window then keeps its own.
    settled.current = tabId;
    move(tabId, pageHome);
  }, [pageHome, tabId]);
}
