import { expiredInteractionsByRequest } from "../../lib/session-pending-interactions";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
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
import {
  deriveDecidedPermissionRequestIds,
  derivePendingPermissions,
} from "../../lib/pending-permissions";
import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { SessionTranscriptThreadProvider } from "../../lib/session-transcript-thread-context";
import type { ClarificationPending, SessionInteractionRecord } from "../../types";
import { ClarificationDock } from "../clarification-dock";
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

interface RenderDockOptions {
  messages?: readonly ThreadMessage[];
  liveMessages?: readonly ThreadMessage[];
  clarifications?: ClarificationPending[];
  clarificationError?: Error;
  enabled?: boolean;
  expiredInteractions?: ReadonlyMap<string, SessionInteractionRecord>;
}

function renderDock({
  messages = [] as readonly ThreadMessage[],
  liveMessages,
  clarifications = [] as ClarificationPending[],
  clarificationError,
  enabled = true,
  expiredInteractions,
}: RenderDockOptions = {}) {
  if (clarificationError) {
    vi.mocked(fetchSessionClarifications).mockRejectedValue(clarificationError);
  } else {
    vi.mocked(fetchSessionClarifications).mockResolvedValue(clarifications);
  }
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const dock = (
    <SessionTranscriptThreadProvider
      liveMessages={liveMessages}
      messages={messages}
      status="success"
      error={null}
      retry={vi.fn()}
    >
      <SessionDecisionDock enabled={enabled} sessionId={SESSION_ID} workspaceId={WORKSPACE_ID} />
    </SessionTranscriptThreadProvider>
  );
  return render(
    <QueryClientProvider client={queryClient}>
      {expiredInteractions ? (
        <SessionRuntimeRenderProvider
          expiredInteractions={expiredInteractions}
          sessionId={SESSION_ID}
          workspaceId={WORKSPACE_ID}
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
    vi.mocked(approveSession).mockResolvedValue(undefined);
    vi.mocked(answerSessionClarification).mockResolvedValue(
      {} as Awaited<ReturnType<typeof answerSessionClarification>>
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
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

  it("Should dock a bounded clarification and answer choices on digit keys", async () => {
    renderDock({ clarifications: [clarification()] });

    expect(await screen.findByTestId("clarification-dock")).toBeInTheDocument();
    expect(screen.getByTestId("clarification-dock-question")).toHaveTextContent(
      "Where should the marker stories live?"
    );
    expect(screen.getAllByTestId("clarification-dock-choice")).toHaveLength(2);
    expect(screen.getByTestId("clarification-dock-deadline").textContent).toMatch(/^times out /);

    fireEvent.keyDown(document.body, { key: "2" });
    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        "clarify-1",
        {
          choice_index: 1,
        },
        undefined,
        "local"
      );
    });
  });

  // Invariant: the dock keeps the agent's line breaks, collapses to the first line on demand
  // while digit keys still answer, and the next pending question docks expanded again.
  it("Should keep question line breaks and answer on digit keys while collapsed", async () => {
    const user = userEvent.setup();
    renderDock({
      clarifications: [
        clarification({ question: "Create the repo?\n- Name: payments-api\n\nConfirm?" }),
        clarification({ request_id: "clarify-2", question: "Which branch?" }),
      ],
    });

    const question = await screen.findByTestId("clarification-dock-question");
    expect(question.textContent).toBe("Create the repo?\n- Name: payments-api\n\nConfirm?");
    const toggle = screen.getByRole("button", { name: "Collapse question" });
    expect(toggle).toHaveAttribute("aria-expanded", "true");

    await user.click(toggle);
    expect(screen.getByRole("button", { name: "Expand question" })).toHaveAttribute(
      "aria-expanded",
      "false"
    );
    expect(screen.getByTestId("clarification-dock-question").textContent).toBe("Create the repo?");
    expect(screen.queryByTestId("clarification-dock-choices")).not.toBeInTheDocument();

    fireEvent.keyDown(document.body, { key: "1" });
    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        "clarify-1",
        { choice_index: 0 },
        undefined,
        "local"
      );
    });
    await waitFor(() => {
      expect(screen.getByTestId("clarification-dock-question")).toHaveTextContent("Which branch?");
    });
    expect(screen.getByRole("button", { name: "Collapse question" })).toHaveAttribute(
      "aria-expanded",
      "true"
    );
    expect(screen.getByTestId("clarification-dock-choices")).toBeInTheDocument();
  });

  it("Should render duplicate clarification labels as distinct indexed choices", async () => {
    renderDock({ clarifications: [clarification({ choices: ["Same answer", "Same answer"] })] });

    expect(await screen.findAllByTestId("clarification-dock-choice")).toHaveLength(2);
    expect(screen.getAllByText("Same answer")).toHaveLength(2);
  });

  it("Should render a quiet alert when pending clarifications cannot be loaded", async () => {
    renderDock({ clarificationError: new Error("clarification service unavailable") });

    const status = await screen.findByTestId("session-decision-dock-error");
    expect(status).toHaveTextContent("Couldn’t load pending questions.");
    expect(within(status).getByRole("alert")).toBeInTheDocument();
  });

  it("Should render the free-text form when the question ships no choices and submit on Enter", async () => {
    const user = userEvent.setup();
    renderDock({ clarifications: [clarification({ choices: [] })] });

    const input = await screen.findByTestId("clarification-dock-text-input");
    await user.type(input, "Ship it as canary{Shift>}{Enter}{/Shift} then promote");
    expect(answerSessionClarification).not.toHaveBeenCalled();

    await user.type(input, "{Enter}");
    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        "clarify-1",
        {
          text: "Ship it as canary\n then promote",
        },
        undefined,
        "local"
      );
    });
  });

  it("Should offer free text with choices and submit a trimmed answer", async () => {
    const user = userEvent.setup();
    renderDock({ clarifications: [clarification({ choices_only: false })] });
    await user.click(await screen.findByTestId("clarification-dock-other"));
    expect(answerSessionClarification).not.toHaveBeenCalled();
    const input = screen.getByTestId("clarification-dock-text-input");
    expect(input).toHaveFocus();
    await user.type(input, "  Other answer  {Shift>}{Enter}{/Shift}");
    expect(answerSessionClarification).not.toHaveBeenCalled();
    await user.type(input, "{Enter}");
    await waitFor(() =>
      expect(answerSessionClarification).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        "clarify-1",
        { text: "Other answer" },
        undefined,
        "local"
      )
    );
  });

  it("Should hide free text when choices are required", async () => {
    renderDock({ clarifications: [clarification({ choices_only: true })] });
    await screen.findByTestId("clarification-dock");
    expect(screen.queryByTestId("clarification-dock-other")).not.toBeInTheDocument();
    expect(screen.queryByTestId("clarification-dock-text-input")).not.toBeInTheDocument();
  });

  it("Should submit a clicked choice without opening free text", async () => {
    const user = userEvent.setup();
    renderDock({ clarifications: [clarification({ choices_only: false })] });
    await user.click((await screen.findAllByTestId("clarification-dock-choice"))[0]);
    expect(screen.queryByTestId("clarification-dock-text-input")).not.toBeInTheDocument();
    await waitFor(() =>
      expect(answerSessionClarification).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        "clarify-1",
        { choice_index: 0 },
        undefined,
        "local"
      )
    );
  });

  it("Should mark and unmark a multi-select choice without submitting", async () => {
    const user = userEvent.setup();
    renderDock({
      clarifications: [
        clarification({
          multiple: true,
          choices: ["Lint", "Unit", "E2E", "Docs"],
        }),
      ],
    });

    const choices = await screen.findAllByTestId("clarification-dock-choice");
    await user.click(choices[1]);
    expect(choices[1]).toHaveAttribute("aria-pressed", "true");
    expect(answerSessionClarification).not.toHaveBeenCalled();

    await user.click(choices[1]);
    expect(choices[1]).toHaveAttribute("aria-pressed", "false");
    expect(answerSessionClarification).not.toHaveBeenCalled();
  });

  it("Should submit the marked set in the order it was marked", async () => {
    const user = userEvent.setup();
    renderDock({
      clarifications: [
        clarification({
          multiple: true,
          choices: ["Lint", "Unit", "E2E"],
        }),
      ],
    });

    const submit = await screen.findByTestId("clarification-dock-submit");
    expect(submit).toBeDisabled();
    const choices = screen.getAllByTestId("clarification-dock-choice");
    await user.click(choices[2]);
    await user.click(choices[0]);
    expect(submit).toBeEnabled();
    await user.click(submit);

    await waitFor(() =>
      expect(answerSessionClarification).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        "clarify-1",
        { choice_indices: [2, 0] },
        undefined,
        "local"
      )
    );
  });

  it("Should toggle a multi-select choice on a digit and not submit", async () => {
    renderDock({
      clarifications: [clarification({ multiple: true, choices: ["Lint", "Unit", "E2E"] })],
    });

    const choices = await screen.findAllByTestId("clarification-dock-choice");
    fireEvent.keyDown(document.body, { key: "2" });
    await waitFor(() => expect(choices[1]).toHaveAttribute("aria-pressed", "true"));
    expect(answerSessionClarification).not.toHaveBeenCalled();
  });

  it("Should warn when the provider offered more choices than the cap", async () => {
    renderDock({
      clarifications: [
        clarification({
          multiple: true,
          choices: ["One", "Two", "Three", "Four"],
          truncated_choices: 3,
        }),
      ],
    });

    const warning = await screen.findByTestId("clarification-dock-truncated");
    expect(warning).toHaveTextContent("3 more options weren’t shown.");
    expect(screen.getByTestId("clarification-dock-question")).toHaveAttribute(
      "aria-describedby",
      warning.id
    );
  });

  // A single dropped option reads wrong in the plural: the notice has to agree
  // with the count it reports.
  it("Should warn in the singular when one option was omitted", async () => {
    renderDock({
      clarifications: [
        clarification({
          multiple: true,
          choices: ["One", "Two", "Three"],
          truncated_choices: 1,
        }),
      ],
    });

    const warning = await screen.findByTestId("clarification-dock-truncated");
    expect(warning).toHaveTextContent("1 more option wasn’t shown.");
  });

  // Invariant: the attention panel can dock several sessions at once, so a
  // truncation notice needs an instance-specific id: a shared one would point a
  // question at another question's option count.
  it("Should give each dock its own truncation notice id", async () => {
    render(
      <QueryClientProvider
        client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
      >
        <ClarificationDock
          clarification={clarification({
            request_id: "clarify-truncated-a",
            multiple: true,
            choices: ["One", "Two"],
            truncated_choices: 3,
          })}
          sessionId={SESSION_ID}
          workspaceId={WORKSPACE_ID}
          countLabel={null}
          onResolved={() => {}}
        />
        <ClarificationDock
          clarification={clarification({
            request_id: "clarify-truncated-b",
            multiple: true,
            choices: ["Three", "Four"],
            truncated_choices: 5,
          })}
          sessionId={SESSION_ID}
          workspaceId={WORKSPACE_ID}
          countLabel={null}
          onResolved={() => {}}
        />
      </QueryClientProvider>
    );

    const warnings = await screen.findAllByTestId("clarification-dock-truncated");
    expect(warnings).toHaveLength(2);
    expect(warnings[0].id).not.toBe(warnings[1].id);
    const titles = screen.getAllByTestId("clarification-dock-question");
    expect(titles[0]).toHaveAttribute("aria-describedby", warnings[0].id);
    expect(titles[1]).toHaveAttribute("aria-describedby", warnings[1].id);
  });

  it("Should send marked choices together with optional free text", async () => {
    const user = userEvent.setup();
    renderDock({
      clarifications: [
        clarification({
          multiple: true,
          choices_only: false,
          choices: ["Lint", "Unit", "E2E"],
        }),
      ],
    });

    const input = await screen.findByTestId("clarification-dock-text-input");
    await user.click(screen.getAllByTestId("clarification-dock-choice")[1]);
    await user.type(input, "and docs");
    await user.click(screen.getByTestId("clarification-dock-submit"));

    await waitFor(() =>
      expect(answerSessionClarification).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        "clarify-1",
        { choice_indices: [1], text: "and docs" },
        undefined,
        "local"
      )
    );
  });

  it("Should send a custom-only answer without marking a choice when free text is allowed", async () => {
    const user = userEvent.setup();
    renderDock({
      clarifications: [
        clarification({
          multiple: true,
          choices_only: false,
          choices: ["Lint", "Unit", "E2E"],
        }),
      ],
    });

    const submit = await screen.findByTestId("clarification-dock-submit");
    expect(submit).toBeDisabled();
    await user.type(await screen.findByTestId("clarification-dock-text-input"), "none of them");
    expect(submit).toBeEnabled();
    await user.click(submit);

    await waitFor(() =>
      expect(answerSessionClarification).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        "clarify-1",
        { text: "none of them" },
        undefined,
        "local"
      )
    );
  });

  it("Should not offer free text on a choices-only multi-select question", async () => {
    renderDock({
      clarifications: [
        clarification({ multiple: true, choices_only: true, choices: ["Lint", "Unit"] }),
      ],
    });

    await screen.findByTestId("clarification-dock");
    expect(screen.queryByTestId("clarification-dock-text-input")).not.toBeInTheDocument();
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
