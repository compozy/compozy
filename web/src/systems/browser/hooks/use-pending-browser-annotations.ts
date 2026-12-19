import { useSyncExternalStore } from "react";
import type { BrowserScope } from "../types";
import { pendingBrowserAnnotationsStore as store } from "../stores/pending-browser-annotations-store";

export function usePendingBrowserAnnotations(targetSessionId: string, scope: BrowserScope) {
  const read = () => store.get(targetSessionId, scope);
  return useSyncExternalStore(store.subscribe, read, read);
}
