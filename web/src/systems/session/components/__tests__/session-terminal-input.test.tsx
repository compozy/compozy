// Suite: terminal requests in the conversation
// Invariant: a prompt of the session or of its subagent is answered from the conversation. The
// typed answer reaches the daemon and nothing else keeps it, a request that ends elsewhere is
// calm, and the caret moves into a card only when the person types nowhere else or jumps to it.
// Owning layer: the session card and its hook. The shared field is owned by the terminal suite.
import { createAtom } from "@xstate/store";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { OsShellContext, type OsShellHandle } from "@/systems/os";
import { setProfileView } from "@/systems/profiles";
import {
  AGENT_SUDO_TERMINAL,
  DETECTED_PASSWORD_REQUEST,
  PASSWORD_REQUEST,
  TERMINAL_FIXTURE_PROFILE,
  TERMINAL_FIXTURE_SESSION,
  TERMINAL_FIXTURE_WORKSPACE,
} from "@/systems/terminal/mocks/terminal-fixtures";
import type {
  TerminalInputRequest,
  TerminalInputRequestProjection,
  TerminalResolvedInputRequest,
} from "@/systems/terminal/types";

import { primarySessionFixture } from "../../mocks/fixtures";
import {
  SESSION_TERMINAL_INPUT_STATES,
  TERMINAL_INPUT_NOW,
} from "../../mocks/session-terminal-input-fixtures";
import {
  requestSessionTerminalInputFocus,
  sessionTerminalInputFocusStore,
} from "../../lib/session-terminal-input-focus";
import { SessionTerminalInputDock } from "../session-terminal-input-dock";
import { SessionTerminalInputList } from "../session-terminal-input-list";

vi.mock("@/systems/terminal/adapters/terminal-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/terminal/adapters/terminal-api")>()),
  fetchTerminals: vi.fn(),
  fetchTerminalInputRequestProjection: vi.fn(),
  answerTerminalInputRequest: vi.fn(),
  rejectTerminalInputRequest: vi.fn(),
}));

import {
  answerTerminalInputRequest,
  fetchTerminalInputRequestProjection,
  fetchTerminals,
  rejectTerminalInputRequest,
  TerminalApiError,
} from "@/systems/terminal/adapters/terminal-api";

const SECRET = "hunter2hunter2";
const session = {
  ...primarySessionFixture,
  id: TERMINAL_FIXTURE_SESSION,
  workspace_id: TERMINAL_FIXTURE_WORKSPACE,
  profile_name: TERMINAL_FIXTURE_PROFILE,
};
const RETRY_REQUEST: TerminalInputRequest = {
  ...DETECTED_PASSWORD_REQUEST,
  id: "req-retry",
  prompt_excerpt: "Sorry, try again.",
  requested_at: "2026-08-25T12:47:40Z",
};

function daemonHolds(
  pending: TerminalInputRequest[],
  resolved: TerminalResolvedInputRequest[] = []
) {
  const projection: TerminalInputRequestProjection = { pending, resolved };
  vi.mocked(fetchTerminalInputRequestProjection).mockResolvedValue(projection);
}

function answeredElsewhere(request: TerminalInputRequest): TerminalResolvedInputRequest {
  return {
    id: request.id,
    terminal_id: request.terminal_id,
    profile_id: request.profile_id,
    profile_name: request.profile_name,
    requester: request.requester,
    outcome: "answered",
    resolved_by: { kind: "human", id: "marina" },
    redacted: true,
    length: 8,
    requested_at: request.requested_at,
    resolved_at: "2026-08-25T12:48:00Z",
  };
}

function renderConversation({
  draft = "",
  focused = true,
}: { draft?: string; focused?: boolean } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const userOpen = vi.fn().mockResolvedValue("terminal-window");
  const shell = {
    projection: createAtom({ windows: {}, activeDesktopId: "desk" }),
    coordinator: { userOpen },
  } as unknown as OsShellHandle;
  render(
    <QueryClientProvider client={client}>
      <OsShellContext value={shell}>
        <div data-slot="os-window-surface" {...(focused ? { "data-focused": "" } : {})}>
          <SessionTerminalInputDock computerId="local" enabled session={session} />
          <input aria-label="Find" />
          <div data-focus-target="session-composer" data-testid="composer" tabIndex={0}>
            {draft}
          </div>
        </div>
      </OsShellContext>
    </QueryClientProvider>
  );
  const changed = () => act(() => client.invalidateQueries());
  return { changed, client, user: userEvent.setup(), userOpen };
}

const fieldOf = (request: TerminalInputRequest) =>
  screen.findByTestId(`terminal-input-request-field-${request.id}`);

beforeEach(() => {
  vi.clearAllMocks();
  const waiting = sessionTerminalInputFocusStore.getSnapshot().context.request;
  if (waiting) sessionTerminalInputFocusStore.trigger.settled({ key: waiting.key });
  vi.mocked(fetchTerminals).mockResolvedValue([AGENT_SUDO_TERMINAL]);
  daemonHolds([DETECTED_PASSWORD_REQUEST]);
});

describe("SessionTerminalInputDock", () => {
  it("Should answer a subagent's prompt, confirm it, and keep the answer nowhere", async () => {
    vi.mocked(answerTerminalInputRequest).mockImplementation(async () => {
      daemonHolds([]);
      return { delivered_bytes: SECRET.length, redacted: true };
    });
    const { client, user } = renderConversation();

    const card = await screen.findByRole("region", { name: "sudo needs your password" });
    expect(card).toHaveTextContent(DETECTED_PASSWORD_REQUEST.prompt_excerpt);
    const field = await fieldOf(DETECTED_PASSWORD_REQUEST);
    await user.type(field, `${SECRET}{Enter}`);

    expect(vi.mocked(answerTerminalInputRequest).mock.calls[0]?.slice(0, 5)).toEqual([
      TERMINAL_FIXTURE_WORKSPACE,
      AGENT_SUDO_TERMINAL.id,
      DETECTED_PASSWORD_REQUEST.id,
      SECRET,
      { profile: TERMINAL_FIXTURE_PROFILE },
    ]);
    const note = await screen.findByTestId(
      `session-terminal-input-note-${DETECTED_PASSWORD_REQUEST.id}`
    );
    expect(note).toHaveTextContent("Password sent");
    expect(field).toHaveValue("");
    expect(document.documentElement.innerHTML).not.toContain(SECRET);
    const cached = [...client.getQueryCache().getAll(), ...client.getMutationCache().getAll()].map(
      entry => entry.state
    );
    expect(JSON.stringify(cached)).not.toContain(SECRET);
  });

  it("Should only show the prompt in All profiles, which does not write", async () => {
    setProfileView({ kind: "aggregate" });
    onTestFinished(() => setProfileView({ kind: "profile", profile: TERMINAL_FIXTURE_PROFILE }));
    renderConversation();

    expect(
      await screen.findByText("You can view this terminal, but you cannot answer it from here.")
    ).toBeInTheDocument();
    expect(
      screen.queryByTestId(`terminal-input-request-field-${DETECTED_PASSWORD_REQUEST.id}`)
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Stop command" })).not.toBeInTheDocument();
  });

  it("Should ask again with the new prompt after a wrong password", async () => {
    vi.mocked(answerTerminalInputRequest).mockImplementation(async () => {
      daemonHolds([RETRY_REQUEST]);
      return { delivered_bytes: SECRET.length, redacted: true };
    });
    const { user } = renderConversation();
    await user.type(await fieldOf(DETECTED_PASSWORD_REQUEST), `${SECRET}{Enter}`);

    const retry = await fieldOf(RETRY_REQUEST);
    expect(screen.getByText("Sorry, try again.")).toBeVisible();
    await waitFor(() => expect(retry).toHaveFocus());
    expect(retry).toHaveValue("");
  });

  it("Should give the field back when the answer does not reach the terminal", async () => {
    vi.mocked(answerTerminalInputRequest).mockRejectedValue(new Error("offline"));
    const { user } = renderConversation();
    await user.type(await fieldOf(DETECTED_PASSWORD_REQUEST), `${SECRET}{Enter}`);

    await waitFor(() => expect(screen.getByRole("button", { name: /^Send/u })).toBeEnabled());
    expect(await fieldOf(DETECTED_PASSWORD_REQUEST)).toHaveValue("");
  });

  it("Should stay calm when another client answers first", async () => {
    vi.mocked(answerTerminalInputRequest).mockRejectedValue(
      new TerminalApiError("already answered", 409, "input_request_already_answered")
    );
    const { user } = renderConversation();
    await user.type(await fieldOf(DETECTED_PASSWORD_REQUEST), `${SECRET}{Enter}`);

    expect(
      await screen.findByTestId(`session-terminal-input-note-${DETECTED_PASSWORD_REQUEST.id}`)
    ).toHaveTextContent("Already answered");
  });

  it("Should say how a request ended while it was on screen", async () => {
    const { changed } = renderConversation();
    await fieldOf(DETECTED_PASSWORD_REQUEST);
    daemonHolds([], [answeredElsewhere(DETECTED_PASSWORD_REQUEST)]);
    await changed();

    expect(
      await screen.findByTestId(`session-terminal-input-note-${DETECTED_PASSWORD_REQUEST.id}`)
    ).toHaveTextContent("Already answered");
  });

  it("Should stop the command of a detected prompt, and open its terminal", async () => {
    vi.mocked(rejectTerminalInputRequest).mockImplementation(async () => {
      daemonHolds([]);
      return { outcome: "rejected" };
    });
    const { user, userOpen } = renderConversation();
    await user.click(await screen.findByRole("button", { name: "Open terminal" }));
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledWith(
        expect.objectContaining({ app: "terminal", instanceKey: AGENT_SUDO_TERMINAL.id })
      )
    );

    await user.click(screen.getByRole("button", { name: "Stop command" }));
    expect(
      await screen.findByTestId(`session-terminal-input-note-${DETECTED_PASSWORD_REQUEST.id}`)
    ).toHaveTextContent("Command stopped");
  });
});

describe("the caret of a terminal request", () => {
  async function arrive(options: { draft?: string; focused?: boolean; caretIn?: string }) {
    daemonHolds([]);
    const view = renderConversation(options);
    // The empty read must end first: a query that has no data yet joins the read in progress.
    await waitFor(() => {
      expect(fetchTerminalInputRequestProjection).toHaveBeenCalled();
      expect(fetchTerminals).toHaveBeenCalled();
      expect(view.client.isFetching()).toBe(0);
    });
    if (options.caretIn) {
      act(() =>
        (options.caretIn === "composer"
          ? screen.getByTestId("composer")
          : screen.getByLabelText("Find")
        ).focus()
      );
    }
    daemonHolds([DETECTED_PASSWORD_REQUEST]);
    await view.changed();
    return fieldOf(DETECTED_PASSWORD_REQUEST);
  }

  it.each([
    ["nothing has the caret", {}],
    ["the caret rests in the empty composer", { caretIn: "composer" }],
  ])("Should move to a new card when %s", async (_case, options) => {
    const field = await arrive(options);
    await waitFor(() => expect(field).toHaveFocus());
  });

  it.each([
    ["the composer holds text", { draft: "half a sentence", caretIn: "composer" }],
    ["another field has the caret", { caretIn: "find" }],
    ["another window is the focused one", { focused: false }],
  ])("Should stay where it is when %s", async (_case, options) => {
    expect(await arrive(options)).not.toHaveFocus();
  });

  it("Should land on the card of a jump that came before the card", async () => {
    requestSessionTerminalInputFocus(TERMINAL_FIXTURE_SESSION, DETECTED_PASSWORD_REQUEST.id);
    const field = await arrive({ draft: "half a sentence", caretIn: "composer" });
    await waitFor(() => expect(field).toHaveFocus());
  });

  it("Should wait for the bell to close, so that the bell does not take the caret back", async () => {
    const field = await arrive({ focused: true, caretIn: "find" });
    const bell = document.createElement("div");
    bell.setAttribute("role", "dialog");
    const row = bell.appendChild(document.createElement("button"));
    document.body.append(bell);
    onTestFinished(() => bell.remove());
    act(() => row.focus());

    act(() => requestSessionTerminalInputFocus(TERMINAL_FIXTURE_SESSION));
    expect(field).not.toHaveFocus();

    act(() => bell.remove());
    await waitFor(() => expect(field).toHaveFocus());
  });

  it("Should drop a jump when the person types before the card comes", async () => {
    requestSessionTerminalInputFocus(TERMINAL_FIXTURE_SESSION, DETECTED_PASSWORD_REQUEST.id);
    await userEvent.keyboard("a");
    expect(await arrive({ draft: "half a sentence", caretIn: "composer" })).not.toHaveFocus();
  });
});

describe("SessionTerminalInputList", () => {
  function renderMany(count = SESSION_TERMINAL_INPUT_STATES.many.length) {
    const list = (shown: number) => (
      <SessionTerminalInputList
        canAnswer
        items={SESSION_TERMINAL_INPUT_STATES.many.slice(0, shown)}
        now={TERMINAL_INPUT_NOW}
        onAnswer={vi.fn()}
        onLeave={vi.fn()}
        onRefuse={vi.fn()}
        sessionId={TERMINAL_FIXTURE_SESSION}
      />
    );
    const { rerender } = render(list(count));
    return { show: (shown: number) => rerender(list(shown)) };
  }

  it("Should keep the card that a person types in when a third request comes", async () => {
    const { show } = renderMany(2);
    const field = screen.getAllByTestId(/^terminal-input-request-field-/)[1]!;
    await userEvent.type(field, "half");
    show(3);
    expect(field).toHaveFocus();
    expect(field).toHaveValue("half");
    expect(screen.getAllByRole("region")).toHaveLength(3);
  });

  it("Should fold three requests behind the first one", async () => {
    renderMany();
    expect(screen.getAllByRole("region")).toHaveLength(1);
    await userEvent.click(screen.getByRole("button", { name: "2 more" }));
    expect(screen.getAllByRole("region")).toHaveLength(3);
  });

  it("Should unfold for a jump to a folded request", async () => {
    renderMany();
    const target = PASSWORD_REQUEST;
    act(() => requestSessionTerminalInputFocus(TERMINAL_FIXTURE_SESSION, target.id));
    const card = await screen.findByTestId(`session-terminal-input-${target.id}`);
    await waitFor(() =>
      expect(within(card).getByTestId(`terminal-input-request-field-${target.id}`)).toHaveFocus()
    );
  });

  it("Should show the question without a field when this client cannot answer", () => {
    render(
      <SessionTerminalInputList
        canAnswer={false}
        items={SESSION_TERMINAL_INPUT_STATES.password}
        now={TERMINAL_INPUT_NOW}
        onAnswer={vi.fn()}
        onLeave={vi.fn()}
        onRefuse={vi.fn()}
        sessionId={TERMINAL_FIXTURE_SESSION}
      />
    );
    expect(screen.getByRole("region", { name: "sudo needs your password" })).toBeVisible();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Stop command" })).not.toBeInTheDocument();
  });

  it("Should let the last line of a request leave after two seconds", () => {
    vi.useFakeTimers();
    try {
      const onLeave = vi.fn();
      render(
        <SessionTerminalInputList
          canAnswer
          items={SESSION_TERMINAL_INPUT_STATES.sent}
          onAnswer={vi.fn()}
          onLeave={onLeave}
          onRefuse={vi.fn()}
          sessionId={TERMINAL_FIXTURE_SESSION}
        />
      );
      act(() => {
        vi.advanceTimersByTime(1_999);
      });
      expect(onLeave).not.toHaveBeenCalled();
      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(onLeave).toHaveBeenCalledOnce();
    } finally {
      vi.useRealTimers();
    }
  });
});
