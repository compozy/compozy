import type { ComputerId } from "@/lib/computer-scope";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { initialModelCatalogReadinessOptions } from "../lib/query-options";

interface InitialModelCatalogRefreshInput {
  computerId?: ComputerId;
  profile?: string;
  enabled: boolean;
  missingAllowedProvider: boolean;
}

/**
 * Complete the daemon's non-blocking catalog warmup once per browser cache.
 * TanStack Query owns the operation so concurrent selectors share one request.
 */
export function useInitialModelCatalogRefresh({
  computerId,
  profile,
  enabled,
  missingAllowedProvider,
}: InitialModelCatalogRefreshInput) {
  const queryClient = useQueryClient();

  return useQuery(
    initialModelCatalogReadinessOptions(
      queryClient,
      enabled && missingAllowedProvider,
      computerId,
      profile
    )
  );
}
