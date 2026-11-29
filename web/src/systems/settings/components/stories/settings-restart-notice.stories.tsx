import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import { SettingsRestartNotice } from "../settings-restart-notice";

const meta = {
  title: "systems/settings/components/SettingsRestartNotice",
  component: SettingsRestartNotice,
  parameters: { layout: "fullscreen" },
  args: {
    className: "rounded-none",
    slug: "runtime",
    runtime: { installed_version: "0.8.1", runningVersion: "0.8.0", replacement_available: true },
    restart: {
      activeSessionCount: 2,
      dismiss: fn(),
      isRestartRequired: true,
      isTriggerPending: false,
      isVisible: true,
      operationId: null,
      status: null,
      trigger: fn(),
    },
  },
  render: args => (
    <CenteredSurface>
      <div className="w-full max-w-2xl">
        <SettingsRestartNotice {...args} />
      </div>
    </CenteredSurface>
  ),
} satisfies Meta<typeof SettingsRestartNotice>;

export default meta;
type Story = StoryObj<typeof meta>;

export const RuntimeRestartNeeded: Story = {};

export const RuntimeRestarting: Story = {
  args: { restart: { ...meta.args.restart, operationId: "restart-update", status: "stopping" } },
};
