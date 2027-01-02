import type { AgentEventPayload, CompozyPermissionData } from "@compozy/client-core";
import { expiredInteractionsByRequest } from "../session-pending-interactions";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { type ComponentProps } from "react";
import { afterEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { getLocalePreference, setLocalePreference, type Locale } from "@compozy/i18n";
import { toast } from "@compozy/ui";

import { runtimeIdentityOptions, type RuntimeIdentityPayload } from "@/systems/status";

import { continueInterruptedSession } from "../../adapters/session-restart-api";
import type { SessionInteractionRecord, SessionPayload } from "../../types";
import { CompozyEventDataRenderer, CompozyPermissionDataRenderer } from "../session-data-renderers";
import { SessionRuntimeRenderProvider } from "../session-runtime-render-context";

const WORKSPACE_ID = "ws_alpha";
const SESSION_ID = "sess-001";

vi.mock("../../adapters/session-restart-api", () => ({ continueInterruptedSession: vi.fn() }));

afterEach(() => vi.clearAllMocks());

const INTERRUPTED_AT = "2026-07-07T18:21:00Z";

// The transcript renderer owns restart status visibility; internal checkpoints stay hidden.
describe("restart lifecycle events", () => {
  const interruption: AgentEventPayload = {
    type: "session.restart_interrupted",
    turn_id: "turn-1",
    text: "Text of the daemon.",
    raw: { interrupted_at: INTERRUPTED_AT },
  };

  function renderRestart(
    restart: SessionPayload["restart"],
    event: AgentEventPayload = interruption,
    questionTurnId?: string
  ) {
    const queryClient = new QueryClient();
    const reread = vi.spyOn(queryClient, "invalidateQueries");
    const tree = (current: SessionPayload["restart"]) => (
      <QueryClientProvider client={queryClient}>
        <SessionRuntimeRenderProvider
          sessionId={SESSION_ID}
          sessionProfileName="default"
          sessionQuestionTurnId={questionTurnId}
          sessionRestart={current}
          workspaceId={WORKSPACE_ID}
        >
          <EventRenderer data={event} />
        </SessionRuntimeRenderProvider>
      </QueryClientProvider>
    );
    const view = render(tree(restart));
    return {
      queryClient,
      reread,
      show: (next: SessionPayload["restart"]) => view.rerender(tree(next)),
    };
  }

  const interrupted = (reason: string, canContinue: boolean) => ({
    state: "interrupted",
    reason,
    can_continue: canContinue,
    interruption_id: "int-1",
    turn_id: "turn-1",
  });

  it.each([
    ["session.restart_interrupted", "Interrupted by CompozyOS restart."],
    ["session.restart_resumed", "Resumed after CompozyOS restart."],
    ["session.restart_skipped", "Automatic continuation paused. Review this session."],
  ])("renders %s as a status, without a failure alert", (type, text) => {
    renderWithContext({ type, text: "Text of the daemon." });
    expect(screen.getByRole("status")).toHaveTextContent(text);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("keeps the checkpoint of an attempt hidden", () => {
    renderWithContext({ type: "session.restart_attempt", text: "Attempt 1" });
    expect(screen.queryByTestId("session-restart")).not.toBeInTheDocument();
  });

  it("says why the turn waits, without Continue when the daemon does not permit it", () => {
    renderRestart(interrupted("directory_missing", false));
    const notice = screen.getByRole("region", { name: /^Interrupted by a restart on July 7 at / });
    expect(notice).toHaveTextContent("The project folder is missing.");
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  // A message closes the interruption, so the text must send the operator to the button.
  it.each<[string, Locale]>([
    ["continuation_failed", "en"],
    ["continuation_failed", "pt-BR"],
    ["reason_of_a_newer_daemon", "en"],
    ["reason_of_a_newer_daemon", "pt-BR"],
  ])("names its button for the reason %s in %s", (reason, locale) => {
    const previous = getLocalePreference();
    onTestFinished(() => act(() => setLocalePreference(previous)));
    act(() => setLocalePreference(locale));
    renderRestart(interrupted(reason, true));
    const label = screen.getByRole("button").textContent;
    expect(screen.getByText(new RegExp(` ${label} `, "u"))).toBeVisible();
  });

  it("names the missing folder with the home folder as ~", () => {
    const view = renderRestart(interrupted("directory_missing", false));
    view.queryClient.setQueryData(runtimeIdentityOptions().queryKey, {
      daemon: { user_home_dir: "/home/operator" },
    } as RuntimeIdentityPayload);
    view.show({
      ...interrupted("directory_missing", false),
      missing_path: "/home/operator/dev/billing",
    });
    expect(screen.getByTestId("session-restart")).toHaveTextContent(
      "The project folder ~/dev/billing is missing. Put it back, and you can continue here."
    );
  });

  // The daemon reports `continuing` while the question is open, and nothing runs before the answer.
  it("says that the question still waits, not that the agent is continuing", () => {
    renderRestart(
      { ...interrupted("", false), state: "continuing" },
      interruption,
      interruption.turn_id
    );
    expect(screen.getByRole("status")).toHaveTextContent(
      /^CompozyOS restarted on July 7 at .+\. The question still waits for you\.$/
    );
  });

  it("leaves a quiet line for a turn that is not the one that waits", () => {
    renderRestart({ ...interrupted("disabled", true), turn_id: "turn-9" });
    expect(screen.getByRole("status")).toHaveTextContent("Interrupted by a restart on July 7");
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("continues one time, stays busy until the reread ends, and keeps the focus in the row", async () => {
    let answer: () => void = () => undefined;
    vi.mocked(continueInterruptedSession).mockReturnValue(
      new Promise(resolve => {
        answer = () => resolve({ status: "continuing" });
      })
    );
    const user = userEvent.setup();
    const { reread, show } = renderRestart(interrupted("disabled", true));

    await user.click(screen.getByRole("button", { name: "Continue" }));
    const busy = await screen.findByRole("button", { name: "Continuing…" });
    await user.click(busy);
    expect(continueInterruptedSession).toHaveBeenCalledExactlyOnceWith(
      SESSION_ID,
      "int-1",
      "default",
      expect.anything()
    );
    answer();
    await waitFor(() => expect(reread).toHaveBeenCalled());

    show({ ...interrupted("disabled", false), state: "continuing" });
    expect(screen.getByRole("status")).toHaveTextContent("The agent is continuing.");
    expect(screen.getByTestId("session-restart")).toHaveFocus();
  });

  it.each([
    { answer: { status: "settled" } as const, message: null },
    {
      answer: { status: "refused", reason: "worktree_missing" } as const,
      message: "The worktree of this session is missing. Put it back, and you can continue here.",
    },
  ])("reads the session again after the answer $answer.status", async ({ answer, message }) => {
    const report = vi.spyOn(toast, "error");
    onTestFinished(() => report.mockRestore());
    vi.mocked(continueInterruptedSession).mockResolvedValue(answer);
    const { reread } = renderRestart(interrupted("disabled", true));

    await userEvent.setup().click(screen.getByRole("button", { name: "Continue" }));
    await waitFor(() => expect(reread).toHaveBeenCalled());
    if (message === null) expect(report).not.toHaveBeenCalled();
    else expect(report).toHaveBeenCalledExactlyOnceWith(message);
  });
});

function clarifyResolved(): AgentEventPayload {
  return {
    type: "clarify",
    session_id: SESSION_ID,
    turn_id: "clarify:req-1",
    raw: {
      status: "resolved",
      request: {
        request_id: "req-1",
        workspace_id: WORKSPACE_ID,
        session_id: SESSION_ID,
        agent_name: "mock",
        question: "Which path?",
        choices: ["Fast", "Safe"],
        asked_at: "2026-07-16T00:00:00Z",
        deadline: "2026-07-16T00:05:00Z",
      },
      answer: { choice: 0, text: "", fallback: false },
      at: "2026-07-16T00:00:10Z",
    },
  };
}

const runtimeEvent: AgentEventPayload = {
  type: "runtime_progress",
  text: "Still working",
  runtime: { turn_id: "turn-1", elapsed_ms: 1_000, elapsed_seconds: 1 },
};

// The renderer only reads `data`; the assistant-ui prop bag is otherwise irrelevant here.
function EventRenderer({ data }: { data: AgentEventPayload }) {
  return (
    <CompozyEventDataRenderer
      {...({ data } as unknown as ComponentProps<typeof CompozyEventDataRenderer>)}
    />
  );
}

function renderWithContext(
  data: AgentEventPayload,
  expiredInteractions?: ReadonlyMap<string, SessionInteractionRecord>
) {
  render(
    <SessionRuntimeRenderProvider
      expiredInteractions={
        expiredInteractions
          ? expiredInteractionsByRequest([...expiredInteractions.values()])
          : undefined
      }
      sessionId={SESSION_ID}
      workspaceId={WORKSPACE_ID}
    >
      <EventRenderer data={data} />
    </SessionRuntimeRenderProvider>
  );
}

function PermissionRenderer({ data }: { data: CompozyPermissionData }) {
  return (
    <CompozyPermissionDataRenderer
      {...({ data } as unknown as ComponentProps<typeof CompozyPermissionDataRenderer>)}
    />
  );
}

function renderPermissionWithContext(
  data: CompozyPermissionData,
  expiredInteractions?: ReadonlyMap<string, SessionInteractionRecord>
) {
  render(
    <SessionRuntimeRenderProvider
      expiredInteractions={
        expiredInteractions
          ? expiredInteractionsByRequest([...expiredInteractions.values()])
          : undefined
      }
      sessionId={SESSION_ID}
      workspaceId={WORKSPACE_ID}
    >
      <PermissionRenderer data={data} />
    </SessionRuntimeRenderProvider>
  );
}

function clarifyPending(): AgentEventPayload {
  const resolved = clarifyResolved();
  const raw = resolved.raw as Record<string, unknown>;
  return { ...resolved, raw: { ...raw, status: "pending", answer: null } };
}

function restartExpired(
  overrides: Partial<SessionInteractionRecord> = {}
): SessionInteractionRecord {
  return {
    session_id: "sess-1",
    interaction_id: "int-1",
    kind: "permission",
    provider_request_id: "req-1",
    turn_id: "turn-001",
    status: "canceled",
    created_at: "2026-09-05T10:00:00Z",
    resolved_at: "2026-09-05T10:02:00Z",
    resolution: "failed-by-restart",
    resolved_by: "system",
    ...overrides,
  };
}

const pendingTerminalPermission: CompozyPermissionData = {
  type: "permission",
  session_id: SESSION_ID,
  turn_id: "turn-001",
  request_id: "req-1",
  title: "compozy__terminal_exec",
  timestamp: "2026-09-05T10:00:00Z",
  raw: {
    tool_id: "compozy__terminal_exec",
    tool_input: { command: "bun", args: ["test"], cwd: "~/dev/atlas-api", risk: "ordinary" },
  },
};

describe("CompozyEventDataRenderer", () => {
  it("Should route a clarify event to the clarification UI", () => {
    renderWithContext(clarifyResolved());

    expect(screen.getByTestId("clarification-receipt")).toHaveAttribute("data-status", "resolved");
    expect(screen.queryByTestId("runtime-activity-notice")).not.toBeInTheDocument();
  });

  it("Should keep ordinary runtime events on the activity-notice renderer", () => {
    renderWithContext(runtimeEvent);

    expect(screen.getByTestId("runtime-activity-notice")).toHaveTextContent("Still working");
    expect(screen.queryByTestId("clarification-receipt")).not.toBeInTheDocument();
  });

  it("Should render ordinary events without a render-context provider", () => {
    render(<EventRenderer data={runtimeEvent} />);

    expect(screen.getByTestId("runtime-activity-notice")).toBeInTheDocument();
  });

  it("Should route a provider-diagnostic error event to the provider notice", () => {
    renderWithContext({
      type: "error",
      session_id: SESSION_ID,
      turn_id: "turn-auth",
      error: "provider authentication required",
      failure: { kind: "prompt_failure", summary: "provider authentication required" },
      provider_error: {
        code: "provider_auth_required",
        provider: "claude-code",
        next_action: "login",
        guidance: "run provider auth login for this provider",
        occurrence_count: 2,
        first_seen_at: "2026-09-05T14:02:00Z",
        last_seen_at: "2026-09-05T14:05:00Z",
      },
    });

    const notice = screen.getByTestId("session-error-notice");
    expect(notice).toHaveAttribute("data-provider-error", "provider_auth_required");
    expect(screen.getByTestId("provider-error-subject")).toHaveTextContent(
      "claude-code needs sign-in"
    );
    expect(screen.getByTestId("provider-error-occurrence")).toHaveTextContent(/^2 times since/);
    expect(screen.queryByTestId("clarification-receipt")).not.toBeInTheDocument();
  });

  it("Should keep command-style events off any terminal rendering path", () => {
    renderWithContext({
      type: "terminal_output",
      session_id: SESSION_ID,
      turn_id: "turn-legacy",
      title: "bun test",
      text: "$ bun test\n12 tests passed\n",
    });

    expect(screen.queryByText("reported by agent")).not.toBeInTheDocument();
    expect(screen.queryByRole("log")).not.toBeInTheDocument();
  });

  it("Should render a pending clarify ask the daemon expired at a restart as a receipt", () => {
    renderWithContext(
      clarifyPending(),
      new Map([["req-1", restartExpired({ kind: "clarify", turn_id: "clarify:req-1" })]])
    );

    const receipt = screen.getByTestId("clarification-receipt");
    expect(receipt).toHaveAttribute("data-status", "canceled");
    expect(receipt).toHaveAttribute("data-cause", "restart");
    expect(receipt).toHaveTextContent(
      "Question not answered — CompozyOS restarted before you answered · Which path?"
    );
  });

  it("Should keep a pending clarify ask silent while nothing expired it", () => {
    const { container } = render(
      <SessionRuntimeRenderProvider sessionId={SESSION_ID} workspaceId={WORKSPACE_ID}>
        <EventRenderer data={clarifyPending()} />
      </SessionRuntimeRenderProvider>
    );

    expect(container).toBeEmptyDOMElement();
  });

  it("Should not read a plain canceled clarify row as a restart expiry", () => {
    const { container } = render(
      <SessionRuntimeRenderProvider
        expiredInteractions={
          new Map([["req-1", restartExpired({ kind: "clarify", resolution: "", resolved_by: "" })]])
        }
        sessionId={SESSION_ID}
        workspaceId={WORKSPACE_ID}
      >
        <EventRenderer data={clarifyPending()} />
      </SessionRuntimeRenderProvider>
    );

    expect(container).toBeEmptyDOMElement();
  });
});

describe("CompozyPermissionDataRenderer", () => {
  it.each([
    "canceled_by_restart",
    // Records of earlier versions keep this value.
    "failed-by-restart",
  ])("Should say that the restart closed the ask for the resolution %s", resolution => {
    renderPermissionWithContext(
      pendingTerminalPermission,
      new Map([["req-1", restartExpired({ resolution })]])
    );

    const receipt = screen.getByTestId("permission-expired-receipt");
    expect(receipt).toHaveAttribute("data-tone", "neutral");
    expect(receipt).toHaveAttribute("data-cause", "restart");
    expect(receipt).toHaveAttribute("data-resolution", resolution);
    expect(receipt).toHaveAttribute("data-resolved-by", "system");
    expect(receipt).toHaveTextContent(
      "Not decided · CompozyOS restarted before you answered — bun test did not run · asked"
    );
    expect(receipt.querySelector("time")).toHaveAttribute("dateTime", "2026-09-05T10:00:00Z");
    expect(screen.queryByTestId("permission-waiting-line")).not.toBeInTheDocument();
  });

  it.each([{ turn_id: "later-turn" }, { timestamp: "2026-09-05T10:00:01Z" }])(
    "Should keep a reused request occurrence waiting for %j",
    changes => {
      renderPermissionWithContext(
        { ...pendingTerminalPermission, ...changes },
        new Map([["req-1", restartExpired({ status: "timed_out", resolution: "expired" })]])
      );
      expect(screen.queryByTestId("permission-expired-receipt")).not.toBeInTheDocument();
      expect(screen.getByTestId("permission-waiting-line")).toBeInTheDocument();
    }
  );

  it.each([
    ["system", "canceled"],
    ["timeout", "expired"],
    ["provider", "expired"],
  ])(
    "Should settle a delivered canceled event from %s without its original timestamp",
    (actor, cause) => {
      renderPermissionWithContext(
        {
          ...pendingTerminalPermission,
          decision: "canceled",
          resolved_by: actor,
          timestamp: "2026-09-05T10:02:00Z",
        },
        new Map([["req-1", restartExpired()]])
      );
      const receipt = screen.getByTestId("permission-expired-receipt");
      expect(receipt).toHaveAttribute("data-cause", cause);
      expect(receipt.querySelector("time")).not.toBeInTheDocument();
      expect(screen.queryByTestId("permission-waiting-line")).not.toBeInTheDocument();
      expect(screen.queryByTestId("permission-allowed-receipt")).not.toBeInTheDocument();
    }
  );

  it("Should replace a pending transcript ask with a durable timeout receipt", () => {
    renderPermissionWithContext(
      pendingTerminalPermission,
      new Map([["req-1", restartExpired({ status: "timed_out", resolution: "expired" })]])
    );
    const receipt = screen.getByTestId("permission-expired-receipt");
    expect(receipt).toHaveAttribute("data-cause", "expired");
    expect(receipt).toHaveTextContent("Not decided · the request expired before you answered");
    expect(screen.queryByTestId("permission-waiting-line")).not.toBeInTheDocument();
  });

  it("Should read a canceled row without the restart resolution as a plain cancellation", () => {
    renderPermissionWithContext(
      pendingTerminalPermission,
      new Map([
        ["req-1", restartExpired({ resolution: "operator-cleared", resolved_by: "operator" })],
      ])
    );

    const receipt = screen.getByTestId("permission-expired-receipt");
    expect(receipt).toHaveAttribute("data-tone", "neutral");
    expect(receipt).toHaveAttribute("data-cause", "canceled");
    expect(receipt).toHaveAttribute("data-resolution", "operator-cleared");
    expect(receipt).toHaveTextContent(
      "Not decided · the request was canceled before you answered — bun test did not run"
    );
    expect(receipt).not.toHaveTextContent("restarted");
    expect(screen.queryByTestId("permission-waiting-line")).not.toBeInTheDocument();
  });

  it("Should keep the waiting line while the ask is still open", () => {
    renderPermissionWithContext(pendingTerminalPermission, new Map());

    expect(screen.getByTestId("permission-waiting-line")).toBeInTheDocument();
    expect(screen.queryByTestId("permission-expired-receipt")).not.toBeInTheDocument();
  });

  it("Should name the tool and subject for an expired generic ask", () => {
    renderPermissionWithContext(
      {
        ...pendingTerminalPermission,
        title: "Bash",
        resource: "rm -rf /tmp/test",
        raw: { tool_input: { command: "rm -rf /tmp/test" } },
      },
      new Map([["req-1", restartExpired()]])
    );

    expect(screen.getByTestId("permission-expired-receipt")).toHaveTextContent(
      "Not decided · CompozyOS restarted before you answered · Bash — rm -rf /tmp/test"
    );
  });

  it("Should let a recorded decision win over a stale expiry row", () => {
    renderPermissionWithContext(
      { ...pendingTerminalPermission, decision: "allow-once" },
      new Map([["req-1", restartExpired()]])
    );

    expect(screen.getByTestId("permission-allowed-receipt")).toBeInTheDocument();
    expect(screen.queryByTestId("permission-expired-receipt")).not.toBeInTheDocument();
  });
});
