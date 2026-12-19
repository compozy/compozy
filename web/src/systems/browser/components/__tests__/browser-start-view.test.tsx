import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { browserApi } from "../../adapters/browser-api";
import { browserKeys } from "../../lib/query-keys";
import type { BrowserTab, BrowserWindowAppProps } from "../../types";
import { BrowserStartView } from "../browser-start-view";
import { act, waitFor, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { startFixture } from "../../mocks/browser-start";
import { BrowserStartPage } from "../browser-start-page";

describe("Browser start", () => {
  it("focuses the address, navigates suggestions and rejects an unsafe scheme inline", async () => {
    const user = userEvent.setup();
    const onOpen = vi.fn(),
      onOpenTab = vi.fn();
    render(<BrowserStartPage {...startFixture("idle")} onOpen={onOpen} onOpenTab={onOpenTab} />);
    const field = screen.getByRole("textbox", { name: "Address" });
    expect(field).toHaveFocus();
    await user.type(field, "checkout");
    await screen.findByRole("option", { name: "Checkout" });
    await user.keyboard("{ArrowDown}{ArrowUp}{Enter}");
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
    vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(760);
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      return this.dataset.slot === "virtual-list" ? 360 : 52;
    });
    const { container } = render(<BrowserStartPage {...startFixture("scale")} />);
    const idle = screen.getByRole("button", { name: "Idle" });
    expect(idle).toHaveAttribute("aria-expanded", "false");
    await user.click(idle);
    expect(await screen.findByRole("button", { name: "Order 3" })).toBeVisible();
    expect(container.querySelectorAll('[data-slot="virtual-list"]').length).toBeGreaterThan(0);
    expect(screen.getAllByRole("button", { name: "Tab actions" }).length).toBeLessThan(30);
    await user.click(screen.getByRole("button", { name: "Close all…" }));
    expect(await screen.findByText("Close 50 tabs?")).toBeVisible();
    expect(screen.getByText(/interrupt an agent/)).toBeVisible();
  });
  it("keeps read-only rows available without close actions", () => {
    render(<BrowserStartPage {...startFixture("idle", true)} />);
    expect(screen.getByRole("textbox")).toBeDisabled();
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

const tab: BrowserTab = {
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
};
function start(state = "installed", tabs = [tab]) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const props: BrowserWindowAppProps = {
    mode: "start",
    workspaceId: "start-test",
    searchUrl: "https://search.example/?q=%s",
    defaultRuntime: "headless",
    defaultViewport: { mode: "fixed", width: 800, height: 600 },
    onOpenJournal: vi.fn(),
    onOpenTab: vi.fn(),
    onOpenSettings: vi.fn(),
    onOpenSession: vi.fn(),
    onOpenVault: vi.fn(),
  };
  const status = {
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
  };
  vi.spyOn(browserApi, "status").mockResolvedValue(status);
  vi.spyOn(browserApi, "profiles").mockResolvedValue({ profiles: [] });
  const list = vi.spyOn(browserApi, "list").mockResolvedValue({ tabs, next_cursor: "" });
  vi.spyOn(browserApi, "servers").mockResolvedValue({
    servers: [{ url: "http://localhost:5173", label: "Vite", session_id: "one" }],
  });
  vi.spyOn(browserApi, "journal").mockResolvedValue({ entries: [], next_cursor: "" });
  const open = vi.spyOn(browserApi, "open").mockResolvedValue({ ...tab, tab_id: "new" });
  const close = vi
    .spyOn(browserApi, "close")
    .mockResolvedValue({ tab_id: tab.tab_id, closed: true });
  render(
    <QueryClientProvider client={client}>
      <BrowserStartView {...props} />
    </QueryClientProvider>
  );
  return { client, status, props, open, close, list };
}
afterEach(() => {
  vi.restoreAllMocks();
});
describe("Browser start controller", () => {
  it("uses the selected search engine, runtime and viewport after installation", async () => {
    const { client, status, props, open } = start("installing");
    await screen.findByText("Installing Chromium");
    const user = userEvent.setup();
    await user.type(screen.getByRole("textbox", { name: "Address" }), "red shoes{Enter}");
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
  it("omits a live server and closes through the tab mutation", async () => {
    const { close, props } = start();
    await screen.findByRole("button", { name: "Storefront" });
    expect(screen.queryByText("Dev servers")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Close tab" }));
    await waitFor(() =>
      expect(close).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ workspaceId: "start-test" }),
        "existing"
      )
    );
    expect(props.onOpenTab).not.toHaveBeenCalled();
  });
  it("refreshes the tab list once after concurrent closes finish", async () => {
    const tabs = Array.from({ length: 6 }, (_, index) => ({ ...tab, tab_id: "open-" + index }));
    const { close, list } = start("installed", tabs);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Close all…" }));
    list.mockResolvedValue({ tabs: [], next_cursor: "" });
    close.mockImplementation(async (_, tab_id) => ({ tab_id, closed: true }));
    await user.click(await screen.findByRole("button", { name: "Close tabs" }));
    expect(await screen.findByText(/Open a page, or let an agent/)).toBeVisible();
    expect(close.mock.calls.map(([, id]) => id).sort()).toEqual(tabs.map(t => t.tab_id));
    expect(list).toHaveBeenCalledTimes(2);
  });
});
