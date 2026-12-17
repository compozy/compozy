import type { QueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";

import {
  getLabeledCatalogGateStore,
  type LabeledCatalogGateEntry,
  type LabeledCatalogGateStore,
} from "../lib/session-labeled-catalog-gate";

const NOOP = () => {};
const NOOP_SUBSCRIBE = () => NOOP;

/**
 * Subscribes a single labeled infinite catalog query (`"page"` or `"board"`) to the
 * `QueryClient`-scoped `LabeledCatalogGateStore`.
 */
export function useLabeledCatalogGate(
  queryClient: QueryClient | undefined,
  gateHash: string | null,
  enabled: boolean
): LabeledCatalogGateEntry | null {
  const store = enabled && gateHash !== null ? getLabeledCatalogGateStore(queryClient) : null;
  return useSyncExternalStore(
    store ? store.subscribe : NOOP_SUBSCRIBE,
    () => (store && gateHash !== null ? store.get(gateHash) : null),
    () => null
  );
}

/**
 * Subscribes a multi-source labeled reader (`#337` List Together / multi-profile cursor pages,
 * `#340` Kanban Together / shelves / label columns) to all gate transitions on `queryClient`.
 * Returns the store so callers can read `store.get(headHash)` synchronously during render.
 */
export function useLabeledCatalogGateStore(
  queryClient: QueryClient | undefined,
  enabled = true
): LabeledCatalogGateStore | null {
  const store = enabled ? getLabeledCatalogGateStore(queryClient) : null;
  useSyncExternalStore(
    store ? store.subscribe : NOOP_SUBSCRIBE,
    () => (store ? store.getSnapshotVersion() : 0),
    () => 0
  );
  return store;
}
