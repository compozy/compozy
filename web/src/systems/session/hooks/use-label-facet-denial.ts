import type { QueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";

import {
  getLabelFacetDenialStore,
  type LabelFacetDenialStore,
} from "../lib/session-label-facet-denial";

const NOOP_SUBSCRIBE = () => () => undefined;
const ZERO_SNAPSHOT = () => 0;

export function useLabelFacetDenialStore(
  queryClient: QueryClient | undefined,
  active = true
): LabelFacetDenialStore | null {
  const store = active ? getLabelFacetDenialStore(queryClient) : null;
  useSyncExternalStore(
    store ? store.subscribe : NOOP_SUBSCRIBE,
    store ? store.getVersion : ZERO_SNAPSHOT,
    ZERO_SNAPSHOT
  );
  return store;
}
