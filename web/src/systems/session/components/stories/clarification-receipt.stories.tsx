import type { Meta, StoryObj } from "@storybook/react-vite";

import { CenteredSurface } from "@/storybook/story-layout";

import {
  exportSpecAnsweredEvent,
  exportSpecCanceledEvent,
} from "@/systems/session/mocks/session-questionnaire-fixtures";
import type { ClarifyEventRequest, ClarifyEventView } from "@/systems/session/lib/clarify-event";
import { ClarificationReceipt } from "@/systems/session/components/clarification-receipt";

const request: ClarifyEventRequest = {
  request_id: "req-1",
  workspace_id: "ws_alpha",
  session_id: "sess-001",
  agent_name: "mock",
  question: "Which environment should the migration target first?",
  choices: ["Staging", "Production"],
  asked_at: "2026-07-16T00:00:00Z",
  deadline: "2026-07-16T00:05:00Z",
};

function view(
  status: ClarifyEventView["status"],
  answer: ClarifyEventView["answer"]
): ClarifyEventView {
  return { status, requestId: request.request_id, request, answer, at: "2026-07-16T00:00:10Z" };
}

const meta: Meta<typeof ClarificationReceipt> = {
  title: "systems/session/components/ClarificationReceipt",
  component: ClarificationReceipt,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Truthful receipt for a terminal clarification. Sent answers sit behind View with each question. Distinct per outcome and never invents an answer for a timeout or cancel.",
      },
    },
  },
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="w-full max-w-xl">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Resolved — View shows the chosen answer. */
export const Resolved: Story = {
  args: {
    view: view("resolved", {
      choice: 1,
      choice_indices: [],
      text: "",
      fallback: false,
      answers: [],
    }),
  },
};

/** Timed out — the fallback sentinel, with no invented answer. */
export const TimedOut: Story = {
  args: {
    view: view("timed_out", {
      choice: null,
      choice_indices: [],
      text: "",
      fallback: true,
      answers: [],
    }),
  },
};

/** Canceled — neutral tone, no answer. */
export const Canceled: Story = {
  args: { view: view("canceled", null) },
};

/** Expired at a daemon restart — the durable interaction row, not the transcript, names the cause. */
export const ExpiredByRestart: Story = {
  args: { view: view("canceled", null), cause: "restart" },
};

/** A multi-line question keeps its line breaks in the receipt. */
export const MultiLineQuestion: Story = {
  args: {
    view: {
      ...view("resolved", {
        choice: 0,
        choice_indices: [],
        text: "",
        fallback: false,
        answers: [],
      }),
      request: {
        ...request,
        question:
          "Create the repository with these settings?\n- Name: payments-api\n- Teams: platform, billing\nConfirm?",
        choices: ["Yes, create it", "Cancel"],
      },
    },
  },
};

/** A questionnaire: one receipt for every answer, each listed under its question. */
export const QuestionnaireAnswered: Story = {
  args: { view: exportSpecAnsweredEvent },
};

/** A canceled questionnaire sends nothing. */
export const QuestionnaireCanceled: Story = {
  args: { view: exportSpecCanceledEvent },
};
