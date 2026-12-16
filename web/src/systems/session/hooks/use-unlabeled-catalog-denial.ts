import type { QueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";

import {
  getUnlabeledCatalogDenialStore,
  type UnlabeledCatalogDenialStore,
} from "../lib/session-unlabeled-catalog-denial";

const NOOP_SUBSCRIBE = () => () => undefined;
const ZERO_SNAPSHOT = () => 0;

/** Subscribes a React hook/component to the QueryClient-scoped unlabeled denial store. */
export function useUnlabeledCatalogDenialStore(
  queryClient: QueryClient | undefined,
  enabled = true
): UnlabeledCatalogDenialStore | null {
  const store = enabled ? getUnlabeledCatalogDenialStore(queryClient) : null;
  useSyncExternalStore(
    store ? store.subscribe : NOOP_SUBSCRIBE,
    store ? store.getVersion : ZERO_SNAPSHOT,
    ZERO_SNAPSHOT
  );
  return store;
}
