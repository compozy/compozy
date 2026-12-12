import {
  hashKey,
  QueryClientContext,
  type QueryCache,
  type QueryCacheNotifyEvent,
} from "@tanstack/react-query";
import { use, useMemo, useSyncExternalStore } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { LOCAL_COMPUTER_ID, normalizeComputerId } from "@/lib/computer-scope";
import { useCurrentProfileName } from "@/systems/profiles";
// The session barrel reaches this system through the window.
import { useSession } from "@/systems/session/hooks/use-sessions";
import { sessionScopedDetailOptions } from "@/systems/session/lib/query-options";
import type { SessionPayload } from "@/systems/session/types";

import {
  panelBoundSession,
  transientSessionReadError,
  type PanelBoundSession,
} from "../lib/panel-bound-session";
import { usePanelBlockHost } from "./use-panel-block-host";

function revokesBinding(event: QueryCacheNotifyEvent) {
  if (event.type !== "updated") return event.type === "removed";
  const { action } = event;
  return (
    action.type === "setState" ||
    (action.type === "error" && !transientSessionReadError(action.error))
  );
}

/**
 * The shared cache can keep the same data through a refusal and a later outage.
 * Only a completed detail request while this binding is mounted grants access.
 * A manual patch can update an existing grant but cannot create one.
 */
function observeBinding(
  cache: QueryCache | undefined,
  hash: string | undefined,
  matches: (session: SessionPayload) => boolean
) {
  let verified: SessionPayload | undefined;
  return {
    snapshot: () => verified,
    subscribe(notify: () => void) {
      if (!cache || !hash) return () => undefined;
      const unsubscribe = cache.subscribe(event => {
        if (event.query.queryHash !== hash) return;
        if (event.type === "updated" && event.action.type === "success") {
          const data = cache.get<SessionPayload>(hash)?.state.data;
          const authorized =
            !event.action.manual || (verified && verified.profile_id === data?.profile_id);
          verified = data && authorized && matches(data) ? data : undefined;
        } else if (revokesBinding(event)) {
          verified = undefined;
        } else return;
        notify();
      });
      return () => {
        unsubscribe();
        verified = undefined;
      };
    },
  };
}

export function useVerifiedPanelSession(
  hash: string | undefined,
  workspaceId: string | undefined,
  sessionId: string,
  profile: string | undefined
) {
  const cache = use(QueryClientContext)?.getQueryCache();
  const observer = useMemo(
    () =>
      observeBinding(
        cache,
        hash,
        session =>
          session.id === sessionId &&
          session.workspace_id === workspaceId &&
          session.profile_name === profile &&
          normalizeComputerId(session.computerId) === LOCAL_COMPUTER_ID
      ),
    [cache, hash, sessionId, workspaceId, profile]
  );
  return useSyncExternalStore(observer.subscribe, observer.snapshot);
}

/** Rows share the session read model. Only local Swarm bindings can retain a verified read. */
export function usePanelBoundSession(
  sessionId: string,
  workspaceId: string | undefined
): PanelBoundSession {
  const read = useSession(sessionId);
  const { swarmId } = usePanelBlockHost();
  const computer = useCurrentComputerId();
  const profile = useCurrentProfileName();
  const hash =
    swarmId && read.isEnabled && computer === LOCAL_COMPUTER_ID
      ? hashKey(sessionScopedDetailOptions(sessionId, { profile }).queryKey)
      : undefined;
  const verified = useVerifiedPanelSession(hash, workspaceId, sessionId, profile);
  return panelBoundSession(
    read,
    workspaceId,
    sessionId,
    read.isFetchedAfterMount ? verified : undefined
  );
}
