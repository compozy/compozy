import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { SHELL_FEATURES } from "@/features/shell/start-route";

import { TabBarPreview } from "./tab-bar-preview";

const meta = {
  title: "Screens/Tab bar",
  component: TabBarPreview,
  args: { features: { needsYou: true }, selected: "sessions" },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <View className="flex-1 justify-end">
        <Story />
      </View>
    ),
  ],
} satisfies Meta<typeof TabBarPreview>;

export default meta;
type Story = StoryObj<typeof meta>;

/** The tabs of this build. */
export const ThisBuild: Story = { args: { features: SHELL_FEATURES, selected: "computers" } };

export const NothingWaits: Story = {};

export const ItemsWait: Story = { args: { needsYouCount: 3 } };

export const ManyItemsWait: Story = { args: { needsYouCount: 120, selected: "needs-you" } };
