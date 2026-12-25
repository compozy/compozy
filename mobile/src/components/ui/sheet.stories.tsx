import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { SheetFrame } from "@/gallery/screen-frames";

import { Button } from "./button";
import { Row } from "./row";
import { Sheet } from "./sheet";

const noop = () => undefined;

const meta = {
  title: "Primitives/Sheet",
  component: Sheet,
  args: { title: "Move to a project", children: null },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <SheetFrame>
        <Story />
      </SheetFrame>
    ),
  ],
} satisfies Meta<typeof Sheet>;

export default meta;
type Story = StoryObj<typeof meta>;

export const FitsItsContent: Story = {
  args: {
    children: (
      <View>
        <Row title="platform" onPress={noop} />
        <Row title="partner-portal" onPress={noop} divider={false} />
      </View>
    ),
  },
};

/** Content that is taller than the screen scrolls between the title and the footer. */
export const LongContent: Story = {
  args: {
    leading: <Button label="Cancel" variant="ghost" size="sm" />,
    trailing: <Button label="Move" size="sm" />,
    footer: <Button label="New project" variant="secondary" />,
    children: Array.from({ length: 40 }, (_, index) => (
      <Row key={index} title={`Project ${index + 1}`} onPress={noop} />
    )),
  },
};
