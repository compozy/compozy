import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { browserApi } from "../../adapters/browser-api";
import { BrowserApiError } from "../../adapters/browser-http";
import { browserLoginsApi } from "../../adapters/browser-logins-api";
import { browserKeys } from "../../lib/query-keys";
import { browserTabViewStore } from "../../stores/browser-tab-view-store";
import type { BrowserProfile, BrowserTab, BrowserWindowAppProps } from "../../types";
import { BrowserStartView } from "../browser-start-view";
import { act, cleanup, fireEvent, waitFor, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  importedLoginStatusFixture,
  LOGIN_BROWSERS,
  LOGIN_SOURCES,
  loginSitesFixture,
  loginStatusFixture,
} from "../../mocks/browser-login-import";
import { startFixture } from "../../mocks/browser-start";
import {
  browserStatusFixture,
  browserTabFixture,
  browserTabPageFixture,
} from "../../mocks/browser-wire-fixtures";
import { BrowserStartPage } from "../browser-start-page";

/** jsdom has no layout, so a virtual list needs its size and the size of a row. */
function layOutLists(row: number) {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(760);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockImplementation(function (this: Element) {
    return this.getAttribute("data-slot") === "virtual-list" ? 360 : 0;
  });
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(row);
}

describe("Browser start", () => {
  it("focuses the address, navigates suggestions and rejects an unsafe scheme inline", async () => {
    const user = userEvent.setup();
    const onOpen = vi.fn(),
      onOpenTab = vi.fn();
    render(<BrowserStartPage {...startFixture("idle")} onOpen={onOpen} onOpenTab={onOpenTab} />);
    const field = screen.getByRole("combobox", { name: "Address" });
    expect(field).toHaveFocus();
    await user.type(field, "team sign");
    const search = await screen.findByRole("option", { name: /Search DuckDuckGo/ });
    expect(field).toHaveAttribute("aria-activedescendant", search.id);
    await user.keyboard("{ArrowDown}");
    const tab = screen.getByRole("option", { name: /Team sign-in/ });
    expect(field).toHaveAttribute("aria-activedescendant", tab.id);
    expect(tab).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{ArrowUp}");
    expect(field).toHaveAttribute("aria-activedescendant", search.id);
    await user.keyboard("{ArrowDown}");
    await user.keyboard("{Enter}");
    expect(onOpenTab).toHaveBeenCalledWith("staging");
    await user.clear(field);
    await user.type(field, "javascript:alert(1)");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("listbox")).toBeNull();
    await user.keyboard("{Enter}");
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("alert")).toHaveTextContent("Enter an HTTP or HTTPS address.");
    expect(onOpen).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Checkout · Northstar" })).toBeVisible();
  });
  it("opens by pointer or keyboard and closes without opening", async () => {
    const user = userEvent.setup(),
      onOpenTab = vi.fn(),
      onClose = vi.fn();
    render(<BrowserStartPage {...startFixture("idle")} onOpenTab={onOpenTab} onClose={onClose} />);
    const title = "Order confirmed · Northstar";
    const button = screen.getByRole("button", { name: title });
    expect(button).toHaveAccessibleDescription("localhost:5173 · Asleep");
    await user.click(button);
    await user.keyboard("{Enter}");
    expect(onOpenTab).toHaveBeenCalledTimes(2);
    const row = screen.getByRole("group", { name: title });
    await user.click(within(row).getByRole("button", { name: "Close tab" }));
    expect(onClose).toHaveBeenCalledExactlyOnceWith(["confirm"]);
    expect(onOpenTab).toHaveBeenCalledTimes(2);
  });
  it("shows the groups of the strip and closes idle or all tabs at once", async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    render(<BrowserStartPage {...startFixture("idle")} onClose={onClose} />);
    expect(screen.getByRole("heading", { name: "7 open tabs" })).toBeVisible();
    const groups = [
      "Your tabs, 1 tab",
      "Review checkout, 1 tab",
      "Checkout reviewer, 3 tabs",
      "Accessibility reviewer, 2 tabs",
    ].map(name => screen.getByRole("group", { name }));
    for (const [index, group] of groups.slice(1).entries())
      expect(groups[index]!.compareDocumentPosition(group)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(within(groups[2]!).getByRole("img", { name: "In use" })).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Close idle tabs" }));
    expect(onClose).toHaveBeenCalledExactlyOnceWith(["confirm"]);
    await user.click(screen.getByRole("button", { name: "Close all" }));
    expect(onClose.mock.lastCall?.[0]).toHaveLength(7);
    expect(screen.queryByRole("dialog")).toBeNull();
  });
  it("bounds the rendered rows of a long list", async () => {
    layOutLists(52);
    render(<BrowserStartPage {...startFixture("scale")} />);
    expect(await screen.findByRole("button", { name: "Checkout · Northstar" })).toBeVisible();
    expect(screen.getAllByRole("button", { name: "Close tab" }).length).toBeLessThan(30);
  });
  it("opens the typed address ahead of an existing tab on the same host", async () => {
    const user = userEvent.setup();
    const props = startFixture("idle");
    const onOpen = vi.fn(),
      onOpenTab = vi.fn();
    const tabs = [
      { ...props.tabs[0]!, title: "Order history", url: "http://localhost:3000/settings" },
    ];
    render(<BrowserStartPage {...props} tabs={tabs} onOpen={onOpen} onOpenTab={onOpenTab} />);
    await user.click(screen.getByRole("button", { name: "Order history" }));
    await user.keyboard("{Meta>}l{/Meta}");
    const input = screen.getByRole("combobox", { name: "Address" });
    expect(input).toHaveFocus();
    await user.keyboard("localhost:3000");
    expect(input).toHaveAttribute("aria-expanded", "true");
    expect(input).toHaveAttribute("aria-controls", screen.getByRole("listbox").id);
    const address = screen.getByRole("option", { name: "http://localhost:3000 Open" });
    expect(input).toHaveAttribute("aria-activedescendant", address.id);
    expect(address).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{Enter}");
    expect(onOpen).toHaveBeenCalledWith("http://localhost:3000/");
    expect(onOpenTab).toHaveBeenCalledTimes(1);
  });
  it("names the tab limit and the number of tabs that stayed open", () => {
    const { rerender } = render(<BrowserStartPage {...startFixture("limit")} />);
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Tab limit reached. Close a tab to open another."
    );
    rerender(<BrowserStartPage {...startFixture("close-failed")} />);
    expect(screen.getByRole("alert")).toHaveTextContent("2 tabs could not close.");
  });
  it("reveals every page that needs the operator, with the session and the reason", async () => {
    const props = startFixture("idle");
    const needs = ["sign_in", "sign_in", "dialog", "file", "sign_in"] as const;
    const tabs = needs.map((need, i) => ({
      ...props.tabs[0]!,
      need,
      id: String(i),
      session: "Atlas " + i,
    }));
    render(<BrowserStartPage {...props} tabs={tabs} />);
    expect(screen.getAllByRole("button", { name: "Open tab" })).toHaveLength(3);
    await userEvent.click(screen.getByRole("button", { name: "Show all (5)" }));
    expect(screen.getByText("Atlas 2 needs you to answer a dialog")).toBeVisible();
    expect(screen.getByText("Atlas 3 needs you to choose a file")).toBeVisible();
    expect(screen.getByText("Atlas 4 needs you to sign in")).toBeVisible();
    expect(screen.getAllByRole("button", { name: "Open tab" })).toHaveLength(5);
  });
  it("keeps read-only rows available without close actions", () => {
    render(<BrowserStartPage {...startFixture("idle", true)} />);
    expect(screen.getByRole("combobox", { name: "Address" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Checkout · Northstar" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: /^Close/ })).toBeNull();
  });
  it.each([
    ["empty", "Open a page"],
    ["installing", "Opens when"],
    ["error", "Tabs could not load"],
    ["failed", "Browser is unavailable"],
    ["project", "Choose a project"],
    ["setup", "Browser needs one setup step"],
    ["loading", "Open tabs"],
  ])("shows the %s state", (state, copy) => {
    render(<BrowserStartPage {...startFixture(state)} />);
    expect(screen.getByText(new RegExp(copy))).toBeVisible();
  });
});

const tab = browserTabFixture({
  tab_id: "existing",
  browser_profile: "default",
  url: "http://localhost:5173/",
  title: "Storefront",
  runtime: "headless",
  viewport: { mode: "fill", width: 0, height: 0 },
  control: {
    owner: "human:operator",
    epoch: 1,
    annotating: false,
    draining: false,
    devtools: false,
  },
});
function start(
  state = "installed",
  tabs = [tab],
  recentError?: Error,
  workspaceId = "start-test",
  profiles: BrowserProfile[] = [],
  logins = loginStatusFixture({ offer: false }),
  defaultRuntime = "headless"
) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const props: BrowserWindowAppProps = {
    mode: "start",
    workspaceId,
    sessions: [{ id: "one", title: "Build storefront" }],
    searchUrl: "https://search.example/?q=%s",
    defaultRuntime,
    defaultViewport: { mode: "fixed", width: 800, height: 600 },
    onOpenJournal: vi.fn(),
    onOpenTab: vi.fn(),
    onOpenSettings: vi.fn(),
    onOpenSession: vi.fn(),
    onOpenVault: vi.fn(),
  };
  const status = browserStatusFixture({
    engine: {
      state,
      bytes_downloaded: 20,
      bytes_total: 30,
      version: "",
      executable_path: "",
      remediation_command: "",
    },
    active_tabs: 1,
    desktop_bridge: false,
    dev_servers: [],
  });
  vi.spyOn(browserApi, "status").mockResolvedValue(status);
  vi.spyOn(browserApi, "profiles").mockResolvedValue({ profiles });
  vi.spyOn(browserLoginsApi, "status").mockResolvedValue(logins);
  const list = vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture(tabs));
  vi.spyOn(browserApi, "servers").mockResolvedValue({
    servers: [
      { url: "http://localhost:5173", label: "Vite", session_id: "one", workspace_id: "ws_a" },
    ],
  });
  const recent = vi.spyOn(browserApi, "recentVisits").mockResolvedValue({
    visits: [
      { title: "Already open", url: "http://localhost:5173", visited_at: "2026-12-18T20:00:00Z" },
      {
        title: "Release notes",
        url: "https://docs.example/releases",
        visited_at: "2026-12-18T20:01:00Z",
      },
    ],
  });
  if (recentError) recent.mockRejectedValue(recentError);
  const open = vi.spyOn(browserApi, "open").mockResolvedValue({ ...tab, tab_id: "new" });
  const close = vi.spyOn(browserApi, "closeTab").mockResolvedValue(undefined);
  render(
    <QueryClientProvider client={client}>
      <BrowserStartView {...props} />
    </QueryClientProvider>
  );
  return { client, status, props, open, close, list };
}
afterEach(() => {
  vi.restoreAllMocks();
  // A client remembers the tabs it closed. Each case is a new client.
  browserTabViewStore.trigger.scopeEvicted();
});
describe("Browser start controller", () => {
  it("explains a disconnected local desktop and removes the notice after recovery", async () => {
    vi.useFakeTimers();
    vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
    const outage = /no connection to the CompozyOS socket/;
    try {
      const { client, props, status } = start();
      // The app needs a moment to connect after the page loads.
      await act(() => vi.advanceTimersByTimeAsync(4000));
      expect(screen.queryByText(outage)).not.toBeInTheDocument();
      await act(() => vi.advanceTimersByTimeAsync(2000));
      expect(screen.getByText(outage)).toBeVisible();
      await act(async () => {
        client.setQueryData(browserKeys.engine(props), { ...status, desktop_bridge: true });
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(screen.queryByText(outage)).not.toBeInTheDocument();
      // The daemon reports the next loss only in a later status.
      await act(() => vi.advanceTimersByTimeAsync(11_000));
      await act(() => vi.advanceTimersByTimeAsync(6000));
      expect(screen.getByText(outage)).toBeVisible();
    } finally {
      // jsdom runs animation frames from one interval. A fake one that stays active stops the
      // menus of the later cases, so the page leaves and the interval ends first.
      cleanup();
      vi.advanceTimersByTime(100);
      vi.useRealTimers();
      vi.unstubAllGlobals();
    }
  });
  it.each<[string, Partial<BrowserTab>]>([
    ["an agent uses", { use: { acting: [{ session_id: "one", label: "Build storefront" }] } }],
    ["a monitor watches", { monitor_pinned: true }],
    ["runs in the background", { origin: { creator_kind: "agent", background: true } }],
  ])("closes a tab that %s with no question", async (_name, fields) => {
    const { close } = start("installed", [{ ...tab, ...fields }]);
    await userEvent.click(await screen.findByRole("button", { name: "Close tab" }));
    await waitFor(() =>
      expect(close).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ workspaceId: "start-test" }),
        expect.objectContaining({ tab_id: tab.tab_id })
      )
    );
    expect(screen.queryByRole("dialog")).toBeNull();
  });
  it("reopens an asleep tab by ID from its row and address suggestion", async () => {
    const user = userEvent.setup();
    const get = vi.spyOn(browserApi, "get").mockResolvedValue(tab);
    const { props, open } = start("installed", [
      {
        ...tab,
        state: "dormant",
        runtime: "auto",
        control: { ...tab.control, owner: "unclaimed" },
        viewer: { can_close: true, can_drive: false, driving: false },
      },
    ]);
    const button = await screen.findByRole("button", { name: "Storefront" });
    expect(button).toHaveAccessibleDescription("localhost:5173 · Asleep");
    await user.click(button);
    expect(props.onOpenTab).toHaveBeenCalledExactlyOnceWith("existing");
    await user.type(screen.getByRole("combobox", { name: "Address" }), "storefront");
    expect(
      await screen.findByRole("option", { name: /Storefront.*Asleep.*Switch to tab/ })
    ).toBeVisible();
    await user.keyboard("{ArrowDown}{Enter}");
    expect(props.onOpenTab).toHaveBeenCalledTimes(2);
    expect(props.onOpenTab).toHaveBeenLastCalledWith("existing");
    expect(open).not.toHaveBeenCalled();
    expect(get).not.toHaveBeenCalled();
  });
  it("keeps older tabs usable when recent visits are unavailable", async () => {
    const { props } = start(
      "installed",
      [tab],
      new BrowserApiError("Unavailable", 501, "not_implemented")
    );
    await userEvent.click(await screen.findByRole("button", { name: "Storefront" }));
    expect(props.onOpenTab).toHaveBeenCalledWith("existing");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText("Recent")).toBeNull();
  });
  it("uses the selected search engine, runtime and viewport after installation", async () => {
    const { client, status, props, open } = start("installing");
    await screen.findByText("Installing Chromium");
    const user = userEvent.setup();
    await user.type(screen.getByRole("combobox", { name: "Address" }), "red shoes{Enter}");
    await screen.findByText("Opens when the browser is ready.");
    expect(open).not.toHaveBeenCalled();
    act(() => {
      client.setQueryData(browserKeys.engine(props), {
        ...status,
        engine: { ...status.engine, state: "installed" },
      });
    });
    await waitFor(() => expect(props.onOpenTab).toHaveBeenCalledWith("new"));
    expect(open).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ workspaceId: "start-test" }),
      expect.objectContaining({
        url: "https://search.example/?q=red%20shoes",
        runtime: "headless",
        viewport: props.defaultViewport,
      })
    );
  });
  it("offers the settings and a retry when an open removal keeps a page closed", async () => {
    const user = userEvent.setup();
    const { props, open } = start();
    open.mockRejectedValue(
      new BrowserApiError("The removal is open", 409, "browser_login_removal_pending")
    );
    await user.type(
      await screen.findByRole("combobox", { name: "Address" }),
      "https://example.org{Enter}"
    );
    expect(await screen.findByText("The removal is open")).toBeVisible();
    expect(screen.queryByText(/Check the address/)).toBeNull();
    await user.click(screen.getByRole("button", { name: "Open settings" }));
    expect(props.onOpenSettings).toHaveBeenCalledOnce();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(open).toHaveBeenCalledTimes(2));
  });
  it("names the agents' profile by its id and opens a page of the operator in it", async () => {
    const user = userEvent.setup();
    const previous = getLocalePreference();
    const agents = { id: "compozy_agents", name: "Agents", kind: "persistent", cookie_count: 0 };
    const pages = [{ ...tab, browser_profile: agents.id }];
    setLocalePreference("pt-BR");
    try {
      const { open } = start("installed", pages, undefined, "start-agents", [agents]);
      expect(await screen.findByText("Agentes")).toBeVisible();
      await user.click(screen.getByRole("button", { name: "Perfil do navegador: Padrão" }));
      await user.click(await screen.findByRole("menuitem", { name: "Agentes" }));
      await user.type(screen.getByRole("combobox"), "https://example.org{Enter}");
      await waitFor(() =>
        expect(open).toHaveBeenCalledExactlyOnceWith(
          expect.objectContaining({ workspaceId: "start-agents" }),
          expect.objectContaining({ browser_profile: agents.id, ephemeral: false })
        )
      );
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });
  it.each(["auto", "desktop"])(
    "reserves the page before All projects requests a guest with runtime %s",
    async runtime => {
      vi.stubGlobal("compozyDesktop", { browser: { on: () => () => {} } });
      try {
        const { open, props, client } = start(
          "installed",
          [],
          undefined,
          "global",
          [],
          undefined,
          runtime
        );
        const other = browserKeys.tabList({ workspaceId: "ws_b" }, "");
        const owner = browserKeys.tabList({ workspaceId: "@user" }, "");
        const data = { pages: [browserTabPageFixture()], pageParams: [""] };
        const user = userEvent.setup();
        act(() => {
          client.setQueryData(other, data);
          client.setQueryData(owner, data);
        });
        const field = screen.getByRole("combobox", { name: "Address" });
        await user.type(field, "example.org");
        await act(async () => {
          await user.keyboard("{Enter}");
        });
        await waitFor(() =>
          expect(props.onOpenTab).toHaveBeenCalledExactlyOnceWith("new", "@user")
        );
        expect(client.getQueryState(other)?.isInvalidated).toBe(false);
        expect(client.getQueryState(owner)?.isInvalidated).toBe(true);
        expect(open).toHaveBeenCalledExactlyOnceWith(
          expect.objectContaining({ workspaceId: "@user" }),
          expect.objectContaining({ runtime, background: true, reveal: true, reuse_existing: true })
        );
      } finally {
        vi.unstubAllGlobals();
      }
    }
  );
  it("opens a typed address under User and a server under its project in All Projects", async () => {
    const user = userEvent.setup();
    const { open, props } = start("installed", [], undefined, "global");
    const server = await screen.findByRole("button", { name: ":5173 · Vite" });
    expect(screen.getByText("ws_a")).toBeVisible();
    expect(server).toHaveAccessibleDescription("ws_a Build storefront");
    await user.click(server);
    await waitFor(() => expect(props.onOpenTab).toHaveBeenCalledWith("new", "ws_a"));
    expect(open).toHaveBeenCalledWith(
      expect.objectContaining({ workspaceId: "ws_a" }),
      expect.objectContaining({ url: "http://localhost:5173" })
    );
    await user.type(
      screen.getByRole("combobox", { name: "Address" }),
      "https://example.org{Enter}"
    );
    await waitFor(() => expect(props.onOpenTab).toHaveBeenCalledWith("new", "@user"));
    expect(open).toHaveBeenLastCalledWith(
      expect.objectContaining({ workspaceId: "@user" }),
      expect.anything()
    );
  });
  it("names the session that started a development server", async () => {
    start("installed", []);
    expect(await screen.findByText("Build storefront")).toBeVisible();
    expect(screen.getByRole("button", { name: ":5173 · Vite" })).toBeVisible();
  });
  it("omits a live server and closes through the tab mutation", async () => {
    const { close, props } = start();
    await screen.findByRole("button", { name: "Storefront" });
    expect(screen.queryByText("Dev servers")).toBeNull();
    expect(screen.queryByText("Already open")).toBeNull();
    expect(await screen.findByRole("button", { name: "Release notes" })).toBeVisible();
    expect(screen.getByText("docs.example/releases")).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Close tab" }));
    await waitFor(() =>
      expect(close).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ workspaceId: "start-test" }),
        expect.objectContaining({ tab_id: "existing" })
      )
    );
    expect(props.onOpenTab).not.toHaveBeenCalled();
  });
  it("respects the viewer state and rejects low-resolution tab icons", async () => {
    const icon = "data:image/png;base64,AA==";
    start("installed", [
      { ...tab, favicon_url: icon, viewer: { can_close: false, can_drive: false, driving: false } },
    ]);
    const row = await screen.findByRole("group", { name: "Storefront" });
    expect(within(row).queryByRole("button", { name: "Close tab" })).toBeNull();
    const image = row.querySelector("img")!;
    expect(image).toHaveAttribute("width", "16");
    Object.defineProperty(image, "naturalWidth", { value: 16 });
    Object.defineProperty(image, "naturalHeight", { value: 16 });
    fireEvent.load(image);
    expect(row.querySelector("img")).toBeNull();
  });
  it("keeps a tab that the daemon refuses to close, with one message until a later close succeeds", async () => {
    const { close } = start("installed", [tab, { ...tab, tab_id: "other", title: "Orders" }]);
    vi.spyOn(browserApi, "closeTabs").mockResolvedValue([
      { tab_id: "other", code: "browser_failed", message: "Refused" },
    ]);
    await userEvent.click(await screen.findByRole("button", { name: "Close all" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("1 tab could not close.");
    expect(screen.getByRole("button", { name: "Orders" })).toBeVisible();
    const row = screen.getByRole("group", { name: "Orders" });
    await userEvent.click(within(row).getByRole("button", { name: "Close tab" }));
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
    expect(close).toHaveBeenCalledExactlyOnceWith(
      expect.anything(),
      expect.objectContaining({ tab_id: "other" })
    );
  });
  it("closes every tab in one request and refreshes the list once", async () => {
    const tabs = Array.from({ length: 6 }, (_, index) => ({ ...tab, tab_id: "open-" + index }));
    const { list } = start("installed", tabs);
    const close = vi.spyOn(browserApi, "closeTabs").mockResolvedValue([]);
    const user = userEvent.setup();
    await screen.findByRole("heading", { name: "6 open tabs" });
    list.mockResolvedValue(browserTabPageFixture());
    await user.click(screen.getByRole("button", { name: "Close all" }));
    await waitFor(() => expect(screen.queryByRole("heading", { name: "6 open tabs" })).toBeNull());
    expect(close).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ workspaceId: "start-test" }),
      tabs.map(({ tab_id }) => expect.objectContaining({ tab_id }))
    );
    expect(list).toHaveBeenCalledTimes(2);
  });
});

describe("Browser login import", () => {
  const notice = /^macOS will ask once for access to Chrome/;
  const promptRequired = new BrowserApiError(
    "The prompt was not announced",
    409,
    "browser_login_import_prompt_required"
  );

  function offer(overrides: Parameters<typeof loginStatusFixture>[0] = {}, sources = 1) {
    const result = start(
      "installed",
      [],
      undefined,
      "start-test",
      [],
      loginStatusFixture(overrides)
    );
    vi.spyOn(browserLoginsApi, "sources").mockResolvedValue(LOGIN_SOURCES.slice(0, sources));
    vi.spyOn(browserLoginsApi, "sites").mockResolvedValue(loginSitesFixture(5_000));
    const run = vi
      .spyOn(browserLoginsApi, "start")
      .mockResolvedValue(loginStatusFixture({ state: "importing", operation_id: "op_1" }));
    vi.spyOn(browserLoginsApi, "operation").mockResolvedValue({
      operation_id: "op_1",
      result: "running",
    });
    return { ...result, run, user: userEvent.setup() };
  }
  const card = () => screen.findByRole("region", { name: "Stay signed in to your sites" });

  it.each([true, false])(
    "tells what the import does and imports in one click when macOS asks is %s",
    async needs_macos_prompt => {
      const { run, user } = offer({ needs_macos_prompt });
      const region = await card();
      expect(region).toHaveTextContent("Agents can use these accounts too.");
      expect(region).toHaveTextContent("The logins go to Default and Agents.");
      expect(within(region).queryAllByText(notice)).toHaveLength(needs_macos_prompt ? 1 : 0);
      expect(within(region).getByRole("checkbox", { name: "Keep in sync" })).toBeChecked();
      await user.click(within(region).getByRole("button", { name: "Import from Chrome" }));
      await within(region).findByRole("status");
      expect(within(region).queryByRole("button")).toBeNull();
      expect(run.mock.calls.map(([, body]) => body)).toEqual([
        {
          source: "chrome",
          source_profile: "Default",
          sites: null,
          keep_in_sync: true,
          prompt_announced: needs_macos_prompt,
        },
      ]);
      vi.mocked(browserLoginsApi.operation).mockResolvedValue({
        operation_id: "op_1",
        result: "done",
      });
      vi.mocked(browserLoginsApi.status).mockResolvedValue(
        importedLoginStatusFixture({ kept_count: 1 })
      );
      expect(
        await within(region).findByText("42 sites imported", undefined, { timeout: 5_000 })
      ).toBeVisible();
      expect(within(region).getByText("1 site kept its account")).toBeVisible();
    }
  );

  it("shows the macOS notice and runs nothing when the daemon needs a new click", async () => {
    const { run, user } = offer({ needs_macos_prompt: false });
    run.mockRejectedValueOnce(promptRequired);
    const region = await card();
    await user.click(within(region).getByRole("button", { name: "Import from Chrome" }));
    expect(await within(region).findByText(notice)).toBeVisible();
    expect(run).toHaveBeenCalledOnce();
    expect(browserLoginsApi.operation).not.toHaveBeenCalled();
    await user.click(within(region).getByRole("button", { name: "Import from Chrome" }));
    await waitFor(() => expect(run).toHaveBeenCalledTimes(2));
    expect(run.mock.calls.map(([, body]) => body.prompt_announced)).toEqual([false, true]);
  });

  it("asks for the Chrome profile before an import when there is more than one", async () => {
    const { run, user } = offer({}, 2);
    const region = await card();
    await user.click(within(region).getByRole("button", { name: "Import from Chrome" }));
    const profile = await within(region).findByRole("combobox", { name: "Chrome profile" });
    expect(profile).not.toHaveAccessibleDescription();
    await user.click(profile);
    expect(run).not.toHaveBeenCalled();
    await user.click(await screen.findByRole("option", { name: "Personal" }));
    await user.click(within(region).getByRole("button", { name: "Import from Chrome" }));
    await waitFor(() => expect(run).toHaveBeenCalledOnce());
    expect(run.mock.calls[0]?.[1]).toMatchObject({ source_profile: "Profile 1", sites: null });
  });

  it("imports from the browser that the operator selects, with only its own macOS notice", async () => {
    const { run, user } = offer({ sources: LOGIN_BROWSERS }, 2);
    const region = await card();
    expect(within(region).getByText(notice)).toBeVisible();
    await user.click(within(region).getByRole("combobox", { name: "Source browser" }));
    await user.click(await screen.findByRole("option", { name: "Dia" }));
    expect(region).toHaveTextContent("Copy your Dia logins to CompozyOS.");
    expect(within(region).queryByText(/^macOS will ask once/)).toBeNull();
    expect(browserLoginsApi.sources).not.toHaveBeenCalled();
    await user.click(within(region).getByRole("button", { name: "Import from Dia" }));
    expect(
      await within(region).findByRole("combobox", { name: "Dia profile" })
    ).toHaveAccessibleDescription(
      "Dia can show a different name for a profile. The order is usually the same as in Dia."
    );
    expect(vi.mocked(browserLoginsApi.sources).mock.calls.map(([, id]) => id)).toEqual(["dia"]);
    await user.click(within(region).getByRole("button", { name: "Import from Dia" }));
    await waitFor(() => expect(run).toHaveBeenCalledOnce());
    expect(run.mock.calls[0]?.[1]).toMatchObject({
      source: "dia",
      source_profile: "Default",
      prompt_announced: false,
    });
  });

  it("reads the sites of a different browser at once in the dialog", async () => {
    const { user } = offer({ sources: LOGIN_BROWSERS });
    await user.click(within(await card()).getByRole("button", { name: "Choose sites" }));
    const dialog = await screen.findByRole("dialog", { name: "Choose sites" });
    await within(dialog).findByRole("button", { name: "Import 5,000 sites" });
    await user.click(within(dialog).getByRole("combobox", { name: "Source browser" }));
    await user.click(await screen.findByRole("option", { name: "Dia" }));
    await waitFor(() =>
      expect(vi.mocked(browserLoginsApi.sites).mock.calls.map(([, source]) => source)).toEqual([
        { browser: "chrome", profile: "Default" },
        { browser: "dia", profile: "Default" },
      ])
    );
  });

  it("finds one site in 5,000 and imports only a selection that is not empty", async () => {
    layOutLists(32);
    const { run, user } = offer();
    await user.click(within(await card()).getByRole("button", { name: "Choose sites" }));
    const dialog = await screen.findByRole("dialog", { name: "Choose sites" });
    expect(await within(dialog).findByRole("button", { name: "Import 5,000 sites" })).toBeEnabled();
    expect(dialog).toHaveTextContent("They replace the accounts in use there.");
    expect(within(dialog).getByText(notice)).toBeVisible();
    await user.click(within(dialog).getByRole("checkbox", { name: "Select all" }));
    expect(within(dialog).getByRole("button", { name: /^Import/ })).toBeDisabled();
    fireEvent.change(within(dialog).getByRole("searchbox", { name: "Search sites" }), {
      target: { value: "SITE-4999." },
    });
    await user.click(await within(dialog).findByRole("checkbox", { name: "site-4999.example" }));
    expect(within(dialog).getAllByRole("checkbox", { name: /example$/ })).toHaveLength(1);
    await user.click(within(dialog).getByRole("button", { name: "Import 1 site" }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(run.mock.calls.map(([, body]) => body)).toEqual([
      {
        source: "chrome",
        source_profile: "Default",
        sites: ["site-4999.example"],
        keep_in_sync: true,
        prompt_announced: true,
      },
    ]);
  });

  it("removes the card after Not now and shows none without an offer", async () => {
    const { user } = offer();
    const change = vi
      .spyOn(browserLoginsApi, "change")
      .mockResolvedValue(loginStatusFixture({ offer: false }));
    const region = await card();
    await user.click(within(region).getByRole("button", { name: "Not now" }));
    await waitFor(() => expect(region).not.toBeInTheDocument());
    expect(change.mock.calls.map(([, body]) => body)).toEqual([{ offer_dismissed: true }]);
  });
});
