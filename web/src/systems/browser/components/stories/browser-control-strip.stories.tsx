import type { Meta, StoryObj } from "@storybook/react-vite";
import { Surface } from "@compozy/ui";
import { fn } from "storybook/test";

import { stripFixtures } from "../../mocks/browser-window-fixtures";
import { BrowserControlLayer } from "../browser-control-layer";
import { BrowserControlStrip } from "../browser-control-strip";

const meta: Meta<typeof BrowserControlStrip> = {
  title: "systems/browser/components/BrowserControlStrip",
  component: BrowserControlStrip,
  args: { state: "idle", agent: "Checkout reviewer", onAction: fn(), onCancel: fn() },
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component: "Who has control of the page, and the one action that moves it.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const AgentHasControl: Story = { args: stripFixtures.passive };

export const YouHaveControl: Story = { args: stripFixtures.you };

/** The agent waits for the page until the operator returns the control. */
export const AgentWaits: Story = { args: stripFixtures.waiting };

export const SignIn: Story = { args: stripFixtures.login };

export const ReadOnly: Story = { args: stripFixtures.viewer };

/** A press on a page that an agent controls offers Take control at the pointer. */
export const TakeControlAtThePointer: Story = {
  render: ({ agent }) => (
    <Surface variant="sunken" size="flush" className="relative h-80 w-full">
      <BrowserControlLayer agent={agent} defaultPoint={{ x: 240, y: 120 }} onTake={fn()} />
    </Surface>
  ),
};
