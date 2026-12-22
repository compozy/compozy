// Suite: window-manager runtime projection and command admission
// Invariant: cache data changes drive projections while observer lifecycle stays render-pure;
// unchanged window subscribers skip renders, and accepted presentation intents persist until
// the serialized daemon command settles. Tab, layout, and desktop moves become one v6 command
// each (`window.tab.*`, `window.move` with `move_group`, `layout.arrange` with no frame fields),
// and directional focus only reaches windows on screen in the active tab. A view-only close takes a window off the desk without
// the operator close guard and never races a close that guard is confirming (#1194).
// Owning layer: the Query cache → runtime projection and runtime → command boundaries.
import { createDeferred, createEventRecorder } from "@/test/event-recorder";
import { QueryClient, QueryObserver } from "@tanstack/react-query";
import { createMemoryHistory, defaultStringifySearch } from "@tanstack/react-router";
import { act, renderHook } from "@testing-library/react";
import { useAtom } from "@xstate/store-react";
import { afterEach, describe, expect, it, onTestFinished, vi } from "vitest";

import {
  executeWindowManagerCommand,
  fetchWindowManagerSnapshot,
  WindowManagerApiError,
} from "../../adapters/window-manager-api";
import type { WindowCloseGuard } from "../../lib/window-close-targets";
import { composeCloseGuards, UnsavedWindowClose } from "../../lib/unsaved-window-close";
import type { OsWindowRoute } from "../../lib/os-types";
import { RouterEntryBridge } from "@/systems/os/lib/router-entry-bridge";
import { RoutingCoordinator } from "@/systems/os/lib/routing-coordinator";
import { reconcileWindowManagerSnapshot, windowManagerKeys } from "../../lib/window-manager-query";
import type { WindowManagerSettingsSection } from "../../lib/window-manager-settings-section";
import type {
  LayoutDesktop,
  WindowManagerChangeSet,
  WindowManagerConfig,
  WindowManagerEvent,
  WindowManagerSnapshot,
  WindowManagerWindow,
} from "../../lib/window-manager-types";
import {
  selectDesktopTransitionIntent,
  windowManagerStore,
} from "../../stores/window-manager-store";
import { beginWindowManagerCommand } from "../../stores/window-manager-store-commands";
import { FOCUS_HOLD_LIMIT_MS } from "../../runtime/window-manager-focus-turns";
import { WindowManagerRuntime } from "../../runtime/window-manager-runtime";
import {
  WINDOW_MANAGER_COMMAND_DEADLINE_MS,
  WINDOW_MANAGER_DIAGNOSTIC_TTL_MS,
} from "../../runtime/window-manager-runtime-helpers";

vi.mock("../../adapters/window-manager-api", async importOriginal => {
  const actual = await importOriginal<typeof import("../../adapters/window-manager-api")>();
  return {
    ...actual,
    executeWindowManagerCommand: vi.fn(),
    fetchWindowManagerSnapshot: vi.fn(),
  };
});

/** Settles one microtask so the runtime's command serializer starts the queued runCommand. */
async function flushCommandQueue(): Promise<void> {
  await Promise.resolve();
}

type CommandAnswer = Awaited<ReturnType<typeof executeWindowManagerCommand>>;

/** Holds every command's answer until the test gives it, in send order. */
function deferCommandAnswers() {
  const answers = createEventRecorder<(answer: CommandAnswer) => void>();
  vi.mocked(executeWindowManagerCommand).mockImplementation(
    () =>
      new Promise<CommandAnswer>(resolve => {
        answers.record(resolve);
      })
  );
  onTestFinished(() => {
    vi.mocked(executeWindowManagerCommand).mockReset();
  });
  return { answers: answers.events, waitForCommand: answers.waitForCount };
}

/** What reached the daemon, in order: a focus by its window, any other command by its id. */
function sentCommands(): string[] {
  return vi.mocked(executeWindowManagerCommand).mock.calls.map(call => {
    const command = call[4];
    return command.commandId === "window.focus"
      ? `focus ${(command.payload as { window_id: string }).window_id}`
      : command.commandId;
  });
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

const TEST_CONFIG_KEY = windowManagerKeys.config("workspace:test", "client:web", "marketing");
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

const SNAPSHOT: WindowManagerSnapshot = {
  version: 6,
  workspaceId: "workspace:test",
  revision: 7,
  desktops: [
    { id: "desktop:one", name: "One", order: 0, tabs: [], activeTabId: "" },
    { id: "desktop:two", name: "Two", order: 1, tabs: [], activeTabId: "" },
  ],
  windows: {},
  closedEntryCount: 0,
  overrides: {},
  migration: null,
  updatedAt: "2026-07-22T00:00:00Z",
};

const CLIENT_VIEW_DEFAULTS = { activeTab: {} } as const;
const EMPTY_CHANGES: WindowManagerChangeSet = {
  desktopIds: [],
  windowIds: [],
  tabIds: [],
  nodeIds: [],
  clientIds: [],
  tabSplit: [],
  tabUnsplit: [],
};

/** Test windows each sit alone in the tab named after them unless a test splits them. */
function tabIdFor(windowId: string): string {
  return `tab:${windowId}`;
}

function testWindow(
  id: string,
  app: string,
  route: OsWindowRoute = { pathname: `/${app}`, search: {} },
  extra: Partial<WindowManagerWindow> = {}
): WindowManagerWindow {
  return {
    id,
    app,
    instanceKey: null,
    route,
    navStack: [],
    desktopId: "desktop:one",
    tabId: tabIdFor(id),
    ...extra,
  };
}

/** desktop:one holds one single-window tab per window ID, in order; the last is the default. */
function tabsOnDesktopOne(
  desktops: readonly LayoutDesktop[],
  windowIds: readonly string[],
  pinned: readonly string[] = []
): LayoutDesktop[] {
  return desktops.map(desktop =>
    desktop.id === "desktop:one"
      ? {
          ...desktop,
          tabs: windowIds.map(windowId => ({
            id: tabIdFor(windowId),
            pinned: pinned.includes(windowId),
            root: { id: `leaf:${windowId}`, kind: "leaf" as const, windowId },
          })),
          activeTabId: tabIdFor(windowIds[windowIds.length - 1] ?? ""),
        }
      : desktop
  );
}

function withWindows(
  windows: readonly WindowManagerWindow[],
  base: WindowManagerSnapshot = SNAPSHOT
): WindowManagerSnapshot {
  return {
    ...base,
    desktops: tabsOnDesktopOne(
      base.desktops,
      windows.map(window => window.id)
    ),
    windows: Object.fromEntries(windows.map(window => [window.id, window])),
  };
}

/** Two single-window tabs on desktop:one: Loops, then the active Agents tab. */
function snapshotWithTabPair(pinned: readonly string[] = []): WindowManagerSnapshot {
  const snapshot = withWindows([
    testWindow("app:loops", "loops", { pathname: "/loops", search: {} }),
    testWindow("app:agents", "agents"),
  ]);
  return {
    ...snapshot,
    desktops: tabsOnDesktopOne(snapshot.desktops, ["app:loops", "app:agents"], pinned),
  };
}

/** One split tab on desktop:one holding Loops beside Agents. */
function snapshotWithSplitTab(): WindowManagerSnapshot {
  const tabId = "tab:split";
  return {
    ...SNAPSHOT,
    desktops: SNAPSHOT.desktops.map(desktop =>
      desktop.id === "desktop:one"
        ? {
            ...desktop,
            activeTabId: tabId,
            tabs: [
              {
                id: tabId,
                pinned: false,
                root: {
                  id: "split:one",
                  kind: "split",
                  axis: "horizontal",
                  weights: [0.7, 0.3],
                  children: [
                    { id: "leaf:loops", kind: "leaf", windowId: "app:loops" },
                    { id: "leaf:agents", kind: "leaf", windowId: "app:agents" },
                  ],
                },
              },
            ],
          }
        : desktop
    ),
    windows: {
      "app:loops": testWindow("app:loops", "loops", undefined, { tabId }),
      "app:agents": testWindow("app:agents", "agents", undefined, { tabId }),
    },
  };
}

function snapshotWithAgentsRoute(
  route: OsWindowRoute,
  revision = SNAPSHOT.revision
): WindowManagerSnapshot {
  return { ...withWindows([testWindow("app:agents", "agents", route)]), revision };
}

afterEach(() => {
  windowManagerStore.trigger.bindingUnbound();
  windowManagerStore.trigger.workAreaMeasured({ workArea: null });
  vi.clearAllMocks();
});

describe("WindowManagerRuntime", () => {
  it("Should update a moved window without rendering an unchanged window subscriber", () => {
    const queryClient = new QueryClient();
    const queryKey = windowManagerKeys.snapshot("workspace:test", "marketing");
    const snapshot = withWindows([
      testWindow("app:agents", "agents"),
      testWindow("app:loops", "loops"),
    ]);
    queryClient.setQueryData(queryKey, snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.start();
    const renderAgents = vi.fn();
    const renderLoops = vi.fn();
    const agents = renderHook(() => {
      const window = useAtom(runtime.projectionAtom, state => state.windows["app:agents"]);
      renderAgents();
      return window;
    });
    const loops = renderHook(() => {
      const window = useAtom(runtime.projectionAtom, state => state.windows["app:loops"]);
      renderLoops();
      return window;
    });
    renderAgents.mockClear();
    renderLoops.mockClear();
    try {
      act(() => {
        queryClient.setQueryData(queryKey, {
          ...snapshot,
          revision: snapshot.revision + 1,
          windows: {
            ...snapshot.windows,
            "app:agents": testWindow("app:agents", "agents", {
              pathname: "/agents/release",
              search: {},
            }),
          },
        });
      });

      expect(agents.result.current?.route.pathname).toBe("/agents/release");
      expect(loops.result.current?.route.pathname).toBe("/loops");
      expect(renderAgents).toHaveBeenCalled();
      expect(renderLoops).not.toHaveBeenCalled();
    } finally {
      agents.unmount();
      loops.unmount();
      runtime.stop();
    }
  });

  it("Should resume authoritative projections after the runtime lifecycle restarts", () => {
    const runtime = new WindowManagerRuntime(new QueryClient());
    runtime.start();

    runtime.stop();
    runtime.start();
    windowManagerStore.trigger.connectionStatusChanged({ status: "connected" });

    expect(runtime.getState().connectionStatus).toBe("connected");
    runtime.stop();
  });

  it("Should project the Query-owned config without a React effect mirror", () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.start();
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });

    expect(runtime.getState().hydration).toBe("pending");

    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);

    expect(runtime.getState().hydration).toBe("live");
    expect(runtime.getState().windowManagerConfig?.historyLimit).toBe(50);
    runtime.stop();
  });

  it("Should publish only when Query cache data changes", () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.start();
    const onProjection = vi.fn();
    const unsubscribe = runtime.subscribe(onProjection);

    new QueryObserver(queryClient, {
      queryKey: TEST_CONFIG_KEY,
      queryFn: () => Promise.resolve(SETTINGS_SECTION),
    });

    expect(onProjection).not.toHaveBeenCalled();

    queryClient.removeQueries({ queryKey: TEST_CONFIG_KEY, exact: true });

    expect(onProjection).toHaveBeenCalledOnce();
    expect(runtime.getState().windowManagerConfig).toBeNull();
    unsubscribe();
    runtime.stop();
  });

  it("Should not republish an unchanged load error", () => {
    const runtime = new WindowManagerRuntime(new QueryClient());
    runtime.start();
    const onProjection = vi.fn();
    const unsubscribe = runtime.subscribe(onProjection);

    runtime.setLoadError(null);
    expect(onProjection).not.toHaveBeenCalled();

    const loadError = new Error("window manager unavailable");
    runtime.setLoadError(loadError);
    runtime.setLoadError(loadError);
    expect(onProjection).toHaveBeenCalledOnce();

    runtime.setLoadError(null);
    runtime.setLoadError(null);
    expect(onProjection).toHaveBeenCalledTimes(2);
    unsubscribe();
    runtime.stop();
  });

  it("Should discard the optimistic transition when a queued switch cannot begin", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    expect(
      beginWindowManagerCommand(windowManagerStore, {
        id: "command:pending",
        kind: "window.move",
        expectedRevision: 7,
      })
    ).toBe(true);

    runtime.switchDesktop("desktop:two");
    await flushCommandQueue();

    expect(selectDesktopTransitionIntent(windowManagerStore.getSnapshot().context)).toBeNull();
    expect(executeWindowManagerCommand).not.toHaveBeenCalled();
    runtime.stop();
  });

  it("Should run queued commands in order instead of dropping rapid interactions", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: SNAPSHOT,
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const first = runtime.focusWindow("app:first");
    const second = runtime.focusWindow("app:second");
    expect(first.accepted).toBe(true);
    expect(second.accepted).toBe(true);
    await Promise.all([first.completion, second.completion]);

    expect(executeWindowManagerCommand).toHaveBeenCalledTimes(2);
    const windowIds = vi
      .mocked(executeWindowManagerCommand)
      .mock.calls.map(call => (call[4].payload as { window_id: string }).window_id);
    expect(windowIds).toEqual(["app:first", "app:second"]);
    runtime.stop();
  });

  it("Should drop clicks still queued past their deadline instead of replaying them", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const deadlines: AbortController[] = [];
    const timeout = vi.spyOn(AbortSignal, "timeout").mockImplementation(() => {
      const controller = new AbortController();
      deadlines.push(controller);
      return controller.signal;
    });
    const requestStarted = createDeferred<void>();
    // A request stalled in the browser's connection pool settles only when its signal aborts.
    vi.mocked(executeWindowManagerCommand).mockImplementation(
      (_workspace, _profile, _client, _revision, _command, signal) =>
        new Promise((_resolve, reject) => {
          signal?.addEventListener("abort", () => reject(signal.reason), { once: true });
          requestStarted.resolve();
        })
    );
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const first = runtime.focusWindow("app:first");
    const second = runtime.focusWindow("app:second");
    expect(deadlines).toHaveLength(2);
    expect(WINDOW_MANAGER_COMMAND_DEADLINE_MS).toBe(8_000);
    expect(timeout.mock.calls).toEqual([
      [WINDOW_MANAGER_COMMAND_DEADLINE_MS],
      [WINDOW_MANAGER_COMMAND_DEADLINE_MS],
    ]);
    await requestStarted.promise;
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    for (const deadline of deadlines) deadline.abort(new DOMException("timed out", "TimeoutError"));

    await expect(first.completion).resolves.toBe(false);
    await expect(second.completion).resolves.toBe(false);
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    expect(vi.mocked(executeWindowManagerCommand).mock.calls[0]?.[5]).toBe(deadlines[0]?.signal);
    timeout.mockRestore();
    runtime.stop();
  });

  describe("focus coalescing", () => {
    const FOCUS_IDS = ["app:a", "app:b", "app:c"];
    const focusSnapshot: WindowManagerSnapshot = {
      ...SNAPSHOT,
      desktops: tabsOnDesktopOne(SNAPSHOT.desktops, FOCUS_IDS),
      windows: Object.fromEntries(FOCUS_IDS.map(id => [id, testWindow(id, "loops")])),
    };
    const baseClient = {
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "app:c",
      focusOrder: ["app:c"],
      connectedAt: "2026-07-22T00:00:00Z",
    };
    /** This client's view once the daemon focused `windowId`. */
    const focusedView = (windowId: string, presentationRevision: number) => ({
      ...baseClient,
      presentationRevision,
      focusedWindowId: windowId,
      focusOrder: [windowId],
      activeTab: { "desktop:one": tabIdFor(windowId) },
    });
    const answer = (client: ReturnType<typeof focusedView> | null): CommandAnswer => ({
      snapshot: focusSnapshot,
      applied: true,
      changes: { ...EMPTY_CHANGES, clientIds: client ? ["client:web"] : [] },
      diagnostics: [],
      client,
      deprecations: [],
      rebasedFrom: null,
    });
    // A tab-bar or dock click: nothing acts on its result but the window it shows.
    const REPLACEABLE = { replaceable: true };
    const shownTab = (runtime: WindowManagerRuntime) =>
      runtime.getState().activeTabIds["desktop:one"];

    function startRuntime() {
      const queryClient = new QueryClient();
      queryClient.setQueryData(
        windowManagerKeys.snapshot("workspace:test", "marketing"),
        focusSnapshot
      );
      // A second workspace the runtime can rebind to, with the config its projection needs.
      queryClient.setQueryData(
        windowManagerKeys.snapshot("workspace:other", "marketing"),
        focusSnapshot
      );
      queryClient.setQueryData(
        windowManagerKeys.config("workspace:other", "client:web", "marketing"),
        SETTINGS_SECTION
      );
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.start();
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient(baseClient);
      onTestFinished(() => runtime.stop());
      return runtime;
    }

    it("Should not send a queued focus that a newer focus replaced before its turn", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();

      const first = runtime.focusWindow("app:a", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // Behind the focus in flight, two more clicks queue: only the newer one is still wanted.
      const replaced = runtime.focusWindow("app:b", REPLACEABLE);
      const newest = runtime.focusWindow("app:c", REPLACEABLE);
      expect(replaced.accepted).toBe(true);
      answers[0]!(answer(null));

      await expect(replaced.completion).resolves.toBe(false);
      await waitForCommand(2);
      expect(answers).toHaveLength(2);
      answers[1]!(answer(null));
      await expect(newest.completion).resolves.toBe(true);
      await expect(first.completion).resolves.toBe(false);
      expect(sentCommands()).toEqual(["focus app:a", "focus app:c"]);
    });

    it("Should never drop or reorder a layout command queued between two focuses", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();

      runtime.focusWindow("app:a", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // The layout command sits between the two focuses, so the earlier focus keeps its turn.
      const kept = runtime.focusWindow("app:b", REPLACEABLE);
      runtime.undoLayout();
      const last = runtime.focusWindow("app:c", REPLACEABLE);
      for (let sent = 0; sent < 4; sent += 1) {
        await waitForCommand(sent + 1);
        expect(answers).toHaveLength(sent + 1);
        answers[sent]!(answer(null));
      }

      await expect(kept.completion).resolves.toBe(false);
      await expect(last.completion).resolves.toBe(true);
      expect(sentCommands()).toEqual(["focus app:a", "focus app:b", "layout.undo", "focus app:c"]);
    });

    it("Should not move the shown tab back to a focus whose answer arrives after a newer click", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();
      expect(shownTab(runtime)).toBe(tabIdFor("app:c"));

      const replaced = runtime.focusWindow("app:a", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      const newest = runtime.focusWindow("app:b", REPLACEABLE);
      // The stream reports the daemon focusing the replaced window, then its answer lands.
      runtime.setClient(focusedView("app:a", 2));
      expect(shownTab(runtime)).toBe(tabIdFor("app:c"));
      answers[0]!(answer(focusedView("app:a", 2)));
      await expect(replaced.completion).resolves.toBe(false);
      expect(shownTab(runtime)).toBe(tabIdFor("app:c"));

      await waitForCommand(2);
      expect(answers).toHaveLength(2);
      answers[1]!(answer(focusedView("app:b", 3)));
      await expect(newest.completion).resolves.toBe(true);
      expect(shownTab(runtime)).toBe(tabIdFor("app:b"));
      expect(runtime.getState().focusedId).toBe("app:b");
      expect(sentCommands()).toEqual(["focus app:a", "focus app:b"]);
    });

    it("Should send and complete a focus whose caller acts on its result", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();

      runtime.focusWindow("app:a", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // An open or a landing waits for its focus; a newer click does not replace it.
      const landing = runtime.focusWindow("app:b");
      const click = runtime.focusWindow("app:c", REPLACEABLE);
      for (let sent = 0; sent < 3; sent += 1) {
        await waitForCommand(sent + 1);
        expect(answers).toHaveLength(sent + 1);
        answers[sent]!(answer(null));
      }

      await expect(landing.completion).resolves.toBe(true);
      await expect(click.completion).resolves.toBe(true);
      expect(sentCommands()).toEqual(["focus app:a", "focus app:b", "focus app:c"]);
    });

    it("Should adopt and report a view from another source held while a focus waited", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();
      const adopted = vi.fn();
      runtime.onHeldClientAdopted(adopted);

      const click = runtime.focusWindow("app:b", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // Another source focuses app:a while this click waits for its answer.
      runtime.setClient(focusedView("app:a", 5));
      expect(shownTab(runtime)).toBe(tabIdFor("app:c"));
      answers[0]!(answer(focusedView("app:b", 4)));
      await expect(click.completion).resolves.toBe(true);

      await vi.waitFor(() => expect(shownTab(runtime)).toBe(tabIdFor("app:a")));
      expect(runtime.getState().client?.presentationRevision).toBe(5);
      expect(adopted).toHaveBeenCalledOnce();
    });

    it("Should adopt a held view once it has waited the hold limit while a focus is still in flight [R9-04]", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();
      const adopted = vi.fn();
      runtime.onHeldClientAdopted(adopted);

      const click = runtime.focusWindow("app:b", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // Only the hold timer is faked: the click stays in flight while the limit passes.
      vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
      onTestFinished(() => {
        vi.useRealTimers();
      });
      runtime.setClient(focusedView("app:a", 9));
      vi.advanceTimersByTime(FOCUS_HOLD_LIMIT_MS - 1);
      expect(adopted).not.toHaveBeenCalled();
      expect(shownTab(runtime)).toBe(tabIdFor("app:c"));
      vi.advanceTimersByTime(1);
      expect(adopted).toHaveBeenCalledOnce();
      expect(shownTab(runtime)).toBe(tabIdFor("app:a"));
      vi.useRealTimers();

      answers[0]!(answer(focusedView("app:b", 10)));
      await expect(click.completion).resolves.toBe(true);
      expect(shownTab(runtime)).toBe(tabIdFor("app:b"));
      expect(adopted).toHaveBeenCalledOnce();
    });

    it("Should show the window of a same-window pair whose repeat the daemon answers unapplied [R9-01]", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();

      const first = runtime.focusWindow("app:a", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // Pointer-down and focus entering the pane each ask for app:a.
      const repeat = runtime.focusWindow("app:a", REPLACEABLE);
      answers[0]!(answer(focusedView("app:a", 2)));
      await expect(first.completion).resolves.toBe(false);
      await waitForCommand(2);
      expect(answers).toHaveLength(2);
      // The daemon already focused app:a: the repeat changes nothing.
      answers[1]!({ ...answer(null), applied: false });

      await expect(repeat.completion).resolves.toBe(false);
      expect(shownTab(runtime)).toBe(tabIdFor("app:a"));
      expect(runtime.getState().focusedId).toBe("app:a");
      expect(sentCommands()).toEqual(["focus app:a", "focus app:a"]);
    });

    it("Should keep the new binding's held view when an answer from the binding it left arrives [R9-03, AS-F-16]", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();
      const adopted = vi.fn();
      runtime.onHeldClientAdopted(adopted);
      const inOther = (view: ReturnType<typeof focusedView>) => ({
        ...view,
        workspaceId: "workspace:other",
      });

      // Workspace X (workspace:test) has a click in flight.
      const left = runtime.focusWindow("app:a", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // The runtime binds workspace Y and queues Y's own click behind X's.
      runtime.bind({
        workspaceId: "workspace:other",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient(inOther(focusedView("app:c", 1)));
      expect(shownTab(runtime)).toBe(tabIdFor("app:c"));
      const click = runtime.focusWindow("app:b", REPLACEABLE);
      // X's answer lands at a revision far above Y's.
      answers[0]!(answer(focusedView("app:a", 100)));
      await expect(left.completion).resolves.toBe(false);
      // A late stream view of X after the rebind is never held either.
      runtime.setClient(focusedView("app:a", 101));
      // Another source moves Y's client to app:a at Y's revision 5 while Y's click waits.
      runtime.setClient(inOther(focusedView("app:a", 5)));
      expect(shownTab(runtime)).toBe(tabIdFor("app:c"));
      await waitForCommand(2);
      expect(answers).toHaveLength(2);
      answers[1]!(answer(null));

      await expect(click.completion).resolves.toBe(true);
      // Y's revision 5 is kept and shown, not displaced by X's 100.
      expect(runtime.getState().client).toMatchObject({
        workspaceId: "workspace:other",
        presentationRevision: 5,
      });
      expect(shownTab(runtime)).toBe(tabIdFor("app:a"));
      expect(adopted).toHaveBeenCalledOnce();
    });

    it("Should drop what was held for a registration that ended [R9-03]", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();
      const adopted = vi.fn();
      runtime.onHeldClientAdopted(adopted);

      const click = runtime.focusWindow("app:b", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // Another source's view waits behind the click; then the registration ends and a new one
      // starts its revisions from 1.
      runtime.setClient(focusedView("app:a", 30));
      runtime.setClient(null);
      runtime.setClient({ ...focusedView("app:c", 1), attachmentToken: "attachment-2" });
      answers[0]!(answer(focusedView("app:b", 31)));

      // The daemon applied the click, and its completion says so; its view of the registration
      // that ended is dropped with what was held for it.
      await expect(click.completion).resolves.toBe(true);
      expect(adopted).not.toHaveBeenCalled();
      expect(runtime.getState().client?.presentationRevision).toBe(1);
      expect(shownTab(runtime)).toBe(tabIdFor("app:c"));
      runtime.setClient(focusedView("app:b", 2));
      expect(runtime.getState().client?.presentationRevision).toBe(2);
    });

    it("Should still send a focus whose caller acts on its result when the registration restarts before its turn [R10-03]", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startRuntime();

      runtime.focusWindow("app:a", REPLACEABLE);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // An open's landing and a later click queue behind the click in flight.
      const landing = runtime.focusWindow("app:b");
      const click = runtime.focusWindow("app:c", REPLACEABLE);
      // The same binding registers again before either turn comes.
      runtime.setClient(null);
      runtime.setClient({ ...focusedView("app:c", 1), attachmentToken: "attachment-2" });
      answers[0]!(answer(null));

      // The landing still runs and shows its answer under the new registration; the click,
      // presentation for the registration that ended, is not sent.
      await waitForCommand(2);
      expect(answers).toHaveLength(2);
      answers[1]!(answer(focusedView("app:b", 2)));
      await expect(landing.completion).resolves.toBe(true);
      await expect(click.completion).resolves.toBe(false);
      expect(sentCommands()).toEqual(["focus app:a", "focus app:b"]);
      expect(runtime.getState().focusedId).toBe("app:b");
    });
  });

  describe("directional focus behind an answer", () => {
    // Loops on the left of Agents in one split tab; this client starts on Loops.
    const splitSnapshot = snapshotWithSplitTab();
    const splitView = (windowId: string, presentationRevision: number) => ({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
      presentationRevision,
      activeDesktopId: "desktop:one",
      focusedWindowId: windowId,
      focusOrder: [windowId],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    const splitAnswer = (client: ReturnType<typeof splitView>): CommandAnswer => ({
      snapshot: splitSnapshot,
      applied: true,
      changes: { ...EMPTY_CHANGES, clientIds: ["client:web"] },
      diagnostics: [],
      client,
      deprecations: [],
      rebasedFrom: null,
    });

    function startSplitRuntime() {
      const queryClient = new QueryClient();
      queryClient.setQueryData(
        windowManagerKeys.snapshot("workspace:test", "marketing"),
        splitSnapshot
      );
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      windowManagerStore.trigger.workAreaMeasured({
        workArea: { rect: { x: 0, y: 0, w: 1280, h: 800 }, origin: { x: 0, y: 0 } },
      });
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.start();
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient(splitView("app:loops", 1));
      onTestFinished(() => runtime.stop());
      return runtime;
    }

    it("Should step from the focus still waiting for its answer, not the view before it", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startSplitRuntime();

      runtime.focusDirection("right");
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      answers[0]!(splitAnswer(splitView("app:agents", 2)));
      await vi.waitFor(() => expect(runtime.getState().focusedId).toBe("app:agents"));
      // Left is sent; before its answer shows, the view still names Agents.
      runtime.focusDirection("left");
      await waitForCommand(2);
      expect(answers).toHaveLength(2);
      expect(runtime.getState().focusedId).toBe("app:agents");
      // Right again starts from Loops, where the operator already is (E2E-010).
      runtime.focusDirection("right");
      answers[1]!(splitAnswer(splitView("app:loops", 3)));
      await waitForCommand(3);
      expect(answers).toHaveLength(3);
      answers[2]!(splitAnswer(splitView("app:agents", 4)));

      await vi.waitFor(() => expect(runtime.getState().focusedId).toBe("app:agents"));
      expect(sentCommands()).toEqual(["focus app:agents", "focus app:loops", "focus app:agents"]);
    });

    it("Should swap the focused window with its neighbour on that side and never wrap [#1658]", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startSplitRuntime();

      // Focus wrap is on, yet nothing lies left of Loops: a swap that way sends nothing.
      runtime.swapDirection("left");
      runtime.swapDirection("right");
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      answers[0]!(splitAnswer(splitView("app:loops", 2)));

      expect(sentCommands()).toEqual(["window.swap"]);
      expect(vi.mocked(executeWindowManagerCommand).mock.calls[0]![4].payload).toEqual({
        first_window_id: "app:loops",
        second_window_id: "app:agents",
      });
      // `window.swap` leaves focus alone: the moved window keeps it.
      await vi.waitFor(() => expect(runtime.getState().focusedId).toBe("app:loops"));
    });

    it("Should resolve a swap pressed behind another against the layout that one leaves [#1658]", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startSplitRuntime();
      // The first swap's answer: the daemon keeps both leaves and exchanges their windows, so
      // Agents | Loops and nothing lies right of Loops any more.
      const swapped: WindowManagerSnapshot = {
        ...splitSnapshot,
        revision: splitSnapshot.revision + 1,
        desktops: splitSnapshot.desktops.map(desktop => ({
          ...desktop,
          tabs: desktop.tabs.map(tab =>
            tab.root.kind === "split"
              ? {
                  ...tab,
                  root: {
                    ...tab.root,
                    children: [
                      { id: "leaf:loops", kind: "leaf" as const, windowId: "app:agents" },
                      { id: "leaf:agents", kind: "leaf" as const, windowId: "app:loops" },
                    ],
                  },
                }
              : tab
          ),
        })),
      };

      runtime.swapDirection("right");
      runtime.swapDirection("right");
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      answers[0]!({ ...splitAnswer(splitView("app:loops", 2)), snapshot: swapped });

      // The second press reads the swapped layout and has no neighbour: it does not swap back.
      const left = () => {
        const windows = runtime.getState().projections["tab:split"]?.windows ?? [];
        return [...windows].sort((a, b) => a.rect.x - b.rect.x)[0]?.windowId;
      };
      await vi.waitFor(() => expect(left()).toBe("app:agents"));
      await new Promise(resolve => setTimeout(resolve, 0));
      expect(sentCommands()).toEqual(["window.swap"]);
    });

    it("Should drop the pending-swap overlay once a layout-changing command follows it [#1658]", async () => {
      deferCommandAnswers();
      const runtime = startSplitRuntime();
      const leftmost = () =>
        [...runtime.directionalCandidates()].sort((a, b) => a.rect.x - b.rect.x)[0]?.id;
      expect(leftmost()).toBe("app:loops");

      // An unanswered Swap right already counts for the next directional press, and a command
      // that leaves window places alone keeps it...
      runtime.swapDirection("right");
      expect(leftmost()).toBe("app:agents");
      runtime.pinWindow("app:loops", true);
      expect(leftmost()).toBe("app:agents");
      // A work-area resize moves every pixel but not the leaves: the swap still counts.
      windowManagerStore.trigger.workAreaMeasured({
        workArea: { rect: { x: 0, y: 0, w: 960, h: 700 }, origin: { x: 0, y: 0 } },
      });
      expect(leftmost()).toBe("app:agents");
      // ...until an Undo queued behind it makes the outcome unknowable here.
      runtime.undoLayout();
      expect(leftmost()).toBe("app:loops");
    });

    it("Should count an unanswered Shift-drop swap for the next directional press [#1658]", async () => {
      const { waitForCommand } = deferCommandAnswers();
      const runtime = startSplitRuntime();
      const leftmost = () =>
        [...runtime.directionalCandidates()].sort((a, b) => a.rect.x - b.rect.x)[0]?.id;

      runtime.swapWindows("app:loops", "app:agents");
      expect(leftmost()).toBe("app:agents");
      // Loops now stands on the right: a Swap right from it has nothing to trade with.
      runtime.swapDirection("right");
      await waitForCommand(1);
      expect(sentCommands()).toHaveLength(1);
      expect(sentCommands()).toEqual(["window.swap"]);
    });

    it("Should report the window a directional focus targets and whether it landed [#1655]", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startSplitRuntime();

      // The shell hands the keyboard to this window once the focus lands.
      const moved = runtime.focusDirection("right");
      expect(moved?.windowId).toBe("app:agents");
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      answers[0]!(splitAnswer(splitView("app:agents", 2)));

      await expect(moved!.completion).resolves.toBe(true);
      expect(runtime.getState().focusedId).toBe("app:agents");
    });

    it("Should tell the coordinator about a directional focus whose stream view arrived before its answer [R10-01]", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startSplitRuntime();
      const heldViewAdopted = createDeferred<void>();
      const reported = vi.fn(() => heldViewAdopted.resolve());
      runtime.onHeldClientAdopted(reported);

      runtime.focusDirection("right");
      await waitForCommand(1);
      expect(answers).toHaveLength(1);
      // The daemon publishes the client event before it answers: the view waits behind the focus.
      runtime.setClient(splitView("app:agents", 2));
      expect(runtime.getState().focusedId).toBe("app:loops");
      // The answer shows the same view; only the held view's release can report it, so the URL
      // follows the new pane (use-desktop-chrome wires this listener to the coordinator).
      answers[0]!(splitAnswer(splitView("app:agents", 2)));

      await heldViewAdopted.promise;
      expect(reported).toHaveBeenCalledOnce();
      expect(runtime.getState().focusedId).toBe("app:agents");
    });
  });

  it("Should hold a command that carries its input time to the deadline counted from that input", async () => {
    // Fake clock for both halves of the deadline: the monotonic command clock and the timer that
    // aborts it.
    vi.useFakeTimers({ toFake: ["performance", "setTimeout", "clearTimeout"] });
    const timeout = vi.spyOn(AbortSignal, "timeout").mockImplementation(ms => {
      const controller = new AbortController();
      setTimeout(() => controller.abort(new DOMException("timed out", "TimeoutError")), ms);
      return controller.signal;
    });
    onTestFinished(() => {
      timeout.mockRestore();
      vi.useRealTimers();
    });
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    let settleOther!: () => void;
    vi.mocked(executeWindowManagerCommand).mockImplementationOnce(
      () =>
        new Promise(resolve => {
          settleOther = () =>
            resolve({
              snapshot: SNAPSHOT,
              applied: true,
              changes: EMPTY_CHANGES,
              diagnostics: [],
              client: null,
              deprecations: [],
              rebasedFrom: null,
            });
        })
    );
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    const fence = (splitId: string, inputAt: number) => ({
      expectedRevision: SNAPSHOT.revision,
      rebase: { splitId, boundaryIndex: 0 },
      inputAt,
    });
    const pressedAt = performance.now();

    // 7s later a resize on another split enters the queue and stays in flight; it has no input
    // time, so its deadline counts from now as before.
    vi.advanceTimersByTime(7_000);
    const other = runtime.resizeLayout("split:other", 0, 0.1);
    await flushCommandQueue();
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    // At 7.5s the key press waits behind it with what is left of its 8s: 0.5s, not a new 8s.
    vi.advanceTimersByTime(500);
    const pressed = runtime.resizeLayout(
      "split:pressed",
      0,
      0.02,
      fence("split:pressed", pressedAt)
    );
    expect(pressed.accepted).toBe(true);
    expect(timeout.mock.calls).toEqual([[WINDOW_MANAGER_COMMAND_DEADLINE_MS], [500]]);

    // The other resize settles at 14s, 6s after the press's deadline: the press is not sent.
    vi.advanceTimersByTime(6_500);
    settleOther();
    await expect(other.completion).resolves.toBe(true);
    await expect(pressed.completion).resolves.toBe(false);
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();

    // Input already past its deadline is refused at dispatch, never queued.
    const late = runtime.resizeLayout("split:pressed", 0, 0.02, fence("split:pressed", pressedAt));
    expect(late.accepted).toBe(false);
    await expect(late.completion).resolves.toBe(false);
    expect(timeout).toHaveBeenCalledTimes(2);
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    runtime.stop();
  });

  it("Should open a window beside another one without asking for the focus", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:test", "marketing"),
      snapshotWithTabPair()
    );
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const { answers } = deferCommandAnswers();
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "app:agents",
      focusOrder: ["app:agents"],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    const route = { pathname: "/browser/brw_1", search: { session: "ses_1" } };
    runtime.openInBackground({
      app: "browser",
      instanceKey: "ws_a:session:ses_1",
      route,
      desktopId: "desktop:one",
      besideWindowId: "app:agents",
    });
    await flushCommandQueue();
    expect(answers).toHaveLength(1);
    expect(vi.mocked(executeWindowManagerCommand).mock.calls[0]?.[4]).toMatchObject({
      commandId: "window.open",
      payload: {
        activate: false,
        window: {
          app: "browser",
          instance_key: "ws_a:session:ses_1",
          route,
          desktop_id: "desktop:one",
          insert_tiled: true,
          beside_window_id: "app:agents",
        },
      },
    });
    expect(runtime.getState().focusedId).toBe("app:agents");
    runtime.stop();
  });

  it("Should open a forced-new terminal at the accepted revision of its queued adoption", async () => {
    const queryClient = new QueryClient();
    const sourceId = "app:agents";
    const tabs = snapshotWithTabPair();
    const initial: WindowManagerSnapshot = {
      ...tabs,
      windows: {
        ...tabs.windows,
        [sourceId]: {
          ...tabs.windows[sourceId]!,
          app: "terminal",
          route: { pathname: "/terminal", search: {} },
        },
      },
    };
    const route = { pathname: "/terminal/term-adopted", search: {} };
    const adopted: WindowManagerSnapshot = {
      ...initial,
      revision: initial.revision + 1,
      windows: {
        ...initial.windows,
        [sourceId]: { ...initial.windows[sourceId]!, instanceKey: "term-adopted", route },
      },
    };
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), initial);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    let completeAdoption!: (
      result: Awaited<ReturnType<typeof executeWindowManagerCommand>>
    ) => void;
    vi.mocked(executeWindowManagerCommand)
      .mockImplementationOnce(
        () =>
          new Promise(resolve => {
            completeAdoption = resolve;
          })
      )
      .mockResolvedValueOnce({
        snapshot: { ...adopted, revision: adopted.revision + 1 },
        applied: true,
        changes: EMPTY_CHANGES,
        diagnostics: [],
        client: null,
        deprecations: [],
        rebasedFrom: null,
      });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: sourceId,
      focusOrder: [sourceId],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const adoption = runtime.retargetWindow(sourceId, "term-adopted", route);
    await flushCommandQueue();
    const fresh = runtime.openOrFocus({
      app: "terminal",
      forceNewInstance: true,
      afterWindowId: sourceId,
      route: { pathname: "/terminal", search: { new: "1" } },
    });
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    completeAdoption({
      snapshot: adopted,
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });
    await expect(Promise.all([adoption.completion, fresh.completion])).resolves.toEqual([
      true,
      true,
    ]);
    expect(executeWindowManagerCommand).toHaveBeenNthCalledWith(
      1,
      "workspace:test",
      "marketing",
      "client:web",
      initial.revision,
      expect.objectContaining({ commandId: "window.navigate" }),
      expect.any(AbortSignal)
    );
    expect(executeWindowManagerCommand).toHaveBeenNthCalledWith(
      2,
      "workspace:test",
      "marketing",
      "client:web",
      adopted.revision,
      expect.objectContaining({
        commandId: "window.open",
        payload: expect.objectContaining({
          window: expect.objectContaining({
            app: "terminal",
            stack_target_window_id: sourceId,
            route: { pathname: "/terminal", search: { new: "1" } },
          }),
        }),
      }),
      expect.any(AbortSignal)
    );
    runtime.stop();
  });

  it("Should share one in-flight semantic open instead of creating a duplicate window", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: SNAPSHOT,
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const deepLink = runtime.openOrFocus({
      app: "marketplace",
      route: { pathname: "/marketplace", search: {} },
    });
    const dock = runtime.openOrFocus({ app: "marketplace" });

    expect(dock.windowId).toBe(deepLink.windowId);
    await expect(Promise.all([deepLink.completion, dock.completion])).resolves.toEqual([
      true,
      true,
    ]);
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    expect(executeWindowManagerCommand).toHaveBeenCalledWith(
      "workspace:test",
      "marketing",
      "client:web",
      SNAPSHOT.revision,
      expect.objectContaining({
        commandId: "window.open",
        payload: expect.objectContaining({
          window: expect.objectContaining({ app: "marketplace" }),
        }),
      }),
      expect.any(AbortSignal)
    );
    runtime.stop();
  });

  it("Should name the window a continuation's own retry opens after the open it followed failed [#1655]", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const answer = {
      snapshot: SNAPSHOT,
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    };
    vi.mocked(executeWindowManagerCommand)
      .mockResolvedValueOnce({ ...answer, applied: false })
      .mockResolvedValue(answer);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const first = runtime.openOrFocus({
      app: "marketplace",
      route: { pathname: "/marketplace", search: {} },
    });
    const continuation = runtime.openOrFocus({
      app: "marketplace",
      route: { pathname: "/marketplace", search: { q: "agents" } },
    });

    await expect(continuation.completion).resolves.toBe(true);
    const reopened = vi.mocked(executeWindowManagerCommand).mock.calls.at(-1)?.[4] as unknown as {
      payload: { window: { id: string } };
    };
    expect(reopened.payload.window.id).not.toBe(first.windowId);
    expect(continuation.windowId).toBe(reopened.payload.window.id);
    runtime.stop();
  });

  it("Should reject a semantic-open continuation after the runtime binding changes", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    let resolveOpen!: (result: Awaited<ReturnType<typeof executeWindowManagerCommand>>) => void;
    vi.mocked(executeWindowManagerCommand).mockReturnValueOnce(
      new Promise(resolve => {
        resolveOpen = resolve;
      })
    );
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const first = runtime.openOrFocus({
      app: "session",
      instanceKey: "session-pending",
      route: { pathname: "/sessions/session-pending", search: { tab: "messages" } },
    });
    const continuation = runtime.openOrFocus({
      app: "session",
      instanceKey: "session-pending",
      route: { pathname: "/sessions/session-pending", search: { tab: "events" } },
    });
    await flushCommandQueue();

    const nextSnapshot = { ...SNAPSHOT, workspaceId: "workspace:next" };
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:next", "marketing"),
      nextSnapshot
    );
    queryClient.setQueryData(
      windowManagerKeys.config("workspace:next", "client:next", "marketing"),
      {
        ...SETTINGS_SECTION,
        workspaceId: "workspace:next",
      }
    );
    runtime.bind({
      workspaceId: "workspace:next",
      profileId: "marketing",
      clientId: "client:next",
    });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:next",
      clientId: "client:next",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    resolveOpen({
      snapshot: SNAPSHOT,
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });

    await expect(first.completion).resolves.toBe(true);
    await expect(continuation.completion).resolves.toBe(false);
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    runtime.stop();
  });

  it("Should keep the latest route visible while older navigation commands settle", async () => {
    const initialRoute = { pathname: "/agents", search: {} };
    const releaseRoute = { pathname: "/agents", search: { q: "release" } };
    const opsRoute = {
      pathname: "/agents",
      search: { q: "ops", category: "Engineering / Release" },
    };
    const queryClient = new QueryClient();
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:test", "marketing"),
      snapshotWithAgentsRoute(initialRoute)
    );
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const { answers, waitForCommand } = deferCommandAnswers();
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "app:agents",
      focusOrder: ["app:agents"],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const first = runtime.navigateWindow("app:agents", releaseRoute);
    const second = runtime.navigateWindow("app:agents", opsRoute);

    const routeWhileQueued = runtime.getState().windows["app:agents"]?.route;
    expect(runtime.getState().windows["app:agents"]?.instanceKey).toBeNull();
    await waitForCommand(1);
    answers[0]!({
      snapshot: snapshotWithAgentsRoute(releaseRoute, 8),
      applied: true,
      changes: {
        ...EMPTY_CHANGES,
        windowIds: ["app:agents"],
      },
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });
    await expect(first.completion).resolves.toBe(true);

    const routeAfterIntermediateResult = runtime.getState().windows["app:agents"]?.route;
    await waitForCommand(2);
    expect(executeWindowManagerCommand).toHaveBeenCalledTimes(2);
    answers[1]!({
      snapshot: snapshotWithAgentsRoute(opsRoute, 9),
      applied: true,
      changes: {
        ...EMPTY_CHANGES,
        windowIds: ["app:agents"],
      },
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });

    await expect(second.completion).resolves.toBe(true);
    expect(routeWhileQueued).toEqual(opsRoute);
    expect(routeAfterIntermediateResult).toEqual(opsRoute);
    expect(runtime.getState().windows["app:agents"]?.route).toEqual(opsRoute);
    runtime.stop();
  });

  it.each([
    { label: "named", instanceKey: "reviewer", projectedInstanceKey: "reviewer" },
    { label: "empty", instanceKey: "", projectedInstanceKey: null },
  ])(
    "Should project a pending $label retarget as one semantic route and instance identity",
    async ({ instanceKey, projectedInstanceKey }) => {
      const initialRoute = { pathname: "/agents", search: {} };
      const retargetRoute = { pathname: "/agents/reviewer", search: {} };
      const queryClient = new QueryClient();
      queryClient.setQueryData(
        windowManagerKeys.snapshot("workspace:test", "marketing"),
        snapshotWithAgentsRoute(initialRoute)
      );
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      const { waitForCommand } = deferCommandAnswers();
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient({
        ...CLIENT_VIEW_DEFAULTS,
        workspaceId: "workspace:test",
        clientId: "client:web",
        presentationRevision: 1,
        activeDesktopId: "desktop:one",
        focusedWindowId: "app:agents",
        focusOrder: ["app:agents"],
        connectedAt: "2026-07-22T00:00:00Z",
      });

      runtime.retargetWindow("app:agents", instanceKey, retargetRoute);
      await waitForCommand(1);
      expect(executeWindowManagerCommand).toHaveBeenCalledOnce();

      expect(runtime.getState().windows["app:agents"]).toMatchObject({
        instanceKey: projectedInstanceKey,
        route: retargetRoute,
      });
      runtime.stop();
    }
  );

  it.each(["optimistic", "confirmed"] as const)(
    "Should preserve the authoritative route after rejected %s navigation",
    async projection => {
      const initialRoute = { pathname: "/agents", search: { q: "release" } };
      const rejectedRoute = { pathname: "/agents", search: { q: "ops" } };
      const queryClient = new QueryClient();
      queryClient.setQueryData(
        windowManagerKeys.snapshot("workspace:test", "marketing"),
        snapshotWithAgentsRoute(initialRoute)
      );
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      vi.mocked(executeWindowManagerCommand).mockRejectedValueOnce(
        new Error("navigation rejected")
      );
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient({
        ...CLIENT_VIEW_DEFAULTS,
        workspaceId: "workspace:test",
        clientId: "client:web",
        presentationRevision: 1,
        activeDesktopId: "desktop:one",
        focusedWindowId: "app:agents",
        focusOrder: ["app:agents"],
        connectedAt: "2026-07-22T00:00:00Z",
      });

      const outcome = runtime.navigateWindow("app:agents", rejectedRoute, "replace", projection);

      const pendingRoute = runtime.getState().windows["app:agents"]?.route;
      await expect(outcome.completion).resolves.toBe(false);
      expect(pendingRoute).toEqual(projection === "optimistic" ? rejectedRoute : initialRoute);
      expect(runtime.getState().windows["app:agents"]?.route).toEqual(initialRoute);
      runtime.stop();
    }
  );

  describe("Route-only commands queued behind a session switch", () => {
    const id = "board";
    const binding = {
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
    };
    const client = {
      ...CLIENT_VIEW_DEFAULTS,
      ...binding,
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: id,
      focusOrder: [id],
      connectedAt: "2026-07-22T00:00:00Z",
    };
    const card = (key: string, open = true): OsWindowRoute => ({
      pathname: `/agents/general/sessions/${key}`,
      search: open ? { drawer: "open" } : {},
    });
    const answer = (revision: number, key: string, open = true): CommandAnswer => ({
      snapshot: {
        ...withWindows([testWindow(id, "session", card(key, open), { instanceKey: key })]),
        revision,
      },
      applied: true,
      changes: { ...EMPTY_CHANGES, windowIds: [id] },
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });

    function conflictAt(revision: number) {
      return new WindowManagerApiError("Window layout changed.", 409, {
        error: "Window layout changed.",
        code: "revision_conflict",
        workspaceId: binding.workspaceId,
        currentRevision: revision,
        conflicts: [],
        diagnostics: [],
      });
    }

    function boardRuntime(initialKey = "a") {
      const queryClient = new QueryClient();
      const publishSnapshot = (snapshot: WindowManagerSnapshot, scope = binding) => {
        const snapshotKey = windowManagerKeys.snapshot(scope.workspaceId, scope.profileId);
        queryClient.setQueryData<WindowManagerSnapshot>(snapshotKey, current =>
          reconcileWindowManagerSnapshot(current, snapshot)
        );
      };
      publishSnapshot(answer(7, initialKey).snapshot);
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.start();
      runtime.bind(binding);
      runtime.setClient(client);
      const send = vi.mocked(executeWindowManagerCommand);
      onTestFinished(() => {
        runtime.stop();
        send.mockReset();
      });
      const close = (key: string) =>
        runtime.navigateWindow(id, card(key, false), "replace", "confirmed");
      const rebind = (scope: typeof binding) => {
        runtime.unbind();
        publishSnapshot(
          { ...answer(7, initialKey).snapshot, workspaceId: scope.workspaceId },
          scope
        );
        queryClient.setQueryData(
          windowManagerKeys.config(scope.workspaceId, scope.clientId, scope.profileId),
          SETTINGS_SECTION
        );
        runtime.bind(scope);
        runtime.setClient({ ...client, ...scope });
      };
      return { runtime, send, close, publishSnapshot, rebind };
    }

    function navigationEvent(revision: number): WindowManagerEvent {
      return {
        workspaceId: binding.workspaceId,
        revision,
        commandId: "window.navigate",
        changes: { ...EMPTY_CHANGES, windowIds: [id] },
        actor: { kind: "web", id: binding.clientId },
        origin: "web",
        occurredAt: SNAPSHOT.updatedAt,
      };
    }

    function drawerHistory() {
      const board = boardRuntime();
      const router = { navigate: vi.fn(), replace: vi.fn() };
      const coordinator = new RoutingCoordinator(board.runtime, router);
      coordinator.completeHydration();
      router.replace.mockClear();
      const closeDrawer = () =>
        coordinator.userRetarget(id, {
          app: "session",
          instanceKey: "a",
          route: card("a", false),
        });
      return { ...board, coordinator, router, closeDrawer };
    }

    function backToBoard(runtime: WindowManagerRuntime, key: string) {
      const href = (route: OsWindowRoute) => route.pathname + defaultStringifySearch(route.search);
      const open = href(card(key));
      const closed = href(card(key, false));
      const history = createMemoryHistory({ initialEntries: ["/vault", open, "/settings"] });
      history.back({ ignoreBlocker: true });
      expect(history.location.href).toBe(open);
      const coordinator = new RoutingCoordinator(
        runtime,
        new RouterEntryBridge(history, href).port
      );
      coordinator.completeHydration();
      const closing = coordinator.userRetarget(id, {
        app: "session",
        instanceKey: key,
        route: card(key, false),
      });
      return { coordinator, closing, history, open, closed };
    }

    it.each(["event first", "snapshot first", "tab flush"] as const)(
      "Should push once before the drawer reply when the visible commit belongs to this command (%s)",
      async order => {
        const { runtime, router, closeDrawer, publishSnapshot } = drawerHistory();
        const { answers, waitForCommand } = deferCommandAnswers();
        const closing = closeDrawer();
        await waitForCommand(1);
        const revision = order === "tab flush" ? 9 : 8;
        const reply = answer(revision, "a", false);
        if (order === "tab flush") {
          runtime.navigationEvents.receive(binding, {
            ...navigationEvent(8),
            commandId: "window.tab.activate",
            actor: { kind: "system", id: "active_coalescer" },
            origin: "active_coalescer",
          });
        }
        const event = navigationEvent(revision);
        if (order === "snapshot first") publishSnapshot(reply.snapshot);
        else runtime.navigationEvents.receive(binding, event);
        expect(router.navigate).not.toHaveBeenCalled();
        if (order === "snapshot first") runtime.navigationEvents.receive(binding, event);
        else publishSnapshot(reply.snapshot);
        expect(router.navigate).toHaveBeenCalledExactlyOnceWith(card("a", false));
        runtime.navigationEvents.receive(binding, event);
        answers[0]!(reply);
        await expect(closing).resolves.toBe(true);
        expect(router.navigate).toHaveBeenCalledOnce();
        expect(router.replace).not.toHaveBeenCalled();
      }
    );

    it.each([
      "other client",
      "other profile",
      "other workspace",
      "other window",
      "other command",
      "foreign origin",
      "foreign actor",
      "revision gap",
      "different timestamp",
      "reset",
      "no event",
    ] as const)(
      "Should require a successful reply when a matching snapshot lacks local evidence (%s)",
      async reason => {
        const { runtime, router, closeDrawer, publishSnapshot } = drawerHistory();
        const { answers, waitForCommand } = deferCommandAnswers();
        const closing = closeDrawer();
        await waitForCommand(1);
        const revision = reason === "revision gap" ? 9 : 8;
        const reply = answer(revision, "a", false);
        const event = navigationEvent(revision);
        const scope = { ...binding };
        if (reason === "other client") event.actor.id = "client:other";
        if (reason === "other profile") scope.profileId = "other";
        if (reason === "other workspace") event.workspaceId = "other";
        if (reason === "other window") event.changes.windowIds = ["other"];
        if (reason === "other command") event.commandId = "window.open";
        if (reason === "foreign origin") event.origin = "cli";
        if (reason === "foreign actor") event.actor.kind = "agent";
        if (reason === "different timestamp") event.occurredAt = "2026-07-22T00:00:01Z";
        if (reason !== "no event") runtime.navigationEvents.receive(scope, event);
        if (reason === "reset") runtime.navigationEvents.receive(binding, null);
        publishSnapshot(reply.snapshot);
        expect(router.navigate).not.toHaveBeenCalled();
        answers[0]!(reply);
        await expect(closing).resolves.toBe(true);
        expect(router.navigate).toHaveBeenCalledExactlyOnceWith(card("a", false));
        expect(router.replace).not.toHaveBeenCalled();
      }
    );

    it.each(["queued", "remote while queued", "lost reply"] as const)(
      "Should not transfer an earlier navigate event to an identical drawer close (%s)",
      async race => {
        const { runtime, send, router, coordinator, closeDrawer, close, publishSnapshot } =
          drawerHistory();
        const first = createDeferred<CommandAnswer>();
        const second = createDeferred<CommandAnswer>();
        send.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
        const remote = race === "remote while queued";
        const earlier = remote ? runtime.focusWindow(id) : close("a");
        await flushCommandQueue();
        const closing = closeDrawer();
        expect(send).toHaveBeenCalledOnce();
        if (race === "lost reply") {
          first.reject(new Error("Connection lost after admission"));
          await expect(earlier.completion).resolves.toBe(false);
          await flushCommandQueue();
          expect(send).toHaveBeenCalledTimes(2);
        }
        const reply = answer(8, "a", false);
        const event = navigationEvent(8);
        if (remote) event.actor.id = "client:other";
        runtime.navigationEvents.receive(binding, event);
        publishSnapshot(reply.snapshot);
        coordinator.reportAuthoritativeState();
        expect(router.navigate).not.toHaveBeenCalled();
        if (race !== "lost reply") {
          first.resolve(
            remote ? { ...answer(7, "a"), applied: false, changes: EMPTY_CHANGES } : reply
          );
          await expect(earlier.completion).resolves.toBe(!remote);
          await flushCommandQueue();
          expect(send.mock.calls[1]?.[3]).toBe(8);
          expect(router.navigate).not.toHaveBeenCalled();
        }
        second.resolve({ ...reply, applied: false, changes: EMPTY_CHANGES });
        await expect(closing).resolves.toBe(false);
        expect(router.navigate).not.toHaveBeenCalled();
        expect(router.replace).toHaveBeenCalledExactlyOnceWith(card("a", false));
      }
    );

    it.each(["before leaving", "while away", "after returning"] as const)(
      "Should preserve Forward on returning to a board if the first close lost its reply %s",
      async when => {
        const { runtime, send, close, publishSnapshot, rebind } = boardRuntime();
        const first = createDeferred<CommandAnswer>();
        const second = createDeferred<CommandAnswer>();
        send.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
        const earlier = close("a");
        await flushCommandQueue();
        const loseReply = async () => {
          first.reject(new Error("Response lost after admission"));
          await expect(earlier.completion).resolves.toBe(false);
        };
        if (when === "before leaving") await loseReply();
        rebind({ ...binding, workspaceId: "workspace:away" });
        if (when === "while away") await loseReply();
        rebind(binding);
        const { coordinator, closing, history, open, closed } = backToBoard(runtime, "a");
        if (when === "after returning") {
          // A workspace round trip does not start a second command queue.
          await flushCommandQueue();
          expect(send).toHaveBeenCalledOnce();
          await loseReply();
        }
        await flushCommandQueue();
        expect(send.mock.calls.map(call => [call[0], call[3]])).toEqual([
          [binding.workspaceId, 7],
          [binding.workspaceId, 7],
        ]);

        const committed = answer(8, "a", false).snapshot;
        runtime.navigationEvents.receive(binding, navigationEvent(8));
        publishSnapshot(committed);
        coordinator.reportAuthoritativeState();
        expect(history.location.href).toBe(open);
        vi.mocked(fetchWindowManagerSnapshot).mockResolvedValueOnce(committed);
        second.reject(conflictAt(8));
        await expect(closing).resolves.toBe(false);
        expect(history.location.href).toBe(closed);
        history.forward({ ignoreBlocker: true });
        expect(history.location.href).toBe("/settings");
        history.back({ ignoreBlocker: true });
        expect(history.location.href).toBe(closed);
        history.back({ ignoreBlocker: true });
        expect(history.location.href).toBe("/vault");
      }
    );

    it.each(["close A", "retarget to closed B"] as const)(
      "Should allow early Back on B after its applied retarget rules out a lost %s",
      async prior => {
        const { runtime, send, close, publishSnapshot } = boardRuntime();
        send
          .mockRejectedValueOnce(new Error("Lost response"))
          .mockResolvedValueOnce(answer(8, "b"));
        const lost =
          prior === "close A" ? close("a") : runtime.retargetWindow(id, "b", card("b", false));
        await expect(lost.completion).resolves.toBe(false);
        const switched = runtime.retargetWindow(id, "b", card("b"));
        await expect(switched.completion).resolves.toBe(true);
        const { answers, waitForCommand } = deferCommandAnswers();
        const { closing, history, open, closed } = backToBoard(runtime, "b");
        await waitForCommand(1);
        expect(send.mock.calls[2]?.[3]).toBe(8);
        const reply = answer(9, "b", false);
        runtime.navigationEvents.receive(binding, navigationEvent(9));
        publishSnapshot(reply.snapshot);
        expect(history.location.href).toBe(closed);
        history.back({ ignoreBlocker: true });
        expect(history.location.href).toBe(open);
        answers[0]!(reply);
        await expect(closing).resolves.toBe(true);
        expect(history.location.href).toBe(open);
        history.forward({ ignoreBlocker: true });
        expect(history.location.href).toBe(closed);
      }
    );

    it.each(["workspace", "profile", "client", "route", "instance"] as const)(
      "Should allow early Back when a lost navigate targeted a different %s",
      async difference => {
        const { runtime, send, publishSnapshot, rebind } = boardRuntime();
        send.mockRejectedValueOnce(new Error("Lost response"));
        const target = card("a", false);
        if (difference === "route") target.search = { workspace: "w" };
        const lost =
          difference === "instance"
            ? runtime.retargetWindow(id, "other", target)
            : runtime.navigateWindow(id, target);
        await expect(lost.completion).resolves.toBe(false);
        const scope = { ...binding };
        if (difference === "workspace") scope.workspaceId = "workspace:other";
        if (difference === "profile") scope.profileId = "different";
        if (difference === "client") scope.clientId = "client:other";
        if (difference !== "route" && difference !== "instance") rebind(scope);
        const { answers, waitForCommand } = deferCommandAnswers();
        const { closing, history, closed } = backToBoard(runtime, "a");
        await waitForCommand(1);
        const reply = answer(8, "a", false);
        reply.snapshot.workspaceId = scope.workspaceId;
        const event = navigationEvent(8);
        event.workspaceId = scope.workspaceId;
        event.actor.id = scope.clientId;
        runtime.navigationEvents.receive(scope, event);
        publishSnapshot(reply.snapshot, scope);
        expect(history.location.href).toBe(closed);
        answers[0]!(reply);
        await expect(closing).resolves.toBe(true);
      }
    );

    it.each(["tab flush", "focus reply", "other profile commit", "lost pop"] as const)(
      "Should retain a possible predecessor after a %s",
      async evidence => {
        const { runtime, send, close, publishSnapshot, rebind } = boardRuntime();
        send.mockRejectedValueOnce(new Error("Lost response"));
        if (evidence === "lost pop") {
          const snapshot = answer(8, "a").snapshot;
          publishSnapshot({
            ...snapshot,
            windows: { [id]: { ...snapshot.windows[id], navStack: [card("a", false)] } },
          });
          await expect(runtime.popWindowRoute(id).completion).resolves.toBe(false);
        } else await expect(close("a").completion).resolves.toBe(false);
        if (evidence === "other profile commit") {
          rebind({ ...binding, profileId: "other" });
          send.mockResolvedValueOnce(answer(8, "b"));
          await expect(runtime.retargetWindow(id, "b", card("b")).completion).resolves.toBe(true);
          rebind(binding);
        } else if (evidence === "focus reply") {
          // Presentation can return the coalescer's revision without writing it.
          send.mockResolvedValueOnce({
            ...answer(8, "a"),
            changes: { ...EMPTY_CHANGES, clientIds: [binding.clientId] },
            client,
          });
          await expect(runtime.focusWindow(id).completion).resolves.toBe(true);
        }
        const second = createDeferred<CommandAnswer>();
        send.mockReturnValueOnce(second.promise);
        const { history, open, closing } = backToBoard(runtime, "a");
        await flushCommandQueue();
        if (evidence === "tab flush") {
          runtime.navigationEvents.receive(binding, {
            ...navigationEvent(8),
            commandId: "window.tab.activate",
            actor: { kind: "system", id: "active_coalescer" },
            origin: "active_coalescer",
          });
        }
        const revision = evidence === "other profile commit" ? 8 : 9;
        const committed = answer(revision, "a", false).snapshot;
        runtime.navigationEvents.receive(binding, navigationEvent(revision));
        publishSnapshot(committed);
        expect(history.location.href).toBe(open);
        vi.mocked(fetchWindowManagerSnapshot).mockResolvedValueOnce(committed);
        second.reject(conflictAt(revision));
        await expect(closing).resolves.toBe(false);
        history.forward({ ignoreBlocker: true });
        expect(history.location.href).toBe("/settings");
      }
    );

    it.each([
      [29_997, "conflict"],
      [30_001, "conflict"],
      [29_999, "applied"],
      [30_001, "applied"],
    ] as const)(
      "Should wait for HTTP when a close is repeated after %i ms and the same event could belong to either request (%s)",
      async (delay, outcome) => {
        vi.useFakeTimers({ toFake: ["performance", "setTimeout", "clearTimeout"] });
        onTestFinished(() => {
          vi.useRealTimers();
        });
        const { runtime, send, close, publishSnapshot } = boardRuntime();
        send.mockRejectedValueOnce(new Error("Connection lost"));
        await expect(close("a").completion).resolves.toBe(false);
        vi.advanceTimersByTime(delay);
        const second = createDeferred<CommandAnswer>();
        send.mockReturnValueOnce(second.promise);
        const { coordinator, closing, history, open, closed } = backToBoard(runtime, "a");
        await flushCommandQueue();
        expect(send.mock.calls.map(call => call[3])).toEqual([7, 7]);
        // The 30 s server deadline may pass before dispatch or while the frame is in transit.
        vi.advanceTimersByTime(2);
        const reply = answer(8, "a", false);
        runtime.navigationEvents.receive(binding, navigationEvent(8));
        publishSnapshot(reply.snapshot);
        coordinator.reportAuthoritativeState();
        expect(history.location.href).toBe(open);
        if (outcome === "conflict") {
          vi.mocked(fetchWindowManagerSnapshot).mockResolvedValueOnce(reply.snapshot);
          second.reject(conflictAt(8));
          await expect(closing).resolves.toBe(false);
          expect(history.location.href).toBe(closed);
          history.forward({ ignoreBlocker: true });
          expect(history.location.href).toBe("/settings");
          return;
        }
        second.resolve(reply);
        await expect(closing).resolves.toBe(true);
        expect(history.location.href).toBe(closed);
        history.back({ ignoreBlocker: true });
        expect(history.location.href).toBe(open);
      }
    );

    it.each(["repeated", "distinct", "other profile", "newer commit"] as const)(
      "Should protect history after a burst of lost navigations (%s)",
      async burst => {
        const { runtime, send, publishSnapshot, rebind } = boardRuntime();
        send.mockRejectedValue(new Error("Response lost"));
        // Exceed the retained destination limit. Repeating one unrelated request
        // must not suppress the close. Evicting a possible close must not prove it.
        const failed = Array.from({ length: 65 }, (_, index) => {
          const target = card("a", false);
          if (burst === "repeated" || index > 0) {
            target.search = { workspace: burst === "repeated" ? "w" : String(index) };
          }
          return runtime.navigateWindow(id, target, "replace", "confirmed").completion;
        });
        expect(await Promise.all(failed)).toEqual(Array(65).fill(false));
        expect(send).toHaveBeenCalledTimes(65);
        const scope = burst === "other profile" ? { ...binding, profileId: "other" } : binding;
        if (burst === "other profile") rebind(scope);
        const switched = burst === "newer commit";
        if (switched) {
          send.mockResolvedValueOnce(answer(8, "b"));
          await expect(runtime.retargetWindow(id, "b", card("b")).completion).resolves.toBe(true);
        }
        const { answers, waitForCommand } = deferCommandAnswers();
        const key = switched ? "b" : "a";
        const { closing, history, open, closed } = backToBoard(runtime, key);
        await waitForCommand(1);
        const reply = answer(switched ? 9 : 8, key, false);
        runtime.navigationEvents.receive(scope, navigationEvent(reply.snapshot.revision));
        publishSnapshot(reply.snapshot, scope);
        expect(history.location.href).toBe(burst === "distinct" ? open : closed);
        answers[0]!(reply);
        await expect(closing).resolves.toBe(true);
        expect(history.location.href).toBe(closed);
      }
    );

    it.each(["route", "instance"] as const)(
      "Should reject a matching projection when the authoritative %s differs",
      async reason => {
        const { runtime, close, publishSnapshot } = boardRuntime();
        const { answers, waitForCommand } = deferCommandAnswers();
        const command = close("a");
        const observation = command.observeNavigation?.(vi.fn());
        await waitForCommand(1);
        const overlay = runtime.retargetWindow(id, "a", card("a", false));
        runtime.navigationEvents.receive(binding, navigationEvent(8));
        const other = answer(8, "a");
        if (reason === "instance") {
          other.snapshot = {
            ...other.snapshot,
            windows: {
              [id]: { ...other.snapshot.windows[id], instanceKey: "b", route: card("a", false) },
            },
          };
        }
        publishSnapshot(other.snapshot);
        expect(runtime.getState().windows[id]).toMatchObject({
          instanceKey: "a",
          route: card("a", false),
        });
        expect(observation?.visible(false)).toBe(false);
        expect(observation?.visible(true)).toBe(false);
        observation?.unsubscribe();
        answers[0]!(other);
        await waitForCommand(2);
        answers[1]!(answer(9, "a", false));
        await expect(overlay.completion).resolves.toBe(true);
        expect(observation?.visible(true)).toBe(false);
      }
    );

    it.each(["other window", "explicit refusal"] as const)(
      "Should still allow an owned push after an unrelated failure (%s)",
      async reason => {
        const { runtime, router, closeDrawer, send, publishSnapshot } = drawerHistory();
        const error =
          reason === "other window"
            ? new Error("Connection lost")
            : new WindowManagerApiError("Refused", 422, null);
        send.mockRejectedValueOnce(error);
        const failed = runtime.navigateWindow(
          reason === "other window" ? "other" : id,
          card("a", false)
        );
        await expect(failed.completion).resolves.toBe(false);
        const { answers, waitForCommand } = deferCommandAnswers();
        const closing = closeDrawer();
        await waitForCommand(1);
        const reply = answer(8, "a", false);
        runtime.navigationEvents.receive(binding, navigationEvent(8));
        publishSnapshot(reply.snapshot);
        expect(router.navigate).toHaveBeenCalledExactlyOnceWith(card("a", false));
        answers[0]!(reply);
        await expect(closing).resolves.toBe(true);
        expect(router.navigate).toHaveBeenCalledOnce();
      }
    );

    it("Should reconcile revision 9 when the drawer reply for revision 8 arrives late", async () => {
      const { runtime, coordinator, router, closeDrawer, publishSnapshot } = drawerHistory();
      const { answers, waitForCommand } = deferCommandAnswers();
      const closing = closeDrawer();
      await waitForCommand(1);
      runtime.navigationEvents.receive(binding, navigationEvent(8));
      const newer = answer(9, "a").snapshot;
      const route = { ...card("a"), search: { drawer: "open", workspace: "w" } };
      publishSnapshot({ ...newer, windows: { [id]: { ...newer.windows[id], route } } });
      coordinator.reportAuthoritativeState();
      expect(router.replace).not.toHaveBeenCalled();
      answers[0]!(answer(8, "a", false));
      await expect(closing).resolves.toBe(true);
      expect(runtime.getState().snapshot?.revision).toBe(9);
      expect(router.replace).toHaveBeenCalledExactlyOnceWith(route);
      expect(router.navigate).not.toHaveBeenCalled();
    });

    it.each(["confirmed", "optimistic"] as const)(
      "Should discard a failed switch's %s close and the following reopen",
      async projection => {
        const { runtime, send, close } = boardRuntime();
        send.mockRejectedValue(new WindowManagerApiError("Switch refused", 503, null));
        const switching = runtime.retargetWindow(id, "b", card("b"));
        expect(runtime.getState().windows[id]).toMatchObject({
          instanceKey: "b",
          route: card("b"),
        });
        const closing = runtime.navigateWindow(id, card("b", false), "replace", projection);
        expect(runtime.getState().windows[id]).toMatchObject({
          instanceKey: "b",
          route: card("b", projection === "confirmed"),
        });
        const reopening = runtime.navigateWindow(id, card("b"), "replace", "confirmed");
        expect(closing.accepted && reopening.accepted).toBe(true);
        await expect(
          Promise.all([switching.completion, closing.completion, reopening.completion])
        ).resolves.toEqual([false, false, false]);
        expect(send).toHaveBeenCalledOnce();
        expect(runtime.getState().windows[id]).toMatchObject({
          instanceKey: "a",
          route: card("a"),
        });
        expect(windowManagerStore.getSnapshot().context.routeIntents[id]).toBeUndefined();
        send.mockResolvedValueOnce(answer(8, "a", false));
        await expect(close("a").completion).resolves.toBe(true);
        expect(send.mock.calls[1]?.[4].payload).toEqual({ window_id: id, route: card("a", false) });
      }
    );

    it.each([
      { result: "applied", switched: true },
      { result: "refused", switched: false },
    ])(
      "Should preserve the lookup revision for absent A when another client opens it and B is $result",
      async ({ switched }) => {
        const { runtime, send } = boardRuntime("c");
        if (switched) {
          send.mockResolvedValueOnce(answer(8, "b")).mockResolvedValueOnce(answer(9, "b", false));
        } else {
          send.mockRejectedValueOnce(new WindowManagerApiError("Switch refused", 503, null));
        }
        // A was absent during the switch from C to B. A different client then
        // opened A on another tab or took over the board after the refusal.
        const landing = switched ? "other" : id;
        const a = testWindow(landing, "session", card("a"), { instanceKey: "a" });
        const snapshot = withWindows(
          switched ? [testWindow(id, "session", card("b", false), { instanceKey: "b" }), a] : [a],
          { ...SNAPSHOT, revision: switched ? 10 : 8 }
        );
        vi.mocked(fetchWindowManagerSnapshot).mockResolvedValueOnce(snapshot);
        send.mockRejectedValueOnce(conflictAt(snapshot.revision)).mockResolvedValueOnce({
          ...answer(snapshot.revision, "a"),
          snapshot,
          changes: { ...EMPTY_CHANGES, clientIds: [binding.clientId] },
          client: {
            ...client,
            presentationRevision: 2,
            focusedWindowId: landing,
            focusOrder: [landing],
          },
        });

        const switching = runtime.retargetWindow(id, "b", card("b"));
        const closing = runtime.navigateWindow(id, card("b", false));
        expect(runtime.getState().windows[id]).toMatchObject({
          instanceKey: "b",
          route: card("b", false),
        });
        const selecting = runtime.openOrFocus({
          app: "session",
          instanceKey: "a",
          route: card("a"),
        });
        const requestedId = selecting.windowId;
        expect(requestedId).not.toBe(id);
        await expect(
          Promise.all([switching.completion, closing.completion, selecting.completion])
        ).resolves.toEqual([switched, switched, true]);
        expect(send.mock.calls.map(call => [call[3], call[4].commandId, call[4].payload])).toEqual([
          [7, "window.navigate", { window_id: id, instance_key: "b", route: card("b") }],
          ...(switched ? [[8, "window.navigate", { window_id: id, route: card("b", false) }]] : []),
          [
            7,
            "window.open",
            {
              window: {
                id: requestedId,
                app: "session",
                instance_key: "a",
                route: card("a"),
                desktop_id: "desktop:one",
              },
            },
          ],
          [snapshot.revision, "window.focus", { window_id: landing, direction: "" }],
        ]);
        expect(selecting.windowId).toBe(landing);
        expect(runtime.getState().focusedId).toBe(landing);
        expect(runtime.getState().windows[landing]).toMatchObject({
          instanceKey: "a",
          route: card("a"),
        });
      }
    );

    it.each([
      { timing: "same turn", switched: true, drawer: true, projection: "optimistic" },
      { timing: "same turn", switched: false, drawer: true, projection: "optimistic" },
      { timing: "in flight", switched: true, drawer: false, projection: "optimistic" },
      { timing: "in flight", switched: false, drawer: false, projection: "optimistic" },
      { timing: "in flight", switched: false, drawer: true, projection: "optimistic" },
      { timing: "socket first", switched: true, drawer: false, projection: "confirmed" },
      { timing: "socket first", switched: true, drawer: false, projection: "optimistic" },
    ] as const)(
      "Should resolve A once after B ($timing, $projection close, applied=$switched, drawer=$drawer)",
      async ({ timing, switched, drawer, projection }) => {
        const { runtime, send, publishSnapshot } = boardRuntime();
        const reply = createDeferred<CommandAnswer>();
        send.mockReturnValueOnce(reply.promise);
        const switching = runtime.retargetWindow(id, "b", card("b"));
        if (timing !== "same turn") await flushCommandQueue();
        expect(send).toHaveBeenCalledTimes(timing === "same turn" ? 0 : 1);
        if (timing === "socket first") {
          // The stream updates the cache before the HTTP reply releases the queue.
          publishSnapshot(answer(8, "b").snapshot);
          expect(runtime.getState().snapshot?.windows[id]?.instanceKey).toBe("b");
        }
        const closing = runtime.navigateWindow(id, card("b", false), "replace", projection);
        expect(runtime.getState().windows[id]).toMatchObject({
          instanceKey: "b",
          route: card("b", projection === "confirmed"),
        });
        // The ordinary palette requests the session route without drawer=open.
        const route = card("a", drawer);
        const selecting = runtime.openOrFocus({ app: "session", instanceKey: "a", route });
        const requestedId = selecting.windowId;
        expect(requestedId).not.toBe(id);
        const landing = switched ? requestedId : id;
        const a = testWindow(landing, "session", route, { instanceKey: "a" });
        const b = testWindow(id, "session", card("b", false), { instanceKey: "b" });
        const snapshot = withWindows(switched ? [b, a] : [a], {
          ...SNAPSHOT,
          revision: switched ? 10 : drawer ? 7 : 8,
        });
        if (switched) send.mockResolvedValueOnce(answer(9, "b", false));
        send.mockResolvedValueOnce({
          snapshot,
          applied: true,
          changes: { ...EMPTY_CHANGES, windowIds: [landing], clientIds: [binding.clientId] },
          client: {
            ...client,
            presentationRevision: 2,
            focusedWindowId: landing,
            focusOrder: [landing],
          },
          diagnostics: [],
          deprecations: [],
          rebasedFrom: null,
        });
        if (switched) reply.resolve(answer(8, "b"));
        else reply.reject(new WindowManagerApiError("Switch refused", 503, null));
        await expect(
          Promise.all([switching.completion, closing.completion, selecting.completion])
        ).resolves.toEqual([switched, switched, true]);
        const choice = switched
          ? {
              commandId: "window.open",
              payload: {
                window: {
                  id: requestedId,
                  app: "session",
                  instance_key: "a",
                  route,
                  desktop_id: "desktop:one",
                },
              },
              expectedRevision: 9,
            }
          : drawer
            ? {
                commandId: "window.focus",
                payload: { window_id: id, direction: "" },
                expectedRevision: 7,
              }
            : {
                commandId: "window.navigate",
                payload: { window_id: id, route },
                expectedRevision: 7,
              };
        expect(send.mock.calls.map(call => [call[3], call[4]])).toEqual([
          [
            7,
            {
              commandId: "window.navigate",
              payload: { window_id: id, instance_key: "b", route: card("b") },
            },
          ],
          ...(switched
            ? [
                [
                  8,
                  {
                    commandId: "window.navigate",
                    payload: { window_id: id, route: card("b", false) },
                  },
                ],
              ]
            : []),
          [choice.expectedRevision, choice],
        ]);
        expect(fetchWindowManagerSnapshot).not.toHaveBeenCalled();
        expect(selecting.windowId).toBe(landing);
        expect(runtime.getState().focusedId).toBe(landing);
        expect(runtime.getState().windows[landing]).toMatchObject({ instanceKey: "a", route });
        expect(Object.keys(runtime.getState().windows)).toHaveLength(switched ? 2 : 1);
        expect(windowManagerStore.getSnapshot().context.routeIntents[id]).toBeUndefined();
      }
    );

    it("Should remember the new switch's source and honor a newer owner over its late reply", async () => {
      const { runtime, send, publishSnapshot } = boardRuntime();
      const first = createDeferred<CommandAnswer>();
      const second = createDeferred<CommandAnswer>();
      send
        .mockReturnValueOnce(first.promise)
        .mockReturnValueOnce(second.promise)
        .mockResolvedValueOnce(answer(11, "b", false));
      const toB = runtime.retargetWindow(id, "b", card("b"));
      await flushCommandQueue();
      publishSnapshot(answer(8, "b").snapshot);
      const toC = runtime.retargetWindow(id, "c", card("c"));
      first.resolve(answer(8, "b"));
      await expect(toB.completion).resolves.toBe(true);
      await flushCommandQueue();
      expect(send).toHaveBeenCalledTimes(2);
      const closing = runtime.navigateWindow(id, card("c", false));
      publishSnapshot(answer(9, "c").snapshot);
      const selecting = runtime.openOrFocus({
        app: "session",
        instanceKey: "b",
        route: card("b", false),
      });

      // Another client returns the window to B while C's reply is still in flight.
      publishSnapshot(answer(10, "b").snapshot);
      second.resolve(answer(9, "c"));
      await expect(
        Promise.all([toC.completion, closing.completion, selecting.completion])
      ).resolves.toEqual([true, false, true]);
      expect(send.mock.calls.map(call => [call[3], call[4].commandId, call[4].payload])).toEqual([
        [7, "window.navigate", { window_id: id, instance_key: "b", route: card("b") }],
        [8, "window.navigate", { window_id: id, instance_key: "c", route: card("c") }],
        [10, "window.navigate", { window_id: id, route: card("b", false) }],
      ]);
      expect(selecting.windowId).toBe(id);
      expect(runtime.getState().windows[id]).toMatchObject({
        instanceKey: "b",
        route: card("b", false),
      });
    });

    it("Should resolve a palette choice before a later switch even when its projection is already visible", async () => {
      const { runtime, send } = boardRuntime();
      const reply = createDeferred<CommandAnswer>();
      send
        .mockReturnValueOnce(reply.promise)
        .mockResolvedValueOnce(answer(8, "a", false))
        .mockResolvedValueOnce(answer(9, "c"));
      const switching = runtime.retargetWindow(id, "b", card("b"));
      await flushCommandQueue();
      const selecting = runtime.openOrFocus({
        app: "session",
        instanceKey: "a",
        route: card("a", false),
      });
      const last = runtime.retargetWindow(id, "c", card("c"));
      expect(runtime.getState().windows[id]?.instanceKey).toBe("c");
      reply.reject(new WindowManagerApiError("Switch refused", 503, null));
      await expect(
        Promise.all([switching.completion, selecting.completion, last.completion])
      ).resolves.toEqual([false, true, true]);
      expect(send.mock.calls.map(call => [call[3], call[4].payload])).toEqual([
        [7, { window_id: id, instance_key: "b", route: card("b") }],
        [7, { window_id: id, route: card("a", false) }],
        [8, { window_id: id, instance_key: "c", route: card("c") }],
      ]);
      expect(selecting.windowId).toBe(id);
      expect(runtime.getState().windows[id]).toMatchObject({ instanceKey: "c", route: card("c") });
    });

    it.each(["retry", "expire", "rebind"] as const)(
      "Should respect the original deadline and binding during a real lookup conflict (%s)",
      async action => {
        const { runtime, send } = boardRuntime();
        const reply = createDeferred<CommandAnswer>();
        const refresh = createDeferred<WindowManagerSnapshot>();
        const started = createDeferred<void>();
        vi.mocked(fetchWindowManagerSnapshot).mockImplementationOnce(() => {
          started.resolve();
          return refresh.promise;
        });
        const route = card("a", false);
        const landing = "other";
        const snapshot = withWindows(
          [
            testWindow(id, "session", card("b", false), { instanceKey: "b" }),
            testWindow(landing, "session", route, { instanceKey: "a" }),
          ],
          { ...SNAPSHOT, revision: 10 }
        );
        send
          .mockReturnValueOnce(reply.promise)
          .mockResolvedValueOnce(answer(9, "b", false))
          .mockRejectedValueOnce(conflictAt(10))
          .mockResolvedValueOnce({
            snapshot,
            applied: true,
            changes: { ...EMPTY_CHANGES, clientIds: [binding.clientId] },
            client: {
              ...client,
              presentationRevision: 2,
              focusedWindowId: landing,
              focusOrder: [landing, id],
            },
            diagnostics: [],
            deprecations: [],
            rebasedFrom: null,
          });
        const switching = runtime.retargetWindow(id, "b", card("b"));
        await flushCommandQueue();
        const closing = runtime.navigateWindow(id, card("b", false));
        const deadline = new AbortController();
        const timeout = vi.spyOn(AbortSignal, "timeout").mockReturnValueOnce(deadline.signal);
        const selecting = runtime.openOrFocus({
          app: "session",
          instanceKey: "a",
          route,
          placement: "split",
          splitEdge: "right",
        });
        timeout.mockRestore();
        const requestedId = selecting.windowId;
        reply.resolve(answer(8, "b"));
        await started.promise;
        await expect(Promise.all([switching.completion, closing.completion])).resolves.toEqual([
          true,
          true,
        ]);
        expect(send.mock.calls[2]?.[3]).toBe(9);
        expect(send.mock.calls[2]?.[4]).toEqual({
          commandId: "window.open",
          expectedRevision: 9,
          payload: {
            window: {
              id: requestedId,
              app: "session",
              instance_key: "a",
              route,
              desktop_id: "desktop:one",
              insert_tiled: true,
              insert_edge: "right",
            },
          },
        });
        expect(send.mock.calls[2]?.[5]).toBe(deadline.signal);
        const idle = createDeferred<void>();
        const subscription = windowManagerStore.subscribe(({ context }) => {
          if (context.commandState.status === "idle") idle.resolve();
        });
        onTestFinished(() => subscription.unsubscribe());
        if (action === "expire") {
          deadline.abort();
          // The UI can finish the gesture without waiting for shared recovery.
          await expect(selecting.completion).resolves.toBe(false);
        } else if (action === "rebind") {
          runtime.unbind();
          runtime.bind(binding);
          runtime.setClient(client);
        }
        refresh.resolve(snapshot);
        await idle.promise;
        await expect(selecting.completion).resolves.toBe(action === "retry");
        expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();
        expect(send).toHaveBeenCalledTimes(action === "retry" ? 4 : 3);
        if (action === "retry") {
          expect(send.mock.calls[3]?.[3]).toBe(10);
          expect(send.mock.calls[3]?.[4]).toEqual({
            commandId: "window.focus",
            payload: { window_id: landing, direction: "" },
            expectedRevision: 10,
          });
          expect(send.mock.calls[3]?.[5]).toBe(deadline.signal);
          expect(selecting.windowId).toBe(landing);
          expect(runtime.getState().focusedId).toBe(landing);
        }
      }
    );

    it.each([
      { action: "expire", socketFirst: false },
      { action: "rebind", socketFirst: false },
      { action: "expire", socketFirst: true },
      { action: "rebind", socketFirst: true },
    ])(
      "Should drop the old palette choice before its turn on $action (socket first=$socketFirst)",
      async ({ action, socketFirst }) => {
        const { runtime, send, publishSnapshot } = boardRuntime();
        const reply = createDeferred<CommandAnswer>();
        send.mockReturnValueOnce(reply.promise);
        const switching = runtime.retargetWindow(id, "b", card("b"));
        await flushCommandQueue();
        if (socketFirst) publishSnapshot(answer(8, "b").snapshot);
        const deadline = new AbortController();
        const timeout = vi.spyOn(AbortSignal, "timeout").mockReturnValueOnce(deadline.signal);
        const selecting = runtime.openOrFocus({
          app: "session",
          instanceKey: "a",
          route: card("a", false),
        });
        timeout.mockRestore();
        if (action === "expire") {
          deadline.abort();
        } else {
          runtime.unbind();
          runtime.bind(binding);
          runtime.setClient(client);
        }
        reply.resolve(answer(8, "b"));
        await expect(Promise.all([switching.completion, selecting.completion])).resolves.toEqual([
          true,
          false,
        ]);
        expect(send).toHaveBeenCalledOnce();
      }
    );

    it.each(["force-new", "after-window"] as const)(
      "Should keep an explicit %s open even when the switch leaves A on the board",
      async mode => {
        const { runtime, send } = boardRuntime();
        const reply = createDeferred<CommandAnswer>();
        send.mockReturnValueOnce(reply.promise);
        const switching = runtime.retargetWindow(id, "b", card("b"));
        await flushCommandQueue();
        const route = card("a", false);
        const opening = runtime.openOrFocus({
          app: "session",
          instanceKey: "a",
          route,
          ...(mode === "force-new" ? { forceNewInstance: true } : { afterWindowId: id }),
        });
        const other = opening.windowId;
        const original = answer(7, "a");
        send.mockResolvedValueOnce({
          ...original,
          snapshot: withWindows(
            [
              ...Object.values(original.snapshot.windows),
              testWindow(other, "session", route, { instanceKey: "a" }),
            ],
            { ...SNAPSHOT, revision: 8 }
          ),
          changes: { ...EMPTY_CHANGES, windowIds: [other] },
        });
        reply.reject(new WindowManagerApiError("Switch refused", 503, null));
        await expect(Promise.all([switching.completion, opening.completion])).resolves.toEqual([
          false,
          true,
        ]);
        expect(other).not.toBe(id);
        expect(send).toHaveBeenCalledTimes(2);
        expect(send.mock.calls[1]?.[4]).toEqual({
          commandId: "window.open",
          payload: {
            window: {
              id: other,
              app: "session",
              instance_key: "a",
              route,
              desktop_id: "desktop:one",
              ...(mode === "after-window" ? { stack_target_window_id: id } : {}),
            },
          },
        });
      }
    );

    it("Should send a successful switch, close and reopen at successive authoritative revisions", async () => {
      const { runtime, send, close } = boardRuntime();
      send
        .mockResolvedValueOnce(answer(8, "b"))
        .mockResolvedValueOnce(answer(9, "b", false))
        .mockResolvedValueOnce(answer(10, "b"));
      const switching = runtime.retargetWindow(id, "b", card("b"));
      const closing = close("b");
      const reopening = runtime.navigateWindow(id, card("b"), "replace", "confirmed");
      await expect(
        Promise.all([switching.completion, closing.completion, reopening.completion])
      ).resolves.toEqual([true, true, true]);
      expect(send.mock.calls.map(call => [call[3], call[4].payload])).toEqual([
        [7, { window_id: id, instance_key: "b", route: card("b") }],
        [8, { window_id: id, route: card("b", false) }],
        [9, { window_id: id, route: card("b") }],
      ]);
      expect(runtime.getState().windows[id]).toMatchObject({ instanceKey: "b", route: card("b") });
    });

    it("Should keep a later explicit switch and its close independent of a failed switch", async () => {
      const { runtime, send, close } = boardRuntime();
      send
        .mockRejectedValueOnce(new WindowManagerApiError("Switch refused", 503, null))
        .mockResolvedValueOnce(answer(8, "c"))
        .mockResolvedValueOnce(answer(9, "c", false));
      const first = runtime.retargetWindow(id, "b", card("b"));
      const stale = close("b");
      const latest = runtime.retargetWindow(id, "c", card("c"));
      const closing = close("c");
      await expect(
        Promise.all([first.completion, stale.completion, latest.completion, closing.completion])
      ).resolves.toEqual([false, false, true, true]);
      expect(send.mock.calls.map(call => call[4].payload)).toEqual([
        { window_id: id, instance_key: "b", route: card("b") },
        { window_id: id, instance_key: "c", route: card("c") },
        { window_id: id, route: card("c", false) },
      ]);
      expect(runtime.getState().windows[id]).toMatchObject({
        instanceKey: "c",
        route: card("c", false),
      });
    });

    it("Should distinguish an explicit instance clear from a route without a key", async () => {
      const { runtime, send } = boardRuntime();
      const empty = { pathname: "/sessions", search: {} };
      send.mockRejectedValue(new WindowManagerApiError("Switch refused", 503, null));
      const switching = runtime.retargetWindow(id, "b", card("b"));
      const clearing = runtime.retargetWindow(id, "", empty);
      expect(runtime.getState().windows[id]).toMatchObject({ instanceKey: null, route: empty });
      const filter = runtime.navigateWindow(id, { ...empty, search: { q: "ops" } });
      expect(runtime.getState().windows[id]).toMatchObject({
        instanceKey: null,
        route: { ...empty, search: { q: "ops" } },
      });
      await expect(
        Promise.all([switching.completion, clearing.completion, filter.completion])
      ).resolves.toEqual([false, false, false]);
      expect(send.mock.calls.map(call => call[4].payload)).toEqual([
        { window_id: id, instance_key: "b", route: card("b") },
        { window_id: id, instance_key: "", route: empty },
      ]);
      expect(runtime.getState().windows[id]).toMatchObject({ instanceKey: "a", route: card("a") });
    });

    it.each(["b", "c"])(
      "Should decide the queued close from a newer snapshot showing session %s",
      async owner => {
        const { runtime, send, close } = boardRuntime();
        const reply = createDeferred<CommandAnswer>();
        send.mockReturnValueOnce(reply.promise).mockResolvedValueOnce(answer(10, "b", false));
        const switching = runtime.retargetWindow(id, "b", card("b"));
        const closing = close("b");
        await flushCommandQueue();
        expect(send.mock.calls[0]?.[3]).toBe(7);
        vi.mocked(fetchWindowManagerSnapshot).mockResolvedValueOnce(answer(9, owner).snapshot);
        const refreshed = await runtime.refreshSnapshot({ authoritative: true });
        // A lost response can follow a successful switch. A late success can also
        // arrive after a different client has already moved the window on to C.
        if (owner === "b") reply.reject(new WindowManagerApiError("Lost reply", 502, null));
        else reply.resolve(answer(8, "b"));
        await expect(switching.completion).resolves.toBe(owner !== "b");
        await expect(closing.completion).resolves.toBe(owner === "b");
        expect(refreshed).toBe(true);
        expect(send).toHaveBeenCalledTimes(owner === "b" ? 2 : 1);
        if (owner === "b") expect(send.mock.calls[1]?.[3]).toBe(9);
        expect(runtime.getState().windows[id]).toMatchObject({
          instanceKey: owner,
          route: card(owner, owner !== "b"),
        });
      }
    );

    it("Should drop a dependent close across a fresh binding with the same identifiers", async () => {
      const { runtime, send, close } = boardRuntime();
      const reply = createDeferred<CommandAnswer>();
      send.mockReturnValueOnce(reply.promise).mockResolvedValueOnce(answer(9, "b", false));
      const switching = runtime.retargetWindow(id, "b", card("b"));
      const stale = close("b");
      await flushCommandQueue();
      runtime.unbind();
      runtime.bind(binding);
      runtime.setClient(client);
      reply.resolve(answer(8, "b"));
      await expect(switching.completion).resolves.toBe(true);
      await expect(stale.completion).resolves.toBe(false);
      expect(send).toHaveBeenCalledOnce();
      await expect(close("b").completion).resolves.toBe(true);
      expect(send).toHaveBeenCalledTimes(2);
    });
  });

  it("Should reject a queued command after the runtime binding changes", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    let resolveFirst!: (result: {
      snapshot: WindowManagerSnapshot;
      applied: boolean;
      changes: WindowManagerChangeSet;
      diagnostics: [];
      client: null;
      deprecations: [];
      rebasedFrom: null;
    }) => void;
    vi.mocked(executeWindowManagerCommand).mockReturnValueOnce(
      new Promise(resolve => {
        resolveFirst = resolve;
      })
    );
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const first = runtime.focusWindow("app:first");
    const stale = runtime.focusWindow("app:stale");
    await flushCommandQueue();

    const nextSnapshot = { ...SNAPSHOT, workspaceId: "workspace:next" };
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:next", "marketing"),
      nextSnapshot
    );
    runtime.bind({
      workspaceId: "workspace:next",
      profileId: "marketing",
      clientId: "client:next",
    });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:next",
      clientId: "client:next",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    resolveFirst({
      snapshot: SNAPSHOT,
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });

    await expect(first.completion).resolves.toBe(true);
    await expect(stale.completion).resolves.toBe(false);
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    runtime.stop();
  });

  it("Should synthesize a slide transition when reconciliation changes the active desktop", () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    expect(selectDesktopTransitionIntent(windowManagerStore.getSnapshot().context)).toBeNull();

    // A tab activation or cross-desktop focus arrives as a reconciled client frame with
    // no locally staged intent; the runtime supplies the transition itself.
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 2,
      activeDesktopId: "desktop:two",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    expect(selectDesktopTransitionIntent(windowManagerStore.getSnapshot().context)).toEqual({
      fromDesktopId: "desktop:one",
      toDesktopId: "desktop:two",
      direction: "later",
      mode: "slide",
    });
    runtime.stop();
  });

  it("Should keep a staged optimistic transition when an intermediate client result lands", () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    // Rapid pager clicks: the latest queued switch staged its own intent; the
    // earlier switch's result must not replace it with a synthesized one.
    const staged = {
      fromDesktopId: "desktop:one",
      toDesktopId: "desktop:three",
      direction: "later",
      mode: "slide",
    } as const;
    windowManagerStore.trigger.transitionIntentChanged({ intent: staged });

    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 2,
      activeDesktopId: "desktop:two",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    expect(selectDesktopTransitionIntent(windowManagerStore.getSnapshot().context)).toEqual(staged);
    runtime.stop();
  });

  it("Should not clear a new binding transition when an old desktop switch rejects", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    let rejectCommand!: (reason: Error) => void;
    vi.mocked(executeWindowManagerCommand).mockReturnValueOnce(
      new Promise((_, reject) => {
        rejectCommand = reject;
      })
    );

    runtime.switchDesktop("desktop:two");
    await flushCommandQueue();
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    runtime.bind({
      workspaceId: "workspace:next",
      profileId: "marketing",
      clientId: "client:next",
    });
    windowManagerStore.trigger.transitionIntentChanged({
      intent: {
        fromDesktopId: "desktop:next-one",
        toDesktopId: "desktop:next-two",
        direction: "later",
        mode: "crossfade",
      },
    });
    rejectCommand(new Error("old binding failed"));
    await vi.waitFor(() => {
      expect(selectDesktopTransitionIntent(windowManagerStore.getSnapshot().context)).toEqual({
        fromDesktopId: "desktop:next-one",
        toDesktopId: "desktop:next-two",
        direction: "later",
        mode: "crossfade",
      });
    });
    runtime.stop();
  });

  it("Should accept a reset presentation revision after explicit client invalidation", () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    const view = {
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    };
    runtime.setClient({ ...view, presentationRevision: 7 });

    runtime.setClient(null);
    runtime.setClient({ ...view, presentationRevision: 1 });
    runtime.setClient({ ...view, presentationRevision: 2, activeDesktopId: "desktop:two" });

    expect(runtime.getState().client).toMatchObject({
      presentationRevision: 2,
      activeDesktopId: "desktop:two",
    });
    runtime.stop();
  });

  it("Should retain the local attachment token across tokenless stream updates", () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    const view = {
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    };

    runtime.setClient({ ...view, presentationRevision: 1 });
    runtime.setClient({ ...view, presentationRevision: 1, attachmentToken: "attachment-token" });
    runtime.setClient({ ...view, presentationRevision: 2 });

    expect(runtime.getState().clientAttachmentToken).toBe("attachment-token");
    runtime.setClient(null);
    expect(runtime.getState().clientAttachmentToken).toBeNull();
    runtime.stop();
  });

  it("[UT-040] Should open a distinct opaque Loops instance when the caller explicitly requests one", async () => {
    const existingId = "w-existing-loops-instance";
    const snapshot: WindowManagerSnapshot = {
      ...SNAPSHOT,
      desktops: tabsOnDesktopOne(SNAPSHOT.desktops, [existingId]),
      windows: {
        [existingId]: {
          id: existingId,
          app: "loops",
          instanceKey: null,
          route: { pathname: "/loops", search: {} },
          navStack: [],
          desktopId: "desktop:one",
          tabId: tabIdFor(existingId),
        },
      },
    };
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot,
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: existingId,
      focusOrder: [existingId],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const outcome = runtime.openOrFocus({
      app: "loops",
      forceNewInstance: true,
      route: { pathname: "/loops", search: { view: "board" } },
    });

    expect(outcome.accepted).toBe(true);
    await expect(outcome.completion).resolves.toBe(true);
    expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
    expect(executeWindowManagerCommand).toHaveBeenCalledWith(
      "workspace:test",
      "marketing",
      "client:web",
      snapshot.revision,
      expect.objectContaining({
        commandId: "window.open",
        payload: expect.objectContaining({
          window: expect.objectContaining({
            app: "loops",
            id: expect.stringMatching(/^w-[0-9a-f]{26}$/),
            route: { pathname: "/loops", search: { view: "board" } },
          }),
        }),
      }),
      expect.any(AbortSignal)
    );
    const command = vi.mocked(executeWindowManagerCommand).mock.calls[0]?.[4];
    if (command === undefined) {
      throw new Error("Expected the forced instance request to dispatch a window command.");
    }
    const openedId = (command.payload as { window: { id: string } }).window.id;
    expect(openedId).not.toBe(existingId);
    runtime.stop();
  });

  it("Should carry an explicit split, a tab after a window, or a target desktop onto the open command", async () => {
    const queryClient = new QueryClient();
    const snapshot = snapshotWithTabPair();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: { ...snapshot, revision: 8 },
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      deprecations: [],
      client: null,
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    const openedWindow = async (target: Parameters<typeof runtime.openOrFocus>[0]) => {
      vi.mocked(executeWindowManagerCommand).mockClear();
      await runtime.openOrFocus(target).completion;
      const command = vi.mocked(executeWindowManagerCommand).mock.calls[0]?.[4];
      return (command?.payload as { window: Record<string, unknown> } | undefined)?.window;
    };

    const plain = await openedWindow({ app: "loops", forceNewInstance: true });
    expect(plain).toMatchObject({ desktop_id: "desktop:one" });
    // Retired floating fields never travel: every new window is a tab or a split member.
    expect(plain).not.toHaveProperty("floating");
    expect(plain).not.toHaveProperty("floating_rect");
    expect(plain).not.toHaveProperty("insert_tiled");
    expect(
      await openedWindow({ app: "loops", forceNewInstance: true, placement: "split" })
    ).toMatchObject({ insert_tiled: true });
    expect(
      await openedWindow({ app: "loops", forceNewInstance: true, afterWindowId: "app:loops" })
    ).toMatchObject({ stack_target_window_id: "app:loops", desktop_id: "desktop:one" });
    expect(
      await openedWindow({ app: "loops", forceNewInstance: true, desktopId: "desktop:two" })
    ).toMatchObject({ desktop_id: "desktop:two" });
    runtime.stop();
  });

  it("[UT-041] Should keep another Loops instance's route intent after closing its sibling", async () => {
    const firstId = "w-loops-first";
    const secondId = "w-loops-second";
    const secondRoute = { pathname: "/loops", search: { view: "board", owner: "me" } };
    const snapshot: WindowManagerSnapshot = {
      ...SNAPSHOT,
      desktops: tabsOnDesktopOne(SNAPSHOT.desktops, [firstId, secondId]),
      windows: {
        [firstId]: {
          id: firstId,
          app: "loops",
          instanceKey: null,
          route: { pathname: "/loops", search: { view: "list" } },
          navStack: [],
          desktopId: "desktop:one",
          tabId: tabIdFor(firstId),
        },
        [secondId]: {
          id: secondId,
          app: "loops",
          instanceKey: null,
          route: { pathname: "/loops", search: { view: "calendar" } },
          navStack: [],
          desktopId: "desktop:one",
          tabId: tabIdFor(secondId),
        },
      },
    };
    const closedSnapshot: WindowManagerSnapshot = {
      ...snapshot,
      revision: snapshot.revision + 1,
      desktops: tabsOnDesktopOne(snapshot.desktops, [secondId]),
      windows: {
        [secondId]: snapshot.windows[secondId] as WindowManagerSnapshot["windows"][string],
      },
    };
    const queryClient = new QueryClient();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: closedSnapshot,
      applied: true,
      changes: { ...EMPTY_CHANGES, windowIds: [firstId] },
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: firstId,
      focusOrder: [firstId, secondId],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    windowManagerStore.trigger.routeIntentSet({
      intent: { id: "intent:loops-second", windowId: secondId, route: secondRoute },
    });
    runtime.setLoadError(null);

    await expect(runtime.closeWindow(firstId)).resolves.toBe(true);

    expect(runtime.getState().windows[firstId]).toBeUndefined();
    expect(runtime.getState().windows[secondId]?.route).toEqual(secondRoute);
    expect(windowManagerStore.getSnapshot().context.routeIntents[secondId]).toEqual({
      id: "intent:loops-second",
      windowId: secondId,
      route: secondRoute,
    });
    runtime.stop();
  });

  it("[UT-003] Should focus an already open single-instance window and make its tab the caller's active tab instead of opening another", async () => {
    const queryClient = new QueryClient();
    const tasksRoute = {
      pathname: "/loops",
      search: { filters: { owner: "me", state: "open" }, panel: "activity" },
    };
    // Two tabs; the caller starts on Vault, so the Loops tab is not the active one.
    const snapshot: WindowManagerSnapshot = {
      ...SNAPSHOT,
      desktops: tabsOnDesktopOne(SNAPSHOT.desktops, ["app:loops", "app:vault"]),
      windows: {
        "app:loops": testWindow("app:loops", "loops", tasksRoute),
        "app:vault": testWindow("app:vault", "vault"),
      },
    };
    const client = {
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "app:vault",
      focusOrder: ["app:vault"],
      connectedAt: "2026-07-22T00:00:00Z",
    };
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    // The daemon focuses the window: same topology, the caller's active tab moves to Loops.
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: { ...snapshot, revision: 8 },
      applied: true,
      changes: { ...EMPTY_CHANGES, clientIds: ["client:web"] },
      diagnostics: [],
      client: {
        ...client,
        presentationRevision: 2,
        focusedWindowId: "app:loops",
        focusOrder: ["app:loops", "app:vault"],
        activeTab: { "desktop:one": tabIdFor("app:loops") },
      },
      deprecations: [],
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.start();
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient(client);
    expect(runtime.getState().activeTabIds["desktop:one"]).toBe(tabIdFor("app:vault"));

    const outcome = runtime.openOrFocus({
      app: "loops",
      route: {
        pathname: "/loops",
        search: { panel: "activity", filters: { state: "open", owner: "me" } },
      },
    });

    await expect(outcome.completion).resolves.toBe(true);
    // One focus of the existing window, never a second open.
    expect(executeWindowManagerCommand).toHaveBeenCalledExactlyOnceWith(
      "workspace:test",
      "marketing",
      "client:web",
      7,
      {
        commandId: "window.focus",
        payload: { window_id: "app:loops", direction: "" },
        rebase: { windowId: "app:loops" },
      },
      expect.any(AbortSignal)
    );
    const state = runtime.getState();
    expect(Object.keys(state.windows).sort()).toEqual(["app:loops", "app:vault"]);
    expect(state.desktops.find(desktop => desktop.id === "desktop:one")?.tabs).toHaveLength(2);
    expect(state.activeTabIds["desktop:one"]).toBe(tabIdFor("app:loops"));
    expect(state.focusedId).toBe("app:loops");
    runtime.stop();
  });

  describe("a page link to the Browser of a session", () => {
    const link = { pathname: "/browser/brw_1", search: {} };
    const sessionRoute = { pathname: "/browser/brw_1", search: { session: "ses_1" } };
    const workspaceRoute = { pathname: "/browser/brw_9", search: {} };
    const client = {
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "w-workspace",
      focusOrder: ["w-workspace"],
      connectedAt: "2026-07-22T00:00:00Z",
    };

    /** The Browser of a session beside the Browser of its project. */
    const browsers = (
      pathname: string,
      revision = SNAPSHOT.revision,
      split: ReturnType<typeof testWindow>[] = []
    ) => ({
      ...withWindows([
        testWindow(
          "w-session",
          "browser",
          { ...sessionRoute, pathname },
          { instanceKey: "workspace:test:session:ses_1" }
        ),
        testWindow("w-workspace", "browser", workspaceRoute, { instanceKey: "workspace:test" }),
        ...split,
      ]),
      revision,
    });

    function startBrowsers(sessionPath: string, split?: ReturnType<typeof testWindow>[]) {
      const queryClient = new QueryClient();
      queryClient.setQueryData(
        windowManagerKeys.snapshot("workspace:test", "marketing"),
        browsers(sessionPath, undefined, split)
      );
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      const runtime = new WindowManagerRuntime(queryClient);
      onTestFinished(() => runtime.stop());
      runtime.start();
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient(client);
      return runtime;
    }

    const answer = (focusedWindowId: string, applied: boolean): CommandAnswer => ({
      snapshot: browsers("/browser/brw_1", applied ? 8 : 7),
      applied,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: {
        ...client,
        presentationRevision: 2,
        focusedWindowId,
        focusOrder: [focusedWindowId],
      },
      deprecations: [],
      rebasedFrom: null,
    });

    // The page left this session, or the session is archived.
    const formerLink = { pathname: "/browser/brw_1", search: { session: "ses_old" } };

    it.each([
      ["shows the page there", link, "window.navigate", "/browser/brw_2", true],
      ["only moves the focus there", link, "window.navigate", "/browser/brw_1", false],
      ["corrects the session of the link", formerLink, "window.open", "/browser/brw_1", false],
    ])(
      "Should take the URL and the keyboard to the session's window when the daemon %s",
      async (_answer, followed, command, sessionPath, applied) => {
        const { answers, waitForCommand } = deferCommandAnswers();
        const runtime = startBrowsers(sessionPath);
        const router = { navigate: vi.fn(), replace: vi.fn() };
        const coordinator = new RoutingCoordinator(runtime, router);
        coordinator.completeHydration();
        const keyboard = createDeferred<string>();
        coordinator.keyboardFocus.register(windowId => {
          keyboard.resolve(windowId);
          return true;
        });

        coordinator.reportRouteMatch(followed);
        await waitForCommand(1);
        expect(sentCommands()).toEqual([command]);
        // The page can belong to another window, so this one keeps its page until the answer.
        expect(runtime.getState().windows["w-workspace"]?.route).toEqual(workspaceRoute);
        answers[0]!(answer("w-session", applied));

        await expect(keyboard.promise).resolves.toBe("w-session");
        expect(router.replace).toHaveBeenLastCalledWith(sessionRoute);
        expect(router.navigate).not.toHaveBeenCalled();
        expect(runtime.getState().windows["w-workspace"]?.route).toEqual(workspaceRoute);
        // The link is settled: a later report sends no command that takes the focus back.
        coordinator.reportAuthoritativeState();
        await flushCommandQueue();
        expect(answers).toHaveLength(1);
      }
    );

    it("Should focus the window that shows the page when its Browser has two windows", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const split = [
        testWindow("w-split", "browser", sessionRoute, {
          instanceKey: "workspace:test:session:ses_1",
        }),
      ];
      const runtime = startBrowsers("/browser/brw_2", split);
      const outcome = runtime.openOrFocus({ app: "browser", route: sessionRoute });
      await waitForCommand(1);
      expect(sentCommands()).toEqual(["focus w-split"]);
      answers[0]!({
        ...answer("w-split", true),
        snapshot: browsers("/browser/brw_2", 8, split),
      });
      await expect(outcome.completion).resolves.toBe(true);
      expect(outcome.windowId).toBe("w-split");

      // Two opens in a row: the second waits for the first, then brings its own window to the front.
      const first = runtime.openOrFocus({
        app: "browser",
        route: { ...sessionRoute, pathname: "/browser/brw_2" },
      });
      const second = runtime.openOrFocus({ app: "browser", route: sessionRoute });
      await waitForCommand(2);
      answers[1]!({
        ...answer("w-session", true),
        snapshot: browsers("/browser/brw_2", 9, split),
        client: {
          ...client,
          presentationRevision: 3,
          focusedWindowId: "w-session",
          focusOrder: ["w-session", "w-split"],
        },
      });
      await expect(first.completion).resolves.toBe(true);
      await waitForCommand(3);
      expect(sentCommands()).toEqual(["focus w-split", "focus w-session", "focus w-split"]);
      answers[2]!({
        ...answer("w-split", true),
        snapshot: browsers("/browser/brw_2", 10, split),
        client: {
          ...client,
          presentationRevision: 4,
          focusedWindowId: "w-split",
          focusOrder: ["w-split", "w-session"],
        },
      });
      await expect(second.completion).resolves.toBe(true);
      expect(second.windowId).toBe("w-split");
    });

    it("Should name the window that shows the page when the focus is already elsewhere", async () => {
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = startBrowsers("/browser/brw_2");
      const outcome = runtime.openOrFocus({ app: "browser", route: link });
      await waitForCommand(1);
      answers[0]!(answer("w-workspace", true));
      await expect(outcome.completion).resolves.toBe(true);
      expect(outcome.windowId).toBe("w-session");
    });
  });

  it("Should publish a command snapshot and its focused client as one projection", async () => {
    const queryClient = new QueryClient();
    const agents = snapshotWithAgentsRoute({ pathname: "/agents", search: {} });
    const sessionId = "session:sess-new";
    const sessionRoute = { pathname: "/agents/general/sessions/sess-new", search: {} };
    const resultSnapshot: WindowManagerSnapshot = {
      ...agents,
      revision: 8,
      desktops: tabsOnDesktopOne(agents.desktops, ["app:agents", sessionId]),
      windows: {
        ...agents.windows,
        [sessionId]: {
          ...agents.windows["app:agents"]!,
          id: sessionId,
          app: "session",
          instanceKey: "sess-new",
          route: sessionRoute,
          tabId: tabIdFor(sessionId),
        },
      },
    };
    const focusedClient = {
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
      presentationRevision: 2,
      activeDesktopId: "desktop:one",
      focusedWindowId: sessionId,
      focusOrder: [sessionId, "app:agents"],
      connectedAt: "2026-07-22T00:00:00Z",
    };
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), agents);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: resultSnapshot,
      applied: true,
      changes: { ...EMPTY_CHANGES, windowIds: [sessionId], clientIds: ["client:web"] },
      diagnostics: [],
      client: focusedClient,
      deprecations: [],
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.start();
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({ ...focusedClient, presentationRevision: 1, focusedWindowId: "app:agents" });
    const observed = [runtime.getState()];
    const unsubscribe = runtime.subscribe(state => observed.push(state));

    const outcome = runtime.openOrFocus({
      app: "session",
      instanceKey: "sess-new",
      route: sessionRoute,
    });

    await expect(outcome.completion).resolves.toBe(true);
    const focusedAfterOpen = observed
      .filter(state => state.windows[sessionId] !== undefined)
      .map(state => state.focusedId);
    expect(focusedAfterOpen.length).toBeGreaterThan(0);
    expect(new Set(focusedAfterOpen)).toEqual(new Set([sessionId]));
    unsubscribe();
    runtime.stop();
  });

  it("Should recover a semantic open after a concurrent client advances topology", async () => {
    const queryClient = new QueryClient();
    const marketplace = {
      navStack: [],
      id: "app:marketplace",
      app: "marketplace",
      instanceKey: null,
      route: { pathname: "/marketplace/skills", search: {} },
      desktopId: "desktop:one",
      tabId: tabIdFor("app:marketplace"),
    };
    const session = {
      ...marketplace,
      id: "session:sess-concurrent",
      app: "session",
      instanceKey: "sess-concurrent",
      route: { pathname: "/agents/general/sessions/sess-concurrent", search: {} },
      tabId: tabIdFor("session:sess-concurrent"),
    };
    const initial = {
      ...SNAPSHOT,
      desktops: tabsOnDesktopOne(SNAPSHOT.desktops, [marketplace.id]),
      windows: { [marketplace.id]: marketplace },
    };
    const refreshed = {
      ...initial,
      revision: 8,
      desktops: tabsOnDesktopOne(initial.desktops, [marketplace.id, session.id]),
      windows: { [marketplace.id]: marketplace, [session.id]: session },
    };
    const focusedClient = {
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      profileId: "marketing",
      clientId: "client:web",
      presentationRevision: 2,
      activeDesktopId: "desktop:one",
      focusedWindowId: session.id,
      focusOrder: [session.id, marketplace.id],
      connectedAt: "2026-07-22T00:00:00Z",
    };
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), initial);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand)
      .mockRejectedValueOnce(
        new WindowManagerApiError("Window layout changed.", 409, {
          error: "Window layout changed.",
          code: "revision_conflict",
          workspaceId: "workspace:test",
          currentRevision: refreshed.revision,
          conflicts: [],
          diagnostics: [
            { code: "revision_conflict", path: null, message: "Window layout changed." },
          ],
        })
      )
      .mockResolvedValueOnce({
        snapshot: refreshed,
        applied: true,
        changes: {
          ...EMPTY_CHANGES,
          clientIds: [focusedClient.clientId],
        },
        diagnostics: [],
        client: focusedClient,
        deprecations: [],
        rebasedFrom: null,
      });
    vi.mocked(fetchWindowManagerSnapshot).mockResolvedValue(refreshed);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      ...focusedClient,
      presentationRevision: 1,
      focusedWindowId: marketplace.id,
    });

    const outcome = runtime.openOrFocus({
      app: "session",
      instanceKey: "sess-concurrent",
      route: session.route,
    });

    // A newer snapshot can arrive between semantic lookup and serialized dispatch.
    // Keep the lookup revision so the daemon refuses and recovery focuses its existing instance.
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), refreshed);

    expect(outcome.accepted).toBe(true);
    await expect(outcome.completion).resolves.toBe(true);
    // The outcome names the instance the recovery landed on (#1655).
    expect(outcome.windowId).toBe(session.id);
    expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();
    expect(executeWindowManagerCommand).toHaveBeenNthCalledWith(
      1,
      "workspace:test",
      "marketing",
      "client:web",
      7,
      expect.objectContaining({ commandId: "window.open" }),
      expect.any(AbortSignal)
    );
    expect(executeWindowManagerCommand).toHaveBeenNthCalledWith(
      2,
      "workspace:test",
      "marketing",
      "client:web",
      8,
      {
        commandId: "window.focus",
        payload: { window_id: session.id, direction: "" },
        rebase: { windowId: session.id },
      },
      expect.any(AbortSignal)
    );
    expect(runtime.getState().focusedId).toBe(session.id);
    runtime.stop();
  });

  it("Should stop after one retry when concurrent topology changes twice", async () => {
    const queryClient = new QueryClient();
    const refreshed = { ...SNAPSHOT, revision: 8 };
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand)
      .mockRejectedValueOnce(
        new WindowManagerApiError("Window layout changed.", 409, {
          error: "Window layout changed.",
          code: "revision_conflict",
          workspaceId: "workspace:test",
          currentRevision: 8,
          conflicts: [],
          diagnostics: [
            { code: "revision_conflict", path: null, message: "Window layout changed." },
          ],
        })
      )
      .mockRejectedValueOnce(
        new WindowManagerApiError("Window layout changed again.", 409, {
          error: "Window layout changed again.",
          code: "revision_conflict",
          workspaceId: "workspace:test",
          currentRevision: 9,
          conflicts: [],
          diagnostics: [
            { code: "revision_conflict", path: null, message: "Window layout changed again." },
          ],
        })
      );
    vi.mocked(fetchWindowManagerSnapshot).mockResolvedValue(refreshed);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const outcome = runtime.openOrFocus({
      app: "loops",
      route: { pathname: "/loops", search: {} },
    });

    await expect(outcome.completion).resolves.toBe(false);
    // Every conflict re-reads the layout once so the surface never stays read-only.
    expect(fetchWindowManagerSnapshot).toHaveBeenCalledTimes(2);
    expect(executeWindowManagerCommand).toHaveBeenCalledTimes(2);
    expect(windowManagerStore.getSnapshot().context.commandState.status).not.toBe("conflict");
    runtime.stop();
  });

  it("Should abort and ignore snapshot refreshes after binding lifecycle changes", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const requests: Array<{
      resolve: (snapshot: WindowManagerSnapshot) => void;
      signal: AbortSignal | undefined;
    }> = [];
    vi.mocked(fetchWindowManagerSnapshot).mockImplementation(
      (_workspaceId, _profileId, signal) =>
        new Promise(resolve => {
          requests.push({ resolve, signal });
        })
    );
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({
      workspaceId: "workspace:first",
      profileId: "marketing",
      clientId: "client:first",
    });

    const reboundRefresh = runtime.refreshSnapshot();
    expect(requests).toHaveLength(1);
    runtime.bind({
      workspaceId: "workspace:second",
      profileId: "marketing",
      clientId: "client:second",
    });
    expect(requests[0]?.signal?.aborted).toBe(true);
    requests[0]?.resolve({ ...SNAPSHOT, workspaceId: "workspace:first", revision: 20 });
    await expect(reboundRefresh).resolves.toBe(false);
    expect(
      queryClient.getQueryData(windowManagerKeys.snapshot("workspace:first", "marketing"))
    ).toBeUndefined();

    const unboundRefresh = runtime.refreshSnapshot();
    expect(requests).toHaveLength(2);
    runtime.unbind();
    expect(requests[1]?.signal?.aborted).toBe(true);
    requests[1]?.resolve({ ...SNAPSHOT, workspaceId: "workspace:second", revision: 21 });
    await expect(unboundRefresh).resolves.toBe(false);
    expect(
      queryClient.getQueryData(windowManagerKeys.snapshot("workspace:second", "marketing"))
    ).toBeUndefined();
    runtime.stop();
  });

  it("Should preserve an unrelated conflict when semantic open admission is blocked", async () => {
    const queryClient = new QueryClient();
    const originalRoute = { pathname: "/agents", search: {} };
    queryClient.setQueryData(
      windowManagerKeys.snapshot("workspace:test", "marketing"),
      snapshotWithAgentsRoute(originalRoute)
    );
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: null,
      focusOrder: [],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    expect(
      beginWindowManagerCommand(windowManagerStore, {
        id: "layout:stale",
        kind: "layout.arrange",
        expectedRevision: 6,
      })
    ).toBe(true);
    windowManagerStore.trigger.conflictRecorded({
      conflict: { commandId: "layout:stale", expectedRevision: 6, currentRevision: 7 },
      diagnostic: {
        code: "revision_conflict",
        message: "Desktop layout changed remotely.",
        severity: "error",
        field: null,
      },
      binding: { workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" },
    });

    const outcome = runtime.openOrFocus({
      app: "loops",
      route: { pathname: "/loops", search: {} },
    });

    // Invariant: a known conflict refuses admission before publishing an optimistic route.
    // Owner: runtime command admission; canonical suite: WindowManagerRuntime.
    expect(outcome.accepted).toBe(false);
    const navigation = runtime.navigateWindow("app:agents", {
      pathname: "/agents/reviewer",
      search: {},
    });
    expect(navigation.accepted).toBe(false);
    expect(runtime.getState().windows["app:agents"]?.route).toEqual(originalRoute);
    await expect(navigation.completion).resolves.toBe(false);
    await expect(outcome.completion).resolves.toBe(false);
    expect(executeWindowManagerCommand).not.toHaveBeenCalled();
    expect(fetchWindowManagerSnapshot).not.toHaveBeenCalled();
    expect(windowManagerStore.getSnapshot().context.commandState).toMatchObject({
      status: "conflict",
      conflict: { commandId: "layout:stale" },
    });
    runtime.stop();
  });

  it("Should return the exact completion outcomes for tab and layout commands", async () => {
    const queryClient = new QueryClient();
    const snapshot = snapshotWithTabPair();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: { ...snapshot, revision: 8 },
      applied: false,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      deprecations: [],
      client: null,
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "app:agents",
      focusOrder: ["app:agents"],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    const reorder = runtime.reorderTab("app:agents", 0);
    const activate = runtime.activateTab("app:loops");
    const move = runtime.moveWindow("app:agents", {
      destinationDesktopId: "desktop:one",
      targetWindowId: "app:loops",
      placement: "right",
    });

    for (const outcome of [reorder, activate, move]) {
      expect(outcome.accepted).toBe(true);
      await expect(outcome.completion).resolves.toBe(false);
    }
    expect(vi.mocked(executeWindowManagerCommand).mock.calls.map(call => call[4])).toEqual([
      expect.objectContaining({
        commandId: "window.tab.reorder",
        payload: { window_id: "app:agents", index: 0 },
      }),
      expect.objectContaining({
        commandId: "window.tab.activate",
        payload: { window_id: "app:loops" },
      }),
      expect.objectContaining({
        commandId: "window.move",
        payload: {
          window_id: "app:agents",
          destination_desktop_id: "desktop:one",
          target_window_id: "app:loops",
          placement: "right",
          move_group: false,
        },
      }),
    ]);
    runtime.stop();
  });

  it("Should move a window's whole tab to the end of another desktop's bar", async () => {
    const queryClient = new QueryClient();
    const snapshot = snapshotWithSplitTab();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: { ...snapshot, revision: 8 },
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      deprecations: [],
      client: null,
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "app:loops",
      focusOrder: ["app:loops"],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    runtime.moveWindowToDesktop("app:loops", "desktop:two");
    await flushCommandQueue();

    expect(vi.mocked(executeWindowManagerCommand).mock.calls[0]?.[4]).toEqual({
      commandId: "window.move",
      payload: {
        window_id: "app:loops",
        destination_desktop_id: "desktop:two",
        placement: "tab",
        move_group: true,
      },
    });
    runtime.stop();
  });

  it("Should move focus between the windows on screen in the active tab", async () => {
    const queryClient = new QueryClient();
    const snapshot = snapshotWithSplitTab();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    windowManagerStore.trigger.workAreaMeasured({
      workArea: { rect: { x: 0, y: 0, w: 1280, h: 800 }, origin: { x: 0, y: 0 } },
    });
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: { ...snapshot, revision: 8 },
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      deprecations: [],
      client: null,
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "app:loops",
      focusOrder: ["app:loops"],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    runtime.focusDirection("right");
    await flushCommandQueue();

    // `replaceable` is local like `inputAt`: the executor gets it, the wire body never carries it.
    expect(vi.mocked(executeWindowManagerCommand).mock.calls.map(call => call[4])).toEqual([
      {
        commandId: "window.focus",
        payload: { window_id: "app:agents", direction: "" },
        rebase: { windowId: "app:agents" },
        replaceable: true,
      },
    ]);
    runtime.stop();
  });

  it.each([
    {
      anchor: "app:board",
      preset: "columns" as const,
      windowIds: ["app:board", "app:loops", "app:agents"],
    },
    {
      anchor: "app:agents",
      preset: "two-up" as const,
      windowIds: ["app:agents", "app:loops"],
    },
  ])(
    "Should arrange the anchor with one window per other tab ($preset from $anchor)",
    async ({ anchor, preset, windowIds }) => {
      const queryClient = new QueryClient();
      const snapshot = withWindows([
        testWindow("app:loops", "loops"),
        testWindow("app:agents", "agents"),
        testWindow("app:board", "loops", { pathname: "/loops", search: { view: "board" } }),
      ]);
      queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      const requestStarted = createDeferred<void>();
      vi.mocked(executeWindowManagerCommand).mockImplementation(async () => {
        requestStarted.resolve();
        return {
          snapshot: { ...snapshot, revision: 8 },
          applied: true,
          changes: EMPTY_CHANGES,
          diagnostics: [],
          deprecations: [],
          client: null,
          rebasedFrom: null,
        };
      });
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient({
        ...CLIENT_VIEW_DEFAULTS,
        workspaceId: "workspace:test",
        clientId: "client:web",
        presentationRevision: 1,
        activeDesktopId: "desktop:one",
        focusedWindowId: anchor,
        focusOrder: [anchor],
        connectedAt: "2026-07-22T00:00:00Z",
      });

      runtime.arrangeLayout(anchor, preset);

      await requestStarted.promise;
      expect(executeWindowManagerCommand).toHaveBeenCalledTimes(1);
      expect(vi.mocked(executeWindowManagerCommand).mock.calls[0]?.[4]).toEqual({
        commandId: "layout.arrange",
        payload: {
          desktop_id: "desktop:one",
          window_ids: windowIds,
          arrangement: "horizontal",
        },
      });
      runtime.stop();
    }
  );

  it("Should balance every split of the focused window's tab, never its leaf node", async () => {
    const queryClient = new QueryClient();
    const snapshot = snapshotWithSplitTab();
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot: { ...snapshot, revision: 8 },
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      deprecations: [],
      client: null,
      rebasedFrom: null,
    });
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "app:loops",
      focusOrder: ["app:loops"],
      connectedAt: "2026-07-22T00:00:00Z",
    });

    runtime.balanceFocusedLayout();
    await flushCommandQueue();

    // The daemon rejects a split_id that names a leaf, so the tab is the target.
    expect(vi.mocked(executeWindowManagerCommand).mock.calls.map(call => call[4])).toEqual([
      expect.objectContaining({ commandId: "layout.balance", payload: { tab_id: "tab:split" } }),
    ]);
    runtime.stop();
  });

  it.each([
    {
      kind: "resize",
      send: (runtime: WindowManagerRuntime) => runtime.resizeLayout("split:one", 0, -0.1),
      sent: "layout.resize",
    },
    {
      kind: "focus",
      send: (runtime: WindowManagerRuntime) => runtime.focusWindow("app:agents"),
      sent: "focus app:agents",
    },
  ])(
    "Should plan a tab balance against the layout this client's $kind in flight leaves",
    async ({ send, sent }) => {
      const queryClient = new QueryClient();
      const snapshot = snapshotWithSplitTab();
      queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      const { answers, waitForCommand } = deferCommandAnswers();
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient({
        ...CLIENT_VIEW_DEFAULTS,
        workspaceId: "workspace:test",
        clientId: "client:web",
        presentationRevision: 1,
        activeDesktopId: "desktop:one",
        focusedWindowId: "app:loops",
        focusOrder: ["app:loops"],
        connectedAt: "2026-07-22T00:00:00Z",
      });
      const inFlight = send(runtime);
      await waitForCommand(1);
      expect(answers).toHaveLength(1);

      // Asked for while the command is in flight: nothing is planned or sent until it settles.
      runtime.balanceFocusedLayout();
      await flushCommandQueue();
      expect(sentCommands()).toEqual([sent]);

      // The command's answer takes the split away: planned against that, there is nothing to even.
      answers[0]!({
        snapshot: { ...SNAPSHOT, revision: snapshot.revision + 1 },
        applied: true,
        changes: EMPTY_CHANGES,
        diagnostics: [],
        deprecations: [],
        client: null,
        rebasedFrom: null,
      });
      await expect(inFlight.completion).resolves.toBe(true);
      await new Promise(resolve => setTimeout(resolve, 0));
      expect(runtime.commandsInFlight()).toBe(false);
      expect(sentCommands()).toEqual([sent]);
      runtime.stop();
    }
  );

  it("Should describe a bare daemon refusal code in plain language", async () => {
    vi.useFakeTimers();
    try {
      const queryClient = new QueryClient();
      queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      vi.mocked(executeWindowManagerCommand).mockRejectedValueOnce(
        new WindowManagerApiError("window_manager_invalid_command", 422, {
          error: "window_manager_invalid_command",
          code: "window_manager_invalid_command",
          workspaceId: "workspace:test",
          currentRevision: null,
          conflicts: [],
          diagnostics: [],
        })
      );
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient({
        ...CLIENT_VIEW_DEFAULTS,
        workspaceId: "workspace:test",
        clientId: "client:web",
        presentationRevision: 1,
        activeDesktopId: "desktop:one",
        focusedWindowId: null,
        focusOrder: [],
        connectedAt: "2026-07-22T00:00:00Z",
      });

      runtime.createDesktop();
      await vi.advanceTimersByTimeAsync(0);

      const state = windowManagerStore.getSnapshot().context.commandState;
      expect(state.status).toBe("idle");
      expect(state.diagnostic?.code).toBe("window_manager_invalid_command");
      expect(state.diagnostic?.message).toBe("That arrangement isn't possible here.");
      runtime.stop();
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should accept the daemon's lower revision when a conflict reveals a reset", async () => {
    vi.useFakeTimers();
    try {
      const queryClient = new QueryClient();
      const reset = { ...SNAPSHOT, revision: 0 };
      queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), {
        ...SNAPSHOT,
        revision: 102,
      });
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      vi.mocked(executeWindowManagerCommand).mockRejectedValueOnce(
        new WindowManagerApiError("window_manager_revision_conflict", 409, {
          error: "window_manager_revision_conflict",
          code: "window_manager_revision_conflict",
          workspaceId: "workspace:test",
          currentRevision: 0,
          conflicts: [],
          diagnostics: [],
        })
      );
      vi.mocked(fetchWindowManagerSnapshot).mockResolvedValue(reset);
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient({
        ...CLIENT_VIEW_DEFAULTS,
        workspaceId: "workspace:test",
        clientId: "client:web",
        presentationRevision: 1,
        activeDesktopId: "desktop:one",
        focusedWindowId: null,
        focusOrder: [],
        connectedAt: "2026-07-22T00:00:00Z",
      });

      runtime.createDesktop();
      await vi.advanceTimersByTimeAsync(0);

      expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();
      expect(
        queryClient.getQueryData<WindowManagerSnapshot>(
          windowManagerKeys.snapshot("workspace:test", "marketing")
        )?.revision
      ).toBe(0);
      const state = windowManagerStore.getSnapshot().context.commandState;
      expect(state.status).toBe("idle");
      expect(state.diagnostic?.message).toBe("Layout changed elsewhere. Refreshed.");
      runtime.stop();
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should reopen the surface by itself after a revision conflict", async () => {
    vi.useFakeTimers();
    try {
      const queryClient = new QueryClient();
      const refreshed = { ...SNAPSHOT, revision: 9 };
      queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      vi.mocked(executeWindowManagerCommand).mockRejectedValueOnce(
        new WindowManagerApiError("Window layout changed.", 409, {
          error: "Window layout changed.",
          code: "revision_conflict",
          workspaceId: "workspace:test",
          currentRevision: 9,
          conflicts: [],
          diagnostics: [
            { code: "revision_conflict", path: null, message: "Window layout changed." },
          ],
        })
      );
      vi.mocked(fetchWindowManagerSnapshot).mockResolvedValue(refreshed);
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient({
        ...CLIENT_VIEW_DEFAULTS,
        workspaceId: "workspace:test",
        clientId: "client:web",
        presentationRevision: 1,
        activeDesktopId: "desktop:one",
        focusedWindowId: null,
        focusOrder: [],
        connectedAt: "2026-07-22T00:00:00Z",
      });

      runtime.createDesktop();
      await vi.advanceTimersByTimeAsync(0);

      expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();
      const state = windowManagerStore.getSnapshot().context.commandState;
      expect(state.status).toBe("idle");
      expect(state.diagnostic?.code).toBe("revision_conflict");
      expect(
        queryClient.getQueryData<WindowManagerSnapshot>(
          windowManagerKeys.snapshot("workspace:test", "marketing")
        )?.revision
      ).toBe(9);

      await vi.advanceTimersByTimeAsync(WINDOW_MANAGER_DIAGNOSTIC_TTL_MS);
      expect(windowManagerStore.getSnapshot().context.commandState.diagnostic).toBeNull();
      runtime.stop();
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should keep the surface conflicted when its recovery refresh fails", async () => {
    vi.useFakeTimers();
    try {
      const queryClient = new QueryClient();
      queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), SNAPSHOT);
      queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
      vi.mocked(executeWindowManagerCommand).mockRejectedValueOnce(
        new WindowManagerApiError("Window layout changed.", 409, {
          error: "Window layout changed.",
          code: "revision_conflict",
          workspaceId: "workspace:test",
          currentRevision: 9,
          conflicts: [],
          diagnostics: [
            { code: "revision_conflict", path: null, message: "Window layout changed." },
          ],
        })
      );
      vi.mocked(fetchWindowManagerSnapshot).mockRejectedValueOnce(new Error("refresh failed"));
      const runtime = new WindowManagerRuntime(queryClient);
      runtime.bind({
        workspaceId: "workspace:test",
        profileId: "marketing",
        clientId: "client:web",
      });
      runtime.setClient({
        ...CLIENT_VIEW_DEFAULTS,
        workspaceId: "workspace:test",
        clientId: "client:web",
        presentationRevision: 1,
        activeDesktopId: "desktop:one",
        focusedWindowId: null,
        focusOrder: [],
        connectedAt: "2026-07-22T00:00:00Z",
      });

      runtime.createDesktop();
      await vi.advanceTimersByTimeAsync(0);

      expect(fetchWindowManagerSnapshot).toHaveBeenCalledOnce();
      expect(windowManagerStore.getSnapshot().context.commandState.status).toBe("conflict");
      runtime.stop();
    } finally {
      vi.useRealTimers();
    }
  });
});

// Invariant: operator close admission freezes exactly the daemon close scope,
// never duplicating termination or expanding to newly joined tabs.
describe("WindowManagerRuntime guarded close", () => {
  function setup() {
    const queryClient = new QueryClient();
    const snapshot = snapshotWithTabPair();
    const key = windowManagerKeys.snapshot("workspace:test", "marketing");
    queryClient.setQueryData(key, snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.start();
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: "app:agents",
      focusOrder: ["app:agents", "app:loops"],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    return { runtime, queryClient, key, snapshot };
  }

  it.each([
    ["tab", ["app:loops"]],
    ["group", ["app:loops"]],
    ["others", ["app:agents"]],
    ["right", ["app:agents"]],
    ["all", ["app:loops", "app:agents"]],
  ] as const)("Should confirm only targets in the %s scope", async (scope, ids) => {
    const { runtime } = setup();
    const guard = vi.fn<WindowCloseGuard>(async () => false);
    runtime.setCloseGuard(guard);
    await expect(runtime.closeWindowScoped("app:loops", scope)).resolves.toBe(false);
    expect(guard).toHaveBeenCalledTimes(1);
    const [targets, isCurrent] = guard.mock.calls[0]!;
    expect(targets.map(target => target.id)).toEqual(ids);
    expect(isCurrent).toEqual(expect.any(Function));
    expect(executeWindowManagerCommand).not.toHaveBeenCalled();
    runtime.stop();
  });

  it("Should not close pinned tabs through Close others", async () => {
    const { runtime, queryClient, key, snapshot } = setup();
    queryClient.setQueryData(key, {
      ...snapshot,
      desktops: snapshotWithTabPair(["app:agents"]).desktops,
    });
    const guard = vi.fn(async () => true);
    runtime.setCloseGuard(guard);
    await expect(runtime.closeWindowScoped("app:loops", "others")).resolves.toBe(false);
    expect(guard).not.toHaveBeenCalled();
    runtime.stop();
  });

  it("Should suppress double clicks and refuse a close after the target changes", async () => {
    const { runtime, queryClient, key, snapshot } = setup();
    let finish!: (allowed: boolean) => void;
    const guard = vi.fn(
      () =>
        new Promise<boolean>(resolve => {
          finish = resolve;
        })
    );
    runtime.setCloseGuard(guard);
    const pending = runtime.closeWindow("app:loops");
    await expect(runtime.closeWindow("app:loops")).resolves.toBe(false);
    queryClient.setQueryData(key, {
      ...snapshot,
      revision: snapshot.revision + 1,
      windows: {
        ...snapshot.windows,
        "app:loops": { ...snapshot.windows["app:loops"], instanceKey: "changed" },
      },
    });
    finish(true);
    await expect(pending).resolves.toBe(false);
    expect(guard).toHaveBeenCalledTimes(1);
    expect(executeWindowManagerCommand).not.toHaveBeenCalled();
    runtime.stop();
  });

  it("Should fence the confirmed close to the inspected layout revision", async () => {
    const { runtime, snapshot } = setup();
    runtime.setCloseGuard(async () => true);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot,
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });
    await expect(runtime.closeWindowScoped("app:loops", "group")).resolves.toBe(true);
    expect(executeWindowManagerCommand).toHaveBeenCalledWith(
      "workspace:test",
      "marketing",
      "client:web",
      snapshot.revision,
      expect.objectContaining({
        expectedRevision: snapshot.revision,
        payload: {
          window_id: "app:loops",
          scope: "group",
        },
      }),
      expect.any(AbortSignal)
    );
    runtime.stop();
  });

  it.each([
    ["the same page", false],
    ["another page", true],
  ])(
    "Should decide a close again after the layout moved, with a window that shows %s",
    async (_label, repurposed) => {
      const { runtime, snapshot } = setup();
      const guard = vi.fn<WindowCloseGuard>(async () => true);
      const settled = vi.fn();
      runtime.setCloseGuard(guard, settled);
      const shown = snapshot.windows["app:loops"]!;
      const moved: WindowManagerSnapshot = {
        ...snapshot,
        revision: snapshot.revision + 1,
        windows: {
          ...snapshot.windows,
          "app:loops": repurposed
            ? { ...shown, route: { pathname: "/loops/other", search: {} } }
            : shown,
        },
      };
      vi.mocked(fetchWindowManagerSnapshot).mockResolvedValueOnce(moved);
      vi.mocked(executeWindowManagerCommand)
        .mockRejectedValueOnce(
          new WindowManagerApiError("Window layout changed.", 409, {
            error: "Window layout changed.",
            code: "revision_conflict",
            workspaceId: "workspace:test",
            currentRevision: moved.revision,
            conflicts: [],
            diagnostics: [
              { code: "revision_conflict", path: null, message: "Window layout changed." },
            ],
          })
        )
        .mockResolvedValue({
          snapshot: moved,
          applied: true,
          changes: EMPTY_CHANGES,
          diagnostics: [],
          client: null,
          deprecations: [],
          rebasedFrom: null,
        });

      await expect(runtime.closeWindowScoped("app:loops", "tab")).resolves.toBe(!repurposed);
      expect(vi.mocked(executeWindowManagerCommand).mock.calls.map(call => call[3])).toEqual(
        repurposed ? [snapshot.revision] : [snapshot.revision, moved.revision]
      );
      expect(guard).toHaveBeenCalledOnce();
      expect(settled).toHaveBeenCalledExactlyOnceWith(!repurposed);
      runtime.stop();
    }
  );

  it("Should take a window off the desk without the guard on a view-only close [#1194]", async () => {
    const { runtime, snapshot } = setup();
    const guard = vi.fn<WindowCloseGuard>(async () => true);
    runtime.setCloseGuard(guard);
    vi.mocked(executeWindowManagerCommand).mockResolvedValue({
      snapshot,
      applied: true,
      changes: EMPTY_CHANGES,
      diagnostics: [],
      client: null,
      deprecations: [],
      rebasedFrom: null,
    });
    await expect(runtime.closeWindow("app:loops", true)).resolves.toBe(true);
    // The guard is what terminates a running terminal; a view-only close never asks it.
    expect(guard).not.toHaveBeenCalled();
    expect(executeWindowManagerCommand).toHaveBeenCalledWith(
      "workspace:test",
      "marketing",
      "client:web",
      snapshot.revision,
      // Fenced: a command that repurposes the window first makes the daemon refuse this close.
      expect.objectContaining({
        expectedRevision: snapshot.revision,
        payload: { window_id: "app:loops" },
      }),
      expect.any(AbortSignal)
    );
    runtime.stop();
  });

  it("Should refuse a view-only close while an operator close is being confirmed [#1194]", async () => {
    const { runtime } = setup();
    let finish!: (allowed: boolean) => void;
    runtime.setCloseGuard(
      () =>
        new Promise<boolean>(resolve => {
          finish = resolve;
        })
    );
    const pending = runtime.closeWindow("app:agents");
    await expect(runtime.closeWindow("app:loops", true)).resolves.toBe(false);
    expect(executeWindowManagerCommand).not.toHaveBeenCalled();
    finish(false);
    await pending;
    runtime.stop();
  });

  // Invariant (#1653): an operator close covering windows whose editors hold unsaved edits asks
  //   once, before any other guard runs; Keep editing cancels the whole close, Discard lets the
  //   other guards and the close go on and drops the edits only once the windows closed. Windows
  //   without edits never ask.
  describe("with unsaved edits [#1653]", () => {
    function guarded() {
      const { runtime, snapshot } = setup();
      vi.mocked(executeWindowManagerCommand).mockResolvedValue({
        snapshot,
        applied: true,
        changes: EMPTY_CHANGES,
        diagnostics: [],
        client: null,
        deprecations: [],
        rebasedFrom: null,
      });
      const unsaved = new UnsavedWindowClose();
      const terminal = vi.fn<WindowCloseGuard>(async () => true);
      runtime.setCloseGuard(composeCloseGuards(unsaved.guard, terminal), unsaved.settled);
      return { runtime, unsaved, terminal };
    }

    it.each([
      ["Keep editing", false],
      ["Discard changes", true],
    ])("Should ask once for every edited target and honor %s", async (_label, discard) => {
      const { runtime, unsaved, terminal } = guarded();
      const tasksEdits = { entityName: "Memory", discard: vi.fn() };
      const agentsEdits = { entityName: "coder", discard: vi.fn() };
      unsaved.hold("app:loops", tasksEdits);
      unsaved.hold("app:agents", agentsEdits);

      const pending = runtime.closeWindowScoped("app:loops", "all");
      await vi.waitFor(() => expect(unsaved.question.get()).not.toBeNull());
      expect(unsaved.question.get()).toMatchObject({ presenter: tasksEdits, windowCount: 2 });
      expect(terminal).not.toHaveBeenCalled();
      unsaved.question.get()!.answer(discard);

      await expect(pending).resolves.toBe(discard);
      expect(unsaved.question.get()).toBeNull();
      expect(tasksEdits.discard).toHaveBeenCalledTimes(discard ? 1 : 0);
      expect(agentsEdits.discard).toHaveBeenCalledTimes(discard ? 1 : 0);
      expect(terminal).toHaveBeenCalledTimes(discard ? 1 : 0);
      expect(executeWindowManagerCommand).toHaveBeenCalledTimes(discard ? 1 : 0);
      runtime.stop();
    });

    it("Should keep discarded edits when a later guard refuses the close", async () => {
      const { runtime, unsaved, terminal } = guarded();
      terminal.mockResolvedValueOnce(false);
      const edits = { entityName: "Memory", discard: vi.fn() };
      unsaved.hold("app:loops", edits);

      const pending = runtime.closeWindowScoped("app:loops", "tab");
      await vi.waitFor(() => expect(unsaved.question.get()).not.toBeNull());
      unsaved.question.get()!.answer(true);

      await expect(pending).resolves.toBe(false);
      expect(terminal).toHaveBeenCalledTimes(1);
      expect(edits.discard).not.toHaveBeenCalled();
      expect(executeWindowManagerCommand).not.toHaveBeenCalled();
      runtime.stop();
    });

    it("Should close windows without unsaved edits without asking", async () => {
      const { runtime, unsaved, terminal } = guarded();
      const release = unsaved.hold("app:agents", { entityName: "coder", discard: vi.fn() });
      release();

      await expect(runtime.closeWindowScoped("app:loops", "all")).resolves.toBe(true);
      expect(unsaved.question.get()).toBeNull();
      expect(terminal).toHaveBeenCalledTimes(1);
      runtime.stop();
    });

    it("Should cancel the close when an edited window lets its edits go while asked", async () => {
      const { runtime, unsaved } = guarded();
      const release = unsaved.hold("app:loops", { entityName: "Memory", discard: vi.fn() });

      const pending = runtime.closeWindowScoped("app:loops", "tab");
      await vi.waitFor(() => expect(unsaved.question.get()).not.toBeNull());
      release();

      await expect(pending).resolves.toBe(false);
      expect(unsaved.question.get()).toBeNull();
      expect(executeWindowManagerCommand).not.toHaveBeenCalled();
      runtime.stop();
    });
  });
});

describe("WindowManagerRuntime in-window view transitions", () => {
  const listRoute = { pathname: "/agents", search: {} };
  const detailRoute = { pathname: "/agents/release", search: {} };

  function stubViewTransition(
    reducedMotion = false,
    schedule: (update: () => void) => void = update => update()
  ) {
    const start = vi.fn((arg: (() => void) | { update: () => void }) => {
      const { promise, resolve } = createDeferred<void>();
      schedule(() => {
        if (typeof arg === "function") arg();
        else arg.update();
        resolve();
      });
      return { updateCallbackDone: promise, finished: promise, ready: promise };
    });
    Reflect.set(document, "startViewTransition", start);
    vi.stubGlobal(
      "matchMedia",
      vi.fn(() => ({ matches: reducedMotion }) as MediaQueryList)
    );
    return start;
  }

  function holdTransitionFrames() {
    const frames = createEventRecorder<() => void>();
    stubViewTransition(false, frames.record);
    return (index = 0) => {
      const update = frames.events[index];
      if (!update) throw new Error(`Missing transition frame ${index}`);
      update();
    };
  }

  function focusedAgentsRuntime(options: {
    focused: boolean;
    navStack?: OsWindowRoute[];
    snapshot?: WindowManagerSnapshot;
  }) {
    const queryClient = new QueryClient();
    const base =
      options.snapshot ?? snapshotWithAgentsRoute(options.navStack ? detailRoute : listRoute);
    const agents = base.windows["app:agents"];
    const snapshot =
      agents && options.navStack
        ? { ...base, windows: { "app:agents": { ...agents, navStack: options.navStack } } }
        : base;
    queryClient.setQueryData(windowManagerKeys.snapshot("workspace:test", "marketing"), snapshot);
    queryClient.setQueryData(TEST_CONFIG_KEY, SETTINGS_SECTION);
    vi.mocked(executeWindowManagerCommand).mockReturnValue(new Promise(() => undefined));
    const runtime = new WindowManagerRuntime(queryClient);
    runtime.bind({ workspaceId: "workspace:test", profileId: "marketing", clientId: "client:web" });
    runtime.setClient({
      ...CLIENT_VIEW_DEFAULTS,
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: options.focused ? "app:agents" : null,
      focusOrder: ["app:agents"],
      connectedAt: "2026-07-22T00:00:00Z",
    });
    return runtime;
  }

  afterEach(() => {
    Reflect.deleteProperty(document, "startViewTransition");
    vi.unstubAllGlobals();
  });

  it.each(["command settles", "runtime rebinds"] as const)(
    "Should ignore a late drill after the %s",
    async reason => {
      const frame = holdTransitionFrames();
      const runtime = focusedAgentsRuntime({ focused: true });
      onTestFinished(() => runtime.stop());
      vi.mocked(executeWindowManagerCommand).mockRejectedValueOnce(new Error("Drill refused"));
      const drill = runtime.navigateWindow("app:agents", detailRoute, "push");
      if (reason === "command settles") {
        await drill.completion;
      } else {
        const client = runtime.getState().client;
        runtime.unbind();
        runtime.bind({
          workspaceId: "workspace:test",
          profileId: "marketing",
          clientId: "client:web",
        });
        runtime.setClient(client);
      }
      frame();
      expect(runtime.getState().windows["app:agents"]?.route).toEqual(listRoute);
      await expect(drill.completion).resolves.toBe(false);
    }
  );

  it.each([
    { result: "applied", switched: true },
    { result: "refused", switched: false },
  ])("Should recheck the owner at paint after a switch was $result", async ({ switched }) => {
    const frame = holdTransitionFrames();
    const runtime = focusedAgentsRuntime({ focused: true });
    onTestFinished(() => runtime.stop());
    const id = "app:agents";
    const reply = createDeferred<CommandAnswer>();
    const send = vi.mocked(executeWindowManagerCommand).mockRejectedValue(new Error("Refused"));
    if (switched) {
      send.mockResolvedValueOnce({
        snapshot: withWindows([testWindow(id, "agents", detailRoute, { instanceKey: "release" })], {
          ...SNAPSHOT,
          revision: 8,
        }),
        applied: true,
        changes: { ...EMPTY_CHANGES, windowIds: [id] },
        diagnostics: [],
        client: null,
        deprecations: [],
        rebasedFrom: null,
      });
    } else {
      send.mockRejectedValueOnce(new Error("Switch refused"));
    }
    send.mockReturnValueOnce(reply.promise);
    const switching = runtime.retargetWindow(id, "release", detailRoute);
    // The switch's projection clears while the drill is still waiting in the queue.
    const pin = runtime.pinWindow(id, true);
    const destination = { ...detailRoute, search: { view: "files" } };
    const drill = runtime.navigateWindow(id, destination, "push");
    const applied = await switching.completion;
    frame();
    const painted = runtime.getState().windows[id];
    reply.reject(new Error("Pin refused"));
    await expect(Promise.all([pin.completion, drill.completion])).resolves.toEqual([false, false]);
    expect(applied).toBe(switched);
    expect(painted).toMatchObject({
      instanceKey: switched ? "release" : null,
      route: switched ? destination : listRoute,
    });
    expect(send).toHaveBeenCalledTimes(switched ? 3 : 2);
  });

  it.each(["route", "instance"] as const)(
    "Should keep a newer %s visible when a previous drill finally paints",
    async change => {
      const frame = holdTransitionFrames();
      const runtime = focusedAgentsRuntime({ focused: true });
      onTestFinished(() => runtime.stop());
      vi.mocked(executeWindowManagerCommand).mockRejectedValue(new Error("Switch refused"));
      const id = "app:agents";
      const switching = runtime.retargetWindow(id, "release", detailRoute);
      const drill = runtime.navigateWindow(
        id,
        { ...detailRoute, search: { view: "files" } },
        "push"
      );
      const route =
        change === "instance"
          ? { pathname: "/agents/ops", search: {} }
          : { ...detailRoute, search: { view: "settings" } };
      const newer =
        change === "instance"
          ? runtime.retargetWindow(id, "ops", route)
          : runtime.navigateWindow(id, route);
      frame();
      expect(runtime.getState().windows[id]).toMatchObject({
        instanceKey: change === "instance" ? "ops" : "release",
        route,
      });
      await expect(
        Promise.all([switching.completion, drill.completion, newer.completion])
      ).resolves.toEqual([false, false, false]);
      expect(runtime.getState().windows[id]).toMatchObject({ instanceKey: null, route: listRoute });
    }
  );

  it("Should show only the newest drill when two frames are pending", async () => {
    const frame = holdTransitionFrames();
    const runtime = focusedAgentsRuntime({ focused: true });
    onTestFinished(() => runtime.stop());
    vi.mocked(executeWindowManagerCommand).mockRejectedValue(new Error("Drill refused"));
    const first = runtime.navigateWindow("app:agents", detailRoute, "push");
    const latestRoute = { pathname: "/agents/ops", search: {} };
    const second = runtime.navigateWindow("app:agents", latestRoute, "push");
    frame(0);
    expect(runtime.getState().windows["app:agents"]?.route).toEqual(listRoute);
    frame(1);
    expect(runtime.getState().windows["app:agents"]?.route).toEqual(latestRoute);
    await expect(Promise.all([first.completion, second.completion])).resolves.toEqual([
      false,
      false,
    ]);
  });

  it("Should keep independent drills in both panes across a focus change", async () => {
    const frame = holdTransitionFrames();
    const runtime = focusedAgentsRuntime({ focused: true, snapshot: snapshotWithSplitTab() });
    onTestFinished(() => runtime.stop());
    vi.mocked(executeWindowManagerCommand).mockRejectedValue(new Error("Drill refused"));
    const first = runtime.navigateWindow("app:agents", detailRoute, "push");
    runtime.setClient({
      ...runtime.getState().client!,
      presentationRevision: 2,
      focusedWindowId: "app:loops",
      focusOrder: ["app:loops", "app:agents"],
    });
    const loopRoute = { pathname: "/loops/review", search: {} };
    const second = runtime.navigateWindow("app:loops", loopRoute, "push");
    frame(1);
    frame(0);
    expect(runtime.getState().windows["app:agents"]?.route).toEqual(detailRoute);
    expect(runtime.getState().windows["app:loops"]?.route).toEqual(loopRoute);
    await expect(Promise.all([first.completion, second.completion])).resolves.toEqual([
      false,
      false,
    ]);
  });

  it("Should animate a push inside the focused window as a drill-in", () => {
    const start = stubViewTransition();
    const runtime = focusedAgentsRuntime({ focused: true });

    const outcome = runtime.navigateWindow("app:agents", detailRoute, "push");

    expect(outcome.accepted).toBe(true);
    expect(start).toHaveBeenCalledTimes(1);
    expect(runtime.getState().windows["app:agents"]?.route).toEqual(detailRoute);
    runtime.stop();
  });

  it("Should not animate replace navigation or a push into an unfocused window", () => {
    const start = stubViewTransition();
    const focusedRuntime = focusedAgentsRuntime({ focused: true });
    focusedRuntime.navigateWindow("app:agents", detailRoute);
    expect(focusedRuntime.getState().windows["app:agents"]?.route).toEqual(detailRoute);
    focusedRuntime.stop();

    const unfocusedRuntime = focusedAgentsRuntime({ focused: false });
    unfocusedRuntime.navigateWindow("app:agents", detailRoute, "push");
    expect(unfocusedRuntime.getState().windows["app:agents"]?.route).toEqual(detailRoute);
    unfocusedRuntime.stop();

    expect(start).not.toHaveBeenCalled();
  });

  it("Should skip the transition but still navigate when motion is reduced", () => {
    const start = stubViewTransition(true);
    const runtime = focusedAgentsRuntime({ focused: true });

    runtime.navigateWindow("app:agents", detailRoute, "push");

    expect(start).not.toHaveBeenCalled();
    expect(runtime.getState().windows["app:agents"]?.route).toEqual(detailRoute);
    runtime.stop();
  });

  it("Should render a pop optimistically as a drill-out only when the route matches the stack top", () => {
    const start = stubViewTransition();
    const runtime = focusedAgentsRuntime({ focused: true, navStack: [listRoute] });

    runtime.popWindowRoute("app:agents", { pathname: "/agents/other", search: {} });
    expect(start).not.toHaveBeenCalled();
    expect(runtime.getState().windows["app:agents"]?.route).toEqual(detailRoute);

    runtime.popWindowRoute("app:agents", listRoute);
    expect(start).toHaveBeenCalledTimes(1);
    expect(runtime.getState().windows["app:agents"]?.route).toEqual(listRoute);
    runtime.stop();
  });
});
