import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { refreshAllModels } from "../adapters/model-catalog-api";
import { modelCatalogKeys } from "../lib/query-keys";
import type { AllModelsRefreshInput, AllModelsRefreshResponse, ModelCatalogScope } from "../types";

/**
 * Refresh every provider's catalog sources through the aggregate endpoint. Used
 * by surfaces that show the whole cross-provider set (All / Favorites), so the
 * visible refresh affordance is truthful: it refreshes the entire catalog rather
 * than silently touching a single provider. Invalidates the whole catalog cache
 * so the aggregate list re-reads the merged projection.
 */
export function useRefreshAllModels(computerId?: ComputerId, scope?: ModelCatalogScope) {
  const queryClient = useQueryClient();
  const keys = modelCatalogKeys.forComputer(computerId, scope?.profile, scope?.workspaceId);
  return useMutation<AllModelsRefreshResponse, Error, AllModelsRefreshInput | void>({
    mutationKey: keys.refreshAll,
    mutationFn: input => {
      const request = scope ? { ...input, ...scope } : (input ?? {});
      return isRemoteComputerId(computerId)
        ? refreshAllModels(request, undefined, computerId)
        : refreshAllModels(request);
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: modelCatalogKeys.forComputer(computerId).all }),
  });
}
