import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useEffect, useEffectEvent, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";
import { isAccountSignInCloseCode, reportAccountGateSignal } from "@/lib/account-gate-signal";

import {
  buildWindowManagerStreamUrl,
  fetchWindowManagerSnapshot,
} from "../adapters/window-manager-api";
import {
  dispatchWindowManagerClientCommand,
  writeWindowManagerClientCommandFrame,
  type WindowManagerClientCommandExecutor,
} from "../lib/window-manager-client-command-frames";
import { parseWindowManagerStreamFrame } from "../lib/window-manager-stream-schema";
import {
  browserWindowManagerSocket,
  type WindowManagerSocket,
  type WindowManagerSocketFactory,
} from "../lib/window-manager-stream-socket";
import { reconcileWindowManagerSnapshot, windowManagerKeys } from "../lib/window-manager-query";
import type {
  LayoutRevision,
  WindowManagerAttachedClientView,
  WindowManagerClientView,
  WindowManagerConnectionStatus,
  WindowManagerErrorPayload,
  WindowManagerEvent,
  WindowManagerSnapshot,
} from "../lib/window-manager-types";
import type { WindowManagerBinding } from "@/systems/os/stores/window-manager-store";
import {
  createStreamLiveness,
  windowManagerReconnectDelay,
} from "./window-manager-stream-liveness";
import { windowManagerStreamLogic } from "./window-manager-stream-store";
import { createWindowManagerEventRefresh } from "./window-manager-event-refresh";
import { workspaceKeys } from "@/systems/workspace";
import {
  serializeWindowManagerClientContext,
  type WindowManagerClientContextInput,
} from "../lib/desktop-chrome-client-context";

export {
  WINDOW_MANAGER_HEARTBEAT_INTERVAL_MS,
  WINDOW_MANAGER_STREAM_STALL_MS,
  windowManagerReconnectDelay,
} from "./window-manager-stream-liveness";

export interface UseWindowManagerStreamOptions {
  workspaceId: string | null;
  /** The profile whose desks this stream carries; a switch reconnects (US-026). */
  profileId: string | null;
  clientId: string | null;
  registrationEpoch: number;
  currentClient: WindowManagerClientView | null;
  clientContext?: WindowManagerClientContextInput;
  enabled: boolean;
  afterRevision: LayoutRevision;
  socketFactory?: WindowManagerSocketFactory;
  onStatusChange: (status: WindowManagerConnectionStatus) => void;
  onSnapshot: (snapshot: WindowManagerSnapshot) => void;
  onNavigationEvent?: (binding: WindowManagerBinding, event: WindowManagerEvent | null) => void;
  onClient: (client: WindowManagerAttachedClientView) => void;
  onClientCommand?: WindowManagerClientCommandExecutor;
  onClientInvalidated: () => void;
  onError: (error: Error | WindowManagerErrorPayload) => void;
}

export function useWindowManagerStream({
  workspaceId,
  profileId,
  clientId,
  registrationEpoch,
  currentClient,
  clientContext,
  enabled,
  afterRevision,
  socketFactory,
  onStatusChange,
  onSnapshot,
  onNavigationEvent,
  onClient,
  onClientCommand,
  onClientInvalidated,
  onError,
}: UseWindowManagerStreamOptions): void {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const lifecycleStore = useStore(windowManagerStreamLogic, {
    topologyRevision: afterRevision,
  });
  const reconnectEpoch = useSelector(lifecycleStore, snapshot => snapshot.context.reconnectEpoch);
  const publishStatus = useEffectEvent(onStatusChange);
  const publishSnapshot = useEffectEvent(onSnapshot);
  const publishNavigation = useEffectEvent(
    (binding: WindowManagerBinding, event: WindowManagerEvent | null) =>
      onNavigationEvent?.(binding, event)
  );
  const publishClient = useEffectEvent(onClient);
  const executeClientCommand = useEffectEvent(
    onClientCommand ??
      (command => {
        throw new Error(
          m.shell_commands_unsupported_client_operation({ op: command.op }, { locale })
        );
      })
  );
  const publishClientInvalidated = useEffectEvent(onClientInvalidated);
  const publishError = useEffectEvent(onError);
  const boundSocketRef = useRef<{
    bindingKey: string;
    ready: boolean;
    socket: WindowManagerSocket;
    /** Reports a client-side stream failure and reconnects for a fresh fence snapshot. */
    recover: (cause: Error) => void;
  } | null>(null);
  // Consecutive client-side stream failures, kept across sockets so a frame that
  // fails on every reconnect backs off instead of spinning; a snapshot resets it.
  const recoveryAttemptRef = useRef(0);
  const contextRefreshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  // The workspace/profile scope whose stream this hook has attempted. Before any
  // attempt the status is `idle` (nothing to report); after one — including while
  // the client re-registers — a stop is a real disconnect.
  const attemptedScopeRef = useRef<string | null>(null);
  const streamScope =
    workspaceId !== null && profileId !== null ? `${workspaceId}\u0000${profileId}` : null;
  const bindingKey =
    workspaceId !== null && profileId !== null && clientId !== null
      ? `${workspaceId}\u0000${profileId}\u0000${clientId}\u0000${registrationEpoch}`
      : null;
  const clientContextFrame =
    clientContext === undefined ? null : serializeWindowManagerClientContext(clientContext);
  const scheduleContextRefresh = useEffectEvent(() => {
    if (contextRefreshTimerRef.current !== null) {
      clearTimeout(contextRefreshTimerRef.current);
    }
    contextRefreshTimerRef.current = setTimeout(() => {
      contextRefreshTimerRef.current = null;
      const bound = boundSocketRef.current;
      if (
        bound === null ||
        !bound.ready ||
        bindingKey === null ||
        bound.bindingKey !== bindingKey ||
        clientContextFrame === null
      ) {
        return;
      }
      try {
        bound.socket.send(clientContextFrame);
      } catch (cause) {
        bound.recover(
          cause instanceof Error
            ? cause
            : new Error(m.shell_commands_unable_to_refresh_the_client_context({}, { locale }))
        );
      }
    }, 75);
  });

  useEffect(() => {
    const boundClient =
      currentClient?.workspaceId === workspaceId && currentClient.clientId === clientId
        ? currentClient
        : null;
    lifecycleStore.trigger.bindingObserved({
      bindingKey,
      presentationRevision: boundClient?.presentationRevision ?? 0,
      topologyRevision: afterRevision,
    });
  }, [afterRevision, bindingKey, clientId, currentClient, lifecycleStore, workspaceId]);

  useEffect(() => {
    if (clientContextFrame === null || bindingKey === null || !enabled) return undefined;
    scheduleContextRefresh();
    return () => {
      if (contextRefreshTimerRef.current !== null) {
        clearTimeout(contextRefreshTimerRef.current);
        contextRefreshTimerRef.current = null;
      }
    };
  }, [bindingKey, clientContextFrame, enabled]);

  useEffect(() => {
    if (
      !enabled ||
      workspaceId === null ||
      profileId === null ||
      clientId === null ||
      typeof window === "undefined" ||
      (!socketFactory && typeof WebSocket === "undefined")
    ) {
      lifecycleStore.trigger.disabled();
      publishStatus(
        streamScope !== null && attemptedScopeRef.current === streamScope ? "disconnected" : "idle"
      );
      return undefined;
    }

    if (bindingKey === null) {
      lifecycleStore.trigger.disabled();
      publishStatus("idle");
      return undefined;
    }

    let stopped = false;
    let receivedSnapshot = false;
    let clientRecoveryRequested = false;
    const key = windowManagerKeys.snapshot(workspaceId, profileId);
    const binding = { workspaceId, profileId, clientId };
    const currentTopologyRevision = () =>
      queryClient.getQueryData<WindowManagerSnapshot>(key)?.revision ?? -1;
    const topologyFence = Math.max(
      lifecycleStore.getSnapshot().context.topologyRevision,
      currentTopologyRevision()
    );
    const socket = (socketFactory ?? browserWindowManagerSocket)(
      buildWindowManagerStreamUrl(workspaceId, profileId, clientId, topologyFence)
    );
    const activeBindingKey = bindingKey;
    attemptedScopeRef.current = streamScope;

    /**
     * Cache the snapshot. Events and refreshes only ever move the cache forward;
     * an authoritative read (the stream fence, or a re-read the daemon itself
     * announced as behind us) replaces the cache even when its revision is not
     * ahead, because the daemon restarted from a discarded, replaced, or migrated
     * arrangement and a client that keeps the old content would show it forever.
     */
    const applySnapshot = (snapshot: WindowManagerSnapshot, authoritative = false) => {
      if (snapshot.workspaceId !== workspaceId) return;
      if (authoritative) {
        eventRefresh.reset();
        publishNavigation(binding, null);
      }
      const cached = queryClient.getQueryData<WindowManagerSnapshot>(key);
      if (authoritative && cached !== undefined && snapshot.revision <= cached.revision) {
        lifecycleStore.trigger.snapshotObserved({ revision: snapshot.revision });
        queryClient.setQueryData<WindowManagerSnapshot>(key, snapshot);
      } else {
        lifecycleStore.trigger.topologyObserved({ revision: snapshot.revision });
        if (snapshot !== cached) {
          queryClient.setQueryData<WindowManagerSnapshot>(key, current =>
            reconcileWindowManagerSnapshot(current, snapshot)
          );
        }
      }
      publishSnapshot(snapshot);
    };

    let resync: {
      controller: AbortController;
      cachedRevision: LayoutRevision;
      announced: LayoutRevision;
    } | null = null;
    const cancelResync = () => {
      resync?.controller.abort();
      resync = null;
    };
    /** The daemon announced a revision behind the cache: re-read and accept its truth. */
    const resyncSnapshot = (cachedRevision: LayoutRevision) => {
      if (resync !== null) return;
      const request = { controller: new AbortController(), cachedRevision, announced: -1 };
      resync = request;
      // A command reply can advance Query before its event reaches this socket.
      // Preserve that exact snapshot on a stale read or failure, but still accept
      // a newer read and a reset when the cache has not advanced.
      const acceptNewerReply = (readRevision = -1) => {
        const current = queryClient.getQueryData<WindowManagerSnapshot>(key);
        if (
          current?.workspaceId !== workspaceId ||
          current.revision <= cachedRevision ||
          current.revision < readRevision
        ) {
          return false;
        }
        // A covering reply also settles the event retry or command grace. If a higher
        // revision is pending, leave that refresh intact and still discard the stale read.
        eventRefresh.acceptReply();
        return true;
      };
      void fetchWindowManagerSnapshot(workspaceId, profileId, request.controller.signal)
        .then(
          snapshot => {
            if (request.controller.signal.aborted || acceptNewerReply(snapshot.revision)) return;
            applySnapshot(snapshot, true);
            // After a restart, even an event below the old cache can be newer than this read.
            if (request.announced > snapshot.revision) eventRefresh.refresh(request.announced);
          },
          (cause: unknown) => {
            // Only a read failure can be superseded. A subscriber throw still requires recovery.
            if (!request.controller.signal.aborted && !acceptNewerReply()) throw cause;
          }
        )
        .catch(cause => {
          if (request.controller.signal.aborted) return;
          recoverStream(
            cause instanceof Error
              ? cause
              : new Error(
                  m.shell_commands_unable_to_re_read_the_window_layout({}, { locale: getLocale() })
                )
          );
        })
        .finally(() => {
          if (resync === request) resync = null;
        });
    };

    const applyClient = (client: WindowManagerAttachedClientView) => {
      if (client.workspaceId !== workspaceId || client.clientId !== clientId) return;
      if (
        client.presentationRevision <= lifecycleStore.getSnapshot().context.presentationRevision
      ) {
        return;
      }
      // Record the revision only once the subscriber took it: a throw leaves it
      // unrecorded, so the reconnect snapshot replays the same client view.
      publishClient(client);
      lifecycleStore.trigger.presentationObserved({ revision: client.presentationRevision });
    };

    const eventRefresh = createWindowManagerEventRefresh(
      binding,
      {
        current: () => queryClient.getQueryData<WindowManagerSnapshot>(key),
        read: signal => fetchWindowManagerSnapshot(workspaceId, profileId, signal),
        apply: applySnapshot,
        onError: cause => publishError(cause),
        recover: cause => recoverStream(cause),
      },
      getLocale()
    );

    const recoverMissingClient = () => {
      if (clientRecoveryRequested) return;
      clientRecoveryRequested = true;
      publishClientInvalidated();
    };

    // One reconnect per socket: the first trigger (close, stall, wake) wins.
    const liveness = createStreamLiveness({
      reconnectAttempt: () => lifecycleStore.getSnapshot().context.reconnectAttempt,
      onReconnect: attempt => lifecycleStore.trigger.reconnectElapsed({ attempt }),
      onStatus: status => {
        if (!stopped) publishStatus(status);
      },
      closeSocket: () => {
        socket.onclose = null;
        socket.onerror = null;
        socket.close();
      },
    });

    // A client-side failure (bad or unapplied frame, throwing subscriber, failed
    // write or resync) has no daemon event to correct it: heartbeats keep the socket
    // alive at a revision we hold. Reconnect so a fresh fence snapshot clears the error.
    const recoverStream = (cause: Error) => {
      if (stopped) return;
      publishError(cause);
      eventRefresh.stop();
      cancelResync();
      const attempt = recoveryAttemptRef.current;
      recoveryAttemptRef.current = attempt + 1;
      liveness.restart(windowManagerReconnectDelay(attempt));
    };
    boundSocketRef.current = {
      bindingKey: activeBindingKey,
      ready: false,
      socket,
      recover: recoverStream,
    };

    socket.onopen = () => {
      if (stopped) return;
      const bound = boundSocketRef.current;
      if (bound?.socket === socket) bound.ready = true;
      liveness.noteFrame();
      scheduleContextRefresh();
      publishStatus("connecting");
    };
    socket.onmessage = event => {
      if (stopped || typeof event.data !== "string") return;
      liveness.noteFrame();
      try {
        const frame = parseWindowManagerStreamFrame(JSON.parse(event.data) as unknown);
        if (frame.type === "error") {
          if (frame.error.code === "window_manager_client_not_found") {
            recoverMissingClient();
          }
          if (frame.error.code === "window_manager_workspace_not_found") {
            void queryClient.invalidateQueries({ queryKey: workspaceKeys.list(), exact: true });
          }
          publishError(frame.error);
          return;
        }
        if (frame.workspaceId !== workspaceId) return;
        if (frame.type === "client_command") {
          const sendFrame = (
            outbound: Parameters<typeof writeWindowManagerClientCommandFrame>[1]
          ) => {
            try {
              writeWindowManagerClientCommandFrame(data => socket.send(data), outbound);
            } catch (sendCause) {
              recoverStream(
                sendCause instanceof Error
                  ? sendCause
                  : new Error(
                      m.shell_commands_unable_to_return_the_client_operation_result(
                        {},
                        { locale: getLocale() }
                      )
                    )
              );
            }
          };
          dispatchWindowManagerClientCommand(
            frame.command,
            executeClientCommand,
            sendFrame,
            () => !stopped,
            getLocale()
          );
          return;
        }
        if (frame.type === "snapshot") {
          // The stream fence supersedes any older heartbeat reread, even at a lower revision.
          cancelResync();
          receivedSnapshot = true;
          lifecycleStore.trigger.snapshotObserved({ revision: frame.snapshot.revision });
          applySnapshot(frame.snapshot, true);
          if (frame.client !== null) applyClient(frame.client);
          publishStatus("connected");
          recoveryAttemptRef.current = 0;
          return;
        }
        if (frame.type === "client") {
          applyClient(frame.client);
          return;
        }
        const supersedesResync = resync !== null && frame.revision > resync.cachedRevision;
        if (supersedesResync) cancelResync();
        else if (resync !== null) resync.announced = Math.max(resync.announced, frame.revision);
        // A cancelled heartbeat read can no longer publish the command reply that recovered Query.
        if (frame.type === "heartbeat") {
          const cachedRevision = currentTopologyRevision();
          if (frame.revision > cachedRevision) eventRefresh.heartbeat(frame.revision);
          else if (frame.revision < cachedRevision) resyncSnapshot(cachedRevision);
          else if (supersedesResync) eventRefresh.acceptReply();
          return;
        }
        lifecycleStore.trigger.topologyObserved({ revision: frame.revision });
        // A heartbeat or another read may have delivered the snapshot before its author.
        if (
          frame.event.commandId === "window.navigate" ||
          frame.event.commandId === "window.tab.activate"
        ) {
          publishNavigation(binding, frame.event);
        }
        if (supersedesResync && frame.event.revision <= currentTopologyRevision()) {
          eventRefresh.acceptReply();
        } else eventRefresh.receive(frame.event);
      } catch (cause) {
        recoverStream(
          cause instanceof Error
            ? cause
            : new Error(
                m.shell_commands_the_window_manager_stream_was_invalid({}, { locale: getLocale() })
              )
        );
      }
    };
    socket.onerror = () => {
      if (stopped) return;
      publishStatus("reconnecting");
    };
    socket.onclose = event => {
      if (stopped) return;
      if (isAccountSignInCloseCode(event?.code)) {
        reportAccountGateSignal({ kind: "sign_in_required", code: "sign_in_required" });
        return;
      }
      const attempt = lifecycleStore.getSnapshot().context.reconnectAttempt;
      liveness.scheduleReconnect(windowManagerReconnectDelay(attempt));
    };
    return () => {
      stopped = true;
      publishNavigation(binding, null);
      liveness.dispose();
      if (boundSocketRef.current?.socket === socket) boundSocketRef.current = null;
      if (contextRefreshTimerRef.current !== null) {
        clearTimeout(contextRefreshTimerRef.current);
        contextRefreshTimerRef.current = null;
      }
      eventRefresh.stop();
      cancelResync();
      socket.onopen = socket.onmessage = socket.onerror = socket.onclose = null;
      socket.close();
      if (receivedSnapshot) publishStatus("disconnected");
    };
  }, [
    bindingKey,
    clientId,
    enabled,
    profileId,
    queryClient,
    reconnectEpoch,
    registrationEpoch,
    lifecycleStore,
    socketFactory,
    streamScope,
    workspaceId,
  ]);
}
