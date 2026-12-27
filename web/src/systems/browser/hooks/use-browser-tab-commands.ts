import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { normalizeComputerId } from "@/lib/computer-scope";

import { browserApi } from "../adapters/browser-api";
import { BrowserApiError } from "../adapters/browser-http";
import type { BrowserTabUpdate } from "../adapters/browser-home-api";
import { pageCloses, readWindowPages } from "../lib/browser-closing-pages";
import { usedByAgent } from "../lib/browser-page-need";
import { OPERATOR_GROUP, orderBrowserTabs, windowCloseOrder } from "../lib/browser-tab-order";
import { refreshBrowserCatalog, writeBrowserTab } from "../lib/query-catalog";
import { browserKeys } from "../lib/query-keys";
import {
  browserTabHidden,
  browserTabKey,
  browserTabViewStore,
  browserViewKey,
  type WindowClose,
} from "../stores/browser-tab-view-store";
import type { BrowserHomeId, BrowserScope, BrowserTab } from "../types";

/** Only a personal page of the window's own workspace can close with that window. */
function closesWithBrowser(tab: BrowserTab, workspaceId: string) {
  return (
    (!tab.workspace_id || tab.workspace_id === workspaceId) &&
    !tab.home_session_id &&
    tab.group.key === OPERATOR_GROUP &&
    (!tab.origin || tab.origin.creator_kind === "human") &&
    !tab.pinned &&
    !tab.monitor_pinned &&
    !tab.control.login_req_id &&
    !tab.pending_dialog &&
    !usedByAgent(tab) &&
    tab.viewer?.can_close !== false
  );
}

interface TabFailure {
  tab: BrowserTab;
  message: string;
}

interface CloseResult {
  failures: TabFailure[];
  /** The tab whose page asks the operator before it closes. */
  asking?: BrowserTab;
  /** Pages after a leave prompt stay open until the operator answers. */
  held?: BrowserTab[];
  /** The daemon found a new protection or a new lifetime. */
  kept?: BrowserTab[];
  /** A different client closed these pages before the window could close them. */
  alreadyClosed?: BrowserTab[];
}

/** Shows a tab. The Browser of all projects also names the project that owns it. */
type ShowTab = (tabId: string, ownerWorkspaceId?: string) => void;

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

function closeOwned(
  scope: BrowserScope,
  tabs: BrowserTab[],
  stillClosed?: () => boolean
): Promise<CloseResult> {
  const request = stillClosed
    ? closeWindowPages(scope, tabs, stillClosed)
    : requestClose(scope, tabs);
  const close: Promise<CloseResult> = request.finally(() => unanswered.delete(close));
  unanswered.set(close, normalizeComputerId(scope.computerId));
  for (const tab of tabs) pageCloses(browserTabKey(scope, tab.tab_id), close);
  return close;
}

// Bulk close suppresses the native leave prompt. A window close must let each page ask.
async function closeWindowPages(
  scope: BrowserScope,
  tabs: BrowserTab[],
  stillClosed: () => boolean
): Promise<CloseResult> {
  const failures: TabFailure[] = [];
  const kept: BrowserTab[] = [];
  const alreadyClosed: BrowserTab[] = [];
  for (const [index, tab] of tabs.entries()) {
    if (!stillClosed()) return { failures, kept, alreadyClosed, held: tabs.slice(index) };
    try {
      const current = await browserApi.closeTab(scope, {
        tab_id: tab.tab_id,
        life: tab.life,
        window_close: true,
      });
      if (current === null) alreadyClosed.push(tab);
      if (!current) continue;
      if (current.life === tab.life && current.pending_dialog?.type === "beforeunload") {
        return { failures, kept, alreadyClosed, asking: current, held: tabs.slice(index + 1) };
      }
      kept.push(current);
    } catch (error) {
      // A lost response can hide a pending native prompt. Stay must still protect later pages.
      failures.push({ tab, message: error instanceof Error ? error.message : "" });
      return { failures, kept, alreadyClosed, held: tabs.slice(index + 1) };
    }
  }
  return { failures, kept, alreadyClosed };
}

async function requestClose(scope: BrowserScope, tabs: BrowserTab[]): Promise<CloseResult> {
  try {
    const [only] = tabs;
    if (only && tabs.length === 1) {
      return { failures: [], asking: (await browserApi.closeTab(scope, only)) ?? undefined };
    }
    const refused = await browserApi.closeTabs(scope, tabs);
    const failures = refused.flatMap(({ tab_id, message }) => {
      const tab = tabs.find(item => item.tab_id === tab_id);
      return tab ? [{ tab, message }] : [];
    });
    return { failures };
  } catch (error) {
    const message = error instanceof Error ? error.message : "";
    return { failures: tabs.map(tab => ({ tab, message })) };
  }
}

interface CloseOptions {
  /** The window goes with these tabs, so it cannot show that one stayed open. */
  leaving?: boolean;
  /** Cancel the remaining automatic closes if the operator opened a new view. */
  windowClose?: WindowClose;
  /** Shows the tab whose page asks the operator before it closes. */
  onAsk?: ShowTab;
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
 * A tab that could not close returns to its place, and one message offers to try again: in the
 * window that shows its Browser, else in a toast. A tab whose page asks first also returns, and
 * `onAsk` shows it with its question.
 */
async function closeBrowserTabs(
  client: QueryClient,
  scope: BrowserScope,
  closing: readonly BrowserTab[],
  { leaving = false, windowClose, onAsk }: CloseOptions = {}
) {
  if (!closing.length) return null;
  const stillClosed = windowClose?.stillClosed;
  const ordered = orderBrowserTabs(closing);
  const tabs = stillClosed ? windowCloseOrder(ordered) : ordered;
  browserTabViewStore.trigger.tabsClosed({
    tabs: tabs.map(tab => ({ key: browserTabKey(scope, tab.tab_id), life: tab.life })),
  });
  const owners = new Set(tabs.map(tab => tabOwner(scope, tab).workspaceId));
  const results = await Promise.all(
    [...owners].map(workspaceId =>
      closeOwned(
        { ...scope, workspaceId },
        tabs.filter(tab => tabOwner(scope, tab).workspaceId === workspaceId),
        stillClosed
      )
    )
  );
  const failures = results.flatMap(result => result.failures);
  const asking = results.flatMap(result => result.asking ?? []);
  const held = results.flatMap(result => result.held ?? []);
  const kept = results.flatMap(result => result.kept ?? []);
  for (const tab of kept) returnOpenPage(client, scope, tab);
  if (held.length) {
    browserTabViewStore.trigger.closeFailed({
      keys: held.map(tab => browserTabKey(scope, tab.tab_id)),
      shown: [],
    });
  }
  const first = asking[0];
  if (windowClose && first?.pending_dialog?.type === "beforeunload") {
    browserTabViewStore.trigger.windowCloseHeld({
      key: browserTabKey(scope, first.tab_id),
      close: {
        prompt: windowClosePrompt(scope, first),
        windowClose,
        remaining: held.map(({ tab_id, life }) => ({ tab_id, life })),
      },
    });
  }
  const open = new Set(
    [...failures.map(failure => failure.tab), ...asking, ...held, ...kept].map(tab => tab.tab_id)
  );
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
        const remaining = unshown.map(failure => failure.tab);
        if (windowClose) {
          windowClose.continued(closePersonalPages(client, scope, onAsk, remaining, windowClose));
        } else {
          void closeBrowserTabs(client, scope, remaining, { onAsk, leaving });
        }
      });
    }
  }
  for (const tab of asking) returnOpenPage(client, scope, tab, onAsk);
  for (const tab of tabs) {
    if (open.has(tab.tab_id)) continue;
    client.removeQueries({
      queryKey: browserKeys.tab(tabOwner(scope, tab), tab.tab_id),
      type: "inactive",
    });
  }
  await refreshBrowserCatalog(client, scope);
  // A failed or protected sibling does not invalidate a confirmed close.
  const elsewhere = new Set(results.flatMap(result => result.alreadyClosed ?? []));
  const last = tabs
    .filter(
      tab => !open.has(tab.tab_id) && !elsewhere.has(tab) && tab.browser_profile !== "incognito"
    )
    .at(-1);
  return last ? { tab_id: last.tab_id, life: last.life } : null;
}

function windowClosePrompt(scope: BrowserScope, tab: BrowserTab) {
  const dialog = tab.pending_dialog;
  return JSON.stringify([
    scope.profile,
    scope.workspaceId,
    tab.life,
    dialog?.dialog_id,
    dialog?.document_gen,
  ]);
}

/** A lost Leave reply can confirm the page through history, but cannot authorize sibling closes. */
export async function recoverWindowLeave(scope: BrowserScope, tab: BrowserTab) {
  const key = browserTabKey(scope, tab.tab_id);
  const close = browserTabViewStore.getSnapshot().context.heldCloses[key];
  if (
    !close ||
    close.prompt !== windowClosePrompt(scope, tab) ||
    tab.browser_profile === "incognito"
  )
    return false;
  const history = await browserApi.list(
    scope,
    { closed: true, session_id: tab.home_session_id, limit: 100 },
    AbortSignal.timeout(1_000)
  );
  const confirmed = history.tabs?.some(
    row =>
      row.closed_at &&
      row.tab_id === tab.tab_id &&
      row.life === tab.life + 1 &&
      row.home_session_id === tab.home_session_id &&
      (!row.workspace_id || row.workspace_id === scope.workspaceId)
  );
  if (!confirmed || browserTabViewStore.getSnapshot().context.heldCloses[key] !== close)
    return false;
  browserTabViewStore.trigger.windowCloseAnswered({ key });
  close.windowClose.continued(Promise.resolve({ tab_id: tab.tab_id, life: tab.life }));
  return true;
}

/** Only the answer to the original close can release its remaining pages. */
export function answerWindowClose(
  client: QueryClient,
  scope: BrowserScope,
  tab: BrowserTab,
  leave: boolean,
  onAsk?: ShowTab
) {
  const key = browserTabKey(scope, tab.tab_id);
  const close = browserTabViewStore.getSnapshot().context.heldCloses[key];
  if (!close || close.prompt !== windowClosePrompt(scope, tab)) return;
  browserTabViewStore.trigger.windowCloseAnswered({ key });
  if (!leave) return;
  const { windowClose, remaining } = close;
  const confirmed =
    tab.browser_profile === "incognito" ? null : { tab_id: tab.tab_id, life: tab.life };
  const next =
    remaining.length && windowClose.stillClosed()
      ? closePersonalPages(client, scope, onAsk, remaining, windowClose)
      : Promise.resolve(null);
  windowClose.continued(next.then(page => page ?? confirmed));
}

async function windowPages(scope: BrowserScope) {
  try {
    return await readWindowPages(scope, "");
  } catch {
    toast.error(m.browser_tabs_could_not_load({}, { locale: getLocale() }));
    return null;
  }
}

/** The list can shrink after admission. New pages and new lifetimes never join the close. */
async function closePersonalPages(
  client: QueryClient,
  scope: BrowserScope,
  onAsk: ShowTab | undefined,
  admitted: readonly Pick<BrowserTab, "tab_id" | "life">[],
  windowClose: WindowClose,
  snapshot?: readonly BrowserTab[]
) {
  const pages = snapshot ?? (await windowPages(scope));
  if (!pages || !windowClose.stillClosed()) return null;
  const { closed } = browserTabViewStore.getSnapshot().context;
  const open = pages.filter(tab => !browserTabHidden(closed, scope, tab));
  const lives = new Map(admitted.map(tab => [tab.tab_id, tab.life]));
  const personal = open.filter(
    tab => lives.get(tab.tab_id) === tab.life && closesWithBrowser(tab, scope.workspaceId)
  );
  return closeBrowserTabs(client, scope, personal, {
    leaving: true,
    windowClose,
    onAsk,
  });
}

/** Restore a page that the daemon kept. Only a leave prompt needs focus. */
function returnOpenPage(client: QueryClient, scope: BrowserScope, tab: BrowserTab, show?: ShowTab) {
  const owner = tabOwner(scope, tab);
  client.setQueryData(browserKeys.tab(owner, tab.tab_id), tab);
  writeBrowserTab(client, owner, tab);
  browserTabViewStore.trigger.closeFailed({
    keys: [browserTabKey(scope, tab.tab_id)],
    shown: [],
  });
  show?.(tab.tab_id, scope.workspaceId === "global" ? owner.workspaceId : undefined);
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
async function reopenLastBrowserTab(client: QueryClient, scope: BrowserScope, home: BrowserHomeId) {
  await closesAnswered(scope);
  const tab = await browserApi.reopenLast(scope, home);
  return tab && restored(client, scope, tab);
}

/** The window owns one closed page. Another client can change the latest history entry. */
export async function reopenBrowserWindowPage(
  client: QueryClient,
  scope: BrowserScope,
  closed: Pick<BrowserTab, "tab_id" | "life">,
  retryHome?: BrowserHomeId
) {
  if (!closed.life) return null;
  try {
    return restored(client, scope, await browserApi.reopenTab(scope, closed));
  } catch (error) {
    if (
      !(error instanceof BrowserApiError) ||
      (error.code !== "browser_tab_not_found" && error.code !== "browser_tab_not_reopenable")
    )
      throw error;
    if (retryHome === undefined) return null;
    // A lost reply can hide a committed reopen. Close and Reopen each advance life once.
    const pages = await readWindowPages(scope, retryHome, closed.tab_id);
    const match = pages?.find(
      tab =>
        tab.tab_id === closed.tab_id &&
        tab.life === closed.life + 2 &&
        tab.home_session_id === retryHome &&
        (!tab.workspace_id || tab.workspace_id === scope.workspaceId)
    );
    return match ? restored(client, scope, match) : null;
  }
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
    closeTabs: (tabs: readonly BrowserTab[], onAsk?: ShowTab) =>
      void closeBrowserTabs(client, scope, tabs, { onAsk }),
    windowPages: () => windowPages(scope),
    /** Hold stream control while the window closes. A cached page keeps its original lifetime. */
    closePersonalPages: (
      known: readonly BrowserTab[],
      window: Promise<boolean>,
      onAsk: ShowTab,
      windowClose: WindowClose,
      snapshot?: readonly BrowserTab[]
    ) => {
      const admitted = snapshot ? [...snapshot, ...known] : known;
      const pending: ReturnType<typeof closePersonalPages> = window
        .then(last =>
          last ? closePersonalPages(client, scope, onAsk, admitted, windowClose, snapshot) : null
        )
        .finally(() => unanswered.delete(pending));
      unanswered.set(pending, normalizeComputerId(scope.computerId));
      for (const tab of known) pageCloses(browserTabKey(scope, tab.tab_id), pending);
      return pending;
    },
    /** Keep control of the pages until the window closes or the daemon refuses the close. */
    closeWithWindow: (tabs: readonly BrowserTab[], window: Promise<boolean>, onAsk?: ShowTab) => {
      const pending = window.then(closed =>
        closed ? closeBrowserTabs(client, scope, tabs, { leaving: true, onAsk }) : null
      );
      for (const tab of tabs) pageCloses(browserTabKey(scope, tab.tab_id), pending);
      return pending;
    },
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
