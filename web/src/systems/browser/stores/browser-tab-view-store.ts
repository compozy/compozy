import { createStore } from "@xstate/store";

import { normalizeComputerId, onAccountScopeEvicted } from "@/lib/computer-scope";
import type { BrowserScope, BrowserTab } from "../types";

interface TabViewContext {
  /**
   * The life in which the operator closed each tab here. A tab stays hidden in that life, also
   * while an older list still names it, and shows again when it reopens or the close fails.
   */
  closed: Readonly<Record<string, number>>;
  /** Tabs an agent showed that this client has not looked at. */
  unseen: Readonly<Record<string, true>>;
}

export function browserTabKey(scope: Pick<BrowserScope, "computerId">, tabId: string) {
  return normalizeComputerId(scope.computerId) + "/" + tabId;
}

function without<T>(record: Readonly<Record<string, T>>, keys: readonly string[]) {
  const next = { ...record };
  for (const key of keys) delete next[key];
  return next;
}

/** What this client did to tabs and has not read back from the daemon. Never persisted. */
export const browserTabViewStore = createStore({
  context: { closed: {}, unseen: {} } as TabViewContext,
  on: {
    tabsClosed: (context, event: { tabs: readonly { key: string; life: number }[] }) => ({
      closed: {
        ...context.closed,
        ...Object.fromEntries(event.tabs.map(tab => [tab.key, tab.life])),
      },
      unseen: without(
        context.unseen,
        event.tabs.map(tab => tab.key)
      ),
    }),
    closeFailed: (context, event: { keys: readonly string[] }) => ({
      ...context,
      closed: without(context.closed, event.keys),
    }),
    tabRevealed: (context, event: { key: string }) =>
      context.unseen[event.key]
        ? context
        : { ...context, unseen: { ...context.unseen, [event.key]: true as const } },
    tabSeen: (context, event: { key: string }) =>
      context.unseen[event.key]
        ? { ...context, unseen: without(context.unseen, [event.key]) }
        : context,
    scopeEvicted: () => ({ closed: {}, unseen: {} }),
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
