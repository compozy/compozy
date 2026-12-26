import type { Meta, StoryObj } from "@storybook/react-native";

import { FIXTURE_NOW } from "@/data/fixtures";
import { fixtureRequests } from "@/data/needs-you-fixtures";
import { TabScreenFrame } from "@/gallery/screen-frames";

import { RequestScroll } from "./needs-you-list";
import { TEXT_ANSWER_CHOICE, questionChoiceId } from "./question-answer";
import { RequestCard } from "./request-card";
import {
  OTHER_DEVICE,
  answeredBy,
  answeredHere,
  failed,
  settled,
  storyEntry,
  waitingCount,
} from "./story-entries";

const noop = () => undefined;
const ANSWER = "Say that a failed payment now retries 3 times, not 5.";
const { choices, recommended, freeText, multiple, batch } = fixtureRequests;

const meta = {
  title: "Screens/Question card",
  component: RequestCard,
  args: { entry: storyEntry(choices), now: FIXTURE_NOW, onAnswer: noop },
  parameters: { gallery: "screen" },
  decorators: [
    (Story, { args }) => (
      <TabScreenFrame title="Needs you" tab="needs-you" needsYouCount={waitingCount([args.entry])}>
        <RequestScroll>
          <Story />
        </RequestScroll>
      </TabScreenFrame>
    ),
  ],
} satisfies Meta<typeof RequestCard>;

export default meta;
type Story = StoryObj<typeof meta>;

export const ChoicesAndText: Story = {};

/** `choices_only`: no text field. */
export const ChoicesOnly: Story = { args: { entry: storyEntry(recommended) } };

export const FreeText: Story = { args: { entry: storyEntry(freeText) } };

export const TextWritten: Story = { args: { entry: storyEntry(freeText, undefined, ANSWER) } };

export const SeveralChoices: Story = { args: { entry: storyEntry(multiple) } };

export const QuestionGroup: Story = { args: { entry: storyEntry(batch) } };

export const SelectedChoices: Story = {
  args: {
    entry: {
      ...storyEntry(multiple, undefined, { step: 0, answers: [{ choiceIndices: [0, 2] }] }),
      canAnswerSet: true,
    },
  },
};
export const SecondQuestion: Story = {
  args: {
    entry: {
      ...storyEntry(batch, undefined, { step: 1, answers: [{ text: "main" }] }),
      canAnswerSet: true,
    },
  },
};

export const SendingChoice: Story = {
  args: { entry: storyEntry(choices, { kind: "sending", choice: questionChoiceId(1) }) },
};

export const SendingText: Story = {
  args: { entry: storyEntry(freeText, { kind: "sending", choice: TEXT_ANSWER_CHOICE }, ANSWER) },
};

export const Answered: Story = {
  args: { entry: storyEntry(choices, answeredHere("Below the amount, with a sticky copy button")) },
};

export const AnsweredOnAnotherDevice: Story = {
  args: { entry: storyEntry(choices, answeredBy(OTHER_DEVICE, "Above the amount")) },
};

export const Expired: Story = {
  args: { entry: storyEntry(choices, settled({ kind: "expired" })) },
};

export const Canceled: Story = {
  args: { entry: storyEntry(choices, settled({ kind: "canceled" })) },
};

export const NoLongerAvailable: Story = {
  args: { entry: storyEntry(choices, settled({ kind: "unavailable" })) },
};

export const QueueFull: Story = { args: { entry: storyEntry(choices, failed("queue-full")) } };

export const CannotReachComputer: Story = {
  args: { entry: storyEntry(freeText, failed("unreachable"), ANSWER) },
};
