import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useStore, useSelector } from "@xstate/store-react";
import { useEffect, useRef } from "react";
import { useQuery, useQueryClient, type QueryClient, type QueryKey } from "@tanstack/react-query";

import {
  applyAgentInstanceUpdate,
  invalidateAgentInstanceReads,
  invalidateAgentInstances,
  type AgentInstanceWirePayload,
} from "@/systems/agent";

import { createStreamEventSource } from "@/lib/ticketed-event-source";

import { useProfileReadScope, useProfileReadScopeParams } from "@/systems/profiles";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

import { sessionKeys } from "../lib/query-keys";
import { createCredentialRequestReconciler } from "../lib/session-credential-reconciler";
import {
  sessionCatalogStreamStatusOptions,
  sessionCatalogStreamURL,
} from "../lib/session-catalog-stream-coverage";
import { invalidateSessionMonitorsQueries } from "../lib/session-query-invalidation";
import { isSessionSidesQuery } from "../lib/session-side-query-options";
import { createSideChatReconciler } from "../lib/session-side-reconciler";
import {
  createCatalogReconciler,
  createSessionReadReconciler,
} from "./session-catalog-reconciliation";
import type {
  MCPAuthGrantRejectedEventPayload,
  OperatorNotificationEventPayload,
  SessionAttentionEventPayload,
  SessionCatalogEventPayload,
  SessionPayload,
} from "../types";
import {
  sessionCatalogStreamsLogic,
  type SessionCatalogStreamStatus,
} from "./session-catalog-streams-store";

// Covers multiple transport backoff attempts without introducing another read.
const SESSION_CATALOG_DISCONNECT_GRACE_MS = 10_000;

const SESSION_CATALOG_CHANGED_EVENT = "session_catalog_changed";
const AGENT_INSTANCE_UPDATED_EVENT = "agent_instance.updated";
/** Transition edges — ephemeral delivery signals, never a state patch. */
const SESSION_ATTENTION_CHANGED_EVENT = "session_attention_changed";
/** Sanitized agent-sent notifications riding the same stream. */
const OPERATOR_NOTIFICATION_EVENT = "operator_notification";
/** A provider ended an MCP sign-in: no session, never replayed (the bell keeps it). */
const MCP_AUTH_GRANT_REJECTED_EVENT = "mcp_auth_grant_rejected";
/** A side chat of `session_id` was created, changed, closed or deleted (`_dx.md`). */
const SESSION_SIDE_CHANGED_EVENT = "session_side_changed";

interface SessionSideChangedPayload {
  session_id: string;
  workspace_id: string;
  side_session_id: string;
}

export interface SessionCatalogEventSource {
  addEventListener: (type: string, listener: EventListenerOrEventListenerObject) => void;
  removeEventListener: (type: string, listener: EventListenerOrEventListenerObject) => void;
  close: () => void;
}

export type SessionCatalogEventSourceFactory = (url: string) => SessionCatalogEventSource;

interface UseSessionCatalogStreamsOptions extends SessionCatalogStreamHandlers {
  enabled?: boolean;
  eventSourceFactory?: SessionCatalogEventSourceFactory;
}

export type { SessionCatalogStreamStatus } from "./session-catalog-streams-store";

function defaultEventSourceFactory(url: string): SessionCatalogEventSource {
  return createStreamEventSource(url, { transport: "websocket", resumeWithLastEventId: true });
}

function parseSessionCatalogEvent(
  event: Event
):
  | SessionCatalogEventPayload
  | "workspace_layout"
  | "history_cleanup"
  | { labelCatalog: true; profile_name?: string }
  | undefined {
  if (!(event instanceof MessageEvent) || typeof event.data !== "string") return undefined;
  try {
    const payload = JSON.parse(event.data) as Partial<SessionCatalogEventPayload> & {
      kind?: string;
      profile_name?: string;
    };
    if (payload.kind === "workspace_layout" || payload.kind === "history_cleanup")
      return payload.kind;
    if (payload.kind === "label_catalog") {
      return {
        labelCatalog: true,
        profile_name: typeof payload.profile_name === "string" ? payload.profile_name : undefined,
      };
    }
    // A folder or manual-order change names its workspace but no session.
    if (payload.kind === "layout") {
      return typeof payload.workspace_id === "string" && payload.workspace_id.trim() !== ""
        ? (payload as SessionCatalogEventPayload)
        : undefined;
    }
    if (
      (payload.kind !== "upserted" && payload.kind !== "deleted") ||
      typeof payload.workspace_id !== "string" ||
      typeof payload.session_id !== "string" ||
      payload.session_id.trim() === ""
    ) {
      return undefined;
    }
    return payload as SessionCatalogEventPayload;
  } catch {
    return undefined;
  }
}

function parseNamedEvent<T extends object>(
  event: Event,
  required: readonly (keyof T & string)[]
): T | undefined {
  if (!(event instanceof MessageEvent) || typeof event.data !== "string") return undefined;
  try {
    const payload = JSON.parse(event.data) as Record<string, unknown>;
    for (const key of required) {
      const value = payload[key];
      if (typeof value !== "string" || value.trim() === "") return undefined;
    }
    return payload as T;
  } catch {
    return undefined;
  }
}

export interface SessionCatalogStreamHandlers {
  onAttentionEdge?: (edge: SessionAttentionEventPayload) => void;
  onOperatorNotification?: (notification: OperatorNotificationEventPayload) => void;
  onMCPAuthGrantRejected?: (notice: MCPAuthGrantRejectedEventPayload) => void;
}

/** Trailing window for a parent's cold subagent list re-read. */
export const SUBAGENT_LIST_WAKE_MS = 1_000;

/**
 * Every subagent transition upserts its parent (`_spec.md` §Catalog liveness).
 * A burst of upserts for one parent collapses into one trailing re-read of its
 * cold list (chip preview or an inspector without a live roster); a parent
 * whose session stream is open reads its roster instead, so this stays idle.
 */
function createSubagentListReconciler(queryClient: QueryClient) {
  const timers = new Map<string, ReturnType<typeof setTimeout>>();
  return {
    wake(workspaceId: string, sessionId: string) {
      const queryKey = sessionKeys.subagents(workspaceId, sessionId);
      const id = JSON.stringify(queryKey);
      if (timers.has(id)) return;
      timers.set(
        id,
        setTimeout(() => {
          timers.delete(id);
          void queryClient.invalidateQueries({ queryKey }, { cancelRefetch: false });
        }, SUBAGENT_LIST_WAKE_MS)
      );
    },
    close() {
      for (const timer of timers.values()) clearTimeout(timer);
      timers.clear();
    },
  };
}

function isLocalSessionsKey(key: QueryKey): boolean {
  return (
    key.length >= sessionKeys.all.length &&
    sessionKeys.all.every((segment, index) => key[index] === segment)
  );
}

function isSessionMonitorsQuery(query: { queryKey: QueryKey }): boolean {
  const key = query.queryKey;
  return isLocalSessionsKey(key) && key.at(-1) === "monitors" && key.includes("detail");
}

function isSessionProcessesQuery(query: { queryKey: QueryKey }): boolean {
  const key = query.queryKey;
  const base = sessionKeys.all.length;
  return (
    isLocalSessionsKey(key) &&
    ((key[base + 2] === "detail" && key[base + 4] === "processes") ||
      key[base] === sessionKeys.processesLeftRunning()[base])
  );
}

function openSessionCatalogStream(
  queryClient: QueryClient,
  eventSourceFactory: SessionCatalogEventSourceFactory,
  onStatusChange: (status: Exclude<SessionCatalogStreamStatus, "disabled">) => void,
  handlers: SessionCatalogStreamHandlers,
  url: string
): () => void {
  const reconciler = createCatalogReconciler(queryClient);
  const subagentLists = createSubagentListReconciler(queryClient);
  const sideChats = createSideChatReconciler(queryClient);
  const sessionReads = createSessionReadReconciler(queryClient);
  const credentialRequests = createCredentialRequestReconciler(queryClient);
  let staleTimer: ReturnType<typeof setTimeout> | undefined;
  const clearStaleTimer = () => {
    if (staleTimer !== undefined) clearTimeout(staleTimer);
    staleTimer = undefined;
  };
  const markLive = () => {
    clearStaleTimer();
    onStatusChange("live");
  };
  const handleStreamError = () => {
    if (staleTimer !== undefined) return;
    staleTimer = setTimeout(() => {
      staleTimer = undefined;
      onStatusChange("stale");
    }, SESSION_CATALOG_DISCONNECT_GRACE_MS);
  };
  const reconcileWorkspaces: EventListener = () => {
    markLive();
    reconciler.wake();
    sessionReads.reconnect();
    credentialRequests.wake();
    // Monitor changes missed while disconnected can fall outside the replay
    // window, so an open monitor popover re-reads on every (re)connect.
    void queryClient.invalidateQueries({ predicate: isSessionMonitorsQuery });
    // A process list is a scan, so every (re)connect rereads an open processes view too.
    void queryClient.invalidateQueries({ predicate: isSessionProcessesQuery });
    // So can a workspace_layout change: project folders reread on every (re)connect.
    void queryClient.invalidateQueries({ queryKey: sessionKeys.workspaceLayouts() });
    // Label definitions and archived pages reread on reconnect so stale catalogs recover.
    void queryClient.invalidateQueries({ queryKey: sessionKeys.labelCatalogs() });
    // A cleanup's progress and its end can fall outside the replay window too.
    void queryClient.invalidateQueries({ queryKey: sessionKeys.historyCleanup() });
    // So can a side chat change: every side list rereads.
    void queryClient.invalidateQueries({
      predicate: query => isSessionSidesQuery(query.queryKey),
    });
    // A location-change event can fall outside the bounded replay window.
    const base = sessionKeys.all.length;
    const files = {
      predicate: ({ queryKey: key }: { queryKey: QueryKey }) =>
        isLocalSessionsKey(key) &&
        key[base] === "workspace" &&
        key[base + 2] === "detail" &&
        key[base + 4] === "files",
    };
    void queryClient.cancelQueries(files).then(() => queryClient.invalidateQueries(files));
  };
  const handleCatalogChange: EventListener = event => {
    const payload = parseSessionCatalogEvent(event);
    if (payload === "workspace_layout") {
      // Project folders changed (issue #1044): no session moved, the layout rereads.
      markLive();
      void queryClient.invalidateQueries({ queryKey: sessionKeys.workspaceLayouts() });
      return;
    }
    if (payload === "history_cleanup") {
      // A cleanup run moved on; each session it deleted arrives as its own `deleted` event.
      markLive();
      void queryClient.invalidateQueries({ queryKey: sessionKeys.historyCleanup() });
      return;
    }
    if (payload && typeof payload === "object" && "labelCatalog" in payload) {
      // Profile-scoped label definition wake (`_spec.md` §Mutation and lifetime protocol):
      // replace any in-flight catalog read so consecutive revisions never coalesce onto stale data.
      markLive();
      const profile = payload.profile_name?.trim();
      void queryClient.invalidateQueries({
        queryKey: profile
          ? sessionKeys.labelCatalogForProfile(profile)
          : sessionKeys.labelCatalogs(),
      });
      reconciler.wake(undefined, {
        workspace_id: "",
        profile_name: profile,
        kind: "label_catalog",
      });
      return;
    }
    if (!payload) return;
    markLive();
    reconciler.wake(payload.workspace_id, payload);
    if (payload.kind === "layout") {
      const ids = new Set<string>();
      const base = sessionKeys.all.length;
      for (const query of queryClient.getQueryCache().findAll({ queryKey: sessionKeys.all })) {
        const key = query.queryKey;
        const data = query.state.data as SessionPayload | undefined;
        if (
          key[base] === "workspace" &&
          key[base + 1] === payload.workspace_id &&
          key[base + 2] === "detail" &&
          key.length === base + 4
        )
          ids.add(key[base + 3] as string);
        if (key[base] === "by-id" && data?.workspace_id === payload.workspace_id)
          ids.add(key[base + 1] as string);
      }
      for (const id of ids) sessionReads.wake(id, { ...payload, session_id: id });
      return;
    }
    sessionReads.wake(payload.session_id, payload);
    subagentLists.wake(payload.workspace_id, payload.session_id);
    credentialRequests.wake();
    // Only an open monitor popover observes this small read; elsewhere it is just
    // marked stale. An in-flight read may predate the change, so it is replaced.
    void invalidateSessionMonitorsQueries(queryClient, payload.workspace_id, payload.session_id);
    // sessionReads also reconciles process lists, including wakes during an older scan.
  };
  const handleInstanceUpdate: EventListener = event => {
    markLive();
    const payload = parseNamedEvent<AgentInstanceWirePayload>(event, ["id", "agent_name", "state"]);
    if (payload) {
      applyAgentInstanceUpdate(queryClient, payload);
      invalidateAgentInstanceReads(queryClient, payload.id);
      if (payload.workspace_id) reconciler.wake(payload.workspace_id);
      else reconciler.wake();
    } else {
      void invalidateAgentInstances(queryClient);
      reconciler.wake();
    }
  };
  const handleAttentionEdge: EventListener = event => {
    const payload = parseNamedEvent<SessionAttentionEventPayload>(event, [
      "session_id",
      "workspace_id",
      "from",
      "to",
      "class",
      "at",
    ]);
    if (!payload) return;
    markLive();
    reconciler.wake(payload.workspace_id, payload);
    sessionReads.wake(payload.session_id);
    handlers.onAttentionEdge?.(payload);
  };
  const handleOperatorNotification: EventListener = event => {
    const payload = parseNamedEvent<OperatorNotificationEventPayload>(event, [
      "notification_id",
      "session_id",
      "workspace_id",
      "title",
      "at",
    ]);
    if (!payload) return;
    markLive();
    handlers.onOperatorNotification?.(payload);
  };
  const handleMCPAuthGrantRejected: EventListener = event => {
    const payload = parseNamedEvent<MCPAuthGrantRejectedEventPayload>(event, [
      "occurrence_id",
      "title",
      "at",
    ]);
    if (!payload || typeof payload.mcp_auth?.target?.server_name !== "string") return;
    markLive();
    handlers.onMCPAuthGrantRejected?.(payload);
  };
  const handleSideChange: EventListener = event => {
    const payload = parseNamedEvent<SessionSideChangedPayload>(event, [
      "session_id",
      "side_session_id",
    ]);
    // A User-scope side carries an empty workspace id: its reads use the User selector.
    if (!payload || typeof payload.workspace_id !== "string") return;
    markLive();
    const sideWorkspaceId = payload.workspace_id.trim() || USER_SCOPE_SELECTOR;
    // Every window showing the parent rereads the same list (US-006); the side's own read follows.
    sideChats.changed({
      workspaceId: sideWorkspaceId,
      parentId: payload.session_id,
      sideId: payload.side_session_id,
    });
  };
  const listeners: Array<[string, EventListener]> = [
    ["open", reconcileWorkspaces],
    ["error", handleStreamError],
    [SESSION_CATALOG_CHANGED_EVENT, handleCatalogChange],
    [SESSION_ATTENTION_CHANGED_EVENT, handleAttentionEdge],
    [OPERATOR_NOTIFICATION_EVENT, handleOperatorNotification],
    [MCP_AUTH_GRANT_REJECTED_EVENT, handleMCPAuthGrantRejected],
    [SESSION_SIDE_CHANGED_EVENT, handleSideChange],
    [AGENT_INSTANCE_UPDATED_EVENT, handleInstanceUpdate],
  ];
  const source = eventSourceFactory(url);
  const detach = () => {
    clearStaleTimer();
    reconciler.close();
    subagentLists.close();
    sideChats.close();
    sessionReads.close();
    credentialRequests.close();
    for (const [type, listener] of listeners) source.removeEventListener(type, listener);
  };
  handleStreamError();
  try {
    for (const [type, listener] of listeners) source.addEventListener(type, listener);
  } catch (error) {
    detach();
    source.close();
    throw error;
  }

  return () => {
    detach();
    source.close();
  };
}

export function useSessionCatalogStreams({
  enabled = true,
  eventSourceFactory,
  onAttentionEdge,
  onOperatorNotification,
  onMCPAuthGrantRejected,
}: UseSessionCatalogStreamsOptions = {}) {
  const queryClient = useQueryClient();
  // Handlers ride a ref so a re-rendering consumer never reopens the stream.
  // Committed in an effect, not during render: a discarded render must not
  // point the live stream at a handler that never reached the screen.
  const handlersRef = useRef<SessionCatalogStreamHandlers>({});
  useEffect(() => {
    handlersRef.current = { onAttentionEdge, onOperatorNotification, onMCPAuthGrantRejected };
  });
  const canConnect =
    enabled &&
    typeof window !== "undefined" &&
    (eventSourceFactory !== undefined || typeof WebSocket !== "undefined");
  const store = useStore(sessionCatalogStreamsLogic);
  const status = useSelector(store, snapshot => snapshot.context.status);
  // The URL carries the profile scope, so it doubles as the reconnect identity:
  // a switch changes the string, which bumps the store's generation, fences every
  // frame still in flight from the old socket, and closes it before the new one
  // opens — leaving a profile's scope stops its stream writes (US-010.EC-2).
  const streamUrl = sessionCatalogStreamURL(useProfileReadScope().params);

  useEffect(() => {
    if (!canConnect) {
      store.trigger.connectionDisabled();
      return undefined;
    }

    // The covered polls read this scope's status from the query cache. Each socket
    // writes only its own URL's entry, so a closing socket never marks the new scope live.
    const statusKey = sessionCatalogStreamStatusOptions(streamUrl).queryKey;
    store.trigger.connectionRequested({
      connect: onStatusChange => {
        const close = openSessionCatalogStream(
          queryClient,
          eventSourceFactory ?? defaultEventSourceFactory,
          status => {
            onStatusChange(status);
            queryClient.setQueryData(statusKey, status);
          },
          {
            onAttentionEdge: edge => handlersRef.current.onAttentionEdge?.(edge),
            onOperatorNotification: notification =>
              handlersRef.current.onOperatorNotification?.(notification),
            onMCPAuthGrantRejected: notice => handlersRef.current.onMCPAuthGrantRejected?.(notice),
          },
          streamUrl
        );
        return () => {
          close();
          queryClient.setQueryData(statusKey, "disabled");
        };
      },
    });
    return () => store.trigger.connectionDisabled();
  }, [canConnect, eventSourceFactory, queryClient, store, streamUrl]);

  return status;
}

/**
 * Whether the catalog stream is live and carries `ownerProfile`'s sessions. The stream
 * follows the operator's profile read scope and spans every workspace, so a covered read
 * of a session in that scope needs no fast poll. A session of another profile, an unknown
 * owner, or a connecting, stale or disabled stream leaves the read on its fallback poll.
 */
export function useSessionCatalogStreamLive(ownerProfile: string | undefined): boolean {
  const computerId = useCurrentComputerId();
  const params = useProfileReadScopeParams();
  const { data } = useQuery(sessionCatalogStreamStatusOptions(sessionCatalogStreamURL(params)));
  if (isRemoteComputerId(computerId) || data !== "live" || !ownerProfile) return false;
  return "all_profiles" in params || params.profile === ownerProfile;
}
