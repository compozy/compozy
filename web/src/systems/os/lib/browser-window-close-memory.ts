import { browserWindowsStore } from "../stores/browser-windows-store";
import { browserWindowInstanceKey, isBrowserHomeRoute } from "./browser-window-identity";
import type { OsWindow } from "./os-types";
import type { WindowCloseGuard, WindowCloseSettled } from "./window-close-targets";

/**
 * Remembers which Browsers the operator closed in this client, so an agent cannot bring one back
 * in the same turn. It never holds a close: the pages of a closed window stay open.
 */
export function browserWindowCloseMemory(read: {
  windows: () => Readonly<Record<string, OsWindow>>;
  partition: () => string | null;
}): { guard: WindowCloseGuard; settled: WindowCloseSettled } {
  let closing: readonly OsWindow[] = [];
  let at = 0;
  const browserOf = (window: OsWindow) =>
    window.app === "browser" && isBrowserHomeRoute(window.route)
      ? browserWindowInstanceKey(window.route, read.partition())
      : null;
  return {
    guard: async targets => {
      closing = targets;
      at = Date.now();
      return true;
    },
    settled: closed => {
      const targets = closing;
      closing = [];
      if (!closed || !targets.length) return;
      const ids = new Set(targets.map(window => window.id));
      const open = new Set(
        Object.values(read.windows()).map(window => (ids.has(window.id) ? null : browserOf(window)))
      );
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
