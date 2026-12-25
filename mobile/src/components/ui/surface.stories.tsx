import type { Meta, StoryObj } from "@storybook/react-native";

import { Surface } from "./surface";
import { Text } from "./text";

const meta = {
  title: "Primitives/Surface",
  component: Surface,
} satisfies Meta<typeof Surface>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Card: Story = {
  args: { variant: "card", children: <Text>Card: lists and grouped rows</Text> },
};

export const Sunken: Story = {
  args: { variant: "sunken", children: <Text>Sunken: notices inside a screen</Text> },
};

export const Elevated: Story = {
  args: { variant: "elevated", children: <Text>Elevated: content above other content</Text> },
};
