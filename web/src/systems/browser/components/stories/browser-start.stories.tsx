import type { Meta, StoryObj } from "@storybook/react-vite";

import { startFixture } from "../../mocks/browser-start";
import { BrowserStartPage } from "../browser-start-page";

const meta: Meta<typeof BrowserStartPage> = {
  title: "systems/browser/components/BrowserStartPage",
  component: BrowserStartPage,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The first page of a Browser: the address field, the pages that need the operator, then the groups of the strip. Close idle tabs and Close all act at once.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="flex h-screen flex-col">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Groups: Story = { args: startFixture("idle") };

export const Empty: Story = { args: startFixture("empty") };

export const DevServers: Story = { args: startFixture("servers") };

export const CloseFailed: Story = { args: startFixture("close-failed") };

export const InstallFailed: Story = { args: startFixture("failed") };

export const ListFailed: Story = { args: startFixture("error") };

export const ManyTabs: Story = { args: startFixture("scale") };

export const ReadOnly: Story = { args: startFixture("idle", true) };
