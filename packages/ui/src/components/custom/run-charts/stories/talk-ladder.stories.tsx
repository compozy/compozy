import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";

import { TalkLadder, type TalkLadderProps } from "../talk-ladder";
import { MESSAGES, PEOPLE, renderMark } from "./trace-talk-fixtures";

function SelectableLadder(props: TalkLadderProps) {
  const [selected, setSelected] = useState(props.selected ?? null);
  return <TalkLadder {...props} onSelect={setSelected} selected={selected} />;
}

const meta: Meta<typeof TalkLadder> = {
  title: "components/custom/run-charts/TalkLadder",
  component: TalkLadder,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Messages in order. Each row draws a step from the author to the readers. A face in the heading shows only the messages of one participant.",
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
  render: args => <SelectableLadder {...args} />,
  args: {
    participants: PEOPLE,
    messages: MESSAGES.slice(0, 18),
    renderMark,
    selected: 7,
    onSelect: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const InOrder: Story = {};

export const Narrow: Story = {
  decorators: [
    Story => (
      <div className="w-[328px]">
        <Story />
      </div>
    ),
  ],
};
