import { useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";
import { useAtom } from "@xstate/store-react";
import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react";

import { useProfileReadScope } from "@/systems/profiles";
import { useSession } from "@/systems/session";
import {
  GLOBAL_DESKTOP_WORKSPACE_ID,
  isReservedDesktopPartition,
  useBreadthMode,
} from "@/systems/workspace";

import type { OsShellHandle } from "../contexts/os-shell-context";
import { windowManagerCommandsAvailable } from "../lib/window-manager-command-availability";
import { ClientCommandChannel } from "../lib/client-command-channel";
import { browserWindowCloseMemory } from "../lib/browser-window-close-memory";
import { TerminalWindowClose } from "../lib/terminal-window-close";
import { composeCloseGuards, UnsavedWindowClose } from "../lib/unsaved-window-close";
import {
  resolveLivePaletteClientContext,
  selectPaletteDestinationRoute,
} from "../lib/desktop-chrome-client-context";
import type {
  WindowManagerErrorPayload,
  WindowManagerRegisteredClientView,
  WindowManagerSnapshot,
} from "../lib/window-manager-types";
import {
  windowManagerConfigOptions,
  windowManagerKeys,
  windowManagerSnapshotOptions,
} from "../lib/window-manager-query";
import { RoutingCoordinator } from "../lib/routing-coordinator";
import { connectRouterEntries, RouterEntryBridge } from "../lib/router-entry-bridge";
import { RoutingEntryLedger } from "../lib/routing-entry-ledger";
import { subscribeWorkspaceSwitchBarrier } from "../lib/workspace-switch-barrier";
import { WindowManagerRuntime } from "../runtime/window-manager-runtime";
import { selectFocusedSessionComputer, selectFocusedSessionId } from "./use-focused-session-id";
import { useBrowserReveals } from "./use-browser-reveals";
import { useBrowserTabOpens } from "./use-browser-tab-opens";
import { useGlobalShortcutReconciliation } from "./use-global-shortcut-reconciliation";
import { useProfileSwitchWindowSweep } from "./use-profile-switch-window-sweep";
import { useWindowScopePruning } from "./use-window-scope-pruning";
import { clientRestore, useWindowManagerClient } from "./use-window-manager-client";
import { useRestoredClientFocus } from "./use-restored-client-focus";
import { useWindowManagerStream } from "./use-window-manager-stream";
import { useWindowPaletteIntent } from "./use-window-manager-store";

export interface DesktopChromeModel {
  restoring: boolean;
  terminalClose: TerminalWindowClose;
  /** Holds operator closes of windows whose editors have unsaved edits (#1653). */
  unsavedClose: UnsavedWindowClose;
  shell: OsShellHandle;
  query: UseQueryResult<WindowManagerSnapshot, Error>;
  /** The attachment this shell speaks for; the palette projection needs its context. */
  client: WindowManagerRegisteredClientView | null;
  /** Executes a `client_op` the daemon pushed over the window-manager channel. */
  clientCommandChannel: ClientCommandChannel;
  /** The profile whose desk this render presents; the runtime catches up in effects. */
  profileId: string;
}

function streamError(error: Error | WindowManagerErrorPayload): Error {
  return error instanceof Error ? error : new Error(error.error);
}

// Project a restored desk once instead of mounting all controls on an empty
// layout first. A slow daemon must leave the controls usable. Later switches
// keep the same mounted shell and its unsaved editors.
const INITIAL_RESTORE_GRACE_MS = 200;

function useInitialRestore(pending: boolean) {
  const [waiting, setWaiting] = useState(pending);
  useEffect(() => {
    if (!waiting) return;
    const timer = window.setTimeout(() => setWaiting(false), INITIAL_RESTORE_GRACE_MS);
    return () => window.clearTimeout(timer);
  }, [waiting]);
  if (waiting && !pending) setWaiting(false);
  return waiting && pending;
}

/**
 * Owns the workspace-scoped Query, stable client registration, fenced stream,
 * and the transient projection runtime. Query remains the only snapshot owner.
 *
 * This hook creates the OsShellHandle that DesktopShell provides. It must read
 * that projection atom directly — useDesktop/useOsShell require the provider
 * this hook feeds (BUG-20260813).
 */
export function useDesktopChrome(
  activeWorkspaceId: string | null,
  terminalWorkspaceId: string | null = activeWorkspaceId,
  firstRun = false
): DesktopChromeModel {
  const router = useRouter();
  const queryClient = useQueryClient();
  const breadthMode = useBreadthMode();
  const paletteIntent = useWindowPaletteIntent();
  // Desks belong to the profile this client acts as. Under the aggregate that is
  // the destination profile, so the desk and the work opened on it stay in the
  // same partition rather than drifting apart (ADR-005, US-026).
  const { destination: profileId } = useProfileReadScope();
  const query = useQuery(windowManagerSnapshotOptions(activeWorkspaceId ?? "", profileId));
  // Scoped to the active workspace: a rebind stored in the workspace overlay has
  // to reach the shell's own keymap, or the chord would not dispatch until a
  // reload (US-022.AC-3). Reserved partitions (`global`, `user`) have no
  // workspace overlay.
  const configWorkspaceId = isReservedDesktopPartition(activeWorkspaceId)
    ? null
    : activeWorkspaceId;
  // Start the client-scoped read as soon as the registration is accepted. The
  // observer below shares this request without putting another render between
  // registration and the configuration needed to restore the tabs.
  const prefetchConfig = useCallback(
    (clientId: string) => {
      void queryClient.prefetchQuery(
        windowManagerConfigOptions(configWorkspaceId, clientId, profileId)
      );
    },
    [configWorkspaceId, profileId, queryClient]
  );
  const client = useWindowManagerClient(activeWorkspaceId, profileId, prefetchConfig);
  useWindowScopePruning(profileId, query);
  const configQuery = useQuery({
    ...windowManagerConfigOptions(configWorkspaceId, client.clientId, profileId),
    enabled: client.status === "registered",
  });
  const globalShortcuts = useGlobalShortcutReconciliation(configQuery.data?.globalShortcuts);
  const [manager] = useState(() => new WindowManagerRuntime(queryClient));
  const reregisterClient = useEffectEvent(() =>
    client.reregister(clientRestore(manager.getState().client))
  );
  const recoverClient = useRef<((rejectedToken: string) => void) | null>(null);
  const [terminalClose] = useState(() => new TerminalWindowClose());
  const [unsavedClose] = useState(() => new UnsavedWindowClose());
  // All projects reaches the terminal guard as itself, not as a missing project:
  // an unbound terminal window there closes view-only instead of being trapped.
  const terminalCloseWorkspaceId =
    activeWorkspaceId === GLOBAL_DESKTOP_WORKSPACE_ID
      ? GLOBAL_DESKTOP_WORKSPACE_ID
      : terminalWorkspaceId;
  // The seam is built deeper in the tree (it needs the shell's own handlers), so
  // the stream reaches it through a ref rather than the shell reaching upward.
  const [clientCommandChannel] = useState(() => new ClientCommandChannel());
  const [entries] = useState(() => new RoutingEntryLedger());
  const [bridge] = useState(
    () =>
      new RouterEntryBridge(
        router.history,
        route => `${route.pathname}${router.options.stringifySearch(route.search)}`
      )
  );
  const [shell] = useState<OsShellHandle>(() => ({
    projection: manager.projectionAtom,
    manager,
    coordinator: new RoutingCoordinator(manager, bridge.port, entries),
    recoverClient: rejectedToken => recoverClient.current?.(rejectedToken),
  }));
  useEffect(() => {
    const browserCloses = browserWindowCloseMemory({
      windows: () => manager.getState().windows,
      partition: () => activeWorkspaceId,
    });
    const unsubscribe = manager.subscribe((state, previous) => {
      browserCloses.observe(state.windows, previous.windows);
    });
    // Unsaved edits ask first: keeping them must not leave a terminal already terminated.
    manager.setCloseGuard(
      composeCloseGuards(
        unsavedClose.guard,
        terminalClose.guard(terminalCloseWorkspaceId, queryClient),
        browserCloses.guard
      ),
      closed => {
        unsavedClose.settled(closed);
        browserCloses.settled(closed);
      }
    );
    return () => {
      unsubscribe();
      browserCloses.dispose();
      unsavedClose.cancel();
      terminalClose.cancel();
      manager.setCloseGuard(null);
    };
  }, [
    manager,
    terminalClose,
    unsavedClose,
    terminalCloseWorkspaceId,
    queryClient,
    activeWorkspaceId,
    profileId,
  ]);
  useEffect(() => {
    let lastRejected = "";
    recoverClient.current = rejectedToken => {
      if (
        lastRejected !== rejectedToken &&
        manager.getState().clientAttachmentToken === rejectedToken
      ) {
        lastRejected = rejectedToken;
        reregisterClient();
      }
    };
    return () => {
      recoverClient.current = null;
    };
  }, [manager]);
  // Every history change reaches the ledger as it happens, before the router reports its route.
  useEffect(() => connectRouterEntries(router, bridge, entries), [router, bridge, entries]);
  const focusedSessionId = useAtom(manager.projectionAtom, selectFocusedSessionId);
  const focusedSessionComputer = useAtom(manager.projectionAtom, selectFocusedSessionComputer);
  const destinationRoute = useAtom(manager.projectionAtom, state =>
    selectPaletteDestinationRoute(state, paletteIntent?.windowId)
  );
  const focusedSession = useSession(focusedSessionId ?? "", focusedSessionComputer);

  useEffect(() => {
    manager.start();
    return () => manager.stop();
  }, [manager]);

  useEffect(
    () =>
      subscribeWorkspaceSwitchBarrier(
        shell.coordinator,
        () => manager.getState().client?.workspaceId ?? null
      ),
    [manager, shell]
  );

  // A client view held behind this client's focuses is authoritative state once adopted, like
  // one adopted on arrival below.
  useEffect(
    () => manager.onHeldClientAdopted(() => shell.coordinator.reportAuthoritativeState()),
    [manager, shell]
  );

  useEffect(() => {
    if (activeWorkspaceId === null || client.clientId === "") {
      manager.unbind();
      return undefined;
    }
    manager.bind({ workspaceId: activeWorkspaceId, profileId, clientId: client.clientId });
    shell.coordinator.beginWorkspaceSwitch();
    return () => manager.unbind();
  }, [activeWorkspaceId, client.clientId, manager, profileId, shell]);

  // Bind first: workspace selection and registration can settle in the same
  // commit, and setClient intentionally rejects a client for an unbound runtime.
  useEffect(() => {
    manager.setClient(client.client);
    manager.setLoadError(client.error);
    shell.coordinator.reportAuthoritativeState();
  }, [activeWorkspaceId, client.client, client.error, manager, profileId, shell]);

  // A re-registration after a lost one (a daemon restart) refocuses the window this page had
  // focused (#1655).
  useRestoredClientFocus({
    manager,
    restoredFocus: client.restoredFocus,
    settle: client.restoreSettled,
    snapshotRevision: query.data?.revision ?? null,
    client: client.client,
  });

  // After the rebind above, so the sweep reads the target desk rather than the one it replaced.
  useProfileSwitchWindowSweep(shell, activeWorkspaceId);

  useEffect(() => {
    if (client.status === "registered" && query.data && configQuery.data) {
      shell.coordinator.completeHydration();
    }
  }, [client.status, configQuery.data, query.data, shell]);

  // The preload buffers open_tab until a listener subscribes. Drain it only after hydration.
  const canOpen = useAtom(shell.projection, windowManagerCommandsAvailable);
  useBrowserTabOpens(shell, { profile: profileId, enabled: canOpen && !firstRun });

  useBrowserReveals(shell, {
    workspaceId: activeWorkspaceId,
    profile: profileId,
    enabled: canOpen && !firstRun,
  });

  const pending = useAtom(shell.projection, state => state.hydration === "pending");
  const restoring = useInitialRestore(
    pending &&
      activeWorkspaceId !== null &&
      !firstRun &&
      !query.isError &&
      !configQuery.isError &&
      client.status !== "error"
  );
  // The shell connects the command runner. Do not accept operations before it mounts.
  useWindowManagerStream({
    workspaceId: activeWorkspaceId,
    profileId,
    clientId: client.clientId,
    registrationEpoch: client.registrationEpoch,
    currentClient: client.client,
    clientContext: resolveLivePaletteClientContext({
      breadthMode,
      focusedSessionState: focusedSession.data?.state,
      registeredWorkspaceTrusted: client.client?.paletteContext.workspaceTrusted,
      destinationRoute,
      globalShortcuts: globalShortcuts.registrations,
    }),
    enabled: client.status === "registered" && !restoring,
    afterRevision: query.data?.revision ?? 0,
    onStatusChange: status => manager.setConnectionStatus(status),
    onNavigationEvent: manager.navigationEvents.receive,
    onSnapshot: () => {
      manager.setLoadError(null);
      shell.coordinator.reportAuthoritativeState();
    },
    onClient: view => {
      manager.setClient(view);
      shell.coordinator.reportAuthoritativeState();
      if (view.globalShortcuts.length > 0) {
        void queryClient.invalidateQueries(
          {
            queryKey: windowManagerKeys.config(configWorkspaceId, client.clientId, profileId),
            exact: true,
          },
          { cancelRefetch: false }
        );
      }
    },
    onClientCommand: (command, reply) => {
      return clientCommandChannel.execute(command.op, command.payload, reply);
    },
    // The view this page showed, read before the registration it belonged to is dropped.
    onClientInvalidated: () => client.reregister(clientRestore(manager.getState().client)),
    onError: error => manager.setLoadError(streamError(error)),
  });

  return {
    restoring,
    terminalClose,
    unsavedClose,
    shell,
    query,
    client: client.client,
    clientCommandChannel,
    profileId,
  };
}
