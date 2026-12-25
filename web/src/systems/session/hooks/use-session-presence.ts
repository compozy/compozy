import { useEffect } from "react";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { sessionKeys } from "../lib/query-keys";
import { queryKeyHasScope } from "../lib/session-query-policy";
import { useSessionDeletionPending, useSessionDeletedByOperator } from "./use-session-actions";
import { isSessionUnavailable } from "../adapters/session-api-errors";
import type { SessionPayload } from "../types";

import {
  acquireSessionPresence,
  releaseSessionPresence,
  renewSessionPresence,
} from "../adapters/session-presence-api";

/** Daemon-side presence lease lifetime (`internal/session/session_presence.go`). */
export const PRESENCE_LEASE_TTL_MS = 15_000;
/** Healthy renewal cadence: leaves a 5s margin under the 15s lease TTL. */
export const PRESENCE_RENEW_INTERVAL_MS = 10_000;
/** Fast retry after a renewal error or invalidation so recovery completes inside the 15s TTL. */
export const PRESENCE_RETRY_INTERVAL_MS = 2_500;

function isDocumentHidden(): boolean {
  return typeof document !== "undefined" && document.visibilityState === "hidden";
}

function readCachedSession(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): SessionPayload | undefined {
  const keys = sessionKeys.forComputer(computerId);
  const detail = queryClient.getQueryData<SessionPayload>(keys.detail(workspaceId, sessionId));
  if (detail) return detail;
  const byIdRoot = keys.byIdRoot(sessionId);
  for (const query of queryClient.getQueryCache().findAll({
    queryKey: byIdRoot,
    predicate: candidate => candidate.queryKey.length === byIdRoot.length + 1,
  })) {
    const data = query.state.data as SessionPayload | undefined;
    if (data) return data;
  }
  return undefined;
}

/**
 * Only live sessions (or stopped sessions with live subagents) can settle a turn or subagent
 * behind the operator's back. A terminal stopped session with zero live subagents still acquires
 * presence once to clear its `done` / `laterReturn` badge, then pauses renewals until it becomes
 * live again.
 */
function sessionNeedsContinuousPresence(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): boolean {
  const session = readCachedSession(queryClient, workspaceId, sessionId, computerId);
  if (!session) return true;
  if (session.state !== "stopped") return true;
  return (session.subagent_summary?.live ?? 0) > 0;
}

function releasePresence(
  workspaceId: string,
  sessionId: string,
  leaseId: string,
  owner: [] | [ComputerId]
): void {
  void releaseSessionPresence(workspaceId, sessionId, leaseId, ...owner).catch(() => {
    // Release is best-effort. The daemon expires a missed release at the
    // 15-second lease TTL, so there is no truthful operator action to offer.
  });
}

function shouldReleaseForSession(
  queryClient: QueryClient,
  sessionId: string,
  computerId?: ComputerId
): boolean {
  return !queryClient.getMutationCache().find({
    mutationKey: sessionKeys.forComputer(computerId).deletions(),
    predicate: mutation => {
      const variables = mutation.state.variables;
      return (
        (mutation.state.status === "pending" || mutation.state.status === "success") &&
        typeof variables === "object" &&
        variables !== null &&
        "id" in variables &&
        variables.id === sessionId
      );
    },
  });
}

function startPresenceLoop(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): () => void {
  const owner: [] | [ComputerId] = computerId && isRemoteComputerId(computerId) ? [computerId] : [];
  const keys = sessionKeys.forComputer(computerId);
  const detailKey = keys.detail(workspaceId, sessionId);
  const byIdRoot = keys.byIdRoot(sessionId);
  const shouldRelease = () => shouldReleaseForSession(queryClient, sessionId, computerId);

  let leaseId: string | null = null;
  let lastLeaseActivityAt = 0;
  let cancelled = false;
  let unavailable = false;
  let inFlight = false;
  let idlePaused = false;
  let timer: ReturnType<typeof setTimeout> | null = null;
  const controller = new AbortController();

  const clearTimer = () => {
    if (timer !== null) {
      clearTimeout(timer);
      timer = null;
    }
  };

  const hasLiveLease = () =>
    leaseId !== null && Date.now() - lastLeaseActivityAt < PRESENCE_LEASE_TTL_MS;

  const schedule = (delayMs: number) => {
    if (cancelled || unavailable || isDocumentHidden()) return;
    clearTimer();
    timer = setTimeout(() => {
      timer = null;
      void cycle();
    }, delayMs);
  };

  const cycle = async (): Promise<void> => {
    if (cancelled || unavailable || inFlight || isDocumentHidden()) return;
    inFlight = true;
    idlePaused = false;
    let nextDelay = PRESENCE_RENEW_INTERVAL_MS;
    try {
      if (leaseId !== null && !hasLiveLease()) {
        leaseId = null;
      }
      if (leaseId === null) {
        try {
          const acquired = await acquireSessionPresence(
            workspaceId,
            sessionId,
            controller.signal,
            ...owner
          );
          if (cancelled) {
            if (shouldRelease()) releasePresence(workspaceId, sessionId, acquired, owner);
            return;
          }
          leaseId = acquired;
          lastLeaseActivityAt = Date.now();
        } catch (error) {
          if (isSessionUnavailable(error)) {
            unavailable = true;
            return;
          }
          // Presence is best-effort. Failure leaves the session eligible for
          // `done`, which is the honest daemon-side outcome.
        }
      } else {
        const renewal = await renewSessionPresence(
          workspaceId,
          sessionId,
          leaseId,
          controller.signal,
          ...owner
        );
        if (cancelled) return;
        if (renewal === "renewed") {
          lastLeaseActivityAt = Date.now();
        } else {
          // A daemon restart or TTL expiry invalidates the lease. The next cycle
          // acquires a new one instead of retrying a dead id. Transient failures
          // retain the lease and retry promptly within the 15s daemon TTL.
          if (renewal === "lease-invalid") leaseId = null;
          nextDelay = PRESENCE_RETRY_INTERVAL_MS;
        }
      }
    } finally {
      inFlight = false;
    }

    if (cancelled || unavailable) return;
    if (
      leaseId !== null &&
      !sessionNeedsContinuousPresence(queryClient, workspaceId, sessionId, computerId)
    ) {
      idlePaused = true;
      return;
    }
    schedule(nextDelay);
  };

  const resumeIfNeeded = () => {
    if (cancelled || unavailable || isDocumentHidden()) return;
    if (
      idlePaused &&
      !sessionNeedsContinuousPresence(queryClient, workspaceId, sessionId, computerId)
    ) {
      return;
    }
    if (inFlight || timer !== null) return;
    if (leaseId === null || !hasLiveLease()) {
      leaseId = null;
      void cycle();
      return;
    }
    const elapsed = Date.now() - lastLeaseActivityAt;
    schedule(Math.max(0, PRESENCE_RENEW_INTERVAL_MS - elapsed));
  };

  const unsubscribeCache = queryClient.getQueryCache().subscribe(event => {
    if (cancelled || !idlePaused) return;
    if (event.type !== "updated") return;
    const key = event.query.queryKey;
    const matchesDetail = key.length === detailKey.length && queryKeyHasScope(key, detailKey);
    const matchesById = key.length === byIdRoot.length + 1 && queryKeyHasScope(key, byIdRoot);
    if (!matchesDetail && !matchesById) return;
    if (sessionNeedsContinuousPresence(queryClient, workspaceId, sessionId, computerId)) {
      resumeIfNeeded();
    }
  });

  const handleVisibilityChange = () => {
    if (cancelled) return;
    if (isDocumentHidden()) {
      clearTimer();
      return;
    }
    resumeIfNeeded();
  };
  if (typeof document !== "undefined") {
    document.addEventListener("visibilitychange", handleVisibilityChange);
  }

  void cycle();

  return () => {
    cancelled = true;
    clearTimer();
    unsubscribeCache();
    if (typeof document !== "undefined") {
      document.removeEventListener("visibilitychange", handleVisibilityChange);
    }
    controller.abort();
    if (leaseId !== null && hasLiveLease() && shouldRelease()) {
      releasePresence(workspaceId, sessionId, leaseId, owner);
    }
    leaseId = null;
  };
}

interface SharedPresenceLease {
  refCount: number;
  stop: () => void;
}

const activeLeasesByClient = new WeakMap<QueryClient, Map<string, SharedPresenceLease>>();

function retainSharedPresence(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): () => void {
  let leases = activeLeasesByClient.get(queryClient);
  if (!leases) {
    leases = new Map();
    activeLeasesByClient.set(queryClient, leases);
  }
  const key = `${normalizeComputerId(computerId)}\u0000${workspaceId}\u0000${sessionId}`;
  let entry = leases.get(key);
  if (!entry) {
    entry = {
      refCount: 0,
      stop: startPresenceLoop(queryClient, workspaceId, sessionId, computerId),
    };
    leases.set(key, entry);
  }
  entry.refCount += 1;

  let released = false;
  return () => {
    if (released) return;
    released = true;
    const current = leases.get(key);
    if (!current) return;
    current.refCount -= 1;
    if (current.refCount <= 0) {
      leases.delete(key);
      current.stop();
    }
  };
}

/**
 * Reports that the operator is watching this session.
 *
 * This is the only thing that clears a `done` marker. Requests run in one
 * completion-driven chain shared per `(client, computer, workspace, session)`
 * so duplicate watchers or slow requests never create concurrent leases. Mount
 * this only in the focused, visible session window; passive attention surfaces
 * never report presence.
 */
export function useSessionPresence(
  workspaceId: string | null,
  sessionId: string | null,
  watching: boolean,
  computerId?: ComputerId
): void {
  const deletionPending = useSessionDeletionPending(sessionId, computerId);
  const deleted = useSessionDeletedByOperator(sessionId, computerId);
  const available = !deletionPending && !deleted;
  const queryClient = useQueryClient();
  useEffect(() => {
    if (!watching || !available || !workspaceId || !sessionId) return undefined;
    if (!shouldReleaseForSession(queryClient, sessionId, computerId)) return undefined;
    return retainSharedPresence(queryClient, workspaceId, sessionId, computerId);
  }, [workspaceId, sessionId, watching, computerId, available, queryClient]);
}
