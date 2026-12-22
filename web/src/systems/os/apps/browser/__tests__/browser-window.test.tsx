// The OS controller maps window routes to Browser modes and preserves the window's scope on actions.
import { settingsKeys } from "@/systems/settings";
import { sessionScopedDetailOptions, type SessionPayload } from "@/systems/session";
import * as sessionOwnerApi from "@/systems/session/adapters/session-owner-api";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { themePreferenceStore } from "@/systems/theme";
import { workspaceKeys, windowDataScope } from "@/systems/workspace";
import { toast } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { OsWindow } from "../../../lib/os-types";
import { browserCloseGuard } from "../browser-window-close";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createDeferred } from "@/test/event-recorder";

import {
  BrowserApiError,
  browserApi,
  browserKeys,
  type BrowserTab,
  type BrowserWindowOptions,
} from "@/systems/browser";
import {
  browserTabFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";
import { matchBrowserInstance } from "../../../lib/app-catalog";
import { browserTabTarget, subscribeBrowserTabOpen } from "../../../lib/browser-open-target";
import { BrowserWindow } from "../browser-window";

const harness = vi.hoisted(() => ({
  pathname: "/browser",
  open: vi.fn(),
  close: vi.fn(),
  focus: vi.fn(),
  navigate: vi.fn(),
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
  useProfileReadScope: () => ({ destination: "work", aggregate: harness.aggregate }),
}));
vi.mock("../../../hooks/use-os-shell", () => ({
  useOsShell: () => ({
    manager: { navigateWindow: harness.navigate },
    coordinator: { userOpen: harness.open, userClose: harness.close, userFocus: harness.focus },
  }),
}));
vi.mock("../../../hooks/use-attention-jump", () => ({ useAttentionJump: () => harness.jump }));
vi.mock("../../../hooks/use-desktop", () => ({
  useDesktop: (select: (state: unknown) => unknown) =>
    select({
      windows: {
        browser: {
          id: "browser",
          app: "browser",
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
      client: { focusOrder: ["browser", "local", "review"] },
    }),
}));

const scope = { profile: "work", workspaceId: "ws_a", computerId: "remote-a" };

function cacheSession(client: QueryClient, id: string, workspaceId = scope.workspaceId) {
  const detail = sessionScopedDetailOptions(
    id,
    { profile: scope.profile },
    { computerId: scope.computerId }
  );
  client.setQueryData([...detail.queryKey], {
    id,
    workspace_id: workspaceId,
    name: "Build " + id,
    profile_name: scope.profile,
  });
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
      <BrowserWindow windowId="browser" />
    </QueryClientProvider>
  );
  return harness.app.mock.calls.at(-1)![0];
}

afterEach(() => {
  harness.hasProject = true;
  harness.directProject = false;
  harness.allProjects = false;
  harness.aggregate = false;
  harness.renderTab = false;
  harness.filters = {};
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
      expect(browserTabTarget(value)).toBeNull();
    }
  );

  it.each(["compozyDesktop", "compozyShell"])(
    "Should route valid open_tab messages from %s and unsubscribe",
    bridge => {
      const unsubscribe = vi.fn();
      const on = vi.fn((_event: string, receive: (data: Record<string, unknown>) => void) => {
        receive({ tab_id: "journal" });
        receive({ tab_id: "brw_1", workspace_id: "ws_b" });
        return unsubscribe;
      });
      vi.stubGlobal(bridge, { browser: { on } });
      const stop = subscribeBrowserTabOpen(harness.open);
      expect(on).toHaveBeenCalledExactlyOnceWith("open_tab", expect.any(Function));
      expect(harness.open).toHaveBeenCalledExactlyOnceWith({
        app: "browser",
        instanceKey: "brw_1",
        route: { pathname: "/browser/brw_1", search: { workspace: "ws_b" } },
      });
      stop?.();
      expect(unsubscribe).toHaveBeenCalledOnce();
    }
  );

  it("Should reveal the original window for a PDF without opening a second tab", async () => {
    const props = mount("/browser/brw_1");
    await props.onReveal?.();
    expect(harness.focus).toHaveBeenCalledExactlyOnceWith("browser");
    expect(harness.open).not.toHaveBeenCalled();
  });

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

  it("keeps All Projects Start and Journal unbound and routes tabs to their owners", () => {
    harness.allProjects = true;
    const props = mount("/browser");
    expect(props.workspaceId).toBe("global");
    props.onOpenTab("brw_a", "ws_a");
    props.onOpenTab("brw_b", "@user");
    props.onOpenJournal();
    expect(harness.open.mock.calls.map(([target]) => target.route)).toEqual([
      { pathname: "/browser/brw_a", search: { workspace: "ws_a", computer: "remote-a" } },
      { pathname: "/browser/brw_b", search: { workspace: "@user", computer: "remote-a" } },
      { pathname: "/browser/journal", search: { computer: "remote-a" } },
    ]);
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
    harness.navigate.mockReturnValueOnce({ accepted: true, completion: Promise.resolve(true) });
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
        expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
          "browser",
          { pathname: "/browser/brw_1", search },
          "replace"
        )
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
    expect(harness.navigate).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Project: Docs" }));
    await user.click(await screen.findByText("Checkout"));
    await waitFor(() =>
      expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
        "browser",
        { pathname: "/browser/brw_1", search: { workspace: "ws_a", computer: "remote-a" } },
        "replace"
      )
    );
    expect(list.mock.calls.map(([target]) => target.workspaceId)).toEqual(["ws_b", "ws_a"]);
    expect(get).not.toHaveBeenCalled();
    expect(harness.choose).not.toHaveBeenCalled();
  });

  it("focuses the existing Journal in the same workspace and computer", () => {
    const props = mount("/browser/journal");
    props.onOpenJournal();
    expect(harness.focus).toHaveBeenCalledExactlyOnceWith("browser");
    expect(harness.open).not.toHaveBeenCalled();
  });

  it("applies a new tab and kind to the existing scoped Journal", () => {
    harness.filters = { tabId: "brw_1", journalKind: "navigate" };
    const props = mount("/browser/journal");
    expect(props.tabId).toBe("brw_1");
    expect(props.journalKind).toBe("navigate");
    props.onOpenJournal("brw_2", "save_screenshot");
    expect(harness.navigate).toHaveBeenCalledExactlyOnceWith(
      "browser",
      {
        pathname: "/browser/journal",
        search: {
          computer: "remote-a",
          workspace: "ws_a",
          tabId: "brw_2",
          journalKind: "save_screenshot",
        },
      },
      "replace"
    );
    expect(harness.focus).toHaveBeenCalledExactlyOnceWith("browser");
    expect(harness.open).not.toHaveBeenCalled();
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
    expect(harness.open).toHaveBeenLastCalledWith(
      expect.objectContaining({ instanceKey: page.tab_id })
    );
    expect(open).not.toHaveBeenCalled();
  });

  it("Should keep the workspace and computer on linked windows", () => {
    const props = mount("/browser/brw_1");
    const search = { workspace: "ws_a", computer: "remote-a" };
    props.onOpenTab("brw_2");
    props.onOpenJournal();
    props.onOpenStart?.();
    props.onOpenSettings();
    props.onOpenVault();
    expect(harness.open.mock.calls.map(([target]) => target)).toEqual([
      { app: "browser", instanceKey: "brw_2", route: { pathname: "/browser/brw_2", search } },
      {
        app: "browser",
        instanceKey: "remote-a:ws_a:journal",
        route: { pathname: "/browser/journal", search },
      },
      {
        app: "browser",
        instanceKey: "remote-a:ws_a:start",
        route: { pathname: "/browser", search },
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

function browserView(id: string, tabId = "brw_1"): OsWindow {
  return {
    id,
    app: "browser",
    instanceKey: tabId,
    desktopId: "desktop",
    tabId: "split",
    route: { pathname: "/browser/" + tabId, search: { computer: "remote-a", workspace: "ws_a" } },
    pinned: false,
    shown: true,
    tabActive: true,
    inSplit: true,
    nodeId: null,
    navStack: [],
  };
}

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
  client.setQueryData(browserKeys.tabs(scope), {
    pages: [{ tabs: [saved], next_cursor: "" }],
    pageParams: [""],
  });
}

function closeSetup(windows: OsWindow[]) {
  const get = vi.spyOn(browserApi, "get").mockResolvedValue(page);
  const close = vi
    .spyOn(browserApi, "close")
    .mockImplementation(async (_scope, id) => ({ closed: true, tab_id: id }));
  const client = new QueryClient();
  const closeViewOnly = vi.fn<(windowId: string) => Promise<boolean>>().mockResolvedValue(true);
  const guard = browserCloseGuard({
    workspaceId: "global",
    profile: scope.profile,
    readOnly: false,
    client,
    windows: () => windows,
    active: () => true,
    closeViewOnly,
  });
  return { get, close, guard, client, closeViewOnly };
}

describe("Browser window close guard", () => {
  it("offers to close only the unbound window when owner discovery fails", async () => {
    const win = browserView("first");
    const windows = [{ ...win, route: { ...win.route, search: {} } }];
    const { get, close, guard, closeViewOnly } = closeSetup(windows);
    vi.spyOn(browserApi, "list").mockRejectedValueOnce(
      new BrowserApiError("Unavailable", 500, "browser_failed")
    );
    const notice = vi.spyOn(toast, "error");
    await expect(guard(windows, () => true)).resolves.toBe(false);
    const action = notice.mock.calls[0]?.[1]?.action;
    expect(action?.label).toBe("Close window only");
    action?.onClick();
    expect(closeViewOnly).toHaveBeenCalledExactlyOnceWith("first");
    expect(get).not.toHaveBeenCalled();
    expect(close).not.toHaveBeenCalled();
  });
  it.each(["switching", "attaching"] as const)(
    "retains the last window while the page is %s and closes it after a retry",
    async state => {
      const windows = [browserView("first")];
      const { get, close, guard, closeViewOnly } = closeSetup(windows);
      get.mockResolvedValueOnce({
        ...page,
        state,
        viewer: { can_close: false, can_drive: false, driving: false },
      });
      const notice = vi.spyOn(toast, "error");
      await expect(guard(windows, () => true)).resolves.toBe(false);
      expect(notice).toHaveBeenCalledOnce();
      expect(notice.mock.calls[0]?.[1]?.action).toBeUndefined();
      expect(closeViewOnly).not.toHaveBeenCalled();
      expect(close).not.toHaveBeenCalled();
      await expect(guard(windows, () => true)).resolves.toBe(true);
      expect(close).toHaveBeenCalledExactlyOnceWith(scope, page.tab_id, expect.any(AbortSignal));
    }
  );

  it.each([403, 404])("removes only the window after a %i preflight", async status => {
    const windows = [browserView("first")];
    const { get, close, guard } = closeSetup(windows);
    get.mockRejectedValueOnce(new BrowserApiError("Unavailable", status, "browser_failed"));
    await expect(guard(windows, () => true)).resolves.toBe(true);
    expect(close).not.toHaveBeenCalled();
  });

  it.each(["switching", "ready"] as const)(
    "retains the last window when DELETE returns 404 and the migrated tab is %s",
    async state => {
      const windows = [browserView("first")];
      const { get, close, guard, closeViewOnly } = closeSetup(windows);
      get
        .mockResolvedValueOnce({ ...page, state: "ready" })
        .mockResolvedValueOnce({ ...page, state, runtime: "desktop" })
        .mockResolvedValue({ ...page, state: "ready", runtime: "desktop" });
      close.mockRejectedValueOnce(new BrowserApiError("Unavailable", 404, "browser_tab_not_found"));
      const notice = vi.spyOn(toast, "error");
      await expect(guard(windows, () => true)).resolves.toBe(false);
      expect(get).toHaveBeenNthCalledWith(2, scope, page.tab_id, expect.any(AbortSignal));
      expect(close).toHaveBeenCalledOnce();
      expect(notice).toHaveBeenCalledOnce();
      expect(notice.mock.calls[0]?.[1]?.action).toBeUndefined();
      expect(closeViewOnly).not.toHaveBeenCalled();
      await expect(guard(windows, () => true)).resolves.toBe(true);
      expect(close).toHaveBeenCalledTimes(2);
    }
  );

  it("closes the window when a second read confirms the tab disappeared before DELETE", async () => {
    const windows = [browserView("first")];
    const { get, close, guard } = closeSetup(windows);
    const missing = new BrowserApiError("Unavailable", 404, "browser_tab_not_found");
    get.mockResolvedValueOnce(page).mockRejectedValueOnce(missing);
    close.mockRejectedValueOnce(missing);
    await expect(guard(windows, () => true)).resolves.toBe(true);
    expect(get).toHaveBeenCalledTimes(2);
    expect(close).toHaveBeenCalledOnce();
  });

  it.each([
    { method: "GET", status: 401 },
    { method: "GET", status: 500 },
    { method: "DELETE", status: 401 },
    { method: "DELETE", status: 500 },
  ])(
    "offers to close only the window after $method returns $status",
    async ({ method, status }) => {
      const windows = [browserView("first")];
      const { get, close, guard, closeViewOnly } = closeSetup(windows);
      const request = method === "GET" ? get : close;
      request.mockRejectedValueOnce(new BrowserApiError("Unavailable", status, "browser_failed"));
      const notice = vi.spyOn(toast, "error");
      await expect(guard(windows, () => true)).resolves.toBe(false);
      expect(closeViewOnly).not.toHaveBeenCalled();
      const action = notice.mock.calls[0]?.[1]?.action;
      expect(action?.label).toBe("Close window only");
      action?.onClick();
      expect(closeViewOnly).toHaveBeenCalledExactlyOnceWith("first");
      expect(close).toHaveBeenCalledTimes(method === "GET" ? 0 : 1);
    }
  );

  it.each(["GET", "DELETE"])("keeps the window on a %s conflict", async method => {
    const windows = [browserView("first")];
    const { get, close, guard, closeViewOnly } = closeSetup(windows);
    const request = method === "GET" ? get : close;
    request.mockRejectedValueOnce(new BrowserApiError("Tab busy", 409, "browser_conflict"));
    const notice = vi.spyOn(toast, "error");
    await expect(guard(windows, () => true)).resolves.toBe(false);
    expect(notice).toHaveBeenCalledOnce();
    expect(notice.mock.calls[0]?.[1]?.action).toBeUndefined();
    expect(closeViewOnly).not.toHaveBeenCalled();
  });

  it("offers a view-only close when offline and rejects a stale action", async () => {
    const windows = [browserView("first")];
    const { get, close, guard, closeViewOnly } = closeSetup(windows);
    get.mockRejectedValue(new TypeError("Failed to fetch"));
    const notice = vi.spyOn(toast, "error");
    let current = true;
    await expect(guard(windows, () => current)).resolves.toBe(false);
    const action = notice.mock.calls[0]?.[1]?.action;
    expect(action?.label).toBe("Close window only");
    expect(closeViewOnly).not.toHaveBeenCalled();
    action?.onClick();
    expect(closeViewOnly).toHaveBeenCalledExactlyOnceWith("first");
    current = false;
    action?.onClick();
    expect(closeViewOnly).toHaveBeenCalledOnce();
    expect(close).not.toHaveBeenCalled();
  });

  it("closes a split concurrently and dismisses progress only after all pages settle", async () => {
    const windows = [browserView("first"), browserView("second", "brw_2")];
    const { get, close, guard } = closeSetup(windows);
    const slow = createDeferred<BrowserTab>();
    get.mockReturnValueOnce(slow.promise);
    const progress = vi.spyOn(toast, "message").mockReturnValue("progress");
    const dismiss = vi.spyOn(toast, "dismiss");
    const result = guard(windows, () => true);
    await waitFor(() =>
      expect(close).toHaveBeenCalledWith(scope, "brw_2", expect.any(AbortSignal))
    );
    await waitFor(() => expect(progress).toHaveBeenCalledOnce());
    expect(dismiss).not.toHaveBeenCalled();
    slow.resolve(page);
    await expect(result).resolves.toBe(true);
    expect(close).toHaveBeenCalledTimes(2);
    expect(dismiss).toHaveBeenCalledWith("progress");
  });

  it("keeps a dormant tab asleep when its window closes, even on explicit deletion", async () => {
    const windows = [browserView("first")];
    const { get, close, guard, client } = closeSetup(windows);
    cacheDormantPage(client);
    const notice = vi.spyOn(toast, "info");
    await expect(guard(windows, () => true)).resolves.toBe(true);
    expect(get).not.toHaveBeenCalled();
    expect(close).not.toHaveBeenCalled();
    windows.length = 0;
    notice.mock.calls[0]?.[1]?.action?.onClick();
    await waitFor(() =>
      expect(close).toHaveBeenCalledWith(scope, page.tab_id, expect.any(AbortSignal))
    );
    expect(get).not.toHaveBeenCalled();
  });
  it("keeps a second view alive, then closes each distinct page once for a group", async () => {
    const first = browserView("first");
    const windows = [first, browserView("second"), browserView("third", "brw_2")];
    const { get, close, guard } = closeSetup(windows);
    await expect(guard([first], () => true)).resolves.toBe(true);
    expect(get).not.toHaveBeenCalled();
    await expect(guard(windows, () => true)).resolves.toBe(true);
    expect(close.mock.calls.map(([target, id]) => [target, id])).toEqual([
      [scope, "brw_1"],
      [scope, "brw_2"],
    ]);
  });
  it.each(["agent", "login", "background"])(
    "keeps a page open for %s until explicit confirmation",
    async kind => {
      const windows = [browserView("first")];
      const { get, close, guard } = closeSetup(windows);
      get.mockResolvedValue({
        ...page,
        origin: { creator_kind: "human", background: kind === "background" },
        control: {
          ...page.control,
          owner: kind === "agent" ? "agent:s1" : "unclaimed",
          login_req_id: kind === "login" ? "request" : undefined,
        },
      });
      const notice = vi.spyOn(toast, "info");
      await expect(guard(windows, () => true)).resolves.toBe(true);
      expect(close).not.toHaveBeenCalled();
      windows.length = 0;
      const action = notice.mock.calls[0]?.[1]?.action;
      expect(action?.label).toBe("Close anyway");
      action?.onClick();
      await waitFor(() => expect(close).toHaveBeenCalledOnce());
      expect(get).toHaveBeenCalledTimes(2);
    }
  );
  it("retains the window on a failed delete and admits a retry", async () => {
    const windows = [browserView("first")];
    const { close, guard } = closeSetup(windows);
    close.mockRejectedValueOnce(new Error("Offline"));
    await expect(guard(windows, () => true)).resolves.toBe(false);
    await expect(guard(windows, () => true)).resolves.toBe(true);
    expect(close).toHaveBeenCalledTimes(2);
  });
  it("never deletes a view-only page or a stale window target", async () => {
    const windows = [browserView("first")];
    const { get, close, guard } = closeSetup(windows);
    get.mockResolvedValueOnce({
      ...page,
      viewer: { can_close: false, can_drive: false, driving: false },
    });
    await expect(guard(windows, () => true)).resolves.toBe(true);
    const current = vi
      .fn()
      .mockReturnValueOnce(true)
      .mockReturnValueOnce(true)
      .mockReturnValue(false);
    await expect(guard(windows, current)).resolves.toBe(false);
    expect(close).not.toHaveBeenCalled();
  });
});
