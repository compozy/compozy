import { queryOptions } from "@tanstack/react-query";

import { apiClient, apiRequestFailed } from "@/lib/api-client";
import { computerQueryKey, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import {
  fetchAvailableComputers,
  fetchComputer,
  fetchComputers,
  fetchComputerSSHHosts,
  fetchHostLimits,
  fetchHostResources,
  previewComputerPlacement,
} from "../adapters/computers-api";
import { fetchHostedBrowserPeers } from "../adapters/hosted-browser-api";
import { fetchMigrationNotices } from "../adapters/migration-notices-api";
import { fetchRemoteDevices, fetchRemoteStatus } from "../adapters/remote-host-api";
import { isComputersCloudUnreachableError } from "./computer-view";
import { computerPlacementRequest, type ComputerPlacementInput } from "./placement-input";
import { computerRegistryKeys } from "./query-keys";

export function migrationNoticesOptions() {
  return queryOptions({
    queryKey: computerQueryKey(LOCAL_COMPUTER_ID, "migration-notices"),
    queryFn: ({ signal }) => fetchMigrationNotices(signal),
    retry: false,
  });
}

export function computersListOptions(enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.list(),
    queryFn: ({ signal }) => fetchComputers(signal),
    enabled,
    staleTime: 15_000,
    retry: false,
  });
}

export function computerDetailOptions(id: string, enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.detail(id),
    queryFn: ({ signal }) => fetchComputer(id, signal),
    enabled: enabled && id.trim() !== "",
    staleTime: 15_000,
    retry: false,
  });
}

export function availableComputersOptions(enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.available(),
    queryFn: ({ signal }) => fetchAvailableComputers(signal),
    enabled,
    staleTime: 15_000,
    retry: (failureCount, error) => failureCount === 0 && isComputersCloudUnreachableError(error),
  });
}

export function computerSSHHostsOptions(enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.sshHosts(),
    queryFn: ({ signal }) => fetchComputerSSHHosts(signal),
    enabled,
    staleTime: 30_000,
    retry: false,
  });
}

export function remoteStatusOptions(enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.remoteStatus(),
    queryFn: ({ signal }) => fetchRemoteStatus(signal),
    enabled,
    staleTime: 15_000,
    retry: false,
  });
}

export function remoteDevicesOptions(enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.remoteDevices(),
    queryFn: ({ signal }) => fetchRemoteDevices(signal),
    enabled,
    staleTime: 15_000,
    retry: false,
  });
}
export function hostedBrowserPeersOptions(enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.hostedBrowserPeers(),
    queryFn: ({ signal }) => fetchHostedBrowserPeers(signal),
    enabled,
    staleTime: 30_000,
    retry: false,
  });
}

/**
 * Previews the computer that Auto selects. The key has the full request and the profile, so
 * each value that can change the answer makes a new read.
 */
export function computerPlacementOptions(input: ComputerPlacementInput, enabled = true) {
  const request = computerPlacementRequest(input);
  const profile = input.profile?.trim() ?? "";
  return queryOptions({
    queryKey: computerRegistryKeys.placement(request, profile),
    queryFn: ({ signal }) => previewComputerPlacement(request, profile, signal),
    enabled: enabled && request.workspace !== "",
    staleTime: 5_000,
    retry: false,
  });
}

export function hostResourcesOptions(computerId: ComputerId, enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.hostResources(computerId),
    queryFn: ({ signal }) => fetchHostResources(computerId, signal),
    enabled,
    staleTime: 10_000,
    retry: false,
  });
}

export function hostLimitsOptions(computerId: ComputerId, enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.hostLimits(computerId),
    queryFn: ({ signal }) => fetchHostLimits(computerId, signal),
    enabled,
    staleTime: 10_000,
    retry: false,
  });
}

async function fetchActiveLocalSessionCount(signal?: AbortSignal): Promise<number> {
  const { data, error, response } = await apiClient.GET("/api/sessions", {
    params: {
      query: {
        all_workspaces: true,
        all_profiles: true,
        state: "active",
        limit: 1,
        include_capabilities: false,
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error) || !data) {
    return 0;
  }
  return data.page.total ?? data.sessions.length;
}

export function activeLocalSessionsCountOptions(enabled = true) {
  return queryOptions({
    queryKey: computerRegistryKeys.activeLocalSessionsCount(),
    queryFn: ({ signal }) => fetchActiveLocalSessionCount(signal),
    enabled,
    staleTime: 10_000,
    retry: false,
  });
}
