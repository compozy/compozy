import type { Meta, StoryObj } from "@storybook/react-native";
import RotateCw from "lucide-react-native/icons/rotate-cw";
import { View } from "react-native";

import { Button } from "./button";
import { Icon } from "./icon";

const meta = {
  title: "Primitives/Button",
  component: Button,
  args: { label: "Continue" },
} satisfies Meta<typeof Button>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Variants: Story = {
  render: () => (
    <View className="gap-3">
      <Button label="Primary" />
      <Button label="Secondary" variant="secondary" />
      <Button label="Destructive" variant="destructive" />
      <Button label="Ghost" variant="ghost" />
    </View>
  ),
};

export const Sizes: Story = {
  render: () => (
    <View className="items-start gap-3">
      <Button label="Large" size="lg" />
      <Button label="Medium" size="md" />
      <Button label="Small" size="sm" />
    </View>
  ),
};

export const Loading: Story = {
  render: () => (
    <View className="gap-3">
      <Button label="Primary" loading />
      <Button label="Secondary" variant="secondary" loading />
      <Button label="Destructive" variant="destructive" loading />
      <Button label="Ghost" variant="ghost" loading />
    </View>
  ),
};

export const Disabled: Story = {
  render: () => (
    <View className="gap-3">
      <Button label="Primary" disabled />
      <Button label="Secondary" variant="secondary" disabled />
      <Button label="Destructive" variant="destructive" disabled />
      <Button label="Ghost" variant="ghost" disabled />
    </View>
  ),
};

export const WithIcon: Story = {
  args: {
    label: "Try again",
    variant: "secondary",
    leading: ({ color }) => <Icon icon={RotateCw} size={18} color={color} />,
  },
};

export const DisabledWithIcon: Story = { args: { ...WithIcon.args, disabled: true } };

export const LongLabel: Story = {
  args: { label: "Allow this command for the rest of the session on Studio MacBook Pro" },
};
