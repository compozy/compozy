import type { Meta, StoryObj } from "@storybook/react-native";

import { TextField } from "./text-field";

const meta = {
  title: "Primitives/Text field",
  component: TextField,
  args: { label: "Account email", placeholder: "name@example.com" },
} satisfies Meta<typeof TextField>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Empty: Story = { args: { hint: "Type the email of this account." } };

export const WithError: Story = {
  args: { defaultValue: "maya@studio.de", error: "That email doesn't match this account." },
};

export const Disabled: Story = { args: { defaultValue: "maya@studio.dev", disabled: true } };
