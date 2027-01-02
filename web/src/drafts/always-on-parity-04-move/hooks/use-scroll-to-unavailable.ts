import { useEffect } from "react";

/** Brings the computers that cannot take the agent into view, after the picker opens. */
export function useScrollToUnavailable(enabled: boolean) {
  useEffect(() => {
    if (!enabled) return;
    const timer = window.setTimeout(() => {
      document
        .querySelector('[data-testid="session-move-unavailable-toggle"]')
        ?.scrollIntoView({ block: "start" });
    }, 120);
    return () => window.clearTimeout(timer);
  }, [enabled]);
}
