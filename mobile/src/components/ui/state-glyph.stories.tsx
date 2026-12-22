import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { StateGlyph, type StateGlyphState } from "./state-glyph";
import { Text } from "./text";

const STATES: { state: StateGlyphState; label: string }[] = [
  { state: "running", label: "Working" },
  { state: "queued", label: "Queued" },
  { state: "delegated", label: "Waiting on subagents" },
  { state: "monitoring", label: "Watching" },
  { state: "attention", label: "Needs you" },
  { state: "done", label: "Done" },
  { state: "failed", label: "Failed" },
  { state: "stopped", label: "Stopped" },
  { state: "idle", label: "Idle" },
];

const meta = {
  title: "Primitives/State glyph",
  component: StateGlyph,
  args: { state: "running" },
} satisfies Meta<typeof StateGlyph>;

export default meta;
type Story = StoryObj<typeof meta>;

export const States: Story = {
  render: () => (
    <View className="gap-3">
      {STATES.map(({ state, label }) => (
        <View key={state} className="flex-row items-center gap-3">
          <StateGlyph state={state} />
          <StateGlyph state={state} size={24} />
          <Text variant="meta">{label}</Text>
        </View>
      ))}
    </View>
  ),
};

export const Halo: Story = {
  args: { state: "attention", halo: true, label: "Needs you" },
  render: args => (
    <View className="items-start p-2">
      <StateGlyph {...args} />
    </View>
  ),
};
