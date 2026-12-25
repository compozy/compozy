import { QueryClient } from "@tanstack/react-query";

import { getUnlabeledCatalogDenialStore } from "@/systems/session/lib/session-unlabeled-catalog-denial";

import { DAEMON_NETWORK_POLICY } from "./daemon-network-policy";

const DEFAULT_QUERY_STALE_TIME_MS = 30_000;
const DEFAULT_QUERY_GC_TIME_MS = 10 * 60 * 1_000;
const DEFAULT_QUERY_RETRY_COUNT = 1;

export interface RouterContext {
  queryClient: QueryClient;
}

function getContext(): RouterContext {
  // Keep global TanStack behavior explicit; domain query-options extend this
  // baseline where a longer warm-cache policy is part of the product contract.
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: {
        ...DAEMON_NETWORK_POLICY.queries,
        staleTime: DEFAULT_QUERY_STALE_TIME_MS,
        gcTime: DEFAULT_QUERY_GC_TIME_MS,
        retry: DEFAULT_QUERY_RETRY_COUNT,
      },
      mutations: {
        ...DAEMON_NETWORK_POLICY.mutations,
        retry: false,
      },
    },
  });
  // Attach computer-wide catalog denial tracking before any session reader mounts (#544).
  getUnlabeledCatalogDenialStore(queryClient);
  return {
    queryClient,
  };
}

export { getContext };
