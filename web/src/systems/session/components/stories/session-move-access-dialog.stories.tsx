import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { SessionMoveAccessDialogView } from "../session-move-access-dialog-view";

const meta: Meta<typeof SessionMoveAccessDialogView> = {
  title: "systems/session/components/SessionMoveAccessDialogView",
  component: SessionMoveAccessDialogView,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Pro and link prompts (`_uiux.md` S11). Continue on another computer opens this in place of the dialog when the account is not Pro or this computer is not linked.",
      },
    },
  },
  args: { open: true, onOpenChange: fn(), onAction: fn(), reason: "upgrade" },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Not Pro: the upgrade prompt. */
export const NeedsPro: Story = {};

/** This computer is not linked: the link prompt. */
export const NeedsLink: Story = { args: { reason: "link" } };
