import type { ComputerId } from "@/lib/computer-scope";
import { queryOptions } from "@tanstack/react-query";

import {
  fetchLeftRunningProcesses,
  fetchSessionProcesses,
} from "../adapters/session-processes-api";
import { sessionKeys } from "./query-keys";

/**
 * The session's running processes. A change to the session's `process_summary`
 * upserts it on the catalog stream, which invalidates this read. A User session
 * reports an empty `workspace_id`; the adapter routes it under `@user`, so only
 * the session id gates the read.
 */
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
    staleTime: 5_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** How often an open "Left running" view rescans; deleted sessions have no catalog row to wake it. */
export const PROCESSES_LEFT_RUNNING_REFRESH_MS = 10_000;

/** Processes whose session is stopped, archived, deleted, or unknown, across every project. */
export function processesLeftRunningOptions() {
  return queryOptions({
    queryKey: sessionKeys.processesLeftRunning(),
    queryFn: ({ signal }) => fetchLeftRunningProcesses(signal),
    staleTime: 5_000,
    refetchInterval: PROCESSES_LEFT_RUNNING_REFRESH_MS,
    refetchOnWindowFocus: false,
    retry: false,
  });
}
