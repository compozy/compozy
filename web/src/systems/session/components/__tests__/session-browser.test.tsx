import { createAtom } from "@xstate/store";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { AgentIdentitySource } from "@/systems/agent/lib/agent-identity";
import { AgentIdentityCatalogContext } from "@/systems/agent/lib/agent-identity-context";
import {
  browserApi,
  browserKeys,
  pendingBrowserAnnotationsStore,
  useBrowserLoginRequests,
  type BrowserLoginRequest,
} from "@/systems/browser";
import { browserLoginsApi } from "@/systems/browser/adapters/browser-logins-api";
import { loginStatusFixture } from "@/systems/browser/mocks/browser-login-import";
import {
  browserTabFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import type { SubagentPayload } from "../../adapters/subagent-api";
import { sessionKeys } from "../../lib/query-keys";
import {
  pendingLoginsFixture,
  SESSION_BROWSER_BUTTON_STATES,
  type SessionBrowserButtonFixture,
} from "../../mocks/session-browser-fixtures";
import { pageContentTarget, type PageContentSource } from "../../lib/session-page-content-target";
import { SessionBrowserActions } from "../session-browser-actions";
import { SessionBrowserAnnotationRail } from "../session-browser-annotation-chip";
import { SessionBrowserButton } from "../session-browser-button";
import { SessionBrowserNeedsYouBanner } from "../session-browser-needs-you-banner";

const scope = { workspaceId: "ws_project", profile: "work", computerId: "local" };
const sessionId = "sess-one";
const props = { scope, sessionId, readOnly: false, agentName: "Atlas" };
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

const agents: AgentIdentitySource[] = [
  {
    name: "Atlas",
    label: "Atlas",
    resolved_appearance: { version: 1, avatar: "emoji", emoji: "🧭", color: "#7c5cff" },
  },
  {
    name: "reviewer",
    label: "Reviewer",
    resolved_appearance: { version: 1, avatar: "emoji", emoji: "🔍", color: "#22a06b" },
  },
];
const readAgents = () => agents;
const reviewer: SubagentPayload = {
  subagent_id: "sub-reviewer",
  workspace_id: scope.workspaceId,
  parent_session_id: sessionId,
  parent_turn_id: "turn-one",
  child_session_id: "sess-reviewer",
  origin: "delegated",
  provider_tool_call_id: null,
  title: "Checkout reviewer",
  role: "general",
  status: "running",
  work_state: "working",
  runtime: { agent: "reviewer", provider: "codex", model: "", reasoning_effort: "", speed: "" },
  depth: 1,
  progress: "",
  result: null,
  result_preview: "",
  result_truncated: false,
  error: null,
  wait_timed_out: false,
  archived_at: null,
  delivery: "none",
  isolation: "shared",
  created_at: "2026-12-01T12:00:00Z",
  started_at: "2026-12-01T12:00:00Z",
  settled_at: null,
  updated_at: "2026-12-01T12:00:00Z",
};

/** The answer that the Browser window gives on the page of the request. */
function FinishOnPage() {
  const { resolve } = useBrowserLoginRequests(scope, [tab]);
  const answer = { tabId: tab.tab_id, requestId: login.request_id, outcome: "completed" };
  return (
    <button type="button" onClick={() => resolve.mutate(answer)}>
      Finish on the page
    </button>
  );
}

function renderInShell(view: ReactNode, windows: Record<string, unknown> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  // The open conversation holds the roster of its subagents.
  client.setQueryData(sessionKeys.subagents(scope.workspaceId, sessionId), {
    pages: [{ subagents: [reviewer] }],
    pageParams: [""],
  });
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
      <AgentIdentityCatalogContext value={readAgents}>
        <OsShellContext value={shell}>{view}</OsShellContext>
      </AgentIdentityCatalogContext>
    </QueryClientProvider>
  );
  return { user: userEvent.setup(), userOpen, userClose, client };
}

beforeEach(() => {
  vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture());
  vi.spyOn(browserApi, "get").mockResolvedValue(tab);
  vi.spyOn(browserApi, "pendingLogins").mockResolvedValue(pendingLoginsFixture());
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
    vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture());
    const open = vi.spyOn(browserApi, "open").mockResolvedValue(tab);
    const { user, userOpen } = renderInShell(<SessionBrowserActions {...props} windowId="main" />);
    await user.click(screen.getByRole("button", { name: "Browser", pressed: false }));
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

  it("closes each window of the session's Browser and keeps its pages alive", async () => {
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
        split: {
          id: "split",
          app: "browser",
          shown: true,
          desktopId: "desk",
          route: browserRoute("/browser/brw_beside"),
        },
      }
    );
    await user.click(screen.getByRole("button", { name: "Browser", pressed: true }));
    await waitFor(() => expect(userClose.mock.calls).toEqual([["preview"], ["split"]]));
  });

  // UT-025
  it.each<[keyof typeof SESSION_BROWSER_BUTTON_STATES, string, string, string | null]>([
    ["empty", "Browser", "", null],
    ["one", "Browser, 1 tab", "1", null],
    ["count", "Browser, 5 tabs", "5", null],
    ["unknown", "Browser", "", null],
    [
      "activity",
      "Browser, 5 tabs, Checkout reviewer and Accessibility pass are browsing, A tab plays sound",
      "5",
      "running",
    ],
    [
      "attention",
      "Browser, 5 tabs, Checkout reviewer needs you to sign in, Accessibility pass is browsing, A tab plays sound",
      "5",
      "attention",
    ],
    [
      "dialog",
      "Browser, 5 tabs, A tab needs you to answer a dialog, A tab needs you to choose a file, Accessibility pass is browsing",
      "5",
      "attention",
    ],
    ["sound", "Browser, 5 tabs, A tab plays sound", "5", "sound"],
    ["many", "Browser, 117 tabs", "99+", null],
    ["unavailable", "Browser, Tabs could not load", "–", null],
  ])("shows the %s state of the Browser button with one mark", (state, name, text, mark) => {
    const { summary }: SessionBrowserButtonFixture = SESSION_BROWSER_BUTTON_STATES[state];
    render(<SessionBrowserButton summary={summary} open={false} onToggle={vi.fn()} />);
    const button = screen.getByRole("button", { name });
    expect(button.textContent).toBe(text);
    const marks = [...button.querySelectorAll("[data-state], [data-mark]")].map(
      node => node.getAttribute("data-state") ?? node.getAttribute("data-mark")
    );
    expect(marks).toEqual(mark ? [mark] : []);
  });

  it("shows a dash instead of an old number when the tabs cannot load", async () => {
    vi.spyOn(browserApi, "servers").mockResolvedValue({ servers: [] });
    vi.spyOn(browserApi, "list").mockRejectedValue(new Error("offline"));
    renderInShell(<SessionBrowserActions {...props} windowId="main" />);
    expect(
      await screen.findByRole("button", { name: "Browser, Tabs could not load" })
    ).toHaveTextContent("–");
  });

  it("reads the live state of the Browser that subagents share with the session", async () => {
    const reviewer = { session_id: "sess-reviewer", label: "Checkout reviewer" };
    const access = { session_id: "sess-access", label: "Accessibility pass" };
    const open = [
      { ...tab, use: { acting: [reviewer, access] } },
      { ...tab, tab_id: "brw_radio", audible: true },
    ];
    vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture(open));
    vi.spyOn(browserApi, "pendingLogins").mockResolvedValue(
      pendingLoginsFixture({
        login: { ...login, session_id: reviewer.session_id },
        tab,
        agent: reviewer.label,
      })
    );
    vi.spyOn(browserApi, "servers").mockResolvedValue({ servers: [] });
    const peer = {
      id: "preview",
      app: "browser",
      shown: true,
      desktopId: "desk",
      route: browserRoute("/browser/brw_radio"),
    };
    renderInShell(<SessionBrowserActions {...props} windowId="main" />);
    const waiting = "Checkout reviewer needs you to sign in, Accessibility pass is browsing";
    expect(
      await screen.findByRole("button", { name: `Browser, 2 tabs, ${waiting}, A tab plays sound` })
    ).toBeVisible();

    // The page that plays is on screen, so its sound needs no mark.
    cleanup();
    renderInShell(<SessionBrowserActions {...props} windowId="main" />, { peer });
    expect(
      await screen.findByRole("button", { name: `Browser, 2 tabs, ${waiting}`, pressed: true })
    ).toBeVisible();
  });

  it("shows that a subagent's page waits on a dialog", async () => {
    const waiting = {
      ...tab,
      control: { ...tab.control, owner: "agent:sess-reviewer", login_req_id: undefined },
      pending_dialog: { type: "alert", message: "Saved", default_prompt: "" },
    };
    vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture([waiting]));
    vi.spyOn(browserApi, "pendingLogins").mockResolvedValue(pendingLoginsFixture());
    vi.spyOn(browserApi, "servers").mockResolvedValue({ servers: [] });
    renderInShell(<SessionBrowserActions {...props} windowId="main" />);
    const name = "Browser, 1 tab, A tab needs you to answer a dialog";
    expect(await screen.findByRole("button", { name })).toBeVisible();
  });

  it("shows no number for a computer that cannot name the Browser of a tab", async () => {
    const list = vi
      .spyOn(browserApi, "list")
      .mockResolvedValue(browserTabPageFixture([{ ...tab, home_session_id: "", audible: true }]));
    vi.spyOn(browserApi, "servers").mockResolvedValue({ servers: [] });
    renderInShell(<SessionBrowserActions {...props} windowId="main" />);
    await waitFor(() => expect(list).toHaveBeenCalled());
    await act(async () => {});
    expect(screen.getByRole("button", { name: "Browser" })).toBeVisible();
  });

  it("opens the page of a subagent's sign-in request and declines it", async () => {
    vi.spyOn(browserApi, "pendingLogins").mockResolvedValue(
      pendingLoginsFixture({
        login: { ...login, session_id: "sess-reviewer" },
        tab,
        agent: "Checkout reviewer",
      })
    );
    const resolve = vi
      .spyOn(browserApi, "resolveLogin")
      .mockResolvedValue({ ...login, status: "canceled" });
    const { user, userOpen } = renderInShell(<SessionBrowserNeedsYouBanner {...props} />);
    expect(await screen.findByText(/Complete the CAPTCHA/)).toBeVisible();
    expect(screen.getByRole("status")).toHaveTextContent(
      "Checkout reviewer needs human verification"
    );
    await user.click(screen.getByRole("button", { name: "Open tab" }));
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledWith(
        expect.objectContaining({
          instanceKey: browserKey,
          route: browserRoute("/browser/brw_test"),
        })
      )
    );
    await user.click(screen.getByRole("button", { name: "Decline" }));
    expect(resolve).toHaveBeenCalledWith(scope, tab.tab_id, login.request_id, {
      outcome: "canceled",
    });
    expect(screen.queryByText(/Complete the CAPTCHA/)).toBeNull();
  });

  it("opens the window of a sleeping page before the read that wakes it ends", async () => {
    vi.spyOn(browserApi, "pendingLogins").mockResolvedValue(
      pendingLoginsFixture({ login, tab, agent: "Atlas" })
    );
    // The daemon ends this read only after a window hosts the page.
    const get = vi.spyOn(browserApi, "get").mockReturnValue(new Promise(() => {}));
    const { user, userOpen, client } = renderInShell(<SessionBrowserNeedsYouBanner {...props} />);
    await user.click(await screen.findByRole("button", { name: "Open tab" }));
    await waitFor(() => expect(get).toHaveBeenCalledOnce());
    expect(userOpen).not.toHaveBeenCalled();
    client.setQueryData(browserKeys.tab(scope, tab.tab_id), { ...tab, state: "attaching" });
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ route: browserRoute("/browser/brw_test") })
      )
    );
  });

  it("offers the Chrome login for the browser profile of the page that asks", async () => {
    vi.spyOn(browserLoginsApi, "status").mockResolvedValue(loginStatusFixture());
    vi.spyOn(browserApi, "pendingLogins").mockResolvedValue(
      pendingLoginsFixture({
        login: { ...login, login_import: "available" },
        tab: { ...tab, url: "https://shop.example/login", browser_profile: "staging" },
        agent: "Atlas",
      })
    );
    renderInShell(<SessionBrowserNeedsYouBanner {...props} />);
    expect(await screen.findByRole("button", { name: "Import from Chrome" })).toBeEnabled();
    expect(screen.getByRole("region", { name: /^Atlas/ })).toHaveTextContent(
      "Your Chrome login for shop.example goes to staging."
    );
  });

  it("shows the face of the agent that asks, for the session and for its subagent", async () => {
    vi.spyOn(browserApi, "pendingLogins").mockResolvedValue(
      pendingLoginsFixture(
        { login, tab, agent: "Release check" },
        {
          login: { ...login, request_id: "login-two", session_id: "sess-reviewer" },
          tab,
          agent: "Checkout reviewer",
        }
      )
    );
    renderInShell(<SessionBrowserNeedsYouBanner {...props} />);
    expect(await screen.findByRole("region", { name: /^Release check/ })).toHaveTextContent("🧭");
    expect(screen.getByRole("region", { name: /^Checkout reviewer/ })).toHaveTextContent("🔍");
  });

  it("returns a declined request when the daemon refuses the answer", async () => {
    vi.spyOn(browserApi, "pendingLogins").mockResolvedValue(
      pendingLoginsFixture({ login, tab, agent: "Atlas" })
    );
    vi.spyOn(browserApi, "resolveLogin").mockRejectedValue(new Error("offline"));
    const { user } = renderInShell(<SessionBrowserNeedsYouBanner {...props} />);
    await user.click(await screen.findByRole("button", { name: "Decline" }));
    expect(await screen.findByRole("button", { name: "Decline" })).toBeEnabled();
  });

  it.each([
    [{ status: "timed_out" }, "The request expired. Atlas continued without this page."],
    [
      { status: "completed", completed_by: "operator" },
      "You signed in from another window. Atlas continues.",
    ],
    [{ status: "completed", completed_by: "import" }, "Atlas continues with your imported login"],
  ] as const)(
    "keeps a request that ended as %o until the operator dismisses it",
    async (end, text) => {
      const pending = vi
        .spyOn(browserApi, "pendingLogins")
        .mockResolvedValue(pendingLoginsFixture({ login, tab, agent: "Atlas" }));
      vi.spyOn(browserApi, "getLogin").mockResolvedValue({ ...login, ...end });
      const { user, client } = renderInShell(<SessionBrowserNeedsYouBanner {...props} />);
      await screen.findByRole("button", { name: "Decline" });
      pending.mockResolvedValue(pendingLoginsFixture());
      await client.invalidateQueries();
      expect(await screen.findByText(text)).toBeVisible();
      expect(screen.queryByRole("button", { name: "Open tab" })).toBeNull();
      await user.click(screen.getByRole("button", { name: "Dismiss" }));
      expect(screen.queryByText(text)).toBeNull();
    }
  );

  it("removes a request that the operator finished on its page", async () => {
    const completed = { ...login, status: "completed" };
    const pending = vi
      .spyOn(browserApi, "pendingLogins")
      .mockResolvedValue(pendingLoginsFixture({ login, tab, agent: "Atlas" }));
    const read = vi.spyOn(browserApi, "getLogin").mockResolvedValue(login);
    vi.spyOn(browserApi, "resolveLogin").mockImplementation(async () => {
      pending.mockResolvedValue(pendingLoginsFixture());
      read.mockResolvedValue(completed);
      return completed;
    });
    const { user } = renderInShell(
      <>
        <SessionBrowserNeedsYouBanner {...props} />
        <FinishOnPage />
      </>
    );
    await screen.findByRole("button", { name: "Decline" });
    await user.click(screen.getByRole("button", { name: "Finish on the page" }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Open tab" })).toBeNull());
    await waitFor(() => expect(pending).toHaveBeenCalledTimes(2));
    await act(async () => {});
    expect(screen.queryByText(/Atlas continues/)).toBeNull();
  });

  // UT-031
  it.each<[string, Partial<PageContentSource>, string[], string | null]>([
    [
      "a session Browser to its own session",
      { homeSessionId: "sess-one" },
      ["sess-two"],
      "sess-one",
    ],
    ["the workspace Browser to the session in its split", {}, ["sess-two", "sess-one"], "sess-two"],
    ["nothing when the workspace Browser has no session beside it", {}, [], null],
    [
      "nothing for a private tab",
      { homeSessionId: "sess-one", ephemeral: true },
      ["sess-one"],
      null,
    ],
    [
      "nothing for a page with vault values",
      { homeSessionId: "sess-one", vaultTainted: true },
      ["sess-one"],
      null,
    ],
  ])("sends a page image of %s", (_name, page, split, target) => {
    expect(
      pageContentTarget(
        { homeSessionId: null, ephemeral: false, vaultTainted: false, ...page },
        split
      )
    ).toBe(target);
  });

  it("reads its own requests from the pages when a computer cannot list them", async () => {
    vi.spyOn(browserApi, "pendingLogins").mockRejectedValue(new Error("Not found"));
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
    renderInShell(<SessionBrowserNeedsYouBanner {...props} />);
    expect(await screen.findByText(/Complete the CAPTCHA/)).toBeVisible();
    expect(screen.queryByText(/Already resolved/)).toBeNull();
    expect(screen.queryByText(/Another session/)).toBeNull();
    expect(screen.getAllByRole("button", { name: "Open tab" })).toHaveLength(1);
  });
});
