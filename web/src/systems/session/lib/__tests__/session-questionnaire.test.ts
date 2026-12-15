// Suite: session-questionnaire
// Invariant: a pending clarification reads as a questionnaire (batch or legacy single question),
// and the answer body exists only when every question is answered: a batch sends `answers` in
// question order, a legacy single question keeps its `choice_index` or `text` body.
// Owning layer: unit (systems/session/lib)
import { describe, expect, it } from "vitest";

import {
  exportGuidePending,
  exportNotePending,
  exportSpecPending,
  releasePathPending,
} from "@/systems/session/mocks/session-questionnaire-fixtures";
import {
  questionnaireAnswerBody,
  questionnaireAnswerValue,
  questionnaireFromPending,
  questionnaireNavigation,
} from "@/systems/session/lib/session-questionnaire";

describe("questionnaireFromPending", () => {
  it("Should read every batch item with details, recommendation and mode", () => {
    const questionnaire = questionnaireFromPending(exportGuidePending);

    expect(questionnaire).toMatchObject({ mode: "nonblocking", batch: true });
    expect(questionnaire.questions).toHaveLength(2);
    expect(questionnaire.questions[0]).toMatchObject({
      key: "0",
      title: "Which example should open the guide?",
      description: "I can finish the instructions before you choose an example.",
      choicesOnly: false,
    });
    expect(questionnaire.questions[0]!.choices).toEqual([
      {
        label: "Share a conversation",
        detail: "Send a teammate the decisions from a session.",
        recommended: true,
      },
      {
        label: "Document a bug",
        detail: "Include the commands that reproduced the issue.",
        recommended: false,
      },
    ]);
  });

  it("Should read a legacy single question as one blocking question", () => {
    const questionnaire = questionnaireFromPending(releasePathPending);

    expect(questionnaire).toMatchObject({ mode: "blocking", batch: false });
    expect(questionnaire.questions).toHaveLength(1);
    expect(questionnaire.questions[0]).toMatchObject({
      title: "Which release path should the payout migration use?",
      choicesOnly: true,
    });
  });

  it("Should never mark a question without choices as choice-only", () => {
    const question = questionnaireFromPending({ ...exportNotePending, choices_only: true })
      .questions[0]!;

    expect(question.choicesOnly).toBe(false);
  });
});

describe("questionnaireAnswerBody", () => {
  it("Should send nothing until every question is answered", () => {
    const questionnaire = questionnaireFromPending(exportGuidePending);

    expect(questionnaireAnswerBody(questionnaire, { "0": { choice: 1, text: "" } })).toBeNull();
    expect(
      questionnaireAnswerBody(questionnaire, {
        "0": { choice: 1, text: "" },
        "1": { text: "   " },
      })
    ).toBeNull();
  });

  it("Should send batch answers in question order, choices as indexes and text trimmed", () => {
    const questionnaire = questionnaireFromPending(exportGuidePending);

    expect(
      questionnaireAnswerBody(questionnaire, {
        "1": { text: "  Platform team  " },
        "0": { choice: 1, text: "kept draft" },
      })
    ).toEqual({ answers: [{ choice_index: 1 }, { text: "Platform team" }] });
  });

  it("Should keep the legacy body for a single question", () => {
    expect(
      questionnaireAnswerBody(questionnaireFromPending(exportNotePending), {
        "0": { text: " Check before sharing. " },
      })
    ).toEqual({ text: "Check before sharing." });
    expect(
      questionnaireAnswerBody(questionnaireFromPending(releasePathPending), {
        "0": { choice: 2, text: "" },
      })
    ).toEqual({ choice_index: 2 });
  });

  it("Should not count written text on a choice-only question", () => {
    const questionnaire = questionnaireFromPending(exportSpecPending);
    const last = questionnaire.questions.at(-1)!;

    expect(last.choicesOnly).toBe(true);
    expect(questionnaireAnswerValue(last, { text: "Somewhere else" })).toBe("");
    expect(questionnaireAnswerValue(last, { choice: 1, text: "" })).toBe("For all projects");
  });
});

describe("questionnaireNavigation", () => {
  it("Should open the last unanswered question from the overview before offering Send", () => {
    const values = ["PDF", "", "Today"];
    expect(questionnaireNavigation(values, 1, true, false)).toMatchObject({
      next: 1,
      complete: false,
      action: "Next unanswered",
    });
    expect(questionnaireNavigation(values, 1, true, true)).toMatchObject({
      next: null,
      complete: false,
      action: "Send answers",
    });
    expect(questionnaireNavigation(["PDF", "Review", "Today"], 1, true, false)).toMatchObject({
      next: null,
      complete: true,
      action: "Send answers",
    });
  });

  it("Should advance in order in the carousel and wrap to unanswered items in the panel", () => {
    const values = ["", "Review", "Today", ""];
    expect(questionnaireNavigation(values, 1, false, true).next).toBe(2);
    expect(questionnaireNavigation(values, 1, true, true).next).toBe(3);
    expect(questionnaireNavigation(values, 3, true, true).next).toBe(0);
  });
});
