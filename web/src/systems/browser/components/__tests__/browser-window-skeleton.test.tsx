import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { browserApi } from "../../adapters/browser-api";
import { BrowserApiError } from "../../adapters/browser-http";
import { browserKeys } from "../../lib/query-keys";
import { BrowserWindowApp } from "../browser-window-app";
import type { BrowserWindowAppProps, BrowserTab } from "../../types";
import { render, screen, waitFor } from "@testing-library/react";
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
