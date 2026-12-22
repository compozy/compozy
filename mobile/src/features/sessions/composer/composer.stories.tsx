import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";
import { View } from "react-native";

import { fixtureImageUri } from "@/data/fixture-image";

import { Composer, type ComposerProps } from "./composer";
import type { QueuedPrompt } from "./queued-prompts";
import { sendModeChoices } from "./send-feedback";
import { commandToken } from "./slash-commands";
import { STORY_COMPOSER, STORY_TURN as working } from "./story-composer";

const LONG_TEXT =
  "Keep the old checkout route until Friday, then remove it. Before that, check every partner that " +
  "still calls it, write their names in the pull request, and add a warning to the log with the date. " +
  "The Kiosko team tests on Thursday, so do not change the response before their test ends. When they " +
  "confirm, delete the route, its tests, and the page in the docs that names it.";

const waiting = (id: string, change: Partial<QueuedPrompt>): QueuedPrompt => ({
  id,
  entryId: id,
  text: change.preview ?? "Then update the migration guide",
  preview: "Then update the migration guide",
  code: false,
  source: null,
  state: null,
  imageCount: 0,
  actions: ["edit", "steer", "remove"],
  ...change,
});

const ONE_QUEUED = [waiting("queued_1", {})];

const MANY_QUEUED = [
  waiting("queued_1", {
    preview:
      "Compare the refund totals of the last seven days with the SPEI report and list each difference",
    state: "waiting_tool",
    actions: ["edit", "remove"],
  }),
  waiting("queued_2", { preview: "This is the screen that fails", imageCount: 2 }),
  waiting("queued_3", { preview: "SELECT id, amount FROM refunds", code: true }),
  waiting("queued_4", {
    preview: "The capture events arrived late",
    source: { name: "Move checkout form to server actions" },
    actions: ["steer", "remove"],
  }),
  waiting("queued_5", { preview: "CI finished", source: { monitors: 1 }, actions: [] }),
];

/** The gallery field is live: text, the slash menu, the quote, and the choices of "Send". */
function LiveComposer(initial: ComposerProps) {
  const [text, setText] = useState(initial.text);
  const [quote, setQuote] = useState(initial.quote);
  const ready = initial.images.every(image => image.status === "ready");
  const content = text.trim() !== "" || Boolean(quote) || initial.images.length > 0;
  return (
    <View className="flex-1 justify-end bg-background">
      <Composer
        {...initial}
        text={text}
        quote={quote}
        canSend={ready && content}
        onChangeText={setText}
        onPickCommand={command => setText(`${commandToken(command)} `)}
        onRemoveQuote={() => setQuote(null)}
      />
    </View>
  );
}

const meta = {
  title: "Screens/Composer",
  component: Composer,
  args: { ...STORY_COMPOSER, bottomInset: 24 },
  parameters: { gallery: "screen" },
  render: args => <LiveComposer {...args} />,
} satisfies Meta<typeof Composer>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Empty: Story = {};

export const WithText: Story = { args: { text: "Why are the SPEI totals off by a cent?" } };

/** The field grows to its limit, then scrolls. */
export const LongText: Story = { args: { text: LONG_TEXT } };

/** The computer does not answer, so the runtime chip and the queue have no actions. */
export const Offline: Story = {
  args: { onOpenRuntime: undefined, queued: [waiting("queued_1", { actions: [] })] },
};

/** A session that did not run yet, on an agent without commands. */
export const NoRuntime: Story = {
  args: { runtime: null, contextPercent: null, commands: [] },
};

/** An ID that the app cannot shorten stays exact, on one line. */
export const LongModelName: Story = {
  args: {
    runtime: {
      provider: "opencode",
      model: "openrouter/deepseek/deepseek-v4-terminus-preview",
      reasoning_effort: "xhigh",
    },
    contextPercent: 100,
    ...working,
  },
};

/** "/co" finds four commands. A tap writes the command. */
export const SlashCommands: Story = { args: { text: "/co", contextPercent: 22 } };

export const AllCommands: Story = { args: { text: "/" } };

export const WithQuote: Story = {
  args: {
    quote:
      "The report rounds each row, then adds the rows. The ledger adds first. I moved the rounding to " +
      "the last step.",
    text: "Does the CSV export do the same?",
  },
};

export const WithImages: Story = {
  args: {
    text: "What is wrong on this screen?",
    images: [
      { id: "img_1", uri: fixtureImageUri, status: "ready" },
      { id: "img_2", uri: fixtureImageUri, status: "uploading" },
      { id: "img_3", uri: fixtureImageUri, status: "failed" },
    ],
    notice: "upload_failed",
  },
};

export const Working: Story = { args: working };

/** Touch and hold "Send" for Queue, Steer, and Interrupt. */
export const WorkingWithText: Story = {
  args: { ...working, text: "Check the Kiosko refunds too" },
};

export const Stopping: Story = {
  args: {
    ...working,
    stopping: true,
    canSteer: false,
    sendChoices: sendModeChoices({ stopping: true, queueFull: false }),
  },
};

export const Queued: Story = {
  args: {
    ...working,
    queued: ONE_QUEUED,
    feedback: { kind: "queued", lead: "queued", rest: "runs_after_turn", position: 1 },
  },
};

/** The rows scroll above the field. A tap on "5 queued" folds them. */
export const ManyQueued: Story = { args: { ...working, queued: MANY_QUEUED } };

/** "Edit" of a queued message. The draft of the next message waits behind it. */
export const EditingQueued: Story = {
  args: {
    ...working,
    text: "Then update the migration guide",
    editing: true,
    queued: ONE_QUEUED,
    sendChoices: [],
  },
};

/** The message left the queue before its edit arrived. The text is now the draft. */
export const EditRefused: Story = {
  args: {
    ...working,
    text: "Then update the migration guide and its links",
    feedback: { kind: "refused", lead: "not_saved", rest: "left_queue" },
  },
};

export const Steering: Story = {
  args: {
    ...working,
    feedback: { kind: "steering", lead: "steering", rest: "after_tool" },
  },
};

/** The computer refused the message, so its text is in the field again. */
export const Refused: Story = {
  args: {
    ...working,
    text: "Then update the migration guide",
    queued: MANY_QUEUED,
    sendChoices: sendModeChoices({ stopping: false, queueFull: true }),
    feedback: { kind: "refused", lead: "not_queued", rest: "queue_full" },
  },
};
