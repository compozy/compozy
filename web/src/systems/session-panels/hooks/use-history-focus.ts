import { useCallback, useRef } from "react";

const HISTORY_TRIGGER = "[data-panel-history-trigger]";

function historyHasFocus(frame: HTMLElement) {
  const trigger = frame.querySelector<HTMLElement>(HISTORY_TRIGGER);
  if (!trigger) return false;
  const doc = frame.ownerDocument;
  const menu = trigger.getAttribute("aria-controls");
  return (
    trigger === doc.activeElement ||
    Boolean(menu && doc.getElementById(menu)?.contains(doc.activeElement))
  );
}

/** Capture focus before React removes the old trigger or its portalled menu. */
export function useHistoryFocus(scopeKey: string) {
  const origin = useRef<string | null>(null);
  return useCallback(
    (frame: HTMLDivElement | null) => {
      if (!frame) return;
      const doc = frame.ownerDocument;
      if (origin.current === scopeKey && doc.activeElement === doc.body) {
        const target =
          frame.querySelector<HTMLElement>(HISTORY_TRIGGER) ??
          frame.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]');
        target?.focus({ preventScroll: true });
      }
      origin.current = null;
      return () => {
        origin.current = historyHasFocus(frame) ? scopeKey : null;
      };
    },
    [scopeKey]
  );
}
