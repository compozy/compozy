import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";

import { TalkMap, type TalkMapProps, type TalkPairEnds } from "../talk-map";
import { TalkTable } from "../talk-table";
import type { TalkDirection } from "../talk-types";
import {
  at,
  LARGE_MESSAGES,
  LARGE_NODES,
  MESSAGES,
  NODES,
  renderMark,
  RUN_NOW,
} from "./trace-talk-fixtures";

function SelectableMap(props: TalkMapProps) {
  const [pair, setPair] = useState<TalkPairEnds | null>(props.selectedPair ?? null);
  return <TalkMap {...props} onSelectPair={setPair} selectedPair={pair} />;
}

function SelectableTable({ nodes, messages, now }: TalkMapProps) {
  const [direction, setDirection] = useState<TalkDirection | null>(null);
  return (
    <TalkTable
      messages={messages}
      nodes={nodes}
      now={now}
      onSelect={setDirection}
      renderMark={renderMark}
      selected={direction}
    />
  );
}

const meta: Meta<typeof TalkMap> = {
  title: "components/custom/run-charts/TalkMap",
  component: TalkMap,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Who talks to whom. A link gets stronger with each message. Active participants stand near the middle. `TalkTable` shows the same data as a table.",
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
  render: args => <SelectableMap {...args} />,
  args: { nodes: NODES, messages: MESSAGES, now: RUN_NOW, renderMark },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const LiveRun: Story = {};

export const SelectedPair: Story = {
  args: { selectedPair: { a: "reviewer", b: "stream" } },
};

/** The clock stands at the first hour, so later messages do not count. */
export const HeldMoment: Story = { args: { now: at(60) } };

export const LargestMap: Story = {
  args: { nodes: LARGE_NODES, messages: LARGE_MESSAGES },
};

export const NoMessages: Story = { args: { messages: [] } };

export const Narrow: Story = {
  decorators: [
    Story => (
      <div className="w-[328px]">
        <Story />
      </div>
    ),
  ],
};

export const AsTable: Story = { render: args => <SelectableTable {...args} /> };
