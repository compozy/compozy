import { useMutation, useQueryClient } from "@tanstack/react-query";

import { runProviderAdapterAction } from "../adapters/provider-adapter-api";
import { providerKeys } from "../lib/query-keys";
import type { ProviderAdapterAction, ProviderAdapterResponse } from "../types";

/** Providers can share one adapter, so every provider read refreshes after an action. */
export function useProviderAdapterAction(providerId: string) {
  const queryClient = useQueryClient();
  return useMutation<ProviderAdapterResponse, Error, ProviderAdapterAction>({
    mutationFn: action => runProviderAdapterAction(providerId, action),
    onSettled: () => queryClient.invalidateQueries({ queryKey: providerKeys.all }),
  });
}
