import type { Meta, StoryObj } from "@storybook/react-vite";

import { TraceFlame } from "../trace-flame";
import { at, renderMark, ROWS, RUN_NOW, RUNNING_TURN } from "./trace-talk-fixtures";

const meta: Meta<typeof TraceFlame> = {
  title: "components/custom/run-charts/TraceFlame",
  component: TraceFlame,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "The calls of one turn, each as wide as its time. Calls that ran at the same time take more rows. Enter zooms into a call, and Escape shows the full turn.",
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
    turn: RUNNING_TURN,
    color: "var(--color-group-2)",
    mark: renderMark("stream", 14),
    now: RUN_NOW,
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const RunningTurn: Story = {};

export const ParallelCalls: Story = {
  args: {
    turn: {
      id: "parallel",
      kind: "work",
      label: "Read four files at the same time",
      state: "done",
      start: at(0),
      end: at(4),
      calls: [0, 1, 2, 3].map(index => ({
        id: `p${index}`,
        kind: "read",
        label: `Read part-${index + 1}.ts`,
        tool: "Read",
        state: index === 2 ? "failed" : "done",
        start: at(0.5 + index * 0.1),
        end: at(1.6 + index * 0.4),
        error: index === 2 ? "The file does not exist." : undefined,
      })),
    },
  },
};

export const DetailsNotAvailable: Story = {
  args: { turn: ROWS.find(row => row.id === "old-reader")!.turns[0]! },
};
