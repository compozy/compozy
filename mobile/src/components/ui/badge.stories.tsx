import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { Badge } from "./badge";

const meta = {
  title: "Primitives/Badge",
  component: Badge,
  args: { label: "Online" },
} satisfies Meta<typeof Badge>;

export default meta;
type Story = StoryObj<typeof meta>;

export const SessionStates: Story = {
  render: () => (
    <View className="gap-4">
      <Badge label="Needs you" tone="attn" />
      <Badge label="Working" tone="success" />
      <Badge label="Failed" tone="destructive" />
      <Badge label="Idle" tone="muted" />
    </View>
  ),
};

export const ComputerStates: Story = {
  render: () => (
    <View className="gap-4">
      <Badge label="Online" tone="success" />
      <Badge label="Offline" tone="muted" />
      <Badge label="Waiting for approval" tone="accent" />
      <Badge label="Phone access off" tone="warning" />
      <Badge label="Phone access not allowed" tone="warning" />
      <Badge label="Needs Pro" tone="warning" />
      <Badge label="Needs update" tone="warning" />
    </View>
  ),
};

/** Large text sizes wrap the label. The dot stays on the first line. */
export const Wrapped: Story = {
  render: () => (
    <View className="w-40">
      <Badge label="Phone access not allowed" tone="warning" />
    </View>
  ),
};

export const WithoutDot: Story = { args: { label: "Idle", dot: false } };
