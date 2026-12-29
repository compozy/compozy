import { useLocale } from "@compozy/i18n/react";
import { useCallback, useEffect } from "react";
import { shallowEqual } from "@xstate/store";
import { useSelector, useStore } from "@xstate/store-react";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";

import { runtimeIdentityOptions } from "@/systems/status";
import { type ComputerId, isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { SessionTranscriptThreadStatus } from "../lib/session-transcript-thread-context-value";
import {
  isLiveSessionState,
  sessionDetailOptions,
  sessionTranscriptOptions,
} from "../lib/query-options";
import { retainSessionToolDetails } from "../lib/session-tool-details";
import { threadMessagesForTranscript } from "../lib/session-thread-repository";
import {
  rescheduleSessionStreamBackedReads,
  retainSessionStreamLiveness,
} from "../lib/session-stream-liveness";
import type { SessionState } from "../types";
import type { SessionTransportSnapshot } from "../lib/session-transport";
import {
  createSessionLiveTailRuntime,
  SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS,
} from "./session-live-tail-runtime";
import { sessionLiveTailLogic } from "./session-live-tail-store";
import { useSessionLiveTailWake } from "./use-session-live-tail-wake";
import {
  defaultEventSourceFactory,
  type SessionStreamEventSourceFactory,
} from "./session-stream-source";

interface UseSessionLiveTailOptions {
  workspaceId: string;
  sessionId: string;
  enabled?: boolean;
  eventSourceFactory?: SessionStreamEventSourceFactory;
  resetGeneration?: number;
  /** Session state already resolved by an enclosing owner, avoiding a duplicate detail query. */
  sessionState?: SessionState;
  /** Skip the internal `sessionDetailOptions` observer when an enclosing owner supplies `sessionState`. */
  skipDetailQuery?: boolean;
}

/** A session can show history even when its stream cannot open. */
function useSessionStreamAvailability(
  {
    workspaceId,
    sessionId,
    enabled = true,
    eventSourceFactory,
    sessionState: providedSessionState,
    skipDetailQuery = false,
  }: UseSessionLiveTailOptions,
  computerId: ComputerId
) {
  const queryEnabled = sessionId.trim() !== "";
  const projectLiveEnabled = enabled && workspaceId.trim() !== "";
  const fallbackSessionState = useQuery({
    ...sessionDetailOptions(workspaceId, sessionId, computerId),
    enabled:
      !skipDetailQuery && providedSessionState === undefined && queryEnabled && projectLiveEnabled,
  }).data?.state;
  const sessionState = providedSessionState ?? fallbackSessionState;
  const streamShouldOpen =
    projectLiveEnabled &&
    queryEnabled &&
    (sessionState == null || isLiveSessionState(sessionState));
  const canOpenStream =
    streamShouldOpen &&
    typeof window !== "undefined" &&
    (eventSourceFactory !== undefined || typeof EventSource !== "undefined");

  return { queryEnabled, sessionState, canOpenStream };
}

export function useSessionLiveTail(options: UseSessionLiveTailOptions) {
  const { workspaceId, sessionId, eventSourceFactory, resetGeneration = 0 } = options;
  const locale = useLocale();
  const computerId = useCurrentComputerId();
  const queryClient = useQueryClient();
  const store = useStore(sessionLiveTailLogic);
  const catalogDeltaRefreshMs = SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS;
  const { queryEnabled, sessionState, canOpenStream } = useSessionStreamAvailability(
    options,
    computerId
  );
  // The shell observes the local identity. A remote session needs its own computer's capability.
  const identity = useQuery({
    ...runtimeIdentityOptions(queryEnabled && isRemoteComputerId(computerId), computerId),
    select: value => value.capabilities?.includes("tool_details.v1") ?? false,
  });
  const referenceTools = identity.data === true;
  const transcriptQuery = useInfiniteQuery({
    ...sessionTranscriptOptions(workspaceId, sessionId, computerId, locale),
    enabled: queryEnabled,
  });
  useEffect(
    () => retainSessionToolDetails(queryClient, computerId, workspaceId, sessionId),
    [queryClient, computerId, workspaceId, sessionId]
  );

  useEffect(() => {
    const runtime = createSessionLiveTailRuntime({
      computerId,
      eventSourceFactory: eventSourceFactory ?? defaultEventSourceFactory,
      referenceTools,
      queryClient,
      sessionId,
      workspaceId,
      catalogDeltaRefreshMs,
    });
    store.trigger.configured({ at: Date.now(), enabled: canOpenStream, runtime });
    return () => store.trigger.disposed();
  }, [
    canOpenStream,
    catalogDeltaRefreshMs,
    computerId,
    eventSourceFactory,
    queryClient,
    resetGeneration,
    referenceTools,
    sessionId,
    store,
    workspaceId,
  ]);

  useEffect(() => {
    store.trigger.transcriptObserved({
      error: transcriptQuery.isError ? transcriptQuery.error : null,
      sessionState: sessionState ?? "unknown",
    });
  }, [sessionState, store, transcriptQuery.error, transcriptQuery.isError]);

  useSessionLiveTailWake(store, computerId, canOpenStream);

  const transport = useSelector(
    store,
    snapshot => transportSnapshot(snapshot.context, canOpenStream),
    shallowEqual
  );
  const streamLive = transport.phase === "live" && !transport.catchingUp;
  // A live stream invalidates this session's control reads as they change, so they
  // drop to the safety cadence while this tail holds the live edge.
  useEffect(() => {
    if (!streamLive) return;
    const release = retainSessionStreamLiveness(sessionId, computerId);
    rescheduleSessionStreamBackedReads(queryClient, workspaceId, sessionId, computerId);
    return () => {
      release();
      rescheduleSessionStreamBackedReads(queryClient, workspaceId, sessionId, computerId);
    };
  }, [computerId, queryClient, sessionId, streamLive, workspaceId]);
  const transcriptStatus: SessionTranscriptThreadStatus = transcriptQuery.isPending
    ? "pending"
    : transcriptQuery.isError
      ? "error"
      : "success";

  const { fetchNextPage, refetch } = transcriptQuery;
  const loadOlder = useCallback(() => {
    void fetchNextPage();
  }, [fetchNextPage]);
  const retry = useCallback(() => {
    if (workspaceId.trim() === "") void refetch();
    else store.trigger.manualRecoveryRequested();
  }, [refetch, store, workspaceId]);

  return {
    messages: threadMessagesForTranscript(transcriptQuery.data, locale),
    status: transcriptStatus,
    isPending: transcriptQuery.isPending,
    isError: transcriptQuery.isError,
    error: transcriptQuery.error,
    hasOlder: transcriptQuery.hasNextPage,
    isFetchingOlder: transcriptQuery.isFetchingNextPage,
    loadOlder,
    retry,
    transport,
  };
}

/**
 * A live stream keeps one snapshot from frame to frame: its frames move only the store's
 * `lastLiveAt`, which no surface reads until the stream stops being live. A drop, a stop or a
 * paused window publishes the exact instant of the last frame.
 *
 * A transport that gave up reads failed until a frame arrives, also while it tries again by
 * itself: the notice and its Try again must not come and go with each automatic attempt.
 */
function transportSnapshot(
  context: {
    catchingUp: boolean;
    degradedAt: number | null;
    failure: SessionTransportSnapshot["failure"];
    historyReset: SessionTransportSnapshot["historyReset"];
    lastLiveAt: number | null;
    liveEdgeAt: number | null;
    reconnectAttempt: number;
    transportPhase: SessionTransportSnapshot["phase"];
  },
  streamEnabled: boolean
): SessionTransportSnapshot {
  const live = streamEnabled && context.transportPhase === "live";
  const reopening =
    context.transportPhase === "connecting" || context.transportPhase === "waiting-reconnect";
  return {
    catchingUp: context.catchingUp,
    degradedAt: context.degradedAt,
    failure: context.failure,
    historyReset: context.historyReset,
    lastLiveAt: live ? (context.liveEdgeAt ?? context.lastLiveAt) : context.lastLiveAt,
    phase: reopening && context.failure !== null ? "failed" : context.transportPhase,
    reconnectAttempt: context.reconnectAttempt,
  };
}

export type {
  SessionStreamEventSource,
  SessionStreamEventSourceFactory,
} from "./session-stream-source";
