import type { Meta, StoryObj } from "@storybook/react-vite";

import { Pencil } from "../../../../icons";
import { Button } from "../../../button";
import { RunMonitor, type RunMonitorStep } from "../run-monitor";

const MINUTE = 60_000;
const STEPS: readonly RunMonitorStep[] = [
  { id: "1", label: "Thinking", length: 5 * MINUTE, state: "done" },
  { id: "2", label: "Read the contract", length: 2 * MINUTE, state: "done" },
  { id: "3", label: "Ran the tests", length: 9 * MINUTE, state: "failed" },
  { id: "4", label: "Changed the view", length: 14 * MINUTE, state: "done" },
  { id: "5", label: "Comparing the text", length: 4 * MINUTE, state: "open" },
];

const meta: Meta<typeof RunMonitor> = {
  title: "components/custom/run-charts/RunMonitor",
  component: RunMonitor,
  parameters: { layout: "padded" },
  args: {
    title: "s1-stream now",
    state: "work",
    stateLabel: "Working",
    line: "Comparing text sharpness on a Retina screen",
    icon: <Pencil />,
    elapsed: 56 * MINUTE,
    steps: STEPS,
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Working: Story = {};

export const NeedsYou: Story = {
  args: {
    state: "attention",
    stateLabel: "Needs you",
    line: "Asked for permission to open the camera",
    icon: undefined,
  },
};

export const Stopped: Story = {
  args: {
    state: "failed",
    stateLabel: "Stopped",
    line: "The provider limited this account. It can work again at 17:00.",
    icon: undefined,
    footer: (
      <>
        <Button size="sm" type="button">
          Try again
        </Button>
        <span className="ml-auto text-meta text-muted-foreground">14 steps</span>
      </>
    ),
  },
};

export const Finished: Story = {
  args: {
    state: "done",
    stateLabel: "Finished",
    line: "The live view is sharp after a resize.",
    icon: undefined,
    steps: STEPS.map(step => ({ ...step, state: "done" as const })),
  },
};

export const WithoutSteps: Story = {
  args: { state: "idle", stateLabel: "Ready", line: "No task yet", icon: undefined, steps: [] },
};
