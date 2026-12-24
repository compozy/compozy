import type { Meta, StoryObj } from "@storybook/react-vite";

import { WaitsMap, type WaitsMapNode } from "../waits-map";

const NODES: readonly WaitsMapNode[] = [
  { id: "stream", title: "s1-stream", lead: "17 min", text: "Needs the window size" },
  { id: "window", title: "s5-window", lead: "45 min", text: "Needs the final size message" },
  { id: "home", title: "s6-home", lead: "38 min", text: "Needs the window that holds the page" },
  { id: "native", title: "s2-native", lead: "Working", text: "Moving a page to a new window" },
];

const meta: Meta<typeof WaitsMap> = {
  title: "components/custom/run-charts/WaitsMap",
  component: WaitsMap,
  parameters: { layout: "padded" },
  args: { nodes: NODES },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Chain: Story = {
  args: {
    links: [
      { from: "home", to: "window" },
      { from: "window", to: "native" },
      { from: "stream", to: "native" },
    ],
  },
};

export const Pair: Story = {
  args: {
    links: [
      { from: "home", to: "window" },
      { from: "window", to: "stream" },
      { from: "stream", to: "window" },
    ],
  },
};

export const Loop: Story = {
  args: {
    links: [
      { from: "home", to: "window" },
      { from: "window", to: "stream" },
      { from: "stream", to: "home" },
    ],
  },
};

export const Narrow: Story = {
  ...Pair,
  decorators: [
    Story => (
      <div className="w-80">
        <Story />
      </div>
    ),
  ],
};
