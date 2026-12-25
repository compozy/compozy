"use client";

import { useSyncExternalStore } from "react";

/** The keys do not change while the page is open. */
function subscribe() {
  return () => undefined;
}

function shortcut(): string {
  return /Mac|iPhone|iPad|iPod/.test(navigator.userAgent) ? "⌘K" : "Ctrl K";
}

/** The keys that open the docs search on the visitor's computer. The server renders the Mac keys. */
export function useSearchShortcut(): string {
  return useSyncExternalStore(subscribe, shortcut, () => "⌘K");
}
