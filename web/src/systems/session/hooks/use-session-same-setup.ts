import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";
import { toast } from "@compozy/ui";

import { setSessionRuntime } from "../adapters/session-api";
import { sessionKeys } from "../lib/query-keys";
import { invalidateWorkspaceSessionCatalog } from "../lib/session-query-invalidation";
import { sessionSameSetupCreateRequest, sessionSameSetupRuntime } from "../lib/session-same-setup";
import type { SessionPayload } from "../types";
import { requireWorkspace } from "./session-action-workspace";
import { useCreateSession } from "./use-session-actions";

/** Shown when the create fails without a daemon message. */
export const SESSION_SAME_SETUP_FAILED = "Couldn't start the new session.";

/** Shown when the session starts but its model could not be kept. */
export const SESSION_SAME_SETUP_RUNTIME_FAILED =
  "The new session started, but it uses the agent's default model.";

/**
 * "New session with same setup": creates a new, empty session through the regular create path,
 * saves the source's runtime as its next-prompt runtime, then hands it to `land`. The runtime save
 * is the existing follow-up call: the create request has no runtime fields. A failed runtime save
 * still lands the session and says the model was not kept.
 */
export function useSessionSameSetup() {
  const queryClient = useQueryClient();
  const createSession = useCreateSession();
  const createAsync = createSession.mutateAsync;
  const mutation = useMutation({
    mutationFn: async (source: SessionPayload): Promise<SessionPayload> => {
      const created = await createAsync(sessionSameSetupCreateRequest(source));
      const runtime = sessionSameSetupRuntime(source, created.runtime.selection_revision);
      if (!runtime) return created;
      const workspaceId = requireWorkspace(created.workspace_id ?? "");
      try {
        const updated = await setSessionRuntime(workspaceId, created.id, runtime);
        queryClient.setQueryData(sessionKeys.detail(workspaceId, updated.id), updated);
        void invalidateWorkspaceSessionCatalog(queryClient, workspaceId);
        return updated;
      } catch (error) {
        toast.error(SESSION_SAME_SETUP_RUNTIME_FAILED, {
          description: error instanceof Error ? error.message : undefined,
        });
        return created;
      }
    },
  });
  const run = mutation.mutateAsync;
  // The pending flag of the last render lags a second click; the ref does not.
  const inFlight = useRef(false);
  return {
    /**
     * Starts one new session from `source`; a second request waits for the first. The landing
     * runs on the promise, not on per-call callbacks, so it still lands after the host unmounts.
     */
    start: (source: SessionPayload, land: (child: SessionPayload) => void) => {
      if (inFlight.current) return;
      inFlight.current = true;
      run(source)
        .then(land, (error: unknown) => {
          toast.error(error instanceof Error ? error.message : SESSION_SAME_SETUP_FAILED);
        })
        .finally(() => {
          inFlight.current = false;
        });
    },
    isPending: mutation.isPending,
  };
}

const listeners = new Map<string, () => void>();

/**
 * The palette's "New session with same setup" acts on the focused session window. The palette names
 * the session; only the focused window that shows it listens, so one request starts one session.
 */
export function requestSessionSameSetup(sessionId: string): void {
  listeners.get(sessionId)?.();
}

/** The focused window offers the verb for this session: the palette lists it only then. */
export function hasSessionSameSetupListener(sessionId: string): boolean {
  return listeners.has(sessionId);
}

/**
 * Subscribes the focused window's handler for its session; returns the unsubscribe. One handler per
 * session: a later subscriber replaces an earlier one, so a remount never starts two sessions.
 */
export function subscribeSessionSameSetup(sessionId: string, listener: () => void): () => void {
  listeners.set(sessionId, listener);
  return () => {
    if (listeners.get(sessionId) === listener) listeners.delete(sessionId);
  };
}
