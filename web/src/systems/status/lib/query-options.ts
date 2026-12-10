import { queryOptions } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { fetchRuntimeIdentity, fetchStatus } from "../adapters/daemon-api";
import { statusKeys } from "./query-keys";

export function statusOptions(enabled = true) {
  return queryOptions({
    queryKey: statusKeys.current(),
    queryFn: ({ signal }) => fetchStatus(signal),
    enabled,
    refetchInterval: 10_000,
    retry: 1,
    staleTime: 5_000,
  });
}

export function runtimeIdentityOptions(enabled = true, computerId: ComputerId = LOCAL_COMPUTER_ID) {
  return queryOptions({
    queryKey: statusKeys.identity(computerId),
    queryFn: ({ signal }) =>
      isRemoteComputerId(computerId)
        ? fetchRuntimeIdentity(signal, computerId)
        : fetchRuntimeIdentity(signal),
    enabled,
    refetchInterval: isRemoteComputerId(computerId) ? false : 10_000,
    retry: isRemoteComputerId(computerId) ? 0 : 1,
    staleTime: isRemoteComputerId(computerId) ? 60_000 : 5_000,
  });
}
