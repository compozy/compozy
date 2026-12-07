import {
  apiClient,
  apiClientFor,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import type { RuntimeIdentityPayload, StatusPayload } from "../types";

export async function fetchStatus(signal?: AbortSignal): Promise<StatusPayload> {
  const { data, error, response } = await apiClient.GET("/api/status", { signal });
  if (apiRequestFailed(response, error)) {
    throw new Error(defaultApiErrorMessage("Runtime status check failed", response, error));
  }
  return requireResponseData(data, response, "Runtime status check failed");
}

export async function fetchRuntimeIdentity(
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<RuntimeIdentityPayload> {
  const client = isRemoteComputerId(computerId) ? apiClientFor(computerId) : apiClient;
  const { data, error, response } = await client.GET("/api/status/identity", { signal });
  if (apiRequestFailed(response, error)) {
    throw new Error(defaultApiErrorMessage("Runtime identity check failed", response, error));
  }
  return requireResponseData(data, response, "Runtime identity check failed");
}
