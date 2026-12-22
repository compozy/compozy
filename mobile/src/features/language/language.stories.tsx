import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { SheetFrame } from "@/gallery/screen-frames";

import { LanguageButton } from "./language-button";
import { LanguageSheet } from "./language-sheet";

const noop = () => undefined;

const meta = {
  title: "Screens/Language",
  component: LanguageSheet,
  args: { onDone: noop },
  parameters: { gallery: "screen" },
} satisfies Meta<typeof LanguageSheet>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Choices: Story = {
  decorators: [
    Story => (
      <SheetFrame>
        <Story />
      </SheetFrame>
    ),
  ],
};

/** The pill of the welcome screen. */
export const Pill: Story = {
  render: () => (
    <View className="flex-1 items-center justify-center">
      <LanguageButton onPress={noop} />
    </View>
  ),
};
