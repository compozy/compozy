import type { Meta, StoryObj } from "@storybook/react-vite";
import * as React from "react";
import { expect, screen, userEvent, waitFor, within } from "storybook/test";

import { Field, FieldHeader, FieldLabel } from "../../field";
import { TimePicker, type TimePickerProps } from "../time-picker";

const meta: Meta<typeof TimePicker> = {
  title: "components/custom/TimePicker",
  component: TimePicker,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          'Popover-based 24-hour time selector with scrollable Hour (`00`–`23`) and Minute columns plus `Now` and `Done` footer actions. Replaces native `<input type="time">`.',
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

const STORY_NOW = new Date(2026, 11, 17, 17, 32, 0);

function TimePickerHarness({
  initial = "08:30",
  ...props
}: Omit<Partial<TimePickerProps>, "value" | "onChange"> & { initial?: string }) {
  const [value, setValue] = React.useState(initial);
  return (
    <Field className="w-56">
      <FieldHeader>
        <FieldLabel id="story-time-label">Start time</FieldLabel>
      </FieldHeader>
      <TimePicker
        aria-labelledby="story-time-label"
        getNow={() => STORY_NOW}
        onChange={setValue}
        value={value}
        {...props}
      />
    </Field>
  );
}

export const Default: Story = {
  render: () => <TimePickerHarness />,
};

export const QuarterHourStep: Story = {
  render: () => <TimePickerHarness initial="09:15" minuteStep={15} />,
};

export const OffStepValue: Story = {
  render: () => <TimePickerHarness initial="08:17" minuteStep={5} />,
};

export const Disabled: Story = {
  render: () => <TimePickerHarness disabled initial="14:00" />,
};

export const LightTheme: Story = {
  render: () => (
    <div className="rounded-lg border border-line bg-canvas p-5 text-fg" data-theme="light">
      <TimePickerHarness initial="09:30" />
    </div>
  ),
};

export const PickHourAndMinute: Story = {
  tags: ["play-fn"],
  render: () => <TimePickerHarness initial="08:00" testId="story-time-picker" />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const trigger = canvas.getByTestId("story-time-picker");
    await userEvent.click(trigger);

    const hours = await screen.findByRole("group", { name: "Hour" });
    await userEvent.click(within(hours).getByRole("button", { name: "14" }));

    const minutes = screen.getByRole("group", { name: "Min" });
    await userEvent.click(within(minutes).getByRole("button", { name: "45" }));

    await userEvent.click(screen.getByRole("button", { name: "Done" }));
    await waitFor(() => expect(screen.queryByRole("group", { name: "Hour" })).toBeNull());
    await expect(trigger).toHaveTextContent("14:45");
  },
};
