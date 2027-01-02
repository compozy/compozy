import { infiniteQueryOptions, queryOptions, type QueryState } from "@tanstack/react-query";

import {
  TerminalApiError,
  TerminalProtocolError,
  fetchTerminalActivity,
  fetchTerminalInputRequestProjection,
  fetchTerminalJournal,
  fetchTerminalRecording,
  readTerminal,
} from "../adapters/terminal-api";
import type { TerminalJournalFilters } from "../types";
import type { TerminalProfileQueryScope, TerminalQueryScope } from "./catalog-query";
import { terminalJournalFiltersWithDefaults, terminalKeys } from "./query-keys";

export {
  terminalCatalogQuery,
  terminalScope,
  type TerminalProfileQueryScope,
  type TerminalQueryScope,
} from "./catalog-query";

/**
 * Query definitions for every terminal read beyond the catalog list.
 *
 * Loaders, hooks, mutations and the live stream reuse these factories, so
 * scope lives in exactly one place and no surface can quietly read unscoped.
 */

/** Stop requests for a lost scope or route. A transport failure can recover in place. */
export function terminalActivityRetryInterval(error: unknown, failures: number): number | false {
  if (
    error instanceof TerminalApiError &&
    (error.domainCode === "terminal_not_found" || error.domainCode === "terminal_expired")
  )
    return false;
  if (
    (error instanceof TerminalApiError || error instanceof TerminalProtocolError) &&
    [401, 403, 404, 405, 501].includes(error.status)
  )
    return false;
  return Math.min(30_000, 5000 * 2 ** Math.min(3, Math.max(0, failures - 1)));
}

// Options are recreated on render and can have several observers. Count each
// failed read once per cached query, starting a new streak after each success.
const activityFailures = new WeakMap<object, { dataVersion: number; firstError: number }>();

function consecutiveFailures(query: {
  state: Pick<QueryState, "dataUpdateCount" | "errorUpdateCount">;
}) {
  const { dataUpdateCount, errorUpdateCount } = query.state;
  const streak = activityFailures.get(query);
  if (!streak || streak.dataVersion !== dataUpdateCount || errorUpdateCount < streak.firstError) {
    activityFailures.set(query, { dataVersion: dataUpdateCount, firstError: errorUpdateCount });
    return 1;
  }
  return errorUpdateCount - streak.firstError + 1;
}

const STREAM_FALLBACK_INTERVAL_MS = 5000;

/**
 * Polls a read that the catalog stream keeps current, only while that stream is not open. An answer
 * that cannot recover in place stops the polling.
 */
export function terminalStreamFallbackInterval(live: boolean) {
  return (query: {
    state: Pick<QueryState, "status" | "error" | "dataUpdateCount" | "errorUpdateCount">;
  }): number | false => {
    if (live) return false;
    return query.state.status === "error"
      ? terminalActivityRetryInterval(query.state.error, consecutiveFailures(query))
      : STREAM_FALLBACK_INTERVAL_MS;
  };
}

/** Display only. Closing always obtains a fresh revision outside the query cache. */
export function terminalActivityQuery(
  scope: TerminalProfileQueryScope,
  terminalId: string,
  retained = false
) {
  const key = terminalKeys.forComputer(scope.computerId).activity(scope.key, terminalId);
  const queryKey: readonly string[] = retained ? [...key, "retained"] : key;
  return queryOptions({
    queryKey,
    queryFn: ({ signal }) =>
      fetchTerminalActivity(
        scope.key.workspaceId,
        terminalId,
        scope.params,
        signal,
        scope.computerId
      ),
    retry: false,
    staleTime: retained ? Infinity : 0,
    refetchInterval: query => {
      if (retained) return false;
      if (query.state.status === "error") {
        return terminalActivityRetryInterval(query.state.error, consecutiveFailures(query));
      }
      // A retry without cached data becomes pending before it succeeds or fails.
      if (query.state.status === "success") activityFailures.delete(query);
      const reasons = query.state.data?.reasons;
      return reasons?.some(reason => reason === "foreground_process" || reason === "shell_command")
        ? 1500
        : 5000;
    },
  });
}

/** Retained output for pipe terminals and exited interactive terminals. */
export function terminalRetainedOutputQuery(
  scope: TerminalProfileQueryScope,
  terminalId: string,
  run: number
) {
  const keys = terminalKeys.forComputer(scope.computerId);
  return queryOptions({
    queryKey: keys.read(scope.key, terminalId, "tail", run),
    queryFn: ({ signal }) =>
      readTerminal(
        scope.key.workspaceId,
        terminalId,
        { view: "tail", maxBytes: 1 << 20 },
        scope.params,
        signal,
        scope.computerId
      ),
  });
}

/** A failed start can leave the saved output several runs behind the ended row. */
export function terminalSavedOutputQuery(
  scope: TerminalProfileQueryScope,
  terminalId: string,
  run: number,
  source: "ended" | "previous"
) {
  const keys = terminalKeys.forComputer(scope.computerId);
  return queryOptions({
    queryKey: keys.read(scope.key, terminalId, source, run),
    queryFn: ({ signal }) =>
      readTerminal(
        scope.key.workspaceId,
        terminalId,
        { view: "tail", maxBytes: 1 << 20, ...(source === "previous" ? { run } : {}) },
        scope.params,
        signal,
        scope.computerId
      ),
    // A concurrent Run again can make an unnumbered read return live output.
    select: result => (result.ended && (result.run ?? 1) <= run ? result : undefined),
    retry: false,
    staleTime: Infinity,
  });
}

/** Pending and resolved pins for one scope. Callers pick the half they render. */
export function terminalInputRequestsQuery(scope: TerminalQueryScope) {
  const keys = terminalKeys.forComputer(scope.computerId);
  return queryOptions({
    queryKey: keys.inputRequests(scope.key),
    queryFn: ({ signal }) =>
      fetchTerminalInputRequestProjection(
        scope.key.workspaceId,
        scope.params,
        undefined,
        signal,
        scope.computerId
      ),
  });
}

export function terminalJournalQuery(scope: TerminalQueryScope, filters: TerminalJournalFilters) {
  const keys = terminalKeys.forComputer(scope.computerId);
  const withLimit = terminalJournalFiltersWithDefaults(filters);
  return infiniteQueryOptions({
    queryKey: keys.journal(scope.key, withLimit),
    queryFn: ({ pageParam, signal }) =>
      fetchTerminalJournal(
        scope.key.workspaceId,
        withLimit,
        scope.params,
        pageParam,
        signal,
        scope.computerId
      ),
    initialPageParam: null as string | null,
    // Continuation lives in `pageParam` alone; the panel never re-derives a
    // cursor from the rows it happens to hold.
    getNextPageParam: page => page.next,
  });
}

export function terminalRecordingQuery(scope: TerminalProfileQueryScope, recordingId: string) {
  const keys = terminalKeys.forComputer(scope.computerId);
  return queryOptions({
    queryKey: keys.recording(scope.key, recordingId),
    queryFn: ({ signal }) =>
      fetchTerminalRecording(
        scope.key.workspaceId,
        recordingId,
        scope.params,
        signal,
        scope.computerId
      ),
  });
}
