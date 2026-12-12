import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { ExtensionLogPanel } from "../extension-log-panel";

const meta = {
  title: "systems/extensions/components/ExtensionLogPanel",
  component: ExtensionLogPanel,
  parameters: { layout: "padded" },
  args: { name: "release-notes", bare: true },
  decorators: [
    Story => (
      <div className="w-72 max-w-full">
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof ExtensionLogPanel>;
export default meta;
type Story = StoryObj<typeof meta>;

const logs = {
  entries: [],
  error: null,
  follow: false,
  isLoading: false,
  refetch: fn(),
  setFollow: fn(),
  status: "paused",
} as const;

export const Reconnecting: Story = {
  args: {
    logs: {
      ...logs,
      status: "reconnecting",
      follow: true,
      entries: [
        {
          timestamp: "2026-04-18T14:02:40Z",
          sequence: 42,
          stream_epoch: "fixture",
          message: "release-notes/operations/internationalization-preview/manifest.json",
        },
      ],
    },
  },
};
export const Failed: Story = {
  args: {
    logs: {
      ...logs,
      entries: [],
      error: new Error(
        "Could not read the retained lines for release-notes/internationalization-preview."
      ),
    },
  },
};
