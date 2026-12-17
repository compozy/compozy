import { QueryClient, QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useSyncExternalStore } from "react";

import { computerReadDetail } from "@/systems/computers";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { isRemoteSessionScopeDenied } from "../lib/session-list-computer-filter";
import {
  getUnlabeledCatalogDenialStore,
  isUnlabeledCatalogDenied,
  type UnlabeledCatalogDenialStore,
} from "../lib/session-unlabeled-catalog-denial";
import type { SessionListFilters } from "../types";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";

const NOOP_SUBSCRIBE = () => () => undefined;
const ZERO_SNAPSHOT = () => 0;
const NOOP_QUERY_CLIENT = new QueryClient({
  defaultOptions: { queries: { enabled: false, retry: false } },
});

type DeniedComputerSourceOptions =
  | boolean
  | {
      probeAllowed?: boolean;
      emptyRemoteMatch?: boolean;
      /** Per-profile translated `limit: 1` probes when a label filter is active (`#686`, `#695`). */
      probeFiltersList?: readonly SessionListFilters[];
    };

function resolveDeniedComputerProbeState(input: {
  rawSource: ComputerSessionsSource;
  probeFilters: SessionListFilters;
  options: DeniedComputerSourceOptions;
  queryClient: QueryClient | undefined;
  store: UnlabeledCatalogDenialStore | null;
}) {
  const { rawSource, probeFilters, options, queryClient, store } = input;
  const probeAllowed = typeof options === "boolean" ? options : (options.probeAllowed ?? true);
  const emptyRemoteMatch = typeof options === "boolean" ? false : Boolean(options.emptyRemoteMatch);
  const probeFiltersList = typeof options === "boolean" ? undefined : options.probeFiltersList;
  const storeDenied =
    !rawSource.isLocal && !emptyRemoteMatch && isUnlabeledCatalogDenied(queryClient, rawSource.key);
  const probeReady = store ? store.canProbeRecovery(rawSource.key) : true;
  const isConnected = "status" in rawSource.computer && rawSource.computer.status === "connected";
  const registryScopeDenied =
    "status" in rawSource.computer && isRemoteSessionScopeDenied(rawSource.computer);
  const canProbe =
    queryClient !== undefined &&
    storeDenied &&
    probeAllowed &&
    probeReady &&
    isConnected &&
    !registryScopeDenied &&
    rawSource.read !== "offline";
  const probeQueries = canProbe
    ? (probeFiltersList ?? [probeFilters]).map(filters => ({
        ...sessionCatalogPageQueryOptions(filters, undefined, rawSource.key),
        enabled: true,
        retry: false as const,
      }))
    : [];
  return { storeDenied, probeQueries };
}

function buildDeniedComputerSourceResult(
  rawSource: ComputerSessionsSource,
  storeDenied: boolean
): ComputerSessionsSource {
  if (!storeDenied || rawSource.read === "denied") return rawSource;
  return {
    ...rawSource,
    read: "denied",
    detail: computerReadDetail(null, "denied", false),
    canOperate: false,
    canCreate: false,
    facets: undefined,
    count: null,
    needsYou: 0,
    working: 0,
    laterCount: 0,
  };
}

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

/**
 * Coerces a remote `ComputerSessionsSource` to `read: "denied"` whenever the QueryClient's
 * computer-wide denial store marks it denied (even while registry/facets stay 200) and keeps
 * a lightweight head `/api/sessions` probe mounted so an authorized 200 clears denial (`#563`).
 */
export function useDeniedComputerSource(
  rawSource: ComputerSessionsSource,
  probeFilters: SessionListFilters,
  options: DeniedComputerSourceOptions = true
): ComputerSessionsSource {
  const queryClient = useContext(QueryClientContext);
  const store = useUnlabeledCatalogDenialStore(queryClient, !rawSource.isLocal);
  const { storeDenied, probeQueries } = resolveDeniedComputerProbeState({
    rawSource,
    probeFilters,
    options,
    queryClient,
    store,
  });
  useQueries({ queries: probeQueries }, queryClient ?? NOOP_QUERY_CLIENT);
  return buildDeniedComputerSourceResult(rawSource, storeDenied);
}
