import type { Meta, StoryObj } from "@storybook/react-vite";
import * as React from "react";
import { expect, userEvent, within } from "storybook/test";

import type { Weekday } from "../../../lib/active-days";
import { ActiveDaysPicker, type ActiveDaysPickerProps } from "../active-days-picker";
import { HelpTip } from "../help-tip";

const meta: Meta<typeof ActiveDaysPicker> = {
  title: "components/custom/ActiveDaysPicker",
  component: ActiveDaysPicker,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Tactile 7-day weekday selector (`Mon`–`Sun`) using canonical lowercase weekday tokens, 1-click presets (`Every day`, `Weekdays`, `Weekends`), live summary, and configurable `minSelected` guard.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

function ActiveDaysHarness({
  initial = ["mon", "tue", "wed", "thu", "fri"] as Weekday[],
  ...props
}: Omit<Partial<ActiveDaysPickerProps>, "value" | "onChange"> & { initial?: Weekday[] }) {
  const [days, setDays] = React.useState<Weekday[]>(initial);
  return (
    <div className="w-96 rounded-lg border border-line bg-card p-4">
      <ActiveDaysPicker
        headerAccessory={
          <HelpTip label="About active days">
            Recurring runs execute only on selected days of the week.
          </HelpTip>
        }
        label="Days"
        onChange={setDays}
        value={days}
        {...props}
      />
    </div>
  );
}

export const WeekdaysDefault: Story = {
  render: () => <ActiveDaysHarness />,
};

export const CustomDays: Story = {
  render: () => <ActiveDaysHarness initial={["tue", "wed"]} />,
};

export const Weekends: Story = {
  render: () => <ActiveDaysHarness initial={["sat", "sun"]} />,
};

export const Disabled: Story = {
  render: () => <ActiveDaysHarness disabled initial={["mon", "wed", "fri"]} />,
};

export const LightTheme: Story = {
  render: () => (
    <div className="rounded-lg border border-line bg-canvas p-5 text-fg" data-theme="light">
      <ActiveDaysHarness initial={["mon", "wed", "fri"]} />
    </div>
  ),
};

export const LastDayGuard: Story = {
  tags: ["play-fn"],
  render: () => (
    <ActiveDaysHarness
      initial={["wed"]}
      lastDayHint="Turn check-ins off above to pause all days."
    />
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const wednesday = canvas.getByRole("button", { name: "Wednesday" });
    await expect(wednesday).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(wednesday);
    await expect(wednesday).toHaveAttribute("aria-pressed", "true");
    await expect(canvas.getByRole("status")).toHaveTextContent(
      "Turn check-ins off above to pause all days."
    );
  },
};
