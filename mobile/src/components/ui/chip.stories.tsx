import type { Meta, StoryObj } from "@storybook/react-native";
import FolderGit2 from "lucide-react-native/icons/folder-git-2";
import Laptop from "lucide-react-native/icons/laptop";
import { View } from "react-native";

import { AgentFace } from "./agent-face";
import { Chip } from "./chip";
import { LabelChip, PullRequestChip } from "./label-chip";
import { Text } from "./text";

const noop = () => undefined;

const meta = {
  title: "Primitives/Chip",
  component: Chip,
  args: { label: "platform", onPress: noop },
} satisfies Meta<typeof Chip>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Choices: Story = {
  render: () => (
    <View className="flex-row flex-wrap gap-2">
      <Chip label="platform" icon={FolderGit2} onPress={noop} />
      <Chip label="Studio MacBook Pro" icon={Laptop} onPress={noop} />
      <Chip
        label="Analyst"
        leading={<AgentFace agent={{ name: "analyst" }} size={18} decorative />}
        onPress={noop}
      />
    </View>
  ),
};

export const Filters: Story = {
  render: () => (
    <View className="flex-row flex-wrap gap-2">
      <Chip label="All" selected onPress={noop} />
      <Chip
        label="Needs you"
        onPress={noop}
        trailing={
          <Text variant="caption" tone="muted" tabular>
            2
          </Text>
        }
      />
      <Chip label="Working" onPress={noop} />
    </View>
  ),
};

export const LongLabel: Story = {
  args: { label: "refactor/session-event-stream-reader-and-every-consumer", icon: FolderGit2 },
};

export const SessionMeta: Story = {
  render: () => (
    <View className="flex-row flex-wrap gap-1.5">
      <LabelChip name="payments" color="#4ea7fc" />
      <LabelChip name="A label with a name that is far too long for one row" color="#e56aa2" />
      <PullRequestChip number={418} state="open" />
      <PullRequestChip number={419} state="draft" />
      <PullRequestChip number={2307} state="merged" />
      <PullRequestChip number={88} state="closed" />
    </View>
  ),
};
