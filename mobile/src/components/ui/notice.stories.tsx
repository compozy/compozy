import type { Meta, StoryObj } from "@storybook/react-native";
import Info from "lucide-react-native/icons/info";

import { Button } from "./button";
import { Notice } from "./notice";

const meta = {
  title: "Primitives/Notice",
  component: Notice,
} satisfies Meta<typeof Notice>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Information: Story = { args: { text: "No purchases to restore.", icon: Info } };

export const Failure: Story = {
  args: { text: "The purchase did not finish. Try again.", tone: "destructive" },
};

export const WithAction: Story = {
  args: {
    text: "Can't load plans.",
    tone: "destructive",
    children: <Button label="Try again" onPress={() => undefined} />,
  },
};

/** For a screen that already has a primary button. */
export const WithSecondaryAction: Story = {
  args: {
    text: "Couldn't load labels. The computer didn't answer.",
    tone: "destructive",
    children: <Button label="Try again" variant="secondary" size="sm" onPress={() => undefined} />,
  },
};
