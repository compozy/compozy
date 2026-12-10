import type { Meta, StoryObj } from "@storybook/react-vite";

import { Chart } from "../chart";

const meta: Meta<typeof Chart> = {
  title: "components/Chart",
  component: Chart,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Generic bar or line chart for declarative surfaces: inline SVG, shared scale across series, no chart dependency. Series values are validated by the owner before render.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Bars: Story = {
  render: () => (
    <div className="max-w-md">
      <Chart
        categories={["Mon", "Tue", "Wed", "Thu"]}
        kind="bar"
        series={[
          { name: "Requests", values: [12, 18, 9, 22] },
          { name: "Errors", values: [1, 2, 0, 3] },
        ]}
        valueLabel="Requests per day"
      />
    </div>
  ),
};

export const Lines: Story = {
  render: () => (
    <div className="max-w-md">
      <Chart
        kind="line"
        series={[{ name: "Load", values: [0.2, 0.55, 0.42, 0.8, 0.61] }]}
        valueLabel="Average load"
      />
    </div>
  ),
};
