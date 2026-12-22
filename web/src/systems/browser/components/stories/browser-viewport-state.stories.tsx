import type { Meta, StoryObj } from "@storybook/react-vite";
import { Surface } from "@compozy/ui";

import { viewportFixtures } from "../../mocks/browser-window-fixtures";
import { BrowserViewportState } from "../browser-viewport-state";

const meta: Meta<typeof BrowserViewportState> = {
  title: "systems/browser/components/BrowserViewportState",
  component: BrowserViewportState,
  decorators: [
    Story => (
      <Surface size="flush" className="flex h-dvh w-full flex-col">
        <Story />
      </Surface>
    ),
  ],
  parameters: {
    layout: "fullscreen",
    docs: { description: { component: "What the page area shows when it has no page to show." } },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Waking: Story = { args: viewportFixtures.waking };

export const LoadFailed: Story = { args: viewportFixtures.failed };

export const ShownElsewhere: Story = { args: viewportFixtures.elsewhere };

export const ClosedByYou: Story = { args: viewportFixtures["closed-operator"] };

export const ClosedByAnAgent: Story = { args: viewportFixtures["closed-agent"] };

/** The tab has no saved page, so it has no Reopen. */
export const CannotReopen: Story = { args: viewportFixtures.gone };

export const TooManyAwake: Story = { args: viewportFixtures.limit };
