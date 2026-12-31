// Suite: session questionnaire (composer dock and Questions panel)
// Invariant: a pending clarification renders as a questionnaire whose choices and written answers
// stay local drafts until the explicit send; the send carries every answer at once (legacy body for
// a single question), cancel sends nothing but the cancel, and the dock and the Questions panel edit
// the same drafts.
// Owning layer: component (systems/session/components) over the real query, store and right region.
import type { ThreadMessage } from "@assistant-ui/react";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/systems/session/adapters/session-clarification-api", async importOriginal => ({
  ...(await importOriginal<
    typeof import("@/systems/session/adapters/session-clarification-api")
  >()),
  fetchSessionClarifications: vi.fn(),
  answerSessionClarification: vi.fn(),
}));

import {
  sessionRightRegion,
  sessionRightRegionStore,
  useSessionRightRegion,
} from "@/systems/session-panels/right-region";

import { createDeferred } from "@/test/event-recorder";

import { createAgentMessageRows } from "@/components/assistant-ui/agent-message-rows";
import { SessionApiError } from "@/systems/session/adapters/session-api";
import {
  answerSessionClarification,
  ClarificationNotAnswerableError,
  fetchSessionClarifications,
} from "@/systems/session/adapters/session-clarification-api";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import {
  sessionWindowDrawerLogic,
  type SessionWindowDrawerStore,
} from "@/systems/session/contexts/session-window-drawer-store";
import { agentMessageIndex, itemOfRow } from "@/systems/session/lib/agent-message-index";
import {
  type AgentMessageIndex,
  transcriptRowKey,
} from "@/systems/session/lib/agent-message-types";
import { toReadonlyThreadMessages } from "@/systems/session/lib/session-thread-repository";
import { steerProvenanceForMessages } from "@/systems/session/lib/steer-provenance-cache";
import { SessionQuestionsPanelContext } from "@/systems/session/lib/session-questions-panel-context";
import { SessionTranscriptThreadProvider } from "@/systems/session/lib/session-transcript-thread-context";
import {
  exportGuidePending,
  exportNotePending,
  multiplePending,
  multipleWithTextPending,
  questionnairePendingFixture,
  releasePathPending,
  truncatedPending,
  truncatedSinglePending,
} from "@/systems/session/mocks/session-questionnaire-fixtures";
import { sessionQuestionnaireStore } from "@/systems/session/stores/session-questionnaire-store";
import type { ClarificationPending, SessionMessage } from "@/systems/session/types";
import { SessionDecisionDock } from "@/systems/session/components/session-decision-dock";
import {
  SessionQuestionnaireDock,
  SessionQuestionnairePanel,
} from "@/systems/session/components/session-questionnaire";

const WORKSPACE_ID = "ws_alpha";
const SESSION_ID = "sess-questionnaire";

const threeQuestions = questionnairePendingFixture({
  requestId: "clarify-three",
  questions: [
    {
      question: "Which format should be the default?",
      choices: ["Markdown", "PDF"],
      recommended: 0,
    },
    { question: "What should the note say?" },
    { question: "Should we remember these choices?", choices: ["Yes", "No"], choices_only: true },
  ],
});

function answered(body: unknown, requestId: string) {
  return [WORKSPACE_ID, SESSION_ID, requestId, body, undefined, "local"];
}

/** The session window's right region, reduced to the Questions panel. */
function QuestionsRegion() {
  const region = useSessionRightRegion(SESSION_ID);
  if (region.value.kind !== "questions") return null;
  return <SessionQuestionnairePanel sessionId={SESSION_ID} workspaceId={WORKSPACE_ID} />;
}

function renderQuestionnaire(
  clarifications: ClarificationPending[],
  {
    questionsPanel = true,
    messages = [],
    drawerStore = null,
    agentIndex = null,
  }: {
    questionsPanel?: boolean;
    messages?: readonly ThreadMessage[];
    drawerStore?: SessionWindowDrawerStore | null;
    agentIndex?: AgentMessageIndex | null;
  } = {}
) {
  vi.mocked(fetchSessionClarifications).mockResolvedValue(clarifications);
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const rendered = render(
    <QueryClientProvider client={queryClient}>
      <AgentMessagesDrawerContext value={drawerStore}>
        <AgentMessageIndexContext value={agentIndex}>
          <SessionQuestionsPanelContext value={questionsPanel}>
            <SessionTranscriptThreadProvider
              error={null}
              messages={messages}
              retry={vi.fn()}
              status="success"
            >
              <SessionDecisionDock sessionId={SESSION_ID} workspaceId={WORKSPACE_ID} />
              {questionsPanel ? <QuestionsRegion /> : null}
            </SessionTranscriptThreadProvider>
          </SessionQuestionsPanelContext>
        </AgentMessageIndexContext>
      </AgentMessagesDrawerContext>
    </QueryClientProvider>
  );
  return { ...rendered, queryClient };
}

function buildTalkTranscript(
  rawMessages: SessionMessage[],
  { startLoaded = true }: { startLoaded?: boolean } = {}
): { messages: ThreadMessage[]; agentIndex: AgentMessageIndex } {
  const messages = toReadonlyThreadMessages(rawMessages, "en");
  const provenance = steerProvenanceForMessages(messages, "en");
  const rowsOf = createAgentMessageRows(messages, {
    locale: "en",
    provenance,
    expiredInteractions: undefined,
  });
  return {
    messages,
    agentIndex: agentMessageIndex(messages, { startLoaded, rowsOf, running: true }),
  };
}

function agentPromptWireMessage(
  id: string,
  peerId: string,
  text: string,
  turnId?: string
): SessionMessage {
  return {
    id,
    role: "user",
    metadata: {
      ...(turnId ? { turn_id: turnId } : {}),
      timestamp: "2026-12-30T16:18:20.118241Z",
      message_id: id,
      origin: {
        profile_id: "00000000000000000000000000",
        kind: "session",
        session_id: peerId,
        sender_turn_id: `sender-${id}`,
        workspace_id: WORKSPACE_ID,
        agent_name: "agent-message-sender",
        title_at_send: "Refactor billing",
        hop: 1,
        notify_on_complete: true,
        reply_watch_id: `rw-${id}`,
      },
    },
    parts: [{ type: "text", text, state: "done" }],
  } as unknown as SessionMessage;
}

function operatorPromptWireMessage(id: string, text: string, turnId: string): SessionMessage {
  return {
    id,
    role: "user",
    metadata: {
      turn_id: turnId,
      timestamp: "2026-12-30T16:18:18.362293Z",
      message_id: id,
    },
    parts: [{ type: "text", text, state: "done" }],
  } as unknown as SessionMessage;
}

function clarifyToolWireMessage(
  turnId: string,
  question: string,
  options: { output?: unknown; state?: string } = {}
): SessionMessage {
  const toolCallId = `${turnId}-clarify`;
  return {
    id: turnId,
    role: "assistant",
    parts: [
      {
        canonicalToolId: "compozy__clarify",
        toolCategory: "mcp",
        toolKind: "other",
        mcpServer: "compozy-hosted-tools",
        mcpTool: "compozy__clarify",
        toolVisibility: "visible",
        toolIdentityStrength: 4,
        toolPresentation: { source: "curated" },
        type: "tool-compozy__clarify",
        state: options.state ?? "input-available",
        toolCallId,
        title: "compozy__clarify",
        input: { choices: ["Starter", "Enterprise"], question },
        ...(options.output !== undefined ? { output: options.output } : {}),
      },
      {
        type: "data-compozy-event",
        data: {
          provider_tool_name: "mcp__compozy-hosted-tools__compozy__clarify",
          status: options.output !== undefined ? "completed" : "in_progress",
          type: "tool_call",
          session_id: SESSION_ID,
          turn_id: turnId,
          timestamp: "2026-12-30T16:18:20.377896Z",
          title: "compozy__clarify",
          tool_call_id: toolCallId,
        },
      },
    ],
  } as unknown as SessionMessage;
}

function clarifyEventWireMessage(
  requestId: string,
  question: string,
  options: {
    status?: "pending" | "resolved" | "canceled" | "timed_out";
    id?: string;
    answer?: Record<string, unknown>;
  } = {}
): SessionMessage {
  const status = options.status ?? "pending";
  return {
    id: options.id ?? `clarify:${requestId}`,
    role: "assistant",
    parts: [
      {
        type: "data-compozy-event",
        data: {
          type: "clarify",
          session_id: SESSION_ID,
          turn_id: `clarify:${requestId}`,
          request_id: requestId,
          timestamp: "2026-12-30T16:18:20.577262Z",
          raw: {
            status,
            at: "2026-12-30T16:18:20.577262Z",
            request: {
              request_id: requestId,
              workspace_id: WORKSPACE_ID,
              session_id: SESSION_ID,
              agent_name: "agent-message-receiver",
              question,
              choices: ["Starter", "Enterprise"],
              mode: "blocking",
              asked_at: "2026-12-30T16:18:20.577255Z",
              deadline: null,
            },
            ...(options.answer ? { answer: options.answer } : {}),
          },
        },
      },
    ],
  } as unknown as SessionMessage;
}

function clarifyTurnWireMessages(
  turnId: string,
  requestId: string,
  question: string,
  order: "clarify-first" | "tool-first" | "clarify-only" = "clarify-first"
): SessionMessage[] {
  const eventMessage = clarifyEventWireMessage(requestId, question);
  if (order === "clarify-only") return [eventMessage];
  const toolMessage = clarifyToolWireMessage(turnId, question);
  return order === "clarify-first" ? [eventMessage, toolMessage] : [toolMessage, eventMessage];
}

function choice(index: number) {
  return screen
    .getAllByTestId("clarification-dock-choice")
    .find(row => row.getAttribute("data-choice-index") === String(index))!;
}

describe("SessionQuestionnaire", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    sessionQuestionnaireStore.trigger.reset();
    sessionRightRegionStore.trigger.closed({ sessionId: SESSION_ID });
    vi.mocked(answerSessionClarification).mockResolvedValue(
      {} as Awaited<ReturnType<typeof answerSessionClarification>>
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should draft a choice on click or digit key and send it only on the explicit send", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([releasePathPending]);

    expect(await screen.findByTestId("clarification-dock-question")).toHaveTextContent(
      "Which release path should the payout migration use?"
    );
    expect(screen.getByTestId("clarification-dock-mode")).toHaveTextContent("Waiting for you");
    expect(screen.getByTestId("clarification-dock-deadline").textContent).toMatch(/^times out /);
    // Choice-only: no written answer.
    expect(screen.queryByTestId("clarification-dock-text-input")).not.toBeInTheDocument();
    expect(screen.getByTestId("clarification-dock-submit")).toBeDisabled();

    await user.click(choice(0));
    fireEvent.keyDown(document.body, { key: "3" });
    expect(choice(2)).toHaveFocus();
    expect(choice(2)).toHaveAttribute("aria-pressed", "true");
    expect(choice(0)).toHaveAttribute("aria-pressed", "false");
    expect(answerSessionClarification).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: /Send answer/ }));
    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        ...answered({ choice_index: 2 }, "clarify-release-path")
      );
    });
    await waitFor(() => {
      expect(screen.queryByTestId("clarification-dock")).not.toBeInTheDocument();
    });
  });

  // A multiple question marks a set of choices instead of one. Marking is local
  // until the explicit send, and the marked set travels as `choice_indices`.
  it("Should mark and unmark a multiple choice without sending anything", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([multiplePending]);

    await screen.findAllByTestId("clarification-dock-choice");
    await user.click(choice(2));
    expect(choice(2)).toHaveAttribute("aria-pressed", "true");
    await user.click(choice(2));
    expect(choice(2)).toHaveAttribute("aria-pressed", "false");
    expect(answerSessionClarification).not.toHaveBeenCalled();
  });

  it("Should send the marked set in the order it was marked", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([multiplePending]);

    await screen.findAllByTestId("clarification-dock-choice");
    await user.click(choice(2));
    await user.click(choice(0));
    await user.click(screen.getByRole("button", { name: /Send answer/ }));

    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        ...answered({ choice_indices: [2, 0] }, "clarify-multiple")
      );
    });
  });

  it("Should toggle a multiple choice on a digit key without sending anything", async () => {
    renderQuestionnaire([multiplePending]);

    await screen.findAllByTestId("clarification-dock-choice");
    fireEvent.keyDown(document.body, { key: "2" });
    expect(choice(1)).toHaveAttribute("aria-pressed", "true");
    expect(answerSessionClarification).not.toHaveBeenCalled();
  });

  it("Should send the marked set together with the operator's own note", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([multipleWithTextPending]);

    await screen.findAllByTestId("clarification-dock-choice");
    await user.click(choice(1));
    await user.type(screen.getByTestId("clarification-dock-text-input"), "and the docs");
    await user.click(screen.getByRole("button", { name: /Send answer/ }));

    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        ...answered({ choice_indices: [1], text: "and the docs" }, "clarify-multiple-text")
      );
    });
  });

  // A multiple question's note is a companion beside the marks, so the textarea
  // stays on screen after the operator types. Collapsing it into the
  // use-my-answer button would leave a dead end, because the button cannot
  // bring the textarea back for a multiple question.
  it("Should keep the note's textarea on screen for a multiple question", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([multipleWithTextPending]);

    await screen.findAllByTestId("clarification-dock-choice");
    const textarea = screen.getByTestId("clarification-dock-text-input");
    await user.type(textarea, "and the docs");

    expect(screen.getByTestId("clarification-dock-text-input")).toBeInTheDocument();
    expect(screen.queryByTestId("clarification-dock-use-text")).not.toBeInTheDocument();
    expect(screen.getByTestId("clarification-dock-text-input")).toHaveValue("and the docs");
  });

  it("Should not offer free text on a choices-only multiple question", async () => {
    renderQuestionnaire([multiplePending]);

    await screen.findAllByTestId("clarification-dock-choice");
    expect(screen.queryByTestId("clarification-dock-text-input")).not.toBeInTheDocument();
  });

  // The provider asked for more choices than the cap allows, so the excess is
  // explained instead of silently dropped.
  it("Should warn when the provider offered more choices than the cap", async () => {
    renderQuestionnaire([truncatedPending]);

    await screen.findByTestId("clarification-dock-truncated");
    expect(screen.getByTestId("clarification-dock-truncated")).toHaveTextContent(
      "3 more options weren’t shown."
    );
  });

  // A single dropped option reads wrong in the plural: the notice has to agree
  // with the count it reports.
  it("Should warn in the singular when one option was omitted", async () => {
    renderQuestionnaire([truncatedSinglePending]);

    await screen.findByTestId("clarification-dock-truncated");
    expect(screen.getByTestId("clarification-dock-truncated")).toHaveTextContent(
      "1 more option wasn’t shown."
    );
  });

  // Invariant: the attention panel can dock several sessions at once, so a
  // truncation notice needs an instance-specific id: a shared one would point a
  // question at another question's option count.
  it("Should give each questionnaire its own truncation notice id", async () => {
    // The attention panel docks several sessions at once, so two notices are on
    // screen at the same time.
    render(
      <QueryClientProvider
        client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
      >
        <SessionQuestionsPanelContext value={false}>
          <SessionTranscriptThreadProvider
            error={null}
            messages={[]}
            retry={vi.fn()}
            status="success"
          >
            <SessionQuestionnaireDock
              clarification={truncatedPending}
              sessionId={SESSION_ID}
              workspaceId={WORKSPACE_ID}
            />
            <SessionQuestionnaireDock
              clarification={truncatedSinglePending}
              sessionId={SESSION_ID}
              workspaceId={WORKSPACE_ID}
            />
          </SessionTranscriptThreadProvider>
        </SessionQuestionsPanelContext>
      </QueryClientProvider>
    );

    await screen.findAllByTestId("clarification-dock-truncated");
    const warnings = screen.getAllByTestId("clarification-dock-truncated");
    expect(warnings).toHaveLength(2);
    expect(warnings[0]!.id).not.toBe(warnings[1]!.id);
    const titles = screen.getAllByTestId("clarification-dock-question");
    expect(titles[0]).toHaveAttribute("aria-describedby", warnings[0]!.id);
    expect(titles[1]).toHaveAttribute("aria-describedby", warnings[1]!.id);
  });

  it("Should send a written answer on Enter and keep Shift+Enter as a line break", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([exportNotePending]);

    const input = await screen.findByTestId("clarification-dock-text-input");
    await user.type(input, "  Check the decisions{Shift>}{Enter}{/Shift}before sharing  ");
    expect(answerSessionClarification).not.toHaveBeenCalled();

    await user.type(input, "{Enter}");
    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        ...answered({ text: "Check the decisions\nbefore sharing" }, "clarify-export-note")
      );
    });
  });

  it("Should step through a questionnaire and send every answer in order at once", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([threeQuestions]);

    expect(await screen.findByTestId("clarification-dock-progress")).toHaveTextContent("1 of 3");
    expect(choice(0)).toHaveAttribute("data-recommended", "true");
    await user.click(choice(1));
    await user.click(screen.getByRole("button", { name: /^Next/ }));

    expect(screen.getByTestId("clarification-dock-progress")).toHaveTextContent("2 of 3");
    await user.click(screen.getByRole("button", { name: /Back/ }));
    expect(choice(1)).toHaveAttribute("aria-pressed", "true");
    await user.click(screen.getByRole("button", { name: /^Next/ }));

    await user.type(screen.getByTestId("clarification-dock-text-input"), "Keep it short");
    await user.click(screen.getByRole("button", { name: /^Next/ }));
    expect(screen.getByTestId("clarification-dock-question")).toHaveTextContent(
      "Should we remember these choices?"
    );
    expect(screen.getByRole("button", { name: /Send answers/ })).toBeDisabled();
    await user.click(choice(0));
    expect(answerSessionClarification).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: /Send answers/ }));
    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        ...answered(
          { answers: [{ choice_index: 1 }, { text: "Keep it short" }, { choice_index: 0 }] },
          "clarify-three"
        )
      );
    });
  });

  it("Should jump to the next unanswered question from the last one", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([threeQuestions]);

    const steps = await screen.findAllByTestId("clarification-dock-step");
    await user.click(steps[2]!);
    await user.click(choice(1));
    await user.click(screen.getByRole("button", { name: /Next unanswered/ }));

    expect(screen.getByTestId("clarification-dock-progress")).toHaveTextContent("1 of 3");
    expect(steps[2]).toHaveAttribute("data-answered", "true");
  });

  it("Should cancel without drafts at once and confirm before discarding drafts", async () => {
    const user = userEvent.setup();
    const { unmount } = renderQuestionnaire([threeQuestions]);

    await user.click(await screen.findByTestId("clarification-dock-cancel"));
    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        ...answered({ cancel: true }, "clarify-three")
      );
    });
    unmount();

    vi.clearAllMocks();
    sessionQuestionnaireStore.trigger.reset();
    renderQuestionnaire([threeQuestions]);
    await screen.findByTestId("clarification-dock");
    await user.click(choice(0));
    await user.click(screen.getByTestId("clarification-dock-cancel"));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Your draft answer will be discarded.");
    await user.click(within(dialog).getByRole("button", { name: "Keep answering" }));
    expect(answerSessionClarification).not.toHaveBeenCalled();
    expect(choice(0)).toHaveAttribute("aria-pressed", "true");

    await user.click(screen.getByTestId("clarification-dock-cancel"));
    await user.click(
      within(await screen.findByRole("dialog")).getByRole("button", {
        name: "Cancel questions",
      })
    );
    await waitFor(() => {
      expect(answerSessionClarification).toHaveBeenCalledWith(
        ...answered({ cancel: true }, "clarify-three")
      );
    });
  });

  it("Should keep drafts with a retry after a failed send", async () => {
    const user = userEvent.setup();
    vi.mocked(answerSessionClarification).mockRejectedValueOnce(
      new SessionApiError("broker unavailable", 503, SESSION_ID)
    );
    renderQuestionnaire([releasePathPending]);

    await screen.findByTestId("clarification-dock-choices");
    await user.click(choice(0));
    await user.click(screen.getByRole("button", { name: /Send answer/ }));
    expect(await screen.findByTestId("clarification-dock-error")).toHaveTextContent(
      "Couldn't send your answer. Try again."
    );
    expect(choice(0)).toHaveAttribute("aria-pressed", "true");

    await user.click(screen.getByRole("button", { name: /Send answer/ }));
    await waitFor(() => {
      expect(screen.queryByTestId("clarification-dock")).not.toBeInTheDocument();
    });
  });

  // The daemon takes the first answer and gives a later one a 200, so a success is not a delivery.
  it.each<[string, () => void, string]>([
    [
      "another answer came first",
      () => {
        vi.mocked(answerSessionClarification).mockResolvedValueOnce({
          outcome: "already-resolved",
          request_id: "clarify-export-note",
          choice: null,
          choice_indices: [],
          fallback: false,
          text: "Share it now",
          resolved_answer: "Share it now",
          resolved_by: "operator",
        });
      },
      'Another answer reached the agent first: "Share it now".',
    ],
    [
      "the question closed",
      () => {
        vi.mocked(answerSessionClarification).mockRejectedValueOnce(
          new ClarificationNotAnswerableError(SESSION_ID, "clarify-export-note")
        );
      },
      "The question closed before your answer reached the agent.",
    ],
  ])(
    "Should keep a written answer with the reason until the operator dismisses it when %s",
    async (_case, settleElsewhere, reason) => {
      const user = userEvent.setup();
      const { queryClient } = renderQuestionnaire([exportNotePending]);
      await user.type(
        await screen.findByTestId("clarification-dock-text-input"),
        "Check the decisions"
      );
      settleElsewhere();
      vi.mocked(fetchSessionClarifications).mockResolvedValue([]);
      await user.click(screen.getByTestId("clarification-dock-submit"));

      expect(await screen.findByRole("alert")).toHaveTextContent(reason);
      // The pending read no longer has the question, and the answer is still on screen.
      await waitFor(() => expect(fetchSessionClarifications).toHaveBeenCalledTimes(2));
      await waitFor(() => expect(queryClient.isFetching()).toBe(0));
      expect(screen.getByTestId("clarification-dock-mode")).toHaveTextContent("Not sent");
      const kept = screen.getByTestId("clarification-dock-text-input");
      expect(kept).toHaveValue("Check the decisions");
      expect(kept).toHaveAttribute("readonly");
      expect(screen.queryByTestId("clarification-dock-submit")).not.toBeInTheDocument();
      expect(screen.queryByTestId("clarification-dock-cancel")).not.toBeInTheDocument();

      await user.click(screen.getByTestId("clarification-dock-open-panel"));
      const panel = within(await screen.findByRole("region", { name: "Questions panel" }));
      expect(panel.getByTestId("clarification-dock-text-input")).toHaveValue("Check the decisions");
      await user.click(panel.getByTestId("clarification-dock-dismiss"));

      await waitFor(() => expect(sessionRightRegion(SESSION_ID).kind).toBe("none"));
      expect(screen.queryByTestId("clarification-dock")).not.toBeInTheDocument();
      expect(answerSessionClarification).toHaveBeenCalledTimes(1);
    }
  );

  it("Should settle a retry when the recorded answer is the one it sends", async () => {
    const user = userEvent.setup();
    vi.mocked(answerSessionClarification).mockResolvedValueOnce({
      outcome: "already-resolved",
      request_id: "clarify-multiple",
      choice: null,
      choice_indices: [0, 2],
      fallback: false,
      text: "",
      resolved_by: "operator",
    });
    renderQuestionnaire([multiplePending]);

    await screen.findAllByTestId("clarification-dock-choice");
    await user.click(choice(2));
    await user.click(choice(0));
    await user.click(screen.getByTestId("clarification-dock-submit"));

    await waitFor(() => {
      expect(screen.queryByTestId("clarification-dock")).not.toBeInTheDocument();
    });
  });

  it("Should share a pending send, its error and retry across the dock and panel", async () => {
    const user = userEvent.setup();
    const send = createDeferred<Awaited<ReturnType<typeof answerSessionClarification>>>();
    vi.mocked(answerSessionClarification).mockReturnValueOnce(send.promise);
    renderQuestionnaire([releasePathPending]);

    await screen.findByTestId("clarification-dock-choices");
    await user.click(choice(0));
    await user.click(screen.getByTestId("clarification-dock-submit"));
    expect(choice(1)).toBeDisabled();
    await user.click(screen.getByTestId("clarification-dock-open-panel"));
    const panel = within(await screen.findByRole("region", { name: "Questions panel" }));
    expect(panel.getByTestId("clarification-dock-status")).toHaveTextContent("Sending your answer");
    expect(panel.getAllByTestId("clarification-dock-choice")[1]).toBeDisabled();
    expect(panel.getByTestId("clarification-dock-submit")).toBeDisabled();
    expect(panel.getByTestId("clarification-dock-cancel")).toBeDisabled();
    expect(answerSessionClarification).toHaveBeenCalledTimes(1);

    send.reject(new SessionApiError("broker unavailable", 503, SESSION_ID));
    const message = "Couldn't send your answer. Try again.";
    expect(await panel.findByRole("alert")).toHaveTextContent(message);
    await user.click(panel.getByRole("button", { name: "Close Questions panel" }));
    expect(await screen.findByTestId("clarification-dock-error")).toHaveTextContent(message);
    expect(choice(1)).toBeEnabled();
    expect(choice(0)).toHaveAttribute("aria-pressed", "true");
    await user.click(screen.getByTestId("clarification-dock-submit"));
    await waitFor(() => expect(screen.queryByTestId("clarification-dock")).not.toBeInTheDocument());
    expect(answerSessionClarification).toHaveBeenCalledTimes(2);
  });

  it("Should close the panel after sending its last cached question when refresh fails", async () => {
    const user = userEvent.setup();
    const send = createDeferred<Awaited<ReturnType<typeof answerSessionClarification>>>();
    vi.mocked(answerSessionClarification).mockReturnValueOnce(send.promise);
    const editable = questionnairePendingFixture({
      requestId: "clarify-environment",
      questions: [{ question: "Which environment?", choices: ["Staging", "Production"] }],
    });
    const { queryClient } = renderQuestionnaire([editable]);
    await user.click(await screen.findByTestId("clarification-dock-open-panel"));
    const panel = within(await screen.findByRole("region", { name: "Questions panel" }));
    vi.mocked(fetchSessionClarifications).mockRejectedValue(
      new SessionApiError("refresh unavailable", 503, SESSION_ID)
    );
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await screen.findByTestId("session-decision-dock-error");
    const input = panel.getByTestId("clarification-dock-text-input");
    await user.type(input, "Preview");
    await user.click(panel.getByTestId("clarification-dock-submit"));
    await waitFor(() => expect(input).toBeDisabled());
    expect(sessionRightRegion(SESSION_ID).kind).toBe("questions");
    fireEvent.change(input, { target: { value: "Production" } });
    expect(input).toHaveValue("Preview");
    expect(answerSessionClarification).toHaveBeenCalledWith(
      ...answered({ answers: [{ text: "Preview" }] }, editable.request_id)
    );
    send.resolve({
      choice: null,
      choice_indices: [],
      text: "",
      fallback: false,
      answers: [{ choice: null, choice_indices: [], text: "Preview" }],
    });
    await waitFor(() => expect(sessionRightRegion(SESSION_ID).kind).toBe("none"));
    expect(screen.queryByTestId("session-questions-panel")).not.toBeInTheDocument();
  });

  it("Should handle digit shortcuts only in the focused window and its own panel", async () => {
    const otherId = "sess-background";
    const background = { ...releasePathPending, request_id: "background", session_id: otherId };
    vi.mocked(fetchSessionClarifications).mockImplementation(async (_, id) => [
      id === SESSION_ID ? releasePathPending : background,
    ]);
    sessionRightRegionStore.trigger.opened({ sessionId: otherId, kind: "questions" });
    sessionRightRegionStore.trigger.opened({ sessionId: SESSION_ID, kind: "questions" });
    const { unmount } = render(
      <QueryClientProvider client={new QueryClient()}>
        <SessionQuestionnairePanel sessionId={otherId} workspaceId={WORKSPACE_ID} enabled={false} />
        <SessionQuestionnairePanel sessionId={SESSION_ID} workspaceId={WORKSPACE_ID} enabled />
      </QueryClientProvider>
    );
    await waitFor(() => expect(screen.getAllByTestId("session-questions-panel")).toHaveLength(2));
    const [inactive, active] = screen
      .getAllByTestId("session-questions-panel")
      .map(panel => within(panel).getAllByTestId("clarification-dock-choice")[0]!);
    fireEvent.keyDown(inactive!, { key: "1" });
    expect(inactive).toHaveAttribute("aria-pressed", "false");
    expect(active).toHaveAttribute("aria-pressed", "false");
    fireEvent.keyDown(document.body, { key: "1" });
    expect(inactive).toHaveAttribute("aria-pressed", "false");
    expect(active).toHaveAttribute("aria-pressed", "true");
    expect(answerSessionClarification).not.toHaveBeenCalled();
    unmount();
    sessionRightRegionStore.trigger.closed({ sessionId: otherId });
  });

  it("Should finish a cancellation after the sending panel unmounts", async () => {
    const user = userEvent.setup();
    const cancel = createDeferred<Awaited<ReturnType<typeof answerSessionClarification>>>();
    vi.mocked(answerSessionClarification).mockReturnValueOnce(cancel.promise);
    renderQuestionnaire([releasePathPending]);

    await user.click(await screen.findByTestId("clarification-dock-open-panel"));
    await user.click(screen.getByTestId("clarification-dock-cancel"));
    await user.click(screen.getByRole("button", { name: "Close Questions panel" }));
    expect(await screen.findByTestId("clarification-dock-status")).toHaveTextContent("Canceling");
    expect(screen.getByTestId("clarification-dock-cancel")).toBeDisabled();
    cancel.resolve({ canceled: true, choice: null, choice_indices: [], text: "", fallback: false });
    await waitFor(() => expect(screen.queryByTestId("clarification-dock")).not.toBeInTheDocument());
    expect(answerSessionClarification).toHaveBeenCalledTimes(1);
    expect(answerSessionClarification).toHaveBeenCalledWith(
      ...answered({ cancel: true }, releasePathPending.request_id)
    );
  });

  it("Should collapse to one line and expand again with the drafts kept", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([threeQuestions]);

    await screen.findByTestId("clarification-dock-choices");
    await user.click(choice(0));
    await user.click(screen.getByRole("button", { name: "Collapse questions" }));
    expect(screen.getByTestId("clarification-dock")).toHaveAttribute("data-expanded", "false");
    expect(screen.getByTestId("clarification-dock-summary")).toHaveTextContent("1 of 3 answered");
    expect(screen.queryByTestId("clarification-dock-choices")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Show/ }));
    expect(choice(0)).toHaveAttribute("aria-pressed", "true");
  });

  it("Should move focus between the last choice and the empty written answer without selecting", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([threeQuestions]);
    const input = await screen.findByTestId("clarification-dock-text-input");
    await user.click(input);
    await user.keyboard("{ArrowUp}");
    expect(choice(1)).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    expect(input).toHaveFocus();
    expect(choice(1)).toHaveAttribute("aria-pressed", "false");
    expect(answerSessionClarification).not.toHaveBeenCalled();
  });

  it("Should collapse on Escape and leave digits typed in the composer alone", async () => {
    renderQuestionnaire([threeQuestions]);
    await screen.findByTestId("clarification-dock");
    const composer = document.createElement("textarea");
    document.body.append(composer);

    fireEvent.keyDown(composer, { key: "2" });
    expect(choice(1)).toHaveAttribute("aria-pressed", "false");

    fireEvent.keyDown(document.body, { key: "Escape" });
    expect(screen.getByTestId("clarification-dock")).toHaveAttribute("data-expanded", "false");
    composer.remove();
  });

  it("Should mark an optional questionnaire as optional", async () => {
    renderQuestionnaire([exportGuidePending]);

    expect(await screen.findByTestId("clarification-dock-mode")).toHaveTextContent("Optional");
    expect(screen.getByTestId("clarification-dock")).toHaveAttribute("data-mode", "nonblocking");
  });

  it("Should open the Questions panel in one click and edit the same drafts there", async () => {
    const user = userEvent.setup();
    renderQuestionnaire([threeQuestions]);

    await screen.findByTestId("clarification-dock-choices");
    await user.click(choice(0));
    await user.click(screen.getByTestId("clarification-dock-open-panel"));
    expect(sessionRightRegion(SESSION_ID).kind).toBe("questions");

    const panel = await screen.findByTestId("session-questions-panel");
    // The dock hides while the panel shows the questionnaire.
    expect(screen.queryByTestId("clarification-dock")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-questions-panel-progress")).toHaveTextContent(
      "1 of 3 answered"
    );
    const rows = within(panel).getAllByTestId("session-questions-panel-row");
    expect(rows[0]).toHaveAttribute("data-answered", "true");

    await user.click(within(rows[1]!).getByRole("button", { name: /What should the note say/ }));
    await user.type(screen.getByTestId("clarification-dock-text-input"), "From the panel");
    expect(screen.getByTestId("session-questions-panel-progress")).toHaveTextContent(
      "2 of 3 answered"
    );

    await user.click(screen.getByRole("button", { name: "Close Questions panel" }));
    expect(sessionRightRegion(SESSION_ID).kind).toBe("none");
    expect(await screen.findByTestId("clarification-dock")).toBeInTheDocument();
    const steps = screen.getAllByTestId("clarification-dock-step");
    expect(steps.map(step => step.getAttribute("data-answered"))).toEqual([
      "true",
      "true",
      "false",
    ]);
  });

  it("Should keep the questionnaire in the dock where the host has no Questions panel", async () => {
    renderQuestionnaire([threeQuestions], { questionsPanel: false });

    await screen.findByTestId("clarification-dock");
    expect(screen.queryByTestId("clarification-dock-open-panel")).not.toBeInTheDocument();
  });

  // Invariant (US-012 / #105 / #111 / #112): "See the talk" shows in the dock and panel for real
  // daemon transcripts whether the synthetic `clarify:<id>` message precedes `tool-compozy__clarify`
  // (live & cold-load race), follows it, or arrives before the tool call; opens the first message
  // with ring, and stays absent for operator turns, unloaded history, and surfaces without a drawer.
  it("UT-031: Should show See the talk in dock and panel for an agent-started turn and open the first message, and hide it for operator or unloaded turns", async () => {
    const user = userEvent.setup();

    // Several agent messages started the turn (real daemon wire shape where `clarify:<id>` arrives
    // before the assistant `tool-compozy__clarify` entry): opens the first initiating message.
    const { messages: agentMessages, agentIndex } = buildTalkTranscript([
      operatorPromptWireMessage("msg-hello", "hello reviewer", "turn-hello"),
      {
        id: "turn-hello",
        role: "assistant",
        parts: [{ type: "text", id: "turn-hello-text-1", text: "Ready to review.", state: "done" }],
      } as unknown as SessionMessage,
      agentPromptWireMessage("msg-agent-1", "sess-lead", "Check the rollout path.", "turn-agent"),
      agentPromptWireMessage(
        "msg-agent-2",
        "sess-helper",
        "Also confirm the canary step.",
        "turn-agent"
      ),
      ...clarifyTurnWireMessages(
        "turn-agent",
        releasePathPending.request_id,
        releasePathPending.question,
        "clarify-first"
      ),
    ]);
    const firstItem = itemOfRow(agentIndex, transcriptRowKey("msg-agent-1", null));
    expect(firstItem).not.toBeNull();
    const drawerStore = sessionWindowDrawerLogic.createStore();

    const first = renderQuestionnaire([releasePathPending], {
      agentIndex,
      drawerStore,
      messages: agentMessages,
    });
    const dockTalk = await screen.findByTestId("clarification-see-the-talk");
    expect(dockTalk).toHaveTextContent("See the talk");
    await user.click(dockTalk);
    expect(drawerStore.getSnapshot().context.messages.target).toMatchObject({
      itemKey: firstItem!.key,
      ring: true,
    });
    expect(drawerStore.getSnapshot().context.messages.target?.needles).toBeUndefined();

    drawerStore.trigger.messagesHidden();
    await user.click(screen.getByTestId("clarification-dock-open-panel"));
    await screen.findByTestId("session-questions-panel");
    const panelTalk = screen.getByTestId("clarification-see-the-talk");
    expect(panelTalk).toHaveTextContent("See the talk");
    await user.click(panelTalk);
    expect(drawerStore.getSnapshot().context.messages.target).toMatchObject({
      itemKey: firstItem!.key,
      ring: true,
    });
    expect(drawerStore.getSnapshot().context.messages.target?.needles).toBeUndefined();
    first.unmount();
    sessionRightRegionStore.trigger.closed({ sessionId: SESSION_ID });

    // Tool-first and live clarify-before-tool-arrival layouts resolve the same initiating message.
    for (const order of ["tool-first", "clarify-only"] as const) {
      const variant = buildTalkTranscript([
        agentPromptWireMessage(
          "msg-agent-order",
          "sess-lead",
          "Which billing tier should we migrate first?",
          "turn-order"
        ),
        ...clarifyTurnWireMessages(
          "turn-order",
          releasePathPending.request_id,
          releasePathPending.question,
          order
        ),
      ]);
      const variantItem = itemOfRow(variant.agentIndex, transcriptRowKey("msg-agent-order", null))!;
      const mounted = renderQuestionnaire([releasePathPending], {
        agentIndex: variant.agentIndex,
        drawerStore,
        messages: variant.messages,
      });
      const talk = await screen.findByTestId("clarification-see-the-talk");
      await user.click(talk);
      expect(drawerStore.getSnapshot().context.messages.target).toMatchObject({
        itemKey: variantItem.key,
        ring: true,
      });
      mounted.unmount();
    }

    // Operator-started turn: button is absent in both dock and panel (all orders).
    for (const order of ["clarify-first", "tool-first", "clarify-only"] as const) {
      const { messages: operatorMessages, agentIndex: operatorIndex } = buildTalkTranscript([
        operatorPromptWireMessage(
          "msg-operator",
          "Please check the rollout path.",
          "turn-operator"
        ),
        ...clarifyTurnWireMessages(
          "turn-operator",
          releasePathPending.request_id,
          releasePathPending.question,
          order
        ),
      ]);
      const second = renderQuestionnaire([releasePathPending], {
        agentIndex: operatorIndex,
        drawerStore,
        messages: operatorMessages,
      });
      await screen.findByTestId("clarification-dock");
      expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
      await user.click(screen.getByTestId("clarification-dock-open-panel"));
      await screen.findByTestId("session-questions-panel");
      expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
      second.unmount();
      sessionRightRegionStore.trigger.closed({ sessionId: SESSION_ID });
    }

    // Starting agent message not loaded: button is absent.
    const { messages: unloadedMessages, agentIndex: unloadedIndex } = buildTalkTranscript(
      clarifyTurnWireMessages(
        "turn-unloaded",
        releasePathPending.request_id,
        releasePathPending.question,
        "clarify-first"
      ),
      { startLoaded: false }
    );
    const third = renderQuestionnaire([releasePathPending], {
      agentIndex: unloadedIndex,
      drawerStore,
      messages: unloadedMessages,
    });
    await screen.findByTestId("clarification-dock");
    expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
    third.unmount();

    // No drawer/index context: button is absent even with agent-started messages.
    renderQuestionnaire([releasePathPending], {
      agentIndex: null,
      drawerStore: null,
      messages: agentMessages,
    });
    await screen.findByTestId("clarification-dock");
    expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
  });

  // Invariant (AM-14 / US-012.EC-1): An operator-started turn that receives an intervening
  // session steer before a synthetic clarify message never offers "See the talk", and a turn whose
  // starting prompt is outside loaded history also omits it (in both clarify-first and tool-first).
  it("AM-14: Should hide See the talk when an operator turn gets an intervening session steer or its starting prompt is unloaded", async () => {
    const user = userEvent.setup();
    const drawerStore = sessionWindowDrawerLogic.createStore();

    const assistantSegment = (id: string, turnId: string, text: string): SessionMessage =>
      ({
        id,
        role: "assistant",
        metadata: id === turnId ? undefined : { turn_id: turnId },
        parts: [{ type: "text", id: `${id}-text`, text, state: "done" }],
      }) as unknown as SessionMessage;

    for (const order of ["clarify-first", "tool-first"] as const) {
      const { messages: steeredOperatorMessages, agentIndex: steeredOperatorIndex } =
        buildTalkTranscript([
          operatorPromptWireMessage("msg-op-start", "Run the rollout check.", "turn-op-steered"),
          assistantSegment("turn-op-steered", "turn-op-steered", "Starting rollout check..."),
          agentPromptWireMessage("msg-steer-in", "sess-peer", "Also check the canary flag."),
          ...clarifyTurnWireMessages(
            "turn-op-steered-2",
            releasePathPending.request_id,
            releasePathPending.question,
            order
          ).map(msg =>
            msg.id === "turn-op-steered-2"
              ? ({ ...msg, metadata: { turn_id: "turn-op-steered" } } as unknown as SessionMessage)
              : msg
          ),
        ]);

      const first = renderQuestionnaire([releasePathPending], {
        agentIndex: steeredOperatorIndex,
        drawerStore,
        messages: steeredOperatorMessages,
      });
      await screen.findByTestId("clarification-dock");
      expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
      await user.click(screen.getByTestId("clarification-dock-open-panel"));
      await screen.findByTestId("session-questions-panel");
      expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
      first.unmount();
      sessionRightRegionStore.trigger.closed({ sessionId: SESSION_ID });

      // Starting prompt is outside loaded history, with an intervening steer inside the loaded tail.
      const { messages: unloadedStartMessages, agentIndex: unloadedStartIndex } =
        buildTalkTranscript(
          [
            assistantSegment(
              "turn-unloaded-steered",
              "turn-unloaded-steered",
              "Continuing turn..."
            ),
            agentPromptWireMessage("msg-unloaded-steer", "sess-peer", "Steer mid-turn."),
            ...clarifyTurnWireMessages(
              "turn-unloaded-steered-2",
              releasePathPending.request_id,
              releasePathPending.question,
              order
            ).map(msg =>
              msg.id === "turn-unloaded-steered-2"
                ? ({
                    ...msg,
                    metadata: { turn_id: "turn-unloaded-steered" },
                  } as unknown as SessionMessage)
                : msg
            ),
          ],
          { startLoaded: false }
        );

      const second = renderQuestionnaire([releasePathPending], {
        agentIndex: unloadedStartIndex,
        drawerStore,
        messages: unloadedStartMessages,
      });
      await screen.findByTestId("clarification-dock");
      expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
      second.unmount();
    }

    // Positive control: an agent-started turn with a later steer still opens the starting message.
    const { messages: agentSteeredMessages, agentIndex: agentSteeredIndex } = buildTalkTranscript([
      agentPromptWireMessage(
        "msg-agent-start",
        "sess-lead",
        "Kick off the rollout.",
        "turn-agent-steered"
      ),
      assistantSegment("turn-agent-steered", "turn-agent-steered", "Starting..."),
      agentPromptWireMessage("msg-agent-steer", "sess-helper", "Steer mid-turn."),
      ...clarifyTurnWireMessages(
        "turn-agent-steered-2",
        releasePathPending.request_id,
        releasePathPending.question,
        "clarify-first"
      ).map(msg =>
        msg.id === "turn-agent-steered-2"
          ? ({ ...msg, metadata: { turn_id: "turn-agent-steered" } } as unknown as SessionMessage)
          : msg
      ),
    ]);
    const startingItem = itemOfRow(agentSteeredIndex, transcriptRowKey("msg-agent-start", null))!;
    renderQuestionnaire([releasePathPending], {
      agentIndex: agentSteeredIndex,
      drawerStore,
      messages: agentSteeredMessages,
    });
    const talkButton = await screen.findByTestId("clarification-see-the-talk");
    await user.click(talkButton);
    expect(drawerStore.getSnapshot().context.messages.target).toMatchObject({
      itemKey: startingItem.key,
      ring: true,
    });
  });

  // Invariant (5099856116): Tool-call lookup only matches a `compozy__clarify` tool call whose
  // carried request identifier matches `requestId` (in any position). An untied call or another
  // request's call never surfaces "See the talk".
  it("Should hide See the talk when a clarify tool call cannot be tied to requestId and match a tied call in any position", async () => {
    const user = userEvent.setup();
    const drawerStore = sessionWindowDrawerLogic.createStore();

    const closedQuestionA = questionnairePendingFixture({
      requestId: "clarify-closed-a",
      questions: [{ question: "Should we keep the old retention policy?", choices: ["Yes", "No"] }],
    });
    const newerQuestionB = questionnairePendingFixture({
      requestId: "clarify-live-b",
      questions: [{ question: "Which region launches next?", choices: ["US", "EU"] }],
    });

    sessionQuestionnaireStore.trigger.closed({
      clarification: closedQuestionA,
      closure: { kind: "closed" },
      requestId: closedQuestionA.request_id,
      sessionId: SESSION_ID,
    });

    const untiedLive = buildTalkTranscript(
      [
        agentPromptWireMessage("msg-agent-b", "sess-lead", "Kick off region launch B.", "turn-b"),
        clarifyToolWireMessage("turn-b", newerQuestionB.question),
      ],
      { startLoaded: false }
    );

    const first = renderQuestionnaire([newerQuestionB], {
      agentIndex: untiedLive.agentIndex,
      drawerStore,
      messages: untiedLive.messages,
    });
    await screen.findByTestId("clarification-dock");
    expect(screen.getByTestId("clarification-dock-question")).toHaveTextContent(
      "Should we keep the old retention policy?"
    );
    expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
    first.unmount();

    // Nonblocking `compozy__clarify` call carrying `pending_request_id` for B (even when a later
    // operator turn follows B) must stay hidden for A and show "See the talk" for B once dismissed.
    const tiedLive = buildTalkTranscript([
      agentPromptWireMessage("msg-agent-b", "sess-lead", "Kick off region launch B.", "turn-b"),
      clarifyToolWireMessage("turn-b", newerQuestionB.question, {
        state: "output-available",
        output: { pending: true, pending_request_id: newerQuestionB.request_id },
      }),
      operatorPromptWireMessage("msg-op-later", "Also check the dashboard.", "turn-later"),
      {
        id: "turn-later",
        role: "assistant",
        parts: [{ type: "text", id: "turn-later-text", text: "Checked.", state: "done" }],
      } as unknown as SessionMessage,
    ]);
    const itemB = itemOfRow(tiedLive.agentIndex, transcriptRowKey("msg-agent-b", null))!;

    const second = renderQuestionnaire([newerQuestionB], {
      agentIndex: tiedLive.agentIndex,
      drawerStore,
      messages: tiedLive.messages,
    });
    await screen.findByTestId("clarification-dock");
    expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();

    await user.click(screen.getByTestId("clarification-dock-dismiss"));
    const talkButton = await screen.findByTestId("clarification-see-the-talk");
    await user.click(talkButton);
    expect(drawerStore.getSnapshot().context.messages.target).toMatchObject({
      itemKey: itemB.key,
      ring: true,
    });
    second.unmount();
  });

  // Invariant (5099856125): At narrow widths (340–380 px, >= @xs), an expanded agent-started dock
  // with "See the talk", "Open in panel", and Collapse must allow the header and action group to
  // wrap so every control stays inside the dock.
  it("Should allow the expanded dock header and action controls to wrap at narrow widths so Collapse stays inside the dock", async () => {
    const drawerStore = sessionWindowDrawerLogic.createStore();
    const { messages: agentMessages, agentIndex } = buildTalkTranscript([
      agentPromptWireMessage(
        "msg-narrow-1",
        "sess-lead",
        "Review the narrow dock layout.",
        "turn-narrow"
      ),
      ...clarifyTurnWireMessages("turn-narrow", threeQuestions.request_id, threeQuestions.question),
    ]);

    renderQuestionnaire([threeQuestions, releasePathPending], {
      agentIndex,
      drawerStore,
      messages: agentMessages,
    });

    const dock = await screen.findByTestId("clarification-dock");
    const head = dock.querySelector<HTMLElement>('[data-slot="dock-head"]');
    expect(head).not.toBeNull();
    const talkButton = await screen.findByTestId("clarification-see-the-talk");
    const openPanelButton = screen.getByTestId("clarification-dock-open-panel");
    const collapseButton = screen.getByTestId("clarification-dock-toggle");
    const actionsGroup = collapseButton.parentElement;

    expect(head).toContainElement(talkButton);
    expect(head).toContainElement(openPanelButton);
    expect(head).toContainElement(collapseButton);
    expect(actionsGroup).toContainElement(talkButton);
    expect(actionsGroup).toContainElement(openPanelButton);

    // Neither the header row nor the action group may lock into nowrap/shrink-0 at @xs (340–380 px).
    expect(head!.className).toContain("flex-wrap");
    expect(head!.className).not.toMatch(/(?:^|\s)(?:@xs:)?flex-nowrap(?:\s|$)/);
    expect(actionsGroup!.className).toContain("flex-wrap");
    expect(actionsGroup!.className).not.toMatch(/(?:^|\s)shrink-0(?:\s|$)/);
  });

  // Invariant (R4-01): Only the initial `pending` clarify event may resolve a turn by adjacency.
  // A late terminal event (`resolved`, `canceled`, `timed_out`) for an unloaded operator question
  // that lands beside a different agent turn must never link that agent turn.
  it("Should hide See the talk when only a terminal clarify event for an unloaded question lands beside another agent turn (R4-01)", async () => {
    const drawerStore = sessionWindowDrawerLogic.createStore();
    const closedQuestionA = questionnairePendingFixture({
      requestId: "clarify-late-a",
      questions: [{ question: "Keep legacy retention?", choices: ["Yes", "No"] }],
    });

    for (const status of ["resolved", "canceled", "timed_out"] as const) {
      sessionQuestionnaireStore.trigger.closed({
        clarification: closedQuestionA,
        closure:
          status === "resolved"
            ? { kind: "answered-elsewhere", answer: "Yes" }
            : { kind: "closed" },
        requestId: closedQuestionA.request_id,
        sessionId: SESSION_ID,
      });

      const lateClosure = buildTalkTranscript(
        [
          {
            id: "turn-prev",
            role: "assistant",
            parts: [{ type: "text", id: "turn-prev-text", text: "Earlier turn.", state: "done" }],
          } as unknown as SessionMessage,
          agentPromptWireMessage("msg-agent-b", "sess-lead", "Start turn B.", "turn-b"),
          clarifyEventWireMessage(closedQuestionA.request_id, closedQuestionA.question, {
            status,
            ...(status === "resolved"
              ? { answer: { choice: 0, choice_indices: [], text: "" } }
              : {}),
          }),
          {
            id: "turn-b",
            role: "assistant",
            parts: [{ type: "text", id: "turn-b-text", text: "Working on B.", state: "done" }],
          } as unknown as SessionMessage,
        ],
        { startLoaded: false }
      );

      const view = renderQuestionnaire([], {
        agentIndex: lateClosure.agentIndex,
        drawerStore,
        messages: lateClosure.messages,
      });
      await screen.findByTestId("clarification-dock");
      expect(screen.getByTestId("clarification-dock-question")).toHaveTextContent(
        "Keep legacy retention?"
      );
      expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
      view.unmount();
    }
  });

  // Invariant (R4-02): Replayed nonblocking `compozy__clarify` tool results store the provider
  // payload under `raw.raw_output.result.structuredContent.pending_request_id` alongside a plain
  // text preview. The lookup must decode that stored envelope even without a synthetic clarify row.
  it("Should match a replayed nonblocking clarify tool call through its stored structuredContent envelope with a plain preview (R4-02)", async () => {
    const user = userEvent.setup();
    const drawerStore = sessionWindowDrawerLogic.createStore();
    const replayedQuestion = questionnairePendingFixture({
      requestId: "clarify-replayed-b",
      questions: [{ question: "Which region launches next?", choices: ["US", "EU"] }],
    });

    const preview =
      "Question submitted. Continue independent work. If the user answers, you will receive a follow-up.";
    const replayed = buildTalkTranscript([
      agentPromptWireMessage("msg-agent-b", "sess-lead", "Kick off region launch B.", "turn-b"),
      clarifyToolWireMessage("turn-b", replayedQuestion.question, {
        state: "output-available",
        output: {
          type: "tool_result",
          turn_id: "turn-b",
          raw: {
            content: preview,
            raw_output: {
              error: null,
              result: {
                content: [{ type: "text", text: preview }],
                structuredContent: {
                  choice: null,
                  choice_indices: [],
                  text: "",
                  fallback: false,
                  pending: true,
                  pending_request_id: replayedQuestion.request_id,
                },
              },
            },
          },
        },
      }),
      operatorPromptWireMessage("msg-op-later", "Also check the dashboard.", "turn-later"),
      {
        id: "turn-later",
        role: "assistant",
        parts: [{ type: "text", id: "turn-later-text", text: "Checked.", state: "done" }],
      } as unknown as SessionMessage,
    ]);
    const itemB = itemOfRow(replayed.agentIndex, transcriptRowKey("msg-agent-b", null))!;

    renderQuestionnaire([replayedQuestion], {
      agentIndex: replayed.agentIndex,
      drawerStore,
      messages: replayed.messages,
    });
    const talkButton = await screen.findByTestId("clarification-see-the-talk");
    await user.click(talkButton);
    expect(drawerStore.getSnapshot().context.messages.target).toMatchObject({
      itemKey: itemB.key,
      ring: true,
    });
  });

  // Invariant (R4-02): Free-text answer payloads in another blocking `compozy__clarify` result are
  // opaque user text and must never match `requestId` or hijack an operator-started question.
  it("Should ignore request IDs quoted inside a blocking clarify answer text (R4-02)", async () => {
    const drawerStore = sessionWindowDrawerLogic.createStore();
    const operatorQuestion = questionnairePendingFixture({
      requestId: "clarify-op-a",
      questions: [{ question: "Confirm production cutover?", choices: ["Yes", "No"] }],
    });

    const quotedPayload = JSON.stringify({
      request_id: operatorQuestion.request_id,
      pending_request_id: operatorQuestion.request_id,
    });

    for (const answerOutput of [
      {
        choice: null,
        choice_indices: [],
        text: quotedPayload,
        fallback: false,
      },
      {
        type: "tool_result",
        turn_id: "turn-agent-c",
        raw: {
          content: quotedPayload,
          raw_output: {
            error: null,
            result: {
              content: [{ type: "text", text: "Clarification answered." }],
              structuredContent: {
                choice: null,
                choice_indices: [],
                text: quotedPayload,
                fallback: false,
              },
            },
          },
        },
      },
    ]) {
      const hijacked = buildTalkTranscript([
        operatorPromptWireMessage("msg-op-a", "Run the cutover checklist.", "turn-op-a"),
        ...clarifyTurnWireMessages(
          "turn-op-a",
          operatorQuestion.request_id,
          operatorQuestion.question
        ),
        agentPromptWireMessage(
          "msg-agent-c",
          "sess-lead",
          "Ask about a separate topic.",
          "turn-agent-c"
        ),
        clarifyToolWireMessage("turn-agent-c", "Paste JSON note", {
          state: "output-available",
          output: answerOutput,
        }),
      ]);

      const view = renderQuestionnaire([operatorQuestion], {
        agentIndex: hijacked.agentIndex,
        drawerStore,
        messages: hijacked.messages,
      });
      await screen.findByTestId("clarification-dock");
      expect(screen.queryByTestId("clarification-see-the-talk")).not.toBeInTheDocument();
      view.unmount();
    }
  });
});
