import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { notifyUser } from "@/lib/user-feedback";
import {
  browserQueries,
  browserTabKey,
  browserTabViewStore,
  cachedBrowserTab,
  isMissingTab,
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
  browserHomeWindows,
  browserRouteHome,
  browserRouteSession,
  type BrowserHome,
} from "../../../lib/browser-window-identity";
import type { OsWindowRoute } from "../../../lib/os-types";
import { randomOsWindowId } from "../../../lib/window-instance-lookup";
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

/** The page on screen is seen in this client, so it has no unseen mark. */
function usePageSeen(
  { computerId }: BrowserScope,
  browser: string | null,
  activeTabId: string | undefined,
  visible: boolean
) {
  useEffect(() => {
    if (!visible || !activeTabId || browser === null) return;
    browserWindowsStore.trigger.pageSeen({ browser, tabId: activeTabId });
    browserTabViewStore.trigger.tabSeen({ key: browserTabKey({ computerId }, activeTabId) });
  }, [activeTabId, browser, computerId, visible]);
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
  const order = tabs.map(tab => tab.tab_id);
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
    if (!journal && browserHomeKey(target) === browserHomeKey(home)) return select(tabId);
    const destination = browserHomeRoute(target, tabId);
    if (!journal && home.workspaceId === GLOBAL_DESKTOP_WORKSPACE_ID) {
      const existing = browserHomeWindows(manager.getState().windows, partition, target);
      if (!existing.length) {
        browserWindowsStore.trigger.pageSelected({ windowId });
        void coordinator.userRetarget(windowId, {
          app: "browser",
          instanceKey: browserHomeKey(target),
          route: destination,
        });
        return;
      }
    }
    void coordinator.userOpen({ app: "browser", route: destination });
  }

  // The pop-up that this window followed, until the window shows another page.
  const popup = useRef<{ tabId: string; openerId: string; shown?: true; left?: true }>(undefined);
  function openPopup(tabId: string, openerId: string) {
    popup.current = { tabId, openerId };
    openTab(tabId);
  }

  /** The page to show when the page on screen closes: the opener of a pop-up, else its neighbor. */
  function pageAfter(ordered: readonly string[], closing: readonly string[], tabId: string) {
    const opener = popup.current?.tabId === tabId ? popup.current.openerId : undefined;
    return opener && ordered.includes(opener) && !closing.includes(opener)
      ? opener
      : nextBrowserTab(ordered, closing, tabId);
  }

  function openInSplit(tab: BrowserTab) {
    if (!home) return;
    const target = {
      ...home,
      workspaceId: tab.workspace_id || home.workspaceId,
      sessionId: tab.home_session_id,
    };
    // A page shows in one window at a time, so this window goes to the next one.
    if (tab.tab_id === activeTabId) select(nextBrowserTab(order, [activeTabId], activeTabId));
    void coordinator.userOpen({
      app: "browser",
      route: browserHomeRoute(target, tab.tab_id),
      forceNewInstance: true,
      placement: "split",
    });
  }

  function openStart() {
    if (!home) return;
    if (journal) void coordinator.userOpen({ app: "browser", route: browserHomeRoute(home) });
    else select();
  }

  function closeTabs(closing: readonly BrowserTab[]) {
    if (readOnly || !closing.length) return;
    const ids = closing.map(tab => tab.tab_id);
    if (activeTabId && ids.includes(activeTabId)) select(pageAfter(order, ids, activeTabId));
    commands.closeTabs(closing, showPage);
  }

  /** Takes a page out of this window, which shows the next one, or Start. */
  function dropPage(tabId: string, page: BrowserTab | undefined) {
    if (page) closeTabs([page]);
    else if (tabId === activeTabId) select(pageAfter(order, [tabId], tabId));
  }
  // A close answers some renders later, for the pages of that moment.
  const latest = useRef({ dropPage, openTab });
  useEffect(() => {
    latest.current = { dropPage, openTab };
  });
  function showPage(tabId: string, owner?: string) {
    latest.current.openTab(tabId, owner);
  }

  /** The window closed with its last page, but that page asks the operator before it closes. */
  function returnWindow(tabId: string) {
    if (!home) return;
    browserWindowsStore.trigger.closeRestored();
    void coordinator.userOpen({ app: "browser", route: browserHomeRoute(home, tabId) });
  }

  function closePage(): boolean {
    if (!home || journal || !activeTabId || readOnly) return false;
    if (leaving.current) return true;
    // A linked page can be on screen before the list of its Browser names it.
    const page =
      tabs.find(tab => tab.tab_id === activeTabId) ?? cachedBrowserTab(client, scope, activeTabId);
    const last = list.ready && tabs.every(tab => tab.tab_id === activeTabId);
    if (!last) {
      dropPage(activeTabId, page);
      return true;
    }
    // The window goes first. The daemon moves a window off a closed page, and that change of the
    // layout refuses the close of the window.
    leaving.current = true;
    const windowClose = coordinator.userClose(windowId);
    const pageToReopen =
      page && commands.closeWithWindow([page], windowClose, tabId => returnWindow(tabId));
    void windowClose.then(closed => {
      if (!closed) {
        leaving.current = false;
        latest.current.dropPage(activeTabId, page);
        return;
      }
      if (pageToReopen)
        browserWindowsStore.trigger.browserClosed({
          windowId,
          home,
          partition,
          profile: scope.profile,
          pageToReopen: () => pageToReopen,
        });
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

  const [startRequests, setStartRequests] = useState(0);
  function newPage(): boolean {
    if (!home || journal || readOnly) return false;
    setStartRequests(count => count + 1);
    select();
    return true;
  }

  function stepPage(step: 1 | -1) {
    if (journal || !order.length) return;
    const shown = activeTabId ? order.indexOf(activeTabId) : -1;
    // From Start, the next page is the first one and the previous page is the last one.
    const from = shown < 0 && step < 0 ? order.length : shown;
    const next = tabs[(from + step + order.length) % order.length];
    if (!next || next.tab_id === activeTabId) return;
    // The Start of All projects steps to a page in the Browser of its project.
    if (home?.workspaceId === GLOBAL_DESKTOP_WORKSPACE_ID) openTab(next.tab_id, next.workspace_id);
    else select(next.tab_id);
  }

  const onWindowClose = useEffectEvent(async (closed: Promise<boolean>) => {
    // The last-page shortcut already owns its close. A session keeps its pages for the agent.
    if (
      leaving.current ||
      readOnly ||
      !home ||
      sessionId ||
      home.workspaceId === GLOBAL_DESKTOP_WORKSPACE_ID
    )
      return;
    const pages = [...tabs];
    if (activeTabId && !order.includes(activeTabId)) {
      const active = cachedBrowserTab(client, scope, activeTabId);
      if (active) pages.push(active);
    }
    // An incomplete window needs a full list before it can close. A complete visible
    // window can close at once and check its original pages in the background.
    const snapshot = visible && list.ready ? undefined : await commands.windowPages();
    if (snapshot === null) return;
    // Leave may continue in the view that we opened for the prompt, but never in a new user view.
    let promptWindow: string | null = null;
    const stillClosed = () => {
      const state = manager.getState();
      return (
        (state.client?.workspaceId ?? null) === partition &&
        browserHomeWindows(state.windows, partition, home).every(view => view.id === promptWindow)
      );
    };
    // A prompt can split this close into several batches. Read the latest batch at Reopen.
    let pending: ReturnType<typeof commands.closePersonalPages>;
    let opening: Promise<void> | undefined;
    const pageToReopen = async () => {
      const page = await pending;
      // Reopen can start while the prompt is still finding its window.
      await opening;
      return page;
    };
    pending = commands.closePersonalPages(
      pages,
      closed,
      tabId => {
        const newWindowId = randomOsWindowId();
        const batch = pending;
        opening = coordinator
          .userOpen({ app: "browser", route: browserHomeRoute(home, tabId), newWindowId })
          .then(id => {
            if (!id) return;
            // A conflict can put the prompt in a view that another client just opened.
            if (id === newWindowId) promptWindow = id;
            const { restoring } = browserWindowsStore.getSnapshot().context;
            if (restoring?.pageToReopen === pageToReopen && pending === batch) {
              // The current restore already owns the previous page. Leave can supply the next one.
              pending = Promise.resolve(null);
            }
            browserWindowsStore.trigger.promptShown({ windowId: id, pageToReopen });
          });
      },
      {
        stillClosed,
        continued(next) {
          const previous = pending;
          pending = next.then(page => page ?? previous);
        },
      },
      snapshot
    );
    void closed.then(last => {
      if (last)
        browserWindowsStore.trigger.browserClosed({
          windowId,
          home,
          partition,
          profile: scope.profile,
          pageToReopen,
        });
    });
  });

  const onNewPage = useEffectEvent(newPage);
  const onClosePage = useEffectEvent(closePage);
  const onReopenPage = useEffectEvent(reopenPage);
  useEffect(() => {
    if (journal) return;
    return registerBrowserWindowCommands(windowId, {
      newPage: () => onNewPage(),
      closePage: () => onClosePage(),
      closeWithWindow: closed => onWindowClose(closed),
      reopenPage: () => onReopenPage(),
    });
  }, [journal, windowId]);

  usePageSeen(scope, home && !journal ? browserHomeKey(home) : null, activeTabId, visible);

  const held = useRef<readonly BrowserTab[]>([]);
  // Off screen the list gets no news, so it can still name a page that closed in the meantime.
  // `tabId` is the page that the window left with, until the window shows another one.
  const away = useRef<{ tabId?: string; readAt: number; asked?: boolean } | null>({
    readAt: list.readAt,
  });
  // The page on screen can close from anywhere: its agent, another client, its session.
  const followList = useEffectEvent(() => {
    if (!visible) {
      const tabId = away.current ? away.current.tabId : activeTabId;
      away.current = { tabId, readAt: list.readAt };
      return;
    }
    const absence = away.current;
    if (absence && activeTabId !== absence.tabId) {
      absence.tabId = undefined;
      held.current = [];
    }
    if (!list.ready) return;
    if (absence && absence.tabId === undefined) {
      if (!activeTabId) return;
      // A fresh cache starts no read, so ask for one. When it fails, the list at hand has to do.
      if (list.readAt <= absence.readAt && (!absence.asked || list.reading)) {
        if (!absence.asked && !list.reading) list.retry();
        absence.asked = true;
        return;
      }
    }
    away.current = null;
    const before = held.current;
    held.current = tabs;
    // A page this window never listed is a link to a closed page. Its own view says so.
    if (!activeTabId || !before.some(tab => tab.tab_id === activeTabId)) return;
    const open = new Set(tabs.map(tab => tab.tab_id));
    if (open.has(activeTabId) || leaving.current) return;
    const closed = before.flatMap(tab => (open.has(tab.tab_id) ? [] : [tab.tab_id]));
    const previous = before.map(tab => tab.tab_id);
    select(pageAfter(previous, closed, activeTabId));
  });
  useEffect(() => {
    followList();
  }, [activeTabId, list.readAt, list.reading, list.ready, tabs, visible]);

  // The daemon can block a pop-up some milliseconds after it opens, before a list names it. Then
  // only the answer of the page itself proves the close: the list can be older than the pop-up.
  const { error } = useQuery({
    ...browserQueries.tab(scope, activeTabId ?? ""),
    enabled: false,
    subscribed: Boolean(activeTabId),
  });
  const closed = isMissingTab(error);
  const followPopup = useEffectEvent(() => {
    // The desktop app shows a pop-up before its opener's message comes.
    const { [windowId]: selection } = browserWindowsStore.getSnapshot().context.selections;
    if (
      selection?.openerId &&
      selection.tabId === activeTabId &&
      popup.current?.tabId !== activeTabId
    )
      popup.current = { tabId: selection.tabId, openerId: selection.openerId };
    const followed = popup.current;
    if (!followed) return;
    if (activeTabId !== followed.tabId) {
      // The route can still name the opener for some renders.
      if (followed.shown) popup.current = undefined;
      return;
    }
    followed.shown = true;
    if (!closed || followed.left || leaving.current) return;
    followed.left = true;
    select(list.ready ? pageAfter(order, [activeTabId], activeTabId) : followed.openerId);
  });
  useEffect(() => {
    followPopup();
  }, [activeTabId, closed]);
  useLinkedPageHome({ windowId, scope, home, partition, tabId: journal ? undefined : activeTabId });

  return {
    home: sessionId,
    startRequests,
    stepPage,
    onSelectTab: select,
    onNewTab: openStart,
    onOpenStart: openStart,
    onOpenTab: showPage,
    onOpenPopup: openPopup,
    onOpenInSplit: openInSplit,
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
  partition,
  tabId,
}: {
  windowId: string;
  scope: BrowserScope;
  home: BrowserHome | null;
  partition: string | null;
  tabId: string | undefined;
}) {
  const { coordinator, manager } = useOsShell();
  const pageHome = useQuery({
    ...browserQueries.tab(scope, tabId ?? ""),
    enabled: false,
    subscribed: Boolean(tabId),
    select: tab => tab.home_session_id,
  }).data;
  const settled = useRef<string>(undefined);
  // A correction is not a step of the operator: it replaces the entry, or Back returns to the link.
  const move = useEffectEvent(async (page: string, sessionId: string) => {
    if (!home || home.sessionId === sessionId) return;
    const target = { ...home, sessionId };
    const targetRoute = browserHomeRoute(target, page);
    const owner = browserHomeWindows(manager.getState().windows, partition, target)[0];
    if (!owner) {
      manager.retargetWindow(windowId, browserHomeKey(target), targetRoute);
      return;
    }
    // Its Browser has a window already, so the page goes there and this window keeps its own pages.
    const shown = manager.navigateWindow(owner.id, targetRoute, "replace");
    const left = manager.navigateWindow(windowId, browserHomeRoute(home), "replace");
    const landed = await Promise.all([shown.completion, left.completion]).catch(() => [false]);
    if (landed.every(Boolean) && manager.getState().focusedId === windowId)
      await coordinator.userActivateWindow(owner.id);
  });
  useEffect(() => {
    if (!tabId || pageHome === undefined || settled.current === tabId) return;
    // Later the page can move to another Browser. This window then keeps its own.
    settled.current = tabId;
    void move(tabId, pageHome);
  }, [pageHome, tabId]);
}
