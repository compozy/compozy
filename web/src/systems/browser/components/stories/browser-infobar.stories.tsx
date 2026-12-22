import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { closeFailures } from "../../mocks/browser-window-fixtures";
import { BrowserCloseNotice } from "../browser-infobar";

const meta: Meta<typeof BrowserCloseNotice> = {
  title: "systems/browser/components/BrowserCloseNotice",
  component: BrowserCloseNotice,
  args: { titles: closeFailures.slice(0, 1), onRetry: fn(), onDismiss: fn() },
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component: "Shows below the address bar when a closed tab returns to its place.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const OneTab: Story = {};

export const ManyTabs: Story = { args: { titles: closeFailures } };
