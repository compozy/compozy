import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { Button } from "../../../button";
import { TraceWaterfall } from "../trace-waterfall";
import { ROWS, RUN_NOW, RUN_START } from "./trace-talk-fixtures";

const meta: Meta<typeof TraceWaterfall> = {
  title: "components/custom/run-charts/TraceWaterfall",
  component: TraceWaterfall,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Every turn and tool call on one clock. Lines fold into marks on their parent. The arrow keys move in the tree, and Enter opens the facts of a line.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-150 max-w-full bg-background p-4">
        <Story />
      </div>
    ),
  ],
  args: {
    title: "Every turn and tool call",
    rows: ROWS,
    root: { label: "Better browser inside the app", state: "running" },
    start: RUN_START,
    now: RUN_NOW,
    renderActions: target =>
      target.turnId ? (
        <Button size="sm" type="button" variant="secondary">
          Look at this turn
        </Button>
      ) : null,
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const LiveRun: Story = {};

export const Errors: Story = { args: { defaultFilter: "errors" } };

export const OneMember: Story = {
  args: {
    rows: ROWS.filter(row => row.id === "stream"),
    root: undefined,
    title: "Turns of stream",
  },
};

export const StoppedAndUnknownCalls: Story = {
  args: { rows: ROWS.filter(row => row.id === "journal"), root: undefined },
};

export const DetailsNotAvailable: Story = {
  args: { rows: ROWS.filter(row => row.id === "old-reader"), root: undefined },
};

export const Narrow: Story = {
  decorators: [
    Story => (
      <div className="w-[328px]">
        <Story />
      </div>
    ),
  ],
};

export const LineFacts: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("treeitem", { name: /^native/ }));
    await expect(await within(document.body).findByRole("dialog")).toBeVisible();
  },
};
