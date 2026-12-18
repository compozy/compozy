import type { ClarifyEventView } from "@/systems/session/lib/clarify-event";
import type { ClarificationPending } from "@/systems/session/types";

/** One questionnaire item as the pending clarification read carries it. */
export type QuestionnaireItemFixture = NonNullable<ClarificationPending["questions"]>[number];

interface QuestionnaireFixtureInput {
  requestId: string;
  mode?: "blocking" | "nonblocking";
  questions: QuestionnaireItemFixture[];
  /** A legacy single question: top-level fields only, no `questions` array. */
  legacy?: boolean;
  deadline?: string | null;
}

/**
 * A pending clarification in the batch contract: `questions` carries every item and the top-level
 * `question` mirrors the first title. A legacy fixture keeps only the single-question fields.
 */
export function questionnairePendingFixture({
  requestId,
  mode = "blocking",
  questions,
  legacy = false,
  deadline = null,
}: QuestionnaireFixtureInput): ClarificationPending {
  const first = questions[0]!;
  return {
    agent_name: "claude",
    session_id: "sess-questionnaire",
    request_id: requestId,
    asked_at: "2026-12-15T12:00:00Z",
    deadline,
    mode,
    question: first.question,
    description: first.description ?? "",
    choices: first.choices ?? [],
    choices_only: first.choices_only ?? false,
    multiple: first.multiple === true,
    truncated_choices: first.truncated_choices ?? 0,
    ...(first.recommended === undefined ? {} : { recommended: first.recommended }),
    choice_descriptions: first.choice_descriptions ?? [],
    ...(legacy ? {} : { questions }),
  };
}

/** Ten blocking questions with recommendations: the export spec the agent cannot write without. */
export const exportSpecQuestions: QuestionnaireItemFixture[] = [
  {
    question: "What should the export include?",
    description: "This determines what your teammate can read without opening CompozyOS.",
    choices: ["Conversation only", "Conversation and tool calls", "Full session"],
    choice_descriptions: [
      "Your messages and the agent’s replies.",
      "Include the commands and their results.",
      "Also include file changes and attachments.",
    ],
    recommended: 0,
  },
  {
    question: "Which format should be the default?",
    description: "Choose the file type people get when they select Export.",
    choices: ["Markdown", "PDF", "JSON"],
    choice_descriptions: [
      "Easy to edit or paste into a pull request.",
      "Keep the layout intact when sharing.",
      "Keep the structure for other tools.",
    ],
    recommended: 0,
  },
  {
    question: "How much history should we export?",
    description: "Long sessions often cover more than one task. Choose where the export starts.",
    choices: ["Entire conversation", "From a selected message", "Only the last exchange"],
    recommended: 0,
  },
  {
    question: "How should we identify the speakers?",
    description: "This affects the name above each message in the exported file.",
    choices: ["You and the agent’s name", "User and Assistant"],
    recommended: 0,
  },
  {
    question: "Should we show timestamps?",
    description: "Timestamps help readers follow a long session across multiple days.",
    choices: ["At the start of each day", "On every message", "Hide timestamps"],
    recommended: 0,
  },
  {
    question: "Where should file links point?",
    description: "A teammate may be reading the export on a different computer.",
    choices: ["The repository at this revision", "Show paths as plain text"],
    recommended: 0,
  },
  {
    question: "When should we show a preview?",
    description: "A preview lets you remove individual messages before saving the file.",
    choices: ["Before every export", "Only when requested"],
    recommended: 0,
  },
  {
    question: "How should we name the file?",
    description: "Pick the starting name. You can still rename the file when saving.",
    choices: ["Session title and date", "Session title", "Ask each time"],
    recommended: 0,
  },
  {
    question: "Where should we save the export?",
    description: "Choose the default destination for the desktop app.",
    choices: ["Ask where to save", "Downloads folder"],
    recommended: 0,
  },
  {
    question: "Should we remember these choices?",
    description: "This sets the starting options for the next export.",
    choices: ["For this project", "For all projects", "Use once"],
    choices_only: true,
    recommended: 0,
  },
];

export const exportSpecPending = questionnairePendingFixture({
  requestId: "clarify-export-spec",
  questions: exportSpecQuestions,
  deadline: "2026-12-15T13:00:00Z",
});

/** Two optional questions: the agent keeps writing the guide while the operator chooses. */
export const exportGuidePending = questionnairePendingFixture({
  requestId: "clarify-export-guide",
  mode: "nonblocking",
  questions: [
    {
      question: "Which example should open the guide?",
      description: "I can finish the instructions before you choose an example.",
      choices: ["Share a conversation", "Document a bug"],
      choice_descriptions: [
        "Send a teammate the decisions from a session.",
        "Include the commands that reproduced the issue.",
      ],
      recommended: 0,
    },
    {
      question: "Who will read the example?",
      description: "I’ll adjust how much context to include.",
      choices: ["A teammate", "Someone outside the project"],
    },
  ],
});

/** A legacy single question that takes only a written answer. */
export const exportNotePending = questionnairePendingFixture({
  requestId: "clarify-export-note",
  legacy: true,
  questions: [
    {
      question: "What should the note say?",
      description: "Anyone who opens the exported file will see this text.",
    },
  ],
});

/** A legacy single question that only accepts a listed choice. */
export const releasePathPending = questionnairePendingFixture({
  requestId: "clarify-release-path",
  legacy: true,
  questions: [
    {
      question: "Which release path should the payout migration use?",
      choices: ["Canary", "Immediate", "Hold for review"],
      choices_only: true,
    },
  ],
  deadline: "2026-12-15T12:05:00Z",
});

/** A multiple question: the operator answers with a set of choices. */
export const multiplePending = questionnairePendingFixture({
  requestId: "clarify-multiple",
  legacy: true,
  questions: [
    {
      question: "Which checks block the release?",
      choices: ["Lint", "Unit tests", "E2E"],
      multiple: true,
      choices_only: true,
    },
  ],
});

/** A multiple question that also accepts the operator's own note. */
export const multipleWithTextPending = questionnairePendingFixture({
  requestId: "clarify-multiple-text",
  legacy: true,
  questions: [
    {
      question: "Which checks block the release?",
      choices: ["Lint", "Unit tests", "E2E"],
      multiple: true,
      choices_only: false,
    },
  ],
});

/** A multiple question whose provider offered more choices than the cap allows. */
export const truncatedPending = questionnairePendingFixture({
  requestId: "clarify-truncated",
  legacy: true,
  questions: [
    {
      question: "Which regions ship in this rollout?",
      choices: ["us-east", "us-west", "eu-west"],
      multiple: true,
      choices_only: true,
      truncated_choices: 3,
    },
  ],
});

/** The same question with exactly one option omitted: the notice reads singular. */
export const truncatedSinglePending = questionnairePendingFixture({
  requestId: "clarify-truncated-single",
  legacy: true,
  questions: [
    {
      question: "Which regions ship in this rollout?",
      choices: ["us-east", "us-west", "eu-west"],
      multiple: true,
      choices_only: true,
      truncated_choices: 1,
    },
  ],
});

export function questionnaireEventFixture(
  status: ClarifyEventView["status"],
  pending: ClarificationPending,
  answers: { choice: number | null; choice_indices: number[]; text: string }[] | null
): ClarifyEventView {
  const items = pending.questions;
  const first = answers?.[0];
  return {
    status,
    requestId: pending.request_id,
    request: {
      request_id: pending.request_id,
      agent_name: pending.agent_name,
      question: pending.question,
      choices: pending.choices,
      ...(items
        ? {
            questions: items.map(item => ({
              question: item.question,
              ...(item.choices ? { choices: item.choices } : {}),
            })),
          }
        : {}),
    },
    answer:
      answers && first
        ? {
            choice: first.choice,
            choice_indices: first.choice_indices,
            text: first.text,
            fallback: false,
            answers: items ? answers : [],
          }
        : null,
    at: "2026-12-15T12:02:00Z",
  };
}

/** Every export spec question answered with its recommendation. */
export const exportSpecAnsweredEvent = questionnaireEventFixture(
  "resolved",
  exportSpecPending,
  exportSpecQuestions.map(() => ({ choice: 0, choice_indices: [], text: "" }))
);

export const exportNoteAnsweredEvent = questionnaireEventFixture("resolved", exportNotePending, [
  {
    choice: null,
    choice_indices: [],
    text: "Exported from CompozyOS. Check the decisions before sharing.",
  },
]);

export const exportSpecCanceledEvent = questionnaireEventFixture(
  "canceled",
  exportSpecPending,
  null
);

export const releasePathTimedOutEvent = questionnaireEventFixture(
  "timed_out",
  releasePathPending,
  null
);
