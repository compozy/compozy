import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, userEvent, within } from "storybook/test";

import { Button } from "../../button";
import { NumberTicker } from "../number-ticker";

const CURRENCY = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });

function formatCurrency(value: number): string {
  return CURRENCY.format(value);
}

const meta: Meta<typeof NumberTicker> = {
  title: "components/custom/NumberTicker",
  component: NumberTicker,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Odometer number. It shows the current value at once, then rolls digits on change. Separators and symbols stay still. Reduced motion snaps without a roll. Screen readers read the formatted text.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="bg-background p-4 text-item-title text-fg-strong">
        <Story />
      </div>
    ),
  ],
  args: { value: 12_480 },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Count: Story = {};

export const Currency: Story = {
  args: { value: 13.8, format: formatCurrency },
};

export const NotANumber: Story = {
  args: { value: Number.NaN },
};

export const Rolling: Story = {
  tags: ["play-fn"],
  render: args => {
    const [value, setValue] = useState(args.value);
    return (
      <div className="flex items-center gap-3">
        <NumberTicker {...args} value={value} />
        <Button onClick={() => setValue(prev => prev + 137)} size="xs" type="button">
          Add 137
        </Button>
        <Button onClick={() => setValue(prev => prev * 10)} size="xs" type="button">
          Times 10
        </Button>
      </div>
    );
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Add 137" }));
    await expect(canvas.getByText("12,617")).toBeInTheDocument();
  },
};
