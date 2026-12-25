import type { Meta, StoryObj } from "@storybook/react-native";
import Cpu from "lucide-react-native/icons/cpu";
import FolderGit2 from "lucide-react-native/icons/folder-git-2";
import GitBranch from "lucide-react-native/icons/git-branch";
import Laptop from "lucide-react-native/icons/laptop";
import Tag from "lucide-react-native/icons/tag";
import { View } from "react-native";

import { LabelChip } from "./label-chip";
import { ProgressBar } from "./progress-bar";
import { PropertyRow } from "./property-row";
import { ProviderMark } from "./provider-mark";
import { SectionHeader } from "./section-header";
import { Text } from "./text";

const noop = () => undefined;

const meta = {
  title: "Primitives/Property row",
  component: PropertyRow,
  args: { icon: Laptop, label: "Computer", value: "Studio MacBook Pro" },
} satisfies Meta<typeof PropertyRow>;

export default meta;
type Story = StoryObj<typeof meta>;

export const SessionProperties: Story = {
  render: () => (
    <View>
      <PropertyRow icon={Cpu} label="Model" value="opus-5.6 high" onPress={noop}>
        <ProviderMark provider="claude" />
      </PropertyRow>
      <PropertyRow icon={FolderGit2} label="Project" value="platform" />
      <PropertyRow
        icon={GitBranch}
        label="Branch"
        value="refactor/session-event-stream-reader-and-every-consumer"
      />
      <PropertyRow icon={Laptop} label="Computer" value="Studio MacBook Pro" />
      <PropertyRow icon={Tag} label="Labels" onPress={noop}>
        <LabelChip name="payments" color="#4ea7fc" />
      </PropertyRow>
    </View>
  ),
};

export const Progress: Story = {
  render: () => (
    <View className="gap-5">
      <ProgressBar value={0.25} label="Plan" />
      <ProgressBar value={0.78} tone="warning" label="Context window" />
      <ProgressBar value={0.96} tone="destructive" label="Usage limit" />
      <ProgressBar value={0} label="Not started" />
    </View>
  ),
};

export const SectionHeaders: Story = {
  render: () => (
    <View className="-mx-4">
      <SectionHeader title="Needs you" count={2} />
      <SectionHeader title="Recent" />
      <SectionHeader
        title="Archived"
        count={128}
        action={
          <Text variant="caption" tone="muted">
            Show
          </Text>
        }
      />
    </View>
  ),
};
