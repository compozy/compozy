import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { Skeleton, SkeletonRow } from "./skeleton";

const meta = {
  title: "Primitives/Skeleton",
  component: Skeleton,
} satisfies Meta<typeof Skeleton>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Blocks: Story = {
  render: () => (
    <View className="gap-3">
      <Skeleton className="h-5 w-1/2" />
      <Skeleton className="h-4 w-full" />
      <Skeleton className="h-4 w-4/5" />
    </View>
  ),
};

export const ListRows: Story = {
  render: () => (
    <View className="-mx-4">
      <SkeletonRow />
      <SkeletonRow />
      <SkeletonRow />
    </View>
  ),
};
