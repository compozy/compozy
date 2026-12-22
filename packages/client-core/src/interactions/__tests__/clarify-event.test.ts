// Suite: clarify-event
// Invariant: the durable clarify payload parses unbounded waits (deadline null) into a
// deadline-free view, and a receipt shows only answers the event recorded.
// Boundary IN: the clarify event parser and its answer labels.
// Boundary OUT: the answer request and the receipt UI.
import { describe, expect, it } from "vitest";

import type { AgentEventPayload } from "../../messages/event-payloads";
import { clarifyAnsweredItems, clarifyAnswerLabel, parseClarifyEvent } from "../clarify-event";

function pendingPayload(deadline: string | null): AgentEventPayload {
  return {
    type: "clarify",
    raw: {
      status: "pending",
      request: {
        request_id: "req-clarify-01",
        session_id: "sess-9f2c",
        question: "Which environment should deploy first?",
        choices: ["staging", "production"],
        asked_at: "2026-09-17T10:00:00Z",
        deadline,
      },
      at: "2026-09-17T10:00:00Z",
    },
  };
}

describe("parseClarifyEvent", () => {
  it("parses an unbounded pending event with a null deadline", () => {
    const view = parseClarifyEvent(pendingPayload(null));

    expect(view?.status).toBe("pending");
    expect(view?.requestId).toBe("req-clarify-01");
    expect(view?.request.deadline).toBeNull();
  });

  it("keeps a finite deadline on the parsed view", () => {
    const view = parseClarifyEvent(pendingPayload("2026-09-17T10:05:00Z"));

    expect(view?.request.deadline).toBe("2026-09-17T10:05:00Z");
  });

  it("rejects a payload whose deadline is neither a string nor null", () => {
    const view = parseClarifyEvent(pendingPayload(7 as unknown as string));

    expect(view).toBeNull();
  });

  it("labels a resolved multiple answer with the marked choice labels", () => {
    const payload: AgentEventPayload = {
      type: "clarify",
      raw: {
        status: "resolved",
        request: {
          request_id: "req-clarify-02",
          session_id: "sess-9f2c",
          question: "Which checks block the release?",
          choices: ["Lint", "Unit", "E2E"],
        },
        answer: { choice: null, choice_indices: [2, 0], text: "", fallback: false },
        at: "2026-09-17T10:01:00Z",
      },
    };

    const view = parseClarifyEvent(payload);

    expect(view?.answer?.choice_indices).toEqual([2, 0]);
    expect(clarifyAnswerLabel(view!)).toBe("Lint, E2E");
  });
});

// Invariant: a questionnaire event keeps every question and answers each in order from the
// durable record; a canceled one carries no answer, never an invented one.
describe("clarifyAnsweredItems", () => {
  const request = {
    request_id: "req-batch",
    question: "What should the export include?",
    mode: "blocking",
    questions: [
      { question: "What should the export include?", choices: ["Conversation only", "Full"] },
      { question: "What should the note say?" },
    ],
  };

  it("lists every question of a resolved questionnaire with its answer", () => {
    const view = parseClarifyEvent({
      type: "clarify",
      raw: {
        status: "resolved",
        request,
        answer: {
          choice: 0,
          choice_indices: [],
          text: "",
          fallback: false,
          answers: [
            { choice: 1, choice_indices: [], text: "" },
            { choice: null, choice_indices: [], text: "  Check before sharing.  " },
          ],
        },
      },
    });

    expect(view?.request.questions).toHaveLength(2);
    expect(clarifyAnsweredItems(view!)).toEqual([
      {
        id: `${request.request_id}:0`,
        question: "What should the export include?",
        answer: "Full",
      },
      {
        id: `${request.request_id}:1`,
        question: "What should the note say?",
        answer: "Check before sharing.",
      },
    ]);
  });

  it("answers nothing for a canceled questionnaire", () => {
    const view = parseClarifyEvent({
      type: "clarify",
      raw: { status: "canceled", request, answer: null },
    });

    expect(view?.answer).toBeNull();
    expect(clarifyAnsweredItems(view!).map(item => item.answer)).toEqual([null, null]);
  });

  it("keeps a legacy single question as one row", () => {
    const view = parseClarifyEvent({
      type: "clarify",
      raw: {
        status: "resolved",
        request: { request_id: "req-1", question: "Which env?", choices: ["staging", "prod"] },
        answer: { choice: 1, choice_indices: [], text: "", fallback: false },
      },
    });

    expect(clarifyAnsweredItems(view!)).toEqual([
      { id: "req-1", question: "Which env?", answer: "prod" },
    ]);
  });
});
