import type { Meta, StoryObj } from "@storybook/react-vite";
import * as React from "react";
import { expect, userEvent, within } from "storybook/test";

import type { ScheduleValue } from "../../../lib/schedule-picker";
import { SchedulePicker, type SchedulePickerProps } from "../schedule-picker";

const meta: Meta<typeof SchedulePicker> = {
  title: "components/custom/SchedulePicker",
  component: SchedulePicker,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Generic recurring & one-time schedule picker supporting `Repeats` (cron + weekday strip + `TimePicker` + IANA timezone + collapsible raw cron), `Every` (interval value + unit), and `Once` (`DateTimePicker` with presets), with live summary and Next 3 runs preview.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

const ANCHOR_NOW = new Date("2026-12-17T15:00:00Z");

const BASE_SCHEDULE: ScheduleValue = {
  mode: "cron",
  days: ["mon", "tue", "wed", "thu", "fri"],
  time: "08:00",
  cronExpr: "0 8 * * 1-5",
  interval: "30m",
  onceAt: new Date("2026-12-18T12:00:00Z"),
  timezone: "America/Sao_Paulo",
};

function SchedulePickerHarness({
  initial = BASE_SCHEDULE,
  ...props
}: Omit<Partial<SchedulePickerProps>, "value" | "onChange"> & { initial?: ScheduleValue }) {
  const [value, setValue] = React.useState<ScheduleValue>(initial);
  return (
    <div className="w-[560px] max-w-full rounded-lg border border-line bg-card p-4">
      <SchedulePicker now={ANCHOR_NOW} onChange={setValue} value={value} {...props} />
    </div>
  );
}

export const Repeats: Story = {
  render: () => <SchedulePickerHarness />,
};

export const EveryInterval: Story = {
  render: () => (
    <SchedulePickerHarness
      initial={{
        ...BASE_SCHEDULE,
        mode: "every",
        interval: "2h",
      }}
    />
  ),
};

export const Once: Story = {
  render: () => (
    <SchedulePickerHarness
      initial={{
        ...BASE_SCHEDULE,
        mode: "at",
        onceAt: new Date("2026-12-18T12:00:00Z"),
      }}
    />
  ),
};

export const WithExpiration: Story = {
  render: () => (
    <SchedulePickerHarness
      initial={{
        ...BASE_SCHEDULE,
        expiresAt: new Date("2026-12-31T23:59:00Z"),
      }}
      showExpiresAt
    />
  ),
};

export const Disabled: Story = {
  render: () => <SchedulePickerHarness disabled />,
};

export const LightTheme: Story = {
  render: () => (
    <div className="rounded-lg border border-line bg-canvas p-5 text-fg" data-theme="light">
      <SchedulePickerHarness />
    </div>
  ),
};

export const SwitchModesAndEditCron: Story = {
  tags: ["play-fn"],
  render: () => <SchedulePickerHarness testId="story-schedule-picker" />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Edit cron expression" }));
    const cronInput = canvas.getByRole("textbox", { name: "Cron expression" });
    await expect(cronInput).toHaveValue("0 8 * * 1-5");

    await userEvent.click(canvas.getByRole("button", { name: "Every" }));
    await expect(canvas.getByRole("spinbutton", { name: "Interval value" })).toHaveValue(30);

    await userEvent.click(canvas.getByRole("button", { name: "Once" }));
    await expect(canvas.getByRole("button", { name: /Clear date and time/ })).toBeInTheDocument();
  },
};
