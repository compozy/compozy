import { createStore } from "@xstate/store";

import { normalizeComputerId, onAccountScopeEvicted } from "@/lib/computer-scope";
import type { BrowserHomeId, BrowserScope, BrowserTab } from "../types";

export interface WindowClose {
  stillClosed: () => boolean;
  continued: (page: Promise<Pick<BrowserTab, "tab_id" | "life"> | null>) => void;
}

interface HeldWindowClose {
  prompt: string;
  windowClose: WindowClose;
  remaining: readonly Pick<BrowserTab, "tab_id" | "life">[];
}

interface TabViewContext {
  /** A native leave prompt can pause the close of the other pages in its window. */
  heldCloses: Readonly<Record<string, HeldWindowClose>>;
  /**
   * The life in which the operator closed each tab here. A tab stays hidden in that life, also
   * while an older list still names it, and shows again when it reopens or the close fails.
   */
  closed: Readonly<Record<string, number>>;
  /** Tabs an agent showed that this client has not looked at. */
  unseen: Readonly<Record<string, true>>;
  /**
   * The life in which each tab returned because the operator reopened it here. Its first stream
   * asks one time for the page of another window, and later streams do not.
   */
  reopened: Readonly<Record<string, number>>;
  /** The life of each tab that stayed open after a close, while a view offers to try again. */
  failed: Readonly<Record<string, number>>;
  /** How many views show the close failures of each Browser now. */
  failureViews: Readonly<Record<string, number>>;
}

export function browserTabKey(scope: Pick<BrowserScope, "computerId">, tabId: string) {
  return normalizeComputerId(scope.computerId) + "/" + tabId;
}

/** Names what a view lists: one Browser of a workspace, or every one without `home`. */
export function browserViewKey(scope: BrowserScope, home: BrowserHomeId | undefined) {
  return JSON.stringify([normalizeComputerId(scope.computerId), scope.workspaceId, home ?? null]);
}

function without<T>(record: Readonly<Record<string, T>>, keys: readonly string[]) {
  const next = { ...record };
  for (const key of keys) delete next[key];
  return next;
}

/** What this client did to tabs and has not read back from the daemon. Never persisted. */
export const browserTabViewStore = createStore({
  context: {
    heldCloses: {},
    closed: {},
    unseen: {},
    reopened: {},
    failed: {},
    failureViews: {},
  } as TabViewContext,
  on: {
    windowCloseHeld: (context, { key, close }: { key: string; close: HeldWindowClose }) => ({
      ...context,
      heldCloses: { ...context.heldCloses, [key]: close },
    }),
    windowCloseAnswered: (context, { key }: { key: string }) => ({
      ...context,
      heldCloses: without(context.heldCloses, [key]),
    }),
    tabsClosed: (context, event: { tabs: readonly { key: string; life: number }[] }) => ({
      ...context,
      heldCloses: without(
        context.heldCloses,
        event.tabs.map(tab => tab.key)
      ),
      closed: {
        ...context.closed,
        ...Object.fromEntries(event.tabs.map(tab => [tab.key, tab.life])),
      },
      unseen: without(
        context.unseen,
        event.tabs.map(tab => tab.key)
      ),
      reopened: without(
        context.reopened,
        event.tabs.map(tab => tab.key)
      ),
      failed: without(
        context.failed,
        event.tabs.map(tab => tab.key)
      ),
    }),
    /** Each tab stayed open and returns to its place. A view shows the failure of those in `shown`. */
    closeFailed: (
      context,
      event: { keys: readonly string[]; shown: readonly { key: string; life: number }[] }
    ) => ({
      ...context,
      closed: without(context.closed, event.keys),
      failed: {
        ...context.failed,
        ...Object.fromEntries(event.shown.map(tab => [tab.key, tab.life])),
      },
    }),
    failuresDismissed: (context, event: { keys: readonly string[] }) => ({
      ...context,
      failed: without(context.failed, event.keys),
    }),
    failureViewOpened: (context, { view }: { view: string }) => ({
      ...context,
      failureViews: { ...context.failureViews, [view]: (context.failureViews[view] ?? 0) + 1 },
    }),
    failureViewClosed: (context, { view }: { view: string }) => {
      const left = (context.failureViews[view] ?? 0) - 1;
      return {
        ...context,
        failureViews:
          left > 0
            ? { ...context.failureViews, [view]: left }
            : without(context.failureViews, [view]),
      };
    },
    tabReopened: (context, event: { key: string; life: number }) => ({
      ...context,
      heldCloses: without(context.heldCloses, [event.key]),
      reopened: { ...context.reopened, [event.key]: event.life },
    }),
    /** The page is on a stream of this client, or another window kept it. */
    reopenSettled: (context, event: { key: string }) =>
      context.reopened[event.key] === undefined
        ? context
        : { ...context, reopened: without(context.reopened, [event.key]) },
    tabRevealed: (context, event: { key: string }) =>
      context.unseen[event.key]
        ? context
        : { ...context, unseen: { ...context.unseen, [event.key]: true as const } },
    tabSeen: (context, event: { key: string }) =>
      context.unseen[event.key]
        ? { ...context, unseen: without(context.unseen, [event.key]) }
        : context,
    scopeEvicted: context => ({
      ...context,
      heldCloses: {},
      closed: {},
      unseen: {},
      reopened: {},
      failed: {},
    }),
  },
});

export function browserTabHidden(
  closed: TabViewContext["closed"],
  scope: Pick<BrowserScope, "computerId">,
  tab: Pick<BrowserTab, "tab_id" | "life">
) {
  const life = closed[browserTabKey(scope, tab.tab_id)];
  return life !== undefined && (tab.life ?? 0) <= life;
}

onAccountScopeEvicted(() => browserTabViewStore.trigger.scopeEvicted());
