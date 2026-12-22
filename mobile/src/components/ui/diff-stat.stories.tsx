import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { DiffStat } from "./diff-stat";
import { Elapsed } from "./elapsed";

const minutesAgo = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

const meta = {
  title: "Primitives/Numbers",
  component: DiffStat,
  args: { additions: 128, deletions: 41 },
} satisfies Meta<typeof DiffStat>;

export default meta;
type Story = StoryObj<typeof meta>;

export const DiffStats: Story = {
  render: () => (
    <View className="items-start gap-3">
      <DiffStat additions={128} deletions={41} />
      <DiffStat additions={0} deletions={3} />
      <DiffStat additions={12480} deletions={9033} />
    </View>
  ),
};

export const ElapsedTime: Story = {
  render: () => (
    <View className="gap-3">
      <Elapsed since={minutesAgo(0)} />
      <Elapsed since={minutesAgo(6.2)} />
      <Elapsed since={minutesAgo(64)} />
    </View>
  ),
};
