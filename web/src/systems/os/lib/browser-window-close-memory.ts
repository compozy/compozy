import { browserWindowsStore } from "../stores/browser-windows-store";
import { browserWindowCommands, type BeginCloseWatch } from "./browser-window-commands";
import { browserWindowInstanceKey, isBrowserHomeRoute } from "./browser-window-identity";
import type { OsDesktopRuntimeStore, OsWindow } from "./os-types";
import type { WindowCloseGuard, WindowCloseSettled } from "./window-close-targets";

type WindowView = Pick<OsDesktopRuntimeStore, "windows">;

/**
 * Remembers which Browsers the operator closed in this client, so an agent cannot bring one back
 * in the same turn. Capture the pages before the view unmounts. Only the last view owns their close.
 */
export function browserWindowCloseMemory(
  manager: {
    getState(): WindowView;
    subscribe(listener: (state: WindowView, previous: WindowView) => void): () => void;
  },
  partition: string | null
): {
  guard: WindowCloseGuard;
  settled: WindowCloseSettled;
  dispose(): void;
} {
  const watches = new Map<string, { promptId?: string }>();
  let closing: readonly OsWindow[] = [];
  const pending = new Map<string, (last: boolean) => void>();
  let at = 0;
  const browserOf = (window: OsWindow) =>
    window.app === "browser" && isBrowserHomeRoute(window.route)
      ? browserWindowInstanceKey(window.route, partition)
      : null;
  function beginWatch(key: string): ReturnType<BeginCloseWatch> {
    const watch: { promptId?: string } = {};
    watches.set(key, watch);
    return {
      current: () => watches.get(key) === watch,
      reservePrompt: id => {
        watch.promptId = id;
      },
    };
  }
  const unsubscribe = manager.subscribe(({ windows }, { windows: previous }) => {
    if (!watches.size || windows === previous) return;
    for (const window of Object.values(windows)) {
      const prior = previous[window.id];
      if (window.app !== "browser" || (prior?.app === window.app && prior.route === window.route))
        continue;
      const key = browserOf(window);
      if (!key) continue;
      const watch = watches.get(key);
      if (!watch) continue;
      if (prior && browserOf(prior) === key) continue;
      // Consume the exception once. A later Reopen can reuse the same window ID.
      if (window.id === watch.promptId) delete watch.promptId;
      else watches.delete(key);
    }
  });
  return {
    dispose() {
      unsubscribe();
      watches.clear();
    },
    guard: async targets => {
      closing = targets;
      at = Date.now();
      const preparing: Promise<void>[] = [];
      for (const window of targets) {
        const key = browserOf(window);
        if (key === null || pending.has(key)) continue;
        const close = browserWindowCommands(window.id)?.closeWithWindow;
        if (!close) continue;
        preparing.push(
          close(
            new Promise<boolean>(resolve => {
              pending.set(key, resolve);
            }),
            () => beginWatch(key)
          )
        );
      }
      await Promise.all(preparing);
      return true;
    },
    settled: closed => {
      const targets = closing;
      closing = [];
      if (!targets.length) return;
      const ids = new Set(targets.map(window => window.id));
      const open = new Set(
        Object.values(manager.getState().windows).map(window =>
          ids.has(window.id) ? null : browserOf(window)
        )
      );
      for (const [key, resolve] of pending) {
        const last = closed && !open.has(key);
        if (!last) watches.delete(key);
        resolve(last);
      }
      pending.clear();
      if (!closed) return;
      browserWindowsStore.trigger.windowsClosed({
        windowIds: [...ids],
        browsers: targets.flatMap(window => {
          const browser = browserOf(window);
          return browser === null || open.has(browser) ? [] : [browser];
        }),
        at,
      });
    },
  };
}
