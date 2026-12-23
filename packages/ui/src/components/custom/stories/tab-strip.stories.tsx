import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, userEvent, within } from "storybook/test";

import { File, Globe, Plus } from "../../../icons";
import { Button } from "../../button";
import { StateGlyph } from "../state-glyph";
import {
  TabStrip,
  TabStripGroup,
  TabStripGroupLabel,
  TabStripGroupName,
  TabStripTab,
  type TabStripColor,
} from "../tab-strip";

const meta: Meta<typeof TabStrip> = {
  title: "components/custom/TabStrip",
  component: TabStrip,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Flat tabs in one row for the pages of one window, with tinted groups, close buttons and overflow. The strip has one tab stop: arrows, Home and End move focus, Enter selects, Delete closes, Shift+F10 opens the context menu.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="flex h-12 w-full items-center border border-line bg-canvas px-3">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

interface Tab {
  id: string;
  title: string;
}

interface Group {
  id: string;
  name: string;
  color: TabStripColor;
  tabs: readonly Tab[];
}

const OWN: readonly Tab[] = [
  { id: "checkout", title: "Checkout · Northstar" },
  { id: "shipping", title: "Shipping zones · Northstar" },
];

const GROUPS: readonly Group[] = [
  {
    id: "reviewer",
    name: "Checkout reviewer",
    color: 2,
    tabs: [
      { id: "stripe", title: "Style the Payment Element · Stripe Docs" },
      { id: "confirm", title: "Order confirmed · Northstar" },
    ],
  },
  {
    id: "access",
    name: "Accessibility reviewer",
    color: 3,
    tabs: [
      { id: "contrast", title: "Contrast (Minimum) · WCAG 2.2" },
      { id: "radio", title: "Radio Group Pattern · ARIA APG" },
    ],
  },
];

function StripExample({ folded: initial = [] }: { folded?: readonly string[] }) {
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());
  const [folded, setFolded] = useState<ReadonlySet<string>>(new Set(initial));
  const [active, setActive] = useState("checkout");
  const open = (tabs: readonly Tab[]) => tabs.filter(tab => !closed.has(tab.id));
  const groups = GROUPS.map(group => ({ ...group, tabs: open(group.tabs) })).filter(
    group => group.tabs.length > 0
  );
  const toggle = (id: string) => {
    const next = new Set(folded);
    if (!next.delete(id)) next.add(id);
    setFolded(next);
  };
  const close = (id: string) => setClosed(new Set([...closed, id]));
  const tab = ({ id, title }: Tab) => (
    <TabStripTab
      key={id}
      value={id}
      title={title}
      label={title}
      icon={<Globe aria-hidden="true" className="size-4" />}
      active={active === id}
      onSelect={() => setActive(id)}
      onClose={() => close(id)}
      closeLabel="Close tab"
    />
  );
  const stops = [
    ...open(OWN).map(({ id }) => ({ value: id })),
    ...groups.flatMap(group => [
      { value: group.id, group: folded.has(group.id) ? ("folded" as const) : ("open" as const) },
      ...(folded.has(group.id) ? [] : group.tabs.map(({ id }) => ({ value: id }))),
    ]),
  ];
  return (
    <TabStrip
      label="Pages"
      stops={stops}
      activeStop={active}
      action={
        <Button variant="quiet" size="icon-sm" aria-label="New tab">
          <Plus aria-hidden="true" />
        </Button>
      }
    >
      {open(OWN).map(tab)}
      {groups.map(group => (
        <TabStripGroup
          key={group.id}
          label={`${group.name}, ${group.tabs.length} tabs`}
          color={group.color}
        >
          <TabStripGroupName
            value={group.id}
            name={group.name}
            label={`${group.name}, ${group.tabs.length} tabs`}
            folded={folded.has(group.id)}
            count={group.tabs.length}
            mark={<StateGlyph aria-hidden="true" size="sm" state="running" />}
            onToggle={() => toggle(group.id)}
          />
          {folded.has(group.id) ? null : group.tabs.map(tab)}
        </TabStripGroup>
      ))}
    </TabStrip>
  );
}

/** Two groups after the ungrouped tabs. Only the active tab has a surface. */
export const Groups: Story = {
  render: () => <StripExample />,
  play: async ({ canvasElement }) => {
    const strip = within(canvasElement);
    await userEvent.click(strip.getByRole("tab", { name: /Shipping zones/ }));
    await userEvent.keyboard("{ArrowRight}");
    await expect(strip.getByRole("button", { name: "Checkout reviewer, 2 tabs" })).toHaveFocus();
  },
};

/** A folded group keeps its count and the strongest state of its tabs. */
export const FoldedGroup: Story = {
  render: () => <StripExample folded={["reviewer"]} />,
};

/** At the minimum tab width the strip scrolls and fades at each edge that hides tabs. */
export const Overflow: Story = {
  render: () => (
    <div className="h-full w-96">
      <StripExample />
    </div>
  ),
};

const DOCUMENTS = [
  { id: "reader", title: "reader.go" },
  { id: "hooks", title: "index.ts", detail: "hooks" },
  { id: "lib", title: "index.ts", detail: "lib", preview: true },
  { id: "gone", title: "status.go", missing: true },
] as const;

/** Documents: a preview in italics, a deleted one struck through, and the detail of equal titles. */
export const Documents: Story = {
  render: () => (
    <TabStrip
      label="Open files"
      stops={DOCUMENTS.map(({ id }) => ({ value: id }))}
      activeStop="lib"
    >
      {DOCUMENTS.map(({ id, ...document }) => (
        <TabStripTab
          key={id}
          value={id}
          label={document.title}
          icon={<File aria-hidden="true" className="size-3.5" />}
          active={id === "lib"}
          onSelect={() => {}}
          onClose={() => {}}
          closeLabel="Close tab"
          {...document}
        />
      ))}
    </TabStrip>
  ),
};

export const DocumentsLight: Story = { ...Documents, globals: { theme: "light" } };

/** A list shows the name of a group on the same tint as the strip. */
export const GroupLabels: Story = {
  render: () => (
    <div className="flex gap-2 text-meta font-medium">
      {([1, 2, 3, 4, 5, 6, 7, 8] as const).map(color => (
        <TabStripGroupLabel key={color} color={color}>
          Group {color}
        </TabStripGroupLabel>
      ))}
    </div>
  ),
};
