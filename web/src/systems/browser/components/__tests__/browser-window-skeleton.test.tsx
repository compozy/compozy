import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { LocaleProvider } from "@compozy/i18n/react";
import { useContext, useEffect, type ContextType, type ReactNode } from "react";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import {
  OverlayContainerContext,
  toast,
  TopbarSlotProvider,
  useTopbarSlotValue,
} from "@compozy/ui";
import * as api from "@/lib/api-client";
import { browserApi } from "../../adapters/browser-api";
import { BrowserApiError } from "../../adapters/browser-http";
import { browserKeys } from "../../lib/query-keys";
import { readAttachingView } from "../../lib/desktop-wake";
import { browserQueries } from "../../lib/query-options";
import { BrowserWindowApp } from "../browser-window-app";
import { HeadlessBrowserSurface } from "../headless-browser-surface";
import type { ElectronBrowserHostProps } from "../electron-browser-host";
import { BrowserPagePrompts } from "../browser-page-prompts";
import { useBrowserRecentlyClosed } from "../../hooks/use-browser-home";
import { useBrowserStrip } from "../../hooks/use-browser-strip";
import { useBrowserWindow } from "../../hooks/use-browser-window";
import { useBrowserCatalogStream } from "../../hooks/use-browser-catalog-stream";
import { useDesktopPage } from "../../hooks/use-desktop-page";
import { promptFixtures, viewportFixtures } from "../../mocks/browser-window-fixtures";
import { browserTabFixture, browserTabPageFixture } from "../../mocks/browser-wire-fixtures";
import { createDeferred } from "@/test/event-recorder";
import { BrowserTabDrawer } from "../browser-tab-drawer";
import { AbovePage, DesktopWindowLayer, WindowSeamLayer } from "../desktop-layers";
import userEvent from "@testing-library/user-event";
import type { BrowserWindowAppProps, BrowserTab } from "../../types";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import {
  BrowserPageContext,
  dispatchPageEvent,
  useBrowserPageEvents,
  useBrowserPageInbox,
} from "../../hooks/use-browser-page-events";
import { useBrowserOpenPage } from "../../hooks/use-browser-open-page";
import type { BrowserPageStream } from "../../hooks/use-browser-passive-actions";
import { browserClientId } from "../../lib/browser-client-id";
import type { BrowserWireEvent } from "../../lib/browser-wire-client";
import { browserDownloadsStore } from "../../stores/browser-downloads-store";
import { browserTabKey, browserTabViewStore } from "../../stores/browser-tab-view-store";
import { BrowserInfobar } from "../browser-infobar";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";
import { browserDesktopBridge, type BrowserDesktopBridge } from "../../lib/browser-desktop";
import { BrowserWindowSkeleton } from "../browser-window-skeleton";
import { BrowserViewportState } from "../browser-viewport-state";

beforeEach(() => {
  vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture());
});
afterEach(() => {
  shownPage.stream = undefined;
  shownPage.native = undefined;
  browserDownloadsStore.trigger.scopeEvicted();
  browserTabViewStore.trigger.scopeEvicted();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

/**
 * Gives the test the clock of dates and timeouts. Intervals stay real, because jsdom runs its
 * animation frames on one: an interval that starts on a fake clock and outlives it stops each later
 * frame of this file.
 */
function fakeTimeouts(shouldAdvanceTime = false) {
  vi.useFakeTimers({ toFake: ["Date", "setTimeout", "clearTimeout"], shouldAdvanceTime });
}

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

const shownPage = vi.hoisted(
  (): {
    stream?: BrowserPageStream;
    events?: ContextType<typeof BrowserPageContext>;
    /** The window shows the real host of a page of the desktop app. */
    native?: boolean;
  } => ({})
);
/** Stands for the surface of the page, which gives its stream to the window. */
function usePageStream() {
  const events = useContext(BrowserPageContext);
  const connect = events?.connect;
  useEffect(() => {
    shownPage.events = events;
  }, [events]);
  useEffect(() => {
    connect?.(shownPage.stream);
    return () => connect?.(undefined);
  }, [connect]);
}
vi.mock("../electron-browser-host", async importOriginal => {
  const original = await importOriginal<typeof import("../electron-browser-host")>();
  function PageStandIn({ interactive, readOnly, onFirstPress, onPopup }: ElectronBrowserHostProps) {
    usePageStream();
    return (
      <canvas
        aria-label="Page"
        tabIndex={0}
        data-interactive={interactive}
        data-read-only={readOnly}
        onPointerDown={() => {
          if (interactive) void onFirstPress?.();
        }}
        onDoubleClick={() => onPopup("https://payment.example/start")}
      />
    );
  }
  function ElectronBrowserHost(props: ElectronBrowserHostProps) {
    const Host = shownPage.native ? original.ElectronBrowserHost : PageStandIn;
    return <Host {...props} />;
  }
  return { ElectronBrowserHost };
});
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
const tab = browserTabFixture({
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
});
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
  expect(page.closest("[inert]")).not.toBeNull();
  await client.invalidateQueries({ queryKey });
  await waitFor(() => expect(page).toHaveAttribute("data-interactive", "true"));
  expect(page.closest("[inert]")).toBeNull();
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

it.each([
  ["closed_by_page", null],
  ["navigation_blocked", "The browser blocked this popup."],
  ["loop_ended", "This tab closed when its Loop finished."],
  ["session_archived", "This tab closed when its session was archived."],
  ["session_deleted", "Its session was archived or deleted. The address is still in the journal."],
] as const)("handles the close reason %s from the tab request", async (reason, description) => {
  const onClose = vi.fn();
  const request = vi
    .spyOn(api, "daemonFetch")
    .mockResolvedValue(
      Response.json(
        { error: { code: "browser_tab_not_found", message: "Tab not found.", reason } },
        { status: 404 }
      )
    );
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BrowserWindowApp {...app} onClose={onClose} />
    </QueryClientProvider>
  );
  if (description === null) {
    await waitFor(() => expect(onClose).toHaveBeenCalledOnce());
    expect(screen.queryByText("This tab closed")).toBeNull();
  } else {
    await screen.findByText(description);
    expect(onClose).not.toHaveBeenCalled();
  }
  expect(request).toHaveBeenCalledOnce();
});

function ClosedPages() {
  const closed = useBrowserRecentlyClosed(app, "");
  return (
    <ul aria-label="Closed pages">
      {closed.map(page => (
        <li key={page.tab_id}>{page.title}</li>
      ))}
    </ul>
  );
}

it("shows the page again after Reopen and takes it off the closed tabs", async () => {
  const user = userEvent.setup();
  let open = false;
  const closedTab: BrowserTab = { ...tab, closed_at: "2026-12-22T04:00:00Z" };
  vi.mocked(browserApi.list).mockImplementation(async (_scope, filters) => {
    if (filters?.closed) return browserTabPageFixture(open ? [] : [closedTab]);
    return browserTabPageFixture(open ? [tab] : []);
  });
  const get = vi.spyOn(browserApi, "get").mockImplementation(async () => {
    if (open) return tab;
    throw new BrowserApiError(
      "Tab not found.",
      404,
      "browser_tab_not_found",
      undefined,
      "loop_ended"
    );
  });
  const reopen = vi.spyOn(browserApi, "reopenTab").mockImplementation(async () => {
    open = true;
    return tab;
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BrowserWindowApp {...app} />
      <ClosedPages />
    </QueryClientProvider>
  );
  await user.click(await screen.findByRole("button", { name: "Reopen" }));
  await screen.findByLabelText("Page");
  await waitFor(() =>
    expect(screen.getByRole("list", { name: "Closed pages" })).toBeEmptyDOMElement()
  );
  expect(screen.queryByRole("button", { name: "Reopen" })).toBeNull();
  expect(reopen).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    tab.tab_id
  );
  expect(get).toHaveBeenCalledTimes(2);
});

function WindowToolbar() {
  return <div data-testid="toolbar">{useTopbarSlotValue()?.toolbar}</div>;
}

function WindowTabLabel() {
  return <span>{useTopbarSlotValue()?.tabLabel}</span>;
}

it("keeps a protected dormant tab private and inactive in a read-only window", async () => {
  const client = new QueryClient();
  const saved: BrowserTab = { ...tab, state: "dormant", runtime: "auto", vault_tainted: true };
  vi.mocked(browserApi.list).mockResolvedValue(browserTabPageFixture([saved]));
  const get = vi.spyOn(browserApi, "get");
  const view = (focused: boolean) => (
    <QueryClientProvider client={client}>
      <TopbarSlotProvider>
        <WindowTabLabel />
        <BrowserWindowApp
          {...app}
          windowTitle="Browser · Build"
          readOnly
          focused={focused}
          visible
        />
      </TopbarSlotProvider>
    </QueryClientProvider>
  );
  const { rerender } = render(view(false));
  await screen.findByText("This tab is asleep");
  expect(screen.getByText("Browser · Build")).toBeInTheDocument();
  rerender(view(true));
  expect(screen.queryByText(/Shop/)).toBeNull();
  expect(screen.queryByRole("button", { name: "Reopen" })).toBeNull();
  expect(get).not.toHaveBeenCalled();
});

it("resumes the focused foreground tab once on a cold restore", async () => {
  const client = new QueryClient();
  const saved: BrowserTab = {
    ...tab,
    state: "dormant",
    origin: { creator_kind: "human", background: false },
  };
  vi.mocked(browserApi.list).mockResolvedValue(browserTabPageFixture([saved]));
  const get = vi.spyOn(browserApi, "get").mockResolvedValue({ ...tab, state: "ready" });
  const open = vi.spyOn(browserApi, "open");
  render(
    <QueryClientProvider client={client}>
      <BrowserWindowApp {...app} focused visible />
    </QueryClientProvider>
  );
  await screen.findByLabelText("Page");
  expect(get).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    saved.tab_id,
    expect.any(AbortSignal)
  );
  expect(open).not.toHaveBeenCalled();
});

it.each(["Retry", "refocus"])("keeps a failed resume inactive until %s", async action => {
  const client = new QueryClient();
  const saved: BrowserTab = { ...tab, state: "dormant" };
  vi.mocked(browserApi.list).mockResolvedValue(browserTabPageFixture([saved]));
  const resume = createDeferred<BrowserTab>();
  const get = vi
    .spyOn(browserApi, "get")
    .mockReturnValueOnce(resume.promise)
    .mockResolvedValue({ ...tab, state: "ready" });
  const view = (focused: boolean) => (
    <QueryClientProvider client={client}>
      <BrowserWindowApp {...app} focused={focused} visible />
    </QueryClientProvider>
  );
  const { rerender } = render(view(true));
  await waitFor(() => expect(get).toHaveBeenCalledOnce());
  // The sibling window's list omits this tab until the daemon finishes restoring it.
  act(() => {
    client.setQueryData(browserKeys.tabList(app), {
      pages: [browserTabPageFixture()],
      pageParams: [""],
    });
  });
  rerender(view(true));
  resume.reject(new Error("Offline"));
  const retry = await screen.findByRole("button", { name: "Retry" });
  expect(screen.getByText("Offline")).toBeInTheDocument();
  rerender(view(true));
  await act(() => client.invalidateQueries({ queryKey: browserKeys.tab(app, tab.tab_id) }));
  expect(get).toHaveBeenCalledOnce();
  if (action === "Retry") await userEvent.click(retry);
  else {
    rerender(view(false));
    expect(get).toHaveBeenCalledOnce();
    rerender(view(true));
  }
  await screen.findByLabelText("Page");
  expect(get).toHaveBeenCalledTimes(2);
});

it.each([
  ["selected", "ready"],
  ["selected", "failed"],
  ["restored", "ready"],
  ["restored", "failed"],
  ["late", "ready"],
  ["late", "failed"],
])("mounts a %s page of the desktop app before its wake is %s", async (start, outcome) => {
  const opens = new Set<(data: Record<string, unknown>) => void>();
  const on = vi.fn<BrowserDesktopBridge["on"]>((event, handler) => {
    if (event === "open_tab") opens.add(handler);
    return () => void opens.delete(handler);
  });
  vi.stubGlobal("compozyShell", { browser: { on } });
  const saved: BrowserTab = { ...tab, state: "dormant", runtime: "desktop" };
  vi.mocked(browserApi.list).mockResolvedValue(browserTabPageFixture([saved]));
  // The daemon ends the first read only after the window mounts the page.
  const wake = createDeferred<BrowserTab>();
  const get = vi
    .spyOn(browserApi, "get")
    .mockReturnValueOnce(wake.promise)
    .mockResolvedValueOnce({ ...saved, state: "attaching" });
  const client = new QueryClient();
  // The strip starts the wake when the operator selects the page.
  if (start !== "restored") void client.prefetchQuery(browserQueries.tab(app, saved.tab_id));
  // The app asked for the page before its window mounted, and the shell read the view.
  if (start === "late") await readAttachingView(client, app, saved.tab_id);
  render(
    <QueryClientProvider client={client}>
      <BrowserWindowApp {...app} focused visible />
    </QueryClientProvider>
  );
  const open = (tab_id: string) =>
    act(() => {
      for (const handler of opens) handler({ tab_id });
    });
  if (start !== "late") {
    await waitFor(() => expect(get).toHaveBeenCalledOnce());
    open("brw_other");
    expect(get).toHaveBeenCalledOnce();
    expect(screen.queryByLabelText("Page")).toBeNull();
    open(saved.tab_id);
  }
  expect(await screen.findByLabelText("Page")).toHaveAttribute("data-interactive", "false");
  // The daemon lists the page as asleep until its wake ends.
  await act(async () => {
    const pages = { pages: [browserTabPageFixture([saved])], pageParams: [""] };
    const view = client.getQueryState(browserKeys.tab(app, saved.tab_id));
    const updatedAt = (view?.dataUpdatedAt ?? 0) + 1;
    client.setQueryData(browserKeys.tabList(app), pages, { updatedAt });
    // Query observers render in the next timer task.
    await new Promise(resolve => setTimeout(resolve));
  });
  expect(screen.getByLabelText("Page")).toHaveAttribute("data-interactive", "false");
  if (outcome === "ready") {
    wake.resolve({ ...saved, state: "ready" });
    await waitFor(() =>
      expect(screen.getByLabelText("Page")).toHaveAttribute("data-interactive", "true")
    );
    expect(get).toHaveBeenCalledTimes(2);
  } else {
    wake.reject(new Error("Offline"));
    const retry = await screen.findByRole("button", { name: "Retry" });
    expect(screen.queryByLabelText("Page")).toBeNull();
    expect(get).toHaveBeenCalledTimes(2);

    // The old view mounts the page at once, and the page then attaches by itself.
    const again = createDeferred<BrowserTab>();
    get.mockReturnValueOnce(again.promise);
    await userEvent.click(retry);
    expect(await screen.findByLabelText("Page")).toHaveAttribute("data-interactive", "false");
    again.resolve({ ...saved, state: "ready" });
    await waitFor(() =>
      expect(screen.getByLabelText("Page")).toHaveAttribute("data-interactive", "true")
    );
    expect(get).toHaveBeenCalledTimes(3);
  }
});

it.each(["ready", "failed"])(
  "keeps the wake of a page that an event names until it is %s",
  async outcome => {
    vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
    const saved: BrowserTab = { ...tab, state: "dormant", runtime: "desktop" };
    vi.mocked(browserApi.list).mockResolvedValue(browserTabPageFixture([saved]));
    const wake = createDeferred<BrowserTab>();
    const get = vi
      .spyOn(browserApi, "get")
      .mockReturnValueOnce(wake.promise)
      .mockResolvedValueOnce({ ...saved, state: "attaching" })
      .mockResolvedValue({ ...saved, state: "ready", position: 7 });
    const client = new QueryClient();
    void client.prefetchQuery(browserQueries.tab(app, saved.tab_id));
    await readAttachingView(client, app, saved.tab_id);
    const source = new EventTarget();
    const eventSourceFactory = () =>
      Object.assign(source, { close: () => {}, onmessage: null, onerror: null, onopen: null });
    function LiveWindow() {
      useBrowserCatalogStream(app, { eventSourceFactory });
      return <BrowserWindowApp {...app} focused visible />;
    }
    render(
      <QueryClientProvider client={client}>
        <LiveWindow />
      </QueryClientProvider>
    );
    await screen.findByLabelText("Page");

    // The operator moves another page of the group while this one wakes.
    const data = JSON.stringify({
      catalog: { epoch: "one", seq: 1 },
      kind: "upserted",
      workspace_id: app.workspaceId,
      profile_id: "p_default",
      tab_id: saved.tab_id,
      home_session_id: "",
    });
    await act(async () => {
      source.dispatchEvent(new MessageEvent("browser_catalog_changed", { data }));
    });
    expect(get).toHaveBeenCalledTimes(2);
    if (outcome === "ready") {
      wake.resolve({ ...saved, state: "ready", position: 1 });
      // The answer of the wake can be older than the event, so the page is read one more time.
      const detail = browserKeys.tab(app, saved.tab_id);
      await waitFor(() =>
        expect(client.getQueryData<BrowserTab>(detail)).toMatchObject({
          state: "ready",
          position: 7,
        })
      );
      expect(get).toHaveBeenCalledTimes(3);
    } else {
      wake.reject(new Error("Offline"));
      expect(await screen.findByRole("button", { name: "Retry" })).toBeVisible();
      // Another read would wake the page again without the operator.
      expect(get).toHaveBeenCalledTimes(2);
    }
  }
);

it("keeps a background page asleep while its window is hidden and wakes the same page when it shows", async () => {
  const client = new QueryClient();
  const saved: BrowserTab = {
    ...tab,
    state: "dormant",
    runtime: "auto",
    origin: { creator_kind: "agent", background: true },
    viewer: { can_close: true, can_drive: false, driving: false },
  };
  vi.mocked(browserApi.list).mockImplementation(async (_scope, filters) =>
    filters?.cursor
      ? browserTabPageFixture([saved])
      : browserTabPageFixture([{ ...tab, tab_id: "brw_0" }], { next_cursor: "brw_0" })
  );
  const wake = createDeferred<BrowserTab>();
  const get = vi.spyOn(browserApi, "get").mockReturnValue(wake.promise);
  const open = vi.spyOn(browserApi, "open");
  const view = (visible: boolean) => (
    <QueryClientProvider client={client}>
      <TopbarSlotProvider>
        <WindowTabLabel />
        <BrowserWindowApp
          {...app}
          windowTitle="Browser · Build"
          focused={false}
          visible={visible}
        />
      </TopbarSlotProvider>
    </QueryClientProvider>
  );
  const { rerender } = render(view(false));
  await screen.findByText("This tab is asleep");
  expect(screen.getByText("Browser · Build")).toBeInTheDocument();
  expect(get).not.toHaveBeenCalled();
  rerender(view(true));
  await screen.findByRole("status", { name: "Loading page" });
  expect(screen.queryByText("This tab is asleep")).toBeNull();
  await act(async () => wake.resolve({ ...tab, state: "ready" }));
  await screen.findByLabelText("Page");
  expect(screen.getByText("Browser · Build")).toBeInTheDocument();
  expect(get).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    tab.tab_id,
    expect.any(AbortSignal)
  );
  expect(open).not.toHaveBeenCalled();
});

it("reads a changed page again only when its window shows, because a read wakes a sleeping page", async () => {
  const client = new QueryClient();
  const get = vi.spyOn(browserApi, "get").mockResolvedValue({ ...tab, state: "ready" });
  const view = (visible: boolean) => (
    <QueryClientProvider client={client}>
      <BrowserWindowApp {...app} focused={visible} visible={visible} />
    </QueryClientProvider>
  );
  const { rerender } = render(view(true));
  await screen.findByLabelText("Page");
  rerender(view(false));
  get.mockClear();
  await act(() => client.invalidateQueries({ queryKey: browserKeys.tab(app, tab.tab_id) }));
  expect(screen.getByLabelText("Page")).toBeInTheDocument();
  expect(get).not.toHaveBeenCalled();
  rerender(view(true));
  await waitFor(() => expect(get).toHaveBeenCalledOnce());
});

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
  const address = await screen.findByRole("combobox", { name: "Address" });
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
  const page = await screen.findByLabelText("Page");
  page.focus();
  fireEvent.keyDown(page, { key: "f", ctrlKey: true });
  const fromPage = await screen.findByLabelText("Find on page");
  fireEvent.keyDown(fromPage, { key: "Escape" });
  expect(page).toHaveFocus();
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
  const entries = Array.from({ length: 200 }, (_, i) => ({
    kind: "console",
    seq: i + 1,
    timestamp: "2026-12-19T12:00:00Z",
    text: "Event " + (i + 1),
  }));
  vi.spyOn(browserApi, "logs").mockImplementation(async (_scope, id, filters) => {
    const after = Number(filters?.after_seq || 0);
    const next = Math.min(entries.length, after + Number(filters?.limit));
    return {
      tab_id: id,
      entries: entries.slice(after, next),
      next_after_seq: next,
      has_more: next < entries.length,
      dropped_before_seq: 0,
    };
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
  await user.click(screen.getByRole("button", { name: "Show newer" }));
  await screen.findByText("Event 200");
  expect(screen.queryByText("Event 100")).toBeNull();
  expect(screen.queryByRole("button", { name: "Show newer" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "Show earliest" }));
  await screen.findByText("Event 100");
});

function displayTab(current: BrowserTab, visible = true) {
  const client = new QueryClient();
  vi.spyOn(browserApi, "get").mockResolvedValue(current);
  const view = render(
    <QueryClientProvider client={client}>
      <TopbarSlotProvider>
        <WindowTabLabel />
        <WindowToolbar />
        <BrowserWindowApp {...app} windowTitle="Browser · Build" focused visible={visible} />
      </TopbarSlotProvider>
    </QueryClientProvider>
  );
  return { ...view, client };
}

it("finds text on a free page without evaluating code or taking control", async () => {
  const find = vi
    .spyOn(browserApi, "find")
    .mockResolvedValueOnce({ active_index: 1, count: 3, truncated: false })
    .mockResolvedValueOnce({ active_index: 3, count: 3, truncated: true })
    .mockResolvedValue({ active_index: 0, count: 0, truncated: false });
  const evaluate = vi.spyOn(browserApi, "evaluate");
  const control = vi.spyOn(browserApi, "control");
  displayTab({ ...tab, control: { ...tab.control, owner: "unclaimed" } });
  fireEvent.keyDown(await screen.findByLabelText("Page"), { key: "f", metaKey: true });
  const search = await screen.findByLabelText("Find on page");
  fireEvent.change(search, { target: { value: "price" } });
  await screen.findByText("1/3");
  fireEvent.keyDown(search, { key: "Enter", shiftKey: true });
  await screen.findByText("3/3+");
  fireEvent.keyDown(search, { key: "Enter" });
  await screen.findByText("No match");
  find.mockResolvedValueOnce({ active_index: 2, count: 3, truncated: false });
  fireEvent.keyDown(search, { key: "Enter", keyCode: 229 });
  const back = { key: "G", code: "KeyG", metaKey: true, shiftKey: true };
  expect(fireEvent.keyDown(search, back)).toBe(false);
  await screen.findByText("2/3");
  fireEvent.keyDown(search, { key: "Escape" });
  expect(find.mock.calls.map(([, id, body]) => [id, body])).toEqual([
    [tab.tab_id, { query: "price", direction: "forward" }],
    [tab.tab_id, { query: "price", direction: "backward" }],
    [tab.tab_id, { query: "price", direction: "forward" }],
    [tab.tab_id, { query: "price", direction: "backward" }],
    [tab.tab_id, { direction: "close" }],
  ]);
  expect(evaluate).not.toHaveBeenCalled();
  expect(control).not.toHaveBeenCalled();
});

it("takes a free page once for two presses before the first response", async () => {
  const pending = createDeferred<Awaited<ReturnType<typeof browserApi.control>>>();
  const take = vi.spyOn(browserApi, "control").mockReturnValue(pending.promise);
  vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
  displayTab({
    ...tab,
    viewer: { can_close: true, can_drive: true, driving: false },
    control: { ...tab.control, owner: "unclaimed" },
  });
  const page = await screen.findByLabelText("Page");
  expect(screen.queryByText("Take control")).toBeNull();
  fireEvent.pointerDown(page);
  fireEvent.pointerDown(page);
  await waitFor(() => expect(take).toHaveBeenCalledOnce());
  expect(take.mock.calls[0]?.[2]).toEqual({ action: "take" });
  pending.resolve({ tab_id: tab.tab_id, control: { ...tab.control, epoch: 2 } });
});

it("focuses the page when Take control succeeds", async () => {
  const control = { ...tab.control, epoch: 2 };
  const request = vi
    .spyOn(browserApi, "control")
    .mockResolvedValue({ tab_id: tab.tab_id, control });
  vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
  displayTab({ ...tab, control: { ...tab.control, owner: "agent:review" } });
  const take = await screen.findByRole("button", { name: "Take control" });
  const page = screen.getByLabelText("Page");
  expect(page).toHaveAttribute("data-interactive", "false");
  fireEvent.pointerMove(page);
  fireEvent.pointerDown(page);
  fireEvent.keyDown(page, { key: "Enter" });
  expect(request).not.toHaveBeenCalled();
  vi.mocked(browserApi.get).mockResolvedValue({ ...tab, control });
  await userEvent.click(take);
  await screen.findByRole("button", { name: "Return to agent" });
  expect(request).toHaveBeenCalledOnce();
  expect(page).toHaveAttribute("data-interactive", "true");
  expect(page).toHaveFocus();
});

it.each<[string, Partial<BrowserTab>]>([
  ["a sign-in form", { pending_dialog: promptFixtures.auth }],
  ["a file chooser", { pending_file_choosers: [promptFixtures.chooser] }],
])("gives the keyboard to %s of a desktop page after Take control", async (_name, prompt) => {
  const stage = document.createElement("div");
  stage.dataset.browserGuest = tab.tab_id;
  const guest = document.createElement("webview");
  guest.tabIndex = 0;
  stage.append(guest);
  document.body.append(stage);
  onTestFinished(() => stage.remove());
  // Electron confirms this focus later, and then takes the keyboard from the prompt.
  const focusPage = vi.spyOn(guest, "focus");
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
  const current: BrowserTab = { ...tab, ...prompt, runtime: "desktop" };
  const control = { ...tab.control, epoch: 2 };
  vi.spyOn(browserApi, "control").mockResolvedValue({ tab_id: tab.tab_id, control });
  displayTab({ ...current, control: { ...tab.control, owner: "agent:review" } });
  const take = await screen.findByRole("button", { name: "Take control" });
  expect(screen.queryByRole("dialog")).toBeNull();
  vi.mocked(browserApi.get).mockResolvedValue({ ...current, control });
  await userEvent.click(take);
  const dialog = await screen.findByRole("dialog");
  await waitFor(() => expect(dialog).toContainElement(document.activeElement as HTMLElement));
  expect(focusPage).not.toHaveBeenCalled();
});

it("names the sign-in requester separately from the driver with the annotation panel closed", async () => {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
  const control = { ...tab.control, owner: "agent:review", login_req_id: "login" };
  vi.spyOn(browserApi, "get").mockResolvedValue({ ...tab, control });
  client.setQueryData(browserKeys.login(app, tab.tab_id, "login"), {
    request_id: "login",
    session_id: "checkout",
    status: "pending",
    url: "https://shop.example/login",
  });
  render(
    <QueryClientProvider client={client}>
      <BrowserWindowApp
        {...app}
        tabSessions={[
          { id: "review", title: "Review changes" },
          { id: "checkout", title: "Test checkout" },
        ]}
      />
    </QueryClientProvider>
  );
  await screen.findByText("Test checkout needs you to sign in to shop.example");
});

it("confirms a streamed takeover before enabling Return to agent without a second take", async () => {
  const client = new QueryClient();
  const agentTab = {
    ...tab,
    control: { ...tab.control, owner: "agent:review" },
    viewer: { can_close: true, can_drive: true, driving: false },
  };
  const control = { ...tab.control, epoch: 2 };
  const snapshot = createDeferred<BrowserTab>();
  const get = vi
    .spyOn(browserApi, "get")
    .mockResolvedValueOnce(agentTab)
    .mockReturnValue(snapshot.promise);
  const take = vi.spyOn(browserApi, "control");
  vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
  const view = (tabSessions: BrowserWindowAppProps["sessions"]) => (
    <QueryClientProvider client={client}>
      <TopbarSlotProvider>
        <WindowToolbar />
        <BrowserWindowApp {...app} tabSessions={tabSessions} />
      </TopbarSlotProvider>
    </QueryClientProvider>
  );
  const { rerender } = render(view([{ id: "review", title: "Review changes" }]));
  await screen.findByRole("button", { name: "Take control" });
  expect(screen.getByText("Review changes uses this page.")).toBeInTheDocument();
  act(() => {
    client.setQueryData(browserKeys.tab(app, tab.tab_id), { ...agentTab, control });
  });
  await screen.findByText("Transferring control…");
  expect(screen.queryByRole("button", { name: "Return to agent" })).toBeNull();
  snapshot.resolve({
    ...agentTab,
    control,
    viewer: { ...agentTab.viewer, driving: true },
    use: { waiting: [{ session_id: "review", label: "" }] },
  });
  expect(await screen.findByRole("button", { name: "Return to agent" })).toBeEnabled();
  rerender(view([]));
  expect(
    screen.getByRole("img", { name: "You have control. Review changes is waiting." })
  ).toBeInTheDocument();
  expect(get).toHaveBeenCalledTimes(2);
  expect(take).not.toHaveBeenCalled();
});

it("resolves view-only access before mounting the surface", async () => {
  const request = vi.spyOn(browserApi, "control");
  displayTab({ ...tab, viewer: { can_close: false, can_drive: false, driving: false } });
  const page = await screen.findByLabelText("Page");
  expect(page).toHaveAttribute("data-read-only", "true");
  expect(page).toHaveAttribute("data-interactive", "false");
  fireEvent.pointerDown(page);
  expect(request).not.toHaveBeenCalled();
  expect(screen.getByText("You can view this page only.")).toBeInTheDocument();
});
it.each(["human:operator", "unclaimed"])(
  "keeps the native host while DevTools suspends input for %s",
  async owner => {
    const toggleDevTools = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("compozyShell", { browser: { on: () => () => {}, toggleDevTools } });
    vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
    displayTab({
      ...tab,
      runtime: "desktop",
      viewer: { can_close: true, can_drive: false, driving: owner !== "unclaimed" },
      control: { ...tab.control, owner, devtools: true },
    });
    const page = await screen.findByLabelText("Page");
    expect(page).toHaveAttribute("data-read-only", "false");
    expect(page).toHaveAttribute("data-interactive", "false");
    await userEvent.click(screen.getByRole("button", { name: "Close DevTools" }));
    expect(toggleDevTools).toHaveBeenCalledExactlyOnceWith(tab.tab_id);
  }
);

it("releases an operator tab from More without showing the agent strip", async () => {
  const control = vi.spyOn(browserApi, "control").mockResolvedValue({
    control: { ...tab.control, owner: "unclaimed", epoch: 2 },
    tab_id: tab.tab_id,
  });
  displayTab(tab);
  await screen.findByLabelText("Page");
  expect(screen.queryByRole("button", { name: "Return to agent" })).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "More" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Release control" }));
  expect(control).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    tab.tab_id,
    { action: "release" }
  );
});
it.each([
  ["desktop", "profile_lease"],
  ["headless", "profile_lease"],
  ["headless", "unattended"],
] as const)("keeps a %s tab quiet when its runtime reason is %s", async (runtime, reason) => {
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
  displayTab({ ...tab, runtime, runtime_reason: reason });
  await screen.findByLabelText("Page");
  expect(screen.queryByRole("button", { name: "Use this computer" })).toBeNull();
});

it("names the agents' profile without a profile list and never offers this computer", async () => {
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
  const profiles = vi.spyOn(browserApi, "profiles");
  displayTab({ ...tab, browser_profile: "compozy_agents", runtime_reason: "attach_failed" });
  await screen.findByLabelText("Page");
  await userEvent.click(screen.getByRole("button", { name: "More" }));
  const menu = await screen.findByRole("menu");
  expect(menu).toHaveTextContent("Agents");
  expect(menu).toHaveTextContent("Clear cookies and cache");
  expect(screen.queryByText("Use this computer")).toBeNull();
  expect(profiles).not.toHaveBeenCalled();
});

it("explains a streamed tab and confirms the switch before moving any tabs", async () => {
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
  const change = vi.spyOn(browserApi, "runtime");
  vi.mocked(browserApi.list).mockResolvedValue(
    browserTabPageFixture([tab, { ...tab, tab_id: "brw_2" }])
  );
  displayTab({ ...tab, runtime_reason: "desktop_unavailable" });
  await screen.findByText(/desktop app was unavailable/);
  await userEvent.click(screen.getByRole("button", { name: "Use this computer" }));
  await screen.findByText(/reloads 2 tabs in Default/);
  expect(
    screen.getByRole("dialog", { name: "Switch all tabs in this browser profile?" })
  ).toBeInTheDocument();
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Move 2 tabs to this computer" })).toBeEnabled()
  );
  expect(change).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  await userEvent.click(await screen.findByRole("button", { name: "Dismiss notice" }));
  expect(screen.queryByText(/desktop app was unavailable/)).toBeNull();
  expect(change).not.toHaveBeenCalled();
});

it("uses the snapshot for history and renders navigation failures inside the viewport", async () => {
  displayTab({
    ...tab,
    can_go_back: true,
    can_go_forward: false,
    load_error: { code: "net::ERR_CONNECTION_REFUSED", url: tab.url },
  });
  await screen.findByRole("heading", { name: "The server refused the connection" });
  expect(screen.getByText("net::ERR_CONNECTION_REFUSED")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Back" })).toBeEnabled();
  expect(screen.getByRole("button", { name: "Forward" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
});

it.each([
  ["https://shop.example/order?id=42#items", false],
  [undefined, true],
] as const)(
  "retries the full failed address or reloads when the retry URL is %s",
  async (retry_url, reload) => {
    const navigate = vi.spyOn(browserApi, "navigate").mockResolvedValue({
      tab_id: tab.tab_id,
      title: tab.title,
      url: tab.url,
      http_status: 200,
      load_error: "",
    });
    displayTab({
      ...tab,
      load_error: {
        code: "net::ERR_CONNECTION_REFUSED",
        url: "https://shop.example/order",
        retry_url,
      },
    });
    const retry = await screen.findByRole("button", { name: "Retry" });
    const failedAddress = "https://shop.example/order";
    expect(screen.getByRole("combobox", { name: "Address" })).toHaveValue(
      retry_url ?? failedAddress
    );
    expect(screen.getByText("Browser · Build")).toBeInTheDocument();
    await userEvent.click(retry);
    expect(navigate).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ workspaceId: app.workspaceId }),
      tab.tab_id,
      expect.objectContaining({ url: retry_url ?? "", reload }),
      expect.any(AbortSignal)
    );
  }
);

// UT-045 of Browser Quality.
const untrusted = "This certificate is not trusted";
const notLoaded = "This page could not load";
it.each([
  ["net::ERR_NAME_NOT_RESOLVED", "search-x", "We could not find this site", /Check the address/],
  [
    "net::ERR_CONNECTION_REFUSED",
    "server",
    "The server refused the connection",
    /server is running/,
  ],
  ["net::ERR_CONNECTION_RESET", "globe", notLoaded, /connection closed/],
  ["net::ERR_INTERNET_DISCONNECTED", "wifi-off", "You are offline", /network connection/],
  ["net::ERR_TIMED_OUT", "clock", "The site took too long", /page took too long to load/],
  ["net::ERR_CONNECTION_TIMED_OUT", "clock", "The site took too long", /too long to accept/],
  ["net::ERR_SSL_PROTOCOL_ERROR", "globe", notLoaded, /could not establish a secure connection/],
  ["net::ERR_CERT_COMMON_NAME_INVALID", "shield-alert", untrusted, /certificate does not match/],
  ["net::ERR_CERT_DATE_INVALID", "shield-alert", untrusted, /not valid on the current date/],
  ["net::ERR_CERT_AUTHORITY_INVALID", "shield-alert", untrusted, /does not trust the issuer/],
  ["net::ERR_TOO_MANY_REDIRECTS", "globe", notLoaded, /redirected the browser too many times/],
  ["net::ERR_ABORTED", "globe", notLoaded, /stopped loading the page/],
  ["net::ERR_BLOCKED_BY_CLIENT", "ban", "A rule blocked this page", /does not permit this address/],
  [
    "renderer_crashed",
    "triangle-alert",
    "This page stopped unexpectedly",
    /Select Retry to load the page again/,
  ],
  ["load_failed", "globe", notLoaded, /could not open this address/],
] as const)("explains the navigation failure %s in the tab", (code, icon, title, message) => {
  const { container } = render(
    <BrowserViewportState state="failed" loadCode={code} onRetry={vi.fn()} onBack={vi.fn()} />
  );
  expect(screen.getByRole("heading", { name: title })).toBeInTheDocument();
  expect(screen.getByText(message)).toBeInTheDocument();
  expect(screen.getByText(code)).toBeInTheDocument();
  expect(container.querySelector("svg")).toHaveClass("lucide-" + icon);
  const goesBack = icon === "shield-alert" || icon === "ban";
  expect(screen.getAllByRole("button").map(button => button.textContent)).toEqual([
    goesBack ? "Go back" : "Retry",
  ]);
});

const selfSigned = viewportFixtures.certificate.certificate.certificate;
const refusedCertificate: BrowserTab = {
  ...tab,
  can_go_back: true,
  load_error: {
    code: "net::ERR_CERT_AUTHORITY_INVALID",
    url: "https://localhost:8443/",
    certificate: selfSigned,
  },
};

it("trusts the certificate on screen and asks for a review when it changed", async () => {
  const trust = vi
    .spyOn(browserApi, "trustCertificate")
    .mockRejectedValue(new BrowserApiError("Changed.", 409, "browser_control_lost"));
  displayTab(refusedCertificate);
  const open = await screen.findByRole("button", { name: "Trust and open" });
  expect(screen.getByText(selfSigned.fingerprint)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Go back" })).toBeEnabled();
  vi.mocked(browserApi.get).mockResolvedValue({
    ...refusedCertificate,
    load_error: {
      ...refusedCertificate.load_error!,
      certificate: { ...selfSigned, challenge_id: "crt_next" },
    },
  });
  await userEvent.click(open);
  await screen.findByText("The page changed. Review its certificate again.");
  await waitFor(() => expect(open).toBeEnabled());
  trust.mockResolvedValue({
    tab_id: tab.tab_id,
    origin: "https://localhost:8443",
    fingerprint: selfSigned.fingerprint,
    error_code: "net::ERR_CERT_AUTHORITY_INVALID",
  });
  vi.mocked(browserApi.get).mockResolvedValue(tab);
  await userEvent.click(open);
  await waitFor(() => expect(screen.queryByText(untrusted)).toBeNull());
  expect(trust.mock.calls.map(([, id, challenge]) => [id, challenge])).toEqual([
    [tab.tab_id, selfSigned.challenge_id],
    [tab.tab_id, "crt_next"],
  ]);
});

it.each([
  ["the runtime cannot trust it", { ...selfSigned, trustable: false }, false],
  ["the viewer only reads", selfSigned, true],
])("offers no trust when %s", async (_, certificate, readOnly) => {
  vi.spyOn(browserApi, "get").mockResolvedValue({
    ...refusedCertificate,
    load_error: { ...refusedCertificate.load_error!, certificate },
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BrowserWindowApp {...app} readOnly={readOnly} focused visible />
    </QueryClientProvider>
  );
  await screen.findByRole("heading", { name: untrusted });
  expect(screen.getByText(selfSigned.fingerprint)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Trust and open" })).toBeNull();
  expect(screen.queryAllByRole("button", { name: "Go back" })).toHaveLength(readOnly ? 0 : 1);
});

it("waits for a local server until Stop, which names the navigation of a page that does not load", async () => {
  const navigate = vi.spyOn(browserApi, "navigate").mockResolvedValue({
    tab_id: tab.tab_id,
    title: tab.title,
    url: tab.url,
    http_status: 0,
    load_error: "",
  });
  const refused: BrowserTab = {
    ...tab,
    loading: false,
    navigation_id: 42,
    load_error: { code: "net::ERR_CONNECTION_REFUSED", url: "http://localhost:3000/" },
  };
  displayTab({
    ...refused,
    waiting_for_server: { address: "localhost:3000", since: "2026-12-23T14:02:11Z" },
  });
  const waiting = "Waiting for localhost:3000";
  expect(await screen.findByRole("heading", { name: waiting })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  vi.mocked(browserApi.get).mockResolvedValue(refused);
  await userEvent.click(screen.getByRole("button", { name: "Stop" }));
  expect(navigate).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    tab.tab_id,
    expect.objectContaining({ direction: "stop", navigation_id: 42 }),
    expect.any(AbortSignal)
  );
  await waitFor(() => expect(screen.queryByText(waiting)).toBeNull());
  expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
});

it("names the rule that the page reports, without a second message for the refused command", async () => {
  const refusal = "The browser blocked this request.";
  vi.spyOn(browserApi, "navigate").mockRejectedValue(
    new BrowserApiError(refusal, 403, "browser_navigation_blocked")
  );
  const failed: BrowserTab = {
    ...tab,
    load_error: { code: "load_failed", url: "https://shop.example/admin" },
  };
  displayTab(failed);
  const retry = await screen.findByRole("button", { name: "Retry" });
  vi.mocked(browserApi.get).mockResolvedValue({
    ...failed,
    load_error: { ...failed.load_error!, code: "net::ERR_BLOCKED_BY_CLIENT" },
  });
  await userEvent.click(retry);
  expect(await screen.findByRole("heading", { name: "A rule blocked this page" })).toBeVisible();
  expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  expect(screen.queryByText(refusal)).toBeNull();
});

it("shows the generic failure for unknown codes from older browsers", () => {
  const code = "https://shop.example/?token=private";
  render(<BrowserViewportState state="failed" loadCode={code} />);
  expect(screen.getByText(/could not open this address/)).toBeInTheDocument();
  expect(screen.getByText("load_failed")).toBeInTheDocument();
  expect(screen.queryByText(/token=private/)).toBeNull();
});

it("delays the bar of a load, and offers Stop after ten seconds without a second message (UT-023)", async () => {
  fakeTimeouts();
  try {
    let current: BrowserTab = tab;
    const navigate = vi.spyOn(browserApi, "navigate").mockImplementation((_, __, { direction }) => {
      if (direction !== "stop") return new Promise(() => {});
      current = tab;
      return Promise.resolve({
        tab_id: tab.tab_id,
        title: tab.title,
        url: tab.url,
        http_status: 0,
        load_error: "",
      });
    });
    displayTab(tab);
    vi.mocked(browserApi.get).mockImplementation(async () => current);
    const advance = (time: number) => act(() => vi.advanceTimersByTimeAsync(time));
    await advance(10);
    fireEvent.keyDown(screen.getByLabelText("Page"), { key: "r", metaKey: true });
    await advance(0);
    expect(navigate).toHaveBeenCalledOnce();
    expect(navigate.mock.calls[0]?.[2]).toMatchObject({ readiness: "none", reload: true });
    await advance(199);
    expect(screen.queryByRole("progressbar")).toBeNull();
    await advance(2);
    expect(screen.getByRole("progressbar", { name: "Loading page" })).toBeInTheDocument();
    const announced = () =>
      screen.getAllByRole("status").filter(item => /Still loading/.test(item.textContent ?? ""));
    await advance(9_700);
    expect(announced()).toEqual([]);
    expect(screen.getAllByRole("button", { name: "Stop" })).toHaveLength(1);
    await advance(100);
    expect(announced().map(item => item.textContent)).toEqual(["Still loading shop.example"]);
    expect(screen.queryByText("This page could not load")).toBeNull();
    const messages: MutationRecord[] = [];
    const observer = new MutationObserver(records => messages.push(...records));
    observer.observe(announced()[0]!, { childList: true, characterData: true, subtree: true });
    await advance(20_000);
    observer.disconnect();
    expect(messages).toEqual([]);

    current = { ...tab, loading: true, navigation_id: 7 };
    fireEvent.click(screen.getAllByRole("button", { name: "Stop" }).at(-1)!);
    await advance(500);
    expect(navigate.mock.calls.at(-1)?.[2]).toMatchObject({ direction: "stop", navigation_id: 7 });
    expect(screen.queryByRole("progressbar")).toBeNull();
    expect(announced()).toEqual([]);
    expect(screen.getByLabelText("Page")).toHaveAttribute("data-interactive", "true");
  } finally {
    vi.useRealTimers();
  }
});

it("gives each load its own time, and keeps the time of a load that started here (UT-023)", async () => {
  fakeTimeouts();
  try {
    vi.spyOn(browserApi, "navigate").mockReturnValue(new Promise(() => {}));
    const { client } = displayTab({ ...tab, navigation_id: 1 });
    const advance = (time: number) => act(() => vi.advanceTimersByTimeAsync(time));
    const report = async (navigation_id: number) => {
      vi.mocked(browserApi.get).mockResolvedValue({ ...tab, loading: true, navigation_id });
      await act(() => client.invalidateQueries({ queryKey: browserKeys.tab(app, tab.tab_id) }));
      await advance(0);
    };
    const stalled = () =>
      screen.queryAllByRole("status").filter(item => /Still loading/.test(item.textContent ?? ""));
    await advance(10);
    fireEvent.keyDown(screen.getByLabelText("Page"), { key: "r", metaKey: true });
    await advance(6_000);
    await report(2);
    expect(screen.getByRole("progressbar", { name: "Loading page" })).toBeInTheDocument();
    await advance(4_100);
    expect(stalled()).toHaveLength(1);

    // An agent replaces the load, and no snapshot between the two says that the page is idle.
    await report(3);
    expect(stalled()).toEqual([]);
    expect(screen.queryByRole("progressbar")).toBeNull();
    await advance(300);
    expect(screen.getByRole("progressbar", { name: "Loading page" })).toBeInTheDocument();
    await advance(9_500);
    expect(stalled()).toEqual([]);
    await advance(300);
    expect(stalled()).toHaveLength(1);
  } finally {
    vi.useRealTimers();
  }
});

it("shows a command timeout above the page and keeps the page usable (UT-024)", async () => {
  const message = "The page did not answer in time.";
  vi.spyOn(browserApi, "navigate").mockRejectedValue(
    new BrowserApiError(message, 504, "browser_timeout")
  );
  displayTab(tab);
  const page = await screen.findByLabelText("Page");
  fireEvent.keyDown(page, { key: "r", metaKey: true });
  await screen.findByText(message);
  expect(screen.queryByText("This page could not load")).toBeNull();
  expect(page).toHaveAttribute("data-interactive", "true");
  expect(page.closest("[inert]")).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "Dismiss notice" }));
  expect(screen.queryByText(message)).toBeNull();
  expect(screen.getByLabelText("Page")).toBe(page);
});

it("does not wait for a slow page after Reload in the tab menu", async () => {
  vi.mocked(browserApi.list).mockResolvedValue(browserTabPageFixture([tab]));
  const navigate = vi.spyOn(browserApi, "navigate").mockReturnValue(new Promise(() => {}));
  const client = new QueryClient();
  const { result } = renderHook(() => useBrowserStrip(app), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  await waitFor(() => expect(result.current.tabs).toHaveLength(1));
  act(() => result.current.tabMenu(result.current.tabs[0]!)?.onAction("reload"));
  expect(navigate).toHaveBeenCalledOnce();
  expect(navigate.mock.calls[0]?.slice(1)).toEqual([
    tab.tab_id,
    expect.objectContaining({ reload: true, readiness: "none" }),
  ]);
});

it.each<[string, Partial<BrowserTab>, string]>([
  ["agent", { control: { ...tab.control, owner: "agent:review" } }, "Agent uses this page."],
  [
    "you",
    { use: { waiting: [{ session_id: "review", label: "Atlas" }] } },
    "You have control. Atlas is waiting.",
  ],
  ["transfer", { control: { ...tab.control, draining: true } }, "Transferring control…"],
  [
    "viewer",
    {
      control: { ...tab.control, owner: "unclaimed" },
      viewer: { can_close: false, can_drive: false, driving: false },
    },
    "You can view this page only.",
  ],
  [
    "another person",
    { viewer: { can_close: false, can_drive: false, driving: false } },
    "You can view this page only. Another person is driving.",
  ],
])(
  "shows the control of %s in the toolbar and puts nothing above the page (UT-026)",
  async (_, change, sentence) => {
    vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
    displayTab({ ...tab, ...change });
    await screen.findByLabelText("Page");
    const toolbar = screen.getByTestId("toolbar");
    expect(toolbar).toContainElement(screen.getByRole("img", { name: sentence }));
    for (const status of screen.getAllByRole("status")) expect(toolbar).toContainElement(status);
  }
);

it("refreshes the navigated tab without invalidating binary files or another tab", async () => {
  const client = new QueryClient();
  const files = [
    browserKeys.pdf(app, tab.tab_id, "document"),
    browserKeys.thumbnail(app, "shot", 320),
    browserKeys.artifact(app, "shot"),
  ];
  for (const key of files) client.setQueryData(key, new Blob(["cached"]));
  const other = browserKeys.tab(app, "brw_2");
  client.setQueryData(other, { ...tab, tab_id: "brw_2" });
  const get = vi.spyOn(browserApi, "get").mockResolvedValue(tab);
  vi.spyOn(browserApi, "navigate").mockResolvedValue({
    tab_id: tab.tab_id,
    title: tab.title,
    url: tab.url,
    http_status: 200,
    load_error: "",
  });
  render(
    <QueryClientProvider client={client}>
      <BrowserWindowApp {...app} focused visible />
    </QueryClientProvider>
  );
  fireEvent.keyDown(await screen.findByLabelText("Page"), { key: "r", metaKey: true });
  await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
  for (const key of [...files, other]) expect(client.getQueryState(key)?.isInvalidated).toBe(false);
});

it("stops only the navigation that the loading snapshot identifies", async () => {
  const navigate = vi.spyOn(browserApi, "navigate").mockResolvedValue({
    tab_id: tab.tab_id,
    title: tab.title,
    url: tab.url,
    http_status: 0,
    load_error: "",
  });
  const loading = { ...tab, navigation_id: 42, loading: true };
  displayTab(loading);
  await userEvent.click(await screen.findByRole("button", { name: "Stop" }));
  expect(navigate).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    tab.tab_id,
    expect.objectContaining({ direction: "stop", navigation_id: 42, url: "", reload: false }),
    expect.any(AbortSignal)
  );
});

it("opens page options directly and sends one choice to the original select", async () => {
  const send = vi.fn(() => true);
  const dismiss = vi.fn();
  render(
    <BrowserPagePrompts
      scope={app}
      tab={tab}
      menu={promptFixtures.menu}
      send={send}
      onRefresh={vi.fn()}
      onDismissMenu={dismiss}
    />
  );
  await screen.findByRole("listbox");
  expect(screen.getByRole("option", { name: "Standard", selected: true })).toBeInTheDocument();
  expect(screen.getByRole("option", { name: "Pickup" })).toHaveAttribute("aria-disabled", "true");
  await userEvent.click(screen.getByRole("option", { name: "Express" }));
  expect(send).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ type: "select_menu", index: 1, selector: "#delivery" })
  );
  expect(dismiss).toHaveBeenCalledOnce();
});

it("answers a native prompt once and recovers from a document conflict", async () => {
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
  const pending = createDeferred<Awaited<ReturnType<typeof browserApi.answerDialog>>>();
  const answer = vi.spyOn(browserApi, "answerDialog").mockReturnValue(pending.promise);
  displayTab({ ...tab, runtime: "desktop", pending_dialog: promptFixtures.dialog });
  const confirm = await screen.findByRole("button", { name: "OK" });
  expect(screen.getByText("shop.example says")).toBeInTheDocument();
  fireEvent.click(confirm);
  fireEvent.click(confirm);
  await waitFor(() => expect(answer).toHaveBeenCalledOnce());
  expect(answer.mock.calls[0]?.[2]).toEqual({
    dialog_id: "dialog-1",
    document_gen: 5,
    prompt_text: "Jordan",
    accept: true,
  });
  expect(confirm).toBeDisabled();
  pending.reject(new BrowserApiError("Old page", 409, "browser_stale_prompt"));
  await screen.findByRole("button", { name: "Refresh" });
  expect(confirm).toBeDisabled();
});

// UT-037 of Browser Quality: the page stays, and the operator repeats the action.
it.each(["the navigation", "30 seconds"])(
  "asks the operator to repeat the action after Leave until %s",
  async end => {
    fakeTimeouts(true);
    try {
      vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
      const page: BrowserTab = { ...tab, runtime: "desktop", navigation_id: 4 };
      vi.spyOn(browserApi, "answerDialog").mockResolvedValue({
        action: "dialog",
        tab_id: tab.tab_id,
        title: tab.title,
        url: tab.url,
        epoch: 2,
        ok: true,
        leave: "repeat_action",
      });
      const dialog = { ...promptFixtures.dialog, type: "beforeunload" };
      const { client } = displayTab({ ...page, pending_dialog: dialog });
      const leave = await screen.findByRole("button", { name: "Leave" });
      vi.mocked(browserApi.get).mockResolvedValue(page);
      fireEvent.click(leave);
      const notice = "You can leave now. Repeat your last action on the page.";
      expect(await screen.findByText(notice)).toBeVisible();
      expect(screen.queryByRole("dialog")).toBeNull();
      act(() => {
        if (end === "30 seconds") vi.advanceTimersByTime(30_000);
        else client.setQueryData(browserKeys.tab(app, tab.tab_id), { ...page, navigation_id: 5 });
      });
      await waitFor(() => expect(screen.queryByText(notice)).toBeNull());
    } finally {
      vi.useRealTimers();
    }
  }
);

it("requires explicit control before an agent's native prompt and hides its session ID on refusal", async () => {
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
  const pending = createDeferred<Awaited<ReturnType<typeof browserApi.control>>>();
  const control = vi.spyOn(browserApi, "control").mockReturnValue(pending.promise);
  const answer = vi.spyOn(browserApi, "answerDialog");
  const notice = vi.spyOn(toast, "error");
  displayTab({
    ...tab,
    runtime: "desktop",
    control: { ...tab.control, owner: "agent:session-private" },
    pending_dialog: promptFixtures.dialog,
  });
  const take = await screen.findByRole("button", { name: "Take control" });
  expect(screen.queryByRole("button", { name: "OK" })).toBeNull();
  expect(screen.getByLabelText("Page")).toHaveAttribute("data-interactive", "false");
  await userEvent.click(take);
  expect(control.mock.calls[0]?.[2]).toEqual({ action: "take" });
  expect(answer).not.toHaveBeenCalled();
  pending.reject(
    new BrowserApiError(
      "Session session-private controls this tab.",
      409,
      "browser_control_agent_conflict"
    )
  );
  await waitFor(() =>
    expect(notice).toHaveBeenCalledWith("Could not change control of this tab. Try again.")
  );
  expect(screen.queryByRole("button", { name: "OK" })).toBeNull();
  expect(screen.queryByText(/session-private/)).toBeNull();
  expect(answer).not.toHaveBeenCalled();
});
it("lets the operator retry the same prompt after a temporary control conflict", async () => {
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
  const answer = vi
    .spyOn(browserApi, "answerDialog")
    .mockRejectedValue(new BrowserApiError("Control changed.", 409, "browser_control_lost"));
  displayTab({ ...tab, runtime: "desktop", pending_dialog: promptFixtures.dialog });
  const confirm = await screen.findByRole("button", { name: "OK" });
  await userEvent.click(confirm);
  await screen.findByText("Control changed.");
  expect(confirm).toBeEnabled();
  expect(answer).toHaveBeenCalledOnce();
  await userEvent.click(confirm);
  expect(answer).toHaveBeenCalledTimes(2);
});
describe("The transfer of a page of the desktop app", () => {
  const draining: BrowserTab = {
    ...tab,
    runtime: "desktop",
    state: "ready",
    control: { ...tab.control, epoch: 2, draining: true },
    viewer: { can_close: true, can_drive: false, driving: true },
    pending_dialog: promptFixtures.dialog,
  };
  const taken: BrowserTab = {
    ...draining,
    control: { ...draining.control, draining: false },
    viewer: { can_close: true, can_drive: true, driving: true },
  };
  function showNativeTab(current: BrowserTab) {
    shownPage.native = true;
    let release: ((data: Record<string, unknown>) => void) | undefined;
    const on: BrowserDesktopBridge["on"] = (event, handler) => {
      if (event === "release") release = handler;
      return () => {};
    };
    vi.stubGlobal("compozyShell", {
      browser: {
        authorize: vi.fn().mockResolvedValue({ src: "about:blank#page", partition: "page" }),
        setDisplay: vi.fn().mockResolvedValue(undefined),
        on,
      },
    });
    // The guest outlives its window until the app releases it.
    onTestFinished(() => release?.({ tab_id: tab.tab_id }));
    vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
    vi.spyOn(browserApi, "attachTicket").mockResolvedValue({
      mode: "read",
      ticket: "once",
      expires_at: "2026-12-19T02:00:00Z",
    });
    const sockets: ReadSocket[] = [];
    class ReadSocket {
      static OPEN = 1;
      readyState = 1;
      onmessage?: (event: { data: string }) => void;
      send = vi.fn();
      close = vi.fn();
      constructor() {
        sockets.push(this);
      }
    }
    vi.stubGlobal("WebSocket", ReadSocket);
    displayTab(current);
    const changeControl = (next: BrowserTab) => {
      vi.mocked(browserApi.get).mockResolvedValue(next);
      act(() =>
        sockets[0]?.onmessage?.({ data: JSON.stringify({ type: "control", ...next.control }) })
      );
    };
    return { sockets, changeControl };
  }
  const transfer = { name: "Transferring control…" };
  it("ends after a late drain when the request to take control failed", async () => {
    const notice = vi.spyOn(toast, "error").mockReturnValue("control");
    vi.spyOn(browserApi, "control").mockImplementation(async () => {
      vi.mocked(browserApi.get).mockResolvedValue(draining);
      throw new BrowserApiError("The driver did not answer.", 409, "browser_control_lost");
    });
    const { sockets, changeControl } = showNativeTab({
      ...taken,
      control: { ...tab.control, owner: "agent:review" },
      viewer: { can_close: true, can_drive: true, driving: false },
    });
    await waitFor(() => expect(sockets).toHaveLength(1));
    fireEvent.click(await screen.findByRole("button", { name: "Take control" }));
    expect(await screen.findByRole("img", transfer)).toBeInTheDocument();
    expect(notice).toHaveBeenCalledOnce();
    expect(screen.queryByRole("button", { name: "OK" })).toBeNull();
    changeControl(taken);
    expect(await screen.findByRole("button", { name: "OK" })).toBeInTheDocument();
    expect(screen.queryByLabelText(transfer.name)).toBeNull();
    expect(sockets).toHaveLength(1);
  });
  it("ends when the window opened during a transfer from another caller", async () => {
    const { sockets, changeControl } = showNativeTab(draining);
    expect(await screen.findByRole("img", transfer)).toBeInTheDocument();
    await waitFor(() => expect(sockets).toHaveLength(1));
    changeControl(taken);
    expect(await screen.findByRole("button", { name: "OK" })).toBeInTheDocument();
    expect(screen.queryByLabelText(transfer.name)).toBeNull();
  });
});
it("translates the desktop attachment failure without requesting a new guest", async () => {
  const client = new QueryClient();
  const on = vi.fn<BrowserDesktopBridge["on"]>().mockReturnValue(vi.fn());
  const bridge: BrowserDesktopBridge = {
    authorize: vi.fn().mockRejectedValue(new Error("unavailable")),
    setDisplay: vi.fn(),
    showDownload: vi.fn(),
    toggleDevTools: vi.fn(),
    pick: vi.fn(),
    on,
  };
  const current: BrowserTab = { ...tab, runtime: "desktop" };
  function NativePage() {
    const { host, failure } = useDesktopPage({
      scope: app,
      tab: current,
      bridge,
      visible: false,
      interactive: true,
      readOnly: false,
      agentName: "Review",
      onPopup: vi.fn(),
    });
    return (
      <>
        <div hidden ref={host} />
        <span role="alert">{failure}</span>
      </>
    );
  }
  const page = (locale: "en" | "pt-BR") => (
    <QueryClientProvider client={client}>
      <LocaleProvider locale={locale}>
        <NativePage />
      </LocaleProvider>
    </QueryClientProvider>
  );
  const { rerender, unmount } = render(page("en"));
  try {
    await screen.findByText("Could not attach the desktop tab.");
    rerender(page("pt-BR"));
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Não foi possível conectar a aba do desktop."
    );
    expect(bridge.authorize).toHaveBeenCalledOnce();
  } finally {
    unmount();
    on.mock.calls.find(([name]) => name === "release")?.[1]({ tab_id: current.tab_id });
  }
});

it("attaches a page again when it wakes in the window that kept its place", async () => {
  const on = vi.fn<BrowserDesktopBridge["on"]>().mockReturnValue(vi.fn());
  const bridge: BrowserDesktopBridge = {
    authorize: vi.fn().mockResolvedValue({ src: "about:blank#page", partition: "persist:page" }),
    setDisplay: vi.fn(),
    showDownload: vi.fn(),
    toggleDevTools: vi.fn(),
    pick: vi.fn(),
    on,
  };
  function NativePage() {
    const { host } = useDesktopPage({
      scope: app,
      tab: { ...tab, runtime: "desktop" },
      bridge,
      visible: false,
      interactive: true,
      readOnly: false,
      agentName: "Review",
      onPopup: vi.fn(),
    });
    return <div hidden ref={host} />;
  }
  const { unmount } = render(
    <QueryClientProvider client={new QueryClient()}>
      <NativePage />
    </QueryClientProvider>
  );
  const stage = () => document.querySelector(`[data-browser-guest="${tab.tab_id}"]`);
  const notice = (name: string) =>
    act(() => on.mock.calls.find(([event]) => event === name)?.[1]({ tab_id: tab.tab_id }));
  await waitFor(() => expect(stage()?.querySelector("webview")).not.toBeNull());
  notice("release");
  expect(stage()?.querySelector("webview")).toBeNull();
  notice("open_tab");
  await waitFor(() => expect(stage()?.querySelector("webview")).not.toBeNull());
  expect(bridge.authorize).toHaveBeenCalledTimes(2);
  notice("release");
  unmount();
  expect(stage()).toBeNull();
});

it("puts the modals and the notices of a native page in layers on the place of their window", async () => {
  const pane = document.createElement("div");
  pane.getBoundingClientRect = () => new DOMRect(400, 90, 600, 500);
  const surface = document.createElement("section");
  const container = document.createElement("div");
  surface.append(container, pane);
  document.body.append(surface);
  const page = (nativeTabId?: string) => (
    <QueryClientProvider client={new QueryClient()}>
      <OverlayContainerContext value={pane}>
        <DesktopWindowLayer nativeTabId={nativeTabId}>
          <AbovePage>
            <BrowserInfobar text="You can leave now." />
          </AbovePage>
          <BrowserPagePrompts
            scope={app}
            tab={{ ...tab, pending_dialog: promptFixtures.dialog }}
            onRefresh={vi.fn()}
          />
        </DesktopWindowLayer>
      </OverlayContainerContext>
    </QueryClientProvider>
  );
  const layerOf = (element: HTMLElement) =>
    element.closest<HTMLElement>(`[data-browser-layer="${tab.tab_id}"]`);
  const { rerender, unmount } = render(page(tab.tab_id), { container });
  try {
    const modals = layerOf(await screen.findByRole("dialog"))!;
    const notices = layerOf(screen.getByText("You can leave now."))!;
    expect(modals.parentElement).toBe(document.body);
    expect(notices.parentElement).toBe(document.body);
    expect(modals).toHaveStyle({
      visibility: "visible",
      left: "400px",
      top: "90px",
      width: "600px",
      height: "500px",
    });
    surface.toggleAttribute("inert", true);
    await waitFor(() => expect(modals.inert && notices.inert).toBe(true));
    surface.toggleAttribute("inert", false);
    // Another tab of the desktop is on the screen.
    surface.hidden = true;
    await waitFor(() => expect(modals).toHaveStyle({ visibility: "hidden" }));
    await waitFor(() => expect(notices).toHaveStyle({ visibility: "hidden" }));
    surface.hidden = false;
    // The same page moves to a stream, which stays inside the window.
    rerender(page());
    await waitFor(() => expect(pane).toContainElement(screen.getByRole("dialog")));
    expect(container).toContainElement(screen.getByText("You can leave now."));
    expect(modals).not.toBeInTheDocument();
  } finally {
    unmount();
    surface.remove();
  }
});

it("puts the line of a split above the native page beside it, and moves it with the split", () => {
  const on = vi.fn<BrowserDesktopBridge["on"]>().mockReturnValue(vi.fn());
  const bridge: BrowserDesktopBridge = {
    authorize: vi.fn().mockResolvedValue({ src: "about:blank#page", partition: "persist:page" }),
    setDisplay: vi.fn(),
    showDownload: vi.fn(),
    toggleDevTools: vi.fn(),
    pick: vi.fn(),
    on,
  };
  const resized = new Map<Element, (() => void)[]>();
  vi.stubGlobal(
    "ResizeObserver",
    class {
      changed: () => void;
      constructor(changed: () => void) {
        this.changed = changed;
      }
      observe(target: Element) {
        resized.set(target, [...(resized.get(target) ?? []), this.changed]);
      }
      unobserve() {}
      disconnect() {}
    }
  );
  function NativePage() {
    const { host } = useDesktopPage({
      scope: app,
      tab: { ...tab, runtime: "desktop" },
      bridge,
      visible: false,
      interactive: true,
      readOnly: false,
      agentName: "Review",
      onPopup: vi.fn(),
    });
    return <div ref={host} />;
  }
  const pressed = vi.fn();
  const client = new QueryClient();
  const split = (native: boolean) => (
    <QueryClientProvider client={client}>
      <div data-testid="leading" />
      <WindowSeamLayer windowIds={["agents", "browser"]} axis="horizontal" gap={0}>
        {line => <div ref={line} role="separator" tabIndex={0} onPointerDown={pressed} />}
      </WindowSeamLayer>
      <div data-window-id="browser">{native && <NativePage />}</div>
    </QueryClientProvider>
  );
  const { container, rerender, unmount } = render(split(false));
  try {
    expect(container).toContainElement(screen.getByRole("separator"));
    // The arrow keys move the line, so the line keeps the keyboard when a native page comes or goes.
    screen.getByRole("separator").focus();
    rerender(split(true));
    expect(screen.getByRole("separator")).toHaveFocus();
    const layer = screen.getByRole("separator").parentElement!;
    expect(layer.parentElement).toBe(document.body);
    fireEvent.pointerDown(screen.getByRole("separator"));
    expect(pressed).toHaveBeenCalledOnce();
    // The line keeps its size, so only the size of a window beside it tells that it moved.
    const leading = screen.getByTestId("leading");
    const line = leading.nextElementSibling!;
    line.getBoundingClientRect = () => new DOMRect(460, 90, 0, 500);
    for (const changed of resized.get(leading) ?? []) changed();
    expect(layer).toHaveStyle({ left: "460px", top: "90px", width: "0px", height: "500px" });
    rerender(split(false));
    expect(container).toContainElement(screen.getByRole("separator"));
    expect(screen.getByRole("separator")).toHaveFocus();
    expect(layer).not.toBeInTheDocument();
    screen.getByRole("separator").blur();
    rerender(split(true));
    expect(screen.getByRole("separator")).not.toHaveFocus();
  } finally {
    unmount();
    on.mock.calls.find(([name]) => name === "release")?.[1]({ tab_id: tab.tab_id });
  }
});

it("waits for the desktop app to connect, and gives the operator their own text", async () => {
  fakeTimeouts();
  try {
    vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
    const refuse = (cause: string) =>
      Response.json(
        {
          error: {
            code: "browser_desktop_unavailable",
            message: "Open the URL without browser_profile.",
            cause,
          },
        },
        { status: 409 }
      );
    const request = vi
      .spyOn(api, "daemonFetch")
      .mockImplementationOnce(async () => refuse("not_connected"))
      .mockImplementationOnce(async () => refuse("not_connected"))
      .mockImplementation(async () => refuse("attach_failed"));
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BrowserWindowApp {...app} />
      </QueryClientProvider>
    );
    await act(() => vi.advanceTimersByTimeAsync(100));
    expect(request).toHaveBeenCalledOnce();
    expect(screen.queryByText("Tab unavailable")).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(5_000));
    expect(request).toHaveBeenCalledTimes(3);
    expect(screen.getByText("Tab unavailable")).toBeInTheDocument();
    expect(
      screen.getByText(
        "The desktop app could not show this page. Make sure that the app is connected, then try again."
      )
    ).toBeInTheDocument();
    expect(screen.queryByText(/browser_profile/)).toBeNull();
  } finally {
    vi.useRealTimers();
  }
});

it("waits for Show here when another window shows the same headless tab", async () => {
  fakeTimeouts();
  try {
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(
      new DOMRect(0, 0, 800, 600)
    );
    const ticket = vi
      .spyOn(browserApi, "attachTicket")
      .mockRejectedValue(new BrowserApiError("Tab in use.", 409, "browser_tab_shown_elsewhere"));
    render(
      <QueryClientProvider client={new QueryClient()}>
        <HeadlessBrowserSurface
          scope={app}
          tab={tab}
          agentName="Review"
          interactive
          readOnly={false}
          onPopup={vi.fn()}
        />
      </QueryClientProvider>
    );
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(screen.getByRole("status")).toHaveTextContent("This page is in another window");
    expect(screen.getByLabelText("Browser page")).toHaveAttribute("tabindex", "-1");
    fireEvent.focus(window);
    await act(() => vi.advanceTimersByTimeAsync(30000));
    expect(ticket).toHaveBeenCalledTimes(1);
    expect(ticket.mock.calls[0]?.[2]).toEqual({ mode: "operate" });
    fireEvent.click(screen.getByRole("button", { name: "Show here" }));
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(ticket).toHaveBeenCalledTimes(2);
    expect(ticket).toHaveBeenLastCalledWith(
      expect.objectContaining({ workspaceId: app.workspaceId }),
      tab.tab_id,
      { mode: "operate", takeover: true },
      expect.any(AbortSignal)
    );
  } finally {
    vi.useRealTimers();
  }
});
function QueriedPage() {
  const { data } = useQuery({ ...browserQueries.tab(app, tab.tab_id), staleTime: Infinity });
  return data ? (
    <HeadlessBrowserSurface
      scope={app}
      tab={data}
      agentName="Review"
      interactive
      readOnly={false}
      onPopup={vi.fn()}
    />
  ) : null;
}
/** The queried page with the annotation editor of its window. */
function AnnotatedPage() {
  const { data } = useQuery({ ...browserQueries.tab(app, tab.tab_id), staleTime: Infinity });
  return data ? <AnnotationEditor current={data} /> : null;
}
function AnnotationEditor({ current }: { current: BrowserTab }) {
  const { editor, pageEvents } = useBrowserWindow(app, current);
  const held = current.control.annotating ? "held" : "free";
  return (
    <BrowserPageContext value={pageEvents}>
      <button type="button" onClick={editor.start}>
        Annotate
      </button>
      <output>{editor.session ? `Annotation on a ${held} page` : "No annotation"}</output>
      <HeadlessBrowserSurface
        scope={app}
        tab={current}
        agentName="Review"
        interactive
        readOnly={false}
        onPopup={vi.fn()}
      />
    </BrowserPageContext>
  );
}
/** A free page on a live stream, with the tab query that the window reads. */
async function showFreePage(features = ["display", "resize_keys"], Page = QueriedPage) {
  const free = browserTabFixture({
    ...tab,
    control: { ...tab.control, owner: "unclaimed", epoch: 1 },
    viewer: { can_close: true, can_drive: true, driving: false },
  });
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(
    new DOMRect(0, 0, 800, 600)
  );
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    drawImage: vi.fn(),
  } as unknown as null);
  vi.stubGlobal("createImageBitmap", vi.fn().mockResolvedValue({ close: vi.fn() }));
  vi.spyOn(browserApi, "attachTicket").mockResolvedValue({
    mode: "operate",
    ticket: "once",
    expires_at: "2026-12-19T02:00:00Z",
  });
  const get = vi.spyOn(browserApi, "get").mockResolvedValue(free);
  const opened = createDeferred<PageSocket>();
  const sockets: PageSocket[] = [];
  class PageSocket {
    static OPEN = 1;
    readyState = 1;
    bufferedAmount = 0;
    sent: { type: string; action?: string; css_height?: number }[] = [];
    onopen?: () => void;
    onmessage?: (event: { data: unknown }) => void;
    onclose?: (event: { reason: string }) => void;
    close = vi.fn();
    constructor() {
      sockets.push(this);
      opened.resolve(this);
    }
    send(raw: string) {
      this.sent.push(JSON.parse(raw));
    }
  }
  vi.stubGlobal("WebSocket", PageSocket);
  const client = new QueryClient();
  client.setQueryData(browserKeys.tab(app, tab.tab_id), free);
  render(
    <QueryClientProvider client={client}>
      <Page />
    </QueryClientProvider>
  );
  const socket = await opened.promise;
  const canvas = screen.getByLabelText("Browser page");
  Object.defineProperty(canvas, "setPointerCapture", { value: vi.fn() });
  act(() => {
    socket.onopen?.();
    socket.onmessage?.({
      data: JSON.stringify({ type: "control", ...free.control, driving: false, features }),
    });
    socket.onmessage?.({ data: new ArrayBuffer(8) });
  });
  await waitFor(() => expect(canvas).toHaveAttribute("tabindex", "0"));
  const receive = (event: object) =>
    act(async () => {
      socket.onmessage?.({ data: JSON.stringify(event) });
      // Query observers render in the next timer task.
      await new Promise(resolve => setTimeout(resolve));
    });
  const control = (event: {
    owner: string;
    epoch: number;
    driving?: boolean;
    annotating?: boolean;
  }) => receive({ type: "control", ...tab.control, ...event });
  const input = () =>
    socket.sent.flatMap(({ type, action }) => (type === "mouse" || type === "key" ? [action] : []));
  return { free, client, get, canvas, socket, sockets, receive, control, input };
}
it("paints the active match on the stream and removes it when Find or the document changes", async () => {
  shownPage.native = true;
  const first = { id: "first", x: 10, y: 90, width: 55, height: 18 };
  const second = { ...first, id: "second", x: 135 };
  const result = { count: 2, active_index: 2, truncated: false, highlight: second };
  vi.spyOn(browserApi, "find")
    .mockResolvedValueOnce({ ...result, active_index: 1, highlight: first })
    .mockResolvedValue(result);
  vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
  const { canvas, free, receive, socket, sockets } = await showFreePage(undefined, () => (
    <BrowserWindowApp {...app} focused visible />
  ));
  const mark = () => canvas.parentElement?.querySelector<SVGRectElement>("svg rect");
  const open = async () => {
    fireEvent.keyDown(canvas, { key: "f", metaKey: true });
    const search = await screen.findByLabelText("Find on page");
    fireEvent.change(search, { target: { value: "apple" } });
    await waitFor(() => expect(mark()).toBeVisible());
    return search;
  };
  const search = await open();
  expect(mark()).toHaveAttribute("x", "10");
  expect(mark()).toHaveAttribute("width", "55");
  expect(mark()).toHaveAttribute("height", "18");
  expect(mark()).toHaveAttribute("fill-opacity", "0.45");
  fireEvent.keyDown(search, { key: "Enter" });
  await waitFor(() => expect(mark()).toHaveAttribute("x", "135"));
  await receive({ type: "find_result", ...result, highlight: { ...second, y: 40 } });
  expect(mark()).toHaveAttribute("y", "40");
  await receive({
    type: "viewport",
    viewport: { mode: "fill", width: 400, height: 300 },
    zoom: 2,
    revision: 2,
  });
  act(() => socket.onmessage?.({ data: new ArrayBuffer(8) }));
  await waitFor(() => expect(mark()?.ownerSVGElement).toHaveAttribute("viewBox", "0 0 400 300"));
  expect(mark()).toHaveAttribute("y", "40");
  fireEvent.change(search, { target: { value: "banana" } });
  expect(mark()).toBeNull();
  await waitFor(() => expect(mark()).toBeVisible());
  fireEvent.keyDown(search, { key: "Escape" });
  expect(mark()).toBeNull();
  const latest = await open();
  await receive({ type: "navigation" });
  act(() => socket.onmessage?.({ data: new ArrayBuffer(8) }));
  await waitFor(() => expect(canvas).toHaveAttribute("tabindex", "0"));
  expect(mark()).toBeNull();
  expect(latest).toHaveValue("apple");
  expect(screen.queryByText("2/2")).toBeNull();
  fireEvent.keyDown(latest, { key: "Enter" });
  await waitFor(() => expect(mark()).toBeVisible());
  // The page can open another document while the stream is away.
  act(() => socket.onclose?.({ reason: "" }));
  await waitFor(() => expect(sockets).toHaveLength(2));
  act(() => {
    sockets[1]?.onopen?.();
    sockets[1]?.onmessage?.({
      data: JSON.stringify({
        type: "control",
        ...free.control,
        driving: false,
        features: ["display", "resize_keys"],
      }),
    });
    sockets[1]?.onmessage?.({ data: new ArrayBuffer(8) });
  });
  await waitFor(() => expect(canvas).toHaveAttribute("tabindex", "0"));
  expect(mark()).toBeNull();
  expect(latest).toHaveValue("apple");
});

it("shows the agent pointer only for the current control epoch", async () => {
  const { receive, control } = await showFreePage();
  const owner = "agent:review";
  const pointer = { type: "pointer", x: 0, y: 35, owner, epoch: 2 };
  await control({ owner, epoch: 2 });
  await receive(pointer);
  expect(screen.getByText("Review")).toBeVisible();
  await control({ owner: "human:operator", epoch: 3 });
  expect(screen.queryByText("Review")).toBeNull();
  await control({ owner, epoch: 4 });
  await receive(pointer);
  expect(screen.queryByText("Review")).toBeNull();
  await receive({ ...pointer, epoch: 4 });
  expect(screen.getByText("Review")).toBeVisible();
  await receive({ type: "navigation" });
  expect(screen.queryByText("Review")).toBeNull();
});

function pressPage(canvas: HTMLElement) {
  fireEvent.pointerDown(canvas, { button: 0, buttons: 1, pointerType: "mouse", pointerId: 1 });
  fireEvent.mouseDown(canvas, { button: 0, buttons: 1, detail: 1 });
}
it("explains a copy that is too large and keeps the page interactive", async () => {
  const notice = vi.spyOn(toast, "error").mockReturnValue("copy");
  const { canvas, receive } = await showFreePage();
  await receive({ type: "error", code: "browser_result_too_large", message: "Daemon text" });
  expect(notice).toHaveBeenCalledExactlyOnceWith("Select up to 64 KiB of text to copy.");
  expect(canvas).toHaveAttribute("tabindex", "0");
});
it("keeps the first drag and the next keys of the press that takes a free page", async () => {
  const { get, canvas, control, input } = await showFreePage();
  pressPage(canvas);
  await control({ owner: "human:operator", epoch: 2, driving: true });
  expect(canvas).toHaveAttribute("tabindex", "0");
  fireEvent.pointerMove(canvas, { buttons: 1, clientX: 60, pointerId: 1 });
  fireEvent.pointerUp(canvas, { button: 0, buttons: 0, clientX: 60, pointerId: 1 });
  fireEvent.keyDown(screen.getByLabelText("Browser keyboard input"), { key: "a", code: "KeyA" });
  expect(input()).toEqual(["mousePressed", "mouseMoved", "mouseReleased", "keyDown"]);
  expect(get).not.toHaveBeenCalled();
  // Another view of the same operator took the page.
  await control({ owner: "human:operator", epoch: 3, driving: false });
  expect(canvas).toHaveAttribute("tabindex", "-1");
});
it("keeps the keyboard on the page during a size change, until the page changes", async () => {
  const { canvas, socket, receive, control, input } = await showFreePage();
  const proxy = screen.getByLabelText("Browser keyboard input");
  const type = (key: string) => {
    fireEvent.keyDown(proxy, { key, code: `Key${key.toUpperCase()}` });
    fireEvent.keyUp(proxy, { key, code: `Key${key.toUpperCase()}` });
  };
  pressPage(canvas);
  await control({ owner: "human:operator", epoch: 2, driving: true });
  fireEvent.pointerUp(canvas, { button: 0, buttons: 0, pointerId: 1 });
  // The control strip takes space from the page.
  vi.mocked(HTMLElement.prototype.getBoundingClientRect).mockReturnValue(
    new DOMRect(0, 0, 800, 560)
  );
  fireEvent(window, new Event("resize"));
  await waitFor(() =>
    expect(socket.sent).toContainEqual(
      expect.objectContaining({ type: "display", css_height: 560 })
    )
  );
  type("a");
  pressPage(canvas);
  const sent = ["mousePressed", "mouseReleased", "keyDown", "keyUp"];
  expect(input()).toEqual(sent);
  await receive({ type: "navigation" });
  type("b");
  expect(input()).toEqual(sent);
});
it("keeps a drag and a held key for a new title, and ends them for a new document (UT-025)", async () => {
  const { free, get, canvas, receive, control, input } = await showFreePage([
    "display",
    "resize_keys",
    "client_features",
  ]);
  const operator = { owner: "human:operator", epoch: 2 };
  pressPage(canvas);
  await control({ ...operator, driving: true });
  fireEvent.keyDown(screen.getByLabelText("Browser keyboard input"), {
    key: "Shift",
    code: "ShiftLeft",
  });
  get.mockResolvedValue({
    ...free,
    title: "Shop (1)",
    loading: true,
    control: { ...free.control, ...operator },
    viewer: { can_close: true, can_drive: true, driving: true },
  });
  await receive({ type: "page_info" });
  expect(get).toHaveBeenCalledOnce();
  fireEvent.pointerMove(canvas, { buttons: 1, clientX: 60, pointerId: 1 });
  await waitFor(() => expect(input()).toEqual(["mousePressed", "rawKeyDown", "mouseMoved"]));
  await receive({ type: "navigation" });
  expect(input().slice(3)).toEqual(["mouseReleased", "keyUp"]);
  expect(canvas).toHaveAttribute("tabindex", "-1");
});
it("does not show the options of the old document on the next picture", async () => {
  const { canvas, socket, receive } = await showFreePage();
  await receive(promptFixtures.menu);
  expect(await screen.findByRole("listbox")).toBeInTheDocument();
  await receive({ type: "navigation" });
  expect(canvas).toHaveAttribute("tabindex", "-1");
  act(() => socket.onmessage?.({ data: new ArrayBuffer(8) }));
  await waitFor(() => expect(canvas).toHaveAttribute("tabindex", "0"));
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
});
it("scales the last picture with the pane and scrolls it until the new picture (UT-016)", async () => {
  const { canvas, socket, receive } = await showFreePage([
    "display",
    "resize_keys",
    "client_features",
  ]);
  expect(canvas).toHaveStyle({ width: "800px", height: "600px" });
  vi.mocked(HTMLElement.prototype.getBoundingClientRect).mockReturnValue(
    new DOMRect(0, 0, 400, 400)
  );
  fireEvent(window, new Event("resize"));
  // The picture follows the pane at once and keeps its shape. The page gets the last size later.
  expect(canvas).toHaveStyle({ width: "400px", height: "300px" });
  expect(socket.sent).not.toContainEqual(expect.objectContaining({ css_height: 400 }));
  const viewport = { mode: "fill", width: 400, height: 400 };
  await receive({ type: "viewport", viewport, revision: 2 });
  expect(canvas).toHaveStyle({ width: "400px", height: "300px" });
  pressPage(canvas);
  fireEvent.pointerMove(canvas, { clientX: 40, clientY: 40 });
  fireEvent.wheel(canvas, { clientX: 40, clientY: 40, deltaY: 10 });
  const pointer = () =>
    socket.sent.flatMap(({ type, action }) =>
      type === "mouse" || type === "wheel" ? [action ?? type] : []
    );
  await waitFor(() => expect(pointer()).toEqual(["mouseMoved", "wheel"]));
});
it("keeps a page dialog answerable without a picture and finds one that opened during a reconnect", async () => {
  const { free, get, canvas, sockets } = await showFreePage();
  get.mockResolvedValue({
    ...free,
    control: { ...free.control, owner: "human:operator", epoch: 2 },
    viewer: { can_close: true, can_drive: true, driving: true },
    pending_dialog: promptFixtures.dialog,
  });
  const answer = vi
    .spyOn(browserApi, "answerDialog")
    .mockRejectedValue(new BrowserApiError("Control changed.", 409, "browser_control_lost"));
  const attach = (index: number) =>
    act(() => {
      sockets[index]?.onopen?.();
      sockets[index]?.onmessage?.({
        data: JSON.stringify({ type: "control", ...free.control, features: ["display"] }),
      });
    });
  act(() => sockets[0]?.onclose?.({ reason: "" }));
  expect(screen.getByText("Reconnecting…")).toBeVisible();
  expect(screen.queryByRole("button", { name: "OK" })).toBeNull();
  await waitFor(() => expect(sockets).toHaveLength(2));
  attach(1);
  // The daemon sends no picture while the dialog is open.
  await screen.findByRole("button", { name: "OK" });
  expect(screen.queryByText("Reconnecting…")).toBeNull();
  expect(canvas).toHaveAttribute("tabindex", "-1");

  act(() => sockets[1]?.onclose?.({ reason: "browser_tab_shown_elsewhere" }));
  fireEvent.click(screen.getByRole("button", { name: "Show here" }));
  expect(screen.getByText("Connecting…")).toBeVisible();
  await waitFor(() => expect(sockets).toHaveLength(3));
  attach(2);
  expect(screen.getByRole("button", { name: "OK" })).toBeVisible();
  expect(screen.queryByText("Connecting…")).toBeNull();

  act(() => sockets[2]?.onclose?.({ reason: "" }));
  expect(screen.getByText("Reconnecting…")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "OK" }));
  await waitFor(() => expect(answer).toHaveBeenCalledOnce());
  expect(answer.mock.calls[0]?.[2]).toMatchObject({ dialog_id: "dialog-1", accept: true });
});
it("waits for the tab when an older daemon does not name the viewer that drives", async () => {
  const { free, client, canvas, control, input } = await showFreePage();
  pressPage(canvas);
  await control({ owner: "human:operator", epoch: 2 });
  expect(canvas).toHaveAttribute("tabindex", "-1");
  expect(input()).toEqual(["mousePressed", "mouseReleased"]);
  act(() => {
    client.setQueryData(browserKeys.tab(app, tab.tab_id), {
      ...free,
      control: { ...free.control, owner: "human:operator", epoch: 2 },
      viewer: { can_close: true, can_drive: true, driving: true },
    });
  });
  await waitFor(() => expect(canvas).toHaveAttribute("tabindex", "0"));
});
it("reads the tab again when control changes during an older read", async () => {
  const { free, client, get, canvas, control } = await showFreePage();
  const older = createDeferred<BrowserTab>();
  const driven = {
    ...free,
    title: "Read after the press",
    control: { ...free.control, owner: "human:operator", epoch: 2 },
    viewer: { can_close: true, can_drive: true, driving: true },
  };
  get.mockReturnValueOnce(older.promise).mockResolvedValue(driven);
  const key = browserKeys.tab(app, tab.tab_id);
  act(() => void client.invalidateQueries({ queryKey: key }));
  await waitFor(() => expect(get).toHaveBeenCalledTimes(1));
  pressPage(canvas);
  await control({ owner: "human:operator", epoch: 2, driving: true });
  await act(async () => older.resolve(free));
  await waitFor(() => expect(client.getQueryData(key)).toEqual(driven));
  expect(get).toHaveBeenCalledTimes(2);
  expect(canvas).toHaveAttribute("tabindex", "0");
});
it.each([
  { change: "starts", annotating: true },
  { change: "ends", annotating: false },
])(
  "reads the tab again when an annotation $change during an older read",
  async ({ annotating }) => {
    const { free, client, get, control } = await showFreePage();
    const operator = { owner: "human:operator", epoch: 2 };
    const read = (value: boolean): BrowserTab => ({
      ...free,
      control: { ...free.control, ...operator, annotating: value },
      viewer: { can_close: true, can_drive: !value, driving: true },
    });
    await control({ ...operator, driving: true, annotating: !annotating });
    const older = createDeferred<BrowserTab>();
    get.mockReturnValueOnce(older.promise).mockResolvedValue(read(annotating));
    const key = browserKeys.tab(app, tab.tab_id);
    act(() => void client.invalidateQueries({ queryKey: key }));
    await waitFor(() => expect(get).toHaveBeenCalledTimes(1));
    // The annotation keeps the epoch and the driver.
    await control({ ...operator, driving: true, annotating });
    await act(async () => older.resolve(read(!annotating)));
    await waitFor(() => expect(client.getQueryData(key)).toEqual(read(annotating)));
    expect(get).toHaveBeenCalledTimes(2);
  }
);
it("reads the tab again when an annotation restarts during the read of its end", async () => {
  const { free, client, get, control } = await showFreePage();
  const operator = { owner: "human:operator", epoch: 2 };
  const read = (annotating: boolean): BrowserTab => ({
    ...free,
    control: { ...free.control, ...operator, annotating },
    viewer: { can_close: true, can_drive: !annotating, driving: true },
  });
  const key = browserKeys.tab(app, tab.tab_id);
  await control({ ...operator, driving: true, annotating: true });
  const older = createDeferred<BrowserTab>();
  get.mockReturnValueOnce(older.promise).mockResolvedValue(read(true));
  await control({ ...operator, driving: true, annotating: false });
  await waitFor(() => expect(get).toHaveBeenCalledTimes(1));
  await control({ ...operator, driving: true, annotating: true });
  await act(async () => older.resolve(read(false)));
  await waitFor(() => expect(client.getQueryData(key)).toEqual(read(true)));
  expect(get).toHaveBeenCalledTimes(2);
});
describe("The annotation of a streamed page", () => {
  const operator = { owner: "human:operator", epoch: 2 };
  async function annotate() {
    const page = await showFreePage(undefined, AnnotatedPage);
    const read = (annotating: boolean): BrowserTab => ({
      ...page.free,
      control: { ...page.free.control, ...operator, annotating },
      viewer: { can_close: true, can_drive: !annotating, driving: true },
    });
    vi.spyOn(browserApi, "startAnnotation").mockResolvedValue({
      annotation_session_id: "edit",
      document_seq: 42,
      expires_at: "2026-12-24T14:00:00Z",
      tab_id: tab.tab_id,
    });
    const cancel = vi.spyOn(browserApi, "cancelAnnotation").mockResolvedValue({ ok: true });
    await page.control({ ...operator, driving: true });
    page.get.mockResolvedValue(read(true));
    fireEvent.click(screen.getByRole("button", { name: "Annotate" }));
    await screen.findByText("Annotation on a held page");
    page.get.mockClear();
    return { ...page, read, cancel };
  }
  it("continues after a late control event from before its start, until its own end", async () => {
    const { get, control, receive, cancel } = await annotate();
    await control({ ...operator, driving: true, annotating: false });
    await waitFor(() => expect(get).toHaveBeenCalledOnce());
    // The answer of the read renders in the next timer task.
    await act(() => new Promise(resolve => setTimeout(resolve)));
    expect(screen.getByText("Annotation on a held page")).toBeInTheDocument();
    await receive({ type: "annotation_ended", annotation_session_id: "edit", document_seq: 42 });
    expect(await screen.findByText("No annotation")).toBeInTheDocument();
    expect(cancel).not.toHaveBeenCalled();
  });
  it("ends when the stream returns after the end of the session", async () => {
    const { get, read, sockets, cancel } = await annotate();
    get.mockResolvedValue(read(false));
    act(() => sockets[0]?.onclose?.({ reason: "" }));
    await waitFor(() => expect(sockets).toHaveLength(2));
    expect(screen.getByText("Annotation on a held page")).toBeInTheDocument();
    act(() => {
      sockets[1]?.onopen?.();
      sockets[1]?.onmessage?.({
        data: JSON.stringify({ type: "control", ...read(false).control, driving: true }),
      });
    });
    expect(await screen.findByText("No annotation")).toBeInTheDocument();
    expect(cancel).toHaveBeenCalledOnce();
  });
  it("ends when another controller takes the page", async () => {
    const { control, cancel } = await annotate();
    await control({ owner: "agent:review", epoch: 3, driving: false, annotating: false });
    expect(await screen.findByText("No annotation")).toBeInTheDocument();
    expect(cancel).toHaveBeenCalledOnce();
  });
});
it("refreshes only the visible native tab from a paused read viewer and preserves control", async () => {
  const client = new QueryClient();
  const key = browserKeys.tab(app, tab.tab_id);
  const other = browserKeys.tab({ ...app, workspaceId: "other" }, tab.tab_id);
  const current = {
    ...tab,
    runtime: "desktop",
    viewer: { can_close: true, can_drive: true, driving: true },
  };
  client.setQueryData(key, current);
  client.setQueryData(other, current);
  const ticket = vi.spyOn(browserApi, "attachTicket").mockResolvedValue({
    mode: "read",
    ticket: "once",
    expires_at: "2026-12-19T02:00:00Z",
  });
  const control = vi.spyOn(browserApi, "control");
  const sockets: NativeSocket[] = [];
  class NativeSocket {
    onmessage?: (event: { data: string }) => void;
    close = vi.fn();
    constructor(readonly url: string) {
      sockets.push(this);
    }
  }
  vi.stubGlobal("WebSocket", NativeSocket);
  const bridge = {
    authorize: vi.fn(),
    setDisplay: vi.fn(),
    showDownload: vi.fn(),
    toggleDevTools: vi.fn(),
    pick: vi.fn(),
    on: () => () => {},
  };
  const page = {
    ask: vi.fn(),
    download: vi.fn(),
    annotationEnded: vi.fn(),
    connect: vi.fn(),
    attached: vi.fn(),
  };
  const { rerender, unmount } = renderHook(
    (visible: boolean) =>
      useDesktopPage({
        scope: app,
        tab: current,
        bridge,
        interactive: true,
        visible,
        readOnly: false,
        agentName: "Review",
        onPopup: vi.fn(),
      }),
    {
      initialProps: true,
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>
          <BrowserPageContext value={page}>{children}</BrowserPageContext>
        </QueryClientProvider>
      ),
    }
  );
  await waitFor(() => expect(sockets).toHaveLength(1));
  expect(ticket).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    tab.tab_id,
    { mode: "read" },
    expect.any(AbortSignal)
  );
  const socket = sockets[0]!;
  expect(new URL(socket.url).searchParams.get("paused")).toBe("true");
  act(() =>
    socket.onmessage?.({ data: JSON.stringify({ type: "control", features: ["opener_tab_id"] }) })
  );
  expect(page.connect).toHaveBeenLastCalledWith(expect.objectContaining({ opener: true }));
  for (const type of ["control", "navigation", "dialog", "file_chooser"]) {
    client.setQueryData(key, current);
    act(() => socket.onmessage?.({ data: JSON.stringify({ type }) }));
    expect(client.getQueryState(key)?.isInvalidated).toBe(true);
    expect(client.getQueryState(other)?.isInvalidated).toBe(false);
    expect(client.getQueryData(key)).toEqual(current);
  }
  const notice = vi.spyOn(toast, "error").mockReturnValue("copy");
  for (const code of ["browser_media_failed", "browser_result_too_large"])
    act(() => socket.onmessage?.({ data: JSON.stringify({ type: "error", code }) }));
  expect(notice).toHaveBeenCalledExactlyOnceWith("Select up to 64 KiB of text to copy.");
  expect(page.connect).toHaveBeenLastCalledWith(expect.objectContaining({ opener: false }));
  act(() =>
    socket.onmessage?.({
      data: JSON.stringify({
        type: "annotation_ended",
        annotation_session_id: "annotation",
        document_seq: 8,
      }),
    })
  );
  expect(page.annotationEnded).toHaveBeenCalledExactlyOnceWith("annotation", 8);
  expect(page.attached).toHaveBeenCalledOnce();
  rerender(false);
  expect(socket.close).toHaveBeenCalledOnce();
  rerender(true);
  await waitFor(() => expect(sockets).toHaveLength(2));
  client.setQueryData(key, current);
  act(() => sockets[1]!.onmessage?.({ data: JSON.stringify({ type: "control" }) }));
  expect(page.attached).toHaveBeenCalledTimes(2);
  expect(client.getQueryState(key)?.isInvalidated).toBe(true);
  unmount();
  expect(sockets[1]!.close).toHaveBeenCalledOnce();
  expect(control).not.toHaveBeenCalled();
});

it("binds a native file selection to its document and chooser", async () => {
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
  const upload = vi.spyOn(browserApi, "uploads").mockResolvedValue({
    action: "upload",
    ok: true,
    tab_id: tab.tab_id,
    title: tab.title,
    url: tab.url,
    epoch: 1,
  });
  displayTab({ ...tab, runtime: "desktop", pending_file_choosers: [promptFixtures.chooser] });
  const file = new File(["receipt"], "receipt.pdf", { type: "application/pdf" });
  const dialog = await screen.findByRole("dialog", { name: "Share files with shop.example?" });
  expect(screen.getAllByRole("dialog")).toHaveLength(1);
  const input = await screen.findByLabelText("Choose files");
  expect(dialog).toContainElement(input);
  await userEvent.upload(input, file);
  expect(upload).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    tab.tab_id,
    "chooser-1",
    [file],
    undefined,
    5
  );
});
function usePageInbox(host: BrowserWindowAppProps, current: BrowserTab) {
  const pages = useBrowserOpenPage(host, current);
  return useBrowserPageInbox(host, current, { ...pages, interactive: true });
}
function PopupInbox({
  children,
  onOpenTab,
  opener,
}: {
  children: ReactNode;
  onOpenTab: BrowserWindowAppProps["onOpenTab"];
  opener: BrowserTab;
}) {
  const { pageEvents, notice } = usePageInbox({ ...app, onOpenTab }, opener);
  return (
    <BrowserPageContext value={pageEvents}>
      {children}
      {notice && <BrowserInfobar {...notice} />}
    </BrowserPageContext>
  );
}

function renderPopupStream() {
  const client = new QueryClient();
  const onOpenTab = vi.fn();
  const onPopup = vi.fn();
  let opener = tab;
  const { result, rerender } = renderHook(
    () =>
      useBrowserPageEvents({
        tabId: tab.tab_id,
        url: opener.url,
        readOnly: false,
        redacted: false,
        onPopup,
      }),
    {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>
          <PopupInbox opener={opener} onOpenTab={onOpenTab}>
            {children}
          </PopupInbox>
        </QueryClientProvider>
      ),
    }
  );
  function popup(tab_id: string, url: string, opener_tab_id = tab.tab_id) {
    const event = { type: "popup", tab_id, opener_tab_id, url } as const;
    act(() => result.current.onPageEvent(event));
  }
  function navigate(url: string) {
    opener = { ...tab, url };
    rerender();
  }
  return { popup, navigate, onOpenTab, onPopup };
}

it("reveals the registered blank popup and blocks only the next child", async () => {
  const open = vi.spyOn(browserApi, "open");
  const close = vi.spyOn(browserApi, "closeTab").mockResolvedValue(undefined);
  const { popup, onOpenTab, onPopup } = renderPopupStream();
  popup(tab.tab_id, "https://shop.example");
  popup("brw_other", "https://other.example", "brw_foreign");
  expect(screen.queryByRole("button", { name: "Allow" })).toBeNull();
  popup("brw_2", "about:blank");
  popup("brw_2", "about:blank");
  popup("brw_3", "https://payment.example/start");
  await userEvent.click(screen.getByRole("button", { name: "Allow" }));
  expect(onOpenTab).toHaveBeenCalledExactlyOnceWith("brw_2");
  expect(screen.getByRole("status")).toHaveTextContent("payment.example");
  await userEvent.click(screen.getByRole("button", { name: "Block" }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Block" })).toBeNull());
  expect(close).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    { tab_id: "brw_3" }
  );
  expect(open).not.toHaveBeenCalled();
  expect(onPopup).not.toHaveBeenCalled();
});

it("keeps Block bound to the registered child when the opener changes its fragment", async () => {
  const close = vi.spyOn(browserApi, "closeTab").mockResolvedValue(undefined);
  const { popup, navigate, onOpenTab } = renderPopupStream();
  popup("brw_2", "about:blank");
  navigate(tab.url + "#checkout");
  await userEvent.click(screen.getByRole("button", { name: "Block" }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Block" })).toBeNull());
  expect(close).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    { tab_id: "brw_2" }
  );
  expect(onOpenTab).not.toHaveBeenCalled();
});

it("keeps a failed popup close available for retry and waits for the child to close", async () => {
  const pending = createDeferred<undefined>();
  const close = vi
    .spyOn(browserApi, "closeTab")
    .mockRejectedValueOnce(new BrowserApiError("Unavailable", 500, "internal_error"))
    .mockReturnValueOnce(pending.promise);
  const { popup, onOpenTab } = renderPopupStream();
  popup("brw_2", "about:blank");
  const block = screen.getByRole("button", { name: "Block" });
  await userEvent.click(block);
  await screen.findByText("Could not close the popup. Try again.");
  await userEvent.click(block);
  await waitFor(() => expect(block).toBeDisabled());
  expect(screen.getByRole("button", { name: "Allow" })).toBeDisabled();
  pending.resolve(undefined);
  await waitFor(() => expect(block).not.toBeInTheDocument());
  expect(close.mock.calls.map(([, child]) => child.tab_id)).toEqual(["brw_2", "brw_2"]);
  expect(onOpenTab).not.toHaveBeenCalled();
});

it("keeps a page popup and the download list in the current window", async () => {
  const close = vi.spyOn(browserApi, "closeTab");
  vi.spyOn(browserApi, "downloads").mockResolvedValue({
    downloads: [{ filename: "Receipt.pdf", download_id: "r", size: 1024, state: "ready" }],
  });
  const dismiss = vi.spyOn(browserApi, "dismissDownload").mockResolvedValue({ ok: true });
  displayTab({ ...tab, viewer: { can_drive: true, can_close: true, driving: true } });
  const page = await screen.findByLabelText("Page");
  fireEvent.doubleClick(page);
  expect(screen.getByText(/payment\.example/)).toHaveAttribute("role", "status");
  await userEvent.click(screen.getByRole("button", { name: "Block" }));
  expect(screen.queryByText(/payment.example/)).toBeNull();
  expect(close).not.toHaveBeenCalled();
  await userEvent.click(await screen.findByRole("button", { name: "Downloads (1)" }));
  await screen.findByRole("button", { name: "Save Receipt.pdf" });
  await userEvent.click(screen.getByRole("button", { name: "Clear list" }));
  expect(dismiss).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    tab.tab_id,
    "r",
    expect.any(AbortSignal)
  );
});
it("keeps a replayed download when the daemon does not implement the list", async () => {
  const pending = createDeferred<Awaited<ReturnType<typeof browserApi.downloads>>>();
  const list = vi.spyOn(browserApi, "downloads").mockReturnValue(pending.promise);
  const dismiss = vi.spyOn(browserApi, "dismissDownload");
  const client = new QueryClient();
  const current = { ...tab, viewer: { can_drive: true, can_close: true, driving: true } };
  const { result } = renderHook(() => usePageInbox(app, current), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  const file = { id: "d1", name: "Receipt.pdf" };
  act(() => result.current.pageEvents.download(file));
  pending.reject(new BrowserApiError("Unavailable", 501, "not_implemented"));
  await waitFor(() => expect(result.current.downloads.items).toEqual([file]));
  expect(result.current.downloads.error).toBeUndefined();
  act(() => result.current.downloads.onClear());
  await waitFor(() => expect(result.current.downloads.items).toEqual([]));
  expect(list).toHaveBeenCalledOnce();
  expect(dismiss).not.toHaveBeenCalled();
});

it("asks the desktop app for a file that waits in the app", async () => {
  const saveDownload = vi
    .fn()
    .mockRejectedValueOnce(new Error("full"))
    .mockResolvedValue(undefined);
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {}, saveDownload } });
  vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
  const daemon = vi.spyOn(browserApi, "download");
  const failed = vi.spyOn(toast, "error").mockReturnValue("failed");
  const client = new QueryClient();
  const current: BrowserTab = { ...tab, runtime: "desktop" };
  const { result } = renderHook(() => usePageInbox(app, current), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  const row = { id: "kept", name: "invoice.csv", status: "kept" as const };
  act(() =>
    browserDownloadsStore.trigger.fileChanged({ key: browserTabKey(app, tab.tab_id), row })
  );
  act(() => result.current.downloads.onSave(row));
  await waitFor(() =>
    expect(failed).toHaveBeenCalledExactlyOnceWith("Could not save invoice.csv to Downloads.")
  );
  // The file still waits, so the operator can try again.
  expect(result.current.downloads.items).toEqual([row]);
  act(() => result.current.downloads.onSave(row));
  await waitFor(() => expect(saveDownload).toHaveBeenCalledTimes(2));
  expect(daemon).not.toHaveBeenCalled();
});

it("offers to stop a file only when the desktop app can do it", async () => {
  const current: BrowserTab = { ...tab, runtime: "desktop" };
  const row = { id: "large", name: "disk.iso", received: 10, status: "progress" as const };
  const cancelDownload = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {} } });
  expect(renderPageInbox(current).result.current.downloads.onCancel).toBeUndefined();
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {}, cancelDownload } });
  const { result } = renderPageInbox(current);
  act(() => result.current.downloads.onCancel?.(row));
  expect(cancelDownload).toHaveBeenCalledExactlyOnceWith("large");
});

it("lists the newest download first, before and after a save", async () => {
  Object.assign(URL, { createObjectURL: () => "blob:file", revokeObjectURL: () => {} });
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  vi.spyOn(browserApi, "download").mockResolvedValue(new Blob(["file"]));
  vi.spyOn(browserApi, "dismissDownload").mockResolvedValue({ ok: true });
  const waiting = [
    { filename: "report.csv", download_id: "newest", size: 2048, state: "ready" as const },
    { filename: "invoice.csv", download_id: "oldest", size: 20, state: "ready" as const },
  ];
  vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: waiting });
  const client = new QueryClient();
  const current = { ...tab, viewer: { can_drive: true, can_close: true, driving: true } };
  const { result } = renderHook(() => usePageInbox(app, current), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  const names = () => result.current.downloads.items.map(item => item.name);
  await waitFor(() => expect(names()).toEqual(["report.csv", "invoice.csv"]));
  act(() => result.current.downloads.onSave(result.current.downloads.items[0]!));
  await waitFor(() => expect(result.current.downloads.items[0]?.status).toBe("done"));
  expect(names()).toEqual(["report.csv", "invoice.csv"]);
});

it("clears a file that failed here and that the daemon still lists, but not one in progress", async () => {
  let files = [
    { filename: "report.csv", download_id: "failing", size: 2048, state: "ready" as const },
    { filename: "invoice.csv", download_id: "running", size: 20, state: "ready" as const },
  ];
  vi.spyOn(browserApi, "downloads").mockImplementation(async () => ({ downloads: files }));
  vi.spyOn(browserApi, "download").mockImplementation((_, __, id) =>
    id === "failing" ? Promise.reject(new Error("Interrupted")) : new Promise(() => {})
  );
  const dismiss = vi.spyOn(browserApi, "dismissDownload").mockImplementation(async (_, __, id) => {
    files = files.filter(file => file.download_id !== id);
    return { ok: true };
  });
  const client = new QueryClient();
  const current = { ...tab, viewer: { can_drive: true, can_close: true, driving: true } };
  const { result } = renderHook(() => usePageInbox(app, current), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  const rows = () => result.current.downloads.items.map(({ id, status }) => [id, status]);
  await waitFor(() => expect(rows()).toHaveLength(2));
  act(() => result.current.downloads.items.forEach(result.current.downloads.onSave));
  await waitFor(() => expect(rows()).toContainEqual(["failing", "failed"]));

  act(() => result.current.downloads.onClear());
  await waitFor(() => expect(rows()).toEqual([["running", "progress"]]));
  expect(dismiss.mock.calls.map(([, , id]) => id)).toEqual(["failing"]);
});

function renderPageInbox(current = tab, onOpenPopup = vi.fn()) {
  const client = new QueryClient();
  vi.spyOn(browserApi, "downloads").mockResolvedValue({ downloads: [] });
  const { result } = renderHook(() => usePageInbox({ ...app, onOpenPopup }, current), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  const receive = (event: BrowserWireEvent) =>
    act(async () => dispatchPageEvent(result.current.pageEvents, tab.tab_id, event));
  return { result, receive, onOpenPopup };
}

it("copies the text of a page once, and offers it again after a refusal (UT-030)", async () => {
  const own = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  const writeText = vi.fn().mockRejectedValueOnce(new Error("Denied")).mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
  try {
    const { result, receive } = renderPageInbox();
    await receive({ type: "clipboard", text: "Total 42" });
    expect(writeText).toHaveBeenCalledExactlyOnceWith("Total 42");
    await waitFor(() => expect(result.current.refusedCopy).toBeDefined());
    act(() => result.current.refusedCopy?.onCopy());
    await waitFor(() => expect(result.current.refusedCopy).toBeUndefined());
    expect(writeText).toHaveBeenCalledTimes(2);
    expect(writeText).toHaveBeenLastCalledWith("Total 42");

    const hidden = renderPageInbox({ ...tab, vault_tainted: true });
    await hidden.receive({ type: "clipboard", text: "secret" });
    expect(writeText).toHaveBeenCalledTimes(2);
  } finally {
    if (own) Object.defineProperty(navigator, "clipboard", own);
    else Reflect.deleteProperty(navigator, "clipboard");
  }
});

it("saves the file of the operator's gesture once, and keeps the others for later (UT-030)", async () => {
  // The page releases the URL in a later task, so the functions stay after this test.
  Object.assign(URL, { createObjectURL: () => "blob:file", revokeObjectURL: () => {} });
  const save = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  const read = vi.spyOn(browserApi, "download").mockResolvedValue(new Blob(["file"]));
  const { result, receive } = renderPageInbox();
  const file = {
    type: "download",
    state: "ready",
    filename: "receipt.csv",
    download_id: "d1",
    size: 2048,
  } as const;
  await receive({ ...file, download_id: "d0" });
  expect(read).not.toHaveBeenCalled();
  await receive({ ...file, auto_save: true });
  await receive({ ...file, auto_save: true });
  await receive(file);
  await waitFor(() => expect(save).toHaveBeenCalledOnce());
  expect(read).toHaveBeenCalledExactlyOnceWith(expect.anything(), tab.tab_id, "d1");
  expect(result.current.downloads.items).toContainEqual({
    id: "d1",
    name: "receipt.csv",
    size: 2048,
    status: "done",
  });
});

it("shows a file of the page until it is ready, and keeps the reason of a failure", async () => {
  const { result, receive } = renderPageInbox();
  const rows = () => result.current.downloads.items;
  const file = { type: "download", filename: "catalog.csv", size: 4096 } as const;
  await receive({ ...file, transfer_id: "t1", state: "started" });
  await receive({ ...file, transfer_id: "t2", state: "started" });
  await receive({ ...file, transfer_id: "t1", state: "progress", received: 1024 });
  await receive({ ...file, transfer_id: "t2", state: "failed", reason: "stalled" });
  const running = { name: "catalog.csv", size: 4096, status: "progress", transfer: true };
  expect(rows()).toEqual([
    expect.objectContaining({
      id: "t2",
      status: "failed",
      error: "The site stopped sending the file. Start the download again.",
    }),
    { ...running, id: "t1", received: 1024 },
  ]);

  // The stream returned. The daemon names only the files that are not ready.
  act(() => result.current.pageEvents.attached());
  expect(rows().map(({ id }) => id)).toEqual(["t2"]);
  await receive({ ...file, transfer_id: "t3", state: "progress", received: 2048 });
  expect(rows()[0]).toEqual({ ...running, id: "t3", received: 2048 });

  Object.assign(URL, { createObjectURL: () => "blob:file", revokeObjectURL: () => {} });
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  vi.spyOn(browserApi, "download").mockResolvedValue(new Blob(["file"]));
  await receive({
    ...file,
    transfer_id: "t3",
    state: "ready",
    download_id: "d3",
    auto_save: true,
  });
  await waitFor(() =>
    expect(rows().map(({ id, status }) => [id, status])).toEqual([
      ["d3", "done"],
      ["t2", "failed"],
    ])
  );
});

it("explains when the download would exceed storage in the current language", async () => {
  const previous = getLocalePreference();
  const { result, receive } = renderPageInbox();
  try {
    for (const [locale, message] of [
      [
        "en",
        "This file would exceed the 20 GiB limit for stored downloads. Try again after older files expire.",
      ],
      [
        "pt-BR",
        "Este arquivo excederia o limite de 20 GiB para downloads armazenados. Tente novamente após a expiração de arquivos antigos.",
      ],
    ] as const) {
      act(() => {
        setLocalePreference(locale);
      });
      const file = { type: "download", filename: "catalog.csv", transfer_id: locale } as const;
      await receive({ ...file, state: "started" });
      await receive({ ...file, state: "failed", reason: "storage_full" });
      expect(result.current.downloads.items).toContainEqual(
        expect.objectContaining({ id: locale, status: "failed", error: message })
      );
    }
  } finally {
    act(() => {
      setLocalePreference(previous);
    });
  }
});

it("goes to a new page only in the client that clicked, and lists a blocked one", async () => {
  const { result, receive, onOpenPopup } = renderPageInbox();
  const popup = {
    type: "popup",
    opener_tab_id: tab.tab_id,
    url: "https://pay.example/start",
    blocked: false,
    tab_id: "brw_2",
    foreground: true,
  } as const;
  const own = await browserClientId();
  await receive({ ...popup, client_id: "other" });
  await receive({ ...popup, client_id: own, foreground: false });
  expect(onOpenPopup).not.toHaveBeenCalled();
  await receive({ ...popup, client_id: own });
  await waitFor(() => expect(onOpenPopup).toHaveBeenCalledExactlyOnceWith("brw_2", tab.tab_id));
  await receive({ ...popup, blocked: true });
  await receive({ ...popup, blocked: true });
  expect(result.current.popups.items.map(item => item.url)).toEqual([popup.url]);
  expect(result.current.notice).toBeUndefined();
});

it("tells the operator one time that a page could not open, and keeps the page to try again", async () => {
  const refused = new BrowserApiError("All pages are in use.", 409, "browser_tab_limit");
  vi.spyOn(browserApi, "open").mockRejectedValue(refused);
  const failed = vi.spyOn(toast, "error").mockReturnValue("failed");
  const { result, receive } = renderPageInbox();
  await receive({
    type: "popup",
    opener_tab_id: tab.tab_id,
    url: "https://pay.example/start",
    blocked: true,
  });
  act(() => result.current.popups.items.forEach(result.current.popups.onOpen));
  await waitFor(() => expect(failed).toHaveBeenCalledExactlyOnceWith(refused.message));
  expect(result.current.popups.items).toHaveLength(1);

  // The question of an older daemon shows only its own failure, in its own place.
  act(() => result.current.openPopup("https://payment.example/start"));
  await waitFor(() => expect(result.current.notice?.pending).toBe(false));
  expect(result.current.notice?.text).toContain("payment.example");
  act(() => result.current.notice?.action?.());
  await waitFor(() => expect(result.current.notice?.text).toBe(refused.message));
  expect(failed).toHaveBeenCalledOnce();
});

it.each([true, false])("opens a link once with daemon opener support set to %s", async opener => {
  shownPage.stream = { send: () => true, connected: true, passive: true, menu: true, opener };
  const open = vi.spyOn(browserApi, "open").mockResolvedValue({ ...tab, tab_id: "brw_child" });
  displayTab({ ...tab, home_session_id: "team" });
  await screen.findByLabelText("Page");
  const url = "https://shop.example/cart";
  act(() =>
    shownPage.events?.menu?.({
      type: "context_menu",
      menu_id: "cart",
      x: 10,
      y: 10,
      target: "link",
      url,
      actions: [],
    })
  );
  await userEvent.click(await screen.findByRole("menuitem", { name: "Open in new tab" }));
  await waitFor(() => expect(open).toHaveBeenCalledOnce());
  const request = open.mock.calls[0]?.[1];
  expect(request).toMatchObject({
    url,
    session_id: "team",
    reveal: false,
    background: true,
    reuse_existing: false,
  });
  if (opener) expect(request?.opener_tab_id).toBe(tab.tab_id);
  else expect(request).not.toHaveProperty("opener_tab_id");
});

it.each([
  { state: "has the stream of the page", connected: true, visible: true, sends: true },
  { state: "lost the page to another window", connected: false, visible: true, sends: false },
  { state: "is not on screen", connected: true, visible: false, sends: false },
])("sends its Fill size: $sends, when the window $state", async ({ connected, visible, sends }) => {
  shownPage.stream = { send: () => true, connected, passive: true, menu: true, opener: true };
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(private readonly report: (entries: object[]) => void) {}
      observe() {
        this.report([{ contentRect: { width: 1379, height: 640 } }]);
      }
      unobserve() {}
      disconnect() {}
    }
  );
  const resize = vi.spyOn(browserApi, "resize").mockReturnValue(new Promise(() => {}));
  displayTab(tab, visible);
  await screen.findByLabelText("Page");
  // Longer than the wait of the toolbar before it sends a size.
  await act(() => new Promise(resolve => setTimeout(resolve, 250)));
  expect(resize.mock.calls.map(([, , size]) => size)).toEqual(
    sends ? [{ mode: "fill", width: 1379, height: 640 }] : []
  );
});

it("scrolls, copies and opens the menu of a page that an agent drives (UT-028)", async () => {
  const send = vi.fn<BrowserPageStream["send"]>(() => true);
  shownPage.stream = { send, connected: true, passive: true, menu: true, opener: true };
  const control = vi.spyOn(browserApi, "control");
  displayTab({ ...tab, control: { ...tab.control, owner: "agent:review" } });
  const layer = await screen.findByRole("button", { name: /uses this page/ });
  fireEvent.wheel(layer, { deltaY: 40 });
  await waitFor(() =>
    expect(send).toHaveBeenCalledWith(
      expect.objectContaining({ type: "passive_action", action: "wheel" })
    )
  );
  send.mockClear();
  fireEvent.contextMenu(layer);
  expect(send.mock.calls.map(([input]) => input)).toEqual([
    expect.objectContaining({ type: "mouse", action: "mousePressed", button: "right" }),
    expect.objectContaining({ type: "mouse", action: "mouseReleased", button: "right" }),
  ]);
  act(() =>
    shownPage.events?.menu?.({
      type: "context_menu",
      menu_id: "menu-1",
      x: 10,
      y: 10,
      target: "field",
      selected: true,
      actions: ["paste"],
    })
  );
  const copy = await screen.findByRole("menuitem", { name: /^Copy/ });
  expect(screen.getByRole("menuitem", { name: /^Paste/ })).toHaveAttribute("aria-disabled", "true");
  // The daemon did not name this action.
  expect(screen.queryByRole("menuitem", { name: /^Select all/ })).toBeNull();
  send.mockClear();
  await userEvent.click(copy);
  expect(send).toHaveBeenCalledExactlyOnceWith({ type: "passive_action", action: "copy" });
  fireEvent.keyDown(document.body, { key: "c", metaKey: true });
  expect(send).toHaveBeenCalledTimes(2);
  expect(control).not.toHaveBeenCalled();
});

it("gives the menu actions of a desktop page to the app and not to the daemon", async () => {
  const send = vi.fn<BrowserPageStream["send"]>(() => true);
  shownPage.stream = { send, connected: true, passive: false, menu: false, opener: true };
  const stage = document.createElement("div");
  stage.dataset.browserGuest = tab.tab_id;
  const page = document.createElement("webview");
  page.tabIndex = 0;
  stage.append(page);
  document.body.append(stage);
  onTestFinished(() => stage.remove());
  // Chromium does the action in the page that has the focus, and an open menu has it.
  const focused: (Element | null)[] = [];
  const menuAction = vi.fn(async () => void focused.push(document.activeElement));
  vi.stubGlobal("compozyShell", { browser: { on: () => () => {}, menuAction } });
  displayTab({ ...tab, runtime: "desktop" });
  await screen.findByLabelText("Page");
  for (const [name, action] of [
    [/^Copy/, "copy"],
    [/^Paste/, "paste"],
  ] as const) {
    act(() =>
      shownPage.events?.menu?.({
        type: "context_menu",
        menu_id: action,
        x: 10,
        y: 10,
        target: "field",
        selected: true,
        actions: ["paste"],
      })
    );
    await userEvent.click(await screen.findByRole("menuitem", { name }));
    expect(menuAction).toHaveBeenLastCalledWith(tab.tab_id, action, action);
  }
  expect(focused).toEqual([page, page]);
  expect(send).not.toHaveBeenCalledWith(expect.objectContaining({ type: "context_action" }));
});

const clearPreview: Awaited<ReturnType<typeof browserApi.previewProfileClear>> = {
  id: "default",
  affected_tabs: 4,
  closed_tabs: 0,
  blockers: [],
  cleared: false,
  deleted: false,
  partial: false,
};

it("counts dormant tabs from the profile preview before clearing data", async () => {
  const pending = createDeferred<typeof clearPreview>();
  const preview = vi.spyOn(browserApi, "previewProfileClear").mockReturnValue(pending.promise);
  const clear = vi.spyOn(browserApi, "clearProfile");
  vi.mocked(browserApi.list).mockResolvedValue(
    browserTabPageFixture([
      tab,
      { ...tab, tab_id: "brw_2" },
      { ...tab, tab_id: "brw_3", browser_profile: "other" },
    ])
  );
  displayTab(tab);
  await userEvent.click(await screen.findByRole("button", { name: "More" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Clear cookies and cache" }));
  expect(await screen.findByRole("button", { name: "Clear data" })).toBeDisabled();
  expect(preview).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ workspaceId: app.workspaceId }),
    "default",
    expect.any(AbortSignal)
  );
  pending.resolve(clearPreview);
  await screen.findByText(/closes 4 tabs in Default/);
  expect(screen.getByRole("button", { name: "Clear data" })).toBeEnabled();
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(clear).not.toHaveBeenCalled();
});

it.each([
  { status: 404, warning: /Update CompozyOS/ },
  { status: 405, warning: /Update CompozyOS/ },
  { status: 200, warning: /Stop the active browser monitor/ },
])(
  "blocks clearing on unsupported or blocked previews (HTTP $status)",
  async ({ status, warning }) => {
    const preview = vi.spyOn(browserApi, "previewProfileClear");
    if (status !== 200)
      preview.mockRejectedValue(new BrowserApiError("Unsupported", status, "not_implemented"));
    else preview.mockResolvedValue({ ...clearPreview, blockers: ["monitor"] });
    const clear = vi.spyOn(browserApi, "clearProfile");
    displayTab(tab);
    await userEvent.click(await screen.findByRole("button", { name: "More" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Clear cookies and cache" }));
    expect(await screen.findByText(warning)).toBeVisible();
    expect(screen.getByRole("button", { name: "Clear data" })).toBeDisabled();
    expect(clear).not.toHaveBeenCalled();
  }
);

it("shows every profile blocker and the daemon's partial counts after a failed clear", async () => {
  vi.spyOn(browserApi, "previewProfileClear").mockResolvedValue(clearPreview);
  vi.mocked(browserApi.list).mockResolvedValue(browserTabPageFixture([tab]));
  const detail = {
    id: "default",
    affected_tabs: 4,
    closed_tabs: 1,
    cleared: false,
    deleted: false,
    partial: true,
    blockers: ["transition", "login", "monitor", "purge_unavailable"],
  };
  vi.spyOn(browserApi, "clearProfile").mockRejectedValue(
    new BrowserApiError(
      "Conflict",
      409,
      "browser_profile_runtime_conflict",
      undefined,
      undefined,
      detail
    )
  );
  const notice = vi.spyOn(toast, "error");
  displayTab(tab);
  await userEvent.click(await screen.findByRole("button", { name: "More" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Clear cookies and cache" }));
  const submit = await screen.findByRole("button", { name: "Clear data" });
  await waitFor(() => expect(submit).toBeEnabled());
  await userEvent.click(submit);
  const result = await screen.findByText(/only partially cleared/);
  expect(result).toHaveTextContent("4 tabs affected. 1 tab closed.");
  expect(result).toHaveTextContent("Wait for the tab to finish moving.");
  expect(result).toHaveTextContent("Finish or cancel the pending sign-in.");
  expect(result).toHaveTextContent("Stop the active browser monitor.");
  expect(result).toHaveTextContent("Browser data removal is unavailable.");
  expect(notice).toHaveBeenCalledWith(
    expect.stringContaining("partially"),
    expect.objectContaining({
      description: expect.stringContaining("1 tab closed."),
    })
  );
});
