import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { browserApi } from "../../adapters/browser-api";
import { BrowserApiError } from "../../adapters/browser-http";
import { browserKeys } from "../../lib/query-keys";
import { browserTabViewStore } from "../../stores/browser-tab-view-store";
import type { BrowserWindowAppProps } from "../../types";
import { BrowserStartView } from "../browser-start-view";
import { act, fireEvent, waitFor, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { startFixture } from "../../mocks/browser-start";
import {
  browserStatusFixture,
  browserTabFixture,
  browserTabPageFixture,
} from "../../mocks/browser-wire-fixtures";
import { BrowserStartPage } from "../browser-start-page";

describe("Browser start", () => {
  it("focuses the address, navigates suggestions and rejects an unsafe scheme inline", async () => {
    const user = userEvent.setup();
    const onOpen = vi.fn(),
      onOpenTab = vi.fn();
    render(<BrowserStartPage {...startFixture("idle")} onOpen={onOpen} onOpenTab={onOpenTab} />);
    const field = screen.getByRole("combobox", { name: "Address" });
    expect(field).toHaveFocus();
    await user.type(field, "checkout");
    const tab = await screen.findByRole("option", { name: /Checkout/ });
    expect(field).toHaveAttribute("aria-activedescendant", tab.id);
    await user.keyboard("{ArrowDown}");
    const search = screen.getByRole("option", { name: /Search for/ });
    expect(field).toHaveAttribute("aria-activedescendant", search.id);
    expect(search).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{ArrowUp}");
    expect(field).toHaveAttribute("aria-activedescendant", tab.id);
    await user.keyboard("{Enter}");
    expect(onOpenTab).toHaveBeenCalledWith("tab-1");
    await user.clear(field);
    await user.type(field, "javascript:alert(1)");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("listbox")).toBeNull();
    await user.keyboard("{Enter}");
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("alert")).toHaveTextContent("Enter an HTTP or HTTPS address.");
    expect(onOpen).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(field).toHaveValue("");
    expect(screen.getByRole("button", { name: "Checkout" })).toBeVisible();
    expect(screen.queryByRole("alert")).toBeNull();
  });
  it("opens by pointer or keyboard and closes without opening", async () => {
    const user = userEvent.setup(),
      onOpenTab = vi.fn(),
      onClose = vi.fn();
    render(<BrowserStartPage {...startFixture("idle")} onOpenTab={onOpenTab} onClose={onClose} />);
    const button = screen.getByRole("button", { name: "Order history" });
    await user.click(button);
    await user.keyboard("{Enter}");
    expect(onOpenTab).toHaveBeenCalledTimes(2);
    const row = screen.getByRole("group", { name: "Order history" });
    await user.click(within(row).getByRole("button", { name: "Close tab" }));
    expect(onClose).toHaveBeenCalledExactlyOnceWith(["tab-2"]);
    expect(onOpenTab).toHaveBeenCalledTimes(2);
  });
  it("groups 50 tabs, bounds the rendered rows and confirms agent interruption", async () => {
    const user = userEvent.setup();
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(760);
    vi.spyOn(Element.prototype, "clientHeight", "get").mockImplementation(function (this: Element) {
      return this.getAttribute("data-slot") === "virtual-list" ? 360 : 0;
    });
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(52);
    const { container } = render(<BrowserStartPage {...startFixture("scale")} />);
    const idle = screen.getByRole("button", { name: "Idle" });
    expect(idle).toHaveAttribute("aria-expanded", "false");
    await user.click(idle);
    expect(await screen.findByRole("button", { name: "Order 3" })).toBeVisible();
    expect(container.querySelectorAll('[data-slot="virtual-list"]')).toHaveLength(1);
    expect(screen.getAllByRole("button", { name: "Tab actions" }).length).toBeLessThan(30);
    await user.click(screen.getByRole("button", { name: "Close all…" }));
    expect(await screen.findByText("Close 50 tabs?")).toBeVisible();
    expect(screen.getByText(/interrupt an agent/)).toBeVisible();
  });
  it("opens the typed address ahead of an existing tab on the same host", async () => {
    const user = userEvent.setup();
    const props = startFixture("idle");
    const onOpen = vi.fn(),
      onOpenTab = vi.fn();
    const tabs = [{ ...props.tabs[2]!, url: "http://localhost:3000/settings" }];
    render(<BrowserStartPage {...props} tabs={tabs} onOpen={onOpen} onOpenTab={onOpenTab} />);
    await user.click(screen.getByRole("button", { name: "Order history" }));
    await user.keyboard("{Meta>}l{/Meta}");
    const input = screen.getByRole("combobox", { name: "Address" });
    expect(input).toHaveFocus();
    await user.keyboard("localhost:3000");
    expect(input).toHaveAttribute("aria-expanded", "true");
    expect(input).toHaveAttribute("aria-controls", screen.getByRole("listbox").id);
    const address = screen.getByRole("option", { name: "Open localhost:3000" });
    expect(input).toHaveAttribute("aria-activedescendant", address.id);
    expect(address).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{Enter}");
    expect(onOpen).toHaveBeenCalledWith("http://localhost:3000/");
    expect(onOpenTab).toHaveBeenCalledTimes(1);
  });
  it("offers idle tab cleanup at the limit without guessing the quota", async () => {
    render(<BrowserStartPage {...startFixture("limit")} />);
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("Tab limit reached. Close a tab to open another.");
    await userEvent.click(within(alert).getByRole("button", { name: "Close idle tabs" }));
    expect(await screen.findByText("Close 29 tabs?")).toBeVisible();
  });
  it("reveals every pending sign-in with the requesting session", async () => {
    const props = startFixture("idle");
    const tabs = Array.from({ length: 5 }, (_, i) => ({
      ...props.tabs[0]!,
      id: String(i),
      session: "Atlas " + i,
    }));
    render(<BrowserStartPage {...props} tabs={tabs} />);
    expect(screen.getAllByRole("button", { name: "Sign in" })).toHaveLength(3);
    await userEvent.click(screen.getByRole("button", { name: "Show all (5)" }));
    expect(screen.getByText("Atlas 4 needs you to sign in")).toBeVisible();
    expect(screen.getAllByRole("button", { name: "Sign in" })).toHaveLength(5);
  });
  it("keeps read-only rows available without close actions", () => {
    render(<BrowserStartPage {...startFixture("idle", true)} />);
    expect(screen.getByRole("combobox", { name: "Address" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Checkout" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Close tab" })).toBeNull();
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
  vault_tainted: false,
  pending_dialog: null,
  pending_file_choosers: [],
});
function start(state = "installed", tabs = [tab], recentError?: Error, workspaceId = "start-test") {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const props: BrowserWindowAppProps = {
    mode: "start",
    workspaceId,
    sessions: [{ id: "one", title: "Build storefront" }],
    searchUrl: "https://search.example/?q=%s",
    defaultRuntime: "headless",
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
  vi.spyOn(browserApi, "profiles").mockResolvedValue({ profiles: [] });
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
  it.each([
    { label: "Monitored", monitor_pinned: true, background: false, warning: /browser monitor/ },
    { label: "Background", monitor_pinned: false, background: true, warning: /background work/ },
  ])(
    "confirms before closing an unclaimed $label tab",
    async ({ label, monitor_pinned, background, warning }) => {
      const { close } = start("installed", [
        {
          ...tab,
          control: { ...tab.control, owner: "unclaimed" },
          origin: { creator_kind: "agent", background },
          monitor_pinned,
        },
      ]);
      const row = await screen.findByRole("group", { name: "Storefront" });
      expect(row).toHaveTextContent(label);
      await userEvent.click(within(row).getByRole("button", { name: "Close tab" }));
      const dialog = await screen.findByRole("dialog", { name: "Close this tab?" });
      expect(dialog).toHaveTextContent(warning);
      expect(close).not.toHaveBeenCalled();
      await userEvent.click(within(dialog).getByRole("button", { name: "Close tab" }));
      await waitFor(() =>
        expect(close).toHaveBeenCalledExactlyOnceWith(
          expect.objectContaining({ workspaceId: "start-test" }),
          expect.objectContaining({ tab_id: tab.tab_id })
        )
      );
    }
  );
  it("reopens a dormant tab by ID from its row and address suggestion", async () => {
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
    expect(button).toHaveAccessibleDescription("Dormant");
    await user.click(button);
    expect(props.onOpenTab).toHaveBeenCalledExactlyOnceWith("existing");
    await user.type(screen.getByRole("combobox", { name: "Address" }), "storefront");
    expect(await screen.findByRole("option", { name: /Storefront.*Dormant/ })).toBeVisible();
    await user.keyboard("{Enter}");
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
  it("opens a typed address under User and a server under its project in All Projects", async () => {
    const user = userEvent.setup();
    const { open, props } = start("installed", [], undefined, "global");
    const server = await screen.findByRole("button", { name: ":5173 · Vite" });
    expect(screen.getByText("ws_a")).toBeVisible();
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
    expect(row).not.toHaveTextContent("You are driving");
    const image = row.querySelector("img")!;
    expect(image).toHaveAttribute("width", "16");
    Object.defineProperty(image, "naturalWidth", { value: 16 });
    Object.defineProperty(image, "naturalHeight", { value: 16 });
    fireEvent.load(image);
    expect(row.querySelector("img")).toBeNull();
  });
  it("closes every tab in one request and refreshes the list once", async () => {
    const tabs = Array.from({ length: 6 }, (_, index) => ({ ...tab, tab_id: "open-" + index }));
    const { list } = start("installed", tabs);
    const close = vi.spyOn(browserApi, "closeTabs").mockResolvedValue([]);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Close all…" }));
    list.mockResolvedValue(browserTabPageFixture());
    await user.click(await screen.findByRole("button", { name: "Close tabs" }));
    expect(await screen.findByText(/Open a page, or let an agent/)).toBeVisible();
    expect(close).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ workspaceId: "start-test" }),
      tabs.map(({ tab_id }) => expect.objectContaining({ tab_id }))
    );
    expect(list).toHaveBeenCalledTimes(2);
  });
});
