import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { ProviderMark } from "./provider-mark";
import { Text } from "./text";

const PROVIDERS = [
  "claude",
  "codex",
  "cursor",
  "copilot",
  "gemini",
  "agy",
  "kimi-cli",
  "ollama",
  "opencode",
  "openrouter",
  "pi",
  "qwen-code",
  "xai",
  "zai",
  "custom-provider",
];

const meta = {
  title: "Primitives/Provider mark",
  component: ProviderMark,
  args: { provider: "claude", size: 24 },
} satisfies Meta<typeof ProviderMark>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Providers: Story = {
  render: () => (
    <View className="gap-3">
      {PROVIDERS.map(provider => (
        <View key={provider} className="flex-row items-center gap-3">
          <ProviderMark provider={provider} />
          <ProviderMark provider={provider} size={24} />
          <Text variant="meta">{provider}</Text>
        </View>
      ))}
    </View>
  ),
};

export const ComputerOffline: Story = {
  render: () => (
    <View className="flex-row gap-4">
      {PROVIDERS.map(provider => (
        <ProviderMark key={provider} provider={provider} muted />
      ))}
    </View>
  ),
};
