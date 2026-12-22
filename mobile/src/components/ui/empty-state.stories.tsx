import type { Meta, StoryObj } from "@storybook/react-native";
import CloudOff from "lucide-react-native/icons/cloud-off";
import Hand from "lucide-react-native/icons/hand";

import { Button } from "./button";
import { EmptyState } from "./empty-state";

const meta = {
  title: "Primitives/Empty state",
  component: EmptyState,
  args: { title: "Nothing needs you." },
} satisfies Meta<typeof EmptyState>;

export default meta;
type Story = StoryObj<typeof meta>;

export const TitleOnly: Story = { args: { icon: Hand } };

export const WithAction: Story = {
  args: {
    icon: CloudOff,
    title: "Can't load your computers",
    description: "Can't reach CompozyOS. Check your connection and try again.",
    actions: <Button label="Try again" variant="secondary" />,
  },
};
