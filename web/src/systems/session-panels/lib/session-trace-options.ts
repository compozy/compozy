import { queryOptions, skipToken, type QueryClient, type QueryKey } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
// Import leaves to avoid the session window's dependency on the panel host.
import { SessionApiError } from "@/systems/session/adapters/session-api-errors";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import type { SessionPayload } from "@/systems/session/types";
import { fetchSessionTrace, type SessionTracePage } from "../adapters/session-trace-api";
import { memberReadAdmitted, type MemberReadScope } from "./query-options";
import {
  mergeOlderTracePage,
  mergeTraceChanges,
  sessionTraceFromPage,
  type SessionTrace,
} from "./session-trace";
import { withSessionTraceGate } from "./session-trace-gate";

/** Calls, and turns without a call, in one page. */
export const SESSION_TRACE_PAGE_SIZE = 200;
/** The shortest time between two reads of the changes of one session. */
export const SESSION_TRACE_REFRESH_MS = 2_000;
/** The time from a failed read to the next one. */
export const SESSION_TRACE_RETRY_MS = 10_000;

/** Time range of the calls, as RFC 3339 text. */
export interface SessionTraceRange {
  since?: string;
  until?: string;
}

/** The cached trace, with the session activity that it includes. */
export interface CachedSessionTrace {
  trace: SessionTrace;
  activity: string;
}

/** The caller cannot read the session, or it does not exist. Another read gives the same answer. */
export function sessionTraceRefused(error: unknown): boolean {
  return error instanceof SessionApiError && [401, 403, 404, 410].includes(error.status);
}

/** Changes when the session did something that the trace can show. */
export function sessionTraceActivity(session: SessionPayload): string {
  return [session.state, session.activity?.last_activity_at ?? "", session.updated_at].join("|");
}

/**
 * One query holds all loaded pages. The first read gives the newest page. Each later read gives
 * only the changes and merges them, so a refetch does not drop the older pages.
 */
export function sessionTraceOptions(
  session: SessionPayload,
  scope: MemberReadScope,
  range: SessionTraceRange,
  visible = true
) {
  const { computer, profile } = scope;
  const workspace = session.workspace_id?.trim() ?? "";
  const admitted = memberReadAdmitted(session, scope);
  const activity = sessionTraceActivity(session);
  const queryKey = [
    ...sessionKeys.forComputer(computer).detail(workspace, session.id),
    "trace",
    profile,
    session.profile_id,
    session.profile_name,
    range.since ?? "",
    range.until ?? "",
    admitted,
  ] as const;
  return queryOptions<CachedSessionTrace, Error, CachedSessionTrace, typeof queryKey>({
    enabled: admitted && visible,
    queryKey,
    queryFn: admitted
      ? async ({ client, signal }) => ({
          trace: await readTrace(client, queryKey, { computer, range, session, workspace }, signal),
          activity,
        })
      : skipToken,
    gcTime: 0,
    staleTime: Number.POSITIVE_INFINITY,
    retry: false,
    placeholderData: undefined,
    refetchIntervalInBackground: false,
    refetchInterval: ({ state }) => {
      if (state.error) return sessionTraceRefused(state.error) ? false : SESSION_TRACE_RETRY_MS;
      return state.data && state.data.activity !== activity ? SESSION_TRACE_REFRESH_MS : false;
    },
    refetchOnWindowFocus: false,
  });
}

interface TraceTarget {
  computer: ComputerId;
  range: SessionTraceRange;
  session: SessionPayload;
  workspace: string;
}

function readPage(
  { computer, range, session, workspace }: TraceTarget,
  cursor: { before?: string; after?: string },
  signal?: AbortSignal
) {
  const query = {
    limit: SESSION_TRACE_PAGE_SIZE,
    ...(range.since ? { since: range.since } : {}),
    ...(range.until ? { until: range.until } : {}),
    ...cursor,
  };
  return withSessionTraceGate(
    () => fetchSessionTrace(workspace, session.id, query, signal, computer),
    signal
  );
}

async function readTrace(
  client: QueryClient,
  queryKey: QueryKey,
  target: TraceTarget,
  signal: AbortSignal
): Promise<SessionTrace> {
  // An older page can arrive during this read, so each merge starts from the current cache.
  const cached = () => client.getQueryData<CachedSessionTrace>(queryKey);
  let trace = cached()?.trace;
  if (!trace?.nextAfter) {
    return sessionTraceFromPage(await readPage(target, {}, signal));
  }
  for (;;) {
    const after: string | undefined = trace.nextAfter;
    if (!after) return trace;
    const page = await readPage(target, { after }, signal);
    const latest = cached();
    trace = mergeTraceChanges(latest?.trace ?? trace, page, after);
    if (!page.has_more) return trace;
    // Keep each part. An interrupted read continues from here.
    client.setQueryData<CachedSessionTrace>(queryKey, latest && { ...latest, trace });
  }
}

/**
 * Reads the next older page into the cache. It does nothing when no older page exists, and an abort
 * is not a failure.
 */
export async function loadOlderSessionTrace(
  client: QueryClient,
  session: SessionPayload,
  scope: MemberReadScope,
  range: SessionTraceRange,
  signal: AbortSignal
): Promise<void> {
  const { queryKey } = sessionTraceOptions(session, scope, range);
  const before = client.getQueryData<CachedSessionTrace>(queryKey)?.trace.nextBefore;
  if (!before || !memberReadAdmitted(session, scope)) return;
  const workspace = session.workspace_id?.trim() ?? "";
  const target = { computer: scope.computer, range, session, workspace };
  let page: SessionTracePage;
  try {
    page = await readPage(target, { before }, signal);
  } catch (error) {
    if (signal.aborted) return;
    throw error;
  }
  // The entry is absent when the view closed during the read. Do not make it again.
  client.setQueryData<CachedSessionTrace>(
    queryKey,
    current => current && { ...current, trace: mergeOlderTracePage(current.trace, page, before) }
  );
}
