import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";
import { toast } from "@compozy/ui";

import { fetchSession, setSessionRuntime } from "../adapters/session-api";
import { sessionKeys } from "../lib/query-keys";
import { sessionFolderId } from "../lib/session-folders";
import { invalidateWorkspaceSessionCatalog } from "../lib/session-query-invalidation";
import { sessionSameSetupCreateRequest, sessionSameSetupRuntime } from "../lib/session-same-setup";
import type { SessionPayload } from "../types";
import { requireWorkspace } from "./session-action-workspace";
import { useCreateSession } from "./use-session-actions";

/** Shown when the session starts but its model could not be kept. */
export const sessionSameSetupRuntimeFailed =
  m.session_actions_the_new_session_started_but_it_uses_the;

/**
 * The folder holding the source now. A window's cached detail can be older than a folder move, so
 * the action reads the session again: a read without `folder_id` is the workspace root (the daemon
 * fails the read when it cannot tell). A failed read keeps the folder the payload carries.
 */
async function currentFolderId(source: SessionPayload): Promise<string | null> {
  try {
    return sessionFolderId(
      await fetchSession(requireWorkspace(source.workspace_id ?? "", getLocale()), source.id)
    );
  } catch {
    return sessionFolderId(source);
  }
}

/**
 * "New session with same setup": creates a new, empty session through the regular create path,
 * saves the source's runtime as its next-prompt runtime, then hands it to `land`. The runtime save
 * is the existing follow-up call: the create request has no runtime fields. A failed runtime save
 * still lands the session and says the model was not kept.
 */
export function useSessionSameSetup() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const createSession = useCreateSession();
  const createAsync = createSession.mutateAsync;
  const mutation = useMutation({
    mutationFn: async (source: SessionPayload): Promise<SessionPayload> => {
      const folderId = await currentFolderId(source);
      const created = await createAsync(sessionSameSetupCreateRequest(source, folderId));
      const runtime = sessionSameSetupRuntime(source, created.runtime.selection_revision);
      if (!runtime) return created;
      const workspaceId = requireWorkspace(created.workspace_id ?? "", locale);
      try {
        const updated = await setSessionRuntime(workspaceId, created.id, runtime);
        queryClient.setQueryData(sessionKeys.detail(workspaceId, updated.id), updated);
        void invalidateWorkspaceSessionCatalog(queryClient, workspaceId);
        return updated;
      } catch (error) {
        toast.error(sessionSameSetupRuntimeFailed({}, { locale }), {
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
        .then(land)
        .catch((error: unknown) => {
          toast.error(
            error instanceof Error
              ? error.message
              : m.session_actions_couldnt_start_the_new_session({}, { locale })
          );
        })
        .finally(() => {
          inFlight.current = false;
        });
    },
    isPending: mutation.isPending,
  };
}
