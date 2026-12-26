import { browserWindowsStore } from "../stores/browser-windows-store";
import { browserWindowCommands } from "./browser-window-commands";
import { browserWindowInstanceKey, isBrowserHomeRoute } from "./browser-window-identity";
import type { OsWindow } from "./os-types";
import type { WindowCloseGuard, WindowCloseSettled } from "./window-close-targets";

/**
 * Remembers which Browsers the operator closed in this client, so an agent cannot bring one back
 * in the same turn. Capture the pages before the view unmounts. Only the last view owns their close.
 */
export function browserWindowCloseMemory(read: {
  windows: () => Readonly<Record<string, OsWindow>>;
  partition: () => string | null;
}): { guard: WindowCloseGuard; settled: WindowCloseSettled } {
  let closing: readonly OsWindow[] = [];
  const pending = new Map<string, (last: boolean) => void>();
  let at = 0;
  const browserOf = (window: OsWindow) =>
    window.app === "browser" && isBrowserHomeRoute(window.route)
      ? browserWindowInstanceKey(window.route, read.partition())
      : null;
  return {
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
            })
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
        Object.values(read.windows()).map(window => (ids.has(window.id) ? null : browserOf(window)))
      );
      for (const [key, resolve] of pending) resolve(closed && !open.has(key));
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
