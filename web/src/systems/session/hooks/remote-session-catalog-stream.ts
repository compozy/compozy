import type { QueryClient } from "@tanstack/react-query";

import { computerApiPath } from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";
import { invalidateAgentInstances, type AgentInstanceWirePayload } from "@/systems/agent";

import { sessionKeys } from "../lib/query-keys";
import { isLiveQuestionRead } from "../lib/session-catalog-change-scope";
import { sessionCatalogStreamURL } from "../lib/session-catalog-stream-coverage";
import {
  AGENT_INSTANCE_UPDATED_EVENT,
  createCatalogStreamLiveness,
  instanceCatalogChange,
  parseNamedEvent,
  parseSessionCatalogEvent,
  parseSessionMessageEvent,
  SESSION_ATTENTION_CHANGED_EVENT,
  SESSION_CATALOG_CHANGED_EVENT,
  SESSION_MESSAGE_EVENT,
  type SessionCatalogEventSourceFactory,
} from "../lib/session-catalog-stream-events";
import { addSessionMessage } from "../lib/session-messages-options";
import { trackRemoteCatalogSource } from "../lib/session-remote-catalog-live";
import type { SessionAttentionEventPayload, SessionCatalogEventPayload } from "../types";
import { createCatalogReconciler } from "./session-catalog-reconciliation";

/** Shortest gap between two catalog reads of one linked computer (US-015 EC-2). */
const REMOTE_CATALOG_WAKE_MS = 1_000;
/** A running turn reports each tool call, and none of them changes the state of its session. */
const REMOTE_CATALOG_ACTIVITY_WAKE_MS = 5_000;

/** The stream of one linked computer. It covers every workspace and profile, as its reads do. */
function remoteSessionCatalogStreamPath(computerId: ComputerId): string {
  return computerApiPath(computerId, sessionCatalogStreamURL({ all_profiles: true }));
}

/** Runs each named task one time at the end of a window, however often it is asked for. */
function createJoinedTasks(windowMs: number) {
  const pending = new Map<string, () => void>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  return {
    wake(name: string, task: () => void) {
      pending.set(name, task);
      timer ??= setTimeout(() => {
        timer = undefined;
        const tasks = [...pending.values()];
        pending.clear();
        for (const run of tasks) run();
      }, windowMs);
    },
    close() {
      if (timer !== undefined) clearTimeout(timer);
      timer = undefined;
      pending.clear();
    },
  };
}

/**
 * Opens the catalog stream of one linked computer. Every event is only a wake: it names no state,
 * and it reaches only the queries of this computer. Attention toasts and operator notices stay
 * with the computer that owns the session.
 */
export function openRemoteSessionCatalogStream(
  queryClient: QueryClient,
  computerId: ComputerId,
  eventSourceFactory: SessionCatalogEventSourceFactory
): () => void {
  const keys = sessionKeys.forComputer(computerId);
  const source = eventSourceFactory(remoteSessionCatalogStreamPath(computerId));
  const tracked = trackRemoteCatalogSource(computerId);
  const catalog = createCatalogReconciler(queryClient, {
    computerId,
    windowMs: REMOTE_CATALOG_WAKE_MS,
  });
  const activity = createJoinedTasks(REMOTE_CATALOG_ACTIVITY_WAKE_MS);
  const related = createJoinedTasks(REMOTE_CATALOG_WAKE_MS);

  const wakeLabels = () =>
    related.wake("labels", () => {
      void queryClient.invalidateQueries(
        { queryKey: keys.labelCatalogs() },
        { cancelRefetch: false }
      );
    });
  const wakeLayouts = () =>
    related.wake("layouts", () => {
      void queryClient.invalidateQueries(
        { queryKey: keys.workspaceLayouts() },
        { cancelRefetch: false }
      );
    });
  const wakeInstances = () =>
    related.wake("instances", () => void invalidateAgentInstances(queryClient, computerId));
  const wakeMessages = () =>
    related.wake("messages", () => {
      void queryClient.invalidateQueries({ queryKey: keys.messages() }, { cancelRefetch: false });
    });
  const liveness = createCatalogStreamLiveness(status => {
    if (status === "live") {
      tracked.opened();
      return;
    }
    if (!tracked.closed()) return;
    // The read now covers the grace time, and it starts the poll of each query again.
    catalog.wake();
    wakeLabels();
    wakeMessages();
  });

  const handleOpen: EventListener = () => {
    liveness.live();
    // A change during the lost time can fall outside the replay window.
    catalog.wake();
    wakeLabels();
    wakeLayouts();
    wakeInstances();
    wakeMessages();
    void queryClient.invalidateQueries({
      predicate: ({ queryKey }) => isLiveQuestionRead(queryKey, keys),
    });
  };
  const wakeCatalog = (payload: SessionCatalogEventPayload) => {
    if (payload.activity_only !== true) {
      catalog.wake(payload.workspace_id, payload);
      return;
    }
    // The joined wake keeps only the last session of each profile.
    catalog.note(payload);
    activity.wake(JSON.stringify([payload.workspace_id, payload.profile_name]), () =>
      catalog.wake(payload.workspace_id, payload)
    );
  };
  const handleCatalogChange: EventListener = event => {
    const payload = parseSessionCatalogEvent(event);
    if (payload === undefined) return;
    liveness.live();
    if (payload === "history_cleanup") return;
    if (payload === "workspace_layout") {
      wakeLayouts();
      return;
    }
    if ("labelCatalog" in payload) {
      wakeLabels();
      catalog.wake(undefined, {
        workspace_id: "",
        profile_name: payload.profile_name?.trim(),
        kind: "label_catalog",
      });
      return;
    }
    wakeCatalog(payload);
  };
  const handleAttentionEdge: EventListener = event => {
    const payload = parseNamedEvent<SessionAttentionEventPayload>(event, ["session_id"]);
    if (typeof payload?.workspace_id !== "string") return;
    liveness.live();
    catalog.wake(payload.workspace_id, payload);
  };
  const handleInstanceUpdate: EventListener = event => {
    liveness.live();
    wakeInstances();
    const payload = parseNamedEvent<AgentInstanceWirePayload>(event, ["id"]);
    catalog.wake(payload?.workspace_id || undefined, instanceCatalogChange(payload));
  };
  const handleSessionMessage: EventListener = event => {
    const message = parseSessionMessageEvent(event);
    if (!message) return;
    liveness.live();
    addSessionMessage(queryClient, message, computerId);
  };
  // A name that is not in this list reaches no listener.
  const listeners: ReadonlyArray<readonly [string, EventListener]> = [
    ["open", handleOpen],
    ["error", liveness.lost],
    [SESSION_CATALOG_CHANGED_EVENT, handleCatalogChange],
    [SESSION_ATTENTION_CHANGED_EVENT, handleAttentionEdge],
    [AGENT_INSTANCE_UPDATED_EVENT, handleInstanceUpdate],
    [SESSION_MESSAGE_EVENT, handleSessionMessage],
  ];
  for (const [type, listener] of listeners) source.addEventListener(type, listener);

  return () => {
    for (const [type, listener] of listeners) source.removeEventListener(type, listener);
    source.close();
    liveness.close();
    catalog.close();
    activity.close();
    related.close();
    if (!tracked.closed()) return;
    // A query asks for its poll again only when it changes, so mark each one without a read.
    for (const queryKey of [keys.lists(), keys.labelCatalogs(), keys.messages()]) {
      void queryClient.invalidateQueries({ queryKey, refetchType: "none" });
    }
  };
}

/** The open streams, one for each computer. A change of one computer leaves the others open. */
export function createRemoteSessionCatalogStreams(open: (computerId: ComputerId) => () => void) {
  const streams = new Map<ComputerId, () => void>();
  return {
    sync(computerIds: readonly ComputerId[]) {
      const wanted = new Set(computerIds);
      for (const [computerId, close] of streams) {
        if (wanted.has(computerId)) continue;
        streams.delete(computerId);
        close();
      }
      for (const computerId of wanted) {
        if (streams.has(computerId)) continue;
        try {
          streams.set(computerId, open(computerId));
        } catch {
          // Without a stream the reads of this computer keep their poll.
        }
      }
    },
    close() {
      for (const close of streams.values()) close();
      streams.clear();
    },
  };
}
