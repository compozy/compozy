// Suite: window-manager stream hook
// Invariant: one client-bound socket survives topology advances, reconnects with the latest fence,
// serializes burst refreshes to the highest announced revision, accepts only newer bound-client
// presentation frames, reconnects for a fresh fence after a client-side frame failure (#1543), and
// applies a same-revision snapshot frame that only changes the migration status (US-017).
// Owning layer: the WebSocket → TanStack Query/client-presentation bridge.
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { PropsWithChildren } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { fetchWorkspaces } from "@/systems/workspace/adapters/workspace-api";
import { workspaceKeys } from "@/systems/workspace/lib/query-keys";
import { useActiveWorkspace } from "@/systems/workspace/hooks/use-active-workspace";
import {
  clearActiveWorkspaceSelection,
  setActiveWorkspaceId,
} from "@/systems/workspace/stores/active-workspace-store";
import type { WorkspacePayload } from "@/systems/workspace/types";

import {
  executeWindowManagerCommand,
  fetchWindowManagerSnapshot,
} from "../../adapters/window-manager-api";
import { windowManagerCommandsAvailable } from "../../lib/window-manager-command-availability";
import { windowManagerKeys } from "../../lib/window-manager-query";
import { parseWindowManagerCommandResult } from "../../lib/window-manager-schemas";
import type { WindowManagerSettingsSection } from "../../lib/window-manager-settings-section";
import { WindowManagerRuntime } from "../../runtime/window-manager-runtime";
import { windowManagerStore } from "../../stores/window-manager-store";
import type { WindowManagerClientCommandExecutor } from "../../lib/window-manager-client-command-frames";
import type {
  WindowManagerClientView,
  WindowManagerCommandResult,
  WindowManagerConfig,
  WindowManagerSnapshot,
} from "../../lib/window-manager-types";
import {
  type UseWindowManagerStreamOptions,
  useWindowManagerStream,
  WINDOW_MANAGER_HEARTBEAT_INTERVAL_MS,
  WINDOW_MANAGER_STREAM_STALL_MS,
  windowManagerReconnectDelay,
} from "../use-window-manager-stream";
import type { WindowManagerClientContextInput } from "../../lib/desktop-chrome-client-context";
import type {
  WindowManagerSocket,
  WindowManagerSocketFactory,
} from "../../lib/window-manager-stream-socket";

vi.mock("../../adapters/window-manager-api", async importOriginal => {
  const actual = await importOriginal<typeof import("../../adapters/window-manager-api")>();
  return {
    ...actual,
    executeWindowManagerCommand: vi.fn(),
    fetchWindowManagerSnapshot: vi.fn(),
  };
});

vi.mock("@/systems/workspace/adapters/workspace-api", () => ({
  fetchWorkspaces: vi.fn(),
}));

class FakeSocket implements WindowManagerSocket {
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent<unknown>) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  close = vi.fn();
  send = vi.fn();

  open() {
    this.onopen?.({} as Event);
  }

  message(frame: unknown) {
    this.onmessage?.({ data: JSON.stringify(frame) } as MessageEvent<string>);
  }

  fail() {
    this.onerror?.({} as Event);
  }

  disconnect() {
    this.onclose?.({} as CloseEvent);
  }
}

function snapshot(revision: number): WindowManagerSnapshot {
  return {
    version: 6,
    workspaceId: "workspace:test",
    revision,
    desktops: [{ id: "desktop:main", name: "Main", order: 0, tabs: [], activeTabId: "" }],
    windows: {},
    closedEntryCount: 0,
    overrides: {},
    migration: null,
    updatedAt: "2026-07-22T00:00:00Z",
  };
}

function client(presentationRevision: number, clientId = "client:web"): WindowManagerClientView {
  return {
    workspaceId: "workspace:test",
    clientId,
    presentationRevision,
    activeDesktopId: "desktop:main",
    focusedWindowId: null,
    focusOrder: [],
    activeTab: {},
    connectedAt: "2026-07-22T00:00:00Z",
  };
}

const CONFIG: WindowManagerConfig = {
  newWindowPolicy: "tab",
  smallViewportPolicy: "stack",
  focusPolicy: "click_directional",
  focusWrap: true,
  focusFollowsPointer: false,
  swapModifier: "shift",
  historyLimit: 50,
  navStackLimit: 50,
  closedEntryLimit: 20,
  desktopTransition: "slide",
  gaps: { inner: 8, top: 0, right: 0, bottom: 0, left: 0 },
  shortcuts: {},
  globalShortcuts: {},
  shortcutDefaults: {},
  effectiveShortcuts: {},
};

const SETTINGS_SECTION: WindowManagerSettingsSection = {
  scope: "workspace",
  availableScopes: ["user", "workspace"],
  workspaceId: "workspace:test",
  config: CONFIG,
  commands: [],
  aliases: {},
  extensionDefaults: [],
  diagnostics: [],
  globalShortcuts: [],
};

function workspace(id: string): WorkspacePayload {
  return {
    id,
    root_dir: `/workspace/${id}`,
    add_dirs: [],
    name: id,
    created_at: "2026-07-22T00:00:00Z",
    updated_at: "2026-07-22T00:00:00Z",
  };
}

function rawClientFrame(presentationRevision: number, clientId = "client:web") {
  return {
    type: "client",
    workspace_id: "workspace:test",
    revision: presentationRevision,
    client: {
      workspace_id: "workspace:test",
      client_id: clientId,
      kind: "browser",
      presentation_revision: presentationRevision,
      context_revision: 1,
      active_desktop_id: "desktop:main",
      focus_order: [],
      active_tab: {},
      palette_context: {
        window_focused: false,
        window_in_split: false,
        desktop_window_count: 0,
        scope_global: false,
        shell_desktop: false,
        workspace_trusted: true,
      },
      connected_at: "2026-07-22T00:00:00Z",
      global_shortcuts: [],
    },
  };
}

function rawHeartbeatFrame(revision: number) {
  return { type: "heartbeat", workspace_id: "workspace:test", revision };
}

function rawEventFrame(revision: number) {
  return {
    type: "event",
    workspace_id: "workspace:test",
    revision,
    event: {
      workspace_id: "workspace:test",
      revision,
      command_id: "window.navigate",
      changes: {},
      actor: { kind: "web", id: "client:web" },
      origin: "web",
      occurred_at: "2026-07-22T00:00:00Z",
    },
  };
}

function rawSnapshotFrame(revision: number, migration?: Record<string, unknown>) {
  return {
    type: "snapshot",
    workspace_id: "workspace:test",
    revision,
    snapshot: {
      version: 6,
      workspace_id: "workspace:test",
      revision,
      desktops: [
        {
          id: "desktop:main",
          name: "Main",
          order: 0,
          active_tab_id: "tab:main",
          tabs: [
            {
              id: "tab:main",
              pinned: false,
              root: { id: "leaf:main", kind: "leaf", window_id: "window:main" },
            },
          ],
        },
      ],
      windows: {
        "window:main": {
          id: "window:main",
          app: "loops",
          route: { pathname: "/loops", search: {} },
          nav_stack: [],
          desktop_id: "desktop:main",
          tab_id: "tab:main",
        },
      },
      closed_entry_count: 0,
      overrides: {},
      ...(migration ? { migration } : {}),
      updated_at: "2026-07-22T00:00:00Z",
    },
  };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((done, fail) => {
    resolve = done;
    reject = fail;
  });
  return { promise, resolve, reject };
}

function wrapper(queryClient: QueryClient) {
  return function WindowManagerQueryProvider({ children }: PropsWithChildren) {
    return <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>;
  };
}

function createSocketFactory() {
  const sockets: FakeSocket[] = [];
  const factory: WindowManagerSocketFactory = vi.fn(() => {
    const socket = new FakeSocket();
    sockets.push(socket);
    return socket;
  });
  return { factory, sockets };
}

afterEach(() => {
  vi.useRealTimers();
  vi.clearAllMocks();
});

describe("useWindowManagerStream", () => {
  // Reconnect delays carry jitter in production; pin it so timer assertions stay exact.
  beforeEach(() => {
    vi.spyOn(Math, "random").mockReturnValue(0);
  });

  it("Should close and reopen the stream when only the profile binding changes", () => {
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    const callbacks = {
      onStatusChange: vi.fn(),
      onSnapshot: vi.fn(),
      onClient: vi.fn(),
      onClientInvalidated: vi.fn(),
      onError: vi.fn(),
    };
    const { rerender } = renderHook(
      ({ profileId }: { profileId: string }) =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId,
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: null,
          enabled: true,
          afterRevision: 0,
          socketFactory: factory,
          ...callbacks,
        }),
      { initialProps: { profileId: "marketing" }, wrapper: wrapper(queryClient) }
    );

    expect(factory).toHaveBeenCalledExactlyOnceWith(
      "/api/workspaces/workspace%3Atest/window-manager/stream?after_revision=0&client_id=client%3Aweb&profile=marketing"
    );

    rerender({ profileId: "research" });

    expect(sockets[0]?.close).toHaveBeenCalledOnce();
    expect(factory).toHaveBeenLastCalledWith(
      "/api/workspaces/workspace%3Atest/window-manager/stream?after_revision=0&client_id=client%3Aweb&profile=research"
    );
    expect(factory).toHaveBeenCalledTimes(2);
  });

  it("Should reconcile a removed workspace before opening the replacement stream", async () => {
    const staleWorkspace = workspace("workspace:stale");
    const currentWorkspace = workspace("workspace:current");
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    queryClient.setQueryData(workspaceKeys.list(), [staleWorkspace]);
    setActiveWorkspaceId(staleWorkspace.id);
    vi.mocked(fetchWorkspaces).mockResolvedValue([currentWorkspace]);
    const { factory, sockets } = createSocketFactory();

    try {
      const { result } = renderHook(
        () => {
          // Mirrors the desktop shell: the window-manager stream follows the
          // destination's desktop partition.
          const { desktopWorkspaceId } = useActiveWorkspace();
          useWindowManagerStream({
            workspaceId: desktopWorkspaceId,
            profileId: "marketing",
            clientId: "client:web",
            registrationEpoch: 0,
            currentClient: null,
            enabled: desktopWorkspaceId !== null,
            afterRevision: 0,
            socketFactory: factory,
            onStatusChange: vi.fn(),
            onSnapshot: vi.fn(),
            onClient: vi.fn(),
            onClientInvalidated: vi.fn(),
            onError: vi.fn(),
          });
          return desktopWorkspaceId;
        },
        { wrapper: wrapper(queryClient) }
      );

      expect(result.current).toBe(staleWorkspace.id);
      expect(factory).toHaveBeenCalledWith(
        "/api/workspaces/workspace%3Astale/window-manager/stream?after_revision=0&client_id=client%3Aweb&profile=marketing"
      );

      act(() => {
        sockets[0]?.message({
          type: "error",
          error: {
            error: "window_manager_workspace_not_found",
            code: "window_manager_workspace_not_found",
            workspace_id: staleWorkspace.id,
          },
        });
      });

      // A pruned project focus falls back to User — its own desktop — and never
      // adopts another project's layout partition.
      await waitFor(() => expect(result.current).toBe("user"));
      expect(fetchWorkspaces).toHaveBeenCalledOnce();
      expect(factory).toHaveBeenLastCalledWith(
        "/api/workspaces/user/window-manager/stream?after_revision=0&client_id=client%3Aweb&profile=marketing"
      );
      expect(factory).not.toHaveBeenCalledWith(expect.stringContaining("current"));
    } finally {
      act(() => clearActiveWorkspaceSelection());
    }
  });

  it("Should keep one socket across topology advances and reconnect with the latest cached fence", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:test", "marketing"),
      snapshot(1)
    );
    const { factory, sockets } = createSocketFactory();
    const callbacks = {
      onStatusChange: vi.fn(),
      onSnapshot: vi.fn(),
      onClient: vi.fn(),
      onClientInvalidated: vi.fn(),
      onError: vi.fn(),
    };

    const { rerender } = renderHook(
      ({ revision }: { revision: number }) =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: revision,
          socketFactory: factory,
          ...callbacks,
        }),
      { initialProps: { revision: 1 }, wrapper: wrapper(queryClient) }
    );

    expect(factory).toHaveBeenCalledWith(
      "/api/workspaces/workspace%3Atest/window-manager/stream?after_revision=1&client_id=client%3Aweb&profile=marketing"
    );
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:test", "marketing"),
      snapshot(4)
    );
    rerender({ revision: 5 });
    expect(factory).toHaveBeenCalledOnce();

    act(() => sockets[0]?.disconnect());
    await act(() => vi.advanceTimersByTimeAsync(500));

    expect(factory).toHaveBeenCalledTimes(2);
    expect(factory).toHaveBeenLastCalledWith(
      "/api/workspaces/workspace%3Atest/window-manager/stream?after_revision=5&client_id=client%3Aweb&profile=marketing"
    );

    act(() => sockets[1]?.message(rawSnapshotFrame(5)));
    act(() => sockets[1]?.disconnect());
    await act(() => vi.advanceTimersByTimeAsync(499));
    expect(factory).toHaveBeenCalledTimes(2);
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(factory).toHaveBeenCalledTimes(3);
  });

  it.each([
    "command reply",
    "next command during fallback",
    "reply during fallback",
    "new fence during fallback",
    "lost reply",
    "different client",
    "different profile",
    "different command",
    "revision gap",
    "later foreign event",
    "next local command",
    "fresh fence",
    "unmount",
  ])(
    "Should coalesce only the pending client's layout event with its reply (%s)",
    async scenario => {
      vi.useFakeTimers();
      const queryClient = new QueryClient();
      const binding = {
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      };
      const key = windowManagerKeys.snapshot(binding.workspaceId, binding.profileId);
      queryClient.setQueryData(key, snapshot(1));
      const { factory, sockets } = createSocketFactory();
      const read = vi.mocked(fetchWindowManagerSnapshot).mockResolvedValue(snapshot(3));
      const onError = vi.fn();
      const onSnapshot = vi.fn();
      const fallback = deferred<WindowManagerSnapshot>();
      if (scenario.endsWith("during fallback")) read.mockReturnValueOnce(fallback.promise);
      const { trigger } = windowManagerStore;
      trigger.bindingBound({
        binding: scenario === "different profile" ? { ...binding, profileId: "other" } : binding,
      });
      trigger.commandBegan({
        command: { id: "first", kind: "window.navigate", expectedRevision: 1 },
      });
      const stream = renderHook(
        () =>
          useWindowManagerStream({
            ...binding,
            registrationEpoch: 0,
            currentClient: client(1),
            enabled: true,
            afterRevision: 1,
            socketFactory: factory,
            onStatusChange: vi.fn(),
            onSnapshot,
            onClient: vi.fn(),
            onClientInvalidated: vi.fn(),
            onError,
          }),
        { wrapper: wrapper(queryClient) }
      );
      try {
        act(() => sockets[0]?.open());
        act(() => sockets[0]?.message(rawSnapshotFrame(1)));
        onSnapshot.mockClear();
        const event = rawEventFrame(scenario === "revision gap" ? 3 : 2);
        if (scenario === "different client") event.event.actor.id = "client:other";
        if (scenario === "different command") event.event.command_id = "window.open";
        act(() => sockets[0]?.message(event));
        if (scenario.startsWith("different") || scenario === "revision gap") {
          expect(read).toHaveBeenCalledOnce();
          return;
        }
        expect(read).not.toHaveBeenCalled();
        if (scenario.endsWith("during fallback")) {
          await act(() => vi.advanceTimersByTimeAsync(55));
          expect(read).toHaveBeenCalledOnce();
          if (scenario === "new fence during fallback") {
            const obsolete = read.mock.calls[0]?.[2];
            expect(obsolete?.aborted).toBe(false);
            act(() => sockets[0]?.message(rawSnapshotFrame(0)));
            expect(obsolete?.aborted).toBe(true);
            const replacement = deferred<WindowManagerSnapshot>();
            read.mockReturnValueOnce(replacement.promise);
            act(() => sockets[0]?.message(rawEventFrame(1)));
            const active = read.mock.calls[1]?.[2];
            expect(active?.aborted).toBe(false);
            await act(async () => fallback.resolve(snapshot(3)));
            expect(queryClient.getQueryData(key)).toMatchObject({ revision: 0 });
            expect(onSnapshot).toHaveBeenCalledExactlyOnceWith(
              expect.objectContaining({ revision: 0 })
            );
            act(() => sockets[0]?.message(rawEventFrame(1)));
            expect(read).toHaveBeenCalledTimes(2);
            expect(active?.aborted).toBe(false);
            await act(async () => replacement.resolve(snapshot(1)));
            expect(onSnapshot).toHaveBeenLastCalledWith(snapshot(1));
            expect(onError).not.toHaveBeenCalled();
            return;
          }
          queryClient.setQueryData(key, snapshot(2));
          trigger.commandCompleted({ commandId: "first" });
          if (scenario === "next command during fallback") {
            trigger.commandBegan({
              command: { id: "next", kind: "window.navigate", expectedRevision: 2 },
            });
            act(() => sockets[0]?.message(rawEventFrame(3)));
          }
          await act(async () => fallback.reject(new Error("late failure")));
          expect(onError).not.toHaveBeenCalled();
          expect(onSnapshot).toHaveBeenCalledExactlyOnceWith(snapshot(2));
          await act(() => vi.advanceTimersByTimeAsync(55));
          if (scenario === "next command during fallback") {
            expect(read).toHaveBeenCalledTimes(2);
            expect(onSnapshot).toHaveBeenLastCalledWith(snapshot(3));
          } else {
            expect(read).toHaveBeenCalledOnce();
          }
          return;
        }
        if (scenario === "command reply" || scenario === "next local command") {
          queryClient.setQueryData(key, snapshot(2));
          trigger.commandCompleted({ commandId: "first" });
          if (scenario === "next local command") {
            trigger.commandBegan({
              command: { id: "next", kind: "window.navigate", expectedRevision: 2 },
            });
            act(() => sockets[0]?.message(rawEventFrame(3)));
            expect(read).not.toHaveBeenCalled();
          }
        } else if (scenario === "later foreign event") {
          const next = rawEventFrame(3);
          next.event.actor.id = "client:other";
          act(() => sockets[0]?.message(next));
          expect(read).toHaveBeenCalledOnce();
        } else if (scenario === "fresh fence") {
          act(() => sockets[0]?.message(rawSnapshotFrame(1)));
        } else if (scenario === "unmount") {
          stream.unmount();
        } else {
          await act(async () => {
            await vi.advanceTimersByTimeAsync(35);
          });
          act(() => sockets[0]?.message(event));
          expect(read).not.toHaveBeenCalled();
          await act(() => vi.advanceTimersByTimeAsync(14));
          expect(read).not.toHaveBeenCalled();
          await act(() => vi.advanceTimersByTimeAsync(1));
          expect(read).toHaveBeenCalledOnce();
        }
        await act(async () => {
          await vi.advanceTimersByTimeAsync(60);
        });
        const fetches = ["later foreign event", "next local command", "lost reply"].includes(
          scenario
        );
        expect(read).toHaveBeenCalledTimes(fetches ? 1 : 0);
        if (scenario === "command reply")
          expect(onSnapshot).toHaveBeenCalledExactlyOnceWith(snapshot(2));
        if (fetches) expect(queryClient.getQueryData(key)).toMatchObject({ revision: 3 });
      } finally {
        if (scenario !== "unmount") stream.unmount();
        trigger.bindingUnbound();
        read.mockReset();
      }
    }
  );

  function navigationReply(revision: number) {
    const { snapshot } = rawSnapshotFrame(revision);
    const route = { pathname: "/loops", search: { page: revision } };
    snapshot.windows["window:main"].route = route;
    const result = parseWindowManagerCommandResult({
      snapshot,
      applied: true,
      changes: { window_ids: ["window:main"] },
    });
    return { route, result };
  }

  function startCommandStream() {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    const binding = {
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
    };
    const key = windowManagerKeys.snapshot(binding.workspaceId, binding.profileId);
    queryClient.setQueryData(
      windowManagerKeys.config(binding.workspaceId, binding.clientId, binding.profileId),
      SETTINGS_SECTION
    );
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.start();
    runtime.bind(binding);
    runtime.setClient(client(1));
    const { factory, sockets } = createSocketFactory();
    const read = vi.mocked(fetchWindowManagerSnapshot);
    const onSnapshot = vi.fn<(value: WindowManagerSnapshot) => void>(() =>
      runtime.setLoadError(null)
    );
    const onError = vi.fn<UseWindowManagerStreamOptions["onError"]>(error =>
      runtime.setLoadError(error instanceof Error ? error : new Error(error.error))
    );
    const stream = renderHook(
      () =>
        useWindowManagerStream({
          ...binding,
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 0,
          socketFactory: factory,
          onStatusChange: status => runtime.setConnectionStatus(status),
          onNavigationEvent: runtime.navigationEvents.receive,
          onSnapshot,
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError,
        }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => sockets[0]?.open());
    const send = (frame: unknown) => act(() => sockets[0]?.message(frame));
    send(rawSnapshotFrame(1));
    expect(windowManagerCommandsAvailable(runtime.getState())).toBe(true);
    onSnapshot.mockClear();

    // Run the real command queue and Query writer. Only the network responses are held.
    function queueNavigation(revision: number) {
      const reply = deferred<WindowManagerCommandResult>();
      vi.mocked(executeWindowManagerCommand).mockReturnValueOnce(reply.promise);
      const { route, result } = navigationReply(revision);
      const command = runtime.navigateWindow("window:main", route, "replace", "confirmed");
      expect(command.accepted).toBe(true);
      return async () => {
        await act(async () => {
          reply.resolve(result);
          expect(await command.completion).toBe(true);
        });
      };
    }

    return {
      runtime,
      read,
      onSnapshot,
      onError,
      send,
      queueNavigation,
      current: () => queryClient.getQueryData<WindowManagerSnapshot>(key),
      dispose() {
        stream.unmount();
        runtime.unbind();
        runtime.stop();
        read.mockReset();
        vi.mocked(executeWindowManagerCommand).mockReset();
        queryClient.clear();
      },
    };
  }

  it.each(["event first", "snapshot first", "fresh fence"])(
    "Should pair a local navigate event with its visible snapshot before the reply (%s)",
    async order => {
      const { runtime, send, read, current, dispose, onError } = startCommandStream();
      const reply = deferred<WindowManagerCommandResult>();
      vi.mocked(executeWindowManagerCommand).mockReturnValueOnce(reply.promise);
      const { route, result } = navigationReply(2);
      const command = runtime.navigateWindow("window:main", route, "replace", "confirmed");
      const notify = vi.fn();
      const observation = command.observeNavigation?.(notify);
      try {
        await act(() => vi.advanceTimersByTimeAsync(0));
        const event = rawEventFrame(2);
        event.event.changes = { window_ids: ["window:main"] };
        read.mockResolvedValueOnce(result.snapshot);
        if (order === "snapshot first") {
          // An independent HTTP refresh can reach Query before the socket announces this commit.
          await act(async () => {
            expect(await runtime.refreshSnapshot()).toBe(true);
          });
          expect(current()?.revision).toBe(2);
          expect(notify).not.toHaveBeenCalled();
          expect(observation?.visible(false)).toBe(false);
          send(event);
        } else {
          send(event);
          expect(observation?.visible(false)).toBe(false);
          if (order === "fresh fence") {
            const fence = rawSnapshotFrame(2);
            fence.snapshot.windows["window:main"].route = route;
            send(fence);
          } else await act(() => vi.advanceTimersByTimeAsync(50));
        }
        expect(notify).toHaveBeenCalledOnce();
        expect(current()?.revision).toBe(2);
        expect(observation?.visible(false)).toBe(order !== "fresh fence");
        await act(async () => {
          reply.resolve(result);
          expect(await command.completion).toBe(true);
          await vi.advanceTimersByTimeAsync(50);
        });
        expect(read).toHaveBeenCalledTimes(order === "fresh fence" ? 0 : 1);
        expect(onError).not.toHaveBeenCalled();
      } finally {
        observation?.unsubscribe();
        dispose();
      }
    }
  );

  it.each(["reply before deadline", "reply past deadline", "higher heartbeat"])(
    "Should keep the original deadline when a heartbeat repeats a pending event (%s)",
    async scenario => {
      const { queueNavigation, send, onSnapshot, onError, read, current, dispose } =
        startCommandStream();
      const higher = scenario === "higher heartbeat";
      const revision = higher ? 3 : 2;
      const expectedReads = scenario === "reply before deadline" ? 0 : 1;
      try {
        await act(() => vi.advanceTimersByTimeAsync(WINDOW_MANAGER_HEARTBEAT_INTERVAL_MS - 35));
        const reply = queueNavigation(2);
        await act(() => vi.advanceTimersByTimeAsync(0));
        send(rawEventFrame(2));
        await act(() => vi.advanceTimersByTimeAsync(35));
        expect(read).not.toHaveBeenCalled();
        // A higher heartbeat is the recovery signal when the client missed event 3.
        read.mockResolvedValueOnce(navigationReply(revision).result.snapshot);
        send(rawHeartbeatFrame(revision));
        expect(read).toHaveBeenCalledTimes(higher ? 1 : 0);
        await act(() => vi.advanceTimersByTimeAsync(14));
        if (!higher) expect(read).not.toHaveBeenCalled();
        if (scenario === "reply before deadline") await reply();
        await act(() => vi.advanceTimersByTimeAsync(1));
        expect(read).toHaveBeenCalledTimes(expectedReads);
        expect(current()?.revision).toBe(revision);
        expect(onSnapshot).toHaveBeenCalledExactlyOnceWith(current());
        if (scenario !== "reply before deadline") await reply();
        await act(() => vi.advanceTimersByTimeAsync(50));
        expect(current()?.revision).toBe(revision);
        expect(onSnapshot).toHaveBeenCalledOnce();
        expect(read).toHaveBeenCalledTimes(expectedReads);
        expect(onError).not.toHaveBeenCalled();
      } finally {
        dispose();
      }
    }
  );

  it.each(["covered", "higher revision pending"])(
    "Should recover layout commands at the failed fallback's retry deadline (%s)",
    async scenario => {
      const { queueNavigation, send, onSnapshot, runtime, read, current, dispose } =
        startCommandStream();
      const higher = scenario === "higher revision pending";
      try {
        const failure = new Error("Layout temporarily unavailable");
        read
          .mockRejectedValueOnce(failure)
          .mockResolvedValueOnce(navigationReply(3).result.snapshot);
        await act(() => vi.advanceTimersByTimeAsync(WINDOW_MANAGER_HEARTBEAT_INTERVAL_MS - 50));
        const reply = queueNavigation(2);
        await act(() => vi.advanceTimersByTimeAsync(0));
        send(rawEventFrame(2));
        await act(() => vi.advanceTimersByTimeAsync(50));
        expect(runtime.getState().loadError).toBe(failure);
        expect(windowManagerCommandsAvailable(runtime.getState())).toBe(false);
        if (higher) send(rawEventFrame(3));
        await reply();
        send(rawHeartbeatFrame(higher ? 3 : 2));
        await act(() => vi.advanceTimersByTimeAsync(499));
        expect(read).toHaveBeenCalledOnce();
        expect(onSnapshot).not.toHaveBeenCalled();
        expect(current()?.revision).toBe(2);
        expect(windowManagerCommandsAvailable(runtime.getState())).toBe(false);
        await act(() => vi.advanceTimersByTimeAsync(1));
        expect(read).toHaveBeenCalledTimes(higher ? 2 : 1);
        expect(current()?.revision).toBe(higher ? 3 : 2);
        expect(onSnapshot).toHaveBeenCalledExactlyOnceWith(current());
        expect(runtime.getState().loadError).toBeNull();
        expect(windowManagerCommandsAvailable(runtime.getState())).toBe(true);
      } finally {
        dispose();
      }
    }
  );

  it.each([
    "event during resync",
    "missed event during resync",
    "stale resync before retry",
    "failed resync before retry",
    "retry before stale resync",
  ])(
    "Should publish one covering command reply across heartbeat recovery and retry (%s)",
    async recovery => {
      const { queueNavigation, send, onSnapshot, runtime, read, current, dispose } =
        startCommandStream();
      const failure = new Error("Layout temporarily unavailable");
      const resync = deferred<WindowManagerSnapshot>();
      read.mockRejectedValueOnce(failure).mockReturnValueOnce(resync.promise);
      try {
        await act(() => vi.advanceTimersByTimeAsync(WINDOW_MANAGER_HEARTBEAT_INTERVAL_MS - 55));
        // Rapid input queues while the layout is live. HTTP can outrun the ordered socket.
        const reply2 = queueNavigation(2);
        const reply3 = queueNavigation(3);
        const reply4 = queueNavigation(4);
        await act(() => vi.advanceTimersByTimeAsync(0));
        send(rawEventFrame(2));
        await act(() => vi.advanceTimersByTimeAsync(55));
        expect(runtime.getState().loadError).toBe(failure);
        expect(windowManagerCommandsAvailable(runtime.getState())).toBe(false);
        await reply2();
        await reply3();
        expect(current()?.revision).toBe(3);
        send(rawHeartbeatFrame(2));
        const signal = read.mock.calls[1]?.[2];
        expect(signal?.aborted).toBe(false);
        await reply4();
        expect(current()?.revision).toBe(4);
        expect(onSnapshot).not.toHaveBeenCalled();
        const catchUp =
          recovery === "event during resync" || recovery === "missed event during resync";
        if (catchUp) {
          send(rawEventFrame(3));
          expect(signal?.aborted).toBe(false);
          if (recovery === "missed event during resync") {
            // The next ping advertises event 4 even if that event did not reach the client.
            await act(() => vi.advanceTimersByTimeAsync(WINDOW_MANAGER_HEARTBEAT_INTERVAL_MS));
            send(rawHeartbeatFrame(4));
          } else {
            send(rawEventFrame(4));
          }
          expect(signal?.aborted).toBe(true);
          expect(onSnapshot).toHaveBeenCalledExactlyOnceWith(current());
        } else if (recovery === "retry before stale resync") {
          await act(() => vi.advanceTimersByTimeAsync(500));
          expect(onSnapshot).toHaveBeenCalledExactlyOnceWith(current());
        }
        if (recovery === "failed resync before retry") {
          await act(async () => resync.reject(new Error("obsolete heartbeat read")));
        } else {
          await act(async () => resync.resolve(navigationReply(3).result.snapshot));
        }
        expect(current()?.revision).toBe(4);
        expect(onSnapshot).toHaveBeenCalledExactlyOnceWith(current());
        expect(runtime.getState().loadError).toBeNull();
        expect(windowManagerCommandsAvailable(runtime.getState())).toBe(true);
        if (!catchUp) {
          send(rawEventFrame(3));
          send(rawEventFrame(4));
        }
        await act(() => vi.advanceTimersByTimeAsync(500));
        expect(onSnapshot).toHaveBeenCalledOnce();
        const next = queueNavigation(5);
        await act(() => vi.advanceTimersByTimeAsync(0));
        send(rawEventFrame(5));
        await next();
        await act(() => vi.advanceTimersByTimeAsync(50));
        expect(runtime.getState().hydration).toBe("live");
        expect(onSnapshot).toHaveBeenCalledTimes(2);
        expect(onSnapshot).toHaveBeenLastCalledWith(current());
        expect(read).toHaveBeenCalledTimes(2);
      } finally {
        dispose();
      }
    }
  );

  it("Should serialize burst refreshes until Query reaches the highest announced revision", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:test", "marketing"),
      snapshot(1)
    );
    const { factory, sockets } = createSocketFactory();
    const revisionTwo = deferred<WindowManagerSnapshot>();
    const revisionThree = deferred<WindowManagerSnapshot>();
    vi.mocked(fetchWindowManagerSnapshot)
      .mockReturnValueOnce(revisionTwo.promise)
      .mockReturnValueOnce(revisionThree.promise);

    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 1,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );

    act(() => sockets[0]?.message(rawEventFrame(2)));
    expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();
    act(() => sockets[0]?.message(rawEventFrame(3)));
    expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();

    await act(async () => revisionTwo.resolve(snapshot(2)));
    expect(fetchWindowManagerSnapshot).toHaveBeenCalledTimes(2);
    expect(
      queryClient.getQueryData<WindowManagerSnapshot>(
        windowManagerKeys.snapshot("workspace:test", "marketing")
      )?.revision
    ).toBe(2);

    await act(async () => revisionThree.resolve(snapshot(3)));
    expect(
      queryClient.getQueryData<WindowManagerSnapshot>(
        windowManagerKeys.snapshot("workspace:test", "marketing")
      )?.revision
    ).toBe(3);
  });

  it("Should accept only newer bound-client frames and recover only explicit missing clients", () => {
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    const onClient = vi.fn();
    const onClientInvalidated = vi.fn();

    const { rerender } = renderHook(
      ({
        currentClient,
        registrationEpoch,
      }: {
        currentClient: WindowManagerClientView;
        registrationEpoch: number;
      }) =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch,
          currentClient,
          enabled: true,
          afterRevision: 1,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient,
          onClientInvalidated,
          onError: vi.fn(),
        }),
      {
        initialProps: { currentClient: client(2), registrationEpoch: 0 },
        wrapper: wrapper(queryClient),
      }
    );

    act(() => {
      sockets[0]?.message(rawClientFrame(2));
      sockets[0]?.message(rawClientFrame(3, "client:peer"));
      sockets[0]?.message(rawClientFrame(3));
    });
    expect(onClient).toHaveBeenCalledOnce();
    expect(onClient).toHaveBeenCalledWith(expect.objectContaining(client(3)));

    act(() => sockets[0]?.fail());
    expect(onClientInvalidated).not.toHaveBeenCalled();

    act(() => {
      sockets[0]?.message({
        type: "error",
        error: {
          error: "client not found",
          code: "window_manager_client_not_found",
          workspace_id: "workspace:test",
        },
      });
      sockets[0]?.message({
        type: "error",
        error: {
          error: "client not found",
          code: "window_manager_client_not_found",
          workspace_id: "workspace:test",
        },
      });
      sockets[0]?.fail();
    });
    expect(onClientInvalidated).toHaveBeenCalledOnce();

    onClient.mockClear();
    rerender({ currentClient: client(1), registrationEpoch: 1 });
    act(() => sockets[1]?.message(rawClientFrame(2)));
    expect(onClient).toHaveBeenCalledOnce();
    expect(onClient).toHaveBeenCalledWith(expect.objectContaining(client(2)));
  });

  it("Should retry a failed snapshot refresh until Query reaches the announced revision", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:test", "marketing"),
      snapshot(1)
    );
    const { factory, sockets } = createSocketFactory();
    const onError = vi.fn();
    vi.mocked(fetchWindowManagerSnapshot)
      .mockRejectedValueOnce(new Error("temporary read failure"))
      .mockResolvedValueOnce(snapshot(3));

    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 1,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError,
        }),
      { wrapper: wrapper(queryClient) }
    );

    act(() => sockets[0]?.message(rawEventFrame(3)));
    await act(async () => {
      await Promise.resolve();
    });
    expect(onError).toHaveBeenCalledWith(new Error("temporary read failure"));
    expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();

    await act(() => vi.advanceTimersByTimeAsync(500));

    expect(fetchWindowManagerSnapshot).toHaveBeenCalledTimes(2);
    expect(
      queryClient.getQueryData<WindowManagerSnapshot>(
        windowManagerKeys.snapshot("workspace:test", "marketing")
      )?.revision
    ).toBe(3);
  });

  it("Should abort an in-flight snapshot refresh when the binding is disposed", () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:test", "marketing"),
      snapshot(1)
    );
    const { factory, sockets } = createSocketFactory();
    const pending = deferred<WindowManagerSnapshot>();
    vi.mocked(fetchWindowManagerSnapshot).mockReturnValueOnce(pending.promise);

    const { unmount } = renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 1,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );

    act(() => sockets[0]?.message(rawEventFrame(2)));
    const signal = vi.mocked(fetchWindowManagerSnapshot).mock.calls[0]?.[2];
    expect(signal?.aborted).toBe(false);

    unmount();

    expect(signal?.aborted).toBe(true);
  });

  it.each([false, true])(
    "Should return one client result before disconnect: %s",
    async disconnect => {
      // Invariant: a completed scope-changing command replies once before its stream is closed.
      // Owner: stream protocol; canonical suite: this existing terminal-result case.
      const queryClient = new QueryClient();
      const { factory, sockets } = createSocketFactory();
      const onClientCommand = vi.fn<WindowManagerClientCommandExecutor>(async (_command, reply) => {
        if (disconnect) {
          reply({ opened: true });
          unmount();
        }
        return { opened: true };
      });

      const { unmount } = renderHook(
        () =>
          useWindowManagerStream({
            workspaceId: "workspace:test",
            profileId: "marketing",
            clientId: "client:web",
            registrationEpoch: 0,
            currentClient: client(1),
            enabled: true,
            afterRevision: 1,
            socketFactory: factory,
            onStatusChange: vi.fn(),
            onSnapshot: vi.fn(),
            onClient: vi.fn(),
            onClientCommand,
            onClientInvalidated: vi.fn(),
            onError: vi.fn(),
          }),
        { wrapper: wrapper(queryClient) }
      );

      act(() =>
        sockets[0]?.message({
          type: "client_command",
          workspace_id: "workspace:test",
          command_id: "invocation-a",
          op: "palette.open",
          payload: { args: {} },
        })
      );

      expect(sockets[0]?.send).toHaveBeenNthCalledWith(
        1,
        JSON.stringify({ type: "client_command_ack", command_id: "invocation-a" })
      );
      await waitFor(() => expect(sockets[0]?.send).toHaveBeenCalledTimes(2));
      expect(sockets[0]?.send).toHaveBeenNthCalledWith(
        2,
        JSON.stringify({
          type: "client_command_result",
          command_id: "invocation-a",
          result: { opened: true },
        })
      );
      expect(onClientCommand).toHaveBeenCalledWith(
        { commandId: "invocation-a", op: "palette.open", payload: { args: {} } },
        expect.any(Function)
      );
      if (disconnect) expect(sockets[0]?.close).toHaveBeenCalledOnce();
    }
  );

  it("Should acknowledge a rejected client command and write its error result", async () => {
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    const onClientCommand = vi.fn().mockRejectedValueOnce(new Error("palette is busy"));

    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 1,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientCommand,
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );

    act(() =>
      sockets[0]?.message({
        type: "client_command",
        workspace_id: "workspace:test",
        command_id: "invocation-b",
        op: "palette.open",
        payload: { args: {} },
      })
    );

    expect(sockets[0]?.send).toHaveBeenNthCalledWith(
      1,
      JSON.stringify({ type: "client_command_ack", command_id: "invocation-b" })
    );
    await waitFor(() => expect(sockets[0]?.send).toHaveBeenCalledTimes(2));
    expect(sockets[0]?.send).toHaveBeenNthCalledWith(
      2,
      JSON.stringify({
        type: "client_command_result",
        command_id: "invocation-b",
        error: "palette is busy",
      })
    );
  });

  it("Should ignore client commands whose frame workspace does not match the bound workspace", () => {
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    const onClientCommand = vi.fn();

    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 1,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientCommand,
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );

    act(() =>
      sockets[0]?.message({
        type: "client_command",
        workspace_id: "workspace:other",
        command_id: "invocation-foreign",
        op: "palette.open",
        payload: { args: {} },
      })
    );

    expect(onClientCommand).not.toHaveBeenCalled();
    expect(sockets[0]?.send).not.toHaveBeenCalled();
  });

  it("Should debounce client context refreshes over the bound socket", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    const initialContext: WindowManagerClientContextInput = {
      scopeGlobal: false,
      focusedSessionState: null,
      workspaceTrusted: true,
      destinationIntent: null,
      globalShortcuts: [],
    };

    const { rerender } = renderHook(
      ({ clientContext }: { clientContext: WindowManagerClientContextInput }) =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          clientContext,
          enabled: true,
          afterRevision: 1,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { initialProps: { clientContext: initialContext }, wrapper: wrapper(queryClient) }
    );

    act(() => sockets[0]?.open());
    rerender({
      clientContext: { ...initialContext, focusedSessionState: "waiting" },
    });
    rerender({
      clientContext: {
        ...initialContext,
        scopeGlobal: true,
        focusedSessionState: "running",
        destinationIntent: { pathname: "/sessions/session-a", search: {} },
      },
    });

    await act(() => vi.advanceTimersByTimeAsync(74));
    expect(sockets[0]?.send).not.toHaveBeenCalled();
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(sockets[0]?.send).toHaveBeenCalledOnce();
    expect(sockets[0]?.send).toHaveBeenCalledWith(
      JSON.stringify({
        type: "client_context",
        context: {
          scope_global: true,
          focused_session_state: "running",
          workspace_trusted: true,
          destination_intent: { pathname: "/sessions/session-a", search: {} },
          global_shortcuts: [],
        },
      })
    );
  });

  it("Should refetch when a heartbeat announces a revision the cache never received", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    vi.mocked(fetchWindowManagerSnapshot).mockResolvedValue(snapshot(6));
    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 0,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => sockets[0]?.open());
    act(() => sockets[0]?.message(rawSnapshotFrame(5)));

    act(() =>
      sockets[0]?.message({ type: "heartbeat", workspace_id: "workspace:test", revision: 5 })
    );
    expect(fetchWindowManagerSnapshot).not.toHaveBeenCalled();

    act(() =>
      sockets[0]?.message({ type: "heartbeat", workspace_id: "workspace:test", revision: 6 })
    );
    await act(() => vi.advanceTimersByTimeAsync(0));

    expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();
    expect(
      queryClient.getQueryData<WindowManagerSnapshot>(
        windowManagerKeys.snapshot("workspace:test", "marketing")
      )?.revision
    ).toBe(6);
    expect(factory).toHaveBeenCalledOnce();
  });

  it("Should replace the cache from a fence behind it after the authority resets", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:test", "marketing"),
      snapshot(102)
    );
    const { factory, sockets } = createSocketFactory();
    vi.mocked(fetchWindowManagerSnapshot).mockResolvedValue(snapshot(1));
    const onSnapshot = vi.fn();
    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 102,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot,
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => sockets[0]?.open());
    act(() => sockets[0]?.message(rawSnapshotFrame(0)));

    expect(
      queryClient.getQueryData<WindowManagerSnapshot>(
        windowManagerKeys.snapshot("workspace:test", "marketing")
      )?.revision
    ).toBe(0);
    expect(onSnapshot).toHaveBeenLastCalledWith(expect.objectContaining({ revision: 0 }));

    act(() => sockets[0]?.message(rawEventFrame(1)));
    await act(() => vi.advanceTimersByTimeAsync(0));

    expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();
    expect(
      queryClient.getQueryData<WindowManagerSnapshot>(
        windowManagerKeys.snapshot("workspace:test", "marketing")
      )?.revision
    ).toBe(1);
  });

  it("Should replace the cache from a fence at the same revision after the authority migrated", () => {
    const queryClient = new QueryClient();
    const stale = snapshot(7);
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), {
      ...stale,
      desktops: [
        ...stale.desktops,
        {
          id: "desktop:stale",
          name: "Stale",
          order: 1,
          tabs: [],
          activeTabId: "",
        },
      ],
    });
    const { factory, sockets } = createSocketFactory();
    const onSnapshot = vi.fn();
    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 7,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot,
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => sockets[0]?.open());
    act(() => sockets[0]?.message(rawSnapshotFrame(7)));

    const cached = queryClient.getQueryData<WindowManagerSnapshot>(
      windowManagerKeys.snapshot("workspace:test", "marketing")
    );
    expect(cached?.revision).toBe(7);
    expect(cached?.desktops.map(desktop => desktop.id)).toEqual(["desktop:main"]);
    expect(onSnapshot).toHaveBeenLastCalledWith(expect.objectContaining({ revision: 7 }));
  });

  it("Should apply same-revision snapshot frames that only change the migration status [US-017]", () => {
    // Acknowledging or a failed retry republishes the snapshot without advancing the revision.
    const queryClient = new QueryClient();
    const key = windowManagerKeys.snapshot("workspace:test", "marketing");
    queryClient.setQueryData(key, {
      ...snapshot(7),
      migration: {
        state: "migrated",
        fromVersion: 5,
        at: null,
        acknowledged: false,
        summary: null,
        error: null,
        failureRevision: null,
      },
    });
    const { factory, sockets } = createSocketFactory();
    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 7,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => sockets[0]?.open());

    act(() => sockets[0]?.message(rawSnapshotFrame(7)));
    expect(queryClient.getQueryData<WindowManagerSnapshot>(key)?.migration).toBeNull();

    act(() =>
      sockets[0]?.message(
        rawSnapshotFrame(7, {
          state: "failed",
          acknowledged: false,
          error: { code: "window_manager_invalid_snapshot", message: "bad tree" },
          failure_revision: 4,
        })
      )
    );
    expect(queryClient.getQueryData<WindowManagerSnapshot>(key)).toMatchObject({
      revision: 7,
      migration: { state: "failed", acknowledged: false, failureRevision: 4 },
    });
  });

  function startHeartbeatResync(announced: number) {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    const key = windowManagerKeys.snapshot("workspace:test", "marketing");
    const { factory, sockets } = createSocketFactory();
    const resync = deferred<WindowManagerSnapshot>();
    const read = vi.mocked(fetchWindowManagerSnapshot).mockReturnValueOnce(resync.promise);
    const onSnapshot = vi.fn<(value: WindowManagerSnapshot) => void>();
    const onError = vi.fn();
    const stream = renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 0,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot,
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError,
        }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => sockets[0]?.open());
    act(() => sockets[0]?.message(rawSnapshotFrame(announced)));
    onSnapshot.mockClear();
    // HTTP has advanced Query since the fence. The socket still repeats that fence.
    queryClient.setQueryData(key, snapshot(5));
    act(() => sockets[0]?.message(rawHeartbeatFrame(announced)));
    return {
      queryClient,
      key,
      sockets,
      factory,
      resync,
      read,
      onSnapshot,
      onError,
      dispose() {
        stream.unmount();
        read.mockReset();
        queryClient.clear();
      },
    };
  }

  it.each(["restart", "new fence", "resync first", "refresh first", "event after restart"])(
    "Should honor a lower heartbeat fence without losing a later layout event (%s)",
    async scenario => {
      const restarted = scenario === "restart" || scenario === "event after restart";
      const { queryClient, key, sockets, resync, read, onSnapshot, dispose } = startHeartbeatResync(
        restarted ? 2 : 4
      );
      const refresh = deferred<WindowManagerSnapshot>();
      try {
        expect(read).toHaveBeenCalledOnce();
        if (scenario === "new fence") {
          const signal = read.mock.calls[0]?.[2];
          expect(signal?.aborted).toBe(false);
          act(() => sockets[0]?.message(rawSnapshotFrame(6)));
          expect(signal?.aborted).toBe(true);
          await act(async () => resync.resolve(snapshot(5)));
          expect(queryClient.getQueryData(key)).toMatchObject({ revision: 6 });
          expect(onSnapshot).toHaveBeenCalledExactlyOnceWith(
            expect.objectContaining({ revision: 6 })
          );
          return;
        }
        if (scenario === "restart") {
          await act(async () => resync.resolve(snapshot(2)));
          expect(queryClient.getQueryData(key)).toMatchObject({ revision: 2 });
          expect(read).toHaveBeenCalledOnce();
          return;
        }

        const revision = restarted ? 3 : 6;
        if (!restarted) act(() => sockets[0]?.message(rawEventFrame(5)));
        read.mockReturnValueOnce(refresh.promise);
        const event = rawEventFrame(revision);
        event.event.actor.id = "client:peer";
        act(() => sockets[0]?.message(event));
        if (scenario === "refresh first") {
          await act(async () => refresh.resolve(snapshot(revision)));
          expect(queryClient.getQueryData(key)).toMatchObject({ revision });
        }
        await act(async () => resync.resolve(snapshot(restarted ? 2 : 5)));
        expect(read).toHaveBeenCalledTimes(2);
        if (scenario !== "refresh first") {
          await act(async () => refresh.resolve(snapshot(revision)));
        }
        expect(queryClient.getQueryData(key)).toMatchObject({ revision });
        expect(onSnapshot).toHaveBeenLastCalledWith(expect.objectContaining({ revision }));
      } finally {
        dispose();
      }
    }
  );

  it.each([
    { result: "older", revision: 5 },
    { result: "equal", revision: 6 },
    { result: "newer", revision: 7 },
    { result: "failed", revision: null },
  ])(
    "Should reconcile a command reply before its socket event with a $result heartbeat read",
    async ({ revision }) => {
      const { queryClient, key, sockets, resync, read, onSnapshot, onError, dispose } =
        startHeartbeatResync(4);
      try {
        expect(read).toHaveBeenCalledOnce();
        // The command HTTP response writes directly to Query. Its event is still in flight.
        const reply = queryClient.setQueryData(key, { ...snapshot(6), closedEntryCount: 1 });
        if (revision === null) {
          await act(async () => resync.reject(new Error("obsolete heartbeat read")));
        } else {
          await act(async () => resync.resolve(snapshot(revision)));
        }

        const current = queryClient.getQueryData(key);
        expect(onSnapshot).toHaveBeenCalledOnce();
        if (revision === 7) {
          expect(current).toEqual(snapshot(7));
          expect(onSnapshot).toHaveBeenCalledWith(snapshot(7));
        } else {
          expect(current).toBe(reply);
          expect(onSnapshot.mock.calls[0]?.[0]).toBe(reply);
        }
        expect(onError).not.toHaveBeenCalled();
        expect(sockets[0]?.close).not.toHaveBeenCalled();
        act(() => sockets[0]?.message(rawEventFrame(5)));
        act(() => sockets[0]?.message(rawEventFrame(6)));
        expect(read).toHaveBeenCalledOnce();
        expect(onSnapshot).toHaveBeenCalledOnce();
      } finally {
        dispose();
      }
    }
  );

  it.each(["read", "reply subscriber", "newer snapshot subscriber"])(
    "Should reconnect when a heartbeat resync fails at the %s",
    async failure => {
      const { queryClient, key, sockets, factory, resync, onSnapshot, onError, dispose } =
        startHeartbeatResync(4);
      try {
        const readError = new Error("heartbeat read failed");
        const subscriberError = new Error("could not apply snapshot");
        if (failure !== "read") {
          queryClient.setQueryData(key, snapshot(6));
          onSnapshot.mockImplementationOnce(() => {
            throw subscriberError;
          });
        }
        if (failure === "newer snapshot subscriber") {
          await act(async () => resync.resolve(snapshot(7)));
        } else {
          await act(async () => resync.reject(readError));
        }
        expect(onError).toHaveBeenCalledExactlyOnceWith(
          failure === "read" ? readError : subscriberError
        );
        expect(sockets[0]?.close).toHaveBeenCalledOnce();
        await act(() => vi.advanceTimersByTimeAsync(windowManagerReconnectDelay(0)));
        expect(factory).toHaveBeenCalledTimes(2);
      } finally {
        dispose();
      }
    }
  );

  it("Should reconnect after a frame handler throws while heartbeats repeat the cached revision [#1543]", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    queryClient.setQueryData(
      windowManagerKeys.config("workspace:test", "client:web", "marketing"),
      SETTINGS_SECTION
    );
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.start();
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient(client(1));
    const { factory, sockets } = createSocketFactory();
    const subscriberFailure = new Error("Subscriber failed to apply the frame.");
    // The same wiring useDesktopChrome gives the stream: errors degrade, snapshots clear.
    const onClient = vi.fn().mockImplementationOnce(() => {
      throw subscriberFailure;
    });
    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 0,
          socketFactory: factory,
          onStatusChange: status => runtime.setConnectionStatus(status),
          onSnapshot: () => runtime.setLoadError(null),
          onClient,
          onClientInvalidated: vi.fn(),
          onError: error =>
            runtime.setLoadError(error instanceof Error ? error : new Error(error.error)),
        }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => sockets[0]?.open());
    act(() => sockets[0]?.message(rawSnapshotFrame(5)));
    expect(runtime.getState().hydration).toBe("live");
    expect(windowManagerCommandsAvailable(runtime.getState())).toBe(true);

    act(() => sockets[0]?.message(rawClientFrame(2)));

    expect(onClient).toHaveBeenCalledOnce();
    expect(runtime.getState().hydration).toBe("degraded");
    expect(runtime.getState().loadError).toBe(subscriberFailure);
    expect(sockets[0]?.close).toHaveBeenCalledOnce();

    // Heartbeats at the cached revision keep arriving and announce nothing to refetch.
    act(() =>
      sockets[0]?.message({ type: "heartbeat", workspace_id: "workspace:test", revision: 5 })
    );
    expect(fetchWindowManagerSnapshot).not.toHaveBeenCalled();
    expect(runtime.getState().hydration).toBe("degraded");

    await act(() => vi.advanceTimersByTimeAsync(windowManagerReconnectDelay(0)));
    expect(factory).toHaveBeenCalledTimes(2);
    expect(factory).toHaveBeenLastCalledWith(
      "/api/workspaces/workspace%3Atest/window-manager/stream?after_revision=5&client_id=client%3Aweb&profile=marketing"
    );
    act(() => sockets[1]?.open());
    // The fence replays the client view whose subscriber failed; it is delivered again.
    act(() => sockets[1]?.message({ ...rawSnapshotFrame(5), client: rawClientFrame(2).client }));

    expect(onClient).toHaveBeenCalledTimes(2);
    expect(onClient).toHaveBeenLastCalledWith(
      expect.objectContaining({ clientId: "client:web", presentationRevision: 2 })
    );
    expect(runtime.getState().loadError).toBeNull();
    expect(runtime.getState().hydration).toBe("live");
    expect(runtime.getState().connectionStatus).toBe("connected");
    expect(windowManagerCommandsAvailable(runtime.getState())).toBe(true);
    runtime.stop();
  });

  it("Should reconnect when applying a refreshed snapshot fails after the cache advanced [#1543]", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    vi.mocked(fetchWindowManagerSnapshot).mockResolvedValue(snapshot(6));
    const subscriberFailure = new Error("Subscriber failed to apply the snapshot.");
    const onError = vi.fn();
    // The stream fence applies cleanly; the refreshed snapshot's subscriber throws.
    let snapshots = 0;
    const onSnapshot = vi.fn(() => {
      snapshots += 1;
      if (snapshots === 2) throw subscriberFailure;
    });
    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 0,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot,
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError,
        }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => sockets[0]?.open());
    act(() => sockets[0]?.message(rawSnapshotFrame(5)));

    act(() =>
      sockets[0]?.message({ type: "heartbeat", workspace_id: "workspace:test", revision: 6 })
    );
    await act(() => vi.advanceTimersByTimeAsync(0));

    expect(onError).toHaveBeenCalledExactlyOnceWith(subscriberFailure);
    expect(sockets[0]?.close).toHaveBeenCalledOnce();
    await act(() => vi.advanceTimersByTimeAsync(windowManagerReconnectDelay(0)));
    expect(factory).toHaveBeenCalledTimes(2);
    expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();
  });

  it("Should stay idle before the first stream attempt and report a later stop as disconnected", () => {
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    const onStatusChange = vi.fn();
    const props = (clientId: string | null) => ({
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId,
      registrationEpoch: 0,
      currentClient: clientId === null ? null : client(1),
      enabled: true,
      afterRevision: 0,
      socketFactory: factory,
      onStatusChange,
      onSnapshot: vi.fn(),
      onClient: vi.fn(),
      onClientInvalidated: vi.fn(),
      onError: vi.fn(),
    });
    const { rerender } = renderHook(
      ({ clientId }: { clientId: string | null }) => useWindowManagerStream(props(clientId)),
      { wrapper: wrapper(queryClient), initialProps: { clientId: null as string | null } }
    );
    // Registration pending: no stream attempted yet, so there is nothing to report.
    expect(onStatusChange).toHaveBeenLastCalledWith("idle");
    expect(onStatusChange).not.toHaveBeenCalledWith("disconnected");

    rerender({ clientId: "client:web" });
    act(() => sockets[0]?.open());
    act(() => sockets[0]?.message(rawSnapshotFrame(5)));
    expect(onStatusChange).toHaveBeenLastCalledWith("connected");

    // The client is lost and re-registers: that stop is a real disconnect.
    rerender({ clientId: null });
    expect(onStatusChange).toHaveBeenLastCalledWith("disconnected");
  });

  it("Should drop a silent socket after the stall window and reconnect", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    const onStatusChange = vi.fn();
    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 0,
          socketFactory: factory,
          onStatusChange,
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => sockets[0]?.open());
    act(() => sockets[0]?.message(rawSnapshotFrame(5)));

    await act(() => vi.advanceTimersByTimeAsync(WINDOW_MANAGER_STREAM_STALL_MS - 1));
    expect(factory).toHaveBeenCalledOnce();

    act(() =>
      sockets[0]?.message({ type: "heartbeat", workspace_id: "workspace:test", revision: 5 })
    );
    await act(() => vi.advanceTimersByTimeAsync(WINDOW_MANAGER_STREAM_STALL_MS - 1));
    expect(factory).toHaveBeenCalledOnce();

    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(sockets[0]?.close).toHaveBeenCalledOnce();
    expect(onStatusChange).toHaveBeenLastCalledWith("reconnecting");
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(factory).toHaveBeenCalledTimes(2);
    expect(factory).toHaveBeenLastCalledWith(
      "/api/workspaces/workspace%3Atest/window-manager/stream?after_revision=5&client_id=client%3Aweb&profile=marketing"
    );
  });

  it("Should verify a quiet socket when the browser comes back online or visible", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    const { factory, sockets } = createSocketFactory();
    renderHook(
      () =>
        useWindowManagerStream({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
          registrationEpoch: 0,
          currentClient: client(1),
          enabled: true,
          afterRevision: 0,
          socketFactory: factory,
          onStatusChange: vi.fn(),
          onSnapshot: vi.fn(),
          onClient: vi.fn(),
          onClientInvalidated: vi.fn(),
          onError: vi.fn(),
        }),
      { wrapper: wrapper(queryClient) }
    );
    expect(factory).toHaveBeenCalledOnce();
    act(() => sockets[0]?.open());
    expect(factory).toHaveBeenCalledOnce();
    act(() => sockets[0]?.message(rawSnapshotFrame(5)));
    expect(factory).toHaveBeenCalledOnce();

    void act(() => window.dispatchEvent(new Event("online")));
    expect(factory).toHaveBeenCalledOnce();

    await act(() => vi.advanceTimersByTimeAsync(WINDOW_MANAGER_HEARTBEAT_INTERVAL_MS + 1));
    void act(() => window.dispatchEvent(new Event("online")));
    await act(() => vi.advanceTimersByTimeAsync(1));

    // The wake check closes the quiet socket and the effect cleanup closes it again on reconnect.
    expect(sockets[0]?.close).toHaveBeenCalled();
    expect(factory).toHaveBeenCalledTimes(2);
  });

  it("Should back off with bounded jitter and never give up", () => {
    expect(windowManagerReconnectDelay(0, () => 0)).toBe(500);
    expect(windowManagerReconnectDelay(0, () => 1)).toBe(625);
    expect(windowManagerReconnectDelay(4, () => 0)).toBe(8_000);
    expect(windowManagerReconnectDelay(40, () => 0)).toBe(8_000);
    expect(windowManagerReconnectDelay(40, () => 1)).toBe(10_000);
  });
});
