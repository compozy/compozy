import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("@/systems/session/adapters/session-clarification-api", async importOriginal => {
  const actual =
    await importOriginal<typeof import("@/systems/session/adapters/session-clarification-api")>();
  return {
    ...actual,
    answerSessionClarification: vi.fn(),
    fetchSessionClarifications: vi.fn(),
  };
});

import {
  answerSessionClarification,
  ClarificationNotAnswerableError,
  fetchSessionClarifications,
} from "@/systems/session/adapters/session-clarification-api";
import { SessionApiError } from "@/systems/session/adapters/session-api";
import { sessionDetailOptions } from "@/systems/session/lib/query-options";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import { SessionBusyInputRefusalError } from "@/systems/session/lib/session-busy-input-refusal";
import { answerSessionAsk } from "@/systems/session/lib/session-ask-answer";
import { sessionAsks } from "@/systems/session/lib/session-asks";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import type {
  ClarificationPending,
  SessionBusyInputDraft,
  SessionPendingInteraction,
} from "@/systems/session/types";
import { useClarificationComposerAnswer } from "@/systems/session/hooks/use-clarification-composer-answer";
import {
  useAnswerSessionClarification,
  useClarificationSubmission,
  useSessionClarifications,
} from "@/systems/session/hooks/use-session-clarifications";
import { createDeferred } from "@/test/event-recorder";

const WS = "ws_alpha";
const OTHER_WS = "ws_other";
const ID = "sess-001";
const OTHER_ID = "sess-002";
const STUDIO = "cmp_studio";

function createWrapper(queryClient: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
}

function setup() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const invalidate = vi.spyOn(queryClient, "invalidateQueries");
  return { invalidate, queryClient, wrapper: createWrapper(queryClient) };
}

afterEach(() => {
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

describe("useAnswerSessionClarification", () => {
  it("Should reconcile the owning clarification and transcript after a successful answer", async () => {
    vi.mocked(answerSessionClarification).mockResolvedValue({
      outcome: "answered",
      request_id: "req-1",
      choice: 0,
      choice_indices: [],
      fallback: false,
      text: "",
    });
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useAnswerSessionClarification(WS, ID), { wrapper });

    await result.current.mutateAsync({ requestId: "req-1", body: { choice_index: 0 } });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        exact: true,
        queryKey: sessionKeys.clarifications(WS, ID),
      });
      expect(invalidate).toHaveBeenCalledWith({
        exact: true,
        queryKey: sessionKeys.transcript(WS, ID),
      });
    });
    expect(invalidate).not.toHaveBeenCalledWith({
      exact: true,
      queryKey: sessionKeys.clarifications(OTHER_WS, ID),
    });
    expect(invalidate).not.toHaveBeenCalledWith({
      exact: true,
      queryKey: sessionKeys.clarifications(WS, OTHER_ID),
    });
  });

  it("Should keep a pending cancellation visible when a newer write finishes first", async () => {
    const first = createDeferred<Awaited<ReturnType<typeof answerSessionClarification>>>();
    vi.mocked(answerSessionClarification).mockReturnValueOnce(first.promise).mockResolvedValueOnce({
      choice: null,
      choice_indices: [],
      text: "Preview",
      fallback: false,
    });
    const { wrapper } = setup();
    const { result } = renderHook(
      () => ({
        mutation: useAnswerSessionClarification(WS, ID),
        submission: useClarificationSubmission(WS, ID, "req-1"),
      }),
      { wrapper }
    );
    const cancellation = result.current.mutation.mutateAsync({
      requestId: "req-1",
      body: { cancel: true },
    });
    await waitFor(() => expect(result.current.submission.pending).toBe(true));
    await result.current.mutation.mutateAsync({ requestId: "req-1", body: { text: "Preview" } });
    await waitFor(() => expect(result.current.mutation.isSuccess).toBe(true));
    expect(result.current.submission).toMatchObject({ pending: true, kind: "cancel" });
    first.resolve({ choice: null, choice_indices: [], text: "", fallback: false, canceled: true });
    await cancellation;
    await waitFor(() => expect(result.current.submission.pending).toBe(false));
  });

  it("Should re-read the exact owner after a terminal-gone failure", async () => {
    vi.mocked(answerSessionClarification).mockRejectedValue(
      new ClarificationNotAnswerableError(ID, "req-1")
    );
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useAnswerSessionClarification(WS, ID), { wrapper });

    await expect(
      result.current.mutateAsync({ requestId: "req-1", body: { text: "late" } })
    ).rejects.toBeInstanceOf(ClarificationNotAnswerableError);

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        exact: true,
        queryKey: sessionKeys.clarifications(WS, ID),
      });
    });
  });
});

const PENDING: ClarificationPending = {
  agent_name: "claude",
  asked_at: "2026-11-18T22:00:00Z",
  choices: ["Ship it", "Hold"],
  choices_only: false,
  multiple: false,
  truncated_choices: 0,
  deadline: "0001-01-01T00:00:00Z",
  question: "Ship the release?",
  request_id: "req-1",
  session_id: ID,
};

const NEXT: ClarificationPending = { ...PENDING, question: "Which region?", request_id: "req-2" };

type Attachment = SessionBusyInputDraft["attachments"][number];

function draft(message: string, attachments: Attachment[] = []) {
  return { attachments, message } satisfies SessionBusyInputDraft;
}

async function renderComposerAnswer(
  pending: ClarificationPending[],
  options: { stopPhase?: string } = {}
) {
  vi.mocked(fetchSessionClarifications).mockResolvedValue(pending);
  const { wrapper } = setup();
  const { result } = renderHook(
    () => useClarificationComposerAnswer({ sessionId: ID, workspaceId: WS, ...options }),
    {
      wrapper,
    }
  );
  await waitFor(() => {
    expect(fetchSessionClarifications).toHaveBeenCalled();
  });
  if (pending.length > 0 && options.stopPhase !== "stopping") {
    await waitFor(() => {
      expect(result.current.pending?.request_id).toBe(pending[0]?.request_id);
    });
  }
  return result;
}

describe("useClarificationComposerAnswer", () => {
  it("Should keep the second draft out of the queue while a response is in flight", async () => {
    const send = createDeferred<Awaited<ReturnType<typeof answerSessionClarification>>>();
    vi.mocked(answerSessionClarification).mockReturnValueOnce(send.promise);
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING]);
    const first = result.current.answering(steer)?.(draft("First"));
    await waitFor(() => expect(answerSessionClarification).toHaveBeenCalledTimes(1));
    await expect(result.current.answering(steer)?.(draft("Second"))).rejects.toBeInstanceOf(
      SessionBusyInputRefusalError
    );
    send.resolve({ choice: null, choice_indices: [], text: "First", fallback: false });
    await first;
    expect(answerSessionClarification).toHaveBeenCalledTimes(1);
    expect(steer).not.toHaveBeenCalled();
  });

  it("Should answer the pending clarification with a composer send instead of steering behind it", async () => {
    vi.mocked(answerSessionClarification).mockResolvedValue({
      outcome: "answered",
      request_id: "req-1",
      choice: null,
      choice_indices: [],
      fallback: false,
      text: "Ship it on Friday",
    });
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING]);

    await result.current.answering(steer)?.(draft("  Ship it on Friday  "));

    expect(answerSessionClarification).toHaveBeenCalledWith(
      WS,
      ID,
      "req-1",
      {
        text: "Ship it on Friday",
      },
      undefined,
      "local"
    );
    expect(steer).not.toHaveBeenCalled();
  });

  it("Should keep the draft and name the winner when another answer reached the agent first", async () => {
    vi.mocked(answerSessionClarification).mockResolvedValue({
      outcome: "already-resolved",
      request_id: "req-1",
      choice: 1,
      choice_indices: [],
      fallback: false,
      text: "",
      resolved_answer: "Hold",
      resolved_by: "operator",
    });
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING]);
    vi.mocked(fetchSessionClarifications).mockResolvedValue([]);
    const sent = draft("Ship it on Friday");

    const refused = result.current.answering(steer)?.(sent);
    await expect(refused).rejects.toBeInstanceOf(SessionBusyInputRefusalError);
    await expect(refused).rejects.toThrow('another answer reached the agent first: "Hold"');
    expect(steer).not.toHaveBeenCalled();

    // The question is gone, so the same text goes to the agent as an ordinary send.
    await waitFor(() => expect(result.current.pending).toBeNull());
    await result.current.answering(steer)?.(sent);
    expect(steer).toHaveBeenCalledExactlyOnceWith(sent);
  });

  it("Should read a retry as sent when the recorded answer is its own text", async () => {
    vi.mocked(answerSessionClarification)
      .mockRejectedValueOnce(new TypeError("Failed to fetch"))
      .mockResolvedValueOnce({
        outcome: "already-resolved",
        request_id: "req-1",
        choice: null,
        choice_indices: [],
        fallback: false,
        text: "Ship it on Friday",
        resolved_answer: "Ship it on Friday",
        resolved_by: "operator",
      });
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING]);
    const sent = draft("Ship it on Friday");
    await expect(result.current.answering(steer)?.(sent)).rejects.toBeInstanceOf(
      SessionBusyInputRefusalError
    );

    await result.current.answering(steer)?.(sent);

    expect(answerSessionClarification).toHaveBeenCalledTimes(2);
    expect(steer).not.toHaveBeenCalled();
  });

  it("Should answer the next pending question when the docked one settled first", async () => {
    vi.mocked(answerSessionClarification)
      .mockRejectedValueOnce(new ClarificationNotAnswerableError(ID, "req-1"))
      .mockResolvedValueOnce({
        outcome: "answered",
        request_id: "req-2",
        choice: null,
        choice_indices: [],
        fallback: false,
        text: "Europe",
      });
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING, NEXT]);
    vi.mocked(fetchSessionClarifications).mockResolvedValue([NEXT]);

    await result.current.answering(steer)?.(draft("Europe"));

    expect(answerSessionClarification).toHaveBeenLastCalledWith(
      WS,
      ID,
      "req-2",
      {
        text: "Europe",
      },
      undefined,
      "local"
    );
    expect(steer).not.toHaveBeenCalled();
  });

  it("Should keep the draft when the re-read after a settled question fails", async () => {
    vi.mocked(answerSessionClarification).mockRejectedValue(
      new ClarificationNotAnswerableError(ID, "req-1")
    );
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING]);
    vi.mocked(fetchSessionClarifications).mockRejectedValue(new TypeError("Failed to fetch"));

    await expect(result.current.answering(steer)?.(draft("Ship it"))).rejects.toBeInstanceOf(
      SessionBusyInputRefusalError
    );
    expect(steer).not.toHaveBeenCalled();
  });

  it("Should keep routing to the last known question after its read failed", async () => {
    vi.mocked(answerSessionClarification)
      .mockRejectedValueOnce(new ClarificationNotAnswerableError(ID, "req-1"))
      .mockRejectedValueOnce(new ClarificationNotAnswerableError(ID, "req-1"))
      .mockResolvedValueOnce({
        outcome: "answered",
        request_id: "req-2",
        choice: null,
        choice_indices: [],
        fallback: false,
        text: "Europe",
      });
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING]);
    vi.mocked(fetchSessionClarifications).mockRejectedValue(new TypeError("Failed to fetch"));
    await expect(result.current.answering(steer)?.(draft("Europe"))).rejects.toBeInstanceOf(
      SessionBusyInputRefusalError
    );
    await waitFor(() => {
      expect(result.current.answering(steer)).not.toBe(steer);
    });
    vi.mocked(fetchSessionClarifications).mockResolvedValue([NEXT]);

    await result.current.answering(steer)?.(draft("Europe"));

    expect(answerSessionClarification).toHaveBeenLastCalledWith(
      WS,
      ID,
      "req-2",
      {
        text: "Europe",
      },
      undefined,
      "local"
    );
    expect(steer).not.toHaveBeenCalled();
  });

  it("Should send the draft only once a read proves every chased question settled", async () => {
    vi.mocked(answerSessionClarification)
      .mockRejectedValueOnce(new ClarificationNotAnswerableError(ID, "req-1"))
      .mockRejectedValueOnce(new ClarificationNotAnswerableError(ID, "req-2"));
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING]);
    // The next question waits until the composer has tried it, then settles too.
    vi.mocked(fetchSessionClarifications).mockImplementation(async () =>
      vi.mocked(answerSessionClarification).mock.calls.some(call => call[2] === "req-2")
        ? []
        : [NEXT]
    );
    const sent = draft("Europe");

    await result.current.answering(steer)?.(sent);

    expect(answerSessionClarification).toHaveBeenLastCalledWith(
      WS,
      ID,
      "req-2",
      {
        text: "Europe",
      },
      undefined,
      "local"
    );
    expect(steer).toHaveBeenCalledExactlyOnceWith(sent);
  });

  it("Should send the draft as before when no question waits any more", async () => {
    vi.mocked(answerSessionClarification).mockRejectedValue(
      new ClarificationNotAnswerableError(ID, "req-1")
    );
    const queue = vi.fn();
    const result = await renderComposerAnswer([PENDING]);
    vi.mocked(fetchSessionClarifications).mockResolvedValue([]);
    const sent = draft("Never mind, go ahead");

    await result.current.answering(queue)?.(sent);

    expect(queue).toHaveBeenCalledWith(sent);
  });

  it("Should keep the draft with the reason when the question only accepts a listed choice", async () => {
    vi.mocked(answerSessionClarification).mockRejectedValue(
      new SessionApiError("tools: invalid clarification", 400, ID)
    );
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING]);

    await expect(result.current.answering(steer)?.(draft("Ship it"))).rejects.toBeInstanceOf(
      SessionBusyInputRefusalError
    );
    expect(steer).not.toHaveBeenCalled();
  });

  it("Should keep the draft when the send carries files, with or without text", async () => {
    const steer = vi.fn();
    const result = await renderComposerAnswer([PENDING]);
    const file = { id: "att-1" } as Attachment;

    for (const sent of [draft("See the log", [file]), draft("", [file])]) {
      await expect(result.current.answering(steer)?.(sent)).rejects.toBeInstanceOf(
        SessionBusyInputRefusalError
      );
    }
    expect(answerSessionClarification).not.toHaveBeenCalled();
    expect(steer).not.toHaveBeenCalled();
  });

  it.each([
    ["the question is gone", () => vi.mocked(fetchSessionClarifications).mockResolvedValue([])],
    [
      "the re-read fails",
      () =>
        vi.mocked(fetchSessionClarifications).mockRejectedValue(new TypeError("Failed to fetch")),
    ],
  ])(
    "Should keep a lost-acknowledgment draft and replay it as the answer, never a prompt, when %s",
    async (_case, settleReread) => {
      vi.mocked(answerSessionClarification).mockRejectedValueOnce(new TypeError("Failed to fetch"));
      const steer = vi.fn();
      const result = await renderComposerAnswer([PENDING]);
      settleReread();

      await expect(result.current.answering(steer)?.(draft("Ship it"))).rejects.toBeInstanceOf(
        SessionBusyInputRefusalError
      );
      vi.mocked(answerSessionClarification).mockRejectedValueOnce(
        new ClarificationNotAnswerableError(ID, "req-1")
      );
      await waitFor(() => {
        expect(result.current.answering(steer)).not.toBe(steer);
      });
      await result.current.answering(steer)?.(draft("Ship it"));

      expect(answerSessionClarification).toHaveBeenLastCalledWith(
        WS,
        ID,
        "req-1",
        {
          text: "Ship it",
        },
        undefined,
        "local"
      );
      expect(steer).not.toHaveBeenCalled();
    }
  );

  it("Should stop replaying unconfirmed answers once routing turns off", async () => {
    vi.mocked(answerSessionClarification).mockRejectedValueOnce(new TypeError("Failed to fetch"));
    vi.mocked(fetchSessionClarifications).mockResolvedValue([PENDING]);
    const { wrapper } = setup();
    const { result, rerender } = renderHook(
      ({ stopPhase }: { stopPhase: string }) =>
        useClarificationComposerAnswer({ sessionId: ID, stopPhase, workspaceId: WS }),
      { initialProps: { stopPhase: "idle" }, wrapper }
    );
    await waitFor(() => {
      expect(result.current.pending?.request_id).toBe("req-1");
    });
    vi.mocked(fetchSessionClarifications).mockResolvedValue([]);
    const steer = vi.fn();
    await expect(result.current.answering(steer)?.(draft("Ship it"))).rejects.toBeInstanceOf(
      SessionBusyInputRefusalError
    );

    rerender({ stopPhase: "stopping" });

    expect(result.current.answering(steer)).toBe(steer);
  });

  it("Should leave busy sends untouched when no question is pending or the session is stopping", async () => {
    const steer = vi.fn();
    const idle = await renderComposerAnswer([]);
    const stopping = await renderComposerAnswer([PENDING], { stopPhase: "stopping" });

    expect(idle.current.answering(steer)).toBe(steer);
    expect(stopping.current.pending).toBeNull();
    expect(stopping.current.answering(steer)).toBe(steer);
  });

  // Invariant: no turn waits on a question from before a restart, so a message stays a message.
  it("Should not answer a question from before a restart with a composer send", async () => {
    vi.mocked(fetchSessionClarifications).mockResolvedValue([PENDING]);
    const { queryClient, wrapper } = setup();
    queryClient.setQueryData(sessionDetailOptions(WS, ID).queryKey, {
      ...primarySessionFixture,
      id: ID,
      pending_interactions: [
        {
          session_id: ID,
          interaction_id: "int-1",
          kind: "clarify",
          provider_request_id: PENDING.request_id,
          title: PENDING.question,
          status: "orphaned",
          created_at: PENDING.asked_at,
        },
      ],
    });
    const { result } = renderHook(
      () => ({
        composer: useClarificationComposerAnswer({ sessionId: ID, workspaceId: WS }),
        live: useSessionClarifications(WS, ID),
      }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.live.data).toHaveLength(1));
    const steer = vi.fn();

    expect(result.current.composer.pending).toBeNull();
    expect(result.current.composer.answering(steer)).toBe(steer);
  });

  // Invariant: only a blocking single question takes a composer send as its answer. A
  // questionnaire needs every answer at once and an optional question leaves the agent working,
  // so the send stays the operator's steer or queue.
  it("Should route a composer send past a questionnaire and an optional question", async () => {
    vi.mocked(answerSessionClarification).mockResolvedValue({
      outcome: "answered",
      request_id: "req-3",
      choice: null,
      choice_indices: [],
      fallback: false,
      text: "Europe",
    });
    const questionnaire = {
      ...PENDING,
      request_id: "req-batch",
      questions: [
        { question: "Ship the release?", choices: ["Ship it", "Hold"] },
        { question: "Which region?", choices: [] },
      ],
    } as ClarificationPending;
    const optional = { ...NEXT, mode: "nonblocking" } as ClarificationPending;
    const blocking: ClarificationPending = { ...NEXT, request_id: "req-3" };
    vi.mocked(fetchSessionClarifications).mockResolvedValue([questionnaire, optional, blocking]);
    const { wrapper } = setup();
    const { result } = renderHook(
      () => useClarificationComposerAnswer({ sessionId: ID, workspaceId: WS }),
      { wrapper }
    );
    await waitFor(() => {
      expect(result.current.pending?.request_id).toBe("req-3");
    });
    const steer = vi.fn();

    await result.current.answering(steer)?.(draft("Europe"));

    expect(answerSessionClarification).toHaveBeenCalledTimes(1);
    expect(answerSessionClarification).toHaveBeenCalledWith(
      WS,
      ID,
      "req-3",
      { text: "Europe" },
      undefined,
      "local"
    );
    expect(steer).not.toHaveBeenCalled();
  });
});

// Invariant (UT-019, safety invariant 13): an answer goes to the computer of its session, never to
// the computer of the window. Each window below is local.
describe("answers for a session on another computer", () => {
  const remoteKeys = sessionKeys.forComputer(STUDIO);

  it("Should read, answer and reread a remote question on its computer from a local window", async () => {
    vi.mocked(fetchSessionClarifications).mockResolvedValue([PENDING]);
    vi.mocked(answerSessionClarification).mockResolvedValue({
      outcome: "answered",
      request_id: "req-1",
      choice: 0,
      choice_indices: [],
      fallback: false,
      text: "",
    });
    const { invalidate, queryClient, wrapper } = setup();
    const { result } = renderHook(
      () => ({
        read: useSessionClarifications(WS, ID, { computerId: STUDIO }),
        answer: useAnswerSessionClarification(WS, ID, STUDIO),
        submission: useClarificationSubmission(WS, ID, "req-1", STUDIO),
        localSubmission: useClarificationSubmission(WS, ID, "req-1"),
      }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.read.data).toEqual([PENDING]));

    await result.current.answer.mutateAsync({ requestId: "req-1", body: { choice_index: 0 } });

    expect(answerSessionClarification).toHaveBeenCalledExactlyOnceWith(
      WS,
      ID,
      "req-1",
      { choice_index: 0 },
      undefined,
      STUDIO
    );
    await waitFor(() => expect(result.current.submission.kind).toBe("answer"));
    expect(result.current.localSubmission.kind).toBeNull();
    expect(invalidate).toHaveBeenCalledWith({
      exact: true,
      queryKey: remoteKeys.clarifications(WS, ID),
    });
    expect(invalidate).toHaveBeenCalledWith({
      exact: true,
      queryKey: remoteKeys.transcript(WS, ID),
    });
    expect(invalidate).not.toHaveBeenCalledWith({
      exact: true,
      queryKey: sessionKeys.clarifications(WS, ID),
    });
    expect(queryClient.getQueryData(sessionKeys.clarifications(WS, ID))).toBeUndefined();
    expect(vi.mocked(fetchSessionClarifications).mock.calls.map(call => call[3])).not.toContain(
      "local"
    );
  });

  it("Should send a composer answer to the computer of the session", async () => {
    vi.mocked(fetchSessionClarifications).mockResolvedValue([PENDING]);
    vi.mocked(answerSessionClarification).mockResolvedValue({
      outcome: "answered",
      request_id: "req-1",
      choice: null,
      choice_indices: [],
      fallback: false,
      text: "Hold",
    });
    const { wrapper } = setup();
    const { result } = renderHook(
      () => useClarificationComposerAnswer({ sessionId: ID, workspaceId: WS, computerId: STUDIO }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.pending?.request_id).toBe("req-1"));

    await result.current.answering(vi.fn())?.(draft("Hold"));

    expect(answerSessionClarification).toHaveBeenCalledExactlyOnceWith(
      WS,
      ID,
      "req-1",
      { text: "Hold" },
      undefined,
      STUDIO
    );
  });

  const question: SessionPendingInteraction = {
    interaction_id: "int-1",
    session_id: ID,
    kind: "clarify",
    provider_request_id: "req-1",
    turn_id: "turn-1",
    title: "Ship the release?",
    choices: ["Ship it", "Hold"],
    choices_only: true,
    status: "pending",
    created_at: "2026-11-18T22:00:00Z",
  };
  const sessionPath = `/c/${STUDIO}/api/sessions/${ID}`;
  const outcomePath = `/c/${STUDIO}/api/workspaces/${WS}/sessions/${ID}/interactions/int-1`;

  /** Answers each request by its path, so a request to another computer gets a 500. */
  function stubDaemons(routes: Record<string, { status?: number; body: unknown }>) {
    const paths: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (request: Request) => {
        const path = new URL(request.url).pathname;
        paths.push(path);
        const route = routes[path] ?? { status: 500, body: { error: `unexpected ${path}` } };
        return new Response(JSON.stringify(route.body), {
          status: route.status ?? 200,
          headers: { "Content-Type": "application/json" },
        });
      })
    );
    return paths;
  }

  function sessionWith(...asks: SessionPendingInteraction[]) {
    return {
      body: {
        session: {
          ...primarySessionFixture,
          id: ID,
          workspace_id: WS,
          pending_interactions: asks,
        },
      },
    };
  }

  const answer = (choiceId: string, queryClient = setup().queryClient) =>
    answerSessionAsk(queryClient, {
      computerId: STUDIO,
      sessionId: ID,
      interactionId: "int-1",
      choiceId,
    });

  it("Should answer one ask of the map on its computer and reread only that computer", async () => {
    const paths = stubDaemons({ [sessionPath]: sessionWith(question) });
    vi.mocked(answerSessionClarification).mockResolvedValue({
      outcome: "answered",
      request_id: "req-1",
      choice: 1,
      choice_indices: [],
      fallback: false,
      text: "",
    });
    const { queryClient } = setup();
    queryClient.setQueryData(remoteKeys.clarifications(WS, ID), [PENDING]);
    queryClient.setQueryData(sessionKeys.clarifications(WS, ID), [PENDING]);

    await expect(answer("1", queryClient)).resolves.toEqual({ outcome: "answered" });

    expect(answerSessionClarification).toHaveBeenCalledExactlyOnceWith(
      WS,
      ID,
      "req-1",
      { choice_index: 1 },
      undefined,
      STUDIO
    );
    expect(paths).toEqual([sessionPath]);
    await waitFor(() =>
      expect(queryClient.getQueryState(remoteKeys.clarifications(WS, ID))?.isInvalidated).toBe(true)
    );
    expect(queryClient.getQueryState(sessionKeys.clarifications(WS, ID))?.isInvalidated).toBe(
      false
    );
  });

  it("Should report the winner when another client answered during the send", async () => {
    stubDaemons({ [sessionPath]: sessionWith(question) });
    vi.mocked(answerSessionClarification).mockResolvedValue({
      outcome: "already-resolved",
      request_id: "req-1",
      choice: 0,
      choice_indices: [],
      fallback: false,
      text: "",
      resolved_answer: "Ship it",
      resolved_by: "device:phone",
    });

    await expect(answer("1")).resolves.toEqual({
      outcome: "answered_elsewhere",
      answer: "Ship it",
    });
  });

  it.each([
    {
      name: "another client answered before the read",
      stored: {
        status: 200,
        body: { status: "resolved", answer: "Hold", resolved_by: "operator" },
      },
      expected: { outcome: "answered_elsewhere", answer: "Hold" },
    },
    {
      name: "the question timed out",
      stored: { status: 200, body: { status: "timed_out", resolved_by: "timeout" } },
      expected: { outcome: "failed", reason: "closed" },
    },
    {
      name: "the computer no longer knows the question",
      stored: { status: 404, body: { error: "gone", code: "interaction_not_found" } },
      expected: { outcome: "failed", reason: "closed" },
    },
  ])("Should read the stored outcome when $name", async ({ stored, expected }) => {
    const paths = stubDaemons({ [sessionPath]: sessionWith(), [outcomePath]: stored });

    await expect(answer("0")).resolves.toMatchObject(expected);

    expect(paths).toEqual([sessionPath, outcomePath]);
    expect(answerSessionClarification).not.toHaveBeenCalled();
  });

  it("Should read the stored outcome when the computer refuses a late answer", async () => {
    stubDaemons({
      [sessionPath]: sessionWith(question),
      [outcomePath]: { body: { status: "resolved", answer: "Hold", resolved_by: "operator" } },
    });
    vi.mocked(answerSessionClarification).mockRejectedValue(
      new ClarificationNotAnswerableError(ID, "req-1")
    );

    await expect(answer("0")).resolves.toEqual({ outcome: "answered_elsewhere", answer: "Hold" });
  });

  it("Should fail with the reason and never fall back to this computer", async () => {
    const paths = stubDaemons({ [sessionPath]: sessionWith(question) });
    vi.mocked(answerSessionClarification).mockRejectedValue(
      new SessionApiError("Mac Studio is offline.", 503, ID)
    );

    await expect(answer("0")).resolves.toEqual({
      outcome: "failed",
      reason: "not_sent",
      message: "Mac Studio is offline.",
    });
    expect(paths.every(path => path.startsWith(`/c/${STUDIO}/`))).toBe(true);
  });

  it("Should send no choice that the question does not offer", async () => {
    stubDaemons({ [sessionPath]: sessionWith(question) });

    await expect(answer("2")).resolves.toMatchObject({
      outcome: "failed",
      reason: "needs_session",
    });
    expect(answerSessionClarification).not.toHaveBeenCalled();
  });

  it("Should not allow an action that its row does not show completely", async () => {
    const hidden: SessionPendingInteraction = {
      ...question,
      kind: "permission",
      title: "Run a command",
      decisions: ["allow-once", "reject-once"],
      action: { command: "make deploy" },
      action_complete: false,
      action_hidden_fields: ["env"],
    };
    const paths = stubDaemons({ [sessionPath]: sessionWith(hidden) });

    await expect(answer("allow-once")).resolves.toMatchObject({
      outcome: "failed",
      reason: "needs_session",
    });
    expect(paths).toEqual([sessionPath]);
  });

  // Invariant (EC-1): a compact surface offers only what one tap can answer. The rest opens the
  // session, so its choices are absent.
  it.each<{ name: string; ask: Partial<SessionPendingInteraction>; ids: string[] | undefined }>([
    { name: "a question with two choices", ask: {}, ids: ["0", "1"] },
    {
      name: "a form of one question",
      ask: { choices: [], questions: [{ question: "Ship?", choices: ["Yes", "No", "Later"] }] },
      ids: undefined,
    },
    {
      name: "a question that takes a choice or free text",
      ask: { choices_only: false },
      ids: undefined,
    },
    { name: "four choices", ask: { choices: ["A", "B", "C", "D"] }, ids: undefined },
    { name: "free text", ask: { choices: [] }, ids: undefined },
    { name: "a multiple question", ask: { multiple: true }, ids: undefined },
    {
      name: "a form of two questions",
      ask: {
        questions: [
          { question: "Ship?", choices: ["Yes", "No"] },
          { question: "Where?", choices: ["EU", "US"] },
        ],
      },
      ids: undefined,
    },
    {
      name: "a browser sign-in",
      ask: { tool_id: "compozy__browser_request_login" },
      ids: undefined,
    },
    {
      name: "an approval with every decision",
      ask: {
        kind: "permission",
        decisions: ["allow-once", "allow-always", "reject-once"],
        action_complete: true,
      },
      ids: ["allow-once", "reject-once"],
    },
    {
      name: "an approval of an older computer, which does not say that its action is complete",
      ask: { kind: "permission", decisions: ["allow-once", "allow-always", "reject-once"] },
      ids: ["reject-once"],
    },
    {
      name: "an approval with a value that the daemon protects",
      ask: {
        kind: "permission",
        decisions: ["allow-once", "reject-once"],
        action: { url: "https://api.example.com", header: "[REDACTED]" },
        action_complete: true,
      },
      ids: ["reject-once"],
    },
    {
      name: "a command that nobody can undo",
      ask: {
        kind: "permission",
        tool_id: "compozy__terminal_exec",
        decisions: ["allow-once", "reject-once"],
        action: { command: "rm", args: ["-rf", "build"], risk: "irreversible" },
        action_complete: true,
      },
      ids: ["reject-once"],
    },
    {
      name: "an approval that only remembers",
      ask: {
        kind: "permission",
        decisions: ["allow-always", "reject-always"],
        action_complete: true,
      },
      ids: undefined,
    },
    {
      name: "a question about a place",
      ask: {
        kind: "permission",
        decisions: ["allow-once", "allow-session", "reject-always"],
        place: { label: "session sess-9", session_id: "sess-9" },
        action_complete: true,
      },
      ids: ["allow-once", "allow-session", "reject-always"],
    },
    {
      name: "a question about a place that the row does not name",
      ask: {
        kind: "permission",
        decisions: ["allow-once", "allow-session", "reject-always"],
        action_complete: true,
      },
      ids: ["reject-always"],
    },
  ])("Should offer the short choices of $name", ({ ask, ids }) => {
    const [projected] = sessionAsks({ pending_interactions: [{ ...question, ...ask }] }, STUDIO);

    expect(projected).toMatchObject({ id: "int-1", computerId: STUDIO, sessionId: ID });
    expect(projected?.choices?.map(choice => choice.id)).toEqual(ids);
  });

  it.each<{ name: string; ask: Partial<SessionPendingInteraction>; action: string | undefined }>([
    {
      name: "a command in another place",
      ask: {
        tool_id: "compozy__terminal_exec",
        title: "claude wants to work in session sess-9",
        decisions: ["allow-once", "allow-session", "reject-always"],
        place: { label: "session sess-9", session_id: "sess-9" },
        action: {
          command: "git",
          args: ["commit", "-m", "Ship it"],
          cwd: "/work/api",
          workspace: "ws_api",
        },
      },
      action: "git commit -m 'Ship it'\ncwd: /work/api\nworkspace: ws_api",
    },
    {
      name: "a tool in another place",
      ask: {
        tool_id: "compozy__session_stop",
        title: "claude wants to work in session sess-9",
        decisions: ["allow-once", "allow-session", "reject-always"],
        place: { label: "session sess-9", session_id: "sess-9" },
        action: { session_id: "sess-9" },
      },
      action: "compozy__session_stop\nsession_id: sess-9",
    },
    {
      name: "a file without an input",
      ask: { title: "Modify protected file", resource: "protected.txt" },
      action: "protected.txt",
    },
    {
      name: "a title that has the full action",
      ask: { title: "make migrate", resource: "make migrate" },
      action: undefined,
    },
  ])("Should give the full action of $name", ({ ask, action }) => {
    const approval = {
      ...question,
      kind: "permission",
      choices: undefined,
      decisions: ["allow-once", "reject-once"],
      action_complete: true,
      ...ask,
    };
    const [projected] = sessionAsks({ pending_interactions: [approval] }, STUDIO);
    expect(projected?.action).toBe(action);
    expect(projected?.incomplete).toBeUndefined();
  });
});
