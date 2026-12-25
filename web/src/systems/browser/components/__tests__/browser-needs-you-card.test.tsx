import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";
import { browserApi } from "../../adapters/browser-api";
import { BrowserApiError } from "../../adapters/browser-http";
import { browserLoginsApi } from "../../adapters/browser-logins-api";
import {
  importedLoginStatusFixture,
  LOGIN_SOURCES,
  loginStatusFixture,
} from "../../mocks/browser-login-import";
import { browserSignInOutcome, type BrowserSignInRequest } from "../../lib/browser-sign-in";
import type { BrowserLoginRequest } from "../../types";
import { BrowserNeedsYouCard } from "../browser-needs-you-card";
import { BrowserSignInCard } from "../browser-sign-in-card";

const request: BrowserSignInRequest = {
  id: "login",
  sessionId: "sess-reviewer",
  agentName: "Checkout reviewer",
  url: "https://staging.shop.example/login",
  reason: "It compares the staging checkout with your branch",
  expiresAt: "2099-12-19T02:00:00Z",
  outcome: "pending",
};

function card(overrides: Partial<BrowserSignInRequest> = {}, readOnly = false) {
  const onOpenTab = vi.fn(),
    onDecline = vi.fn(),
    onDismiss = vi.fn();
  render(
    <BrowserNeedsYouCard
      request={{ ...request, ...overrides }}
      onOpenTab={onOpenTab}
      onDecline={onDecline}
      onDismiss={onDismiss}
      readOnly={readOnly}
    />
  );
  return { onOpenTab, onDecline, onDismiss };
}

describe("BrowserNeedsYouCard", () => {
  it("names the agent, the site and the reason, and opens the page without an answer", async () => {
    const { onOpenTab, onDecline } = card();
    expect(
      screen.getByText("Checkout reviewer needs you to sign in to staging.shop.example")
    ).toBeInTheDocument();
    expect(screen.getByRole("region")).toHaveTextContent(
      /It compares the staging checkout with your branch\. Expires in \d+ min\./
    );
    await userEvent.click(screen.getByRole("button", { name: "Open tab" }));
    expect(onOpenTab).toHaveBeenCalledOnce();
    expect(onDecline).not.toHaveBeenCalled();
  });

  it("asks for human verification when the reason is a captcha", () => {
    card({ reason: "Complete the CAPTCHA" });
    expect(screen.getByText("Checkout reviewer needs human verification")).toBeInTheDocument();
  });

  it("reports decline separately", async () => {
    const { onOpenTab, onDecline } = card();
    await userEvent.click(screen.getByRole("button", { name: "Decline" }));
    expect(onDecline).toHaveBeenCalledOnce();
    expect(onOpenTab).not.toHaveBeenCalled();
  });

  it("does not allow viewer mutations", () => {
    card({}, true);
    expect(screen.getByRole("button", { name: "Open tab" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Decline" })).toBeDisabled();
  });

  it.each([
    ["completed", "The sign-in is complete. Checkout reviewer continues."],
    [
      "canceled",
      "You declined the request from another window. Checkout reviewer continued without this page.",
    ],
    ["timed_out", "The request expired. Checkout reviewer continued without this page."],
    ["interrupted", "The request stopped before you signed in."],
    ["tab_closed", "The tab closed. Checkout reviewer continued without this page."],
  ])("shows %s as a notice that only dismisses", async (status, text) => {
    const { onOpenTab, onDecline, onDismiss } = card({ outcome: browserSignInOutcome(status) });
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Open tab" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Decline" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(onDismiss).toHaveBeenCalledOnce();
    expect(onOpenTab).not.toHaveBeenCalled();
    expect(onDecline).not.toHaveBeenCalled();
  });

  it.each([
    ["import", "Checkout reviewer continues with your imported login"],
    ["operator", "You signed in from another window. Checkout reviewer continues."],
  ] as const)("says that the %s completed the request", (completedBy, text) => {
    card({ outcome: "completed", completedBy });
    expect(screen.getByText(text)).toBeInTheDocument();
  });
});

describe("BrowserSignInCard", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  const scope = { workspaceId: "ws-one", profile: "work" };
  const importAction = { name: "Import from Chrome" };

  function signIn({
    logins = loginStatusFixture(),
    tabId = "brw_staging",
    readOnly = false,
    ...overrides
  }: Partial<BrowserSignInRequest> & {
    logins?: ReturnType<typeof loginStatusFixture>;
    tabId?: string;
    readOnly?: boolean;
  } = {}) {
    const status = vi.spyOn(browserLoginsApi, "status").mockResolvedValue(logins);
    vi.spyOn(browserLoginsApi, "sources").mockResolvedValue(LOGIN_SOURCES.slice(0, 1));
    const run = vi
      .spyOn(browserLoginsApi, "start")
      .mockResolvedValue({ ...logins, state: "importing", operation_id: "op_1" });
    const operation = vi
      .spyOn(browserLoginsApi, "operation")
      .mockResolvedValue({ operation_id: "op_1", result: "running" });
    const client = new QueryClient();
    const card = (item: Partial<BrowserSignInRequest>) => (
      <QueryClientProvider client={client}>
        <BrowserSignInCard
          scope={scope}
          tabId={tabId}
          request={{ ...request, loginImport: "available", ...item }}
          readOnly={readOnly}
          onOpenTab={vi.fn()}
          onDecline={vi.fn()}
          onDismiss={vi.fn()}
        />
      </QueryClientProvider>
    );
    const { rerender } = render(card(overrides));
    return {
      status,
      run,
      operation,
      user: userEvent.setup(),
      show: (next: Partial<BrowserSignInRequest>) => rerender(card(next)),
    };
  }

  const pageNotLoaded =
    "Your login is imported, but the page did not load. Open the tab, load the page, then select Done signing in.";

  /**
   * An import of the request. The status says that an import runs, also after the end of this one.
   * The daemon still has to say if the request waits.
   */
  async function startImport(result: "running" | "done") {
    let answer: (status: string) => void = () => undefined;
    const read = vi.spyOn(browserApi, "getLogin").mockReturnValue(
      new Promise<BrowserLoginRequest>(resolve => {
        answer = status =>
          resolve({
            request_id: "login",
            tab_id: "brw_staging",
            session_id: request.sessionId,
            status,
            url: request.url,
            title: "Sign in",
            reason: request.reason,
            expected_url_pattern: "",
            timeout_seconds: 900,
            deadline_at: "2099-12-19T02:00:00Z",
            delivery_mode: "wait",
            delivery_state: "pending",
            login_import: "imported",
          });
      })
    );
    const { status, operation, user, show } = signIn();
    operation.mockResolvedValue({ operation_id: "op_1", result });
    const action = await screen.findByRole("button", importAction);
    status.mockResolvedValue(loginStatusFixture({ state: "importing", needs_macos_prompt: false }));
    await user.click(action);
    return { answer, read, operation, show };
  }

  it.each<[string, Parameters<typeof signIn>[0]]>([
    ["the site is imported already", { loginImport: "imported" }],
    ["the page cannot use an import", { loginImport: "unavailable" }],
    ["the daemon does not say it", { loginImport: undefined }],
    ["the request ended", { outcome: "expired" }],
    ["the viewer cannot act", { readOnly: true }],
    ["the page is not known yet", { tabId: "" }],
  ])("offers no import and reads no import state when %s", async (_name, input) => {
    const { status } = signIn(input);
    expect(screen.getByRole("region")).toBeInTheDocument();
    expect(screen.queryByRole("button", importAction)).toBeNull();
    expect(status).not.toHaveBeenCalled();
  });

  it.each([
    ["before the first import", loginStatusFixture(), true, "Default"],
    ["after an earlier import", importedLoginStatusFixture(), false, "Default"],
  ])("imports only the site of the request %s", async (_name, logins, first, source_profile) => {
    const { run, user } = signIn({ logins });
    const action = await screen.findByRole("button", importAction);
    const region = screen.getByRole("region");
    expect(region).toHaveTextContent(
      "Your Chrome login for staging.shop.example goes to Default and Agents."
    );
    expect(screen.queryAllByRole("checkbox", { name: "Keep in sync" })).toHaveLength(first ? 1 : 0);
    expect(screen.queryAllByText(/^macOS will ask once/)).toHaveLength(first ? 1 : 0);
    await user.click(action);
    await screen.findByRole("status");
    expect(run.mock.calls.map(([, body]) => body)).toEqual([
      {
        source: "chrome",
        source_profile,
        sites: null,
        keep_in_sync: first ? true : null,
        prompt_announced: first,
        login_request: { workspace_id: "ws-one", tab_id: "brw_staging", request_id: "login" },
      },
    ]);
    for (const name of ["Import from Chrome", "Open tab", "Decline"])
      expect(screen.getByRole("button", { name })).toBeDisabled();
  });

  it("keeps the request open when Chrome has no login for the site", async () => {
    const { operation, user } = signIn({ browserProfile: "staging" });
    operation.mockResolvedValue({
      operation_id: "op_1",
      result: "failed",
      error: { code: "browser_import_empty", message: "" },
    });
    const action = await screen.findByRole("button", importAction);
    expect(screen.getByRole("region")).toHaveTextContent(
      "Your Chrome login for staging.shop.example goes to staging."
    );
    await user.click(action);
    expect(
      await screen.findByText("Chrome has no login for staging.shop.example")
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open tab" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Decline" })).toBeEnabled();
  });

  it("says how to continue only when the request still waits after the import", async () => {
    const { answer, read } = await startImport("done");
    await waitFor(() =>
      expect(read).toHaveBeenCalledWith(scope, "brw_staging", "login", expect.any(AbortSignal))
    );
    expect(screen.queryByText(pageNotLoaded)).toBeNull();
    answer("pending");
    expect(await screen.findByText(pageNotLoaded)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open tab" })).toBeEnabled();
    expect(screen.queryByRole("button", importAction)).toBeNull();
  });

  it("follows its import to the end after the request says that the site is imported", async () => {
    const { answer, operation, show } = await startImport("running");
    expect(await screen.findByText("Allow access in the macOS prompt")).toBeInTheDocument();
    show({ loginImport: "imported" });
    expect(
      await screen.findByText("Importing logins from Chrome", undefined, { timeout: 5_000 })
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open tab" })).toBeDisabled();
    operation.mockResolvedValue({ operation_id: "op_1", result: "done" });
    answer("pending");
    expect(
      await screen.findByText(pageNotLoaded, undefined, { timeout: 5_000 })
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open tab" })).toBeEnabled();
  });

  it("says nothing about an earlier import on a new request for the imported site", async () => {
    const { answer, read, show } = await startImport("done");
    answer("pending");
    await screen.findByText(pageNotLoaded);
    show({ id: "login-two", loginImport: "imported" });
    expect(screen.getByRole("button", { name: "Open tab" })).toBeEnabled();
    expect(screen.queryByText(pageNotLoaded)).toBeNull();
    expect(read).toHaveBeenCalledOnce();
  });

  it("says that another import runs and lets the operator try again", async () => {
    const { run, user } = signIn();
    run.mockRejectedValueOnce(new BrowserApiError("Busy", 409, "browser_login_import_busy"));
    await user.click(await screen.findByRole("button", importAction));
    expect(await screen.findByText(/^Another import is running/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", importAction));
    await waitFor(() => expect(run).toHaveBeenCalledTimes(2));
  });
});
