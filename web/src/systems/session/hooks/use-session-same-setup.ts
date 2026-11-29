import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { setSessionRuntime } from "../adapters/session-api";
import { sessionKeys } from "../lib/query-keys";
import { invalidateWorkspaceSessionCatalog } from "../lib/session-query-invalidation";
import { sessionSameSetupCreateRequest, sessionSameSetupRuntime } from "../lib/session-same-setup";
import type { SessionPayload } from "../types";
import { requireWorkspace } from "./session-action-workspace";
import { useCreateSession } from "./use-session-actions";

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
  const run = mutation.mutate;
  return {
    /** Starts one new session from `source`; a second request waits for the first. */
    start: (source: SessionPayload, land: (child: SessionPayload) => void) => {
      if (mutation.isPending) return;
      run(source, {
        onSuccess: land,
        onError: error => {
          toast.error(error instanceof Error ? error.message : "Couldn't start the new session.");
        },
      });
    },
    isPending: mutation.isPending,
  };
}

const listeners = new Map<string, Set<() => void>>();

/**
 * The palette's "New session with same setup" acts on the focused session window. The palette names
 * the session; only the focused window that shows it listens, so one request starts one session.
 */
export function requestSessionSameSetup(sessionId: string): void {
  for (const listener of listeners.get(sessionId) ?? []) listener();
}

/** Subscribes one window's handler for its session; returns the unsubscribe. */
export function subscribeSessionSameSetup(sessionId: string, listener: () => void): () => void {
  const set = listeners.get(sessionId) ?? new Set<() => void>();
  set.add(listener);
  listeners.set(sessionId, set);
  return () => {
    set.delete(listener);
    if (set.size === 0) listeners.delete(sessionId);
  };
}
