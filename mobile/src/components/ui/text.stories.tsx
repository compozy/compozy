import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { Text, type TextTone, type TextVariant } from "./text";

const VARIANTS: { variant: TextVariant; sample: string }[] = [
  { variant: "display", sample: "Computers" },
  { variant: "title", sample: "CompozyOS is locked" },
  { variant: "heading", sample: "Set up your computer" },
  { variant: "item", sample: "Ship the Mexico partial-refund fix" },
  { variant: "body", sample: "Follow your agents and answer them from your phone." },
  { variant: "callout", sample: "Can't reach CompozyOS. Check your connection and try again." },
  { variant: "meta", sample: "Offline · last seen 42 min ago" },
  { variant: "caption", sample: "Signed in as maya@studio.dev" },
  { variant: "badge", sample: "Waiting for approval" },
  { variant: "count", sample: "12" },
  { variant: "eyebrow", sample: "Security" },
  { variant: "code", sample: "make migrate ENV=staging" },
  { variant: "mono", sample: "internal/session/stream.go" },
];

const TONES: TextTone[] = [
  "default",
  "strong",
  "secondary",
  "muted",
  "subtle",
  "brand",
  "attn",
  "success",
  "warning",
  "destructive",
  "merged",
];

const meta = {
  title: "Primitives/Text",
  component: Text,
} satisfies Meta<typeof Text>;

export default meta;
type Story = StoryObj<typeof meta>;

export const TypeScale: Story = {
  render: () => (
    <View className="gap-5">
      {VARIANTS.map(({ variant, sample }) => (
        <View key={variant} className="gap-1">
          <Text variant="caption" tone="muted">
            {variant}
          </Text>
          <Text variant={variant}>{sample}</Text>
        </View>
      ))}
    </View>
  ),
};

export const Tones: Story = {
  render: () => (
    <View className="gap-3">
      {TONES.map(tone => (
        <Text key={tone} tone={tone} weight="medium">
          {tone}
        </Text>
      ))}
    </View>
  ),
};

export const Weights: Story = {
  render: () => (
    <View className="gap-3">
      <Text weight="normal">Normal</Text>
      <Text weight="medium">Medium</Text>
      <Text weight="semibold">Semibold</Text>
    </View>
  ),
};
