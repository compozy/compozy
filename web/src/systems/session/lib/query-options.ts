import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";

import {
  fetchSession,
  fetchSessionClarifications,
  fetchSessionEvents,
  fetchSessionHistory,
  fetchSessionInputs,
  fetchSessionInteractions,
  fetchSessionGoal,
  fetchSessionRecap,
  fetchSessions,
} from "../adapters/session-api";
import {
  isPossibleSessionStartupError,
  isSessionUnavailable,
  isTerminalInputReadError,
} from "../adapters/session-api-errors";
import { fetchHeldActions, type HeldActionScope } from "../adapters/held-actions-api";
import { fetchSessionAttentionSummary } from "../adapters/session-attention-api";
import { fetchSessionCommands } from "../adapters/session-command-api";
import { listSessionDescendants } from "../adapters/session-archive-api";
import { fetchSessionOwner } from "../adapters/session-owner-api";
import type { FetchSessionEventsParams } from "../adapters/session-api";
import type { SessionListFilters, SessionPayload, SessionState } from "../types";
import { catalogStreamCoveredRefetchInterval } from "./session-catalog-stream-coverage";
import { withPullRequestReread } from "./session-pull-request";
import { sessionKeys } from "./query-keys";
import { normalizeSessionListFilters, sessionListRequest } from "./session-list-query";
import {
  isLiveSessionState,
  SESSION_LIVE_REFETCH_INTERVAL_MS,
  SESSION_STARTING_REFETCH_INTERVAL_MS,
  SESSION_STREAM_SAFETY_REFETCH_INTERVAL_MS,
  sessionStreamBackedRefetchInterval,
} from "./session-stream-liveness";
import { expiredInteractionsByRequest } from "./session-pending-interactions";
import { queryKeyHasScope, SESSION_WARM_CACHE_POLICY } from "./session-query-policy";
import { PROFILE_AGGREGATE, profileViewKey, type ProfileScopeParams } from "@/systems/profiles";

import {
  computerQueryKey,
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import { fetchSessionAcrossProfiles, fetchSessionById } from "../adapters/session-owner-api";
import { mirrorSessionDetailToScoped, mirrorSessionScopedToDetail } from "./session-detail-sync";
import { withSessionComputer, withSessionsComputer } from "./session-row-ref";

export const SESSION_DETAIL_STALE_TIME_MS = 2_000;
// A catalog change still invalidates a cached title immediately.
export const SESSION_NAME_STALE_TIME_MS = 60_000;
export const SESSION_OWNER_STALE_TIME_MS = 30_000;

/**
 * The only workspace-agnostic session key. Owner projections select a workspace but never carry
 * rendered session data, so they remain separate from the workspace-prefixed `sessionKeys`.
 */
export const sessionOwnerKeys = {
  all: computerQueryKey(LOCAL_COMPUTER_ID, "session-owner"),
  detail: (sessionId: string, computerId?: ComputerId) =>
    computerQueryKey(computerId, "session-owner", sessionId),
};

export interface SessionOwnerDialogState {
  sessionId: string;
  workspaceId: string;
  workspaceName: string;
}

export function sessionOwnerOptions(sessionId: string, computerId?: ComputerId) {
  return queryOptions({
    queryKey: sessionOwnerKeys.detail(sessionId, computerId),
    queryFn: ({ signal }) => fetchSessionOwner(sessionId, signal, computerId),
    staleTime: SESSION_OWNER_STALE_TIME_MS,
    retry: (count, error) => !isSessionUnavailable(error) && count < 1,
    enabled: !!sessionId,
  });
}

export { isLiveSessionState };
export {
  sessionContextResetOptions,
  sessionUsageOptions,
  sessionUsageTurnsOptions,
} from "./session-usage-options";

function sessionDetailRefetchInterval(
  sessionId: string,
  { data: session, error }: { data: SessionPayload | undefined; error: unknown },
  computerId?: ComputerId
): number | false {
  if (isSessionUnavailable(error)) return false;
  if (isRemoteComputerId(computerId) && isPossibleSessionStartupError(error)) {
    return SESSION_LIVE_REFETCH_INTERVAL_MS;
  }
  const state = session?.state;
  const interval =
    state === "starting"
      ? SESSION_STARTING_REFETCH_INTERVAL_MS
      : sessionStreamBackedRefetchInterval(sessionId, state, computerId);
  // Remote windows do not subscribe to the local catalog stream.
  const cadence =
    interval === false && isRemoteComputerId(computerId) && session?.supports_source_replacement
      ? SESSION_STREAM_SAFETY_REFETCH_INTERVAL_MS
      : interval;
  return withPullRequestReread(cadence, session);
}

export function sessionsListOptions(filters: SessionListFilters = {}, computerId?: ComputerId) {
  const normalizedFilters = normalizeSessionListFilters(filters);
  return infiniteQueryOptions({
    queryKey: sessionKeys.forComputer(computerId).list(normalizedFilters),
    queryFn: async ({ pageParam, signal }) => {
      const request = sessionListRequest(normalizedFilters, pageParam);
      if (!isRemoteComputerId(computerId)) return fetchSessions(request, signal);
      const page = await fetchSessions(request, signal, computerId);
      return { ...page, sessions: withSessionsComputer(page.sessions, computerId) };
    },
    initialPageParam: undefined as string | undefined,
    getNextPageParam: lastPage => (lastPage.page.has_more ? lastPage.page.next_cursor : undefined),
    staleTime: 5_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function sessionAttentionSummaryOptions() {
  return queryOptions({
    queryKey: sessionKeys.attentionSummary(),
    queryFn: ({ signal }) => fetchSessionAttentionSummary(signal),
    staleTime: 5_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function sessionDetailOptions(workspace: string, id: string, computerId?: ComputerId) {
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).detail(workspace, id),
    queryFn: async ({ client, signal }) => {
      const startedAt = Date.now();
      const session = withSessionComputer(
        await fetchSession(workspace, id, signal, computerId),
        computerId
      );
      mirrorSessionDetailToScoped(client, session, computerId, { signal, startedAt });
      return session;
    },
    refetchInterval: query => sessionDetailRefetchInterval(id, query.state, computerId),
    retry: (count, error) => !isSessionUnavailable(error) && count < 1,
    staleTime: SESSION_DETAIL_STALE_TIME_MS,
    ...SESSION_WARM_CACHE_POLICY,
    enabled: !!workspace && !!id,
  });
}

export function sessionEventsOptions(
  workspace: string,
  id: string,
  params?: FetchSessionEventsParams
) {
  return queryOptions({
    queryKey: sessionKeys.eventsList(workspace, id, params),
    queryFn: ({ signal }) => fetchSessionEvents(workspace, id, params, signal),
    staleTime: 5_000,
    enabled: !!workspace && !!id,
  });
}

export function sessionHistoryOptions(workspace: string, id: string) {
  return queryOptions({
    queryKey: sessionKeys.history(workspace, id),
    queryFn: ({ signal }) => fetchSessionHistory(workspace, id, signal),
    staleTime: 10_000,
    enabled: !!workspace && !!id,
  });
}

/**
 * Canonical command projection for the current session. SSE frames invalidate this exact key and
 * the composer refetches it whenever the native trigger popover opens.
 */
export function sessionCommandsOptions(
  workspace: string,
  id: string,
  enabled = true,
  computerId?: ComputerId
) {
  const workspaceId = workspace.trim();
  const sessionId = id.trim();
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).commands(workspaceId, sessionId),
    queryFn: ({ signal }) => fetchSessionCommands(workspaceId, sessionId, signal, computerId),
    staleTime: 30_000,
    enabled: enabled && workspaceId.length > 0 && sessionId.length > 0,
  });
}

export function sessionGoalOptions(workspace: string, id: string, computerId?: ComputerId) {
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).goal(workspace, id),
    queryFn: ({ signal }) => fetchSessionGoal(workspace, id, signal, computerId),
    staleTime: Number.POSITIVE_INFINITY,
    enabled: !!workspace && !!id,
  });
}

/** The approval queue has no stream cursor. Reread it on focus and while the session is open. */
export function sessionHeldActionsOptions(scope: HeldActionScope) {
  return queryOptions({
    queryKey: sessionKeys
      .forComputer(scope.computerId)
      .heldActions(scope.workspaceId, scope.sessionId, scope.profile),
    queryFn: ({ signal }) => fetchHeldActions(scope, signal),
    enabled: Boolean(scope.sessionId && scope.profile),
    refetchInterval: SESSION_LIVE_REFETCH_INTERVAL_MS,
    retry: false,
  });
}

/**
 * Live pending clarification for one session — the exact authority for pending truth. Never polls:
 * the transcript `clarify` SSE event wakes it via explicit invalidation (see `use-session-live-tail`),
 * and a successful answer reconciles the exact key. A short stale window lets focus/remount self-heal
 * a dropped wake.
 */
export function sessionClarificationsOptions(
  workspace: string,
  id: string,
  enabled = true,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).clarifications(workspace, id),
    queryFn: ({ signal }) => fetchSessionClarifications(workspace, id, signal, computerId),
    staleTime: 5_000,
    // A User session reports an empty workspace id; the adapter routes it through `@user`.
    enabled: !!id && enabled,
  });
}

/**
 * Decisions the daemon settled without the transcript recording an answer — today the
 * permission/clarification asks settled without a transcript answer (`canceled` or
 * `timed_out`). Read while the transcript shows an undecided ask; the
 * live control cadence re-reads only while some undecided ask is still unknown to the
 * settled map, so a transcript whose every open ask has a settled row keeps its cached
 * receipts without polling, and a session with nothing undecided never asks. A restart
 * expiry changes the session's pending counts, which upserts it on the catalog stream, and
 * the reconnect after the restart wakes every open read; so while that stream is live for
 * the read's scope its wakes replace the fast poll, leaving the safety cadence.
 */
export function sessionExpiredInteractionsOptions(
  workspace: string,
  id: string,
  options: {
    enabled?: boolean;
    computerId?: ComputerId;
    undecidedRequestIds?: ReadonlySet<string>;
    /** The catalog stream is live for this read's scope; its wakes replace the fast poll. */
    streamCovered?: boolean;
  } = {}
) {
  const undecided = options.undecidedRequestIds ?? new Set<string>();
  return queryOptions({
    queryKey: sessionKeys.forComputer(options.computerId).interactions(workspace, id, "settled"),
    queryFn: async ({ signal }) => {
      const rows = await Promise.all([
        fetchSessionInteractions(workspace, id, {
          status: "canceled",
          signal,
          computerId: options.computerId,
        }),
        fetchSessionInteractions(workspace, id, {
          status: "timed_out",
          signal,
          computerId: options.computerId,
        }),
      ]);
      return rows
        .flat()
        .sort((left, right) => Date.parse(left.created_at) - Date.parse(right.created_at));
    },
    refetchInterval: query => {
      const cadence = catalogStreamCoveredRefetchInterval(
        options.streamCovered ?? false,
        SESSION_LIVE_REFETCH_INTERVAL_MS
      );
      const rows = query.state.data;
      if (!rows) return cadence;
      const settled = expiredInteractionsByRequest(rows);
      for (const requestId of undecided) {
        if (!settled.has(requestId)) return cadence;
      }
      return false;
    },
    staleTime: 5_000,
    enabled: !!id && (options.enabled ?? true),
  });
}

/**
 * Decisions the daemon applied, read for who made them: the transcript's permission
 * part records the decision but not the actor, and only the `resolved` interaction
 * row carries `resolved_by`. The daemon settles the row before it writes the transcript
 * part, so one read per newly decided ask is enough: the decided request ids fence the
 * key, a new decision re-reads once, and the previous rows stay as placeholder while
 * the re-read is in flight. A decision without a row (pre-attention history) reads
 * neutral rather than polling for evidence that will never arrive.
 */
export function sessionResolvedInteractionsOptions(
  workspace: string,
  id: string,
  options: {
    computerId?: ComputerId;
    enabled?: boolean;
    decidedRequestIds?: ReadonlySet<string>;
  } = {}
) {
  const fence = [...(options.decidedRequestIds ?? new Set<string>())].sort();
  const scope = sessionKeys.forComputer(options.computerId).interactions(workspace, id, "resolved");
  return queryOptions({
    queryKey: [...scope, fence] as const,
    queryFn: ({ signal }) =>
      fetchSessionInteractions(workspace, id, {
        status: "resolved",
        signal,
        computerId: options.computerId,
      }),
    // Previous rows bridge only a fence change inside the same workspace/session
    // scope. Across scopes a reused provider request id would otherwise present
    // the previous session's actor while the new read is still in flight.
    placeholderData: (previousData, previousQuery) =>
      previousQuery && queryKeyHasScope(previousQuery.queryKey, scope) ? previousData : undefined,
    staleTime: SESSION_LIVE_REFETCH_INTERVAL_MS,
    enabled: !!id && (options.enabled ?? true),
  });
}

/** The queue list's fallback cadence while a session is watched; a prompt POST tightens it to 1s. */
export const SESSION_INPUTS_REFETCH_INTERVAL_MS = SESSION_LIVE_REFETCH_INTERVAL_MS;

/** Exact current-generation pending operator input, owned by the daemon. */
export function sessionInputsOptions(
  workspace: string,
  id: string,
  options: {
    enabled?: boolean;
    sessionState?: SessionState;
    refetchInterval?: number;
    computerId?: ComputerId;
  } = {}
) {
  const { computerId } = options;
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).inputQueue(workspace, id),
    queryFn: ({ signal }) => fetchSessionInputs(workspace, id, signal, computerId),
    refetchInterval: query => {
      if (isTerminalInputReadError(query.state.error)) return false;
      const cadence = sessionStreamBackedRefetchInterval(id, options.sessionState, computerId);
      if (cadence === false) return false;
      return Math.min(options.refetchInterval ?? cadence, cadence);
    },
    retry: (failureCount, error) => !isTerminalInputReadError(error) && failureCount < 1,
    staleTime: 1_000,
    enabled: !!workspace && !!id && (options.enabled ?? true),
  });
}

export { sessionRelayedInteractionsOptions } from "./session-relayed-query-options";
export {
  catalogStreamCoveredRefetchInterval,
  sessionCatalogStreamStatusOptions,
} from "./session-catalog-stream-coverage";

export {
  sessionTranscriptOptions,
  sessionTranscriptOutlineOptions,
  sessionTranscriptSearchOptions,
} from "./session-transcript-options";
export {
  DEFAULT_CHECKPOINTS_PAGE_LIMIT,
  DEFAULT_PREVIEW_FILES_LIMIT,
  sessionCheckpointsOptions,
  sessionRewindPreviewOptions,
} from "./session-checkpoints-options";
export { sessionInheritedTranscriptOptions } from "./session-inherited-transcript";
export { sessionToolDetailOptions } from "./session-tool-details";
export { sessionToolArtifactOptions } from "./session-cache-bounds";

export function sessionRecapOptions(workspace: string, id: string, limit?: number) {
  return queryOptions({
    queryKey: sessionKeys.recap(workspace, id, limit),
    queryFn: ({ signal }) => fetchSessionRecap(workspace, id, limit, signal),
    staleTime: 10_000,
    enabled: !!workspace && !!id,
  });
}

/**
 * The profile-enforced detail read.
 *
 * The workspace-scoped route answers 200 for a session in any profile, so it
 * cannot be the read a profile boundary rests on. This one is `getSessionByID`
 * with an explicit selector: the daemon compares the session's owner against the
 * scope and answers 404 when they differ, which is what makes the deep-link
 * fallback reachable at all. `retry: false` keeps that 404 a decision rather
 * than three seconds of retries.
 */
export function sessionScopedDetailOptions(
  sessionId: string,
  scope: ProfileScopeParams,
  options: { enabled?: boolean; liveTail?: boolean; computerId?: ComputerId } = {}
) {
  const id = sessionId.trim();
  const scopedComputerId = normalizeComputerId(options.computerId);
  const normalizedScope: ProfileScopeParams =
    "all_profiles" in scope ? scope : { profile: scope.profile.trim() };
  const profileKey =
    "all_profiles" in normalizedScope
      ? PROFILE_AGGREGATE
      : profileViewKey({ kind: "profile", profile: normalizedScope.profile });
  const { enabled = true, liveTail = true } = options;
  return queryOptions({
    queryKey: sessionKeys.forComputer(scopedComputerId).byId(id, profileKey),
    queryFn: async ({ client, signal }) => {
      const startedAt = Date.now();
      const session = withSessionComputer(
        isRemoteComputerId(scopedComputerId)
          ? await fetchSessionById(id, normalizedScope, signal, scopedComputerId)
          : await fetchSessionById(id, normalizedScope, signal),
        scopedComputerId
      );
      mirrorSessionScopedToDetail(client, session, scopedComputerId, { signal, startedAt });
      return session;
    },
    refetchInterval: query =>
      liveTail && sessionDetailRefetchInterval(id, query.state, scopedComputerId),
    staleTime: SESSION_DETAIL_STALE_TIME_MS,
    ...SESSION_WARM_CACHE_POLICY,
    retry: false,
    enabled:
      enabled && id !== "" && ("all_profiles" in normalizedScope || normalizedScope.profile !== ""),
  });
}

/**
 * The labeled aggregate-by-id read behind the deep-link owner banner.
 *
 * Same family as the scoped read, one lens over: the aggregate is a way of
 * looking, so it is a sibling entry rather than a separate concept.
 */
export function sessionAcrossProfilesOptions(sessionId: string, enabled = true) {
  const id = sessionId.trim();
  return queryOptions({
    queryKey: sessionKeys.byId(id, PROFILE_AGGREGATE),
    queryFn: ({ signal }) => fetchSessionAcrossProfiles(id, signal),
    enabled: enabled && id !== "",
    retry: false,
    staleTime: 30_000,
  });
}

/** The target's whole subtree from the daemon: a loaded catalog page cannot count it. */
export function sessionDescendantsOptions(
  session: Pick<SessionPayload, "id" | "workspace_id" | "profile_name">,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const remote = isRemoteComputerId(computerId);
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).descendants(session.id, session.profile_name),
    queryFn: async ({ signal }) => {
      const descendants = remote
        ? await listSessionDescendants(
            session.workspace_id ?? "",
            session.id,
            session.profile_name,
            signal,
            computerId
          )
        : await listSessionDescendants(
            session.workspace_id ?? "",
            session.id,
            session.profile_name,
            signal
          );
      return remote ? withSessionsComputer(descendants, computerId) : descendants;
    },
    staleTime: 0,
  });
}
