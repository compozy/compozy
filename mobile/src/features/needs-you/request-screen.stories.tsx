import type { Meta, StoryObj } from "@storybook/react-native";

import { FIXTURE_NOW } from "@/data/fixtures";
import { fixtureRequests } from "@/data/needs-you-fixtures";
import { TabScreenFrame } from "@/gallery/screen-frames";

import { heldMailEntry, uncertainMail } from "./held-story-entries";
import type { RequestLookup } from "./needs-you-store";
import { RequestScreen } from "./request-screen";
import { OTHER_DEVICE, answeredBy, storyEntry, waitingCount } from "./story-entries";

const noop = () => undefined;

function outcomeOf(question: boolean, answer: string): RequestLookup {
  const phase = answeredBy(OTHER_DEVICE, answer);
  if (phase.kind !== "settled") throw new Error("The story needs an outcome.");
  return { status: "outcome", state: phase.state, question };
}

/** The screen that a notification opens for one request. */
const meta = {
  title: "Screens/Request",
  component: RequestScreen,
  args: {
    lookup: { status: "found", entry: storyEntry(fixtureRequests.command) },
    now: FIXTURE_NOW,
    onRetry: noop,
    onDecide: noop,
    onAnswer: noop,
  },
  parameters: { gallery: "screen" },
  decorators: [
    (Story, { args: { lookup } }) => (
      <TabScreenFrame
        title="Request"
        tab="needs-you"
        needsYouCount={lookup.status === "found" ? waitingCount([lookup.entry]) : 0}
      >
        <Story />
      </TabScreenFrame>
    ),
  ],
} satisfies Meta<typeof RequestScreen>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Waiting: Story = {};

export const Loading: Story = { args: { lookup: { status: "loading" } } };

export const AlreadyAllowed: Story = { args: { lookup: outcomeOf(false, "allow-once") } };

export const AlreadyAnswered: Story = { args: { lookup: outcomeOf(true, "Above the amount") } };

export const Expired: Story = {
  args: { lookup: { status: "outcome", state: { kind: "expired" }, question: false } },
};

export const NoLongerAvailable: Story = {
  args: { lookup: { status: "outcome", state: { kind: "unavailable" }, question: false } },
};

export const CannotLoad: Story = { args: { lookup: { status: "unreachable" } } };

export const HeldEmail: Story = { args: { lookup: { status: "found", entry: heldMailEntry() } } };
export const EditEmail: Story = { args: { ...HeldEmail.args, startEditing: true } };
export const SentEmail: Story = {
  args: {
    lookup: {
      status: "found",
      entry: heldMailEntry({
        approval_status: "approved",
        execution_status: "completed",
        result: "mail-442",
        expires_at: null,
      }),
    },
  },
};
export const TerminalCommand: Story = {
  args: {
    lookup: {
      status: "found",
      entry: heldMailEntry({
        editable: [],
        tool_id: "compozy__terminal_exec",
        title: "Publish the branch",
        reason: "This command changes a remote branch.",
        input: { command: "git push origin changes" },
      }),
    },
  },
};
export const UnknownResult: Story = { args: { lookup: { status: "found", entry: uncertainMail } } };
