import type { Meta, StoryObj } from "@storybook/react-vite";
import { Surface } from "@compozy/ui";
import { fn } from "storybook/test";

import { chipFixtures, stripFixtures } from "../../mocks/browser-window-fixtures";
import { BrowserControlChip } from "../browser-control-chip";
import { BrowserControlLayer } from "../browser-control-layer";
import { BrowserControlStrip } from "../browser-control-strip";
import type { BrowserChipProps } from "../../hooks/use-browser-control-state";

const meta: Meta<typeof BrowserControlStrip> = {
  title: "systems/browser/components/BrowserControlStrip",
  component: BrowserControlStrip,
  args: { ...stripFixtures.login, agent: "Checkout reviewer", onAction: fn(), onCancel: fn() },
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "What needs a decision above the page, and who has control of the page in the toolbar.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

const chip = (props: BrowserChipProps): Story => ({
  render: () => (
    <div className="@container/browser-bar flex h-10 w-full items-center px-3">
      <BrowserControlChip chip={{ ...props, onAction: props.onAction && fn() }} />
    </div>
  ),
});

export const AgentHasControl = chip(chipFixtures.passive);

export const YouHaveControl = chip(chipFixtures.you);

/** The agent waits for the page until the operator returns the control. */
export const AgentWaits = chip(chipFixtures.waiting);

export const ReadOnly = chip(chipFixtures.viewer);

export const AnotherPersonHasControl = chip(chipFixtures["other-person"]);

export const SignIn: Story = {};

export const DevToolsOpen: Story = { args: stripFixtures.devtools };

/** A press on a page that an agent controls offers Take control at the pointer. */
export const TakeControlAtThePointer: Story = {
  render: ({ agent }) => (
    <Surface variant="sunken" size="flush" className="relative h-80 w-full">
      <BrowserControlLayer agent={agent} defaultPoint={{ x: 240, y: 120 }} onTake={fn()} />
    </Surface>
  ),
};
