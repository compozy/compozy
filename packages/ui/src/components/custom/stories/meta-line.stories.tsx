import type { Meta, StoryObj } from "@storybook/react-vite";

import { Clock3 } from "../../../icons";
import { MetaLine } from "../meta-line";

const meta: Meta<typeof MetaLine> = {
  title: "components/custom/MetaLine",
  component: MetaLine,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "A quiet line of short facts with a dot between two of them. When the line wraps, no line starts or ends with a dot. The caller sets the text size and the ink.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

function Facts() {
  return (
    <MetaLine className="text-eyebrow text-subtle">
      <MetaLine.Item className="flex items-center gap-1.5">
        <Clock3 aria-hidden="true" className="size-3.5 shrink-0" />
        On a schedule
      </MetaLine.Item>
      <MetaLine.Item>Project checkout-api</MetaLine.Item>
      <MetaLine.Item>
        Next run{" "}
        <a className="rounded-xs text-fg-2 focus-visible:shadow-focus-ring" href="#next">
          in 14h
        </a>
      </MetaLine.Item>
      <MetaLine.Item>Updated 2d ago</MetaLine.Item>
    </MetaLine>
  );
}

export const Default: Story = {
  render: () => <Facts />,
};

/** The same facts in narrow columns, and from right to left: a dot stays between two facts. */
export const Wrapped: Story = {
  render: () => (
    <div className="flex flex-col gap-6">
      <div className="w-64">
        <Facts />
      </div>
      <div className="w-40">
        <Facts />
      </div>
      <div className="w-64" dir="rtl">
        <Facts />
      </div>
    </div>
  ),
};
