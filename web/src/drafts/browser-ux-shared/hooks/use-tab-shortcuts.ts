import { useEffect } from "react";

import type { Browser } from "./use-browser";

/** Reopen, next tab and previous tab, as in a common browser. */
export function useTabShortcuts(browser: Browser) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!event.metaKey && !event.ctrlKey) return;
      if (event.shiftKey && event.key.toLowerCase() === "t") {
        event.preventDefault();
        browser.reopen();
      }
      const step = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
      if (!step || !event.altKey) return;
      event.preventDefault();
      const { order, activeId } = browser;
      const at = order.findIndex(page => page.id === activeId);
      const next = order[(at + step + order.length) % order.length];
      if (next) browser.select(next.id);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [browser]);
}
