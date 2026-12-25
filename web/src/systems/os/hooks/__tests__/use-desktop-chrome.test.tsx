// Suite: desktop chrome boot
// Invariant: useDesktopChrome owns OsShellHandle and mounts without OsShellContext;
// the first restore holds client commands until chrome can mount, without blocking
// setup or remounting an open desk after a slow read, failure or switch;
// the settings read that names this client waits for its registration and reads no
// workspace overlay on a reserved partition (`global`, `user`); per-window
// sessions-rail state and worktree picks are pruned only against a snapshot fresh
// since mount, never the cached window list a returning destination starts from;
// an explicit switch into one profile closes, once each of its desks is live, exactly the
// session, terminal, pinned agent and automation windows another profile owns, finishing a
// desk's interrupted or partly unread sweep and stopping on a rolled-back switch (#1184, #1194);
// a re-registration refocuses the window this page had focused until that applies, the window is
// gone or focus moved elsewhere meanwhile, retrying a refused focus on the next revision (#1655);
// an agent's request to show a page acts only beside a session in view, never on the route that
// other clients share, on the keyboard, or on a page the operator controls (UT-022);
// the desktop app's request for a page gives a page the operator opens a window to attach to, and
// never focuses a window, changes a route, or moves anything for a page that returns (UT-021).
// Boundary IN: chrome hook projection reads and provider ownership.
// Boundary OUT: window-manager stream, client registration, and rendered DesktopShell.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createAtom } from "@xstate/store";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const queryOptionsSeen = vi.hoisted(() => [] as Array<{ queryKey: unknown; enabled?: unknown }>);
const registration = vi.hoisted(() => ({ status: "idle" as string }));
const pruneSessionSidebarScopes = vi.hoisted(() => vi.fn());
const pruneWorktreeScopes = vi.hoisted(() => vi.fn());
const profileScope = vi.hoisted(() => ({
  aggregate: false,
  ownerId: "p_yankee",
}));
const sessionOwners = vi.hoisted(() => new Map<string, string>());
// Terminals by the catalog selector they are listed in ("@all" for the aggregate read).
const terminalOwners = vi.hoisted(
  () => new Map<string, Array<{ id: string; profile_id: string }>>()
);
// Agent definitions by `<profile>/<name>`: a pinned window's owner read finds it there.
const agentDefinitions = vi.hoisted(() => new Set<string>());
const automationOwners = vi.hoisted(() => new Map<string, string>());
// Sessions whose owner read fails without the session being gone (a dropped request, say).
const unreadableSessions = vi.hoisted(() => new Set<string>());

vi.mock("@tanstack/react-router", () => ({
  useRouter: () => ({
    options: { stringifySearch: () => "" },
    history: { replace: vi.fn(), push: vi.fn(), subscribe: () => () => undefined },
    subscribe: () => () => undefined,
  }),
}));

vi.mock("@tanstack/react-query", async importOriginal => {
  const actual = await importOriginal<typeof import("@tanstack/react-query")>();
  return {
    ...actual,
    useQuery: (options: { queryKey: unknown; enabled?: unknown }) => {
      queryOptionsSeen.push(options);
      return { data: undefined };
    },
  };
});

vi.mock("@/systems/workspace", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/workspace")>();
  return {
    ...actual,
    useBreadthMode: () => "focused",
    pruneWorktreeScopes,
  };
});

vi.mock("@/systems/session", async importOriginal => {
  const { SessionNotFoundError } = await importOriginal<typeof import("@/systems/session")>();
  return {
    SessionNotFoundError,
    useSession: () => ({ data: undefined }),
    pruneSessionSidebarScopes,
    sessionAcrossProfilesOptions: (sessionId: string) => ({
      queryKey: ["session-owner", sessionId],
      queryFn: () => {
        if (unreadableSessions.has(sessionId)) throw new Error("daemon unreachable");
        const owner = sessionOwners.get(sessionId);
        if (owner === undefined) throw new SessionNotFoundError(sessionId);
        return { profile_id: owner, profile_name: owner, profile_color: "#000000" };
      },
    }),
  };
});

vi.mock("@/systems/terminal", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/terminal")>();
  return {
    ...actual,
    terminalAggregateQuery: () => ({
      queryKey: ["terminals", "@all"],
      queryFn: () => terminalOwners.get("@all") ?? [],
    }),
    terminalCatalogQuery: (scope: { key: { workspaceId: string } }) => ({
      queryKey: ["terminals", scope.key.workspaceId],
      queryFn: () => terminalOwners.get(scope.key.workspaceId) ?? [],
    }),
  };
});

vi.mock("@/systems/agent", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/agent")>();
  return {
    ...actual,
    agentDetailOptions: (name: string, _workspace: string | null, profile: string) => ({
      queryKey: ["agent", profile, name],
      queryFn: () => {
        if (!agentDefinitions.has(`${profile}/${name}`)) {
          throw new actual.AgentApiError(`Agent not found: ${name}`, 404);
        }
        return { name };
      },
    }),
  };
});

vi.mock("@/systems/automation", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/automation")>();
  const read = (id: string) => {
    const owner = automationOwners.get(id);
    if (owner === undefined) throw new actual.AutomationApiError("Automation not found", 404);
    return { id, profile_id: owner };
  };
  return {
    ...actual,
    automationJobDetailOptions: (id: string, scope: unknown) => ({
      queryKey: ["job", id, scope],
      queryFn: () => read(id),
    }),
    automationTriggerDetailOptions: (id: string, scope: unknown) => ({
      queryKey: ["trigger", id, scope],
      queryFn: () => read(id),
    }),
  };
});

vi.mock("@/systems/profiles", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/profiles")>();
  return {
    ...actual,
    useProfileReadScope: () => ({
      view: profileScope.aggregate ? { kind: "aggregate" } : { kind: "profile", profile: "yankee" },
      aggregate: profileScope.aggregate,
      destination: "yankee",
      destinationOwner: profileScope.aggregate ? null : { id: profileScope.ownerId },
    }),
  };
});

const catalogSources = vi.hoisted(() => [] as EventTarget[]);
vi.mock("@/lib/ticketed-event-source", async importOriginal => ({
  ...(await importOriginal<typeof import("@/lib/ticketed-event-source")>()),
  createStreamEventSource: () => {
    const source = Object.assign(new EventTarget(), { close: () => undefined });
    catalogSources.push(source);
    return source;
  },
}));

vi.mock("../use-window-manager-client", () => ({
  useWindowManagerClient: () => ({
    clientId: "client:test",
    registrationEpoch: 0,
    client: null,
    status: registration.status,
    error: null,
    reregister: vi.fn(),
  }),
}));

vi.mock("../use-window-manager-stream", () => ({
  useWindowManagerStream: vi.fn(),
}));

// A pass-through spy: the chrome cases see the call, the sweep cases still run the real hook.
vi.mock("../use-profile-switch-window-sweep", async importOriginal => {
  const actual = await importOriginal<typeof import("../use-profile-switch-window-sweep")>();
  return { useProfileSwitchWindowSweep: vi.fn(actual.useProfileSwitchWindowSweep) };
});

vi.mock("../use-global-shortcut-reconciliation", () => ({
  useGlobalShortcutReconciliation: () => ({ registrations: [] }),
}));

import {
  failProfileSwitch,
  resetProfileViews,
  setProfileView,
  settleProfileSwitch,
} from "@/systems/profiles/stores/profile-view-store";

// The hook under test loads first. Behind another module of its cycle, it binds to the real
// session system instead of the mock above.
import { useDesktopChrome } from "../use-desktop-chrome";
import {
  browserApi,
  browserKeys,
  browserQueries,
  browserTabKey,
  browserTabViewStore,
} from "@/systems/browser";
import { browserTabFixture } from "@/systems/browser/mocks/browser-wire-fixtures";
import type { OsShellHandle } from "../../contexts/os-shell-context";
import type { OsDesktopRuntimeStore, OsWindow } from "../../lib/os-types";
import type { WindowManagerSnapshot } from "../../lib/window-manager-types";
import { browserWindowsStore } from "../../stores/browser-windows-store";
import { useBrowserReveals } from "../use-browser-reveals";
import { useBrowserTabOpens } from "../use-browser-tab-opens";
import { useWindowManagerStream } from "../use-window-manager-stream";
import { useProfileSwitchWindowSweep } from "../use-profile-switch-window-sweep";
import {
  useRestoredClientFocus,
  type RestoredClientFocusInput,
} from "../use-restored-client-focus";
import { useWindowScopePruning } from "../use-window-scope-pruning";
import { createDeferred } from "@/test/event-recorder";

function wrapper(
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

function settingsReads() {
  return queryOptionsSeen.filter(
    options => Array.isArray(options.queryKey) && options.queryKey.includes("client:test")
  );
}

describe("useDesktopChrome", () => {
  beforeEach(() => {
    queryOptionsSeen.length = 0;
    registration.status = "idle";
  });

  it("Should mount without an OsShellContext provider", () => {
    const { result } = renderHook(() => useDesktopChrome(null), { wrapper: wrapper() });

    expect(result.current.shell.manager).toBeDefined();
    expect(result.current.shell.projection).toBeDefined();
    expect(result.current.client).toBeNull();
  });

  afterEach(() => vi.useRealTimers());

  it("Should accept client commands only once the first desk can render", () => {
    vi.useFakeTimers();
    registration.status = "registered";
    const { result, rerender } = renderHook((id: string) => useDesktopChrome(id), {
      wrapper: wrapper(),
      initialProps: "workspace:one",
    });

    expect(result.current.restoring).toBe(true);
    expect(settingsReads().at(-1)?.enabled).toBe(true);
    expect(useWindowManagerStream).toHaveBeenLastCalledWith(
      expect.objectContaining({ enabled: false })
    );
    act(() => result.current.shell.manager.setLoadError(new Error("unavailable")));
    expect(result.current.restoring).toBe(false);
    expect(useWindowManagerStream).toHaveBeenLastCalledWith(
      expect.objectContaining({ enabled: true })
    );

    act(() => result.current.shell.manager.setLoadError(null));
    rerender("workspace:two");
    expect(result.current.restoring).toBe(false);
  });

  it("Should expose the controls when the initial layout stalls", () => {
    vi.useFakeTimers();
    registration.status = "registered";
    const { result } = renderHook(() => useDesktopChrome("global"), { wrapper: wrapper() });
    expect(result.current.restoring).toBe(true);
    void act(() => vi.advanceTimersByTime(200));
    expect(result.current.restoring).toBe(false);
    expect(useWindowManagerStream).toHaveBeenLastCalledWith(
      expect.objectContaining({ enabled: true })
    );
  });

  it("Should present the desktop during setup without a layout", () => {
    const { result, rerender } = renderHook(
      (firstRun: boolean) => useDesktopChrome("global", null, firstRun),
      {
        wrapper: wrapper(),
        initialProps: true,
      }
    );
    expect(result.current.restoring).toBe(false);
    rerender(false);
    expect(result.current.restoring).toBe(false);
  });

  it("Should hold the client-scoped settings read until the client is registered", () => {
    const { rerender } = renderHook(() => useDesktopChrome("workspace:one"), {
      wrapper: wrapper(),
    });
    expect(settingsReads().length).toBeGreaterThan(0);
    expect(settingsReads().every(options => options.enabled === false)).toBe(true);

    registration.status = "registered";
    queryOptionsSeen.length = 0;
    rerender();
    expect(settingsReads().at(-1)?.enabled).toBe(true);
  });

  it("Should sweep the desk it presents with its own shell", () => {
    const { result } = renderHook(() => useDesktopChrome("ws_a"), { wrapper: wrapper() });

    expect(useProfileSwitchWindowSweep).toHaveBeenLastCalledWith(result.current.shell, "ws_a");
  });

  it("Should hand the All projects partition to the terminal close guard", async () => {
    // #1712: the desktop controller names no terminal workspace under All projects;
    // the guard must still know it is the aggregate, or unbound windows are trapped.
    // Imported here so the module graph loads in the order the mocks above expect.
    const { TerminalWindowClose } = await import("../../lib/terminal-window-close");
    const guard = vi.spyOn(TerminalWindowClose.prototype, "guard");
    renderHook(() => useDesktopChrome("global", null), { wrapper: wrapper() });

    expect(guard).toHaveBeenLastCalledWith("global", expect.anything());
    guard.mockRestore();
  });

  it("Should read no workspace overlay on the User partition", () => {
    renderHook(() => useDesktopChrome("user"), { wrapper: wrapper() });

    expect(settingsReads().length).toBeGreaterThan(0);
    expect(
      settingsReads().every(options => !(options.queryKey as unknown[]).includes("user"))
    ).toBe(true);
  });
});

describe("useWindowScopePruning", () => {
  beforeEach(() => {
    pruneSessionSidebarScopes.mockClear();
    pruneWorktreeScopes.mockClear();
  });

  it("Should wait for a fresh snapshot before pruning against the cached window list", () => {
    const snapshot = {
      workspaceId: "ws_a",
      windows: { win_one: {}, win_two: {} },
    } as unknown as WindowManagerSnapshot;
    const { rerender } = renderHook(
      ({ fresh }) =>
        useWindowScopePruning("default", { data: snapshot, isFetchedAfterMount: fresh }),
      { initialProps: { fresh: false } }
    );
    expect(pruneSessionSidebarScopes).not.toHaveBeenCalled();
    expect(pruneWorktreeScopes).not.toHaveBeenCalled();

    rerender({ fresh: true });
    expect(pruneSessionSidebarScopes).toHaveBeenCalledExactlyOnceWith("ws_a\u0000default", [
      "win_one",
      "win_two",
    ]);
    expect(pruneWorktreeScopes).toHaveBeenCalledExactlyOnceWith("ws_a\u0000default", [
      "win_one",
      "win_two",
    ]);
  });
});

describe("useProfileSwitchWindowSweep", () => {
  afterEach(() => vi.useRealTimers());
  beforeEach(() => {
    profileScope.aggregate = false;
    profileScope.ownerId = "p_yankee";
    sessionOwners.clear();
    terminalOwners.clear();
    agentDefinitions.clear();
    automationOwners.clear();
    unreadableSessions.clear();
    resetProfileViews();
  });

  function deskWindow(
    id: string,
    pathname: string,
    app = "session",
    search: Record<string, unknown> = {}
  ): OsWindow {
    return { id, app, route: { pathname, search } } as unknown as OsWindow;
  }

  function fakeShell(
    live: boolean,
    duringFirstClose?: () => void,
    refuseFirst = false,
    desk?: Record<string, OsWindow>
  ) {
    let windows: Record<string, OsWindow> = desk ?? {
      w_own: deskWindow("w_own", "/agents/builder/sessions/s_own"),
      w_xray: deskWindow("w_xray", "/agents/builder/sessions/s_xray"),
      w_zulu: deskWindow("w_zulu", "/agents/builder/sessions/s_zulu"),
      w_gone: deskWindow("w_gone", "/agents/builder/sessions/s_gone"),
      // A malformed escape the route parser throws on; it must not abort the sweep.
      w_bad: deskWindow("w_bad", "/agents/builder/sessions/%E0%A4%A"),
      w_loops: deskWindow("w_loops", "/loops"),
    };
    const state = (isLive: boolean) =>
      ({
        hydration: isLive ? "live" : "pending",
        client: isLive ? {} : null,
        connectionStatus: isLive ? "connected" : "connecting",
        windows,
      }) as unknown as OsDesktopRuntimeStore;
    const projection = createAtom(state(live));
    // Like the runtime's close guard: one close at a time, the rest refused while it is pending.
    let pending = false;
    const closed: string[] = [];
    let refused = !refuseFirst;
    const userClose = vi.fn(async (windowId: string, _viewOnly?: boolean) => {
      if (pending) return false;
      if (!refused) {
        // Another surface's close is pending for a while (a terminal confirmation, say): the
        // runtime refuses this one and keeps refusing until that close settles.
        refused = true;
        pending = true;
        setTimeout(() => (pending = false), 300);
        return false;
      }
      pending = true;
      if (closed.length === 0) duringFirstClose?.();
      await Promise.resolve();
      pending = false;
      closed.push(windowId);
      return true;
    });
    const shell = {
      projection,
      manager: { getState: () => projection.get() },
      coordinator: { userClose },
    } as unknown as OsShellHandle;
    return {
      shell,
      userClose,
      closed,
      goLive: () => projection.set(state(true)),
      // Another desk is presented: this one's windows leave the store while it rebinds.
      leave: () => projection.set({ ...state(false), windows: {} }),
      // Another desk is presented live with its own windows.
      present: (next: Record<string, OsWindow>) => {
        windows = next;
        projection.set(state(true));
      },
      showIn: (windowId: string, pathname: string) => {
        windows = { ...windows, [windowId]: deskWindow(windowId, pathname) };
        projection.set(state(true));
      },
    };
  }

  function switchTo(view: Parameters<typeof setProfileView>[0]): number {
    let switchId: number | null = null;
    act(() => {
      switchId = setProfileView(view);
    });
    return switchId ?? 0;
  }

  /** Where the operator already is before the test's switch: a switch that persisted. */
  function startOn(profile: string) {
    settleProfileSwitch(setProfileView({ kind: "profile", profile }) ?? 0);
  }

  /** A query client whose owner reads wait until `release` is called. */
  function heldOwnerReads() {
    let release = () => {};
    const ownersRead = new Promise<void>(resolve => {
      release = resolve;
    });
    const queryClient = new QueryClient();
    const fetchQuery = queryClient.fetchQuery.bind(queryClient);
    vi.spyOn(queryClient, "fetchQuery").mockImplementation(async options => {
      await ownersRead;
      return fetchQuery(options);
    });
    const heldWrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );
    return { queryClient, wrapper: heldWrapper, release };
  }

  it("Should close every session window another profile owns once the switched-to desk is live", async () => {
    sessionOwners.set("s_own", "p_yankee");
    sessionOwners.set("s_xray", "p_xray");
    sessionOwners.set("s_zulu", "p_zulu");
    const { shell, closed, goLive } = fakeShell(false);
    renderHook(() => useProfileSwitchWindowSweep(shell, "ws_a"), { wrapper: wrapper() });

    switchTo({ kind: "profile", profile: "yankee" });
    expect(closed).toEqual([]);

    act(() => goLive());
    await waitFor(() => expect(closed).toEqual(["w_xray", "w_zulu"]));
  });

  it("Should close terminal, pinned agent and automation windows another profile owns [#1194]", async () => {
    terminalOwners.set("ws_a", [
      { id: "t_own", profile_id: "p_yankee" },
      { id: "t_xray", profile_id: "p_xray" },
    ]);
    terminalOwners.set("@user", [{ id: "t_user", profile_id: "p_xray" }]);
    agentDefinitions.add("xray/builder");
    agentDefinitions.add("yankee/builder");
    automationOwners.set("j_xray", "p_xray");
    automationOwners.set("j_own", "p_yankee");
    automationOwners.set("tr_xray", "p_xray");
    const desk = {
      t_own: deskWindow("t_own", "/terminal/t_own", "terminal"),
      t_xray: deskWindow("t_xray", "/terminal/t_xray", "terminal"),
      // A bound window reads its own scope's catalog, not the desk's.
      t_user: deskWindow("t_user", "/terminal/t_user", "terminal", { workspace: "@user" }),
      // Gone from every catalog: the terminal surface owns that, so the window stays.
      t_gone: deskWindow("t_gone", "/terminal/t_gone", "terminal"),
      a_xray: deskWindow("a_xray", "/agents/builder", "agents", { profile: "xray" }),
      a_own: deskWindow("a_own", "/agents/builder", "agents", { profile: "yankee" }),
      // Unpinned: it reads whatever profile the client acts as, so it never leaves.
      a_free: deskWindow("a_free", "/agents/builder", "agents"),
      // Pinned to a definition that is gone: no owner read, so the window stays.
      a_gone: deskWindow("a_gone", "/agents/ghost", "agents", { profile: "xray" }),
      a_catalog: deskWindow("a_catalog", "/agents", "agents"),
      j_xray: deskWindow("j_xray", "/automations/jobs/j_xray", "automations"),
      j_own: deskWindow("j_own", "/automations/jobs/j_own", "automations"),
      tr_xray: deskWindow("tr_xray", "/automations/triggers/tr_xray", "automations"),
      j_list: deskWindow("j_list", "/automations", "automations"),
    };
    const { shell, closed, userClose } = fakeShell(true, undefined, false, desk);
    renderHook(() => useProfileSwitchWindowSweep(shell, "ws_a"), { wrapper: wrapper() });

    switchTo({ kind: "profile", profile: "yankee" });
    await waitFor(() =>
      expect([...closed].sort()).toEqual(["a_xray", "j_xray", "t_user", "t_xray", "tr_xray"])
    );
    // View-only: another profile's terminal leaves this desk but keeps running.
    expect(userClose.mock.calls.every(([, viewOnly]) => viewOnly === true)).toBe(true);
  });

  it("Should sweep each desk of the profile the first time it is live after the switch", async () => {
    sessionOwners.set("s_own", "p_yankee");
    sessionOwners.set("s_xray", "p_xray");
    sessionOwners.set("s_zulu", "p_zulu");
    const fake = fakeShell(true);
    const deskA = fake.shell.manager.getState().windows;
    const { rerender } = renderHook(
      ({ partition }) => useProfileSwitchWindowSweep(fake.shell, partition),
      { wrapper: wrapper(), initialProps: { partition: "ws_a" } }
    );

    switchTo({ kind: "profile", profile: "yankee" });
    await waitFor(() => expect(fake.closed).toEqual(["w_xray", "w_zulu"]));
    // Moving to All projects later presents another desk of the same profile: it is swept too,
    // and only its own foreign window closes.
    act(() =>
      fake.present({
        g_own: deskWindow("g_own", "/agents/builder/sessions/s_own"),
        g_xray: deskWindow("g_xray", "/agents/builder/sessions/s_xray"),
      })
    );
    rerender({ partition: "global" });
    await waitFor(() => expect(fake.closed).toEqual(["w_xray", "w_zulu", "g_xray"]));
    expect(fake.userClose).toHaveBeenCalledTimes(3);
    // Coming back to a desk already swept for this switch does not sweep it again.
    act(() => fake.present(deskA));
    rerender({ partition: "ws_a" });
    await act(async () => {});
    expect(fake.userClose).toHaveBeenCalledTimes(3);
  });

  it("Should sweep a desk again when an owner read failed during its sweep", async () => {
    sessionOwners.set("s_xray", "p_xray");
    sessionOwners.set("s_zulu", "p_zulu");
    unreadableSessions.add("s_zulu");
    const fake = fakeShell(true);
    const deskA = fake.shell.manager.getState().windows;
    const { rerender } = renderHook(
      ({ partition }) => useProfileSwitchWindowSweep(fake.shell, partition),
      { wrapper: wrapper(), initialProps: { partition: "ws_a" } }
    );

    switchTo({ kind: "profile", profile: "yankee" });
    await waitFor(() => expect(fake.closed).toEqual(["w_xray"]));
    // The unread window stays; the desk is not counted as swept, so returning to it looks again.
    unreadableSessions.clear();
    act(() => fake.leave());
    rerender({ partition: "ws_b" });
    rerender({ partition: "ws_a" });
    act(() => fake.present(deskA));
    await waitFor(() => expect(fake.closed).toContain("w_zulu"));
  });

  it("Should retry a close the runtime refused while another close was pending", async () => {
    sessionOwners.set("s_xray", "p_xray");
    const { shell, closed } = fakeShell(true, undefined, true);
    renderHook(() => useProfileSwitchWindowSweep(shell, "ws_a"), { wrapper: wrapper() });

    switchTo({ kind: "profile", profile: "yankee" });
    await waitFor(() => expect(closed).toEqual(["w_xray"]), { timeout: 2000 });
  });

  it("Should back off a close that keeps failing instead of hammering the daemon", async () => {
    sessionOwners.set("s_xray", "p_xray");
    const { shell, userClose } = fakeShell(true);
    vi.useFakeTimers();
    const closeAttempted = createDeferred<void>();
    userClose.mockImplementation(async () => {
      closeAttempted.resolve();
      return false;
    });
    const { unmount } = renderHook(() => useProfileSwitchWindowSweep(shell, "ws_a"), {
      wrapper: wrapper(),
    });

    switchTo({ kind: "profile", profile: "yankee" });
    await act(async () => closeAttempted.promise);
    expect(userClose).toHaveBeenCalled();
    await act(async () => vi.advanceTimersByTimeAsync(1300));
    // Attempts at about 0, 250 and 750 ms; a fixed 250 ms retry would have made six.
    expect(userClose.mock.calls.length).toBeLessThanOrEqual(3);
    unmount();
  });

  it("Should stop retrying a refused close once the shell unmounts", async () => {
    sessionOwners.set("s_xray", "p_xray");
    const { shell, userClose } = fakeShell(true);
    vi.useFakeTimers();
    const closeAttempted = createDeferred<void>();
    userClose.mockImplementation(async () => {
      closeAttempted.resolve();
      return false;
    });
    const { unmount } = renderHook(() => useProfileSwitchWindowSweep(shell, "ws_a"), {
      wrapper: wrapper(),
    });

    switchTo({ kind: "profile", profile: "yankee" });
    await act(async () => closeAttempted.promise);
    expect(userClose).toHaveBeenCalled();
    unmount();
    const attempts = userClose.mock.calls.length;
    await act(async () => vi.advanceTimersByTimeAsync(600));
    expect(userClose).toHaveBeenCalledTimes(attempts);
  });

  it("Should skip a window the operator moved to another session before its close", async () => {
    sessionOwners.set("s_own", "p_yankee");
    sessionOwners.set("s_xray", "p_xray");
    sessionOwners.set("s_zulu", "p_zulu");
    let showIn: (windowId: string, pathname: string) => void = () => {};
    const fake = fakeShell(true, () => showIn("w_zulu", "/agents/builder/sessions/s_own"));
    showIn = fake.showIn;
    renderHook(() => useProfileSwitchWindowSweep(fake.shell, "ws_a"), { wrapper: wrapper() });

    switchTo({ kind: "profile", profile: "yankee" });
    await waitFor(() => expect(fake.closed).toEqual(["w_xray"]));
    await act(async () => {});
    expect(fake.userClose.mock.calls.map(([id]) => id)).not.toContain("w_zulu");
  });

  it("Should leave the desk alone without a switch or when the switch is to All profiles", async () => {
    sessionOwners.set("s_xray", "p_xray");
    const { shell, userClose } = fakeShell(true);
    const { rerender } = renderHook(() => useProfileSwitchWindowSweep(shell, "ws_a"), {
      wrapper: wrapper(),
    });
    rerender();

    profileScope.aggregate = true;
    switchTo({ kind: "aggregate" });
    // Let any owner read the hook might have started settle before asserting nothing closed.
    await act(async () => {});
    expect(userClose).not.toHaveBeenCalled();
  });

  it("Should abandon a sweep when the view changes while the owners are still being read", async () => {
    sessionOwners.set("s_xray", "p_xray");
    const { shell, userClose } = fakeShell(true);
    const held = heldOwnerReads();
    renderHook(() => useProfileSwitchWindowSweep(shell, "ws_a"), { wrapper: held.wrapper });

    switchTo({ kind: "profile", profile: "yankee" });
    await waitFor(() => expect(held.queryClient.fetchQuery).toHaveBeenCalled());
    // Back to All profiles on the same desk: the windows belong on screen again.
    profileScope.aggregate = true;
    switchTo({ kind: "aggregate" });
    await act(async () => held.release());
    expect(userClose).not.toHaveBeenCalled();
  });

  it("Should cancel pending owner reads without sweeping the restored profile after rollback", async () => {
    sessionOwners.set("s_xray", "p_xray");
    startOn("zulu");
    const { shell, userClose } = fakeShell(true);
    const held = heldOwnerReads();
    const { rerender } = renderHook(
      ({ partition }) => useProfileSwitchWindowSweep(shell, partition),
      { wrapper: held.wrapper, initialProps: { partition: "ws_a" } }
    );

    const yankee = switchTo({ kind: "profile", profile: "yankee" });
    await waitFor(() => expect(held.queryClient.fetchQuery).toHaveBeenCalled());
    act(() => failProfileSwitch(yankee));
    await act(async () => held.release());
    expect(userClose).not.toHaveBeenCalled();
    // The same epoch cannot authorize a sweep of another desk after rollback either.
    rerender({ partition: "ws_b" });
    await act(async () => {});
    expect(userClose).not.toHaveBeenCalled();
  });

  it("Should stop closing when a failed switch rolls the view back", async () => {
    sessionOwners.set("s_xray", "p_xray");
    sessionOwners.set("s_zulu", "p_zulu");
    startOn("xray");
    const { shell, userClose } = fakeShell(true);
    vi.useFakeTimers();
    const closeAttempted = createDeferred<void>();
    userClose.mockImplementation(async () => {
      closeAttempted.resolve();
      return false;
    });
    const { unmount } = renderHook(() => useProfileSwitchWindowSweep(shell, "ws_a"), {
      wrapper: wrapper(),
    });

    const yankee = switchTo({ kind: "profile", profile: "yankee" });
    await act(async () => closeAttempted.promise);
    expect(userClose).toHaveBeenCalledWith("w_xray", true);
    // The persist failed: the previous answer comes back under the same switch epoch.
    act(() => failProfileSwitch(yankee));
    const attempts = userClose.mock.calls.length;
    await act(async () => vi.advanceTimersByTimeAsync(600));
    expect(userClose).toHaveBeenCalledTimes(attempts);
    expect(userClose.mock.calls.map(([id]) => id)).not.toContain("w_zulu");
    unmount();
  });

  it("Should resume a desk's interrupted sweep when the operator returns to it", async () => {
    sessionOwners.set("s_xray", "p_xray");
    const { shell, closed, goLive, leave } = fakeShell(true);
    const held = heldOwnerReads();
    const { rerender } = renderHook(
      ({ partition }) => useProfileSwitchWindowSweep(shell, partition),
      { wrapper: held.wrapper, initialProps: { partition: "ws_a" } }
    );

    switchTo({ kind: "profile", profile: "yankee" });
    await waitFor(() => expect(held.queryClient.fetchQuery).toHaveBeenCalled());
    // Another project is presented before the owners are read: its desk is still binding.
    act(() => leave());
    rerender({ partition: "ws_b" });
    await act(async () => held.release());
    expect(closed).toEqual([]);

    rerender({ partition: "ws_a" });
    act(() => goLive());
    await waitFor(() => expect(closed).toEqual(["w_xray"]));
  });
});

describe("useRestoredClientFocus", () => {
  function restoreHarness(focusedId: string | null, windows: string[]) {
    const state = {
      client: {},
      focusedId,
      windows: Object.fromEntries(windows.map(id => [id, { id }])),
    };
    const answers: Array<(applied: boolean) => void> = [];
    const focusWindow = vi.fn(() => ({
      completion: new Promise<boolean>(resolve => answers.push(resolve)),
    }));
    const manager = {
      getState: () => state,
      focusWindow,
    } as unknown as RestoredClientFocusInput["manager"];
    const settle = vi.fn();
    const { rerender } = renderHook(
      ({ revision }) =>
        useRestoredClientFocus({
          manager,
          restoredFocus: "win-w",
          settle,
          snapshotRevision: revision,
          client: state.client,
        }),
      { initialProps: { revision: 1 } }
    );
    return { state, focusWindow, answers, settle, rerender };
  }

  it("Should retry a refused focus on the next snapshot revision until it applies", async () => {
    const harness = restoreHarness("win-default", ["win-default", "win-w"]);
    expect(harness.focusWindow).toHaveBeenCalledWith("win-w", { replaceable: true });

    // One in flight at a time: a revision that lands meanwhile sends nothing.
    harness.rerender({ revision: 2 });
    expect(harness.focusWindow).toHaveBeenCalledOnce();
    await act(async () => harness.answers[0]?.(false));
    expect(harness.settle).not.toHaveBeenCalled();

    harness.rerender({ revision: 3 });
    expect(harness.focusWindow).toHaveBeenCalledTimes(2);
    await act(async () => harness.answers[1]?.(true));
    expect(harness.settle).toHaveBeenCalledWith("win-w");
  });

  it("Should settle without a focus when the window is gone or already focused", () => {
    expect(restoreHarness("win-default", ["win-default"]).settle).toHaveBeenCalledWith("win-w");
    const focused = restoreHarness("win-w", ["win-w"]);
    expect(focused.focusWindow).not.toHaveBeenCalled();
    expect(focused.settle).toHaveBeenCalledWith("win-w");
  });

  it("Should give up once focus moves to another window before the restore applies", async () => {
    const harness = restoreHarness("win-default", ["win-default", "win-w", "win-x"]);
    await act(async () => harness.answers[0]?.(false));

    // The operator focused a window meanwhile: a late restore must not take it back.
    harness.state.focusedId = "win-x";
    harness.rerender({ revision: 2 });
    expect(harness.focusWindow).toHaveBeenCalledOnce();
    expect(harness.settle).toHaveBeenCalledWith("win-w");
  });
});

describe("useBrowserReveals (UT-022)", () => {
  const scope = { workspaceId: "ws_a", profile: "yankee" };
  // This client remembers what it did with a Browser, so each case has its own session.
  let run = 0;
  let home = "";
  let browserWindow: OsWindow;
  let sessionWindow: OsWindow;

  beforeEach(() => {
    vi.stubGlobal("EventSource", EventTarget);
    catalogSources.length = 0;
    run += 1;
    home = `s_reveal_${run}`;
    sessionWindow = {
      id: "w_session",
      app: "session",
      shown: true,
      desktopId: "desk",
      route: { pathname: `/agents/builder/sessions/${home}`, search: {} },
    } as unknown as OsWindow;
    browserWindow = {
      id: `w_browser_${run}`,
      app: "browser",
      shown: true,
      desktopId: "desk",
      route: { pathname: "/browser/brw_shown", search: { session: home } },
    } as unknown as OsWindow;
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    browserTabViewStore.trigger.scopeEvicted();
    document.body.replaceChildren();
  });

  function mount(windows: OsWindow[]) {
    const client = new QueryClient();
    const openInBackground = vi.fn();
    const navigateWindow = vi.fn();
    const state = {
      windows: Object.fromEntries(windows.map(window => [window.id, window])),
      activeDesktopId: "desk",
      client: { workspaceId: "ws_a", focusOrder: windows.map(window => window.id) },
    };
    const shell = {
      manager: { getState: () => state, openInBackground, navigateWindow },
    } as unknown as OsShellHandle;
    renderHook(() => useBrowserReveals(shell, { ...scope, enabled: true }), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    });
    return {
      client,
      openInBackground,
      navigateWindow,
      reveal: (event: Record<string, unknown> = {}) => {
        const data = JSON.stringify({
          workspace_id: "ws_a",
          profile_id: "p_yankee",
          tab_id: "brw_new",
          home_session_id: home,
          turn_age_ms: 5_000,
          expires_in_ms: 10_000,
          ...event,
        });
        act(() => {
          catalogSources.at(-1)?.dispatchEvent(new MessageEvent("browser_reveal", { data }));
        });
      },
      selected: () => browserWindowsStore.getSnapshot().context.selections[browserWindow.id]?.tabId,
      unseen: () =>
        browserTabViewStore.getSnapshot().context.unseen[
          browserTabKey({ computerId: "local" }, "brw_new")
        ] === true,
    };
  }

  function closeBrowser(at: number) {
    browserWindowsStore.trigger.windowsClosed({
      windowIds: [],
      browsers: [`ws_a:session:${home}`],
      at,
    });
  }

  it("Should open the page beside the session without navigating a window", () => {
    // The operator closed this Browser before the turn that asks for it began.
    closeBrowser(Date.now() - 60_000);
    const { reveal, openInBackground, navigateWindow, unseen } = mount([sessionWindow]);
    reveal();
    expect(openInBackground).toHaveBeenCalledExactlyOnceWith({
      app: "browser",
      instanceKey: `ws_a:session:${home}`,
      route: { pathname: "/browser/brw_new", search: { workspace: "ws_a", session: home } },
      desktopId: "desk",
      besideWindowId: "w_session",
    });
    expect(navigateWindow).not.toHaveBeenCalled();
    expect(unseen()).toBe(true);
  });

  it("Should select the page in this client when any client opened the Browser already", () => {
    const { reveal, openInBackground, navigateWindow, selected } = mount([
      sessionWindow,
      browserWindow,
    ]);
    reveal();
    expect(selected()).toBe("brw_new");
    // Every client reads the route, so another one keeps the page it shows.
    expect(navigateWindow).not.toHaveBeenCalled();
    expect(openInBackground).not.toHaveBeenCalled();
    // The page is on screen now. A second request has nothing to tell.
    browserTabViewStore.trigger.scopeEvicted();
    reveal();
    expect(browserTabViewStore.getSnapshot().context.unseen).toEqual({});
  });

  it("Should leave both windows of a split alone when one of them shows the page", () => {
    const beside: OsWindow = {
      ...browserWindow,
      id: `${browserWindow.id}_split`,
      route: { pathname: "/browser/brw_new", search: { session: home } },
    };
    const { reveal, openInBackground, selected, unseen } = mount([
      sessionWindow,
      browserWindow,
      beside,
    ]);
    reveal();
    expect(selected()).toBeUndefined();
    expect(unseen()).toBe(false);
    expect(openInBackground).not.toHaveBeenCalled();
  });

  it.each([
    {
      name: "the session is on another desktop",
      windows: () => [{ ...sessionWindow, desktopId: "other" }],
    },
    {
      name: "the session is behind another tab",
      windows: () => [{ ...sessionWindow, shown: false }],
    },
    { name: "no window shows the session", windows: () => [browserWindow] },
    {
      name: "the request expired",
      windows: () => [sessionWindow],
      event: { expires_in_ms: 0 },
    },
    {
      name: "the page is in the workspace Browser",
      windows: () => [sessionWindow],
      event: { home_session_id: "" },
    },
    {
      name: "the operator closed the Browser in the same turn, before its first request",
      windows: () => [sessionWindow],
      arrange: () => closeBrowser(Date.now() - 1_000),
    },
    {
      name: "an operator controls the page on screen",
      windows: () => [sessionWindow, browserWindow],
      arrange: (client: QueryClient) =>
        client.setQueryData(
          browserKeys.tab(scope, "brw_shown"),
          browserTabFixture({
            tab_id: "brw_shown",
            control: {
              owner: "human:other-client",
              epoch: 2,
              annotating: false,
              devtools: false,
              draining: false,
            },
          })
        ),
    },
    {
      name: "the keyboard is in the Browser",
      windows: () => [sessionWindow, browserWindow],
      arrange: () => {
        const field = document.createElement("input");
        const frame = document.createElement("div");
        frame.dataset.windowId = browserWindow.id;
        frame.append(field);
        document.body.append(frame);
        field.focus();
      },
    },
  ])("Should only mark the page when $name", ({ windows, event, arrange }) => {
    const desk = mount(windows());
    arrange?.(desk.client);
    const focused = document.activeElement;
    desk.reveal(event);
    expect(desk.openInBackground).not.toHaveBeenCalled();
    expect(desk.navigateWindow).not.toHaveBeenCalled();
    expect(desk.selected()).toBeUndefined();
    expect(desk.unseen()).toBe(true);
    expect(document.activeElement).toBe(focused);
  });
});

describe("useBrowserTabOpens (UT-021)", () => {
  // This client remembers what it shows in a window, so each case has its own.
  let run = 0;
  let browserWindow: OsWindow;
  let otherWindow: OsWindow;
  let request: (data: Record<string, unknown>) => void;
  const unsubscribe = vi.fn();
  const opening = {
    ...browserTabFixture({ tab_id: "brw_new", home_session_id: "s_home", state: "attaching" }),
    attach_cause: "open" as const,
  };

  beforeEach(() => {
    run += 1;
    browserWindow = {
      id: `w_open_${run}`,
      app: "browser",
      shown: true,
      desktopId: "desk",
      route: { pathname: "/browser/brw_shown", search: { session: "s_home" } },
    } as unknown as OsWindow;
    otherWindow = {
      ...browserWindow,
      id: `w_other_${run}`,
      route: { pathname: "/browser/brw_other", search: { session: "s_other" } },
    };
    unsubscribe.mockReset();
    vi.stubGlobal("compozyDesktop", {
      browser: {
        on: (_event: string, receive: typeof request) => {
          request = receive;
          return unsubscribe;
        },
      },
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  /** Lets an answer reach the hook, so a case that expects no change proves it. */
  const settle = () => act(() => new Promise<void>(resolve => setTimeout(resolve, 0)));

  function mount(windows: OsWindow[], client?: QueryClient) {
    const openInBackground = vi.fn();
    const state = {
      windows: Object.fromEntries(windows.map(window => [window.id, window])),
      activeDesktopId: "desk",
      client: { workspaceId: "ws_a", focusOrder: windows.map(window => window.id) },
    };
    // A focus, a route change or an operator open has no method here, so it fails the case.
    const shell = {
      manager: { getState: () => state, openInBackground },
      coordinator: {},
    } as unknown as OsShellHandle;
    const { unmount } = renderHook(
      () => useBrowserTabOpens(shell, { profile: "yankee", enabled: true }),
      { wrapper: wrapper(client) }
    );
    return {
      openInBackground,
      unmount,
      receive: () =>
        act(async () => {
          request({ tab_id: "brw_new", workspace_id: "ws_a" });
        }),
      selected: (window: OsWindow) =>
        browserWindowsStore.getSnapshot().context.selections[window.id]?.tabId,
    };
  }

  it("Should select a new page in the window of its Browser before the open ends", async () => {
    const get = vi.spyOn(browserApi, "get").mockResolvedValue(opening);
    const { receive, selected, openInBackground } = mount([otherWindow, browserWindow]);
    await receive();
    await waitFor(() => expect(selected(browserWindow)).toBe("brw_new"));
    expect(get.mock.calls[0]?.[0]).toMatchObject({ workspaceId: "ws_a", profile: "yankee" });
    expect(selected(otherWindow)).toBeUndefined();
    expect(openInBackground).not.toHaveBeenCalled();
  });

  it.each([
    { opener: "brw_shown", kept: "brw_shown", name: "keep the opener that the window shows" },
    { opener: "brw_other", kept: undefined, name: "not keep the opener of another window" },
  ])("Should $name with the new page", async ({ opener, kept }) => {
    vi.spyOn(browserApi, "get").mockResolvedValue({ ...opening, opener_tab_id: opener });
    const { receive, selected } = mount([otherWindow, browserWindow]);
    await receive();
    await waitFor(() => expect(selected(browserWindow)).toBe("brw_new"));
    const { selections } = browserWindowsStore.getSnapshot().context;
    expect(selections[browserWindow.id]?.openerId).toBe(kept);
  });

  it("Should show the new page in the window of a split that shows its opener", async () => {
    const beside: OsWindow = {
      ...browserWindow,
      id: `${browserWindow.id}_split`,
      route: { pathname: "/browser/brw_opener", search: { session: "s_home" } },
    };
    vi.spyOn(browserApi, "get").mockResolvedValue({ ...opening, opener_tab_id: "brw_opener" });
    const { receive, selected } = mount([browserWindow, beside]);
    await receive();
    await waitFor(() => expect(selected(beside)).toBe("brw_new"));
    expect(selected(browserWindow)).toBeUndefined();
  });

  it("Should open the Browser of a new page without activation when no window shows it", async () => {
    vi.spyOn(browserApi, "get").mockResolvedValue(opening);
    const { receive, selected, openInBackground } = mount([otherWindow]);
    await receive();
    await waitFor(() =>
      expect(openInBackground).toHaveBeenCalledExactlyOnceWith({
        app: "browser",
        instanceKey: "ws_a:session:s_home",
        route: { pathname: "/browser/brw_new", search: { workspace: "ws_a", session: "s_home" } },
        desktopId: "desk",
      })
    );
    expect(selected(otherWindow)).toBeUndefined();
  });

  it("Should leave a page that a window shows already to that window", async () => {
    const get = vi.spyOn(browserApi, "get").mockResolvedValue(opening);
    browserWindow = { ...browserWindow, route: { pathname: "/browser/brw_new", search: {} } };
    const { receive, selected, openInBackground } = mount([browserWindow]);
    await receive();
    expect(get).not.toHaveBeenCalled();
    expect(selected(browserWindow)).toBeUndefined();
    expect(openInBackground).not.toHaveBeenCalled();
  });

  it.each([
    { name: "no window shows it", pathname: "/browser/brw_shown" },
    { name: "its window did not mount", pathname: "/browser/brw_new" },
  ])("Should give a page that wakes its view when $name", async ({ pathname }) => {
    const client = new QueryClient();
    const page = browserQueries.tab({ workspaceId: "ws_a", profile: "yankee" }, "brw_new");
    const view = browserTabFixture({ tab_id: "brw_new", state: "attaching" });
    const wake = createDeferred<typeof view>();
    vi.spyOn(browserApi, "get").mockReturnValueOnce(wake.promise).mockResolvedValueOnce(view);
    const read = client.fetchQuery(page);
    browserWindow = { ...browserWindow, route: { pathname, search: {} } };
    const { receive, selected, openInBackground } = mount([browserWindow], client);
    await receive();
    await waitFor(() => expect(client.getQueryData(page.queryKey)?.state).toBe("attaching"));
    expect(selected(browserWindow)).toBeUndefined();
    expect(openInBackground).not.toHaveBeenCalled();
    wake.resolve({ ...view, state: "ready" });
    await read;
    expect(client.getQueryData(page.queryKey)?.state).toBe("ready");
  });

  it.each([
    {
      name: "the page returns after the desktop app connects again",
      answer: () => Promise.resolve({ ...opening, attach_cause: undefined }),
    },
    {
      name: "the page changes to the desktop runtime",
      answer: () => Promise.resolve({ ...opening, attach_cause: undefined, state: "switching" }),
    },
    {
      name: "a late message names a page that is ready",
      answer: () => Promise.resolve({ ...opening, attach_cause: undefined, state: "ready" }),
    },
    { name: "the page is gone", answer: () => Promise.reject(new Error("not found")) },
  ])("Should move nothing when $name", async ({ answer }) => {
    const get = vi.spyOn(browserApi, "get").mockImplementation(answer as typeof browserApi.get);
    const shown = mount([browserWindow]);
    await shown.receive();
    await waitFor(() => expect(get).toHaveBeenCalledOnce());
    await settle();
    expect(shown.selected(browserWindow)).toBeUndefined();
    expect(shown.openInBackground).not.toHaveBeenCalled();
  });

  it("Should ignore an answer that comes after the desk is gone", async () => {
    const answer = createDeferred<typeof opening>();
    vi.spyOn(browserApi, "get").mockReturnValue(answer.promise);
    const { receive, selected, unmount } = mount([browserWindow]);
    await receive();
    unmount();
    expect(unsubscribe).toHaveBeenCalledOnce();
    answer.resolve(opening);
    await settle();
    expect(selected(browserWindow)).toBeUndefined();
  });
});
