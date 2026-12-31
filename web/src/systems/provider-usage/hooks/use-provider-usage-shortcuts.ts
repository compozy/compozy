"use client";

import { useEffect, useEffectEvent } from "react";

export interface ProviderUsageShortcuts {
  /** The window that shows the panel has the focus. The browser keeps the keys otherwise. */
  enabled: boolean;
  /** ⌘F, or Ctrl+F off Apple. Absent while there is no search field and nothing to search. */
  onSearch?: () => void;
  /** ⌘R, or Ctrl+R off Apple. Absent while a refresh cannot run. */
  onRefresh?: () => void;
}

/** The letter of a key. A layout that prints no Latin letter goes by the physical key. */
function letterOf({ key, code }: KeyboardEvent): string {
  return (/^[a-z]$/i.test(key) ? key : code.replace(/^Key/, "")).toLowerCase();
}

/** Search and refresh from the keyboard, in the Usage window only. */
export function useProviderUsageShortcuts({
  enabled,
  onSearch,
  onRefresh,
}: ProviderUsageShortcuts): void {
  const handle = useEffectEvent((event: KeyboardEvent) => {
    if (event.defaultPrevented || event.altKey || event.shiftKey) return;
    if (event.metaKey === event.ctrlKey) return;
    if (event.target instanceof Element && event.target.closest('[role="dialog"],[role="menu"]')) {
      return;
    }
    const letter = letterOf(event);
    const run = letter === "f" ? onSearch : letter === "r" ? onRefresh : undefined;
    if (!run) return;
    event.preventDefault();
    run();
  });
  useEffect(() => {
    if (!enabled) return;
    const listener = (event: KeyboardEvent) => handle(event);
    document.addEventListener("keydown", listener);
    return () => document.removeEventListener("keydown", listener);
  }, [enabled]);
}
