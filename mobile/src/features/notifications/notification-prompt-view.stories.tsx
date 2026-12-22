import type { Meta, StoryObj } from "@storybook/react-native";

import { SheetFrame } from "@/gallery/screen-frames";

import { NotificationPromptView } from "./notification-prompt-view";

const noop = () => undefined;

const meta = {
  title: "Screens/Notification prompt",
  component: NotificationPromptView,
  args: { onAllow: noop, onSkip: noop },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <SheetFrame>
        <Story />
      </SheetFrame>
    ),
  ],
} satisfies Meta<typeof NotificationPromptView>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

/** The system prompt covers the sheet. */
export const SystemPromptOpen: Story = { args: { requesting: true } };
