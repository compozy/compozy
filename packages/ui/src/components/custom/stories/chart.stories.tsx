import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { Chart } from "../chart/chart";

const DAYS = Array.from({ length: 30 }, (_, index) => `Jun ${index + 1}`);
const wave = (base: number, swing: number, phase = 0) =>
  DAYS.map((_, index) =>
    Math.round(base + swing * Math.sin(index / 3 + phase) + index * (base / 40))
  );

const meta: Meta<typeof Chart> = {
  title: "components/custom/Chart",
  component: Chart,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Plain-SVG chart: line, area, bar, stacked, sparkline, and heatmap. Ink from tokens.css §viz, dashed previous period, `null` gaps, limit line, hover guide with a value tooltip, direct end labels, and no first-render animation.",
      },
    },
  },
  render: args => (
    <div className="w-[560px] max-w-full rounded-lg bg-card p-4 shadow-card">
      <Chart {...args} />
    </div>
  ),
};

export default meta;
type Story = StoryObj<typeof meta>;

export const LineWithPreviousAndLimit: Story = {
  args: {
    kind: "line",
    ariaLabel: "Visits per day",
    labels: DAYS,
    format: "compact",
    limit: { value: 1500, label: "Capacity" },
    series: [
      {
        label: "Visits",
        values: wave(1000, 180).map((v, i) => (i === 9 ? null : v)),
        previous: wave(900, 120, 1),
      },
    ],
  },
};

export const AreaTwoSeries: Story = {
  args: {
    kind: "area",
    ariaLabel: "Signups and trials",
    labels: DAYS,
    series: [
      { label: "Signups", values: wave(40, 8) },
      { label: "Trials", values: wave(24, 5, 2) },
    ],
  },
};

export const BarWithLimit: Story = {
  args: {
    kind: "bar",
    ariaLabel: "Spend per weekday",
    labels: ["Mon", "Tue", "Wed", "Thu", "Fri"],
    format: "currency:USD",
    limit: { value: 600, label: "Daily cap" },
    series: [{ label: "Spend", values: [420, 510, 380, 640, 590] }],
  },
};

/** In a narrow card, a long limit name takes two lines in the gutter beside the newest bar. */
export const LongLimitName: Story = {
  tags: ["play-fn"],
  render: args => (
    <div className="w-80 rounded-lg bg-card p-4 shadow-card">
      <Chart {...args} />
    </div>
  ),
  args: {
    ...BarWithLimit.args,
    limit: { value: 600, label: "Daily cap of the team" },
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const plot = canvas.getByRole("group", { name: /Spend per weekday/ }).getBoundingClientRect();
    const name = canvas.getByText("Daily cap of the team").getBoundingClientRect();
    const chart = canvasElement.querySelector('[data-slot="chart"]')!.getBoundingClientRect();
    await expect(name.left).toBeGreaterThanOrEqual(plot.right);
    await expect(name.right).toBeLessThanOrEqual(chart.right + 0.5);
    await expect(name.height).toBeLessThan(29);
  },
};

export const Stacked: Story = {
  tags: ["play-fn"],
  args: {
    kind: "stacked",
    ariaLabel: "Run outcomes per day",
    labels: DAYS.slice(0, 14),
    series: [
      { label: "Completed", values: wave(8, 3).slice(0, 14), color: "var(--color-success)" },
      { label: "Canceled", values: wave(2, 1, 1).slice(0, 14), color: "var(--color-viz-other)" },
      { label: "Failed", values: wave(1, 1, 2).slice(0, 14), color: "var(--color-destructive)" },
    ],
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const failed = canvas.getByRole("button", { name: "Failed" });
    await userEvent.click(failed);
    await expect(failed).toHaveAttribute("aria-pressed", "false");
  },
};

export const LongSeries: Story = {
  args: {
    kind: "stacked",
    ariaLabel: "Requests by worker",
    labels: ["Monday", "Tuesday", "Wednesday", "Thursday"],
    series: [
      { label: "integration-worker-europe-west-production-003", values: [25, 17, 33, 8] },
      { label: "Preview", values: [4, 6, 7, 2] },
    ],
  },
};

export const LongHeatmap: Story = {
  args: { ...LongSeries.args, kind: "heatmap" },
};

export const Sparkline: Story = {
  args: {
    kind: "sparkline",
    ariaLabel: "Weekly revenue",
    labels: DAYS.slice(0, 8),
    series: [{ label: "Revenue", values: [31, 34, 33, 38, 41, 40, 44, 48] }],
  },
  render: args => (
    <div className="w-[160px] rounded-lg bg-card p-3 shadow-card">
      <Chart {...args} />
    </div>
  ),
};

export const Heatmap: Story = {
  args: {
    kind: "heatmap",
    ariaLabel: "Tool calls per day",
    labels: DAYS.slice(0, 14),
    series: [
      { label: "Bash", values: wave(5, 4).slice(0, 14) },
      { label: "Edit", values: wave(8, 3, 1).slice(0, 14) },
      { label: "Search", values: wave(2, 2, 2).slice(0, 14) },
    ],
  },
};

/** `height="fill"` grows with a flex parent, as on the Home usage and outcomes cards. */
export const FillHeight: Story = {
  args: {
    kind: "area",
    ariaLabel: "Tokens per day",
    height: "fill",
    labels: DAYS,
    series: [{ label: "Tokens", values: wave(120000, 40000) }],
    axisFormat: "compact",
    className: "min-h-[100px] flex-1",
  },
  render: args => (
    <div className="flex h-[260px] w-[560px] max-w-full flex-col gap-3 rounded-lg bg-card p-4 shadow-card">
      <span className="text-small-body text-subtle">Tokens · 30 days</span>
      <Chart {...args} />
    </div>
  ),
};

export const Empty: Story = {
  args: {
    kind: "line",
    ariaLabel: "Visits per day",
    labels: DAYS.slice(0, 7),
    series: [{ label: "Visits", values: DAYS.slice(0, 7).map(() => null) }],
  },
};
