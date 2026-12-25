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
import { sessionKeys } from "@/systems/session/lib/query-keys";
import { SessionBusyInputRefusalError } from "@/systems/session/lib/session-busy-input-refusal";
import type { ClarificationPending, SessionBusyInputDraft } from "@/systems/session/types";
import { useClarificationComposerAnswer } from "@/systems/session/hooks/use-clarification-composer-answer";
import {
  useAnswerSessionClarification,
  useClarificationSubmission,
} from "@/systems/session/hooks/use-session-clarifications";
import { createDeferred } from "@/test/event-recorder";

const WS = "ws_alpha";
const OTHER_WS = "ws_other";
const ID = "sess-001";
const OTHER_ID = "sess-002";

function createWrapper(queryClient: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
}

function setup() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const invalidate = vi.spyOn(queryClient, "invalidateQueries");
  return { invalidate, wrapper: createWrapper(queryClient) };
}

afterEach(() => {
  vi.clearAllMocks();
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
