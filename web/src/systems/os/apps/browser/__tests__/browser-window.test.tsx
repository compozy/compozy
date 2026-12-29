// The OS controller maps window routes to Browser modes and preserves the window's scope on actions.
import { settingsKeys } from "@/systems/settings";
import {
  sessionScopedDetailOptions,
  takeSessionComposerArrivals,
  type SessionPayload,
} from "@/systems/session";
import * as sessionOwnerApi from "@/systems/session/adapters/session-owner-api";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { themePreferenceStore } from "@/systems/theme";
import { workspaceKeys, windowDataScope } from "@/systems/workspace";
import { toast, Topbar, TopbarSlotProvider, useTopbarSlotValue } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  cleanup,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";
import { createDeferred } from "@/test/event-recorder";

import {
  BrowserApiError,
  BrowserPagePrompts,
  browserApi,
  browserKeys,
  browserQueries,
  useBrowserHomeTabs,
  type BrowserTab,
  type BrowserWindowOptions,
} from "@/systems/browser";
import { useBrowserCloseFailure } from "@/systems/browser/hooks/use-browser-close-failure";
import {
  browserTabFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";
import { CmdPaletteRegistryProvider } from "../../../contexts/cmd-palette-registry-context";
import type { OsWindow } from "../../../lib/os-types";
import { browserWindowCloseMemory } from "../../../lib/browser-window-close-memory";
import { browserWindowCommands } from "../../../lib/browser-window-commands";
import { subscribePaletteCommands } from "../../../lib/raise-palette-command";
import {
  paletteRegistryFixture,
  resolvedPaletteCommand,
} from "../../../mocks/cmd-palette-fixtures";
import { matchBrowserInstance } from "../../../lib/app-catalog";
import { subscribeBrowserTabOpen } from "../../../lib/browser-open-target";
import { useBrowserWindowKeys } from "../hooks/use-browser-window-keys";
import { useReopenClosed } from "../../../hooks/use-reopen-closed";
import { browserWindowsStore } from "../../../stores/browser-windows-store";
import { BrowserWindow } from "../browser-window";

const harness = vi.hoisted(() => ({
  pathname: "/browser",
  open: vi.fn(),
  close: vi.fn(),
  navigate: vi.fn(),
  retarget: vi.fn(),
  userRetarget: vi.fn(),
  activate: vi.fn(),
  focusedId: "browser",
  shown: true,
  windows: {} as Record<string, unknown>,
  reopenWindow: vi.fn(() => ({ accepted: true, completion: Promise.resolve(true) })),
  desktop: "ws_a",
  profile: "work",
  filters: {} as Record<string, string>,
  hasProject: true,
  directProject: false,
  allProjects: false,
  aggregate: false,
  renderTab: false,
  choose: vi.fn(),
  jump: vi.fn(),
  create: vi.fn(),
  catalog: vi.fn(),
  app: vi.fn<(props: BrowserWindowOptions) => null>(() => null),
  tab: { data: undefined as { tab_id: string } | undefined, error: null as Error | null },
}));

vi.mock("@/systems/browser", async importOriginal => {
  const browser = await importOriginal<typeof import("@/systems/browser")>();
  return {
    ...browser,
    BrowserWindowApp: (props: BrowserWindowOptions) => {
      harness.app(props);
      return harness.renderTab ? <browser.BrowserWindowApp {...props} /> : null;
    },
    useBrowserTab: () => harness.tab,
  };
});
vi.mock("@/systems/browser/components/electron-browser-host", () => ({
  ElectronBrowserHost: () => null,
}));
vi.mock("@/systems/workspace", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/workspace")>()),
  useWindowDataWorkspace: () => {
    if (harness.directProject) return windowDataScope("ws_a", undefined);
    if (harness.allProjects) return windowDataScope("global", harness.filters.workspace);
    return harness.hasProject ? { kind: "project", workspaceId: "ws_a" } : null;
  },
  useWindowBindingSearch: () =>
    harness.allProjects || harness.directProject ? harness.filters : { workspace: "ws_a" },
  useActiveWorkspace: () => ({
    focus: { kind: "user" },
    dataScope: harness.allProjects
      ? { kind: "all" }
      : harness.directProject
        ? windowDataScope("ws_a", undefined)
        : undefined,
    pending: false,
    workspaces: [{ id: "ws_a", name: "Checkout" }],
    setActiveWorkspaceId: harness.choose,
  }),
}));
vi.mock("@/systems/session", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session")>()),
  useSessionCreateActions: () => ({ openForAgent: harness.create }),
  useSessionCatalog: (_workspace: unknown, _filters: unknown, enabled: boolean) => {
    harness.catalog(enabled);
    return {
      sessions: enabled
        ? [
            { id: "s1", state: "active", name: "Build", agent_name: "builder" },
            { id: "s2", state: "stopped", name: "Review", agent_name: "reviewer" },
            { id: "s3", state: "stopped", name: "Closed", agent_name: "builder" },
          ]
        : [],
    };
  },
}));
vi.mock("@/systems/profiles", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles")>()),
  useProfileReadScope: () => ({ destination: harness.profile, aggregate: harness.aggregate }),
}));
vi.mock("../../../hooks/use-os-shell", () => ({
  useOsShell: () => ({
    manager: {
      navigateWindow: harness.navigate,
      retargetWindow: harness.retarget,
      getState: () => ({
        windows: harness.windows,
        focusedId: harness.focusedId,
        client: { workspaceId: harness.allProjects ? "global" : harness.desktop },
      }),
      reopenWindow: harness.reopenWindow,
    },
    coordinator: {
      userOpen: harness.open,
      userRetarget: harness.userRetarget,
      userClose: harness.close,
      userActivateWindow: harness.activate,
    },
  }),
}));
vi.mock("../../../hooks/use-attention-jump", () => ({ useAttentionJump: () => harness.jump }));
vi.mock("../../../hooks/use-desktop", () => ({
  useDesktop: (select: (state: unknown) => unknown) =>
    select({
      focusedId: harness.focusedId,
      windows: {
        browser: {
          id: "browser",
          app: "browser",
          shown: harness.shown,
          desktopId: "desk",
          route: {
            pathname: harness.pathname,
            search: { computer: "remote-a", ...harness.filters },
          },
        },
        local: { app: "session", route: { pathname: "/agents/builder/sessions/s1", search: {} } },
        review: {
          app: "session",
          route: { pathname: "/agents/reviewer/sessions/s2", search: { computer: "remote-a" } },
        },
      },
      activeDesktopId: "desk",
      client: {
        workspaceId: harness.allProjects ? "global" : harness.desktop,
        focusOrder: ["browser", "local", "review"],
      },
    }),
}));

const scope = { profile: "work", workspaceId: "ws_a", computerId: "remote-a" };

function cacheSession(
  client: QueryClient,
  id: string,
  workspaceId = scope.workspaceId,
  identity: Partial<SessionPayload> = { name: "Build " + id }
) {
  const detail = sessionScopedDetailOptions(
    id,
    { profile: scope.profile },
    { computerId: scope.computerId }
  );
  client.setQueryData([...detail.queryKey], {
    id,
    workspace_id: workspaceId,
    profile_name: scope.profile,
    ...identity,
  });
}

function WindowToolbar() {
  return useTopbarSlotValue()?.toolbar ?? null;
}

function mount(
  pathname: string,
  client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } })
) {
  harness.pathname = pathname;
  client.setQueryData(settingsKeys.forComputer(scope.computerId).section("general"), {
    config: {
      browser: {
        default_runtime: "desktop",
        default_zoom: 1.25,
        default_appearance: "dark",
        default_viewport: "900x600",
        search_engine: "brave",
      },
    },
  });
  render(
    <QueryClientProvider client={client}>
      <TopbarSlotProvider>
        <WindowToolbar />
        <BrowserWindow windowId="browser" />
      </TopbarSlotProvider>
    </QueryClientProvider>
  );
  return harness.app.mock.calls.at(-1)![0];
}

beforeEach(() => {
  vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture());
});

afterEach(() => {
  harness.hasProject = true;
  harness.directProject = false;
  harness.allProjects = false;
  harness.aggregate = false;
  harness.renderTab = false;
  harness.filters = {};
  harness.windows = {};
  harness.reopenWindow.mockReset();
  harness.focusedId = "browser";
  harness.shown = true;
  harness.desktop = "ws_a";
  harness.profile = "work";
  harness.tab = { data: undefined, error: null };
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

describe("Browser window", () => {
  it("uses the producing session from the same computer, profile and workspace on Start", async () => {
    const client = new QueryClient();
    const list = vi.spyOn(browserApi, "servers");
    cacheSession(client, "dev");
    cacheSession(client, "outside", "ws_b");
    expect(mount("/browser", client).sessions).toEqual([]);
    act(() => {
      client.setQueryData(browserKeys.servers(scope), {
        servers: [
          { session_id: "dev", url: "http://localhost:5173", label: "Vite" },
          { session_id: "dev", url: "http://localhost:5174", label: "Preview" },
          { session_id: "outside", url: "http://localhost:5175", label: "Other" },
        ],
      });
    });
    await waitFor(() =>
      expect(harness.app.mock.calls.at(-1)?.[0].sessions).toEqual([
        { id: "dev", title: "Build dev" },
      ])
    );
    expect(list).not.toHaveBeenCalled();
  });

  it("resolves tab and sign-in titles without loading annotation destinations or fetching the tab twice", async () => {
    const client = new QueryClient();
    const get = vi.spyOn(browserApi, "get");
    const login = vi.spyOn(browserApi, "getLogin");
    cacheSession(client, "driver");
    cacheSession(client, "requester");
    cacheSession(client, "outside", "ws_b");
    const tabKey = browserKeys.tab(scope, page.tab_id);
    const loginKey = browserKeys.login(scope, page.tab_id, "request");
    const control = { ...page.control, owner: "agent:driver", login_req_id: "request" };
    const current = () => harness.app.mock.calls.at(-1)![0];
    mount("/browser/brw_1", client);
    act(() => {
      client.setQueryData(tabKey, { ...page, control });
      client.setQueryData(loginKey, { status: "pending", session_id: "requester" });
    });
    await waitFor(() =>
      expect(current().tabSessions).toEqual([
        { id: "driver", title: "Build driver" },
        { id: "requester", title: "Build requester" },
      ])
    );
    expect(current().sessions).toEqual([]);
    act(() => {
      client.setQueryData(tabKey, { ...page, control: { ...control, owner: "agent:outside" } });
    });
    await waitFor(() =>
      expect(current().tabSessions).toEqual([{ id: "requester", title: "Build requester" }])
    );
    act(() => {
      client.setQueryData(loginKey, { status: "completed", session_id: "requester" });
    });
    await waitFor(() => expect(current().tabSessions).toEqual([]));
    expect(harness.catalog).not.toHaveBeenCalledWith(true);
    expect(get).not.toHaveBeenCalled();
    expect(login).not.toHaveBeenCalled();
  });

  it("shows one name for an untitled session during a call, between calls and in its sign-in request", async () => {
    harness.renderTab = true;
    const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
    vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
    cacheSession(client, "driver", scope.workspaceId, { name: "", agent_name: "reviewer" });
    const tabKey = browserKeys.tab(scope, page.tab_id);
    const control = { ...page.control, owner: "agent:driver" };
    client.setQueryData(tabKey, { ...page, control });
    mount("/browser/brw_1", client);
    await screen.findByText("reviewer uses this page.");
    // The daemon sends the name of the agent only during a call.
    act(() => {
      client.setQueryData(tabKey, {
        ...page,
        control,
        use: { acting: [{ session_id: "driver", label: "reviewer" }] },
      });
    });
    expect(screen.getByText("reviewer uses this page.")).toBeInTheDocument();
    act(() => {
      client.setQueryData(browserKeys.login(scope, page.tab_id, "request"), {
        request_id: "request",
        session_id: "driver",
        status: "pending",
        url: "https://shop.example/login",
      });
      client.setQueryData(tabKey, { ...page, control: { ...control, login_req_id: "request" } });
    });
    await screen.findByText("reviewer needs you to sign in to shop.example");
  });

  it("names the waiting driver when its scoped detail arrives after Take control", async () => {
    harness.renderTab = true;
    const client = new QueryClient();
    const tabKey = browserKeys.tab(scope, page.tab_id);
    const agent = { ...page, control: { ...page.control, owner: "agent:driver" } };
    const control = { ...page.control, owner: "human:operator", epoch: 2 };
    const human = {
      ...page,
      control,
      viewer: { can_drive: true, can_close: true, driving: true },
      use: { waiting: [{ session_id: "driver", label: "" }] },
    };
    client.setQueryData(tabKey, agent);
    const detail = createDeferred<SessionPayload>();
    const read = vi.spyOn(sessionOwnerApi, "fetchSessionById").mockReturnValue(detail.promise);
    const get = vi.spyOn(browserApi, "get").mockResolvedValue(agent);
    vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
    const change = vi
      .spyOn(browserApi, "control")
      .mockResolvedValue({ tab_id: page.tab_id, control });
    mount("/browser/brw_1", client);
    const take = await screen.findByRole("button", { name: "Take control" });
    expect(read).toHaveBeenCalledExactlyOnceWith(
      "driver",
      { profile: scope.profile },
      expect.any(AbortSignal),
      scope.computerId
    );
    get.mockResolvedValue(human);
    await userEvent.click(take);
    await screen.findByText("Agent is waiting.");
    detail.resolve({
      ...primarySessionFixture,
      id: "driver",
      workspace_id: scope.workspaceId,
      profile_name: scope.profile,
      name: "Review changes",
    });
    await screen.findByText("Review changes is waiting.");
    expect(read).toHaveBeenCalledOnce();
    expect(harness.catalog).not.toHaveBeenCalledWith(true);
    const release = { ...page.control, epoch: 3 };
    get.mockResolvedValue({ ...page, control: release });
    change.mockResolvedValue({ tab_id: page.tab_id, control: release });
    await userEvent.click(screen.getByRole("button", { name: "Return to agent" }));
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Return to agent" })).toBeNull()
    );
    await waitFor(() => expect(harness.app.mock.calls.at(-1)?.[0].tabSessions).toEqual([]));
  });

  it("keeps the cursor title scoped to the read-only tab in All profiles", async () => {
    harness.aggregate = true;
    const client = new QueryClient();
    const get = vi.spyOn(browserApi, "get");
    const login = vi.spyOn(browserApi, "getLogin");
    cacheSession(client, "driver");
    cacheSession(client, "requester");
    cacheSession(client, "outside", "ws_b");
    const tabKey = browserKeys.tab(scope, page.tab_id);
    const control = { ...page.control, owner: "agent:driver", login_req_id: "request" };
    client.setQueryData(tabKey, { ...page, control });
    client.setQueryData(browserKeys.login(scope, page.tab_id, "request"), {
      status: "pending",
      session_id: "requester",
    });
    const props = mount("/browser/brw_1", client);
    expect(props.readOnly).toBe(true);
    expect(props.tabSessions).toEqual([{ id: "driver", title: "Build driver" }]);
    act(() => {
      client.setQueryData(tabKey, { ...page, control: { ...control, owner: "agent:outside" } });
    });
    await waitFor(() => expect(harness.app.mock.calls.at(-1)?.[0].tabSessions).toEqual([]));
    expect(harness.catalog).not.toHaveBeenCalledWith(true);
    expect(get).not.toHaveBeenCalled();
    expect(login).not.toHaveBeenCalled();
  });

  it.each([
    ["/browser", "start", undefined],
    ["/browser/journal", "journal", undefined],
    ["/browser/brw_123abc", "tab", "brw_123abc"],
  ] as const)("Should render %s in %s mode", (path, mode, tabId) => {
    const props = mount(path);
    expect(props.mode).toBe(mode);
    expect(props.tabId).toBe(tabId);
    expect(matchBrowserInstance(path)).toBe(tabId ?? null);
    expect(props).toMatchObject(scope);
  });

  it.each(["brw_", "brw_A", "brw_1/child", "brw_a?b", "brw_a-b", "%62rw_a", "journal"])(
    "Should reject %s as a tab route and a desktop tab request",
    value => {
      expect(matchBrowserInstance("/browser/" + value)).toBeNull();
      const on = (_event: string, receive: (data: Record<string, unknown>) => void) => {
        receive({ tab_id: value, workspace_id: "ws_b" });
        return () => undefined;
      };
      vi.stubGlobal("compozyDesktop", { browser: { on } });
      subscribeBrowserTabOpen(harness.open);
      expect(harness.open).not.toHaveBeenCalled();
    }
  );

  it.each(["compozyDesktop", "compozyShell"])(
    "Should pass valid open_tab messages from %s and unsubscribe",
    bridge => {
      const unsubscribe = vi.fn();
      const on = vi.fn((_event: string, receive: (data: Record<string, unknown>) => void) => {
        receive({ tab_id: 7, workspace_id: "ws_b" });
        receive({ tab_id: "brw_2" });
        receive({ tab_id: "brw_1", workspace_id: "ws_b" });
        return unsubscribe;
      });
      vi.stubGlobal(bridge, { browser: { on } });
      const stop = subscribeBrowserTabOpen(harness.open);
      expect(on).toHaveBeenCalledExactlyOnceWith("open_tab", expect.any(Function));
      expect(harness.open).toHaveBeenCalledExactlyOnceWith({ tabId: "brw_1", workspaceId: "ws_b" });
      stop?.();
      expect(unsubscribe).toHaveBeenCalledOnce();
    }
  );

  it("keeps a direct project tab mounted when the first tab list is empty", async () => {
    harness.directProject = true;
    harness.renderTab = true;
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const list = vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture());
    const get = vi.spyOn(browserApi, "get").mockResolvedValue(page);
    vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
    const props = mount("/browser/" + page.tab_id, client);
    expect(props).toMatchObject({ ...scope, mode: "tab", tabId: page.tab_id });
    await waitFor(() =>
      expect(client.getQueryData(browserKeys.tab(scope, page.tab_id))).toEqual(page)
    );
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining(scope),
      expect.anything(),
      expect.any(AbortSignal)
    );
    expect(get).toHaveBeenCalledWith(
      expect.objectContaining(scope),
      page.tab_id,
      expect.any(AbortSignal)
    );
    expect(harness.app.mock.calls.at(-1)?.[0]).toMatchObject({
      ...scope,
      mode: "tab",
      tabId: page.tab_id,
    });
    expect(harness.close).not.toHaveBeenCalled();
    expect(harness.navigate).not.toHaveBeenCalled();
  });

  it("binds All projects Start to the page owner in place and keeps Journal unbound", () => {
    harness.allProjects = true;
    const props = mount("/browser");
    expect(props.workspaceId).toBe("global");
    props.onOpenTab("brw_a", "ws_a");
    props.onOpenTab("brw_b", "@user");
    props.onOpenJournal();
    expect(harness.userRetarget.mock.calls).toEqual([
      [
        "browser",
        {
          app: "browser",
          instanceKey: "remote-a:ws_a",
          route: {
            pathname: "/browser/brw_a",
            search: { workspace: "ws_a", computer: "remote-a" },
          },
        },
      ],
      [
        "browser",
        {
          app: "browser",
          instanceKey: "remote-a:@user",
          route: {
            pathname: "/browser/brw_b",
            search: { workspace: "@user", computer: "remote-a" },
          },
        },
      ],
    ]);
    expect(harness.open).toHaveBeenCalledExactlyOnceWith({
      app: "browser",
      navigateMode: "replace",
      route: { pathname: "/browser/journal", search: { computer: "remote-a" } },
    });
  });

  it("uses the owner's existing Browser without creating a second view", () => {
    harness.allProjects = true;
    harness.windows = {
      other: {
        app: "browser",
        id: "other",
        route: { pathname: "/browser", search: { workspace: "ws_a", computer: "remote-a" } },
      },
    };
    mount("/browser").onOpenTab("brw_a", "ws_a");
    expect(harness.userRetarget).not.toHaveBeenCalled();
    expect(harness.open).toHaveBeenCalledExactlyOnceWith({
      app: "browser",
      route: { pathname: "/browser/brw_a", search: { workspace: "ws_a", computer: "remote-a" } },
    });
  });

  it("opens a global Journal session in the owner project without pinning Journal", () => {
    harness.allProjects = true;
    const props = mount("/browser/journal");
    props.onOpenSession("s2", "ws_b");
    expect(harness.jump).toHaveBeenCalledWith(
      expect.objectContaining({ workspaceId: "ws_b", sessionId: "s2" })
    );
    props.onOpenSession("s3", "@user");
    expect(harness.jump).toHaveBeenLastCalledWith(
      expect.objectContaining({ workspaceId: "", sessionId: "s3" })
    );
    expect(props.workspaceId).toBe("global");
  });

  it("offers the project picker before starting a browser without a workspace", async () => {
    const user = userEvent.setup();
    harness.hasProject = false;
    harness.pathname = "/browser";
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BrowserWindow windowId="browser" />
      </QueryClientProvider>
    );
    expect(harness.app).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Project: No project" }));
    await user.click(await screen.findByText("Checkout"));
    expect(harness.choose).toHaveBeenCalledExactlyOnceWith("ws_a");
  });

  function allProjectsTab(client: QueryClient) {
    harness.allProjects = true;
    harness.pathname = "/browser/brw_1";
    client.setQueryData(settingsKeys.forComputer(scope.computerId).section("general"), {
      config: {},
    });
    client.setQueryData(workspaceKeys.forComputer(scope.computerId).list(), [
      { id: "ws_a", name: "Checkout" },
      { id: "ws_b", name: "Docs" },
    ]);
    harness.retarget.mockReturnValueOnce({ accepted: true, completion: Promise.resolve(true) });
    return (
      <QueryClientProvider client={client}>
        <BrowserWindow windowId="browser" />
      </QueryClientProvider>
    );
  }

  it.each(["detail", "list"])(
    "binds a bare All projects link to its cached tab %s on the same computer and profile",
    async source => {
      const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
      const get = vi.spyOn(browserApi, "get");
      const list = vi.spyOn(browserApi, "list");
      const other = { ...scope, workspaceId: "ws_b" };
      client.setQueryData(browserKeys.tab({ ...other, computerId: "remote-b" }, page.tab_id), page);
      client.setQueryData(browserKeys.tab({ ...other, profile: "other" }, page.tab_id), page);
      if (source === "detail") client.setQueryData(browserKeys.tab(scope, page.tab_id), page);
      else cacheDormantPage(client);
      const view = render(allProjectsTab(client));
      const search = { workspace: scope.workspaceId, computer: scope.computerId };
      await waitFor(() =>
        expect(harness.retarget).toHaveBeenCalledExactlyOnceWith("browser", "remote-a:ws_a", {
          pathname: "/browser/brw_1",
          search,
        })
      );
      expect(harness.app).not.toHaveBeenCalled();
      expect(get).not.toHaveBeenCalled();
      expect(list).not.toHaveBeenCalled();
      harness.filters = search;
      view.rerender(
        <QueryClientProvider client={client}>
          <BrowserWindow windowId="browser" />
        </QueryClientProvider>
      );
      expect(harness.app.mock.calls.at(-1)?.[0]).toMatchObject({ ...scope, tabId: page.tab_id });
      expect(harness.choose).not.toHaveBeenCalled();
    }
  );

  it("asks for the tab's project when All projects cannot resolve a bare link", async () => {
    const client = new QueryClient();
    const user = userEvent.setup();
    const get = vi.spyOn(browserApi, "get");
    const list = vi
      .spyOn(browserApi, "list")
      .mockResolvedValueOnce(browserTabPageFixture())
      .mockResolvedValueOnce(browserTabPageFixture([page]));
    render(allProjectsTab(client));
    expect(screen.queryByText("This tab closed")).toBeNull();
    expect(list).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Project: No project" }));
    await user.click(await screen.findByText("Docs"));
    await screen.findByText(/This tab was not found here/);
    expect(harness.retarget).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Project: Docs" }));
    await user.click(await screen.findByText("Checkout"));
    await waitFor(() =>
      expect(harness.retarget).toHaveBeenCalledExactlyOnceWith("browser", "remote-a:ws_a", {
        pathname: "/browser/brw_1",
        search: { workspace: "ws_a", computer: "remote-a" },
      })
    );
    expect(list.mock.calls.map(([target]) => target.workspaceId)).toEqual(["ws_b", "ws_a"]);
    expect(get).not.toHaveBeenCalled();
    expect(harness.choose).not.toHaveBeenCalled();
  });

  describe("a link that does not name the page's Browser", () => {
    const search = { workspace: "ws_a", computer: "remote-a", session: "s1" };
    const linked = { pathname: "/browser/brw_1", search };

    function mountLink() {
      const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
      mount("/browser/brw_1", client);
      act(() => {
        client.setQueryData(browserKeys.tab(scope, page.tab_id), {
          ...page,
          home_session_id: "s1",
        });
      });
    }

    it("corrects the window in place and writes no history entry", async () => {
      mountLink();
      await waitFor(() =>
        expect(harness.retarget).toHaveBeenCalledExactlyOnceWith(
          "browser",
          "remote-a:ws_a:session:s1",
          linked
        )
      );
      expect(harness.open).not.toHaveBeenCalled();
      expect(harness.activate).not.toHaveBeenCalled();
    });

    it.each([
      { focusedId: "browser", activated: [["owner"]] },
      { focusedId: "local", activated: [] },
    ])(
      "shows the page in the Browser's own window when $focusedId has the focus",
      async ({ focusedId, activated }) => {
        harness.focusedId = focusedId;
        harness.windows = {
          owner: { id: "owner", app: "browser", route: { pathname: "/browser", search } },
        };
        const applied = { accepted: true, completion: Promise.resolve(true) };
        harness.navigate.mockReturnValueOnce(applied).mockReturnValueOnce(applied);
        mountLink();
        await waitFor(() => expect(harness.navigate).toHaveBeenCalledTimes(2));
        await act(async () => {});
        expect(harness.navigate.mock.calls).toEqual([
          ["owner", linked, "replace"],
          [
            "browser",
            { pathname: "/browser", search: { workspace: "ws_a", computer: "remote-a" } },
            "replace",
          ],
        ]);
        expect(harness.activate.mock.calls).toEqual(activated);
        expect(harness.retarget).not.toHaveBeenCalled();
      }
    );
  });

  it("applies a new tab and kind to the Journal of the workspace", () => {
    harness.filters = { tabId: "brw_1", journalKind: "navigate" };
    const props = mount("/browser/journal");
    expect(props.tabId).toBe("brw_1");
    expect(props.journalKind).toBe("navigate");
    props.onOpenJournal("brw_2", "save_screenshot");
    expect(harness.open).toHaveBeenCalledExactlyOnceWith({
      app: "browser",
      navigateMode: "replace",
      route: {
        pathname: "/browser/journal",
        search: {
          computer: "remote-a",
          workspace: "ws_a",
          tabId: "brw_2",
          journalKind: "save_screenshot",
        },
      },
    });
  });

  it("resumes only the selected dormant page in the current scope from Start", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
    const props = mount("/browser", client);
    const get = vi.spyOn(browserApi, "get").mockResolvedValue(page);
    const open = vi.spyOn(browserApi, "open");
    cacheDormantPage(client);
    props.onOpenTab("brw_2");
    expect(get).not.toHaveBeenCalled();
    props.onOpenTab(page.tab_id);
    await waitFor(() =>
      expect(client.getQueryData(browserKeys.tab(scope, page.tab_id))).toEqual(page)
    );
    expect(get).toHaveBeenCalledExactlyOnceWith(scope, page.tab_id, expect.any(AbortSignal));
    expect(harness.navigate).toHaveBeenLastCalledWith(
      "browser",
      expect.objectContaining({ pathname: "/browser/" + page.tab_id }),
      "replace"
    );
    expect(open).not.toHaveBeenCalled();
  });

  it("keeps its pages in the window and the workspace and computer on every link", () => {
    const props = mount("/browser/brw_1");
    const search = { workspace: "ws_a", computer: "remote-a" };
    props.onOpenTab("brw_2");
    props.onOpenJournal();
    props.onOpenStart?.();
    props.onOpenSettings();
    props.onOpenVault();
    expect(harness.navigate.mock.calls).toEqual([
      ["browser", { pathname: "/browser/brw_2", search }, "replace"],
      ["browser", { pathname: "/browser", search }, "replace"],
    ]);
    expect(harness.open.mock.calls.map(([target]) => target)).toEqual([
      {
        app: "browser",
        navigateMode: "replace",
        route: { pathname: "/browser/journal", search },
      },
      { app: "settings", route: { pathname: "/settings/browser", search } },
      { app: "vault", route: { pathname: "/vault", search: { ...search, namespace: "browser" } } },
    ]);
  });

  it("offers scoped session creation and keeps attachment separate from sending", () => {
    const initial = mount("/browser/brw_1");
    expect(harness.catalog).toHaveBeenLastCalledWith(false);
    act(() => initial.onAnnotationPanelChange?.("brw_1"));
    expect(harness.catalog).toHaveBeenLastCalledWith(true);
    const props = harness.app.mock.calls.at(-1)![0];
    expect(props.targetSessionId).toBe("s2");
    expect(props.onSendAnnotation).toBeUndefined();
    props.onCreateSession?.();
    expect(harness.create).toHaveBeenCalledExactlyOnceWith("", { ...scope, fixedComputer: true });
    props.onOpenSession("s2");
    expect(harness.jump).toHaveBeenCalledExactlyOnceWith({
      workspaceId: scope.workspaceId,
      computerId: scope.computerId,
      sessionId: "s2",
      agentName: "reviewer",
    });
    act(() => props.onAnnotationPanelChange?.(undefined));
    expect(harness.catalog).toHaveBeenLastCalledWith(false);
  });

  it("gives selected text to the session that owns the page and opens it beside the Browser", () => {
    const { addSelection } = mount("/browser/brw_1");
    const owned = browserTabFixture({ home_session_id: "s2", url: "https://shop.example/cart" });
    addSelection?.(owned)?.("Total: $42");
    expect(
      takeSessionComposerArrivals(sessionRowKeyFor({ id: "s2", computerId: scope.computerId }))
    ).toEqual([{ text: "> Total: $42\n\nhttps://shop.example/cart" }]);
    expect(harness.jump).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        sessionId: "s2",
        computerId: scope.computerId,
        placement: "split",
      })
    );
    expect(addSelection?.({ ...owned, vault_tainted: true })).toBeUndefined();
  });

  it("applies the selected computer's Browser settings to its window", () => {
    expect(mount("/browser")).toMatchObject({
      defaultRuntime: "desktop",
      defaultZoom: 125,
      defaultAppearance: "Dark",
      defaultViewport: { mode: "freeform", width: 900, height: 600 },
      searchUrl: "https://search.brave.com/search?q=%s",
    });
  });

  it("updates the active tab when the system theme changes without changing its Browser default", () => {
    const { preference, systemPrefersDark } = themePreferenceStore.getSnapshot().context;
    const { preferenceSynced, systemSchemeChanged } = themePreferenceStore.trigger;
    try {
      preferenceSynced({ preference: "system" });
      systemSchemeChanged({ prefersDark: false });
      expect(mount("/browser/brw_123abc")).toMatchObject({
        resolvedTheme: "light",
        defaultAppearance: "Dark",
      });
      act(() => systemSchemeChanged({ prefersDark: true }));
      expect(harness.app.mock.calls.at(-1)?.[0]).toMatchObject({
        resolvedTheme: "dark",
        defaultAppearance: "Dark",
      });
    } finally {
      act(() => {
        preferenceSynced({ preference });
        systemSchemeChanged({ prefersDark: systemPrefersDark });
      });
    }
  });

  it("Should keep the window available for recovery after a missing-tab response", () => {
    harness.tab.error = new BrowserApiError("Tab unavailable", 404, "browser_tab_not_found");
    mount("/browser/brw_1");
    harness.tab.data = { tab_id: "brw_1" };
    mount("/browser");
    mount("/browser/journal");
    expect(harness.close).not.toHaveBeenCalled();
    mount("/browser/brw_1");
    expect(harness.close).not.toHaveBeenCalled();
  });
});

const page = browserTabFixture({
  tab_id: "brw_1",
  title: "Checkout",
  url: "https://shop.example",
  browser_profile: "default",
  pending_dialog: null,
  pending_file_choosers: [],
  vault_tainted: false,
  runtime: "headless",
  viewport: { mode: "fill", width: 800, height: 600 },
  control: { owner: "unclaimed", epoch: 1, draining: false, annotating: false, devtools: false },
  viewer: { can_close: true, can_drive: true, driving: false },
});
function cacheDormantPage(client: QueryClient) {
  const saved: BrowserTab = {
    ...page,
    runtime: "auto",
    state: "dormant",
    origin: { creator_kind: "agent", background: true },
    viewer: { can_close: true, can_drive: false, driving: false },
  };
  client.setQueryData(browserKeys.tabList(scope), {
    pages: [browserTabPageFixture([saved])],
    pageParams: [""],
  });
}

function OpenPages() {
  const { tabs } = useBrowserHomeTabs(scope, "");
  return (
    <ul aria-label="Open pages">
      {tabs.map(tab => (
        <li key={tab.tab_id}>{tab.tab_id}</li>
      ))}
    </ul>
  );
}

function CloseFailureBar() {
  const failure = useBrowserCloseFailure(scope, "", true);
  return failure ? (
    <div role="alert">
      {failure.tabs.map(tab => tab.tab_id).join(", ")}
      <button type="button" onClick={failure.retry}>
        Try again
      </button>
      <button type="button" onClick={failure.dismiss}>
        Dismiss
      </button>
    </div>
  ) : null;
}

async function openPages(
  tabs: BrowserTab[],
  { bar = false, fresh = false, windowClose = true } = {}
) {
  harness.pathname = "/browser/brw_1";
  harness.close.mockResolvedValue(true);
  harness.reopenWindow.mockImplementation(() => {
    harness.windows.browser = {
      app: "browser",
      id: "browser",
      route: { pathname: "/browser", search: home },
    };
    return { accepted: true, completion: Promise.resolve(true) };
  });
  const list = vi
    .mocked(browserApi.list)
    .mockResolvedValue(browserTabPageFixture(tabs, { window_close: windowClose }));
  const closeTab = vi.spyOn(browserApi, "closeTab").mockResolvedValue(undefined);
  const staleTime = fresh ? Infinity : 0;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime } } });
  if (fresh) {
    // Another surface of the same Browser already read the list.
    client.setQueryData(browserKeys.tabList(scope, ""), {
      pages: [browserTabPageFixture(tabs, { window_close: windowClose })],
      pageParams: [""],
    });
  }
  const desktop = () => (
    <QueryClientProvider client={client}>
      <BrowserWindow windowId="browser" />
      <OpenPages />
      {bar && <CloseFailureBar />}
    </QueryClientProvider>
  );
  const { rerender, unmount } = render(desktop());
  const pages = () =>
    within(screen.getByRole("list", { name: "Open pages" }))
      .queryAllByRole("listitem")
      .map(item => item.textContent);
  await waitFor(() => expect(pages()).toEqual(tabs.map(tab => tab.tab_id)));
  const reopen = renderHook(useReopenClosed, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  return {
    client,
    list,
    closeTab,
    pages,
    unmountWindow: unmount,
    present: (next: { shown: boolean; pathname?: string }) => {
      Object.assign(harness, next);
      rerender(desktop());
    },
    reopenClosed: (windowId: string | null) => {
      reopen.rerender();
      act(() => reopen.result.current(windowId));
    },
    current: () => harness.app.mock.calls.at(-1)![0],
  };
}

const home = { workspace: "ws_a", computer: "remote-a" };
const leaveQuestion = {
  dialog_id: "dlg_leave",
  document_gen: 1,
  type: "beforeunload",
  message: "",
  default_prompt: "",
};

describe("Closing Browser pages (UT-026)", () => {
  // Each test closes pages in its own life, because a client remembers what it closed.
  let life = 0;
  let first: BrowserTab;
  let second: BrowserTab;
  beforeEach(() => {
    life += 10;
    first = { ...page, life, position: 1 };
    second = { ...page, tab_id: "brw_2", life, position: 2 };
  });

  let showView: (id: string, computer?: string) => () => void;
  async function closeView(another = false) {
    const window: OsWindow = {
      id: "browser",
      app: "browser",
      route: { pathname: "/browser/brw_1", search: home },
      instanceKey: "remote-a:ws_a",
      navStack: [],
      desktopId: "desktop",
      tabId: "outer",
      nodeId: "leaf",
      pinned: false,
      inSplit: another,
      tabActive: true,
      shown: true,
    };
    const views: Record<string, OsWindow> = another ? { other: { ...window, id: "other" } } : {};
    const unsubscribe = vi.fn();
    const memory = browserWindowCloseMemory(
      {
        getState: () => ({ windows: views }),
        subscribe(observe) {
          showView = (id, computer = home.computer) => {
            const view = {
              ...window,
              id,
              route: { ...window.route, search: { ...home, computer } },
            };
            const next = { ...views, [id]: view };
            observe({ windows: next }, { windows: views });
            return () => observe({ windows: views }, { windows: next });
          };
          return unsubscribe;
        },
      },
      "ws_a"
    );
    onTestFinished(() => {
      memory.dispose();
      expect(unsubscribe).toHaveBeenCalledOnce();
    });
    await memory.guard([window], () => true);
    return (closed: boolean) => act(async () => memory.settled(closed));
  }

  it("closes personal pages after the last window closes and preserves pinned and agent pages", async () => {
    const { closeTab, pages } = await openPages([
      first,
      second,
      { ...first, tab_id: "brw_pin", pinned: true },
      { ...first, tab_id: "brw_agent", origin: { creator_kind: "agent", background: true } },
      { ...first, tab_id: "brw_busy", control: { ...first.control, owner: "agent:s" } },
      { ...first, tab_id: "brw_monitor", monitor_pinned: true },
    ]);
    const settle = await closeView();
    expect(closeTab).not.toHaveBeenCalled();
    await settle(true);
    await waitFor(() => expect(closeTab).toHaveBeenCalledTimes(2));
    expect(closeTab.mock.calls.map(([, tab]) => tab.tab_id)).toEqual(["brw_1", "brw_2"]);
    await waitFor(() =>
      expect(pages()).toEqual(["brw_pin", "brw_agent", "brw_busy", "brw_monitor"])
    );
  });

  it("closes the popup before its opener and leaves the other pages in strip order", async () => {
    const popup = { ...second, opener_tab_id: first.tab_id };
    const { closeTab } = await openPages([
      first,
      popup,
      { ...first, tab_id: "brw_3", position: 3 },
    ]);
    const settle = await closeView();
    await settle(true);
    await waitFor(() => expect(closeTab).toHaveBeenCalledTimes(3));
    expect(closeTab.mock.calls.map(([, tab]) => tab.tab_id)).toEqual(["brw_2", "brw_1", "brw_3"]);
  });

  it("reads the entire current list before closing pages from a hidden window", async () => {
    const { closeTab, list, present } = await openPages([first, second], { fresh: true });
    present({ shown: false });
    const last = { ...second, tab_id: "brw_3", position: 3 };
    const pinned = { ...first, pinned: true };
    const reopened = { ...second, life: life + 1 };
    list
      .mockResolvedValueOnce(browserTabPageFixture([pinned, reopened], { next_cursor: "next" }))
      .mockResolvedValueOnce(browserTabPageFixture([last]))
      .mockResolvedValue(browserTabPageFixture([pinned, reopened]));
    const settle = await closeView();
    await settle(true);
    await waitFor(() =>
      expect(closeTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
        tab_id: last.tab_id,
        life,
        window_close: true,
      })
    );
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining(scope),
      expect.objectContaining({ cursor: "next", session_id: "" }),
      expect.any(AbortSignal)
    );
  });

  it("excludes a new page when the operator opens Browser during the last close", async () => {
    const { closeTab, list } = await openPages([first]);
    const settle = await closeView();
    const reply = createDeferred<ReturnType<typeof browserTabPageFixture>>();
    list.mockReturnValueOnce(reply.promise);
    await settle(true);
    expect(closeTab).not.toHaveBeenCalled();
    await act(async () => reply.resolve(browserTabPageFixture([first, second])));
    await waitFor(() =>
      expect(closeTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
        tab_id: first.tab_id,
        life,
        window_close: true,
      })
    );
  });

  it("restores the completed page and cancels the second close when Reopen interrupts a request", async () => {
    const { closeTab, reopenClosed, unmountWindow } = await openPages([first, second]);
    const response = createDeferred<undefined>();
    closeTab.mockReturnValueOnce(response.promise);
    const reopen = vi
      .spyOn(browserApi, "reopenTab")
      .mockResolvedValue({ ...first, life: life + 1 });
    const settle = await closeView();
    unmountWindow();
    await settle(true);
    await waitFor(() => expect(closeTab).toHaveBeenCalledOnce());
    await act(async () => reopenClosed(null));
    expect(reopen).not.toHaveBeenCalled();
    await act(async () => response.resolve(undefined));
    await waitFor(() =>
      expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
        tab_id: first.tab_id,
        life: first.life,
      })
    );
    expect(closeTab).toHaveBeenCalledOnce();
    expect(harness.reopenWindow).toHaveBeenCalledOnce();
    expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
      "browser",
      { pathname: "/browser/brw_1", search: home },
      "replace"
    );
  });

  it("keeps every remaining page when a new view opens during the list request", async () => {
    const { closeTab, list, pages } = await openPages([first, second]);
    const settle = await closeView();
    const reply = createDeferred<ReturnType<typeof browserTabPageFixture>>();
    list.mockReturnValueOnce(reply.promise);
    await settle(true);
    harness.windows.next = {
      app: "browser",
      id: "next",
      route: { pathname: "/browser/brw_1", search: home },
    };
    await act(async () => reply.resolve(browserTabPageFixture([first, second])));
    expect(closeTab).not.toHaveBeenCalled();
    expect(pages()).toEqual(["brw_1", "brw_2"]);
  });

  it.each([
    { computer: "remote-a", expected: 0 },
    { computer: "remote-b", expected: 2 },
  ])(
    "remembers a brief view on $computer during a hidden close",
    async ({ computer, expected }) => {
      const { closeTab, list, present } = await openPages([first, second], { fresh: true });
      present({ shown: false });
      const reply = createDeferred<ReturnType<typeof browserTabPageFixture>>();
      list.mockReturnValueOnce(reply.promise);
      const closing = closeView();
      const hide = showView("next", computer);
      hide();
      reply.resolve(browserTabPageFixture([first, second]));
      const settle = await closing;
      await settle(true);
      expect(closeTab).toHaveBeenCalledTimes(expected);
    }
  );

  it("stops before the second close even when the new view has already closed", async () => {
    const { closeTab } = await openPages([first, second]);
    const response = createDeferred<undefined>();
    closeTab.mockReturnValueOnce(response.promise);
    const settle = await closeView();
    await settle(true);
    await waitFor(() => expect(closeTab).toHaveBeenCalledOnce());
    const hide = showView("next");
    hide();
    await act(async () => response.resolve(undefined));
    expect(closeTab).toHaveBeenCalledOnce();
  });

  it("releases a hidden window when the list deadline expires and keeps its pages", async () => {
    const { closeTab, list, pages, present } = await openPages([first], { fresh: true });
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
    present({ shown: false });
    const controller = new AbortController();
    const timeout = vi.spyOn(AbortSignal, "timeout").mockReturnValueOnce(controller.signal);
    list.mockImplementationOnce((_scope, _filters, signal) => {
      if (signal !== controller.signal) throw new Error("Missing list deadline.");
      return new Promise<ReturnType<typeof browserTabPageFixture>>((_resolve, reject) => {
        signal.addEventListener("abort", () => reject(signal.reason), { once: true });
      });
    });
    const closing = closeView();
    expect(timeout).toHaveBeenCalledWith(1000);
    expect(list.mock.calls.at(-1)?.[2]).toBe(controller.signal);
    controller.abort();
    const settle = await closing;
    await settle(true);
    expect(failure).toHaveBeenCalledOnce();
    expect(closeTab).not.toHaveBeenCalled();
    expect(pages()).toEqual(["brw_1"]);
  });

  it("reopens the exact page closed with the window after another client closed a different page", async () => {
    const { reopenClosed, unmountWindow } = await openPages([first, second]);
    const reopen = vi
      .spyOn(browserApi, "reopenTab")
      .mockResolvedValue({ ...second, life: life + 1 });
    const latest = vi
      .spyOn(browserApi, "reopenLast")
      .mockResolvedValue({ ...first, tab_id: "brw_other" });
    const settle = await closeView();
    unmountWindow();
    await settle(true);
    await act(async () => reopenClosed(null));
    await waitFor(() =>
      expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
        tab_id: second.tab_id,
        life: second.life,
      })
    );
    expect(latest).not.toHaveBeenCalled();
    expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
      "browser",
      { pathname: "/browser/brw_2", search: home },
      "replace"
    );
    expect(harness.open).not.toHaveBeenCalled();
  });

  it.each([
    { visible: true, advertised: false },
    { visible: true, advertised: undefined },
    { visible: false, advertised: undefined },
  ])(
    "keeps pages without window close support (visible $visible, support $advertised)",
    async ({ visible, advertised }) => {
      const { closeTab, list, pages, present } = await openPages([first], { fresh: true });
      if (!visible) present({ shown: false });
      const legacy = browserTabPageFixture([first], { window_close: false });
      if (advertised === undefined) delete legacy.window_close;
      list.mockResolvedValue(legacy);
      const settle = await closeView();
      await settle(true);
      expect(list).toHaveBeenCalled();
      expect(closeTab).not.toHaveBeenCalled();
      expect(pages()).toEqual(["brw_1"]);
    }
  );

  it("restores only the layout after an explicit last-page close on a legacy daemon", async () => {
    const { closeTab, current, reopenClosed, unmountWindow } = await openPages([first], {
      windowClose: false,
    });
    const reopen = vi.spyOn(browserApi, "reopenTab");
    const latest = vi.spyOn(browserApi, "reopenLast");
    await act(async () => current().onClose?.());
    unmountWindow();
    expect(closeTab).toHaveBeenCalledOnce();
    await act(async () => reopenClosed(null));
    await waitFor(() => expect(browserWindowsStore.getSnapshot().context.restoring).toBeNull());
    expect(harness.reopenWindow).toHaveBeenCalledOnce();
    expect(reopen).not.toHaveBeenCalled();
    expect(latest).not.toHaveBeenCalled();
  });

  it.each(["kept", "failed", "pinned", "already closed"])(
    "restores only the confirmed close when a sibling was %s",
    async outcome => {
      const { closeTab, reopenClosed, unmountWindow } = await openPages([
        first,
        { ...second, pinned: outcome === "pinned" },
      ]);
      const reopen = vi
        .spyOn(browserApi, "reopenTab")
        .mockResolvedValue({ ...first, life: life + 2 });
      closeTab.mockResolvedValueOnce(undefined);
      if (outcome === "kept") closeTab.mockResolvedValueOnce({ ...second, pinned: true });
      if (outcome === "already closed") closeTab.mockResolvedValueOnce(null);
      if (outcome === "failed") {
        vi.spyOn(toast, "error").mockReturnValue("failure");
        closeTab.mockRejectedValueOnce(new BrowserApiError("Offline", 500, "browser_failed"));
      }
      const settle = await closeView();
      unmountWindow();
      await settle(true);
      await waitFor(() => expect(closeTab).toHaveBeenCalledTimes(outcome === "pinned" ? 1 : 2));
      await act(async () => reopenClosed(null));
      await waitFor(() =>
        expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
          tab_id: first.tab_id,
          life,
        })
      );
    }
  );

  it("recovers the page closed by Retry instead of the earlier sibling", async () => {
    const { closeTab, list, reopenClosed, unmountWindow } = await openPages([first, second]);
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
    const reopen = vi
      .spyOn(browserApi, "reopenTab")
      .mockResolvedValue({ ...second, life: life + 2 });
    closeTab
      .mockResolvedValueOnce(undefined)
      .mockRejectedValueOnce(new BrowserApiError("Offline", 500, "browser_failed"));
    const settle = await closeView();
    unmountWindow();
    await settle(true);
    await waitFor(() => expect(failure).toHaveBeenCalledOnce());
    list.mockResolvedValue(browserTabPageFixture([second]));
    act(() => failure.mock.calls[0]?.[1]?.action?.onClick());
    await waitFor(() => expect(closeTab).toHaveBeenCalledTimes(3));
    await act(async () => reopenClosed(null));
    await waitFor(() =>
      expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
        tab_id: second.tab_id,
        life,
      })
    );
    expect(harness.reopenWindow).toHaveBeenCalledOnce();
  });

  it.each([
    { outcome: "refuses the command", opened: false, restoredElsewhere: false },
    { outcome: "restores a newer window", opened: true, restoredElsewhere: false },
    {
      outcome: "restores the Browser on another client before retry",
      opened: true,
      restoredElsewhere: true,
    },
  ])(
    "keeps the exact page when the Window Manager $outcome",
    async ({ opened, restoredElsewhere }) => {
      const { closeTab, reopenClosed, unmountWindow } = await openPages([first]);
      const reopen = vi
        .spyOn(browserApi, "reopenTab")
        .mockResolvedValue({ ...first, life: life + 2 });
      const settle = await closeView();
      unmountWindow();
      await settle(true);
      await waitFor(() => expect(closeTab).toHaveBeenCalledOnce());
      harness.reopenWindow.mockImplementationOnce(() => {
        if (opened) harness.windows.settings = { id: "settings", app: "settings" };
        return { accepted: opened, completion: Promise.resolve(opened) };
      });
      await act(async () => reopenClosed(null));
      await waitFor(() => expect(browserWindowsStore.getSnapshot().context.restoring).toBeNull());
      expect(reopen).not.toHaveBeenCalled();
      expect(harness.navigate).not.toHaveBeenCalled();
      if (restoredElsewhere) {
        harness.windows.browser = {
          id: "browser",
          app: "browser",
          route: { pathname: "/browser", search: home },
        };
      }
      await act(async () => reopenClosed(opened ? "settings" : null));
      await waitFor(() =>
        expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
          "browser",
          { pathname: "/browser/brw_1", search: home },
          "replace"
        )
      );
      expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
        tab_id: first.tab_id,
        life,
      });
      expect(harness.reopenWindow).toHaveBeenCalledTimes(restoredElsewhere ? 1 : 2);
    }
  );

  it("retries the same page without consuming a second window history entry", async () => {
    const { reopenClosed, current } = await openPages([first]);
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
    const reopen = vi
      .spyOn(browserApi, "reopenTab")
      .mockRejectedValueOnce(new BrowserApiError("Offline", 500, "browser_failed"))
      .mockResolvedValueOnce({ ...first, life: life + 2 });
    const latest = vi.spyOn(browserApi, "reopenLast");
    await act(async () => current().onClose?.());
    await act(async () => reopenClosed(null));
    await waitFor(() => expect(failure).toHaveBeenCalledOnce());
    await act(async () => reopenClosed("browser"));
    await waitFor(() => expect(harness.navigate).toHaveBeenCalledOnce());
    expect(reopen.mock.calls.map(([, target]) => target)).toEqual([
      { tab_id: first.tab_id, life },
      { tab_id: first.tab_id, life },
    ]);
    expect(latest).not.toHaveBeenCalled();
    expect(harness.reopenWindow).toHaveBeenCalledOnce();
  });

  it.each([
    { result: "the recovered page", advance: 2, session: "", select: true, reread: "same" },
    {
      result: "a page shifted into the next batch",
      advance: 2,
      session: "",
      select: true,
      reread: "shifted",
    },
    {
      result: "a page closed during pagination",
      advance: 2,
      session: "",
      select: false,
      reread: "gone",
    },
    { result: "a later lifetime", advance: 4, session: "", select: false, reread: "same" },
    { result: "a different session", advance: 2, session: "other", select: false, reread: "same" },
  ])(
    "checks $result after losing a Reopen response",
    async ({ advance, session, select, reread }) => {
      const { list, reopenClosed, current, unmountWindow } = await openPages([first]);
      const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
      const reopen = vi
        .spyOn(browserApi, "reopenTab")
        .mockRejectedValueOnce(new BrowserApiError("Offline", 500, "browser_failed"))
        .mockRejectedValueOnce(new BrowserApiError("Already open", 404, "browser_tab_not_found"));
      await act(async () => current().onClose?.());
      unmountWindow();
      await act(async () => reopenClosed(null));
      await waitFor(() => expect(failure).toHaveBeenCalledOnce());
      await waitFor(() => expect(browserWindowsStore.getSnapshot().context.restoring).toBeNull());
      const returned = { ...first, life: life + advance, home_session_id: session };
      const shifted = reread === "shifted";
      list
        .mockResolvedValueOnce(browserTabPageFixture([second], { next_cursor: "next" }))
        .mockResolvedValueOnce(browserTabPageFixture([returned], { next_cursor: "later" }))
        .mockResolvedValueOnce(
          browserTabPageFixture(reread === "same" ? [returned] : [], {
            next_cursor: shifted ? "shifted" : "",
          })
        );
      if (shifted) {
        list
          .mockResolvedValueOnce(browserTabPageFixture([returned]))
          .mockResolvedValueOnce(browserTabPageFixture([returned]));
      }
      await act(async () => reopenClosed(null));
      await waitFor(() => expect(browserWindowsStore.getSnapshot().context.restoring).toBeNull());
      expect(reopen).toHaveBeenCalledTimes(2);
      expect(harness.reopenWindow).toHaveBeenCalledOnce();
      expect(list.mock.calls.filter(([, filters]) => filters?.cursor === "next")).toHaveLength(2);
      expect(list.mock.calls.some(([, filters]) => filters?.cursor === "later")).toBe(false);
      if (shifted)
        expect(list.mock.calls.filter(([, filters]) => filters?.cursor === "shifted")).toHaveLength(
          2
        );
      if (select) {
        expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
          "browser",
          { pathname: "/browser/brw_1", search: home },
          "replace"
        );
      } else {
        expect(harness.navigate).not.toHaveBeenCalled();
      }
    }
  );

  it("keeps a new pin without interrupting the other closes or opening an older page", async () => {
    const { closeTab, pages, reopenClosed } = await openPages([first, second]);
    const reopen = vi
      .spyOn(browserApi, "reopenTab")
      .mockResolvedValue({ ...second, life: life + 2 });
    const reopenLast = vi.spyOn(browserApi, "reopenLast");
    const answer = createDeferred<BrowserTab>();
    closeTab.mockReturnValueOnce(answer.promise);
    const settle = await closeView();
    await settle(true);
    expect(harness.reopenWindow).not.toHaveBeenCalled();
    await act(async () => answer.resolve({ ...first, pinned: true }));
    await waitFor(() => expect(closeTab).toHaveBeenCalledTimes(2));
    await act(async () => reopenClosed(null));
    expect(harness.reopenWindow).toHaveBeenCalledOnce();
    expect(reopenLast).not.toHaveBeenCalled();
    expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
      tab_id: second.tab_id,
      life,
    });
    expect(harness.open).not.toHaveBeenCalled();
    expect(pages()).toEqual(["brw_1"]);
  });

  it("leaves a later window in the desktop history while Reopen waits for Browser", async () => {
    const { closeTab, reopenClosed } = await openPages([first, { ...second, pinned: true }]);
    const answer = createDeferred<undefined>();
    closeTab.mockReturnValueOnce(answer.promise);
    const history = ["browser"];
    const restored: string[] = [];
    harness.reopenWindow.mockImplementation(() => {
      const entry = history.pop();
      if (entry) restored.push(entry);
      return { accepted: Boolean(entry), completion: Promise.resolve(Boolean(entry)) };
    });
    const settle = await closeView();
    await settle(true);
    await act(async () => reopenClosed(null));
    expect(restored).toEqual(["browser"]);
    history.push("settings");
    browserWindowsStore.trigger.windowsClosed({
      windowIds: ["settings"],
      browsers: [],
      at: Date.now(),
    });
    await act(async () => answer.resolve(undefined));
    expect(harness.open).not.toHaveBeenCalled();
    await act(async () => reopenClosed(null));
    await act(async () => reopenClosed(null));
    expect(restored).toEqual(["browser", "settings"]);
    expect(history).toEqual([]);
  });

  it.each(["window", "page"])(
    "leaves older public history alone after a private %s close",
    async target => {
      const { current, reopenClosed, closeTab } = await openPages([
        { ...first, browser_profile: "incognito" },
      ]);
      const reopenLast = vi.spyOn(browserApi, "reopenLast").mockResolvedValue(second);
      const reopenPage = vi.spyOn(browserApi, "reopenTab");
      if (target === "window") {
        const settle = await closeView();
        await settle(true);
      } else {
        await act(async () => current().onClose?.());
      }
      expect(closeTab).toHaveBeenCalledOnce();
      await act(async () => reopenClosed(null));
      await waitFor(() => expect(harness.reopenWindow).toHaveBeenCalledOnce());
      expect(reopenLast).not.toHaveBeenCalled();
      expect(reopenPage).not.toHaveBeenCalled();
      expect(harness.open).not.toHaveBeenCalled();
    }
  );

  it("restores only the window when the daemon rejected the last page close", async () => {
    const { closeTab, reopenClosed } = await openPages([first]);
    const reopenLast = vi.spyOn(browserApi, "reopenLast");
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
    closeTab.mockRejectedValueOnce(new BrowserApiError("Offline", 500, "browser_failed"));
    const settle = await closeView();
    await settle(true);
    await waitFor(() => expect(failure).toHaveBeenCalledOnce());
    await act(async () => reopenClosed(null));
    await waitFor(() => expect(harness.reopenWindow).toHaveBeenCalledOnce());
    expect(reopenLast).not.toHaveBeenCalled();
  });

  it("keeps all pages when the next part of the list fails", async () => {
    const { closeTab, list, pages } = await openPages([first, second]);
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
    const settle = await closeView();
    list
      .mockResolvedValueOnce(browserTabPageFixture([first], { next_cursor: "next" }))
      .mockRejectedValueOnce(new BrowserApiError("Offline", 500, "browser_failed"));
    await settle(true);
    await waitFor(() => expect(failure).toHaveBeenCalledOnce());
    expect(closeTab).not.toHaveBeenCalled();
    expect(pages()).toEqual(["brw_1", "brw_2"]);
  });

  it.each([
    { reason: "a rejected close", another: false, closed: false },
    { reason: "a second view", another: true, closed: true },
  ])("keeps every page with $reason", async ({ another, closed }) => {
    const { closeTab, pages } = await openPages([first, second]);
    const settle = await closeView(another);
    await settle(closed);
    expect(closeTab).not.toHaveBeenCalled();
    expect(pages()).toEqual(["brw_1", "brw_2"]);
  });

  it("keeps later pages when the window loses the native close response", async () => {
    const { closeTab, pages } = await openPages([first, second]);
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
    closeTab.mockRejectedValueOnce(new BrowserApiError("Timeout", 504, "browser_timeout"));
    const settle = await closeView();
    await settle(true);
    await waitFor(() => expect(failure).toHaveBeenCalledOnce());
    expect(closeTab).toHaveBeenCalledOnce();
    expect(pages()).toEqual(["brw_1", "brw_2"]);
  });

  it("restores the window and the remaining pages when a page asks before leaving", async () => {
    const { closeTab, pages } = await openPages([first, second]);
    harness.open.mockResolvedValueOnce("prompt");
    closeTab.mockResolvedValueOnce({ ...first, pending_dialog: leaveQuestion });
    const settle = await closeView();
    await settle(true);
    await waitFor(() =>
      expect(harness.open).toHaveBeenCalledExactlyOnceWith({
        app: "browser",
        route: { pathname: "/browser/brw_1", search: home },
        newWindowId: expect.any(String),
      })
    );
    expect(closeTab).toHaveBeenCalledOnce();
    expect(pages()).toEqual(["brw_1", "brw_2"]);
  });

  it.each([
    { choice: "Leave", view: "prompt" },
    { choice: "Stay", view: "prompt" },
    { choice: "Leave", view: "split" },
    { choice: "Leave", view: "conflict" },
  ])("applies $choice to the pending window close only ($view)", async ({ choice, view }) => {
    const third = { ...second, tab_id: "brw_3", position: 3 };
    const { client, closeTab, list } = await openPages([first, second, third]);
    const asking = { ...first, runtime: "desktop", pending_dialog: leaveQuestion };
    const response = createDeferred<BrowserTab>();
    closeTab.mockReturnValueOnce(response.promise);
    harness.open.mockImplementationOnce(async ({ newWindowId }) =>
      view === "conflict" ? "other-client" : newWindowId
    );
    const settle = await closeView();
    await settle(true);
    await waitFor(() => expect(closeTab).toHaveBeenCalledOnce());
    expect(harness.open).not.toHaveBeenCalled();
    await act(async () => response.resolve(asking));
    await waitFor(() => expect(harness.open).toHaveBeenCalledOnce());
    const prompt = {
      id: view === "conflict" ? "other-client" : harness.open.mock.calls[0]![0].newWindowId,
      app: "browser",
      route: { pathname: "/browser/brw_1", search: home },
    };
    harness.windows[prompt.id] = prompt;
    showView(prompt.id);
    if (view === "split") harness.windows.other = { ...prompt, id: "other" };
    const added = { ...third, tab_id: "brw_4", position: 4 };
    list.mockResolvedValue(browserTabPageFixture([second, { ...third, pinned: true }, added]));
    const answer = vi.spyOn(browserApi, "answerDialog").mockResolvedValue({
      action: "dialog",
      tab_id: first.tab_id,
      title: first.title,
      url: first.url,
      epoch: 2,
      ok: true,
      ...(choice === "Leave" ? { leave: "continued" as const } : {}),
    });
    render(
      <QueryClientProvider client={client}>
        <BrowserPagePrompts
          scope={scope}
          tab={asking}
          onRefresh={vi.fn()}
          onFirstPress={async () => true}
        />
      </QueryClientProvider>
    );
    await userEvent.click(screen.getByRole("button", { name: choice }));
    await waitFor(() => expect(answer).toHaveBeenCalledOnce());
    await waitFor(() =>
      expect(closeTab.mock.calls.map(([, tab]) => tab.tab_id)).toEqual(
        choice === "Leave" && view === "prompt" ? ["brw_1", "brw_2"] : ["brw_1"]
      )
    );
  });

  it("recovers the confirmed page after a lost Leave response without closing siblings", async () => {
    const { client, closeTab, list, reopenClosed, unmountWindow } = await openPages([
      first,
      second,
    ]);
    const asking = { ...first, runtime: "desktop" as const, pending_dialog: leaveQuestion };
    closeTab.mockResolvedValueOnce(asking);
    harness.open.mockImplementationOnce(async ({ newWindowId }) => newWindowId);
    const settle = await closeView();
    unmountWindow();
    await settle(true);
    await waitFor(() => expect(harness.open).toHaveBeenCalledOnce());
    const id = harness.open.mock.calls[0]![0].newWindowId as string;
    harness.windows[id] = {
      id,
      app: "browser",
      route: { pathname: "/browser/brw_1", search: home },
    };
    list.mockImplementation(async (_, filters) =>
      filters?.closed
        ? browserTabPageFixture([{ ...first, life: life + 1, closed_at: new Date().toISOString() }])
        : browserTabPageFixture([second])
    );
    vi.spyOn(browserApi, "answerDialog").mockRejectedValueOnce(new TypeError("Offline"));
    const reopen = vi
      .spyOn(browserApi, "reopenTab")
      .mockResolvedValue({ ...first, life: life + 2 });
    const refresh = vi.fn();
    render(
      <QueryClientProvider client={client}>
        <BrowserPagePrompts
          scope={scope}
          tab={asking}
          onRefresh={refresh}
          onFirstPress={async () => true}
        />
      </QueryClientProvider>
    );
    await userEvent.click(screen.getByRole("button", { name: "Leave" }));
    await waitFor(() => expect(refresh).toHaveBeenCalled());
    await act(async () => reopenClosed(id));
    await waitFor(() =>
      expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
        tab_id: first.tab_id,
        life,
      })
    );
    expect(closeTab).toHaveBeenCalledOnce();
    expect(harness.reopenWindow).not.toHaveBeenCalled();
  });

  it.each([
    { choice: "Stay", sibling: false, expected: "brw_1", early: "none" },
    { choice: "Leave", sibling: false, expected: "brw_2", early: "none" },
    { choice: "Leave", sibling: true, expected: "brw_3", early: "none" },
    { choice: "Leave", sibling: false, expected: "brw_2", early: "succeeded" },
    { choice: "Stay", sibling: false, expected: "brw_1", early: "failed" },
    { choice: "Leave", sibling: false, expected: "brw_1", early: "failed" },
    { choice: "Stay", sibling: false, expected: null, early: "succeeded" },
  ])(
    "recovers $expected in the prompt window after $choice (early Reopen: $early)",
    async ({ choice, sibling, expected, early }) => {
      const third = { ...second, tab_id: "brw_3", position: 3 };
      const { client, closeTab, list, reopenClosed, unmountWindow } = await openPages(
        sibling ? [first, second, third] : [first, second]
      );
      const asking = { ...second, runtime: "desktop", pending_dialog: leaveQuestion };
      closeTab.mockResolvedValueOnce(undefined).mockResolvedValueOnce(asking);
      const opening = createDeferred<string>();
      harness.open.mockReturnValueOnce(opening.promise);
      const reopen = vi
        .spyOn(browserApi, "reopenTab")
        .mockResolvedValue({ ...first, tab_id: expected ?? first.tab_id, life: life + 2 });
      const settle = await closeView();
      unmountWindow();
      await settle(true);
      await waitFor(() => expect(harness.open).toHaveBeenCalledOnce());
      const id = harness.open.mock.calls[0]![0].newWindowId as string;
      if (early !== "none") {
        if (early === "failed") {
          vi.spyOn(toast, "error").mockReturnValue("failure");
          reopen.mockRejectedValueOnce(new BrowserApiError("Offline", 500, "browser_failed"));
        } else {
          reopen.mockResolvedValueOnce({ ...first, life: life + 2 });
        }
        await act(async () => reopenClosed(null));
        expect(harness.reopenWindow).toHaveBeenCalledOnce();
      }
      harness.windows[id] = {
        id,
        app: "browser",
        route: { pathname: "/browser/brw_2", search: home },
      };
      await act(async () => opening.resolve(id));
      if (early !== "none") {
        await waitFor(() =>
          expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
            tab_id: first.tab_id,
            life,
          })
        );
        await waitFor(() => expect(browserWindowsStore.getSnapshot().context.restoring).toBeNull());
        reopen.mockClear();
      }
      list.mockResolvedValue(browserTabPageFixture(sibling ? [third] : []));
      vi.spyOn(browserApi, "answerDialog").mockResolvedValue({
        action: "dialog",
        tab_id: second.tab_id,
        title: second.title,
        url: second.url,
        epoch: 2,
        ok: true,
        ...(choice === "Leave" ? { leave: "continued" as const } : {}),
      });
      render(
        <QueryClientProvider client={client}>
          <BrowserPagePrompts
            scope={scope}
            tab={asking}
            onRefresh={vi.fn()}
            onFirstPress={async () => true}
          />
        </QueryClientProvider>
      );
      await userEvent.click(screen.getByRole("button", { name: choice }));
      await act(async () => reopenClosed(id));
      if (expected === null) {
        expect(reopen).not.toHaveBeenCalled();
      } else {
        await waitFor(() =>
          expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
            tab_id: expected,
            life,
          })
        );
      }
      if (early === "failed") {
        await waitFor(() =>
          expect(harness.navigate).toHaveBeenLastCalledWith(
            id,
            { pathname: "/browser/brw_1", search: home },
            "replace"
          )
        );
      }
      expect(harness.reopenWindow).toHaveBeenCalledTimes(early === "none" ? 0 : 1);
    }
  );

  it("removes a page at once, returns it when the daemon refuses, and closes it on Retry", async () => {
    const agent = { ...first, control: { ...page.control, owner: "agent:s1" } };
    const { closeTab, list, client, pages, current } = await openPages([agent, second]);
    const answer = createDeferred<undefined>();
    closeTab.mockReturnValueOnce(answer.promise);
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");

    act(() => current().onCloseTabs?.([agent]));
    expect(pages()).toEqual(["brw_2"]);
    expect(harness.navigate).toHaveBeenLastCalledWith(
      "browser",
      { pathname: "/browser/brw_2", search: home },
      "replace"
    );
    expect(closeTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), agent);
    expect(screen.queryByRole("dialog")).toBeNull();

    await act(async () => answer.reject(new BrowserApiError("Offline", 500, "browser_failed")));
    await waitFor(() => expect(pages()).toEqual(["brw_1", "brw_2"]));
    expect(failure).toHaveBeenCalledOnce();

    act(() => failure.mock.calls[0]?.[1]?.action?.onClick());
    await waitFor(() => expect(closeTab).toHaveBeenCalledTimes(2));
    // A list read before the close still names the page. Only its next life shows it again.
    await act(() => client.refetchQueries({ queryKey: browserKeys.tabs(scope) }));
    expect(pages()).toEqual(["brw_2"]);
    expect(failure).toHaveBeenCalledOnce();
    list.mockResolvedValue(browserTabPageFixture([{ ...agent, life: life + 1 }, second]));
    await act(() => client.refetchQueries({ queryKey: browserKeys.tabs(scope) }));
    await waitFor(() => expect(pages()).toEqual(["brw_1", "brw_2"]));
  });

  it("shows a failed close in the view of its Browser until a retry or a dismiss", async () => {
    const { closeTab, pages, current } = await openPages([first, second], { bar: true });
    closeTab.mockRejectedValue(new BrowserApiError("Offline", 500, "browser_failed"));
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");

    act(() => current().onCloseTabs?.([second]));
    expect(await screen.findByRole("alert")).toHaveTextContent("brw_2");
    expect(pages()).toEqual(["brw_1", "brw_2"]);

    const again = createDeferred<undefined>();
    closeTab.mockReturnValueOnce(again.promise);
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(closeTab).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(pages()).toEqual(["brw_1"]);

    await act(async () => again.reject(new BrowserApiError("Offline", 500, "browser_failed")));
    await userEvent.click(await screen.findByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(pages()).toEqual(["brw_1", "brw_2"]);
    expect(failure).not.toHaveBeenCalled();
  });

  it("reports the last page outside the window that closes with it", async () => {
    const { closeTab, current } = await openPages([first], { bar: true });
    closeTab.mockRejectedValue(new BrowserApiError("Offline", 500, "browser_failed"));
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
    await act(async () => current().onClose?.());
    await waitFor(() => expect(failure).toHaveBeenCalledOnce());
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("returns a page that asks before it closes, and shows it with its question", async () => {
    const { client, closeTab, pages, present, current } = await openPages([first, second]);
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
    const answer = createDeferred<BrowserTab>();
    closeTab.mockReturnValueOnce(answer.promise);
    act(() => current().onCloseTabs?.([first]));
    expect(pages()).toEqual(["brw_2"]);
    present({ shown: true, pathname: "/browser/brw_2" });
    harness.navigate.mockClear();

    const asking = { ...first, pending_dialog: leaveQuestion };
    await act(async () => answer.resolve(asking));
    await waitFor(() => expect(pages()).toEqual(["brw_1", "brw_2"]));
    expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
      "browser",
      { pathname: "/browser/brw_1", search: home },
      "replace"
    );
    expect(client.getQueryData(browserKeys.tab(scope, first.tab_id))).toEqual(asking);
    expect(failure).not.toHaveBeenCalled();
  });

  it("opens the window again when its last page asks before it closes", async () => {
    const { closeTab, reopenClosed, current } = await openPages([first]);
    const failure = vi.spyOn(toast, "error").mockReturnValue("failure");
    const reopenLast = vi.spyOn(browserApi, "reopenLast");
    closeTab.mockResolvedValueOnce({ ...first, pending_dialog: leaveQuestion });
    await act(async () => current().onClose?.());
    await waitFor(() =>
      expect(harness.open).toHaveBeenCalledExactlyOnceWith({
        app: "browser",
        route: { pathname: "/browser/brw_1", search: home },
      })
    );
    expect(failure).not.toHaveBeenCalled();
    // The page did not close, so Reopen does not look for it.
    await act(async () => reopenClosed(null));
    expect(reopenLast).not.toHaveBeenCalled();
  });

  it("goes to the next page of the strip when pages share a position", async () => {
    const { position } = first;
    const { current } = await openPages([
      first,
      { ...second, tab_id: "brw_3", position },
      { ...second, position },
    ]);
    act(() => current().onCloseTabs?.([first]));
    expect(harness.navigate).toHaveBeenLastCalledWith(
      "browser",
      { pathname: "/browser/brw_2", search: home },
      "replace"
    );
  });

  it("closes a sleeping page in the moment after its selection", async () => {
    const asleep: BrowserTab = { ...second, state: "dormant" };
    const { closeTab, pages, current } = await openPages([first, asleep]);
    const wake = createDeferred<BrowserTab>();
    const get = vi.spyOn(browserApi, "get").mockReturnValue(wake.promise);
    act(() => {
      current().onOpenTab(asleep.tab_id);
      current().onCloseTabs?.([asleep]);
    });
    expect(get).toHaveBeenCalledOnce();
    expect(closeTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), asleep);
    expect(pages()).toEqual(["brw_1"]);
    await act(async () => wake.resolve({ ...asleep, state: "ready" }));
    expect(pages()).toEqual(["brw_1"]);
  });

  it("closes the window with its last page and returns both on Reopen", async () => {
    const { closeTab, reopenClosed, current } = await openPages([first]);
    const reopenTab = vi
      .spyOn(browserApi, "reopenTab")
      .mockResolvedValue({ ...first, life: life + 1 });
    const answer = createDeferred<undefined>();
    closeTab.mockReturnValueOnce(answer.promise);
    await act(async () => current().onClose?.());
    expect(closeTab).toHaveBeenCalledOnce();
    expect(harness.close).toHaveBeenCalledExactlyOnceWith("browser");
    expect(harness.navigate).not.toHaveBeenCalled();

    // The daemon must finish the exact close before the client asks for that page.
    await act(async () => reopenClosed(null));
    expect(reopenTab).not.toHaveBeenCalled();
    await act(async () => answer.resolve(undefined));
    await waitFor(() =>
      expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
        "browser",
        { pathname: "/browser/brw_1", search: home },
        "replace"
      )
    );
    expect(reopenTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
      tab_id: first.tab_id,
      life: first.life,
    });
    expect(harness.reopenWindow).toHaveBeenCalledOnce();
    expect(harness.open).not.toHaveBeenCalled();
  });

  it("restores a page in the background after a selection during its close", async () => {
    const { closeTab, reopenClosed, current, unmountWindow } = await openPages([first]);
    const response = createDeferred<undefined>();
    closeTab.mockReturnValueOnce(response.promise);
    const reopen = vi
      .spyOn(browserApi, "reopenTab")
      .mockResolvedValue({ ...first, life: life + 2 });
    await act(async () => current().onClose?.());
    unmountWindow();
    await act(async () => reopenClosed(null));
    expect(reopen).not.toHaveBeenCalled();
    harness.windows.browser = {
      id: "browser",
      app: "browser",
      route: { pathname: "/browser/brw_2", search: home },
    };
    await act(async () => response.resolve(undefined));
    await waitFor(() =>
      expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
        tab_id: first.tab_id,
        life,
      })
    );
    expect(harness.navigate).not.toHaveBeenCalled();
    expect(harness.open).not.toHaveBeenCalled();
  });

  it("keeps the new page selected while the window waits for its original page", async () => {
    const { reopenClosed, current, unmountWindow } = await openPages([first]);
    const response = createDeferred<BrowserTab>();
    const reopen = vi.spyOn(browserApi, "reopenTab").mockReturnValueOnce(response.promise);
    await act(async () => current().onClose?.());
    unmountWindow();
    await act(async () => reopenClosed(null));
    await waitFor(() => expect(reopen).toHaveBeenCalledOnce());
    harness.windows.browser = {
      id: "browser",
      app: "browser",
      route: { pathname: "/browser/brw_2", search: home },
    };
    await act(async () => response.resolve({ ...first, life: life + 2 }));
    expect(harness.navigate).not.toHaveBeenCalled();
    expect(harness.open).not.toHaveBeenCalled();
  });

  it("returns the last closed window when its Browser has no page to return", async () => {
    const { reopenClosed, current } = await openPages([first]);
    const reopenTab = vi
      .spyOn(browserApi, "reopenTab")
      .mockRejectedValue(new BrowserApiError("Removed", 404, "browser_tab_not_reopenable"));
    await act(async () => current().onClose?.());
    expect(harness.reopenWindow).not.toHaveBeenCalled();
    reopenClosed(null);
    expect(harness.reopenWindow).toHaveBeenCalledOnce();
    await waitFor(() => expect(reopenTab).toHaveBeenCalledOnce());
    expect(harness.open).not.toHaveBeenCalled();
  });

  it.each([
    { place: "project", there: { desktop: "ws_b" }, back: { desktop: "ws_a" } },
    { place: "profile", there: { profile: "home" }, back: { profile: "work" } },
  ])("keeps Reopen out of a Browser that closed in another $place", async ({ there, back }) => {
    const { reopenClosed, current } = await openPages([first]);
    const reopenTab = vi
      .spyOn(browserApi, "reopenTab")
      .mockResolvedValue({ ...first, life: life + 1 });
    await act(async () => current().onClose?.());

    Object.assign(harness, there);
    reopenClosed(null);
    expect(harness.reopenWindow).toHaveBeenCalledOnce();

    Object.assign(harness, back);
    reopenClosed(null);
    await waitFor(() =>
      expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
        "browser",
        { pathname: "/browser/brw_1", search: home },
        "replace"
      )
    );
    expect(reopenTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), {
      tab_id: first.tab_id,
      life: first.life,
    });
    expect(harness.reopenWindow).toHaveBeenCalledTimes(2);
    expect(harness.open).not.toHaveBeenCalled();
  });

  it("closes the window before its last page, and shows a page that arrives when it stays", async () => {
    const { client, list, closeTab, pages, current } = await openPages([first]);
    const answer = createDeferred<boolean>();
    harness.close.mockReturnValueOnce(answer.promise);
    act(() => current().onClose?.());
    act(() => current().onClose?.());
    expect(harness.close).toHaveBeenCalledExactlyOnceWith("browser");
    // The daemon changes the layout when a page on screen closes, and then refuses the window.
    expect(closeTab).not.toHaveBeenCalled();

    list.mockResolvedValue(browserTabPageFixture([first, second]));
    await act(() => client.refetchQueries({ queryKey: browserKeys.tabs(scope) }));
    await waitFor(() => expect(pages()).toEqual(["brw_1", "brw_2"]));
    // The window shows a new route at once, before the daemon answers.
    harness.navigate.mockImplementationOnce((_windowId: string, route: { pathname: string }) => {
      harness.pathname = route.pathname;
    });
    await act(async () => answer.resolve(false));
    expect(closeTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), first);
    expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
      "browser",
      { pathname: "/browser/brw_2", search: home },
      "replace"
    );
  });

  it("closes the last page and shows Start when its window cannot close", async () => {
    const { closeTab, current } = await openPages([first]);
    harness.close.mockResolvedValue(false);
    await act(async () => current().onClose?.());
    expect(closeTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), first);
    expect(harness.navigate).toHaveBeenLastCalledWith(
      "browser",
      { pathname: "/browser", search: home },
      "replace"
    );
  });

  it("closes a linked page that the list of its Browser does not name yet", async () => {
    const { client, closeTab, current } = await openPages([]);
    await waitFor(() => expect(client.isFetching()).toBe(0));
    act(() => {
      client.setQueryData(browserKeys.tab(scope, first.tab_id), first);
    });
    await act(async () => current().onClose?.());
    expect(closeTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), first);
    expect(harness.close).toHaveBeenCalledExactlyOnceWith("browser");
  });

  it("returns the last closed page to the Browser on screen", async () => {
    const { reopenClosed } = await openPages([first]);
    vi.spyOn(browserApi, "reopenLast").mockResolvedValue(second);
    reopenClosed("browser");
    await waitFor(() =>
      expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
        "browser",
        { pathname: "/browser/brw_2", search: home },
        "replace"
      )
    );
    expect(harness.reopenWindow).not.toHaveBeenCalled();
  });

  it("shows the next page when the daemon closes the one on screen", async () => {
    const { client, list } = await openPages([first, second]);
    list.mockResolvedValue(browserTabPageFixture([second]));
    await act(() => client.refetchQueries({ queryKey: browserKeys.tabs(scope) }));
    await waitFor(() =>
      expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
        "browser",
        { pathname: "/browser/brw_2", search: home },
        "replace"
      )
    );
    expect(harness.close).not.toHaveBeenCalled();
  });

  describe("with a pop-up of its middle page", () => {
    const paths = () => harness.navigate.mock.calls.map(([, route]) => route.pathname);
    const refused = () =>
      new BrowserApiError(
        "Tab closed.",
        404,
        "browser_tab_not_found",
        undefined,
        "navigation_blocked"
      );
    async function followPopup({ direct = false } = {}) {
      const third: BrowserTab = { ...page, tab_id: "brw_3", life, position: 3 };
      const popup: BrowserTab = { ...page, tab_id: "brw_9", life, position: 2.5 };
      const view = await openPages([first, second, third]);
      const readList = async (...tabs: BrowserTab[]) => {
        view.list.mockResolvedValue(browserTabPageFixture(tabs));
        await act(() => view.client.refetchQueries({ queryKey: browserKeys.tabs(scope) }));
        await waitFor(() => expect(view.pages()).toEqual(tabs.map(tab => tab.tab_id)));
      };
      const readPage = () =>
        act(async () => {
          await view.client.prefetchQuery(browserQueries.tab(scope, popup.tab_id));
          // The query tells its views in a later timer, so an earlier check proves nothing.
          await new Promise(resolve => setTimeout(resolve));
        });
      view.present({ shown: true, pathname: "/browser/brw_2" });
      if (!direct) {
        act(() => view.current().onOpenPopup?.(popup.tab_id, second.tab_id));
        expect(paths()).toEqual(["/browser/brw_9"]);
        harness.navigate.mockClear();
      }
      view.present({ shown: true, pathname: "/browser/brw_9" });
      return { ...view, third, popup, readList, readPage };
    }

    it("returns to the opener when the daemon blocks the pop-up before a list names it", async () => {
      const { third, readList, readPage } = await followPopup();
      const get = vi.spyOn(browserApi, "get").mockResolvedValue({ ...second, tab_id: "brw_9" });
      // This list can be older than the pop-up, so it does not prove a close.
      await readList(first, second, third);
      await readPage();
      expect(paths()).toEqual([]);
      get.mockRejectedValue(refused());
      await readPage();
      expect(paths()).toEqual(["/browser/brw_2"]);
    });

    it.each([
      { opener: "is open", open: ["brw_1", "brw_2", "brw_3"], next: "/browser/brw_2" },
      { opener: "closed too", open: ["brw_1", "brw_3"], next: "/browser/brw_3" },
    ])("follows a listed pop-up that closes itself when its opener $opener", async view => {
      const { third, popup, readList } = await followPopup();
      await readList(first, second, popup, third);
      await readList(...[first, second, third].filter(tab => view.open.includes(tab.tab_id)));
      expect(paths()).toEqual([view.next]);
    });

    it("returns to the opener when the operator closes the pop-up", async () => {
      const { third, popup, readList, closeTab, current } = await followPopup();
      await readList(first, second, popup, third);
      await act(async () => current().onClose?.());
      expect(closeTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), popup);
      // The route of this test does not follow, so the shorter list can select the page again.
      expect(new Set(paths())).toEqual(new Set(["/browser/brw_2"]));
    });

    it("shows the neighbor when the window showed another page after the opener", async () => {
      const { third, popup, readList, present } = await followPopup();
      await readList(first, second, popup, third);
      present({ shown: true, pathname: "/browser/brw_1" });
      present({ shown: true, pathname: "/browser/brw_9" });
      await readList(first, second, third);
      expect(paths()).toEqual(["/browser/brw_3"]);
    });

    it("returns to the opener when the desktop app selected the pop-up first", async () => {
      // A window that shows a page has the project in its route, as the selection writes it.
      harness.filters = { workspace: scope.workspaceId };
      const { third, popup, readList, present, current } = await followPopup({ direct: true });
      present({ shown: true, pathname: "/browser/brw_2" });
      act(() =>
        browserWindowsStore.trigger.pageRevealed({
          windowId: "browser",
          tabId: popup.tab_id,
          pathname: "/browser/brw_2",
          openerId: second.tab_id,
        })
      );
      expect(current().activeTabId).toBe(popup.tab_id);
      await readList(first, second, popup, third);
      await readList(first, second, third);
      // The route names the opener still, so the window returns without a new route.
      await waitFor(() => expect(current().activeTabId).toBe(second.tab_id));
      expect(paths()).toEqual([]);
    });

    it("keeps a direct link to a blocked pop-up", async () => {
      const { readPage } = await followPopup({ direct: true });
      vi.spyOn(browserApi, "get").mockRejectedValue(refused());
      await readPage();
      expect(paths()).toEqual([]);
    });
  });

  it.each([
    { name: "keeps a link to a page", closed: "brw_2", fresh: false, next: [] },
    { name: "keeps a link to a page of a fresh list", closed: "brw_2", fresh: true, next: [] },
    { name: "leaves its own page", closed: "brw_1", fresh: false, next: ["/browser/brw_2"] },
  ])("$name that closed while the window was hidden", async ({ closed, fresh, next }) => {
    const { client, list, pages, present } = await openPages([first, second], { fresh });
    await waitFor(() => expect(client.isFetching()).toBe(0));
    present({ shown: false });
    const open = [first, second].filter(tab => tab.tab_id !== closed);
    list.mockResolvedValue(browserTabPageFixture(open));
    present({ shown: true, pathname: "/browser/" + closed });
    await waitFor(() => expect(pages()).toEqual(open.map(tab => tab.tab_id)));
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(harness.navigate.mock.calls.map(([, route]) => route.pathname)).toEqual(next);
  });

  it.each([
    { name: "that mounted", returns: false, shown: "brw_1", next: "brw_2" },
    { name: "that returned with another page", returns: true, shown: "brw_2", next: "brw_1" },
  ])("shows the next page in a window $name on a fresh list", async ({ returns, shown, next }) => {
    const { client, list, present } = await openPages([first, second], { fresh: true });
    await waitFor(() => expect(client.isFetching()).toBe(0));
    if (returns) {
      present({ shown: false });
      present({ shown: true, pathname: "/browser/" + shown });
      await waitFor(() => expect(client.isFetching()).toBe(0));
    }
    expect(harness.navigate).not.toHaveBeenCalled();
    list.mockResolvedValue(
      browserTabPageFixture([first, second].filter(tab => tab.tab_id === next))
    );
    await act(() => client.refetchQueries({ queryKey: browserKeys.tabs(scope) }));
    await waitFor(() =>
      expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
        "browser",
        { pathname: "/browser/" + next, search: home },
        "replace"
      )
    );
  });
});

describe("Keys of a Browser window (UT-023)", () => {
  const registry = (bindings: Record<string, string[]>, unavailable: string[] = []) =>
    paletteRegistryFixture(
      Object.entries(bindings).map(([id, chords]) =>
        resolvedPaletteCommand({
          id,
          title: id,
          bindings: chords,
          available: !unavailable.includes(id),
        })
      )
    );
  // Other tests close pages of a lower life, and a client remembers them.
  const live: BrowserTab = { ...page, life: 5000 };
  const key = (code: string, init: KeyboardEventInit = { metaKey: true }) =>
    new KeyboardEvent("keydown", {
      key: code === "BracketLeft" ? "[" : code.slice(-1).toLowerCase(),
      code,
      ...init,
    });

  it("reads each chord from the keymap of the moment", () => {
    let keymap = registry(
      {
        "window.close": ["meta+KeyW"],
        "desktop.create": ["meta+shift+KeyN"],
        "window.tab.jump.1": ["meta+Digit1"],
        "window.nav.back": ["meta+BracketLeft"],
        "palette.open": ["meta+KeyK"],
        "sidebar.toggle": ["meta+KeyB"],
        "layout.undo": ["meta+KeyZ"],
        "session.new": ["meta+KeyN"],
      },
      ["session.new"]
    );
    const { result, rerender } = renderHook(
      () => useBrowserWindowKeys({ active: true, onStep: vi.fn() }),
      {
        wrapper: ({ children }) => (
          <CmdPaletteRegistryProvider registry={keymap}>{children}</CmdPaletteRegistryProvider>
        ),
      }
    );
    const kind = (event: KeyboardEvent) => result.current(event)?.kind;
    expect(kind(key("KeyW"))).toBe("reserved");
    expect(kind(key("KeyN", { metaKey: true, shiftKey: true }))).toBe("reserved");
    expect(kind(key("Digit1"))).toBe("reserved");
    expect(kind(key("BracketLeft"))).toBe("back");
    expect(kind(key("BracketRight", { key: "[", metaKey: true }))).toBe("back");
    expect(kind(key("BracketLeft", { key: "]", metaKey: true }))).toBeUndefined();
    expect(kind(key("KeyK"))).toBe("page-first");
    expect(kind(key("KeyB"))).toBe("page-first");
    // Undo belongs to the page, and so does a chord whose command cannot run.
    expect(kind(key("KeyZ"))).toBeUndefined();
    expect(kind(key("KeyN"))).toBeUndefined();

    const run = vi.fn();
    onTestFinished(subscribePaletteCommands(run));
    result.current(key("KeyK"))?.run();
    expect(run).toHaveBeenCalledExactlyOnceWith("palette.open");

    keymap = registry({ "window.close": ["meta+KeyK"], "palette.open": ["meta+KeyJ"] });
    rerender();
    expect(kind(key("KeyK"))).toBe("reserved");
    expect(kind(key("KeyJ"))).toBe("page-first");
    expect(kind(key("KeyW"))).toBeUndefined();
  });

  it("gives the desktop app the keys that a page does not get, or gets first", () => {
    const setKeymap = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("compozyDesktop", { browser: { on: () => () => {}, setKeymap } });
    onTestFinished(() => {
      vi.unstubAllGlobals();
    });
    let keymap = registry({
      "window.close": ["meta+KeyW"],
      "palette.open": ["meta+KeyK"],
      "layout.undo": ["meta+KeyZ"],
    });
    const { rerender } = renderHook(() => useBrowserWindowKeys({ active: true, onStep: vi.fn() }), {
      wrapper: ({ children }) => (
        <CmdPaletteRegistryProvider registry={keymap}>{children}</CmdPaletteRegistryProvider>
      ),
    });
    const meta = { alt: false, control: false, meta: true, shift: false };
    const sent = () => setKeymap.mock.lastCall?.[0];
    expect(sent()).toEqual(
      expect.arrayContaining([
        { ...meta, code: "KeyW", page: false },
        { ...meta, code: "KeyK", page: true },
        { ...meta, code: "ArrowRight", alt: true, page: false },
        { ...meta, key: "l", page: false },
        { ...meta, key: "+", shift: true, page: false },
      ])
    );
    // An editing key belongs to the page.
    expect(sent()).not.toContainEqual(expect.objectContaining({ code: "KeyZ" }));
    rerender();
    expect(setKeymap).toHaveBeenCalledOnce();

    keymap = registry({ "window.close": ["meta+KeyK"] });
    rerender();
    expect(sent()).toContainEqual({ ...meta, code: "KeyK", page: false });
    expect(sent()).not.toContainEqual(expect.objectContaining({ code: "KeyW" }));
  });

  it("shows the next and the previous page with ⌥⌘ and an arrow, around the ends", async () => {
    const pages = ["brw_1", "brw_2", "brw_3"].map((tab_id, position) => ({
      ...live,
      tab_id,
      position,
    }));
    await openPages(pages);
    const arrow = (code: string) =>
      fireEvent.keyDown(document.body, { key: code, code, metaKey: true, altKey: true });
    const shown = () => harness.navigate.mock.lastCall?.[1].pathname;
    expect(arrow("ArrowRight")).toBe(false);
    expect(shown()).toBe("/browser/brw_2");
    arrow("ArrowLeft");
    expect(shown()).toBe("/browser/brw_3");
  });

  it("steps from the Start of All projects to a page in the Browser of its project", async () => {
    harness.allProjects = true;
    vi.mocked(browserApi.list).mockResolvedValue(
      browserTabPageFixture([
        { ...live, workspace_id: "ws_b" },
        { ...live, tab_id: "brw_2", position: 1, workspace_id: "@user" },
      ])
    );
    mount("/browser");
    const step = (code: string) =>
      fireEvent.keyDown(document.body, { key: code, code, metaKey: true, altKey: true });
    await waitFor(() => {
      step("ArrowRight");
      expect(harness.userRetarget).toHaveBeenLastCalledWith("browser", {
        app: "browser",
        instanceKey: "remote-a:ws_b",
        route: {
          pathname: "/browser/brw_1",
          search: { workspace: "ws_b", computer: "remote-a" },
        },
      });
    });
    step("ArrowLeft");
    expect(harness.userRetarget).toHaveBeenLastCalledWith("browser", {
      app: "browser",
      instanceKey: "remote-a:@user",
      route: {
        pathname: "/browser/brw_2",
        search: { workspace: "@user", computer: "remote-a" },
      },
    });
    expect(harness.open).not.toHaveBeenCalled();
    expect(harness.navigate).not.toHaveBeenCalled();
  });

  it("keeps ⌘R away from CompozyOS on Start and only in the focused window", () => {
    mount("/browser");
    const reload = () =>
      fireEvent.keyDown(document.body, { key: "r", code: "KeyR", metaKey: true });
    expect(reload()).toBe(false);
    cleanup();
    harness.focusedId = "local";
    mount("/browser");
    expect(reload()).toBe(true);
  });

  it("opens a new page as Start of the same Browser and asks for its address", async () => {
    await openPages([live]);
    expect(browserWindowCommands("browser")?.newPage()).toBe(true);
    expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
      "browser",
      { pathname: "/browser", search: home },
      "replace"
    );
    expect(harness.open).not.toHaveBeenCalled();
  });

  it("returns the focus to the address when Start is already on screen", async () => {
    harness.renderTab = true;
    mount("/browser");
    const address = await screen.findByRole("combobox", { name: "Address" });
    act(() => address.blur());
    act(() => void browserWindowCommands("browser")?.newPage());
    expect(address).toHaveFocus();
  });
});

describe("The tab strip of a Browser window", () => {
  const search = { workspace: "ws_a", computer: "remote-a" };
  // A client remembers the tabs that it closed and the groups that it folded.
  let life = 1000;
  let group: BrowserTab["group"];
  const pageTab = (id: string, title: string, fields: Partial<BrowserTab> = {}): BrowserTab => ({
    ...page,
    tab_id: id,
    title,
    life,
    ...fields,
  });
  beforeEach(() => {
    life += 10;
    group = { key: "agent:reviewer-" + life, label: "Checkout reviewer", color: 2, order: 1 };
  });

  function openWindow(tabs: BrowserTab[], closed: BrowserTab[] = []) {
    harness.renderTab = true;
    harness.pathname = "/browser/brw_1";
    vi.mocked(browserApi.list).mockImplementation(async (_scope, filters) =>
      browserTabPageFixture(filters?.closed ? closed : tabs)
    );
    vi.spyOn(browserApi, "get").mockResolvedValue(tabs[0] ?? page);
    vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <TopbarSlotProvider>
          <Topbar title="Browser" />
          <BrowserWindow windowId="browser" />
        </TopbarSlotProvider>
      </QueryClientProvider>
    );
    return screen.findByRole("tab", { name: "Checkout" });
  }
  const tab = (name: string | RegExp) => screen.getByRole("tab", { name });
  const inTab = (name: string | RegExp, action: string) =>
    within(tab(name).closest<HTMLElement>("[data-tab-id]")!).getByRole("button", { name: action });
  async function choose(target: HTMLElement, action: string) {
    fireEvent.contextMenu(target);
    await userEvent.click(await screen.findByRole("menuitem", { name: action }));
  }

  it("closes a tab with one click or a middle click, and returns the one that stays open", async () => {
    const orders = pageTab("brw_2", "Orders", { position: 1 });
    const rates = pageTab("brw_3", "Rates", { position: 2 });
    const closeTab = vi.spyOn(browserApi, "closeTab").mockResolvedValue(undefined);
    await openWindow([pageTab("brw_1", "Checkout"), orders, rates]);
    fireEvent(tab("Rates"), new MouseEvent("auxclick", { bubbles: true, button: 1 }));
    expect(screen.queryByRole("tab", { name: "Rates" })).toBeNull();
    expect(closeTab).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), rates);

    closeTab.mockRejectedValueOnce(new BrowserApiError("Offline", 500, "browser_failed"));
    await userEvent.click(inTab("Orders", "Close tab"));
    expect(await screen.findByText(/Orders.*could not close/)).toBeVisible();
    expect(tab("Orders")).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(screen.queryByRole("tab", { name: "Orders" })).toBeNull());
    expect(screen.queryByText(/could not close/)).toBeNull();
    expect(harness.navigate).not.toHaveBeenCalled();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("folds a group in this client and closes it in one request, in strip order", async () => {
    // The daemon lists tabs by id. Their place in the strip is different.
    const receipt = pageTab("brw_10", "Receipt", { group, position: 2 });
    const payment = pageTab("brw_11", "Payment", { group, position: 1 });
    const closeTabs = vi.spyOn(browserApi, "closeTabs").mockResolvedValue([]);
    await openWindow([pageTab("brw_1", "Checkout"), receipt, payment]);
    const name = screen.getByRole("button", { name: "Checkout reviewer, 2 tabs" });
    await userEvent.click(name);
    expect(name).toHaveAttribute("aria-expanded", "false");
    expect(screen.getAllByRole("tab")).toHaveLength(1);
    await choose(name, "Close group");
    await waitFor(() =>
      expect(screen.queryByRole("group", { name: /Checkout reviewer/ })).toBeNull()
    );
    expect(closeTabs).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), [
      payment,
      receipt,
    ]);
    expect(tab("Checkout")).toBeVisible();
  });

  it("opens the page on screen in a split and gives this window the next page", async () => {
    await openWindow([pageTab("brw_1", "Checkout"), pageTab("brw_2", "Orders", { position: 1 })]);
    await choose(tab("Checkout"), "Open in split");
    expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
      "browser",
      { pathname: "/browser/brw_2", search },
      "replace"
    );
    expect(harness.open).toHaveBeenCalledExactlyOnceWith({
      app: "browser",
      route: { pathname: "/browser/brw_1", search },
      forceNewInstance: true,
      placement: "split",
    });
  });

  it("sends a mute to the project of the tab and reports a refusal", async () => {
    const audible = pageTab("brw_2", "Radio", { position: 1, audible: true, workspace_id: "ws_b" });
    const refused = vi.spyOn(toast, "error").mockReturnValue("failure");
    const update = vi
      .spyOn(browserApi, "updateTab")
      .mockRejectedValue(new BrowserApiError("Offline", 500, "browser_failed"));
    await openWindow([pageTab("brw_1", "Checkout"), audible]);
    await userEvent.click(inTab(/^Radio/, "Mute tab"));
    expect(update).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ ...scope, workspaceId: "ws_b" }),
      "brw_2",
      { muted: true }
    );
    await waitFor(() => expect(refused).toHaveBeenCalledOnce());
    expect(harness.navigate).not.toHaveBeenCalled();
  });

  it("returns a closed page from All tabs and shows it", async () => {
    const receipt = pageTab("brw_9", "Receipt", { closed_at: "2026-12-22T04:00:00Z" });
    const reopen = vi.spyOn(browserApi, "reopenTab").mockResolvedValue(receipt);
    await openWindow([pageTab("brw_1", "Checkout")], [receipt]);
    await userEvent.click(screen.getByRole("button", { name: "All tabs" }));
    const recent = await screen.findByRole("region", { name: "Recently closed" });
    await userEvent.click(within(recent).getByRole("button", { name: /Receipt/ }));
    await waitFor(() =>
      expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
        "browser",
        { pathname: "/browser/brw_9", search },
        "replace"
      )
    );
    expect(reopen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), "brw_9");
  });
});
