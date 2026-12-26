// Suite: OS dock state
// Invariant: dock activation resolves the correct instance, every available destination is reachable,
// and launchers wait for the authoritative HTTP command fence rather than the live event stream.
// Boundary IN: OsDock presentation, DesktopDock projection, and OsDockAppMenu interaction semantics.
// Boundary OUT: coordinator command execution and browser lifecycle journeys.
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type * as React from "react";

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { TooltipProvider } from "@compozy/ui";

import { OsShellContext, type OsShellHandle } from "../../contexts/os-shell-context";
import { CmdPaletteRegistryProvider } from "../../contexts/cmd-palette-registry-context";
import type { ResolvedPaletteCommand } from "../../lib/cmd-palette-types";
import { paletteRegistryFixture, resolvedPaletteCommand } from "../../mocks/cmd-palette-fixtures";
import type { OsDesktopRuntimeStore, OsWindow } from "../../lib/os-types";
import type { WindowManagerConfig, WindowManagerSnapshot } from "../../lib/window-manager-types";
import { DesktopDock } from "../desktop-dock";
import { OsDock, type OsDockItemData } from "../os-dock";
import { OsDockTabBar } from "../os-dock-tab-bar";
import { OsDockAppMenu } from "../os-dock-app-menu";
import { useDesktopDock } from "../../hooks/use-desktop-dock";
import {
  useTerminalLauncherEntry,
  useTerminalProjectDestinations,
} from "../../hooks/use-terminal-launcher";
import { pickLastCreatedSession } from "../../lib/last-created-session";
import { sessionKeys, type SessionListFilters, type SessionPayload } from "@/systems/session";

const dockShell = vi.hoisted(() => ({
  state: null as unknown,
  manager: {
    getState: vi.fn(),
    createDesktop: vi.fn(),
    switchDesktop: vi.fn(),
    deleteDesktop: vi.fn(),
  },
  coordinator: {
    userActivateWindow: vi.fn(),
    userOpen: vi.fn(),
  },
}));

const launchCatalog = vi.hoisted(() => ({
  ready: true,
  sessions: [] as SessionPayload[],
  workspaceId: "workspace:test" as string | null,
  resolveLatest: vi.fn<() => Promise<SessionPayload | null>>(),
}));

const jumpToSession = vi.hoisted(() => vi.fn());
const openDesktopBrowser = vi.hoisted(() => vi.fn());
const notifyUser = vi.hoisted(() => vi.fn());

vi.mock("@/lib/user-feedback", () => ({ notifyUser }));
vi.mock("@/systems/computers", () => ({ useHostedBrowserContext: () => null }));

const catalogInputs = vi.hoisted(() => ({
  workspace: { runtimeWorkspaceId: null as string | null, pending: false },
  worktreesLoading: false,
  worktrees: [] as {
    id: string;
    workspace_id: string;
    name: string;
    branch: string;
    state: string;
    profile_name: string;
  }[],
  catalog: {
    sessions: [] as SessionPayload[],
    filters: [] as SessionListFilters[],
    read: vi.fn<() => Promise<SessionPayload[]>>(),
  },
}));

vi.mock("@/systems/workspace", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/workspace")>()),
  useActiveWorkspace: () => catalogInputs.workspace,
  useWorktrees: (_id: string | null, options: { enabled?: boolean } = {}) => ({
    data: options.enabled === false ? undefined : { worktrees: catalogInputs.worktrees },
    isLoading: options.enabled !== false && catalogInputs.worktreesLoading,
  }),
}));

vi.mock("@/systems/session", async importOriginal => {
  const session = await importOriginal<typeof import("@/systems/session")>();
  return {
    ...session,
    sessionLaunchPreviewOptions: (filters: SessionListFilters) => {
      catalogInputs.catalog.filters.push(filters);
      return {
        ...session.sessionLaunchPreviewOptions(filters),
        queryFn: async () => ({
          sessions: await catalogInputs.catalog.read(),
          page: { has_more: false },
        }),
      };
    },
  };
});

vi.mock("@/systems/profiles", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles")>()),
  useProfileReadScope: () => ({ params: {}, destination: "default", aggregate: false }),
}));

const SNAPSHOT: WindowManagerSnapshot = {
  version: 6,
  workspaceId: "workspace:test",
  revision: 1,
  desktops: [],
  windows: {},
  closedEntryCount: 0,
  overrides: {},
  migration: null,
  updatedAt: "2026-07-31T00:00:00Z",
};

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

vi.mock("../../hooks/use-desktop", () => ({
  useDesktop: (selector: (state: unknown) => unknown) => selector(dockShell.state),
}));

vi.mock("../../hooks/use-os-shell", () => ({
  useOsShell: () => ({ manager: dockShell.manager, coordinator: dockShell.coordinator }),
}));

vi.mock("../../hooks/use-session-launch-catalog", () => ({
  useSessionLaunchCatalog: () => launchCatalog,
}));

vi.mock("../../hooks/use-open-browser-home", () => ({
  useOpenBrowserHome: () => null,
  useOpenDesktopBrowser: () => openDesktopBrowser,
}));

vi.mock("../../hooks/use-attention-jump", () => ({
  useAttentionJump: () => jumpToSession,
}));

function windowFixture(
  id: string,
  app: OsWindow["app"],
  overrides: Partial<OsWindow> = {}
): OsWindow {
  return {
    id,
    app,
    instanceKey: null,
    route: { pathname: `/${app}`, search: {} },
    navStack: [],
    desktopId: "desktop:one",
    tabId: `tab:${id}`,
    nodeId: `leaf:${id}`,
    pinned: false,
    inSplit: false,
    tabActive: true,
    shown: true,
    ...overrides,
  };
}

function desktopState(
  windows: Record<string, OsWindow> = {},
  focusedId: string | null = null,
  focusOrder: readonly string[] = []
): OsDesktopRuntimeStore {
  return {
    snapshot: SNAPSHOT,
    windowManagerConfig: CONFIG,
    clientAttachmentToken: null,
    client: {
      workspaceId: "workspace:test",
      clientId: "client:web",
      presentationRevision: 1,
      activeDesktopId: "desktop:one",
      focusedWindowId: focusedId,
      focusOrder,
      activeTab: {},
      connectedAt: "2026-07-31T00:00:00Z",
    },
    desktops: [],
    activeTabIds: {},
    projections: {},
    windows,
    activeDesktopId: "desktop:one",
    focusedId,
    wallpaper: "ember",
    reduceMotion: false,
    presentation: "split",
    viewportState: "ready",
    hydration: "live",
    loadError: null,
    connectionStatus: "connected",
    desktopBounds: null,
  };
}

function setDockState(state: OsDesktopRuntimeStore): void {
  dockShell.state = state;
  dockShell.manager.getState.mockReturnValue(state);
}

function renderDock(ui: React.ReactElement) {
  return render(<TooltipProvider delay={0}>{ui}</TooltipProvider>);
}

function catalogSession(
  id: string,
  createdAt: string,
  overrides: Partial<SessionPayload> = {}
): SessionPayload {
  return {
    id,
    agent_name: "qa-agent",
    workspace_id: "workspace:test",
    created_at: createdAt,
    archived_at: null,
    ...overrides,
  } as SessionPayload;
}

describe("OsDock", () => {
  afterEach(() => vi.useRealTimers());

  beforeEach(() => {
    vi.clearAllMocks();
    catalogInputs.catalog.read
      .mockReset()
      .mockImplementation(async () => catalogInputs.catalog.sessions);
    launchCatalog.ready = true;
    launchCatalog.sessions = [];
    launchCatalog.workspaceId = "workspace:test";
    launchCatalog.resolveLatest.mockImplementation(async () =>
      pickLastCreatedSession(launchCatalog.sessions)
    );
    setDockState(desktopState());
  });

  it("Should reveal the active compact launcher without moving keyboard focus", () => {
    const previous = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "scrollIntoView");
    const scroll = vi.fn();
    Object.defineProperty(HTMLElement.prototype, "scrollIntoView", {
      configurable: true,
      value: scroll,
    });
    onTestFinished(() => {
      if (previous) Object.defineProperty(HTMLElement.prototype, "scrollIntoView", previous);
      else Reflect.deleteProperty(HTMLElement.prototype, "scrollIntoView");
    });
    const items: OsDockItemData[] = [{ id: "loops", name: "Loops", icon: "loops", active: true }];
    renderDock(<OsDockTabBar items={items} onSelect={vi.fn()} />);
    const loops = screen.getByRole("button", { name: "Loops" });
    expect(scroll.mock.contexts).toContain(loops);
    expect(loops).not.toHaveFocus();
  });

  // Invariant: dock intent may prepare the requested app before activation, while brief,
  // disabled, and abandoned intent never loads it. The dock owns both pointer and keyboard
  // event timing; canonical query reuse belongs to the route-preloading integration suite.
  it.each(["rail", "compact"] as const)(
    "Should preload %s dock intent before activation without opening a window",
    async surface => {
      vi.useFakeTimers();
      const onPreload = vi.fn();
      const onSelect = vi.fn();
      const props = {
        items: [{ id: "loops", name: "Loops", icon: "loops" as const }],
        onPreload,
        onSelect,
      };
      renderDock(surface === "rail" ? <OsDock {...props} /> : <OsDockTabBar {...props} />);
      const loops = screen.getByRole("button", { name: "Loops" });

      fireEvent.pointerEnter(loops);
      expect(onPreload).not.toHaveBeenCalled();
      await act(() => vi.advanceTimersByTimeAsync(150));
      expect(onPreload).toHaveBeenCalledExactlyOnceWith("loops");
      expect(onSelect).not.toHaveBeenCalled();

      fireEvent.pointerLeave(loops);
      onPreload.mockClear();
      fireEvent.focus(loops);
      await act(() => vi.advanceTimersByTimeAsync(150));
      expect(onPreload).toHaveBeenCalledExactlyOnceWith("loops");

      fireEvent.blur(loops);
      onPreload.mockClear();
      await act(async () => fireEvent.touchStart(loops));
      expect(onPreload).toHaveBeenCalledExactlyOnceWith("loops");
      expect(onSelect).not.toHaveBeenCalled();
      fireEvent.click(loops);
      expect(onSelect).toHaveBeenCalledOnce();
    }
  );

  it.each(["rail", "compact"] as const)(
    "Should cancel brief, disabled, and abandoned %s dock intent",
    async surface => {
      vi.useFakeTimers();
      const onPreload = vi.fn();
      const dock = (disabled = false) => {
        const props = {
          items: [{ id: "loops", name: "Loops", icon: "loops" as const }],
          onPreload,
          onSelect: vi.fn(),
          disabled,
        };
        return (
          <TooltipProvider>
            {surface === "rail" ? <OsDock {...props} /> : <OsDockTabBar {...props} />}
          </TooltipProvider>
        );
      };
      const view = render(dock());
      const loops = screen.getByRole("button", { name: "Loops" });

      fireEvent.pointerEnter(loops);
      fireEvent.pointerLeave(loops);
      fireEvent.focus(loops);
      fireEvent.blur(loops);
      await act(() => vi.advanceTimersByTimeAsync(150));
      expect(onPreload).not.toHaveBeenCalled();

      fireEvent.pointerEnter(loops);
      view.rerender(dock(true));
      fireEvent.touchStart(loops);
      await act(() => vi.advanceTimersByTimeAsync(150));
      expect(onPreload).not.toHaveBeenCalled();

      view.rerender(dock());
      fireEvent.pointerEnter(screen.getByRole("button", { name: "Loops" }));
      view.unmount();
      await act(() => vi.advanceTimersByTimeAsync(150));
      expect(onPreload).not.toHaveBeenCalled();
    }
  );

  it("Should prepare the latest session on intent without reloading an open app index", async () => {
    const older = catalogSession("older", "2026-08-01T00:00:00Z");
    const latest = catalogSession("latest", "2026-08-02T00:00:00Z");
    launchCatalog.sessions = [latest, older];
    setDockState(desktopState({ loops: windowFixture("loops", "loops") }));
    const onPreload = vi.fn();
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn(), onPreload }));

    await act(async () => result.current.handlePreload("loops"));
    expect(onPreload).not.toHaveBeenCalled();
    await act(async () => result.current.handlePreload("session"));
    expect(onPreload).toHaveBeenCalledExactlyOnceWith("session", latest);
    expect(launchCatalog.resolveLatest).not.toHaveBeenCalled();
    expect(jumpToSession).not.toHaveBeenCalled();
    expect(dockShell.coordinator.userOpen).not.toHaveBeenCalled();

    onPreload.mockClear();
    setDockState({ ...desktopState(), hydration: "pending" });
    await act(async () => result.current.handlePreload("agents"));
    expect(onPreload).not.toHaveBeenCalled();
  });

  // Invariant: changing the active app updates only affected launcher menus, while a new
  // activation callback takes effect even when item values are unchanged. Owner: OsDock's
  // item render boundary; canonical suite: OS dock state (this file).
  it("Should preserve unchanged launcher menus when focus changes", () => {
    const items: OsDockItemData[] = [
      { id: "loops", name: "Loops", icon: "loops", running: true, active: true },
      { id: "dashboard", name: "Dashboard", icon: "dashboard", running: true, active: false },
      { id: "agents", name: "Agents", icon: "agents", active: false },
    ];
    const onSelect = vi.fn();
    const renderItemMenu = vi.fn((_item: OsDockItemData, children: React.ReactNode) => children);
    const wrapper = ({ children }: { children: React.ReactNode }) => (
      <TooltipProvider delay={0}>{children}</TooltipProvider>
    );
    const view = render(
      <OsDock items={items} onSelect={onSelect} renderItemMenu={renderItemMenu} />,
      { wrapper }
    );
    renderItemMenu.mockClear();
    const switched = items.map(item => ({ ...item, active: item.id === "dashboard" }));

    view.rerender(<OsDock items={switched} onSelect={onSelect} renderItemMenu={renderItemMenu} />);

    expect(renderItemMenu.mock.calls.map(([item]) => item.id)).toEqual(["loops", "dashboard"]);
    expect(screen.getByRole("button", { name: "Dashboard" })).toHaveAttribute(
      "aria-current",
      "true"
    );
    expect(screen.getByRole("button", { name: "Loops" })).not.toHaveAttribute("aria-current");
    const nextSelect = vi.fn();
    view.rerender(
      <OsDock
        items={switched.map(item => ({ ...item }))}
        onSelect={nextSelect}
        renderItemMenu={renderItemMenu}
      />
    );
    fireEvent.click(screen.getByRole("button", { name: "Agents" }));
    expect(nextSelect).toHaveBeenCalledExactlyOnceWith("agents", undefined);
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("Should expose the real closed, running, and focused state for each launcher", () => {
    renderDock(
      <OsDock
        items={[
          { id: "dashboard", name: "Dashboard", icon: "dashboard", running: true },
          { id: "session", name: "Sessions", icon: "sessions", running: true, active: true },
          { id: "loops", name: "Loops", icon: "loops", running: true },
          { id: "agents", name: "Agents", icon: "agents" },
        ]}
        onSelect={vi.fn()}
      />
    );

    expect(screen.getByRole("button", { name: "Dashboard" })).toHaveAttribute(
      "data-state",
      "running"
    );
    expect(screen.getByRole("button", { name: "Dashboard" })).not.toHaveAttribute("aria-current");
    expect(screen.getByRole("button", { name: "Sessions" })).toHaveAttribute(
      "aria-current",
      "true"
    );
    expect(screen.getByRole("button", { name: "Loops" })).toHaveAttribute("data-state", "running");
    expect(screen.getByRole("button", { name: "Agents" })).toHaveAttribute("data-state", "closed");
  });

  it("Should wait for authoritative hydration but stay enabled while the stream reconnects", async () => {
    const user = userEvent.setup();
    setDockState({ ...desktopState(), hydration: "pending", connectionStatus: "reconnecting" });
    const view = renderDock(
      <DesktopDock
        badges={{}}
        onNewSession={vi.fn()}
        onOpenSettings={vi.fn()}
        contextMenusEnabled
      />
    );
    const loops = screen.getByRole("button", { name: "Loops" });

    expect(loops).toBeDisabled();
    fireEvent.click(loops);
    expect(dockShell.coordinator.userOpen).not.toHaveBeenCalled();

    setDockState({ ...desktopState(), connectionStatus: "reconnecting" });
    view.rerender(
      <TooltipProvider delay={0}>
        <DesktopDock
          badges={{}}
          onNewSession={vi.fn()}
          onOpenSettings={vi.fn()}
          contextMenusEnabled
        />
      </TooltipProvider>
    );

    const reconnectedLoops = screen.getByRole("button", { name: "Loops" });
    expect(reconnectedLoops).toBeEnabled();
    await user.click(reconnectedLoops);
    expect(dockShell.coordinator.userOpen).toHaveBeenCalledWith({ app: "loops" });
  });

  it("Should hide zero badges and cap large attention counts at 9+ (UT-066)", () => {
    renderDock(
      <OsDock
        items={[
          { id: "dashboard", name: "Dashboard", icon: "dashboard", badge: 0 },
          { id: "terminal", name: "Terminal", icon: "terminal", badge: 1 },
          { id: "sessions", name: "Sessions", icon: "sessions", badge: 3 },
          { id: "loops", name: "Loops", icon: "loops", badge: 12 },
        ]}
        onSelect={vi.fn()}
      />
    );

    expect(screen.getByRole("button", { name: "Dashboard" })).not.toHaveTextContent("0");
    expect(screen.getByRole("button", { name: "Terminal — 1 needs you" })).toHaveTextContent("1");
    expect(screen.getByRole("button", { name: "Sessions — 3 need you" })).toHaveTextContent("3");
    expect(screen.getByRole("button", { name: "Loops — 12 need you" })).toHaveTextContent("9+");
  });

  it("Should rove focus across launchers with one tab stop and show the name in a tooltip", async () => {
    const user = userEvent.setup();
    renderDock(
      <OsDock
        items={[
          { id: "dashboard", name: "Dashboard", icon: "dashboard" },
          { id: "loops", name: "Loops", icon: "loops", running: true, active: true },
          { id: "marketplace", name: "Marketplace", icon: "marketplace" },
        ]}
        onSelect={vi.fn()}
      />
    );

    await user.tab();
    expect(screen.getByRole("button", { name: "Loops" })).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("button", { name: "Marketplace" })).toHaveFocus();
    await waitFor(() => {
      expect(screen.getByText("Marketplace")).toBeInTheDocument();
    });
    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("button", { name: "Dashboard" })).toHaveFocus();
    await user.keyboard("{ArrowUp}");
    expect(screen.getByRole("button", { name: "Marketplace" })).toHaveFocus();
    await user.keyboard("{Home}");
    expect(screen.getByRole("button", { name: "Dashboard" })).toHaveFocus();

    await user.tab();
    expect(document.body).toHaveFocus();
    await user.tab({ shift: true });
    expect(screen.getByRole("button", { name: "Dashboard" })).toHaveFocus();
  });

  it("Should focus the MRU task instance, cycle on repeat, and reach a tab behind another (UT-043)", () => {
    const first = windowFixture("window:loops-a", "loops");
    const second = windowFixture("window:loops-b", "loops", { tabActive: false, shown: false });
    const other = windowFixture("window:dashboard", "dashboard");
    const { result, rerender } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));

    setDockState(
      desktopState({ [first.id]: first, [second.id]: second, [other.id]: other }, other.id, [
        second.id,
        first.id,
      ])
    );
    rerender();
    act(() => result.current.handleSelect("loops"));
    expect(dockShell.coordinator.userActivateWindow).toHaveBeenLastCalledWith(second.id);

    setDockState(
      desktopState(
        {
          [first.id]: first,
          [second.id]: { ...second, tabActive: true, shown: true },
          [other.id]: other,
        },
        second.id,
        [second.id, first.id]
      )
    );
    rerender();
    act(() => result.current.handleSelect("loops"));
    expect(dockShell.coordinator.userActivateWindow).toHaveBeenLastCalledWith(first.id);
  });

  it("Should open the workspace Browser from a session Browser, then cycle once it has a window", () => {
    const browser = (id: string, instanceKey: string, search: Record<string, string> = {}) =>
      windowFixture(id, "browser", { instanceKey, route: { pathname: "/browser", search } });
    const session = browser("window:session", "workspace:test:session:sess-1", {
      session: "sess-1",
    });
    // The Browsers of another project and of a connected computer are not this workspace's Browser.
    const project = browser("window:project", "workspace:other", { workspace: "workspace:other" });
    const computer = browser("window:computer", "studio:workspace:test", { computer: "studio" });
    const others = {
      [session.id]: session,
      [project.id]: project,
      [computer.id]: computer,
    };
    setDockState(desktopState(others, session.id, [session.id, project.id, computer.id]));
    const { result, rerender } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));
    act(() => result.current.handleSelect("browser"));
    expect(openDesktopBrowser).toHaveBeenCalledExactlyOnceWith();
    expect(dockShell.coordinator.userActivateWindow).not.toHaveBeenCalled();

    const workspace = browser("window:workspace", "workspace:test");
    setDockState(
      desktopState({ [workspace.id]: workspace, [session.id]: session }, workspace.id, [
        workspace.id,
        session.id,
      ])
    );
    rerender();
    act(() => result.current.handleSelect("browser"));
    expect(openDesktopBrowser).toHaveBeenCalledOnce();
    expect(dockShell.coordinator.userActivateWindow).toHaveBeenCalledExactlyOnceWith(session.id);
  });

  it("Should ignore stale focus history and mark each app from its own windows", () => {
    const first = windowFixture("window:a", "loops");
    const last = windowFixture("window:z", "loops");
    const terminal = windowFixture("window:t", "terminal");
    const windows = { [last.id]: last, [first.id]: first, [terminal.id]: terminal };
    setDockState(desktopState(windows, terminal.id, ["closed", terminal.id]));
    const { result, rerender } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));
    const entry = (id: string) => result.current.entries.find(item => item.id === id);
    expect(entry("terminal")).toMatchObject({ running: true, active: true });
    expect(entry("loops")).toMatchObject({ running: true, active: false });
    act(() => result.current.handleSelect("loops"));
    expect(dockShell.coordinator.userActivateWindow).toHaveBeenLastCalledWith(first.id);

    setDockState(desktopState(windows, last.id, [last.id]));
    rerender();
    expect(entry("loops")).toMatchObject({ running: true, active: true });
    setDockState(desktopState({ [terminal.id]: terminal }, null, [last.id]));
    rerender();
    expect(entry("loops")).toMatchObject({ running: false, active: false });
    act(() => result.current.handleSelect("loops"));
    expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith({ app: "loops" });
  });

  it("Should activate the focused window again instead of hiding it", () => {
    const loops = windowFixture("window:loops", "loops");
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));
    setDockState(desktopState({ [loops.id]: loops }, loops.id, [loops.id]));

    act(() => result.current.handleSelect("loops"));

    expect(dockShell.coordinator.userActivateWindow).toHaveBeenCalledWith(loops.id);
  });

  it("Should target a task instance on another desktop through the activation coordinator (UT-044)", () => {
    const remote = windowFixture("window:loops-remote", "loops", { desktopId: "desktop:two" });
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));
    setDockState(desktopState({ [remote.id]: remote }, null, [remote.id]));

    act(() => result.current.handleSelect("loops"));

    expect(dockShell.coordinator.userActivateWindow).toHaveBeenCalledWith(remote.id);
  });

  it("Should keep a sessions attention badge after its last session tab closes (UT-045)", () => {
    const { result, rerender } = renderHook(() =>
      useDesktopDock({ sessions: 1 }, { onNewSession: vi.fn() })
    );
    const session = windowFixture("window:session", "session", {
      instanceKey: "session:needs-input",
    });
    setDockState(desktopState({ [session.id]: session }, session.id, [session.id]));
    rerender();

    setDockState(desktopState());
    rerender();

    expect(result.current.entries.find(entry => entry.id === "session")).toMatchObject({
      badge: 1,
    });
  });

  it("Should open or focus the Files window of the focused window's project, else the remembered one", () => {
    const remembered = { id: "ws_1", name: "compozy" };
    const previous = catalogInputs.workspace;
    onTestFinished(() => {
      catalogInputs.workspace = previous;
    });
    catalogInputs.workspace = {
      ...catalogInputs.workspace,
      rememberedWorkspace: remembered,
      workspaces: [remembered],
    } as typeof catalogInputs.workspace;
    setDockState(desktopState());
    const wrapper = ({ children }: { children: React.ReactNode }) => (
      <OsShellContext value={dockShell as unknown as OsShellHandle}>{children}</OsShellContext>
    );
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }), { wrapper });

    act(() => result.current.handleSelect("files"));
    expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith({
      app: "files",
      instanceKey: "ws_1",
      route: { pathname: "/files/ws_1", search: {} },
    });

    const bound = windowFixture("loops", "loops");
    setDockState(
      desktopState(
        { loops: { ...bound, route: { pathname: "/loops", search: { workspace: "ws_2" } } } },
        "loops"
      )
    );
    act(() => result.current.handleSelect("files"));
    expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith({
      app: "files",
      instanceKey: "ws_2",
      route: { pathname: "/files/ws_2", search: {} },
    });
  });

  it("Should list every launcher in catalog order with no group separators [UT-110]", () => {
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));

    expect(result.current.entries.map(entry => entry.id)).toEqual([
      "dashboard",
      "session",
      "terminal",
      "browser",
      "agents",
      "files",
      "loops",
      "automations",
      "marketplace",
      "vault",
    ]);
    expect(result.current.entries.find(entry => entry.id === "automations")).toMatchObject({
      name: "Automations",
      icon: "automations",
    });
  });

  it("Should resolve the latest Sessions launch target in Global scope on demand", async () => {
    const { useSessionLaunchCatalog } = await vi.importActual<
      typeof import("../../hooks/use-session-launch-catalog")
    >("../../hooks/use-session-launch-catalog");
    catalogInputs.workspace = { runtimeWorkspaceId: null, pending: false };
    catalogInputs.catalog.filters = [];
    catalogInputs.catalog.sessions = [
      catalogSession("sess-global", "2026-08-02T00:00:00Z", { workspace_id: "workspace:other" }),
    ];
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: React.ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );

    const { result } = renderHook(() => useSessionLaunchCatalog(), { wrapper });

    // Global has no runtime workspace: the catalog still reads (all workspaces)
    // and resolves, so the launcher never drops the click.
    await waitFor(() => expect(result.current.ready).toBe(true));
    expect(catalogInputs.catalog.filters.at(-1)).toMatchObject({
      workspace_id: undefined,
      limit: 1,
      sort: "created",
      archive: "exclude",
    });
    expect(result.current.workspaceId).toBeNull();
    await waitFor(() =>
      expect(result.current.sessions.map(session => session.id)).toEqual(["sess-global"])
    );

    // Catalog wakes refresh the list without repeating the dock's preload read.
    catalogInputs.catalog.sessions = [
      catalogSession("sess-new", "2026-08-03T00:00:00Z", { workspace_id: "workspace:other" }),
    ];
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: sessionKeys.lists() });
    });
    expect(result.current.sessions.map(session => session.id)).toEqual(["sess-global"]);

    const staleSessions = result.current.sessions;
    let completePreview!: () => void;
    const stalePreview = new Promise<void>(resolve => {
      completePreview = resolve;
    });
    catalogInputs.catalog.read.mockImplementationOnce(async () => {
      await stalePreview;
      return staleSessions;
    });
    await act(async () => {
      const background = queryClient.refetchQueries({ type: "active" });
      const latest = result.current.resolveLatest();
      completePreview();
      await expect(latest).resolves.toMatchObject({ id: "sess-new" });
      await background;
    });

    catalogInputs.workspace = { runtimeWorkspaceId: null, pending: true };
    const pending = renderHook(() => useSessionLaunchCatalog(), { wrapper });
    expect(pending.result.current.ready).toBe(false);
  });

  it("Should launch a new session from the dock when the catalog is empty", async () => {
    const onNewSession = vi.fn();
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession }));
    setDockState(desktopState());

    await act(async () => result.current.handleSelect("session"));

    expect(onNewSession).toHaveBeenCalledOnce();
    expect(jumpToSession).not.toHaveBeenCalled();
    expect(dockShell.coordinator.userActivateWindow).not.toHaveBeenCalled();
  });

  it("Should start a New session from an All projects dock click with no sessions", async () => {
    launchCatalog.workspaceId = null;
    launchCatalog.sessions = [];
    launchCatalog.resolveLatest.mockResolvedValue(null);
    const onNewSession = vi.fn();
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession }));
    setDockState(desktopState());

    expect(result.current.entries.find(entry => entry.id === "session")?.name).toBe("Sessions");
    await act(async () => result.current.handleSelect("session"));

    expect(onNewSession).toHaveBeenCalledOnce();
    expect(jumpToSession).not.toHaveBeenCalled();
  });

  it("Should ignore a Sessions dock click while the catalog is still unknown", async () => {
    launchCatalog.ready = false;
    const onNewSession = vi.fn();
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession }));
    setDockState(desktopState());

    await act(async () => result.current.handleSelect("session"));

    expect(onNewSession).not.toHaveBeenCalled();
    expect(jumpToSession).not.toHaveBeenCalled();
  });

  it("Should open the last created session when the catalog has rows and no window is open", async () => {
    launchCatalog.sessions = [
      catalogSession("sess-older", "2026-08-01T00:00:00Z"),
      catalogSession("sess-newer", "2026-08-02T00:00:00Z"),
    ];
    const onNewSession = vi.fn();
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession }));
    setDockState(desktopState());

    await act(async () => result.current.handleSelect("session"));

    expect(onNewSession).not.toHaveBeenCalled();
    expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "sess-newer",
      agentName: "qa-agent",
      workspaceId: "workspace:test",
    });
    expect(dockShell.coordinator.userActivateWindow).not.toHaveBeenCalled();
  });

  it("Should open a latest User session, which omits workspace_id, under All projects", async () => {
    launchCatalog.workspaceId = null;
    launchCatalog.sessions = [
      catalogSession("sess-user", "2026-08-02T00:00:00Z", { workspace_id: undefined }),
    ];
    const onNewSession = vi.fn();
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession }));
    setDockState(desktopState());

    await act(async () => result.current.handleSelect("session"));

    expect(onNewSession).not.toHaveBeenCalled();
    expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "sess-user",
      agentName: "qa-agent",
      workspaceId: "",
    });
  });

  it("Should open the last created session instead of the most recently used window", async () => {
    launchCatalog.sessions = [
      catalogSession("sess-older", "2026-08-01T00:00:00Z"),
      catalogSession("sess-newer", "2026-08-02T00:00:00Z"),
    ];
    const older = windowFixture("window:session-older", "session", {
      instanceKey: "sess-older",
    });
    const onNewSession = vi.fn();
    const { result, rerender } = renderHook(() => useDesktopDock({}, { onNewSession }));
    setDockState(desktopState({ [older.id]: older }, older.id, [older.id]));
    rerender();

    await act(async () => result.current.handleSelect("session"));

    expect(onNewSession).not.toHaveBeenCalled();
    expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "sess-newer",
      agentName: "qa-agent",
      workspaceId: "workspace:test",
    });
    expect(dockShell.coordinator.userActivateWindow).not.toHaveBeenCalled();
  });

  it.each([
    {
      label: "on another desktop",
      overrides: { desktopId: "desktop:two" },
      projection: { running: true },
    },
    {
      label: "in an inactive tab",
      overrides: { tabActive: false, shown: false },
      projection: { running: true },
    },
    {
      label: "behind a collapsed split's switcher",
      overrides: { inSplit: true, shown: false },
      projection: { running: true },
    },
  ])(
    "Should jump to the last created session when its window is $label",
    async ({ overrides, projection }) => {
      launchCatalog.sessions = [catalogSession("sess-target", "2026-08-02T00:00:00Z")];
      const target = windowFixture("window:session-target", "session", {
        instanceKey: "sess-target",
        ...overrides,
      });
      const { result, rerender } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));
      setDockState(desktopState({ [target.id]: target }, null, [target.id]));
      rerender();

      await act(async () => result.current.handleSelect("session"));

      expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
        sessionId: "sess-target",
        agentName: "qa-agent",
        workspaceId: "workspace:test",
      });
      expect(dockShell.coordinator.userActivateWindow).not.toHaveBeenCalled();
      expect(result.current.entries.find(entry => entry.id === "session")).toMatchObject(
        projection
      );
    }
  );

  it.each(["split", "compact"] as const)(
    "Should let the keyboard filter and select a language with flags and return focus in the %s dock",
    async presentation => {
      const user = userEvent.setup();
      const original = getLocalePreference();
      onTestFinished(() => {
        act(() => {
          setLocalePreference(original);
        });
      });
      setLocalePreference("system");
      setDockState({ ...desktopState(), presentation });
      renderDock(
        <DesktopDock
          badges={{}}
          onNewSession={vi.fn()}
          onOpenSettings={vi.fn()}
          contextMenusEnabled
        />
      );
      const trigger = screen.getByRole("button", { name: "Language" });
      expect(trigger.querySelector('[data-slot="locale-flag"]')).toHaveAttribute(
        "data-locale",
        "en"
      );
      act(() => {
        trigger.focus();
      });
      await user.keyboard("{Enter}");
      const search = await screen.findByPlaceholderText("Search language…");
      await waitFor(() => expect(search).toHaveFocus());
      expect(screen.getByRole("option", { name: "System" })).toHaveAttribute(
        "aria-current",
        "true"
      );
      const englishOption = screen.getByRole("option", { name: "English" });
      expect(englishOption).not.toHaveAttribute("aria-current");
      expect(englishOption.querySelector('[data-slot="locale-flag"]')).toHaveAttribute(
        "data-locale",
        "en"
      );
      const portugueseOption = screen.getByRole("option", { name: "Português (Brasil)" });
      expect(portugueseOption.querySelector('[data-slot="locale-flag"]')).toHaveAttribute(
        "data-locale",
        "pt-BR"
      );

      await user.type(search, "brasil");
      await user.keyboard("{Enter}");
      await waitFor(() => expect(trigger).toHaveAccessibleName("Idioma"));
      expect(getLocalePreference()).toBe("pt-BR");
      expect(trigger.querySelector('[data-slot="locale-flag"]')).toHaveAttribute(
        "data-locale",
        "pt-BR"
      );
      await waitFor(() => expect(trigger).toHaveFocus());

      await user.click(trigger);
      expect(await screen.findByRole("option", { name: "Português (Brasil)" })).toHaveAttribute(
        "aria-current",
        "true"
      );
      await user.keyboard("{Escape}");
      await waitFor(() => expect(trigger).toHaveFocus());
    }
  );

  it("Should update the System flag on device languagechange and re-sync highlight on reopen", async () => {
    const user = userEvent.setup();
    const originalPreference = getLocalePreference();
    const originalLanguages = Object.getOwnPropertyDescriptor(window.navigator, "languages");
    const originalLanguage = Object.getOwnPropertyDescriptor(window.navigator, "language");
    try {
      setLocalePreference("pt-BR");
      Object.defineProperty(window.navigator, "languages", {
        configurable: true,
        value: ["en-US"],
      });
      Object.defineProperty(window.navigator, "language", {
        configurable: true,
        value: "en-US",
      });

      renderDock(
        <DesktopDock
          badges={{}}
          onNewSession={vi.fn()}
          onOpenSettings={vi.fn()}
          contextMenusEnabled
        />
      );

      const trigger = screen.getByRole("button", { name: "Idioma" });
      await user.click(trigger);
      const systemOption = await screen.findByRole("option", { name: "Sistema" });
      expect(systemOption.querySelector('[data-slot="locale-flag"]')).toHaveAttribute(
        "data-locale",
        "en"
      );

      Object.defineProperty(window.navigator, "languages", {
        configurable: true,
        value: ["pt-BR"],
      });
      Object.defineProperty(window.navigator, "language", {
        configurable: true,
        value: "pt-BR",
      });
      act(() => {
        window.dispatchEvent(new Event("languagechange"));
      });
      await waitFor(() =>
        expect(systemOption.querySelector('[data-slot="locale-flag"]')).toHaveAttribute(
          "data-locale",
          "pt-BR"
        )
      );

      const search = screen.getByPlaceholderText("Buscar idioma…");
      await user.type(search, "english");
      expect(screen.getByRole("option", { name: "English" })).toHaveAttribute(
        "aria-selected",
        "true"
      );
      await user.keyboard("{Escape}");

      await user.click(trigger);
      const reopenedSearch = await screen.findByPlaceholderText("Buscar idioma…");
      await waitFor(() => expect(reopenedSearch).toHaveFocus());
      const reopenedPortuguese = screen.getByRole("option", {
        name: "Português (Brasil)",
      });
      await waitFor(() => expect(reopenedPortuguese).toHaveAttribute("aria-selected", "true"));
      await user.keyboard("{Enter}");
      expect(getLocalePreference()).toBe("pt-BR");
    } finally {
      if (originalLanguages) {
        Object.defineProperty(window.navigator, "languages", originalLanguages);
      } else {
        Reflect.deleteProperty(window.navigator, "languages");
      }
      if (originalLanguage) {
        Object.defineProperty(window.navigator, "language", originalLanguage);
      } else {
        Reflect.deleteProperty(window.navigator, "language");
      }
      act(() => {
        setLocalePreference(originalPreference);
      });
    }
  });

  it("Should put the theme toggle and Settings in the rail foot, outside the launcher navigation", async () => {
    const user = userEvent.setup();
    const onOpenSettings = vi.fn();
    renderDock(
      <CmdPaletteRegistryProvider
        registry={paletteRegistryFixture([
          resolvedPaletteCommand({ id: "settings.general", title: "Settings" }),
        ])}
      >
        <DesktopDock
          badges={{}}
          onNewSession={vi.fn()}
          onOpenSettings={onOpenSettings}
          contextMenusEnabled
          profileSwitcher={<button type="button">Profile</button>}
        />
      </CmdPaletteRegistryProvider>
    );

    const foot = document.querySelector('[data-slot="os-rail-foot"]');
    if (!(foot instanceof HTMLElement)) throw new Error("Expected the rail foot");
    const order = Array.from(foot.querySelectorAll("button")).map(
      button => button.getAttribute("aria-label") ?? button.textContent
    );
    expect(order).toEqual([
      "Language",
      "Profile",
      expect.stringMatching(/^Switch to (light|dark) mode$/),
      "Settings",
    ]);
    expect(foot.closest("nav")).toBeNull();

    await user.click(screen.getByRole("button", { name: "Settings" }));
    expect(onOpenSettings).toHaveBeenCalledOnce();

    const toggle = screen.getByRole("button", { name: /^Switch to (light|dark) mode$/ });
    const before = toggle.getAttribute("aria-label");
    await user.click(toggle);
    expect(
      screen.getByRole("button", { name: /^Switch to (light|dark) mode$/ })
    ).not.toHaveAttribute("aria-label", before);
  });

  // The rail foot owns command availability; topology readiness cannot stand in
  // for a missing or unconfirmed palette catalog after a document reload.
  it.each(["split", "compact"] as const)(
    "Should wait for the Settings command in the %s dock without blocking local theme changes",
    async presentation => {
      const user = userEvent.setup();
      const onOpenSettings = vi.fn();
      const onPreload = vi.fn();
      setDockState({ ...desktopState(), presentation, connectionStatus: "reconnecting" });
      const command = resolvedPaletteCommand({ id: "settings.general", title: "Settings" });
      const dock = (commands: readonly ResolvedPaletteCommand[]) => (
        <TooltipProvider delay={0}>
          <CmdPaletteRegistryProvider registry={paletteRegistryFixture(commands)}>
            <DesktopDock
              badges={{}}
              onNewSession={vi.fn()}
              onOpenSettings={onOpenSettings}
              onPreload={onPreload}
              contextMenusEnabled
            />
          </CmdPaletteRegistryProvider>
        </TooltipProvider>
      );
      const view = render(dock([]));

      const settings = screen.getByRole("button", { name: "Settings" });
      expect(settings).toBeDisabled();
      await act(async () => fireEvent.touchStart(settings));
      expect(onPreload).not.toHaveBeenCalled();
      await user.click(settings);
      expect(onOpenSettings).not.toHaveBeenCalled();
      const theme = screen.getByRole("button", { name: /^Switch to (light|dark) mode$/ });
      const previousTheme = theme.getAttribute("aria-label");
      await user.click(theme);
      expect(theme).not.toHaveAttribute("aria-label", previousTheme);

      view.rerender(dock([{ ...command, available: false }]));
      expect(settings).toBeDisabled();
      await user.click(settings);
      expect(onOpenSettings).not.toHaveBeenCalled();

      view.rerender(dock([command]));
      expect(settings).toBeEnabled();
      await act(async () => fireEvent.touchStart(settings));
      expect(onPreload).toHaveBeenCalledExactlyOnceWith("settings", null);
      await user.click(settings);
      expect(onOpenSettings).toHaveBeenCalledOnce();

      view.rerender(dock([{ ...command, available: false }]));
      onPreload.mockClear();
      expect(settings).toBeDisabled();
      await act(async () => fireEvent.touchStart(settings));
      expect(onPreload).not.toHaveBeenCalled();
      await user.click(settings);
      expect(onOpenSettings).toHaveBeenCalledOnce();
    }
  );

  it("Should keep every launcher and the foot controls in the compact tab bar, with no New session", () => {
    setDockState({ ...desktopState(), presentation: "compact" });
    renderDock(
      <DesktopDock
        badges={{ loops: 2 }}
        onNewSession={vi.fn()}
        onOpenSettings={vi.fn()}
        contextMenusEnabled
      />
    );

    const tabBar = document.querySelector('[data-slot="os-dock-tabbar"]');
    if (!(tabBar instanceof HTMLElement)) throw new Error("Expected the compact tab bar");
    expect(tabBar.querySelectorAll('[data-slot="os-dock-item"]')).toHaveLength(10);
    expect(screen.getByRole("button", { name: "Loops — 2 need you" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "New session" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Settings" })).toBeInTheDocument();
    expect(document.querySelector('[data-slot="os-rail"]')).toBeNull();

    // One tab stop for the strip; Left/Right rove and wrap like the rail's Up/Down.
    const launchers = Array.from(
      tabBar.querySelectorAll<HTMLButtonElement>('[data-slot="os-dock-item"]')
    );
    expect(launchers.filter(button => button.tabIndex === 0)).toHaveLength(1);
    act(() => launchers[0]?.focus());
    fireEvent.keyDown(launchers[0] as HTMLElement, { key: "ArrowLeft" });
    expect(launchers.at(-1)).toHaveFocus();
    fireEvent.keyDown(launchers.at(-1) as HTMLElement, { key: "ArrowRight" });
    expect(launchers[0]).toHaveFocus();
  });

  it.each(["split", "compact"] as const)(
    "Should show the Browser tabs, sound and pending sign-in in %s",
    presentation => {
      setDockState({ ...desktopState(), presentation });
      renderDock(
        <DesktopDock
          badges={{ browser: 3, browserLogins: 1, browserAudible: true }}
          onNewSession={vi.fn()}
          onOpenSettings={vi.fn()}
          contextMenusEnabled
        />
      );
      const browser = screen.getByRole("button", {
        name: "Browser · 3 tabs · Plays sound · Sign-in required",
      });
      expect(browser).toHaveTextContent("1");
      fireEvent.click(browser);
      expect(openDesktopBrowser).toHaveBeenCalledExactlyOnceWith();
    }
  );

  it.each(["split", "compact"] as const)(
    "Should keep the live count off the %s badge",
    presentation => {
      setDockState({ ...desktopState(), presentation });
      renderDock(
        <DesktopDock
          badges={{ browser: 3, browserLogins: 0 }}
          onNewSession={vi.fn()}
          onOpenSettings={vi.fn()}
          contextMenusEnabled
        />
      );
      expect(
        screen
          .getByRole("button", { name: "Browser · 3 tabs" })
          .querySelector('[data-slot="os-dock-badge"]')
      ).toBeNull();
    }
  );

  // Invariant (terminal-ux S3): Terminal is marked by its open windows like every other app. What
  // waits inside a terminal is the badge's to say, so a question never lights the mark.
  it("Should mark Terminal from its open windows and keep its badge apart", () => {
    const open = windowFixture("window:terminal", "terminal");
    setDockState(desktopState());
    const { result, rerender } = renderHook(() =>
      useDesktopDock({ terminal: 2 }, { onNewSession: vi.fn() })
    );
    const terminal = () => result.current.entries.find(entry => entry.id === "terminal");
    expect(terminal()).toMatchObject({ running: false, active: false, badge: 2 });

    setDockState(desktopState({ [open.id]: open }, null, [open.id]));
    rerender();
    expect(terminal()).toMatchObject({ running: true, active: false, badge: 2 });

    setDockState(desktopState({ [open.id]: open }, open.id, [open.id]));
    rerender();
    expect(terminal()).toMatchObject({ running: true, active: true, badge: 2 });
  });

  it("Should open the Terminal launcher instead of a window only while no Terminal window exists", () => {
    const onOpenTerminalLauncher = vi.fn();
    setDockState(desktopState());
    const { result } = renderHook(() =>
      useDesktopDock({}, { onNewSession: vi.fn(), onOpenTerminalLauncher })
    );

    act(() => result.current.handleSelect("terminal"));
    expect(onOpenTerminalLauncher).toHaveBeenCalledTimes(1);
    expect(dockShell.coordinator.userOpen).not.toHaveBeenCalled();

    const open = windowFixture("window:terminal", "terminal");
    setDockState(desktopState({ [open.id]: open }, null, [open.id]));
    act(() => result.current.handleSelect("terminal"));
    expect(onOpenTerminalLauncher).toHaveBeenCalledTimes(1);
    expect(dockShell.coordinator.userActivateWindow).toHaveBeenCalledWith(open.id);
  });

  // Invariant (#1606): in a single project the Terminal item opens the launcher only while the
  // project has a ready worktree of the acting profile, and the launcher offers that project's
  // root and worktrees only. A project without one keeps opening a terminal directly.
  it("Should open the Terminal launcher in a project only while it has a ready worktree", () => {
    const previous = catalogInputs.workspace;
    onTestFinished(() => {
      catalogInputs.workspace = previous;
      catalogInputs.worktrees = [];
      catalogInputs.worktreesLoading = false;
    });
    const atlas = { id: "ws-atlas", name: "atlas" };
    catalogInputs.workspace = {
      ...catalogInputs.workspace,
      dataScope: { kind: "project", workspaceId: atlas.id },
      workspaces: [atlas, { id: "ws-beacon", name: "beacon" }],
    } as typeof catalogInputs.workspace;
    const worktree = {
      id: "wt-feature",
      workspace_id: atlas.id,
      name: "feature-login",
      branch: "feat/login",
      state: "ready",
      profile_name: "default",
    };
    catalogInputs.worktrees = [
      { ...worktree, id: "wt-pending", state: "creating" },
      { ...worktree, id: "wt-personal", profile_name: "personal" },
    ];
    // The first worktree read is still in flight: the launcher opens and fills in as rows arrive.
    catalogInputs.worktreesLoading = true;
    const { result, rerender } = renderHook(() => ({
      entry: useTerminalLauncherEntry(),
      destinations: useTerminalProjectDestinations(atlas.id).destinations,
    }));
    expect(result.current.entry.onOpen).toBeDefined();

    catalogInputs.worktreesLoading = false;
    rerender();
    expect(result.current.entry.onOpen).toBeUndefined();

    catalogInputs.worktrees = [...catalogInputs.worktrees, worktree];
    rerender();
    expect(result.current.destinations.map(destination => destination.value)).toEqual([
      atlas.id,
      `${atlas.id}/${worktree.id}`,
    ]);
    act(() => result.current.entry.onOpen?.());
    expect(result.current.entry.open).toBe(true);

    // The worktree goes away while the launcher is open: it stays open, so the click is not lost.
    catalogInputs.worktrees = [];
    rerender();
    expect(result.current.entry.onOpen).toBeUndefined();
    expect(result.current.entry.open).toBe(true);
  });

  it("Should report each explicit launch destination from an open app menu (UT-083)", async () => {
    const user = userEvent.setup();
    const onLaunch = vi.fn();
    render(
      <OsDockAppMenu appId="loops" onLaunch={onLaunch}>
        <button type="button">Loops</button>
      </OsDockAppMenu>
    );

    for (const [label, placement] of [
      ["Open in new tab", "tab"],
      ["Open in split", "split"],
      ["Open in new desktop", "desktop"],
    ] as const) {
      fireEvent.contextMenu(screen.getByRole("button", { name: "Loops" }));
      await user.click(await screen.findByText(label));
      expect(onLaunch).toHaveBeenLastCalledWith(placement);
    }
    fireEvent.contextMenu(screen.getByRole("button", { name: "Loops" }));
    expect(await screen.findByTestId("os-dock-app-menu-loops-split")).toHaveTextContent("⌥ click");
    expect(screen.getByTestId("os-dock-app-menu-loops-desktop")).toHaveTextContent("⇧ click");
  });

  it("Should open each explicit destination as a new instance of the launcher (UT-083)", async () => {
    const focused = windowFixture("window:dashboard", "dashboard");
    setDockState(desktopState({ [focused.id]: focused }, focused.id, [focused.id]));
    dockShell.manager.createDesktop.mockReturnValue({
      accepted: true,
      completion: Promise.resolve(true),
    });
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));

    act(() => result.current.handleLaunch("loops", "tab"));
    expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith({
      app: "loops",
      forceNewInstance: true,
      afterWindowId: focused.id,
    });
    act(() => result.current.handleLaunch("loops", "split"));
    expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith({
      app: "loops",
      forceNewInstance: true,
      placement: "split",
    });

    act(() => result.current.handleLaunch("loops", "desktop"));
    await waitFor(() =>
      expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith({
        app: "loops",
        forceNewInstance: true,
        desktopId: expect.stringMatching(/^desktop-[0-9a-f]{32}$/),
      })
    );
    const desktopId = dockShell.manager.createDesktop.mock.calls[0]?.[0];
    expect(dockShell.manager.switchDesktop).toHaveBeenCalledExactlyOnceWith(desktopId);
    expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith(
      expect.objectContaining({ desktopId })
    );
  });

  it("Should say so and open nothing when the new desktop is refused", async () => {
    setDockState(desktopState());
    dockShell.manager.createDesktop.mockReturnValue({
      accepted: true,
      completion: Promise.resolve(false),
    });
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));

    act(() => result.current.handleLaunch("loops", "desktop"));

    await waitFor(() =>
      expect(notifyUser).toHaveBeenCalledExactlyOnceWith({
        message: "Couldn't create a new desktop. Try again.",
        tone: "error",
      })
    );
    expect(dockShell.manager.switchDesktop).not.toHaveBeenCalled();
    expect(dockShell.coordinator.userOpen).not.toHaveBeenCalled();
  });

  it("Should return to the previous desktop and drop the new one when its open fails", async () => {
    setDockState(desktopState());
    const previousDesktopId = dockShell.manager.getState().activeDesktopId;
    dockShell.manager.createDesktop.mockReturnValue({
      accepted: true,
      completion: Promise.resolve(true),
    });
    dockShell.coordinator.userOpen.mockResolvedValue(null);
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));

    act(() => result.current.handleLaunch("loops", "desktop"));

    await waitFor(() =>
      expect(notifyUser).toHaveBeenCalledExactlyOnceWith({
        message: "Couldn't open it on a new desktop. Try again.",
        tone: "error",
      })
    );
    const desktopId = dockShell.manager.createDesktop.mock.calls[0]?.[0];
    expect(dockShell.manager.switchDesktop.mock.calls).toEqual([[desktopId], [previousDesktopId]]);
    expect(dockShell.manager.deleteDesktop).toHaveBeenCalledExactlyOnceWith(desktopId, null);
  });

  it("Should split on ⌥-click and open a new desktop on ⇧-click, including Sessions", async () => {
    const task = windowFixture("window:loops", "loops");
    setDockState(desktopState({ [task.id]: task }, task.id, [task.id]));
    launchCatalog.sessions = [catalogSession("session:latest", "2026-07-31T00:00:00Z")];
    dockShell.manager.createDesktop.mockReturnValue({
      accepted: true,
      completion: Promise.resolve(true),
    });
    const { result } = renderHook(() => useDesktopDock({}, { onNewSession: vi.fn() }));

    act(() => result.current.handleSelect("loops", { altKey: true, shiftKey: false }));
    expect(dockShell.coordinator.userActivateWindow).not.toHaveBeenCalled();
    expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith({
      app: "loops",
      forceNewInstance: true,
      placement: "split",
    });

    act(() => result.current.handleSelect("session", { altKey: true, shiftKey: false }));
    expect(jumpToSession).not.toHaveBeenCalled();
    expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith({
      app: "session",
      forceNewInstance: true,
      placement: "split",
    });

    act(() => result.current.handleSelect("session", { altKey: true, shiftKey: true }));
    await waitFor(() =>
      expect(dockShell.coordinator.userOpen).toHaveBeenLastCalledWith({
        app: "session",
        forceNewInstance: true,
        desktopId: expect.stringMatching(/^desktop-/),
      })
    );

    // A plain click on the focused app keeps its window: the dock has no minimize (US-018.AC-1).
    act(() => result.current.handleSelect("loops"));
    expect(dockShell.coordinator.userActivateWindow).toHaveBeenCalledExactlyOnceWith(task.id);
  });

  it("Should report pointer modifiers but treat keyboard activation as a plain click", () => {
    const onSelect = vi.fn();
    renderDock(
      <OsDock items={[{ id: "loops", name: "Loops", icon: "loops" }]} onSelect={onSelect} />
    );
    const loops = screen.getByRole("button", { name: "Loops" });

    fireEvent.click(loops, { detail: 1, altKey: true });
    expect(onSelect).toHaveBeenLastCalledWith("loops", { altKey: true, shiftKey: false });
    fireEvent.click(loops, { detail: 0, shiftKey: true });
    expect(onSelect).toHaveBeenLastCalledWith("loops", undefined);
  });

  it("Should expose Go to tab only while the launcher has an instance (UT-084)", async () => {
    const user = userEvent.setup();
    const task = windowFixture("window:loops", "loops");
    setDockState(desktopState({ [task.id]: task }, null, [task.id]));
    const view = render(
      <OsDockAppMenu appId="loops" onLaunch={vi.fn()}>
        <button type="button">Loops</button>
      </OsDockAppMenu>
    );

    fireEvent.contextMenu(screen.getByRole("button", { name: "Loops" }));
    expect(await screen.findByText("Open in new tab")).not.toHaveAttribute("data-disabled");
    await user.click(screen.getByText("Go to tab"));
    expect(dockShell.coordinator.userActivateWindow).toHaveBeenCalledWith(task.id);

    setDockState(desktopState());
    view.rerender(
      <OsDockAppMenu appId="loops" onLaunch={vi.fn()}>
        <button type="button">Loops</button>
      </OsDockAppMenu>
    );
    fireEvent.contextMenu(screen.getByRole("button", { name: "Loops" }));
    await screen.findByText("Open in new tab");
    expect(screen.queryByText("Go to tab")).not.toBeInTheDocument();
  });

  it("Should close an open destination menu and keep it unavailable while an overlay is active (UT-085)", async () => {
    // "Open in new window" opened a floating window, which tabs retire; any destination item proves the menu.
    const task = windowFixture("window:loops", "loops");
    setDockState(desktopState({ [task.id]: task }, task.id, [task.id]));
    const view = renderDock(
      <DesktopDock
        badges={{}}
        onNewSession={vi.fn()}
        onOpenSettings={vi.fn()}
        contextMenusEnabled
      />
    );
    const taskButton = screen.getByRole("button", { name: "Loops" });
    fireEvent.contextMenu(taskButton);
    await screen.findByText("Open in new desktop");

    view.rerender(
      <TooltipProvider delay={0}>
        <DesktopDock
          badges={{}}
          onNewSession={vi.fn()}
          onOpenSettings={vi.fn()}
          contextMenusEnabled={false}
        />
      </TooltipProvider>
    );

    await waitFor(() => expect(screen.queryByText("Open in new desktop")).not.toBeInTheDocument());
    fireEvent.contextMenu(screen.getByRole("button", { name: "Loops" }));
    expect(screen.queryByText("Open in new desktop")).not.toBeInTheDocument();
  });

  it("Should open the destination menu with the keyboard and select its focused item (UT-086)", async () => {
    const user = userEvent.setup();
    const task = windowFixture("window:loops", "loops");
    const focused = windowFixture("window:dashboard", "dashboard");
    setDockState(
      desktopState({ [task.id]: task, [focused.id]: focused }, focused.id, [task.id, focused.id])
    );
    const onLaunch = vi.fn();
    render(
      <OsDockAppMenu appId="loops" onLaunch={onLaunch}>
        <button type="button">Loops</button>
      </OsDockAppMenu>
    );

    const trigger = screen.getByRole("button", { name: "Loops" });
    vi.spyOn(trigger, "getBoundingClientRect").mockReturnValue({
      left: 100,
      top: 40,
      right: 148,
      bottom: 88,
      width: 48,
      height: 48,
      x: 100,
      y: 40,
      toJSON: () => ({}),
    });
    const menuTrigger = trigger.closest("[data-slot=context-menu-trigger]");
    if (menuTrigger === null) throw new Error("Expected context-menu trigger wrapper");
    const contextMenuEvents = vi.fn();
    menuTrigger.addEventListener("contextmenu", contextMenuEvents);
    trigger.focus();
    await user.keyboard("{Shift>}{F10}{/Shift}");
    // "Open in new window" opened a floating window, which tabs retire.
    await screen.findByText("Open in new desktop");
    const keyboardMenuEvent = contextMenuEvents.mock.calls.at(-1)?.[0] as MouseEvent | undefined;
    expect(keyboardMenuEvent?.clientX).toBe(124);
    expect(keyboardMenuEvent?.clientY).toBe(64);
    await waitFor(() => expect(screen.getByRole("menu")).toHaveFocus());
    await user.keyboard("{ArrowDown}");
    await waitFor(() =>
      expect(screen.getByRole("menuitem", { name: "Open in new tab" })).toHaveFocus()
    );
    await user.keyboard("{Enter}");

    expect(onLaunch).toHaveBeenCalledExactlyOnceWith("tab");
  });

  it("Should expose no retired minimize, zoom, float, or corner-tile controls in the dock or app menu [US-018]", async () => {
    const retired =
      /minimi[sz]e|zoom|float|top[- ]left|top[- ]right|bottom[- ]left|bottom[- ]right/i;
    const loops = windowFixture("window:loops", "loops");
    setDockState(desktopState({ [loops.id]: loops }, loops.id, [loops.id]));
    const { unmount } = renderDock(
      <OsDock
        items={[
          { id: "dashboard", name: "Home", icon: "dashboard" },
          { id: "loops", name: "Loops", icon: "loops" },
          { id: "agents", name: "Agents", icon: "agents" },
        ]}
        onSelect={vi.fn()}
      />
    );
    expect(screen.queryByRole("button", { name: retired })).toBeNull();
    unmount();

    render(
      <OsDockAppMenu appId="loops" onLaunch={vi.fn()}>
        <button type="button">Loops</button>
      </OsDockAppMenu>
    );
    fireEvent.contextMenu(screen.getByRole("button", { name: "Loops" }));
    const menu = await screen.findByTestId("os-dock-app-menu-loops");
    expect(menu).not.toHaveTextContent(retired);
  });
});
