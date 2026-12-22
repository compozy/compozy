import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";

import { SearchField, type SearchFieldProps } from "./search-field";

function Controlled({ value, ...props }: SearchFieldProps) {
  const [text, setText] = useState(value);
  return <SearchField {...props} value={text} onChangeText={setText} onClear={() => setText("")} />;
}

const noop = () => undefined;

const meta = {
  title: "Primitives/Search field",
  component: SearchField,
  args: { value: "", placeholder: "Search sessions", onChangeText: noop, onClear: noop },
  render: args => <Controlled {...args} />,
} satisfies Meta<typeof SearchField>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Empty: Story = {};

export const WithText: Story = { args: { value: "refund" } };
