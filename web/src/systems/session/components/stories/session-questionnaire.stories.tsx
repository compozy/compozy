import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, fn, userEvent, within } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import { useSessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";
import { questionnaireFromPending } from "@/systems/session/lib/session-questionnaire";
import {
  exportGuidePending,
  exportNotePending,
  exportSpecPending,
  releasePathPending,
} from "@/systems/session/mocks/session-questionnaire-fixtures";
import {
  EMPTY_QUESTIONNAIRE_DRAFT,
  sessionQuestionnaireStore,
} from "@/systems/session/stores/session-questionnaire-store";
import type { AnswerClarificationBody, ClarificationPending } from "@/systems/session/types";
import { SessionQuestionnaireDockView } from "@/systems/session/components/session-questionnaire-dock";
import { SessionQuestionnairePanelView } from "@/systems/session/components/session-questionnaire-panel";

interface QuestionnaireStoryProps {
  pending: ClarificationPending;
  /** Start in the Questions panel. */
  panel?: boolean;
  countLabel?: string | null;
  errorMessage?: string | null;
  onSubmit?: (body: AnswerClarificationBody) => void;
  onCancel?: () => void;
  /** Set when the question settled without these answers. */
  onDismiss?: (() => void) | null;
}

/** The pure dock and panel views over the shared draft store, with the send and cancel logged. */
function QuestionnaireStory({
  pending,
  panel = false,
  countLabel = null,
  errorMessage = null,
  onSubmit = () => {},
  onCancel = () => {},
  onDismiss = null,
}: QuestionnaireStoryProps) {
  const [panelOpen, setPanelOpen] = useState(panel);
  const model = useSessionQuestionnaireModel({
    questionnaire: questionnaireFromPending(pending),
    shortcuts: true,
    panelOpen,
    onOpenPanel: () => setPanelOpen(true),
    onClosePanel: () => setPanelOpen(false),
    onSubmit,
    onCancel,
    onDismiss,
    submitting: false,
    submittingKind: null,
    errorMessage,
  });
  if (panelOpen) {
    return (
      <div className="h-[640px] w-md max-w-[calc(100vw-3rem)]">
        <SessionQuestionnairePanelView model={model} />
      </div>
    );
  }
  return (
    <div className="w-2xl max-w-[calc(100vw-3rem)]">
      <SessionQuestionnaireDockView countLabel={countLabel} model={model} />
    </div>
  );
}

const meta: Meta<typeof QuestionnaireStory> = {
  title: "systems/session/components/SessionQuestionnaire",
  component: QuestionnaireStory,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "A pending clarification above the composer: one question at a time with progress, choices with details and a recommendation, a written answer, and one explicit send for every answer. View all opens the same drafts in the Questions panel.",
      },
    },
  },
  decorators: [
    Story => (
      <CenteredSurface>
        <Story />
      </CenteredSurface>
    ),
  ],
  args: { onSubmit: fn(), onCancel: fn() },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Ten blocking questions: choices draft locally and Next walks the carousel. */
export const Waiting: Story = {
  args: { pending: exportSpecPending },
  tags: ["play-fn"],
  play: async ({ args, canvasElement }) => {
    const canvas = within(canvasElement);
    const [recommended] = await canvas.findAllByTestId("clarification-dock-choice");
    await userEvent.click(recommended!);
    await expect(recommended).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(canvas.getByRole("button", { name: /^Next/ }));
    await expect(canvas.getByTestId("clarification-dock-progress")).toHaveTextContent("2 of 10");
    await expect(args.onSubmit).not.toHaveBeenCalled();
  },
};

/** The agent keeps working while the operator chooses. */
export const Optional: Story = { args: { pending: exportGuidePending } };

/** One question that takes a written answer; Enter sends it. */
export const WrittenAnswer: Story = {
  args: { pending: exportNotePending },
  tags: ["play-fn"],
  play: async ({ args, canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.type(
      await canvas.findByTestId("clarification-dock-text-input"),
      "Check the decisions before sharing.{Enter}"
    );
    await expect(args.onSubmit).toHaveBeenCalledWith({
      text: "Check the decisions before sharing.",
    });
  },
};

/** A legacy question that only accepts a listed choice, queued behind another decision. */
export const ChoiceOnly: Story = {
  args: { pending: releasePathPending, countLabel: "1/2" },
};

/** The turn that asked ended with a restart. The answer starts the session again. */
export const AskedBeforeRestart: Story = {
  args: { pending: { ...releasePathPending, askedBeforeRestart: true } },
};

/** A retryable failure keeps the drafts and the controls. */
export const SendFailed: Story = {
  args: { pending: releasePathPending, errorMessage: "Couldn't send your answer. Try again." },
};

/** Another answer won: the operator's text stays readable until Dismiss, and nothing can be sent. */
export const AnsweredElsewhere: Story = {
  args: {
    pending: exportNotePending,
    errorMessage:
      'Another answer reached the agent first: "No note". Yours stays here until you dismiss it.',
    onDismiss: fn(),
  },
  beforeEach: () => {
    sessionQuestionnaireStore.trigger.seeded({
      requestId: exportNotePending.request_id,
      draft: {
        ...EMPTY_QUESTIONNAIRE_DRAFT,
        answers: { 0: { text: "Check the decisions before sharing." } },
      },
    });
  },
};

/** Collapsed to one line; Show brings the question back with its drafts. */
export const Collapsed: Story = {
  args: { pending: exportSpecPending },
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole("button", { name: "Collapse questions" }));
    await expect(canvas.getByTestId("clarification-dock-summary")).toHaveTextContent(
      "0 of 10 answered"
    );
  },
};

/** Every question in the right panel, sharing the dock's drafts. */
export const Panel: Story = { args: { pending: exportSpecPending, panel: true } };

/** Phone viewport: the dock stays bounded above the composer. */
export const Mobile: Story = {
  args: { pending: exportSpecPending },
  globals: { viewport: { value: "iphone14" } },
};
