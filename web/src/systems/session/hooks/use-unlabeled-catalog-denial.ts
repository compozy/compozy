import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { QueryClient, QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useEffect, useRef, useSyncExternalStore } from "react";

import { computerReadDetail } from "@/systems/computers";

import { sessionKeys } from "../lib/query-keys";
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
  storeDenied: boolean,
  locale: Locale = getLocale()
): ComputerSessionsSource {
  if (!storeDenied || rawSource.read === "denied") return rawSource;
  return {
    ...rawSource,
    read: "denied",
    detail: computerReadDetail(null, "denied", false, locale),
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
  const locale = useLocale();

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
  return buildDeniedComputerSourceResult(rawSource, storeDenied, locale);
}

/** Clear the denied computer even when the palette is the only mounted reader. */
export function useRemoteSessionEviction(
  remoteViews: readonly (Parameters<typeof isRemoteSessionScopeDenied>[0] & { id: string })[],
  denialStore: UnlabeledCatalogDenialStore | null,
  facetQueries: readonly { error?: unknown }[] = []
) {
  // Evict stale queries at most once per denial transition (#615). For HTTP 403 denials while the
  // registry stays connected, keep active list/facets/probe queries in place (UnlabeledCatalogDenialStore
  // already purged their data) so removing them never triggers a recreate/refetch loop on rerenders.
  const queryClient = useContext(QueryClientContext);
  const eviction = useRef<{ client: QueryClient; tokens: Map<string, string> } | null>(null);
  const deniedSignature = remoteViews
    .flatMap((computer, index) => {
      if (isRemoteSessionScopeDenied(computer)) {
        return [`${computer.id}\u0000registry\u00001`];
      }
      const facetsDenied = isRemoteSessionScopeDenied(computer, facetQueries[index]?.error);
      const storeDenied = denialStore?.isDenied(computer.id) === true;
      if (!storeDenied && !facetsDenied) return [];
      const epoch = denialStore?.getLastDeniedEpoch(computer.id) ?? 0;
      return [`${computer.id}\u0000${epoch > 0 ? `store:${epoch}` : "facets"}\u00000`];
    })
    .join("\u0001");
  useEffect(() => {
    if (!queryClient) return;
    if (eviction.current?.client !== queryClient) {
      eviction.current = { client: queryClient, tokens: new Map() };
    }
    const evicted = eviction.current.tokens;
    const activeIds = new Set<string>();
    if (deniedSignature) {
      for (const entry of deniedSignature.split("\u0001")) {
        const [id, token, registryFlag] = entry.split("\u0000");
        if (!id || !token) continue;
        activeIds.add(id);
        if (evicted.get(id) === token) continue;
        evicted.set(id, token);
        if (registryFlag === "1") {
          queryClient.removeQueries({ queryKey: sessionKeys.forComputer(id).all });
        } else {
          queryClient.removeQueries({
            queryKey: sessionKeys.forComputer(id).all,
            predicate: query => !query.isActive() || query.queryKey[3] !== "list",
          });
        }
      }
    }
    for (const id of evicted.keys()) {
      if (!activeIds.has(id)) evicted.delete(id);
    }
  }, [deniedSignature, queryClient]);
}
