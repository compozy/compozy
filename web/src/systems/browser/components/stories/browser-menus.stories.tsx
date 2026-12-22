import type { Meta, StoryObj } from "@storybook/react-vite";

import { BrowserMenuPreview } from "../../mocks/browser-menu-preview";

const meta: Meta<typeof BrowserMenuPreview> = {
  title: "systems/browser/components/BrowserMenus",
  component: BrowserMenuPreview,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The right-click menus of the Browser. A menu has only the actions that its target and its runtime support.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Page: Story = { args: { state: "page" } };

/** A streamed page has no DevTools, so it has no Inspect. */
export const StreamedPage: Story = { args: { state: "streamed" } };

export const AgentHasControl: Story = { args: { state: "locked" } };

export const Link: Story = { args: { state: "link" } };

export const Image: Story = { args: { state: "image" } };

export const Selection: Story = { args: { state: "selection" } };

export const Field: Story = { args: { state: "field" } };

export const YourTab: Story = { args: { state: "tab" } };

export const TabOfAnAgent: Story = { args: { state: "agent-tab" } };

export const Group: Story = { args: { state: "group" } };
