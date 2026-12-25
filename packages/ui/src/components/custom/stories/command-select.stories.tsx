import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, within } from "storybook/test";

import { CommandEmpty, CommandItem, CommandList } from "../../command";
import {
  CommandSelect,
  CommandSelectChip,
  CommandSelectChipStrip,
  CommandSelectGroup,
  CommandSelectShell,
  CommandSelectTrigger,
} from "../command-select";

const meta: Meta<typeof CommandSelect> = {
  title: "components/custom/CommandSelect",
  component: CommandSelect,
  parameters: {
    layout: "centered",
  },
  decorators: [
    Story => (
      <div className="w-[360px]">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

const models = ["gpt-5.4", "gpt-5.4-mini", "claude-opus", "claude-sonnet"];

function SingleHarness({ fieldLabel, initial = "" }: { fieldLabel?: string; initial?: string }) {
  const [value, setValue] = useState(initial);
  const [open, setOpen] = useState(false);
  return (
    <CommandSelect open={open} onOpenChange={setOpen}>
      <CommandSelectTrigger
        fieldLabel={fieldLabel}
        label={value || "Select model"}
        selected={value !== ""}
        aria-expanded={open}
      />
      <CommandSelectShell inputPlaceholder="Filter models">
        <CommandList>
          <CommandEmpty>No models</CommandEmpty>
          <CommandSelectGroup heading="Models">
            {models.map(model => (
              <CommandItem
                key={model}
                value={model}
                data-checked={value === model ? "true" : "false"}
                onSelect={() => {
                  setValue(model);
                  setOpen(false);
                }}
              >
                {model}
              </CommandItem>
            ))}
          </CommandSelectGroup>
        </CommandList>
      </CommandSelectShell>
    </CommandSelect>
  );
}

function MultiHarness() {
  const [selected, setSelected] = useState(["gpt-5.4", "claude-opus"]);
  return (
    <CommandSelect>
      <CommandSelectTrigger>
        <CommandSelectChipStrip>
          {selected.map(model => (
            <CommandSelectChip
              key={model}
              onRemove={() => setSelected(current => current.filter(item => item !== model))}
            >
              {model}
            </CommandSelectChip>
          ))}
        </CommandSelectChipStrip>
      </CommandSelectTrigger>
    </CommandSelect>
  );
}

export const SingleSelect: Story = {
  args: {},
  render: () => <SingleHarness />,
};

/** No visible label names the field, so the trigger carries it: the name is "Model claude-opus". */
export const FieldLabel: Story = {
  args: {},
  render: () => <SingleHarness fieldLabel="Model" initial="claude-opus" />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("button", { name: "Model claude-opus" })
    ).toBeInTheDocument();
  },
};

/** The field states match `Select`. `quiet` has no plate, so a disabled one is only dim. */
export const TriggerStates: Story = {
  args: {},
  render: () => (
    <div className="flex flex-col items-start gap-3">
      <CommandSelect>
        <CommandSelectTrigger label="claude-opus" selected />
      </CommandSelect>
      <CommandSelect>
        <CommandSelectTrigger aria-invalid placeholder="Select model" />
      </CommandSelect>
      <CommandSelect>
        <CommandSelectTrigger disabled label="claude-opus" selected />
      </CommandSelect>
      <CommandSelect>
        <CommandSelectTrigger className="w-auto" label="claude-opus" selected variant="quiet" />
      </CommandSelect>
      <CommandSelect>
        <CommandSelectTrigger
          className="w-auto"
          disabled
          label="claude-opus"
          selected
          variant="quiet"
        />
      </CommandSelect>
    </div>
  ),
};

export const MultiSelectChips: Story = {
  args: {},
  render: () => <MultiHarness />,
};
