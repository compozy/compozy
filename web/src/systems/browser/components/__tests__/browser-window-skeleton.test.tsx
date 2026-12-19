import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { TopbarSlotProvider, useTopbarSlotValue } from "@compozy/ui";
import { browserApi } from "../../adapters/browser-api";
import { BrowserApiError } from "../../adapters/browser-http";
import { browserKeys } from "../../lib/query-keys";
import { BrowserWindowApp } from "../browser-window-app";
import { BrowserTabDrawer } from "../browser-tab-drawer";
import userEvent from "@testing-library/user-event";
import type { BrowserWindowAppProps, BrowserTab } from "../../types";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { browserDesktopBridge } from "../../lib/browser-desktop";
import { BrowserWindowSkeleton } from "../browser-window-skeleton";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});
describe("Browser window integration", () => {
  it("announces a busy status until the OS window loads", () => {
    render(<BrowserWindowSkeleton />);
    const status = screen.getByRole("status", { name: "Loading Browser" });
    expect(status).toHaveAttribute("aria-busy", "true");
    expect(status).toHaveTextContent("Loading Browser");
  });
  it("prefers the product preload and falls back to the desktop bridge", () => {
    const primary = { authorize: vi.fn() };
    const fallback = { authorize: vi.fn() };
    vi.stubGlobal("compozyDesktop", { browser: fallback });
    vi.stubGlobal("compozyShell", { browser: primary });
    expect(browserDesktopBridge()).toBe(primary);
    vi.stubGlobal("compozyShell", undefined);
    expect(browserDesktopBridge()).toBe(fallback);
    vi.stubGlobal("compozyDesktop", undefined);
    expect(browserDesktopBridge()).toBeUndefined();
  });
});

vi.mock("../electron-browser-host", () => ({
  ElectronBrowserHost: ({ interactive }: { interactive: boolean }) => (
    <canvas aria-label="Page" data-interactive={interactive} />
  ),
}));
const app: BrowserWindowAppProps = {
  workspaceId: "workspace",
  tabId: "brw_1",
  mode: "tab",
  onOpenTab: vi.fn(),
  onOpenSettings: vi.fn(),
  onOpenSession: vi.fn(),
  onOpenJournal: vi.fn(),
  onOpenVault: vi.fn(),
  onOpenStart: vi.fn(),
};
const tab: BrowserTab = {
  tab_id: "brw_1",
  browser_profile: "default",
  control: {
    owner: "human:operator",
    epoch: 1,
    devtools: false,
    annotating: false,
    draining: false,
  },
  pending_dialog: null,
  pending_file_choosers: [],
  viewport: { width: 800, height: 600, mode: "fill" },
  title: "Shop",
  url: "https://shop.example",
  vault_tainted: false,
  runtime: "headless",
};
it("retains the surface after a failed refresh and removes it when access expires", async () => {
  const client = new QueryClient();
  const queryKey = browserKeys.tab(app, tab.tab_id);
  client.setQueryData(queryKey, tab);
  const get = vi
    .spyOn(browserApi, "get")
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValueOnce(tab)
    .mockRejectedValueOnce(new BrowserApiError("Access denied", 403, "forbidden"));
  render(
    <QueryClientProvider client={client}>
      <BrowserWindowApp {...app} />
    </QueryClientProvider>
  );
  const page = screen.getByLabelText("Page");
  await screen.findByText("Could not refresh this tab.");
  expect(screen.getByLabelText("Page")).toBe(page);
  expect(page).toHaveAttribute("data-interactive", "false");
  await client.invalidateQueries({ queryKey });
  await waitFor(() => expect(page).toHaveAttribute("data-interactive", "true"));
  await client.invalidateQueries({ queryKey });
  await screen.findByText("Tab unavailable");
  expect(page).not.toBeInTheDocument();
  expect(get).toHaveBeenCalledTimes(3);
});

it("offers Browser when the saved window points to a closed tab with no cached address", async () => {
  const onOpenStart = vi.fn();
  vi.spyOn(browserApi, "get").mockRejectedValue(
    new BrowserApiError("The page is no longer open.", 404, "browser_tab_not_found")
  );
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BrowserWindowApp {...app} onOpenStart={onOpenStart} />
    </QueryClientProvider>
  );
  await screen.findByText("This tab closed");
  expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Reopen" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Browser" }));
  expect(onOpenStart).toHaveBeenCalledOnce();
});

function WindowToolbar() {
  return useTopbarSlotValue()?.toolbar ?? null;
}

it("routes address, find and close shortcuts only to the focused visible window", async () => {
  const client = new QueryClient();
  const onClose = vi.fn();
  vi.spyOn(browserApi, "get").mockResolvedValue(tab);
  const windowView = (focused: boolean, visible: boolean) => (
    <QueryClientProvider client={client}>
      <TopbarSlotProvider>
        <div data-window-id="browser">
          <WindowToolbar />
          <BrowserWindowApp {...app} focused={focused} visible={visible} onClose={onClose} />
        </div>
      </TopbarSlotProvider>
    </QueryClientProvider>
  );
  const { rerender } = render(windowView(false, true));
  const address = await screen.findByRole("textbox", { name: "Address" });
  const command = (key: string) => fireEvent.keyDown(window, { key, metaKey: true });
  command("l");
  expect(address).not.toHaveFocus();
  rerender(windowView(true, false));
  command("w");
  expect(onClose).not.toHaveBeenCalled();
  rerender(windowView(true, true));
  command("f");
  const search = await screen.findByLabelText("Find on page");
  command("l");
  expect(address).toHaveFocus();
  fireEvent.change(address, { target: { value: "unfinished" } });
  fireEvent.keyDown(address, { key: "Escape" });
  expect(address).toHaveValue(tab.url);
  expect(search).toBeInTheDocument();
  await userEvent.click(search);
  fireEvent.keyDown(search, { key: "Escape" });
  expect(search).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "More" })).toHaveFocus();
  command("w");
  expect(onClose).toHaveBeenCalledOnce();
});

it.each([
  ["r", { reload: true }],
  ["[", { direction: "back" }],
  ["]", { direction: "forward" }],
] as const)("sends the %s navigation shortcut to the current tab", async (key, change) => {
  vi.spyOn(browserApi, "get").mockResolvedValue(tab);
  const navigate = vi.spyOn(browserApi, "navigate").mockResolvedValue({
    tab_id: tab.tab_id,
    title: tab.title,
    url: tab.url,
    http_status: 200,
    load_error: "",
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BrowserWindowApp {...app} focused visible />
    </QueryClientProvider>
  );
  const page = await screen.findByLabelText("Page");
  fireEvent.keyDown(page, { key, metaKey: true });
  await waitFor(() => expect(navigate).toHaveBeenCalledOnce());
  expect(navigate.mock.calls[0]?.[1]).toBe(tab.tab_id);
  expect(navigate.mock.calls[0]?.[2]).toMatchObject(change);
});

it.each([
  ["+", 1.25],
  ["-", 1],
  ["0", 1],
] as const)("applies the %s page zoom shortcut", async (key, zoom) => {
  vi.spyOn(browserApi, "get").mockResolvedValue({ ...tab, zoom: 1.1 });
  const action = vi.spyOn(browserApi, "act").mockResolvedValue({
    tab_id: tab.tab_id,
    title: tab.title,
    url: tab.url,
    action: "set_appearance",
    epoch: 1,
    ok: true,
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BrowserWindowApp {...app} focused visible />
    </QueryClientProvider>
  );
  const page = await screen.findByLabelText("Page");
  fireEvent.keyDown(page, { key, metaKey: true, shiftKey: key === "+" });
  await waitFor(() => expect(action).toHaveBeenCalledOnce());
  expect(action.mock.calls[0]?.[2]).toMatchObject({ action: "set_appearance", zoom });
});

it("follows new console messages beyond the first page and returns to the previous page", async () => {
  const user = userEvent.setup();
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(1024);
  vi.spyOn(browserApi, "journal").mockResolvedValue({ entries: [], next_cursor: "" });
  const entries = Array.from({ length: 101 }, (_, i) => ({
    kind: "console",
    seq: i + 1,
    timestamp: "2026-12-19T12:00:00Z",
    text: "Event " + (i + 1),
  }));
  vi.spyOn(browserApi, "logs").mockImplementation(async (_scope, id, filters) => {
    const page = entries.slice(0, Number(filters?.limit));
    return { tab_id: id, entries: page, next_after_seq: page.length, dropped_before_seq: 0 };
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BrowserTabDrawer scope={app} tab={tab} open onClose={vi.fn()} onOpenJournal={vi.fn()}>
        Page
      </BrowserTabDrawer>
    </QueryClientProvider>
  );
  await user.click(await screen.findByRole("tab", { name: "Console" }));
  await screen.findByText("Event 100");
  expect(screen.queryByText("Event 101")).toBeNull();
  const follow = screen.getByRole("switch", { name: "Follow" });
  await user.click(follow);
  await screen.findByText("Event 101");
  await user.click(follow);
  await screen.findByText("Event 100");
  expect(screen.queryByText("Event 101")).toBeNull();
});
