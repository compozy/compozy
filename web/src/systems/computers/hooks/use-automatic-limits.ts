import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueries, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { patchHostLimits } from "../adapters/computers-api";
import { computerRegistryKeys } from "../lib/query-keys";
import { hostLimitsOptions } from "../lib/query-options";
import type { ComputerPayload, HostLimitsResponse } from "../types";

const HOST_LIMITS_REFETCH_MS = 30_000;

/**
 * Reads and changes the automatic limit of this computer and of each connected computer. A change
 * goes to the computer that owns the limit, because only that computer uses it.
 */
export function useAutomaticLimits(
  computers: readonly Pick<ComputerPayload, "id" | "enabled" | "status">[],
  options: { enabled: boolean; includeLocal: boolean }
) {
  const locale = useLocale();
  const queryClient = useQueryClient();

  const targetIds: ComputerId[] = [];
  if (options.enabled) {
    if (options.includeLocal) targetIds.push(LOCAL_COMPUTER_ID);
    for (const { id, enabled, status } of computers) {
      if (enabled && (status === "connected" || status === "needs_attention")) targetIds.push(id);
    }
  }

  const queries = useQueries({
    queries: targetIds.map(id => ({
      ...hostLimitsOptions(id),
      refetchInterval: HOST_LIMITS_REFETCH_MS,
    })),
  });

  const limits = new Map<ComputerId, HostLimitsResponse>();
  targetIds.forEach((id, index) => {
    const query = queries[index];
    // A failed read keeps the last answer in the cache. That answer is not the current limit.
    if (query?.data && !query.isError) limits.set(id, query.data);
  });

  const mutation = useMutation({
    mutationFn: ({ computerId, limit }: { computerId: ComputerId; limit: number }) =>
      patchHostLimits(computerId, { automatic_limit: limit }),
    onMutate: async ({ computerId, limit }) => {
      const key = computerRegistryKeys.hostLimits(computerId);
      await queryClient.cancelQueries({ queryKey: key });
      const previous = queryClient.getQueryData<HostLimitsResponse>(key);
      if (previous) {
        queryClient.setQueryData<HostLimitsResponse>(key, { ...previous, configured: limit });
      }
      return { previous };
    },
    onSuccess: (updated, { computerId }) => {
      queryClient.setQueryData(computerRegistryKeys.hostLimits(computerId), updated);
    },
    onError: (error, { computerId }, context) => {
      if (context?.previous) {
        queryClient.setQueryData(computerRegistryKeys.hostLimits(computerId), context.previous);
      }
      toast.error(
        error instanceof Error
          ? error.message
          : m.computers_failed_to_update_automatic_limit({}, { locale })
      );
    },
    onSettled: (_data, _error, { computerId }) => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.hostLimits(computerId) });
      void queryClient.invalidateQueries({
        queryKey: computerRegistryKeys.hostResources(computerId),
      });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.placements() });
    },
  });

  return {
    limits,
    handleChangeAutomaticLimit: (computerId: ComputerId, limit: number) =>
      mutation.mutate({ computerId, limit }),
  };
}
