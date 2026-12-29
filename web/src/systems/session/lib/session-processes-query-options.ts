import type { ComputerId } from "@/lib/computer-scope";
import { queryOptions } from "@tanstack/react-query";

import {
  fetchLeftRunningProcesses,
  fetchSessionProcesses,
} from "../adapters/session-processes-api";
import { sessionKeys } from "./query-keys";

const processRefresh = {
  staleTime: 0,
  refetchInterval: 5_000,
  refetchIntervalInBackground: false,
  refetchOnWindowFocus: false,
  retry: false,
};

/** The adapter routes an empty workspace ID to the User workspace. */
export function sessionProcessesOptions(
  workspaceId: string,
  sessionId: string,
  profile: string,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: sessionKeys
      .forComputer(computerId)
      .processesForProfile(workspaceId, sessionId, profile),
    queryFn: ({ signal }) =>
      fetchSessionProcesses(workspaceId, sessionId, profile, signal, computerId),
    enabled: sessionId !== "",
    ...processRefresh,
  });
}

/** Processes whose session is stopped, archived, deleted, or unknown, across every project. */
export function processesLeftRunningOptions() {
  return queryOptions({
    queryKey: sessionKeys.processesLeftRunning(),
    queryFn: ({ signal }) => fetchLeftRunningProcesses(signal),
    ...processRefresh,
  });
}
