import type { Meta, StoryObj } from "@storybook/react-native";
import { ScrollView } from "react-native";

import { FIXTURE_NOW } from "@/data/fixtures";
import { fixtureRequests } from "@/data/needs-you-fixtures";
import { TabScreenFrame } from "@/gallery/screen-frames";

import { RequestCard } from "./request-card";
import {
  OTHER_DEVICE,
  REMOVED_DEVICE,
  answeredBy,
  answeredHere,
  failed,
  settled,
  storyEntry,
  waitingCount,
} from "./story-entries";

const noop = () => undefined;
const {
  command,
  longCommand,
  fileChange,
  newFile,
  toolInput,
  notebook,
  noInput,
  noDetails,
  twoChoices,
  irreversible,
  unclassified,
  reach,
  ownWords,
} = fixtureRequests;

const meta = {
  title: "Screens/Permission card",
  component: RequestCard,
  args: { entry: storyEntry(command), now: FIXTURE_NOW, onDecide: noop },
  parameters: { gallery: "screen" },
  decorators: [
    (Story, { args }) => (
      <TabScreenFrame title="Needs you" tab="needs-you" needsYouCount={waitingCount([args.entry])}>
        <ScrollView contentContainerClassName="px-4 pb-8 pt-2">
          <Story />
        </ScrollView>
      </TabScreenFrame>
    ),
  ],
} satisfies Meta<typeof RequestCard>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Command: Story = {};

export const LongCommand: Story = { args: { entry: storyEntry(longCommand) } };

export const FileChange: Story = { args: { entry: storyEntry(fileChange) } };

export const NewFile: Story = { args: { entry: storyEntry(newFile) } };

export const ToolInput: Story = { args: { entry: storyEntry(toolInput) } };

export const Notebook: Story = { args: { entry: storyEntry(notebook) } };

/** The agent sent no input, so the card says that the request is not complete. */
export const NoInput: Story = { args: { entry: storyEntry(noInput) } };

/** The transcript request is not loaded, so the card has only the title. */
export const NoDetails: Story = { args: { entry: storyEntry(noDetails) } };

export const TwoChoices: Story = { args: { entry: storyEntry(twoChoices) } };

export const WithSessionLink: Story = { args: { onOpenSession: noop } };

/** The computer says that nobody can undo the command, so it offers no answer to remember. */
export const CannotBeUndone: Story = { args: { entry: storyEntry(irreversible) } };

/** One question covers the place and the command. */
export const AnotherPlace: Story = { args: { entry: storyEntry(reach) } };

export const NotClassified: Story = { args: { entry: storyEntry(unclassified) } };

/** Decisions that this build does not know keep the words of the agent. */
export const UnknownChoices: Story = { args: { entry: storyEntry(ownWords) } };

export const Checking: Story = {
  args: { entry: storyEntry(command, { kind: "checking", choice: "allow-once" }) },
};

export const Sending: Story = {
  args: { entry: storyEntry(command, { kind: "sending", choice: "reject-once" }) },
};

export const AllowedOnce: Story = {
  args: { entry: storyEntry(command, answeredHere("allow-once")) },
};

export const AlwaysAllowed: Story = {
  args: { entry: storyEntry(command, answeredHere("allow-always")) },
};

export const NotAllowed: Story = {
  args: { entry: storyEntry(command, answeredHere("reject-once")) },
};

export const AnsweredOnAnotherDevice: Story = {
  args: { entry: storyEntry(command, answeredBy(OTHER_DEVICE, "reject-once")) },
};

/** The account no longer lists the device that answered. */
export const AnsweredOnRemovedDevice: Story = {
  args: { entry: storyEntry(command, answeredBy(REMOVED_DEVICE, "allow-once")) },
};

export const AnsweredOnComputer: Story = {
  args: { entry: storyEntry(command, answeredBy("operator", "allow-once")) },
};

export const Expired: Story = {
  args: { entry: storyEntry(command, settled({ kind: "expired" })) },
};

export const Canceled: Story = {
  args: { entry: storyEntry(command, settled({ kind: "canceled" })) },
};

export const NoLongerAvailable: Story = {
  args: { entry: storyEntry(command, settled({ kind: "unavailable" })) },
};

export const CannotReachComputer: Story = {
  args: { entry: storyEntry(command, failed("unreachable")) },
};

export const AccessNotConfirmed: Story = {
  args: { entry: storyEntry(command, failed("access-unconfirmed")) },
};

export const Refused: Story = { args: { entry: storyEntry(command, failed("refused")) } };
