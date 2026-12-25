import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import { LayoutDashboard, ListChecks, PanelLeft, Pause, Play, X } from "../../../icons";
import { Button } from "../../button";
import { ListingToolbar } from "../listing-toolbar";
import { RouteNav } from "../route-nav";
import { Topbar, TopbarOverflowIcon, TopbarSlotProvider } from "../topbar";
import { TopbarAction } from "../topbar-action";
import { useTopbarSlot } from "../hooks/use-topbar-slot";

const meta: Meta<typeof Topbar> = {
  title: "components/custom/Topbar",
  component: Topbar,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Unified window head (48px): identity well + title (or window-local drill-in trail) · optional peer RouteNav after identity · status + ≤2 actions · hairline · window controls. Routes publish identity/nav/tools via `useTopbarSlot`.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-full border border-line bg-background">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/**
 * T1 · Root identity — quiet glyph + title.
 */
export const RootIdentity: Story = {
  args: {},
  render: () => (
    <TopbarSlotProvider>
      <Topbar glyph={<LayoutDashboard />} title="Dashboard" />
    </TopbarSlotProvider>
  ),
};

/**
 * T1b · Leading host context — a window that belongs to a project shows it
 * before the identity; the context shrinks before the title does.
 */
export const LeadingContext: Story = {
  args: {},
  render: () => (
    <TopbarSlotProvider>
      <Topbar
        leading={<span className="text-body text-muted-foreground">checkout-api</span>}
        glyph={<LayoutDashboard />}
        title="Dashboard"
      />
    </TopbarSlotProvider>
  ),
};

function StartControlSetup() {
  useTopbarSlot({
    start: (
      <Button aria-label="Close sessions sidebar" aria-pressed size="icon-sm" variant="quiet">
        <PanelLeft aria-hidden="true" className="size-4" />
      </Button>
    ),
    status: <span className="text-xs text-subtle">Always-on</span>,
    actions: (
      <Button aria-label="Agent actions" size="icon-sm" variant="quiet">
        <TopbarOverflowIcon className="size-4" />
      </Button>
    ),
    actionsDivider: false,
  });
  return null;
}

/**
 * T1c · Start control — a window-level panel toggle leads the head, before the host context;
 * actions that read as one group with the status drop the hairline between them.
 */
export const StartControl: Story = {
  args: {},
  render: () => (
    <TopbarSlotProvider>
      <StartControlSetup />
      <Topbar
        leading={<span className="text-body text-muted-foreground">checkout-api</span>}
        title="Release agent"
      />
    </TopbarSlotProvider>
  ),
};

function DetailActionsSetup() {
  useTopbarSlot({
    onBack: () => undefined,
    crumbs: [{ id: "loops", label: "Loops", onSelect: () => undefined }],
    crumb: "implement-tasks",
    count: 6,
    actions: (
      <div className="flex items-center gap-2">
        <Button size="sm" variant="ghost">
          Edit
        </Button>
        <TopbarAction icon={<Play aria-hidden="true" />} label="Run loop" />
      </div>
    ),
    overflow: (
      <Button aria-label="More actions" size="sm" variant="ghost">
        <TopbarOverflowIcon className="size-3" />
      </Button>
    ),
  });
  return null;
}

/**
 * T2 · Drill-in — back + parent crumbs + leaf + trailing actions.
 */
export const DrillInActions: Story = {
  args: {},
  render: () => (
    <TopbarSlotProvider>
      <DetailActionsSetup />
      <Topbar title="Loops" />
    </TopbarSlotProvider>
  ),
};

function FullCompositionSetup() {
  useTopbarSlot({
    glyph: <ListChecks />,
    count: 12,
    actions: <Button size="sm">New task</Button>,
    // Route views lead the strip (ADR-007/D3): views · filters · spacer · display-mode.
    toolbar: (
      <>
        <RouteNav aria-label="Tasks views">
          <RouteNav.Link aria-current="page" href="#list">
            List
          </RouteNav.Link>
          <RouteNav.Link href="#kanban">Kanban</RouteNav.Link>
          <RouteNav.Link href="#inbox">
            Inbox <RouteNav.Count>2</RouteNav.Count>
          </RouteNav.Link>
        </RouteNav>
        <ListingToolbar className="w-full">
          <ListingToolbar.Leading>
            <span className="text-xs text-subtle">filters</span>
          </ListingToolbar.Leading>
          <ListingToolbar.Trailing>
            <span className="text-xs text-subtle">Rows | Cards</span>
          </ListingToolbar.Trailing>
        </ListingToolbar>
      </>
    ),
  });
  return null;
}

/**
 * T3 · Catalog root — two-element head; views lead the frame strip (D3).
 */
export const CatalogWithTools: Story = {
  args: {},
  render: () => (
    <TopbarSlotProvider>
      <FullCompositionSetup />
      <Topbar title="Tasks" />
      <div
        data-slot="os-window-toolbar"
        className="flex min-h-[38px] items-center border-b border-line px-3 text-xs text-subtle"
      >
        filters · Rows | Cards
      </div>
    </TopbarSlotProvider>
  ),
};

function TasksDrillInSetup() {
  useTopbarSlot({
    onBack: () => undefined,
    crumbs: [
      { id: "tasks", label: "Tasks", onSelect: () => undefined },
      { id: "task", label: "Refresh marketplace index", onSelect: () => undefined },
    ],
    crumb: "Run #128",
    status: <span className="text-xs text-subtle">running</span>,
    actions: (
      <Button size="sm" variant="ghost">
        Cancel
      </Button>
    ),
  });
  return null;
}

/**
 * T4 · Tasks two-level drill-in (list → detail → run).
 */
export const TasksDrillIn: Story = {
  args: {},
  render: () => (
    <TopbarSlotProvider>
      <TasksDrillInSetup />
      <Topbar title="Tasks" />
    </TopbarSlotProvider>
  ),
};

function NarrowRunSetup() {
  useTopbarSlot({
    onBack: () => undefined,
    crumbs: [
      { id: "loops", label: "Loops", onSelect: () => undefined },
      { id: "runs", label: "Runs", onSelect: () => undefined },
      { id: "loop", label: "implement-tasks", onSelect: () => undefined },
    ],
    crumb: "Run from 5m ago",
    actions: (
      <div className="flex items-center gap-2">
        <TopbarAction icon={<Pause aria-hidden="true" />} label="Pause" variant="outline" />
        <TopbarAction icon={<X aria-hidden="true" />} label="Cancel run" variant="outline" />
      </div>
    ),
    overflow: (
      <Button aria-label="More actions" size="icon-sm" variant="quiet">
        <TopbarOverflowIcon className="size-4" />
      </Button>
    ),
  });
  return null;
}

/**
 * T4b · Phone width — Back stands for the parents and each action folds to its icon, so the page
 * name keeps its width.
 */
export const NarrowWindow: Story = {
  args: {},
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const title = canvas.getByRole("heading", { level: 1, name: "Run from 5m ago" });
    const name = within(title).getByRole("button");
    await expect(name.scrollWidth).toBeLessThanOrEqual(name.clientWidth);
    await expect(canvas.queryByRole("button", { name: "Loops" })).toBeNull();
    await expect(canvas.getByRole("button", { name: "Back one level" })).toBeVisible();
    const pause = canvas.getByRole("button", { name: "Pause" });
    await expect(pause.getBoundingClientRect().width).toBe(pause.getBoundingClientRect().height);
    canvasElement.dataset.narrowChecks = "passed";
  },
  render: () => (
    <div className="w-[390px]">
      <TopbarSlotProvider>
        <NarrowRunSetup />
        <Topbar title="Loops" />
      </TopbarSlotProvider>
    </div>
  ),
};

function MarketplaceDrillInSetup() {
  useTopbarSlot({
    onBack: () => undefined,
    crumbs: [{ id: "marketplace", label: "Marketplace", onSelect: () => undefined }],
    crumb: "Claude Code",
    status: <span className="text-xs text-subtle">Not installed</span>,
    actions: <Button size="sm">Install</Button>,
  });
  return null;
}

/**
 * T5 · Marketplace in-place entry under Marketplace / entry.
 */
export const MarketplaceDrillIn: Story = {
  args: {},
  render: () => (
    <TopbarSlotProvider>
      <MarketplaceDrillInSetup />
      <Topbar title="Marketplace" />
    </TopbarSlotProvider>
  ),
};

function SessionDocumentSetup() {
  useTopbarSlot({
    glyph: <span className="size-[7px] rounded-full bg-success" />,
    glyphPresentation: "state",
    status: <span className="text-xs text-subtle">2m 14s</span>,
    actions: <span className="text-xs text-subtle">claude-opus · Claude Code</span>,
  });
  return null;
}

/**
 * T6 · Document/session self-title — state mark replaces glyph; no crumbs.
 */
export const SessionDocument: Story = {
  args: {},
  render: () => (
    <TopbarSlotProvider>
      <SessionDocumentSetup />
      <Topbar title="Prune stale sessions" />
    </TopbarSlotProvider>
  ),
};

/** Long session/window names stay readable at wide widths and expose the full label through keyboard/pointer disclosure. */
const longTitle = "Inspect session summary layout — ação 👩🏽‍💻 ".repeat(40);

export const LongTitle: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const heading = within(canvasElement).getByRole("heading", { level: 1 });
    await expect(heading.getBoundingClientRect().width).toBeLessThanOrEqual(320);
    const trigger = within(heading).getByRole("button");
    trigger.focus();
    await userEvent.keyboard("{Enter}");
    const detail = await within(canvasElement.ownerDocument.body).findByRole("dialog", {
      name: "Full title",
    });
    await expect(heading).toHaveAccessibleName(longTitle.trim());
    await expect(trigger).toHaveAccessibleName(`Show full title: ${longTitle.trim()}`);
    await expect(detail.textContent).toBe(longTitle);
    await expect(detail.getBoundingClientRect().height).toBeLessThanOrEqual(256);
    await expect(detail.scrollHeight).toBeGreaterThan(detail.clientHeight);
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
    canvasElement.dataset.titleChecks = "passed";
  },
  render: () => (
    <TopbarSlotProvider>
      <Topbar title={longTitle} />
    </TopbarSlotProvider>
  ),
};
