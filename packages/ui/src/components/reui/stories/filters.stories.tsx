import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { userEvent, within } from "storybook/test";

import {
  AtSign,
  Bot,
  Briefcase,
  Check,
  CircleDot,
  ListFilter,
  ListTree,
  Pin,
  Sparkles,
} from "../../../icons";
import { Button } from "../../button";
import { Eyebrow } from "../../custom/eyebrow";
import {
  Filters,
  FiltersWithSearch,
  type CustomRendererProps,
  type Filter,
  type FilterFieldsConfig,
} from "../filters";

const TOGGLE_FIELDS: FilterFieldsConfig<boolean> = [
  {
    key: "has_work",
    label: "Has work",
    icon: <Briefcase aria-hidden="true" className="size-3" />,
    type: "toggle",
  },
  {
    key: "mentions_me",
    label: "@me",
    icon: <AtSign aria-hidden="true" className="size-3" />,
    type: "toggle",
  },
  {
    key: "pinned",
    label: "Pinned",
    icon: <Pin aria-hidden="true" className="size-3" />,
    type: "toggle",
  },
  {
    key: "unread",
    label: "Unread",
    icon: <CircleDot aria-hidden="true" className="size-3" />,
    type: "toggle",
  },
];

const TRIGGER = (
  <Button size="sm" variant="quiet" aria-label="Add filter">
    <ListFilter aria-hidden="true" className="size-3" />
    Filter
  </Button>
);

function ToggleFiltersDemo({ initial = [] as Filter<boolean>[] }) {
  const [filters, setFilters] = useState<Filter<boolean>[]>(initial);

  return (
    <div className="w-full max-w-2xl rounded-md border border-line p-3">
      <Filters<boolean>
        allowMultiple={false}
        fields={TOGGLE_FIELDS}
        filters={filters}
        onChange={setFilters}
        size="sm"
        trigger={TRIGGER}
      />
    </div>
  );
}

const meta: Meta<typeof ToggleFiltersDemo> = {
  title: "components/reui/Filters",
  component: ToggleFiltersDemo,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Filters with `type: 'toggle'` fields render as one-click boolean chips: no operator dropdown, no value selector. Picking from the +Filter menu adds the chip immediately; the trailing X removes it.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Empty: Story = {
  name: "Toggle — empty",
  render: () => <ToggleFiltersDemo />,
};

export const WithTwoChips: Story = {
  name: "Toggle — two chips",
  render: () => (
    <ToggleFiltersDemo
      initial={[
        { id: "chip-has-work", field: "has_work", operator: "is", values: [true] },
        { id: "chip-unread", field: "unread", operator: "is", values: [true] },
      ]}
    />
  ),
};

export const AllChipsActive: Story = {
  name: "Toggle — all four chips",
  render: () => (
    <ToggleFiltersDemo
      initial={[
        { id: "chip-1", field: "has_work", operator: "is", values: [true] },
        { id: "chip-2", field: "mentions_me", operator: "is", values: [true] },
        { id: "chip-3", field: "pinned", operator: "is", values: [true] },
        { id: "chip-4", field: "unread", operator: "is", values: [true] },
      ]}
    />
  ),
};

function SearchableFiltersDemo() {
  const [filters, setFilters] = useState<Filter<boolean>[]>([]);

  return (
    <div className="w-full max-w-2xl rounded-md border border-line p-3">
      <FiltersWithSearch<boolean>
        allowMultiple={false}
        fields={TOGGLE_FIELDS}
        filters={filters}
        onChange={setFilters}
        size="sm"
        trigger={TRIGGER}
      />
    </div>
  );
}

export const WithMenuSearch: Story = {
  name: "With menu search",
  render: () => <SearchableFiltersDemo />,
};

const AGENT_FIELDS: FilterFieldsConfig<string> = [
  {
    key: "agent",
    label: "Agent",
    icon: <Bot aria-hidden="true" />,
    type: "select",
    options: [
      { value: "codex", label: "codex" },
      { value: "claude", label: "claude" },
    ],
  },
];

function DefaultSizeFiltersDemo() {
  const [filters, setFilters] = useState<Filter<string>[]>([
    { id: "chip-agent", field: "agent", operator: "is", values: ["codex"] },
  ]);

  return (
    <div className="w-full max-w-2xl rounded-md border border-line p-3">
      <Filters<string>
        fields={AGENT_FIELDS}
        filters={filters}
        onChange={setFilters}
        trigger={
          <Button variant="quiet" aria-label="Add filter">
            <ListFilter aria-hidden="true" />
            Filter
          </Button>
        }
      />
    </div>
  );
}

/** Default size: a select chip (label · operator · value · remove) as one 30 px pill. */
export const DefaultSizeSelectChip: Story = {
  name: "Select chip — default size",
  render: () => <DefaultSizeFiltersDemo />,
};

const MODEL_GROUPS = [
  {
    provider: "Claude Code",
    models: [
      { value: "claude/opus", label: "Opus" },
      { value: "claude/sonnet", label: "Sonnet" },
    ],
  },
  {
    provider: "Codex",
    models: [
      { value: "codex/gpt", label: "GPT" },
      { value: "codex/mini", label: "GPT mini" },
    ],
  },
];

/** A grouped multi-select picker: the kind of value list the default option list cannot draw. */
function ModelPicker({ values, onChange }: CustomRendererProps<string>) {
  const toggle = (value: string) =>
    onChange(values.includes(value) ? values.filter(item => item !== value) : [...values, value]);
  return (
    <div className="flex w-56 flex-col gap-2 p-1.5">
      {MODEL_GROUPS.map(group => (
        <div className="flex flex-col gap-0.5" key={group.provider}>
          <Eyebrow className="px-2">{group.provider}</Eyebrow>
          {group.models.map(model => {
            const picked = values.includes(model.value);
            return (
              <Button
                aria-pressed={picked}
                className="justify-between"
                key={model.value}
                onClick={() => toggle(model.value)}
                size="sm"
                type="button"
                variant="quiet"
              >
                {model.label}
                {picked ? <Check aria-hidden="true" className="size-3.5" /> : null}
              </Button>
            );
          })}
        </div>
      ))}
    </div>
  );
}

const PICKER_FIELDS: FilterFieldsConfig<string> = [
  {
    key: "model",
    label: "Model",
    icon: <Sparkles aria-hidden="true" />,
    type: "multiselect",
    options: MODEL_GROUPS.flatMap(group => group.models),
    optionsRenderer: props => <ModelPicker {...props} />,
  },
  {
    key: "type",
    label: "Type",
    icon: <ListTree aria-hidden="true" />,
    type: "select",
    options: [
      { value: "root", label: "Started by you" },
      { value: "child", label: "Child session" },
    ],
  },
];

function PickerFiltersDemo({ initial = [] as Filter<string>[], size = "sm" as "xs" | "sm" }) {
  const [filters, setFilters] = useState<Filter<string>[]>(initial);
  return (
    <div className="w-full max-w-2xl rounded-md border border-line p-3">
      <Filters<string>
        allowMultiple={false}
        fields={PICKER_FIELDS}
        filters={filters}
        onChange={setFilters}
        size={size}
        trigger={TRIGGER}
      />
    </div>
  );
}

const MODEL_CHIP: Filter<string> = {
  id: "chip-model",
  field: "model",
  operator: "is_any_of",
  values: ["claude/opus", "codex/gpt"],
};

/** `optionsRenderer` replaces the option list in the add menu: the field opens a custom picker. */
export const CustomPickerInAddMenu: Story = {
  name: "Custom picker — add menu",
  tags: ["play-fn"],
  render: () => <PickerFiltersDemo />,
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(within(canvasElement).getByRole("button", { name: "Add filter" }));
    await userEvent.hover(await body.findByRole("option", { name: "Model" }));
    await body.findByRole("button", { name: "Opus" });
  },
};

/** The same picker opens from the chip's value, and the chip names the options it picked. */
export const CustomPickerInChip: Story = {
  name: "Custom picker — chip popover",
  tags: ["play-fn"],
  render: () => <PickerFiltersDemo initial={[MODEL_CHIP]} />,
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(within(canvasElement).getByRole("button", { name: "Model value" }));
    await body.findByRole("button", { name: "Opus" });
  },
};

/**
 * `showMenu` and `showChips` split one filter state across two places: a toolbar button that
 * only adds filters, and a chips row elsewhere that only shows and edits them.
 */
function SplitFiltersDemo() {
  const [filters, setFilters] = useState<Filter<string>[]>([MODEL_CHIP]);
  return (
    <div className="flex w-full max-w-sm flex-col gap-2 rounded-md border border-line p-3">
      <div className="flex items-center justify-between">
        <Eyebrow>Sessions</Eyebrow>
        <Filters<string>
          allowMultiple={false}
          fields={PICKER_FIELDS}
          filters={filters}
          onChange={setFilters}
          showChips={false}
          size="sm"
          trigger={
            <Button aria-label="Add filter" size="icon-sm" type="button" variant="quiet">
              <ListFilter aria-hidden="true" />
            </Button>
          }
        />
      </div>
      <Filters<string>
        allowMultiple={false}
        fields={PICKER_FIELDS}
        filters={filters}
        onChange={setFilters}
        showMenu={false}
        size="xs"
      />
    </div>
  );
}

export const SplitMenuAndChips: Story = {
  name: "Split menu and chips",
  render: () => <SplitFiltersDemo />,
};

/** `size="xs"`: compact chips for dense rows, here a custom-picker chip beside a select chip. */
export const ExtraSmallChips: Story = {
  name: "Chips — xs size",
  render: () => (
    <PickerFiltersDemo
      initial={[
        { id: "chip-type", field: "type", operator: "is_not", values: ["child"] },
        MODEL_CHIP,
      ]}
      size="xs"
    />
  ),
};
