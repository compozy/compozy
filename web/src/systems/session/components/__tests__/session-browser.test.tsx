import { createAtom } from "@xstate/store";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  browserApi,
  pendingBrowserAnnotationsStore,
  type BrowserLoginRequest,
} from "@/systems/browser";
import {
  browserTabFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import { SessionBrowserActions } from "../session-browser-actions";
import { SessionBrowserAnnotationRail } from "../session-browser-annotation-chip";
import { SessionBrowserNeedsYouBanner } from "../session-browser-needs-you-banner";

const scope = { workspaceId: "ws_project", profile: "work", computerId: "local" };
const sessionId = "sess-one";
const props = { scope, sessionId, readOnly: false };
const tab = browserTabFixture({
  tab_id: "brw_test",
  title: "Preview",
  url: "http://localhost:5173",
  browser_profile: "default",
  home_session_id: sessionId,
  control: {
    annotating: false,
    devtools: false,
    draining: false,
    epoch: 1,
    owner: "human",
    login_req_id: "login-one",
  },
  pending_dialog: null,
  pending_file_choosers: [],
  runtime: "headless",
  vault_tainted: false,
  viewport: { mode: "fill", width: 800, height: 600 },
});
const browserRoute = (pathname: string) => ({
  pathname,
  search: { workspace: scope.workspaceId, session: sessionId },
});
const browserKey = "ws_project:session:sess-one";
const login: BrowserLoginRequest = {
  request_id: "login-one",
  tab_id: tab.tab_id,
  session_id: sessionId,
  status: "pending",
  url: tab.url,
  title: tab.title,
  reason: "Complete the CAPTCHA",
  expected_url_pattern: "",
  timeout_seconds: 60,
  deadline_at: "2030-12-01T12:00:00Z",
  delivery_mode: "wait",
  delivery_state: "pending",
};

function renderInShell(view: ReactNode, windows: Record<string, unknown> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const userOpen = vi.fn().mockResolvedValue("browser-window");
  const userClose = vi.fn().mockResolvedValue(true);
  const shell = {
    projection: createAtom({
      windows,
      activeDesktopId: "desk",
      client: { workspaceId: scope.workspaceId, focusOrder: [] },
    }),
    coordinator: { userOpen, userClose },
  } as unknown as OsShellHandle;
  render(
    <QueryClientProvider client={client}>
      <OsShellContext value={shell}>{view}</OsShellContext>
    </QueryClientProvider>
  );
  return { user: userEvent.setup(), userOpen, userClose };
}

beforeEach(() => {
  vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture());
});
afterEach(() => {
  vi.restoreAllMocks();
  pendingBrowserAnnotationsStore.clear(sessionId, scope);
});

describe("Session Browser controls", () => {
  it("inspects a text-only annotation and removes it from the draft", async () => {
    pendingBrowserAnnotationsStore.add({
      ...scope,
      targetSessionId: sessionId,
      annotation: {
        id: "note",
        kind: "browser-annotation",
        tab_id: tab.tab_id,
        page_title: tab.title,
        page_url: tab.url,
        comment: "Keep the price visible",
        target_summary: "Pay",
        screenshot_failed: true,
        elements: [{ selector: "#pay", tag_name: "button" }],
        stroke_count: 2,
      },
    });
    const user = userEvent.setup();
    render(<SessionBrowserAnnotationRail sessionId={sessionId} scope={scope} />);
    await user.click(screen.getByRole("button", { name: "Inspect 1 element · Pay · 2 marks" }));
    expect(await screen.findByText("Keep the price visible")).toBeVisible();
    expect(screen.getByText("No image available")).toBeVisible();
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: /Remove 1 element/ }));
    expect(screen.queryByRole("button", { name: /Inspect/ })).toBeNull();
    expect(pendingBrowserAnnotationsStore.get(sessionId, scope)).toHaveLength(0);
  });

  it("opens the start screen and only the active session's server in a split", async () => {
    vi.spyOn(browserApi, "servers").mockResolvedValue({
      servers: [
        { session_id: "other", url: "http://localhost:8000", label: "Other" },
        { session_id: sessionId, url: tab.url, label: "Vite" },
      ],
    });
    const open = vi.spyOn(browserApi, "open").mockResolvedValue(tab);
    const { user, userOpen } = renderInShell(<SessionBrowserActions {...props} windowId="main" />);
    await user.click(screen.getByRole("button", { name: "Open Browser split" }));
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledWith({
        app: "browser",
        instanceKey: browserKey,
        placement: "split",
        route: browserRoute("/browser"),
      })
    );
    await user.click(await screen.findByRole("button", { name: `Open ${tab.url} in Browser` }));
    expect(open).toHaveBeenCalledWith(
      scope,
      expect.objectContaining({ url: tab.url, session_id: sessionId })
    );
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledWith(
        expect.objectContaining({
          placement: "split",
          instanceKey: browserKey,
          route: browserRoute("/browser/brw_test"),
        })
      )
    );
  });

  it("closes only the window of the session's Browser and keeps its pages alive", async () => {
    const { user, userClose } = renderInShell(
      <SessionBrowserActions {...props} windowId="main" readOnly />,
      {
        main: {
          id: "main",
          tabId: "group",
          inSplit: true,
          route: { pathname: "/session/one", search: {} },
        },
        foreign: {
          id: "other",
          app: "browser",
          shown: true,
          desktopId: "desk",
          route: { pathname: "/browser", search: { workspace: "ws_other" } },
        },
        peer: {
          id: "preview",
          app: "browser",
          shown: true,
          desktopId: "desk",
          route: browserRoute("/browser/brw_test"),
        },
      }
    );
    await user.click(screen.getByRole("button", { name: "Close Browser split" }));
    expect(userClose).toHaveBeenCalledWith("preview");
  });

  it.each([
    ["Mark resolved", "completed"],
    ["Cancel", "canceled"],
  ] as const)("opens a scoped login and sends %s", async (label, outcome) => {
    vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture([tab]));
    vi.spyOn(browserApi, "getLogin").mockResolvedValue(login);
    const resolve = vi
      .spyOn(browserApi, "resolveLogin")
      .mockResolvedValue({ ...login, status: outcome });
    const { user, userOpen } = renderInShell(
      <SessionBrowserNeedsYouBanner {...props} agentName="Atlas" />
    );
    expect(await screen.findByText(login.reason)).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Open tab" }));
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledWith(
        expect.objectContaining({
          instanceKey: browserKey,
          route: browserRoute("/browser/brw_test"),
        })
      )
    );
    await user.click(screen.getByRole("button", { name: label }));
    expect(resolve).toHaveBeenCalledWith(scope, tab.tab_id, login.request_id, { outcome });
    await waitFor(() => expect(screen.queryByText(login.reason)).toBeNull());
  });

  it("excludes another session's login and settled requests", async () => {
    const other = {
      ...tab,
      tab_id: "brw_other",
      control: { ...tab.control, login_req_id: "login-other" },
    };
    const settled = {
      ...tab,
      tab_id: "brw_done",
      control: { ...tab.control, login_req_id: "login-done" },
    };
    vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture([other, settled, tab]));
    vi.spyOn(browserApi, "getLogin").mockImplementation(async (_scope, tabId, requestId) => {
      const request = { ...login, tab_id: tabId, request_id: requestId };
      if (tabId === settled.tab_id)
        return { ...request, status: "completed", reason: "Already resolved" };
      if (tabId === other.tab_id)
        return { ...request, session_id: "other", reason: "Another session" };
      return request;
    });
    renderInShell(<SessionBrowserNeedsYouBanner {...props} agentName="Atlas" />);
    expect(await screen.findByText(login.reason)).toBeVisible();
    expect(screen.queryByText("Already resolved")).toBeNull();
    expect(screen.queryByText("Another session")).toBeNull();
    expect(screen.getAllByRole("button", { name: "Open tab" })).toHaveLength(1);
  });
});
