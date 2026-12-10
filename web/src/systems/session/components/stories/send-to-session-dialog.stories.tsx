import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { SendToSessionDialog } from "../send-to-session-dialog";

const CI_FAILURE_SUMMARY =
  "CI run #4821 on fix/checkout-flake failed in e2e-chromium (2m 18s) and e2e-webkit (2m 49s) with 3 flaky retries. Inspect both failing Playwright specs and propose a fix.";

const meta: Meta<typeof SendToSessionDialog> = {
  title: "systems/session/components/SendToSessionDialog",
  component: SendToSessionDialog,
  args: {
    open: true,
    message: CI_FAILURE_SUMMARY,
    sourceLabel: "CI run",
    onConfirm: fn(),
    onCancel: fn(),
  },
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The send-to-session confirmation for a card's `prompt_session` action or a `choice` option. It shows the exact message in a read-only block that scrolls past 240 px. Nothing is sent until the operator selects Send.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** The CI card's "Send failure summary" action, before Send. */
export const Default: Story = {};

/** Send is in flight: the button holds its width with a spinner, and Cancel waits. */
export const Sending: Story = { args: { isPending: true } };

/** A turn is running: the message queues behind it. */
export const BusySession: Story = { args: { busy: true } };

/** The live card changed after the dialog opened: the block shows the current text. */
export const CardChanged: Story = {
  args: {
    changed: true,
    message: CI_FAILURE_SUMMARY.replace("3 flaky retries", "2 failed jobs and 3 flaky retries"),
  },
};
