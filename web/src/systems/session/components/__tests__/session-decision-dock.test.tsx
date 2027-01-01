import { deriveDecidedPermissionRequestIds, derivePendingPermissions } from "@compozy/client-core";
import { expiredInteractionsByRequest } from "../../lib/session-pending-interactions";
import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ThreadMessage } from "@assistant-ui/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => ({
  toast: { error: vi.fn() },
}));

vi.mock("../../adapters/session-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-api")>()),
  approveSession: vi.fn(),
}));

vi.mock("../../adapters/session-clarification-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-clarification-api")>()),
  fetchSessionClarifications: vi.fn(),
  answerSessionClarification: vi.fn(),
}));

import { approveSession, SessionApiError } from "../../adapters/session-api";
import {
  answerSessionClarification,
  fetchSessionClarifications,
} from "../../adapters/session-clarification-api";
import { usePermissionDock } from "../../hooks/use-permission-dock";
import { sessionQuestionnaireStore } from "../../stores/session-questionnaire-store";
import { sessionDetailOptions } from "../../lib/query-options";
import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { SessionTranscriptThreadProvider } from "../../lib/session-transcript-thread-context";
import type {
  ClarificationPending,
  SessionInteractionRecord,
  SessionPendingInteraction,
} from "../../types";
import * as heldApi from "../../adapters/held-actions-api";
import { primarySessionFixture } from "../../mocks/fixtures";
import { heldMail } from "../../mocks/held-actions";
import { SessionDecisionDock } from "../session-decision-dock";

const WORKSPACE_ID = "ws_alpha";
const SESSION_ID = "sess-001";

function permissionMessage(
  requestId: string,
  overrides: Record<string, unknown> = {}
): ThreadMessage {
  return {
    id: `message-${requestId}`,
    role: "assistant",
    content: [
      {
        type: "data-compozy-permission",
        data: {
          type: "permission",
          session_id: SESSION_ID,
          turn_id: "turn-001",
          request_id: requestId,
          timestamp: "2026-09-05T10:00:00Z",
          title: "Bash",
          action: "execute",
          resource: "rm -rf /tmp/test",
          raw: { tool_input: { command: "rm -rf /tmp/test" } },
          ...overrides,
        },
      },
    ],
  } as unknown as ThreadMessage;
}

function clarification(overrides: Partial<ClarificationPending> = {}): ClarificationPending {
  return {
    agent_name: "frontend-qa",
    session_id: SESSION_ID,
    request_id: "clarify-1",
    question: "Where should the marker stories live?",
    choices: ["packages/ui (shared primitive)", "web/src/systems/session"],
    choices_only: true,
    multiple: false,
    truncated_choices: 0,
    asked_at: "2026-07-19T20:00:00Z",
    deadline: "2026-07-19T20:05:00Z",
    ...overrides,
  };
}

/** The stored record of a question whose turn a restart ended. */
function earlierQuestion(
  overrides: Partial<SessionPendingInteraction> = {}
): SessionPendingInteraction {
  return {
    session_id: SESSION_ID,
    interaction_id: "int-1",
    kind: "clarify",
    provider_request_id: "clarify-1",
    title: "Which currency does the refund use?",
    choices: ["BRL, like the order", "USD, like the account"],
    status: "orphaned",
    created_at: "2026-07-19T20:00:00Z",
    ...overrides,
  };
}

interface RenderDockOptions {
  /** The `pending_interactions` of the session that the window already loaded. */
  interactions?: SessionPendingInteraction[];
  messages?: readonly ThreadMessage[];
  liveMessages?: readonly ThreadMessage[];
  clarifications?: ClarificationPending[];
  clarificationError?: Error;
  enabled?: boolean;
  expiredInteractions?: ReadonlyMap<string, SessionInteractionRecord>;
  workspaceId?: string;
}

function renderDock({
  interactions,
  messages = [] as readonly ThreadMessage[],
  liveMessages,
  clarifications = [] as ClarificationPending[],
  clarificationError,
  enabled = true,
  expiredInteractions,
  workspaceId = WORKSPACE_ID,
}: RenderDockOptions = {}) {
  if (clarificationError) {
    vi.mocked(fetchSessionClarifications).mockRejectedValue(clarificationError);
  } else {
    vi.mocked(fetchSessionClarifications).mockResolvedValue(clarifications);
  }
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  if (interactions) {
    queryClient.setQueryData(sessionDetailOptions(workspaceId, SESSION_ID).queryKey, {
      ...primarySessionFixture,
      id: SESSION_ID,
      pending_interactions: interactions,
    });
  }
  const dock = (
    <SessionTranscriptThreadProvider
      liveMessages={liveMessages}
      messages={messages}
      status="success"
      error={null}
      retry={vi.fn()}
    >
      <SessionDecisionDock enabled={enabled} sessionId={SESSION_ID} workspaceId={workspaceId} />
    </SessionTranscriptThreadProvider>
  );
  return render(
    <QueryClientProvider client={queryClient}>
      {expiredInteractions ? (
        <SessionRuntimeRenderProvider
          expiredInteractions={expiredInteractions}
          sessionId={SESSION_ID}
          workspaceId={workspaceId}
        >
          {dock}
        </SessionRuntimeRenderProvider>
      ) : (
        dock
      )}
    </QueryClientProvider>
  );
}

describe("SessionDecisionDock", () => {
  // Invariant: latest permission facts follow transcript order and immutable
  // replacement, and disappear when their message leaves the current thread.
  // Owning layer: permission derivation; canonical suite: this dock suite.
  it("Should reconcile replaced and reordered permission messages without retaining removed asks", () => {
    const pending = permissionMessage("req-1");
    const decided = permissionMessage("req-1", { decision: "allow-once" });
    const other = permissionMessage("req-2");
    expect(derivePendingPermissions([pending, other]).map(item => item.requestId)).toEqual([
      "req-1",
      "req-2",
    ]);
    expect(derivePendingPermissions([decided, other]).map(item => item.requestId)).toEqual([
      "req-2",
    ]);
    expect([...deriveDecidedPermissionRequestIds([pending, decided])]).toEqual(["req-1"]);
    expect(derivePendingPermissions([decided, pending]).map(item => item.requestId)).toEqual([
      "req-1",
    ]);
    expect(derivePendingPermissions([])).toEqual([]);
    expect(deriveDecidedPermissionRequestIds([other]).size).toBe(0);
  });

  beforeEach(() => {
    // Clear call HISTORY too — module-mock vi.fn instances keep their recorded
    // calls across tests otherwise, chaining one test's calls into the next.
    vi.clearAllMocks();
    // Settled requests live in a module store; a sent answer must not leak into the next case.
    sessionQuestionnaireStore.trigger.reset();
    vi.mocked(approveSession).mockResolvedValue(undefined);
    vi.mocked(answerSessionClarification).mockResolvedValue(
      {} as Awaited<ReturnType<typeof answerSessionClarification>>
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should preserve the held draft when a live permission takes priority", async () => {
    vi.mocked(fetchSessionClarifications).mockResolvedValue([]);
    vi.spyOn(heldApi, "fetchHeldActions").mockResolvedValue({
      approvals: [{ ...heldMail, session_id: SESSION_ID }],
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const dock = (messages: readonly ThreadMessage[]) => (
      <QueryClientProvider client={client}>
        <input aria-label="Composer" />
        <SessionRuntimeRenderProvider
          sessionProfileName="work"
          sessionId={SESSION_ID}
          workspaceId={WORKSPACE_ID}
        >
          <SessionTranscriptThreadProvider
            messages={messages}
            status="success"
            error={null}
            retry={vi.fn()}
          >
            <SessionDecisionDock sessionId={SESSION_ID} workspaceId={WORKSPACE_ID} />
          </SessionTranscriptThreadProvider>
        </SessionRuntimeRenderProvider>
      </QueryClientProvider>
    );
    const { rerender } = render(dock([]));
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    const recipient = screen.getByRole("textbox", { name: "To" });
    expect(recipient).toHaveFocus();
    fireEvent.change(recipient, {
      target: { value: "draft@example.org" },
    });
    rerender(dock([permissionMessage("live")]));
    expect(screen.getByTestId("permission-dock-title")).toBeVisible();
    expect(screen.queryByRole("textbox", { name: "To" })).toBeNull();
    expect(fireEvent.keyDown(document.body, { key: "1" })).toBe(true);
    expect(fireEvent.keyDown(document.body, { key: "2" })).toBe(true);
    await Promise.resolve();
    expect(approveSession).not.toHaveBeenCalled();
    const composer = screen.getByRole("textbox", { name: "Composer" });
    composer.focus();
    rerender(dock([]));
    expect(await screen.findByRole("textbox", { name: "To" })).toHaveValue("draft@example.org");
    expect(composer).toHaveFocus();

    act(() => recipient.focus());
    rerender(dock([permissionMessage("another")]));
    act(() => screen.getByTestId("permission-allow-once").focus());
    fireEvent.keyDown(document.body, { key: "1" });
    await waitFor(() =>
      expect(approveSession).toHaveBeenCalledWith(WORKSPACE_ID, SESSION_ID, {
        request_id: "another",
        turn_id: "turn-001",
        decision: "allow-once",
      })
    );
  });

  it("Should render nothing when no decision is pending", async () => {
    const { container } = renderDock();
    await waitFor(() => expect(fetchSessionClarifications).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });

  it("Should dock a terminal ask with the exact command and where it would run", () => {
    const message = permissionMessage("req-terminal", {
      title: "compozy__terminal_exec",
      action: "execute",
      resource: "bun add @xterm/xterm",
      raw: {
        tool_id: "compozy__terminal_exec",
        tool_input: {
          command: "bun",
          args: ["add", "@xterm/xterm"],
          cwd: "~/dev/atlas-api",
          risk: "ordinary",
        },
      },
    });
    expect(derivePendingPermissions([message])[0]?.toolInput.risk).toBe("ordinary");

    renderDock({
      messages: [message],
    });

    expect(screen.getByTestId("terminal-approval-command")).toHaveTextContent(
      "bun add @xterm/xterm"
    );
    // Terminal asks read in the plain register: the raw tool title never leads.
    expect(screen.getByTestId("permission-dock-title")).toHaveTextContent("The agent wants to run");
    expect(screen.getByText("~/dev/atlas-api")).toBeInTheDocument();
    // The terminal detail replaces the generic subject line rather than sitting
    // beside it — one statement of what would run, not two.
    expect(screen.queryByTestId("permission-dock-subject")).not.toBeInTheDocument();
    expect(screen.getByTestId("permission-allow-once")).toBeInTheDocument();
    expect(screen.getByTestId("permission-allow-always")).toHaveTextContent(
      "Always allow this exact command"
    );
    expect(screen.getByTestId("permission-reject-once")).toHaveTextContent("Don't allow");
    // The exact command replaces the ACP action/resource paraphrase.
    expect(screen.queryByTestId("permission-dock-meta")).not.toBeInTheDocument();
  });

  it.each([
    ["a terminal command", "compozy__terminal_exec", { command: "make", args: ["deploy"] }],
    ["a command of another tool", "Bash", { command: "make deploy" }],
  ])("Should show the environment of %s and name what is protected", (_name, title, input) => {
    renderDock({
      messages: [
        permissionMessage("req-env", {
          title,
          resource: "make deploy",
          raw: {
            tool_input: {
              ...input,
              risk: "ordinary",
              env: { STAGE: "production", TOKEN: "[REDACTED]" },
            },
          },
        }),
      ],
    });

    const parameters = screen.getByTestId("approval-parameters");
    expect(parameters).toHaveTextContent(/env\.STAGE\s*production/);
    expect(parameters).toHaveTextContent(/env\.TOKEN\s*protected/);
    expect(parameters).not.toHaveTextContent("REDACTED");
    expect(screen.getByTestId("permission-allow-once")).toBeInTheDocument();
  });

  it("Should offer no remembered decision for the fixed irreversible set", () => {
    renderDock({
      messages: [
        permissionMessage("req-destructive", {
          title: "compozy__terminal_exec",
          raw: {
            tool_input: {
              command: "rm -rf /var/lib/atlas/journal-backups",
              cwd: "~/dev/atlas-api",
              risk: "irreversible",
            },
          },
        }),
      ],
    });

    expect(screen.getByTestId("terminal-approval-irreversible")).toHaveTextContent(
      "This can't be undone"
    );
    // Absent by design (US-022): two one-shot choices only. No remembered
    // allow or reject — buttons, split, or key 4.
    expect(screen.queryByTestId("permission-allow-always")).not.toBeInTheDocument();
    expect(screen.queryByTestId("permission-reject-always")).not.toBeInTheDocument();
    expect(screen.queryByTestId("permission-reject-menu-trigger")).not.toBeInTheDocument();
    expect(screen.getByTestId("permission-allow-once")).toBeInTheDocument();
    expect(screen.getByTestId("permission-reject-once")).toBeInTheDocument();
    expect(screen.queryByTestId("permission-dock-meta")).not.toBeInTheDocument();

    fireEvent.keyDown(document.body, { key: "2" });
    fireEvent.keyDown(document.body, { key: "4" });
    expect(approveSession).not.toHaveBeenCalled();
  });

  it("Should ask for the place and the action of a reach question in one prompt", async () => {
    renderDock({
      messages: [
        permissionMessage("req-reach", {
          title: "coder wants to work in @user",
          resource: "coder wants to work in @user",
          raw: {
            tool_id: "compozy__terminal_exec",
            options: ["allow-once", "allow-session", "reject-always"].map(decision => ({
              decision,
              option_id: decision,
            })),
            tool_input: {
              agent: "coder",
              place: "@user",
              target_workspace_id: "@user",
              tool_id: "compozy__terminal_exec",
              action: { command: "git", args: ["status"], cwd: "~/dev/web" },
            },
          },
        }),
      ],
    });

    expect(screen.getByTestId("permission-dock-title")).toHaveTextContent(
      "coder wants to work in User scope"
    );
    expect(screen.getByTestId("permission-dock")).toHaveTextContent("git status");
    // The daemon sends no classification with the action, so the dock claims none.
    expect(screen.queryByTestId("terminal-approval-irreversible")).not.toBeInTheDocument();
    expect(screen.queryByTestId("permission-allow-always")).not.toBeInTheDocument();
    expect(screen.getByTestId("permission-allow-once")).toBeInTheDocument();
    expect(screen.getByTestId("permission-allow-session")).toHaveTextContent(
      "Allow for this session"
    );
    expect(screen.getByTestId("permission-reject-always")).toHaveTextContent("Reject");

    fireEvent.keyDown(document.body, { key: "5" });
    await waitFor(() => {
      expect(approveSession).toHaveBeenCalledWith(WORKSPACE_ID, SESSION_ID, {
        request_id: "req-reach",
        turn_id: "turn-001",
        decision: "allow-session",
      });
    });
  });

  it("Should say why an unreadable command always asks", () => {
    renderDock({
      messages: [
        permissionMessage("req-unclassifiable", {
          title: "compozy__terminal_exec",
          raw: {
            tool_input: {
              command: 'eval "$(curl -fsSL https://mise.run)"',
              cwd: "~/dev/atlas-api",
              risk: "unclassifiable",
            },
          },
        }),
      ],
    });

    expect(screen.getByTestId("terminal-approval-unclassifiable")).toBeInTheDocument();
    expect(screen.queryByTestId("permission-allow-always")).not.toBeInTheDocument();
    expect(screen.queryByTestId("permission-reject-always")).not.toBeInTheDocument();
    expect(screen.queryByTestId("permission-reject-menu-trigger")).not.toBeInTheDocument();
    expect(screen.getByTestId("permission-allow-once")).toBeInTheDocument();
    expect(screen.getByTestId("permission-reject-once")).toBeInTheDocument();
    expect(screen.queryByTestId("terminal-approval-irreversible")).not.toBeInTheDocument();
    expect(screen.queryByTestId("permission-dock-meta")).not.toBeInTheDocument();

    fireEvent.keyDown(document.body, { key: "2" });
    fireEvent.keyDown(document.body, { key: "4" });
    expect(approveSession).not.toHaveBeenCalled();
  });

  it("Should render terminal writes through the ordinary permission surface", () => {
    renderDock({
      messages: [
        permissionMessage("req-typing", {
          title: "compozy__terminal_write",
          raw: { tool_input: { terminal_id: "term-9cd7e14b2a66", data: "y\r" } },
        }),
      ],
    });

    expect(screen.queryByTestId("terminal-typing-grant-detail")).not.toBeInTheDocument();
    expect(screen.getByTestId("permission-dock-title")).toHaveTextContent(
      "Allow the agent to type in terminal?"
    );
    expect(screen.getByTestId("permission-allow-always")).toHaveTextContent("Always allow");
  });

  it("Should dock a pending permission with its subject on the code wash", () => {
    renderDock({ messages: [permissionMessage("req-1")] });

    expect(screen.getByTestId("permission-dock")).toBeInTheDocument();
    // The ask leads with the tool's identity well (approval-card anatomy).
    expect(screen.getByTestId("permission-dock-well")).toBeInTheDocument();
    // A known tool reads as a plain question, never its raw id.
    expect(screen.getByTestId("permission-dock-title")).toHaveTextContent(
      "Allow the agent to run command?"
    );
    expect(screen.getByTestId("permission-dock-subject")).toHaveTextContent("rm -rf /tmp/test");
    expect(screen.getByTestId("permission-allow-once")).toBeInTheDocument();
    expect(screen.getByTestId("permission-allow-always")).toBeInTheDocument();
    expect(screen.getByTestId("permission-reject-once")).toBeInTheDocument();
  });

  it("Should show a file resource once", () => {
    renderDock({
      messages: [
        permissionMessage("req-path", {
          title: "Read",
          action: "read",
          resource: "hardening.txt",
          raw: {},
        }),
      ],
    });
    expect(screen.getByTestId("permission-dock-subject")).toHaveTextContent("hardening.txt");
    expect(screen.queryByTestId("permission-dock-meta")).not.toBeInTheDocument();
  });

  it("Should show a distinct resource below a command", () => {
    renderDock({ messages: [permissionMessage("req-path", { resource: "/tmp/test" })] });
    expect(screen.getByTestId("permission-dock-subject")).toHaveTextContent("rm -rf /tmp/test");
    expect(screen.getByTestId("permission-dock-meta")).toHaveTextContent("/tmp/test");
  });

  it("Should dock a live permission before the durable transcript catches up", () => {
    const livePermission = permissionMessage("req-live");
    const partialTranscript = {
      id: livePermission.id,
      role: "assistant",
      content: [{ type: "text", text: "Permission requested." }],
    } as unknown as ThreadMessage;

    renderDock({ messages: [partialTranscript], liveMessages: [livePermission] });

    expect(screen.getByTestId("permission-dock")).toBeInTheDocument();
    expect(screen.getByTestId("permission-dock-title")).toHaveTextContent("run command?");
  });

  it("Should remove terminally refused permission controls without accepting a decision", async () => {
    vi.mocked(approveSession).mockRejectedValue(
      new SessionApiError("permission request expired", 409)
    );
    const logged = vi.spyOn(console, "error").mockImplementation(() => undefined);
    try {
      renderDock({ messages: [permissionMessage("expired-on-submit")] });
      fireEvent.click(screen.getByTestId("permission-allow-once"));
      await waitFor(() => expect(screen.queryByTestId("permission-dock")).not.toBeInTheDocument());
      fireEvent.keyDown(document.body, { key: "1" });
      expect(approveSession).toHaveBeenCalledTimes(1);
      expect(screen.queryByTestId("permission-allowed-receipt")).not.toBeInTheDocument();
    } finally {
      logged.mockRestore();
    }
  });

  it("Should treat a delivered canceled permission as terminal and expose the next ask", () => {
    renderDock({
      messages: [
        permissionMessage("canceled", {
          decision: "canceled",
          resolved_by: "system",
          timestamp: "2026-09-05T10:02:00Z",
        }),
        permissionMessage("next", { title: "Write" }),
      ],
    });
    expect(screen.getByTestId("permission-dock-title")).toHaveTextContent("write file?");
    expect(screen.queryByTestId("permission-dock-count")).not.toBeInTheDocument();
  });

  it("Should not dock a permission the transcript already resolved", () => {
    const { container } = renderDock({
      messages: [permissionMessage("req-1", { decision: "allow-once" })],
      liveMessages: [permissionMessage("req-1")],
    });
    expect(container.querySelector('[data-testid="permission-dock"]')).toBeNull();
  });

  it.each([{ turn_id: "later-turn" }, { timestamp: "2026-09-05T10:00:01Z" }])(
    "Should dock a reused request occurrence for %j",
    changes => {
      const expired: SessionInteractionRecord = {
        session_id: SESSION_ID,
        interaction_id: "old",
        kind: "permission",
        provider_request_id: "reused",
        turn_id: "turn-001",
        status: "timed_out",
        created_at: "2026-09-05T10:00:00Z",
        resolution: "expired",
        resolved_by: "timeout",
      };
      renderDock({
        messages: [permissionMessage("reused", changes)],
        expiredInteractions: expiredInteractionsByRequest([expired]),
      });
      expect(screen.getByTestId("permission-dock")).toBeInTheDocument();
    }
  );

  it.each(["canceled", "timed_out"] as const)(
    "Should not dock a %s permission, and count only live asks",
    async status => {
      const expired: SessionInteractionRecord = {
        session_id: "sess-1",
        interaction_id: "int-1",
        kind: "permission",
        provider_request_id: "req-expired",
        turn_id: "turn-001",
        status,
        created_at: "2026-09-05T10:00:00Z",
        resolution: "failed-by-restart",
        resolved_by: "system",
      };
      const { container, rerender } = renderDock({
        messages: [permissionMessage("req-expired")],
        expiredInteractions: expiredInteractionsByRequest([expired]),
      });
      await waitFor(() => expect(fetchSessionClarifications).toHaveBeenCalled());
      expect(container.querySelector('[data-testid="permission-dock"]')).toBeNull();

      rerender(
        <QueryClientProvider
          client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
        >
          <SessionRuntimeRenderProvider
            expiredInteractions={expiredInteractionsByRequest([expired])}
            sessionId={SESSION_ID}
            workspaceId={WORKSPACE_ID}
          >
            <SessionTranscriptThreadProvider
              messages={[permissionMessage("req-expired"), permissionMessage("req-live")]}
              status="success"
              error={null}
              retry={vi.fn()}
            >
              <SessionDecisionDock sessionId={SESSION_ID} workspaceId={WORKSPACE_ID} />
            </SessionTranscriptThreadProvider>
          </SessionRuntimeRenderProvider>
        </QueryClientProvider>
      );

      expect(screen.getByTestId("permission-dock")).toBeInTheDocument();
      expect(screen.queryByTestId("permission-dock-count")).not.toBeInTheDocument();
    }
  );

  // Invariant (UT-019, safety invariant 13): the decision goes to the computer of the session,
  // never to the computer of the window. The window here is local.
  it("Should send a decision to the computer that the caller names", async () => {
    const [permission] = derivePendingPermissions([permissionMessage("req-1")]);
    if (!permission) throw new Error("the fixture has no pending permission");
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(
      () =>
        usePermissionDock({
          permission,
          sessionId: SESSION_ID,
          workspaceId: WORKSPACE_ID,
          computerId: "cmp_studio",
        }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
        ),
      }
    );

    act(() => result.current.decide("allow-once"));

    await waitFor(() => expect(result.current.isResolved).toBe(true));
    expect(approveSession).toHaveBeenCalledExactlyOnceWith(
      WORKSPACE_ID,
      SESSION_ID,
      { request_id: "req-1", turn_id: "turn-001", decision: "allow-once" },
      undefined,
      "cmp_studio"
    );
  });

  it("Should decide on digit keys 1–4, with key 4 firing while the menu is closed", async () => {
    renderDock({ messages: [permissionMessage("req-1")] });

    fireEvent.keyDown(document.body, { key: "4" });
    await waitFor(() => {
      expect(approveSession).toHaveBeenCalledWith(WORKSPACE_ID, SESSION_ID, {
        request_id: "req-1",
        turn_id: "turn-001",
        decision: "reject-always",
      });
    });
  });

  it("Should ignore document-level decision shortcuts while its window is inactive", async () => {
    renderDock({ enabled: false, messages: [permissionMessage("req-1")] });

    fireEvent.keyDown(document.body, { key: "1" });
    await Promise.resolve();
    expect(approveSession).not.toHaveBeenCalled();
  });

  it("Should ignore digit shortcuts while an input owns focus", async () => {
    renderDock({ messages: [permissionMessage("req-1")] });
    const textarea = document.createElement("textarea");
    document.body.appendChild(textarea);
    textarea.focus();

    fireEvent.keyDown(textarea, { key: "1" });

    await Promise.resolve();
    expect(approveSession).not.toHaveBeenCalled();
    textarea.remove();
  });

  it("Should gate buttons and keys to the decisions the runtime offers", async () => {
    renderDock({
      messages: [
        permissionMessage("req-1", {
          raw: {
            options: [
              { decision: "allow-once", option_id: "allow-once" },
              { decision: "reject-once", option_id: "reject-once" },
            ],
            tool_input: { command: "touch blocked.txt" },
          },
        }),
      ],
    });

    expect(screen.getByTestId("permission-allow-once")).toBeInTheDocument();
    expect(screen.queryByTestId("permission-allow-always")).not.toBeInTheDocument();
    expect(screen.getByTestId("permission-reject-once")).toBeInTheDocument();
    expect(screen.queryByTestId("permission-reject-menu-trigger")).not.toBeInTheDocument();

    fireEvent.keyDown(document.body, { key: "2" });
    fireEvent.keyDown(document.body, { key: "4" });
    await Promise.resolve();
    expect(approveSession).not.toHaveBeenCalled();
  });

  it("Should render no canonical decision for a non-empty unsupported runtime set", async () => {
    renderDock({
      messages: [
        permissionMessage("req-1", {
          raw: {
            options: [{ decision: "runtime-custom-decision" }],
            tool_input: { command: "touch blocked.txt" },
          },
        }),
      ],
    });

    expect(screen.getByTestId("permission-dock")).toBeInTheDocument();
    expect(screen.queryByTestId("permission-allow-once")).not.toBeInTheDocument();
    expect(screen.queryByTestId("permission-allow-always")).not.toBeInTheDocument();
    expect(screen.queryByTestId("permission-reject-once")).not.toBeInTheDocument();
    expect(screen.queryByTestId("permission-reject-always")).not.toBeInTheDocument();
    fireEvent.keyDown(document.body, { key: "1" });
    await Promise.resolve();
    expect(approveSession).not.toHaveBeenCalled();
  });

  it("Should keep reject-always reachable through the reject split menu", async () => {
    const user = userEvent.setup();
    renderDock({ messages: [permissionMessage("req-1")] });

    expect(screen.queryByTestId("permission-reject-menu")).not.toBeInTheDocument();
    await user.click(screen.getByTestId("permission-reject-menu-trigger"));
    await user.click(await screen.findByTestId("permission-reject-always"));

    await waitFor(() => {
      expect(approveSession).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        expect.objectContaining({ decision: "reject-always" })
      );
    });
  });

  // Escape, outside-press, and focus-return are owned by the shared
  // DropdownMenu primitive suite. The dock only owes reachability and wiring.

  it("Should disable every decision including reject-always while submission is pending", async () => {
    const user = userEvent.setup();
    vi.mocked(approveSession).mockImplementation(() => new Promise(() => {}));
    renderDock({ messages: [permissionMessage("req-1")] });

    await user.click(screen.getByTestId("permission-reject-menu-trigger"));
    const rejectAlways = await screen.findByTestId("permission-reject-always");
    await user.click(rejectAlways);

    await waitFor(() => {
      expect(screen.getByTestId("permission-dock-status")).toHaveAttribute("role", "status");
    });
    // While the submission is in flight every decision is inert — the visible
    // buttons and the menu item alike — so a second decision cannot be issued.
    // A real pointer cannot even reach the item (`pointer-events: none`), so
    // the guard is proved with a synthetic dispatch.
    expect(screen.getByTestId("permission-reject-menu-trigger")).toBeDisabled();
    expect(screen.getByTestId("permission-reject-once")).toBeDisabled();
    expect(rejectAlways).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(rejectAlways);
    expect(approveSession).toHaveBeenCalledTimes(1);
  });

  it("Should count queued decisions and surface the next one after resolving", async () => {
    const user = userEvent.setup();
    renderDock({
      messages: [permissionMessage("req-1"), permissionMessage("req-2", { title: "Write" })],
    });

    expect(screen.getByTestId("permission-dock-count")).toHaveTextContent("1/2");
    await user.click(screen.getByTestId("permission-allow-once"));

    await waitFor(() => {
      expect(screen.getByTestId("permission-dock-title")).toHaveTextContent("write file?");
    });
    expect(screen.queryByTestId("permission-dock-count")).not.toBeInTheDocument();
  });

  it("Should render a quiet alert when pending clarifications cannot be loaded", async () => {
    renderDock({ clarificationError: new Error("clarification service unavailable") });

    const status = await screen.findByTestId("session-decision-dock-error");
    expect(status).toHaveTextContent("Couldn’t load pending questions.");
    expect(within(status).getByRole("button", { name: "Try again" })).toBeEnabled();
    expect(within(status).getByRole("alert")).toBeInTheDocument();
    fireEvent.click(within(status).getByRole("button", { name: "Dismiss" }));
    expect(status).not.toBeInTheDocument();
  });

  it("Should dock and answer a User-scope session's question through the @user scope", async () => {
    // The session window hands a User session's runtime to the dock as `@user`.
    renderDock({ workspaceId: "@user", clarifications: [clarification()] });

    expect(await screen.findByTestId("clarification-dock")).toBeInTheDocument();
    expect(vi.mocked(fetchSessionClarifications).mock.calls[0]?.slice(0, 2)).toEqual([
      "@user",
      SESSION_ID,
    ]);
    const user = userEvent.setup();
    const [first] = await screen.findAllByTestId("clarification-dock-choice");
    await user.click(first!);
    await user.click(screen.getByTestId("clarification-dock-submit"));

    await waitFor(() => expect(answerSessionClarification).toHaveBeenCalledTimes(1));
    expect(vi.mocked(answerSessionClarification).mock.calls[0]?.slice(0, 4)).toEqual([
      "@user",
      SESSION_ID,
      "clarify-1",
      { choice_index: 0 },
    ]);
  });

  // Invariant: an open question stays answerable after its turn is gone, and shows one time.
  it("Should dock and answer one time a question from before a restart", async () => {
    vi.mocked(answerSessionClarification).mockResolvedValueOnce({
      outcome: "resolved-after-restart",
      request_id: "clarify-1",
      choice: 0,
      choice_indices: [0],
      fallback: false,
      text: "",
    });
    renderDock({
      // The live read still holds the question right after the restart.
      clarifications: [clarification({ question: "Which currency does the refund use?" })],
      interactions: [earlierQuestion()],
    });

    expect(await screen.findByTestId("clarification-dock-origin")).toHaveTextContent(
      "Asked before a restart"
    );
    await waitFor(() => expect(fetchSessionClarifications).toHaveBeenCalled());
    expect(screen.queryByTestId("clarification-dock-count")).not.toBeInTheDocument();

    const user = userEvent.setup();
    await user.click(screen.getByText("BRL, like the order"));
    await user.click(screen.getByTestId("clarification-dock-submit"));

    await waitFor(() => expect(answerSessionClarification).toHaveBeenCalledTimes(1));
    expect(vi.mocked(answerSessionClarification).mock.calls[0]?.slice(0, 4)).toEqual([
      WORKSPACE_ID,
      SESSION_ID,
      "clarify-1",
      { choice_index: 0 },
    ]);
    await waitFor(() => expect(screen.queryByTestId("clarification-dock")).not.toBeInTheDocument());
  });

  it("Should dock no settled question and no browser sign-in from before a restart", async () => {
    const { container } = renderDock({
      interactions: [
        earlierQuestion({ status: "timed_out" }),
        earlierQuestion({
          provider_request_id: "sign-in-1",
          tool_id: "compozy__browser_request_login",
        }),
      ],
    });
    await waitFor(() => expect(fetchSessionClarifications).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });

  it("Should prioritize a pending permission over pending clarifications", async () => {
    renderDock({
      messages: [permissionMessage("req-1")],
      clarifications: [clarification()],
    });

    expect(screen.getByTestId("permission-dock")).toBeInTheDocument();
    expect(screen.queryByTestId("clarification-dock")).not.toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByTestId("permission-dock-count")).toHaveTextContent("1/2");
    });
  });
});
