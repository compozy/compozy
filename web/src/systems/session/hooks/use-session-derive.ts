import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { readProfileScopeParams, type ProfileScopeParams } from "@/systems/profiles";

import {
  continueSession,
  type ContinueSessionRequest,
  forkSession,
  type ForkSessionRequest,
  type SessionDerivePreviewParams,
  SessionDeriveCommittedError,
  type SessionDeriveResult,
  type SessionDeriveScope,
} from "../adapters/session-derive-api";
import { SessionApiError } from "../adapters/session-api-errors";
import { sessionKeys } from "../lib/query-keys";
import { sessionScopedDetailOptions } from "../lib/query-options";
import {
  isSessionDeriveAbort,
  isSessionDeriveTimeout,
  SESSION_DERIVE_SUBMIT_TIMEOUT_MS,
  sessionDeriveDeadline,
} from "../lib/session-derive-deadline";
import { sessionDerivePreviewOptions } from "../lib/session-derive-query";
import { sessionDerivePreviewView } from "../lib/session-derive-view";
import { withSessionComputer } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

/**
 * Where a derived child opens. Continue replaces the source in its window.
 */
export type SessionDerivePlacement = "new-window" | "this-window";

/**
 * Host-owned landings. New window is the attention-jump `userOpen` path, which
 * focuses a window the child already owns instead of opening a second one;
 * This window is the host's in-place retarget. A host without a session window
 * of its own omits `openInThisWindow` and uses its open handler.
 */
export interface SessionDerivePlacementHandlers {
  openInNewWindow: (child: SessionPayload) => void;
  openInThisWindow?: (child: SessionPayload) => void;
}

export type SessionDeriveLanding = "opened" | "child_deleted";

/**
 * Lands one derive outcome exactly once: a new child and a replayed one
 * (`replayed: true`, the same key already created it) both open that child;
 * `child_deleted` opens nothing.
 */
export function landDerivedSession(
  result: SessionDeriveResult,
  placement: SessionDerivePlacement,
  handlers: SessionDerivePlacementHandlers
): SessionDeriveLanding {
  const child = result.session;
  if (result.derived.child_deleted || !child) return "child_deleted";
  openDerivedChild(child, placement, handlers);
  return "opened";
}

/** Opens one derived child where the operator chose (This window only when the host has one). */
export function openDerivedChild(
  child: SessionPayload,
  placement: SessionDerivePlacement,
  handlers: SessionDerivePlacementHandlers
): void {
  if (placement === "this-window" && handlers.openInThisWindow) {
    handlers.openInThisWindow(child);
  } else {
    handlers.openInNewWindow(child);
  }
}

export interface UseSessionDerivePreviewOptions extends SessionDerivePreviewParams {
  enabled: boolean;
}

/**
 * The dialog's context line: measured on open, projected to its view model.
 * Each open mounts a fresh dialog (the host's nonce), so only an answer fetched
 * after this mount counts. A previous open's cached answer can outlive `gcTime: 0`
 * while the next open remeasures, and it would show an old size and hand Fork
 * obsolete fences; until this open's own answer arrives the line reads measuring.
 * A failed or timed-out measurement offers `retry`, which reads measuring again
 * while it runs. `settled` is true once the line is measured or failed: the dialog
 * may submit then, without the measurement when it failed.
 */
export function useSessionDerivePreview(
  workspaceId: string,
  sessionId: string,
  { enabled, ...params }: UseSessionDerivePreviewOptions
) {
  const options = sessionDerivePreviewOptions(workspaceId, sessionId, params);
  const query = useQuery({ ...options, enabled: enabled && options.enabled === true });
  const measuredThisOpen = query.isFetchedAfterMount;
  const preview = measuredThisOpen ? query.data : undefined;
  const status = measuredThisOpen && !query.isFetching ? query.status : "pending";
  const view = sessionDerivePreviewView(preview, status, isSessionDeriveTimeout(query.error));
  return {
    preview,
    view,
    settled: view.state !== "measuring",
    retry: () => {
      void query.refetch();
    },
  };
}

export interface SessionDeriveVariables<Request> {
  workspaceId: string;
  sourceId: string;
  request: Request;
  /** Aborts the request: the operator left, or the submit deadline passed. */
  signal?: AbortSignal;
}

export type SessionContinueVariables = SessionDeriveVariables<ContinueSessionRequest> &
  SessionDeriveScope;
export type SessionForkVariables = SessionDeriveVariables<ForkSessionRequest>;

/**
 * One derive verb over its route. The source's by-id reads and the catalog are
 * reread (the child nests under it). The child is seeded from the authoritative
 * response into the reads its window resolves through (the profile-enforced
 * by-id lens of the current view and of the child's own profile, plus the
 * workspace detail), so the window opens on it without a second round trip.
 * A request the operator left or that timed out may still have created the
 * child, so the catalog is reread then too.
 */
function useSessionDeriveMutation<
  Variables extends SessionDeriveVariables<unknown> & { computerId?: ComputerId },
>(derive: (variables: Variables) => Promise<SessionDeriveResult>) {
  const queryClient = useQueryClient();
  return useMutation<SessionDeriveResult, Error, Variables>({
    mutationFn: derive,
    onSuccess: (result, { workspaceId, sourceId, computerId }) => {
      const keys = sessionKeys.forComputer(computerId);
      void Promise.all([
        queryClient.invalidateQueries({ queryKey: keys.lists() }),
        queryClient.invalidateQueries({ queryKey: keys.byIdRoot(sourceId) }),
        queryClient.invalidateQueries({
          queryKey: keys.byIdRoot(result.derived.child_session_id),
        }),
      ]);
      // After the invalidation: the seeded entries are the fresh answer, not stale ones.
      const child = result.session;
      if (child) {
        queryClient.setQueryData(keys.detail(workspaceId, child.id), child);
        const owner = child.profile_name?.trim() ?? "";
        const windowScope: ProfileScopeParams = isRemoteComputerId(computerId)
          ? { all_profiles: true }
          : readProfileScopeParams(queryClient);
        for (const scope of [windowScope, ...(owner ? [{ profile: owner }] : [])]) {
          queryClient.setQueryData(
            sessionScopedDetailOptions(child.id, scope, { computerId }).queryKey,
            child
          );
        }
      }
    },
    onError: (error, { computerId, sourceId, workspaceId }) => {
      const keys = sessionKeys.forComputer(computerId);
      if (error instanceof SessionDeriveCommittedError) {
        void Promise.all([
          queryClient.invalidateQueries({ queryKey: keys.byIdRoot(sourceId) }),
          queryClient.invalidateQueries({ queryKey: keys.detail(workspaceId, sourceId) }),
        ]);
      }
      if (
        error instanceof SessionDeriveCommittedError ||
        isSessionDeriveAbort(error) ||
        isSessionDeriveTimeout(error)
      ) {
        void queryClient.invalidateQueries({
          queryKey: keys.lists(),
        });
      }
    },
  });
}

/** Continues a source session with another agent. */
export function useSessionContinue() {
  return useSessionDeriveMutation<SessionContinueVariables>(
    async ({ workspaceId, sourceId, request, signal, computerId, profile }) => {
      const result = await continueSession(workspaceId, sourceId, request, signal, {
        computerId,
        profile,
      });
      if (!result.session || !isRemoteComputerId(computerId)) return result;
      return { ...result, session: withSessionComputer(result.session, computerId) };
    }
  );
}

/** Forks a source session: same agent, whole or through one message's turn. */
export function useSessionFork() {
  return useSessionDeriveMutation<SessionForkVariables>(
    ({ workspaceId, sourceId, request, signal }) =>
      forkSession(workspaceId, sourceId, request, signal)
  );
}

/**
 * The submit's abort handle. Each submit gets a fresh signal bounded by the
 * submit deadline; `cancel` stops waiting when the operator leaves, and an
 * unmounted dialog stops waiting too. The daemon's work is not undone: a child
 * it already created stays reachable through the same idempotency key.
 */
export function useSessionDeriveAbort() {
  const controllerRef = useRef<AbortController | null>(null);
  useEffect(() => () => controllerRef.current?.abort(), []);
  return {
    next: (): AbortSignal => {
      controllerRef.current?.abort();
      const controller = new AbortController();
      controllerRef.current = controller;
      return sessionDeriveDeadline(SESSION_DERIVE_SUBMIT_TIMEOUT_MS, controller.signal);
    },
    cancel: () => {
      controllerRef.current?.abort();
      controllerRef.current = null;
    },
  };
}

/** The submit outlived its deadline: Try again replays the same key and opens a child it created. */
export const SESSION_DERIVE_TIMED_OUT =
  "Starting the new session took too long. Try again; if it was created, it opens.";

/** The words a failed submit shows; `null` when the operator left and nothing is shown. */
export function sessionDeriveFailureText(error: Error): string | null {
  if (isSessionDeriveAbort(error)) return null;
  if (isSessionDeriveTimeout(error)) return SESSION_DERIVE_TIMED_OUT;
  if (!(error instanceof SessionApiError) || error.code !== "derive_source_busy")
    return error.message;
  switch (error.work) {
    case "monitors":
      return "This session has an active monitor. Try again when the monitor finishes.";
    case "messages":
      return "This session has messages waiting to send. Try again after they send.";
    case "replies":
      return "This session is waiting for a reply from another session. Try again when it arrives.";
    case "reply_owed":
      return "Another session is waiting for a reply from this session. Try again after this session answers.";
    case "children":
      return "Another session or subagent is still running for this conversation. Try again when it stops.";
    default:
      return error.message;
  }
}

function newIdempotencyKey(): string {
  return `web-derive-${globalThis.crypto.randomUUID()}`;
}

/**
 * One idempotency key per dialog open, kept across failures: a retry after a
 * lost response replays, and a retry after a failure that followed the commit
 * (the first message's admission refused after the child exists) completes that
 * same child instead of creating a second one. A daemon refusal before the
 * commit records no receipt, so reusing the key for a changed request is safe.
 */
export function useSessionDeriveIdempotencyKey(): string {
  const [key] = useState(newIdempotencyKey);
  return key;
}
