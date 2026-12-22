import type { Meta, StoryObj } from "@storybook/react-vite";

import { browserTabsFixture } from "../../mocks/browser-tabs";
import { BrowserWindowPreview } from "../../mocks/browser-window-preview";

/** Throwaway: this story exists only on the captures branch. */
const meta: Meta<typeof BrowserWindowPreview> = {
  title: "systems/browser/components/BrowserTabTooltip",
  component: BrowserWindowPreview,
  parameters: { layout: "fullscreen" },
};

export default meta;

const title =
  "Review checkout, shipping rates and tax rules for each region before the spring release · Northstar documentation for merchants and partners";
const fixture = browserTabsFixture("groups");

export const LongTitle: StoryObj<typeof meta> = {
  args: {
    fixture: {
      ...fixture,
      tabs: fixture.tabs.map(tab => (tab.id === "mine" ? { ...tab, title } : tab)),
    },
  },
};
