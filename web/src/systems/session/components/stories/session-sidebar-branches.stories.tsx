import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState, type ComponentProps } from "react";
import { expect, fireEvent, fn, userEvent, waitFor, within } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import { SESSION_SIDEBAR_MIN_WIDTH } from "../../lib/session-sidebar-width";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { SessionSidebar } from "../session-sidebar";
import {
  ACTIVE_CHILD_SESSIONS,
  ARCHIVED_PARITY_SESSIONS,
  ARCHIVED_SHELF_SESSIONS,
  BRANCH_SESSIONS,
  PARITY_SESSIONS,
  SUBAGENT_BRANCH_HANDLERS,
} from "./session-sidebar-branch-fixtures";
import { MIXED_RUNTIMES, sidebarSession, withSubagents } from "./session-sidebar-fixtures";
import { MIXED_RUNTIME_CATALOG } from "./session-sidebar-runtime-fixtures";

const meta: Meta<typeof SessionSidebar> = {
  title: "systems/session/components/SessionSidebar/Branches",
  component: SessionSidebar,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Issue #919: a session row's branch — child sessions and subagents have separate controls that share one expandable list.",
      },
    },
  },
  decorators: [
    (Story, { parameters }) => (
      <CenteredSurface>
        <div className="flex h-[560px] w-full max-w-3xl overflow-hidden rounded-lg border border-line-strong bg-canvas">
          <div className="w-66 shrink-0" style={{ width: parameters.sidebarWidth }}>
            <Story />
          </div>
          <div className="flex-1 border-l border-line" />
        </div>
      </CenteredSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** The rail's branch flags held the way the sidebar store holds them, so stories can switch. */
function BranchingSidebar(args: ComponentProps<typeof SessionSidebar>) {
  const [collapsed, setCollapsed] = useState(args.collapsedThreadIds);
  const [subagents, setSubagents] = useState(args.subagentThreadIds);
  return (
    <SessionSidebar
      {...args}
      collapsedThreadIds={collapsed}
      subagentThreadIds={subagents}
      onThreadBranchChange={(sessionId, segment) => {
        args.onThreadBranchChange(sessionId, segment);
        setCollapsed(ids => [
          ...ids.filter(id => id !== sessionId),
          ...(segment === "children" ? [] : [sessionId]),
        ]);
        setSubagents(ids => [
          ...ids.filter(id => id !== sessionId),
          ...(segment === "subagents" ? [sessionId] : []),
        ]);
      }}
    />
  );
}

/**
 * Issue #919 branch shapes: child sessions only (one indicator and chevron),
 * subagents only (folded: nothing is read), both on separate lines, and many subagents. Click an indicator to unfold its list.
 */
export const BranchIndicators: Story = {
  parameters: { msw: { handlers: SUBAGENT_BRANCH_HANDLERS } },
  render: args => <BranchingSidebar {...args} />,
  args: {
    view: sessionListViewFixture({
      sort: "last_activity",
      setSort: fn(),
      setShelf: fn(),
      ownerOf: () => ({ id: "default", name: "default", archived: false }),
    }),
    open: true,
    disconnected: false,
    subagentThreadIds: [],
    onThreadBranchChange: fn(),
    onSelectSession: fn(),
    onNewSession: fn(),
    sessionActions: {
      pendingAction: null,
      pendingSessionIds: [],
      onArchive: fn(),
      onDelete: fn(),
      onRename: fn(),
      onStop: fn(),
      onUnarchive: fn(),
    },
    sessions: BRANCH_SESSIONS,
    collapsedThreadIds: ["sess-ship"],
    currentSessionId: "sess-docs",
  },
};

/** A parent without subagents keeps its model below the child counts at minimum width. */
export const NarrowChildSessions: Story = {
  ...BranchIndicators,
  tags: ["play-fn"],
  parameters: {
    sidebarWidth: SESSION_SIDEBAR_MIN_WIDTH,
    msw: { handlers: MIXED_RUNTIME_CATALOG },
  },
  args: {
    ...BranchIndicators.args,
    sessions: MIXED_RUNTIMES,
    collapsedThreadIds: ["sess-orch"],
    currentSessionId: "sess-orch",
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByTestId("session-sidebar-thread-toggle-sess-orch")).toBeVisible();
    await expect(await canvas.findByText("Claude Opus 5.5")).toBeVisible();
  },
};

/** A larger subagent count on the next line must not reduce the space for the project. */
export const IndependentBranchWidths: Story = {
  ...BranchIndicators,
  tags: ["play-fn"],
  parameters: { ...BranchIndicators.parameters, sidebarWidth: 260 },
  args: {
    ...BranchIndicators.args,
    view: sessionListViewFixture({
      allProjects: true,
      badgeOf: () => ({ kind: "project", name: "northstar-infrastructure" }),
    }),
    sessions: [
      sidebarSession("docs", "Update the guide", "writer", "running"),
      sidebarSession("intro", "Check the introduction", "writer", "done", "docs"),
      withSubagents(sidebarSession("release", "Prepare release notes", "writer", "running"), 9, 24),
      sidebarSession("review", "Review changes", "writer", "done", "release"),
    ],
    currentSessionId: "release",
    collapsedThreadIds: ["docs", "release"],
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByTestId("session-sidebar-branch-subagents-release")).toBeVisible();
    const plain = canvas.getByTestId("session-row-location-docs");
    const withAgents = canvas.getByTestId("session-row-location-release");
    await expect(plain).toBeVisible();
    await expect(withAgents.clientWidth).toBe(plain.clientWidth);
  },
};

/** Only subagents: the open branch mounts one page, then "Show N more". */
export const SubagentBranchOpen: Story = {
  ...BranchIndicators,
  args: {
    ...BranchIndicators.args,
    collapsedThreadIds: ["sess-ship", "sess-audit"],
    subagentThreadIds: ["sess-audit"],
  },
};

/** 24 subagents: eight rows mount, the rest wait behind "Show 8 more". */
export const ManySubagents: Story = {
  ...BranchIndicators,
  tags: ["play-fn"],
  args: {
    ...BranchIndicators.args,
    collapsedThreadIds: ["sess-ship", "sess-migrate"],
    subagentThreadIds: ["sess-migrate"],
  },
  play: async ({ canvasElement }) => {
    const branch = within(
      await within(canvasElement).findByTestId("session-sidebar-subagents-sess-migrate")
    );
    await waitFor(() => expect(branch.getAllByRole("button", { name: /^Open / })).toHaveLength(8));
    await userEvent.click(branch.getByRole("button", { name: "Show 8 more" }));
    await waitFor(() => expect(branch.getAllByRole("button", { name: /^Open / })).toHaveLength(16));
  },
};

/** The children and subagent controls switch the same branch. */
export const SegmentedSwitch: Story = {
  ...BranchIndicators,
  tags: ["play-fn"],
  args: { ...BranchIndicators.args, collapsedThreadIds: [] },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const subagents = canvas.getByTestId("session-sidebar-branch-subagents-sess-ship");
    await userEvent.click(subagents);
    await expect(subagents).toHaveAttribute("aria-expanded", "true");
    await expect(
      await canvas.findByTestId("session-sidebar-subagents-sess-ship")
    ).toBeInTheDocument();
  },
};

/**
 * Issue #1732: ten child sessions with the working 8th and the waiting 9th past the six-row cap.
 * Active children lead the open list, so neither hides behind "Show more".
 */
export const ActiveChildrenFirst: Story = {
  ...BranchIndicators,
  args: {
    ...BranchIndicators.args,
    sessions: ACTIVE_CHILD_SESSIONS,
    collapsedThreadIds: [],
    currentSessionId: "sess-release",
  },
};

/**
 * Subagent action parity: a parent's open roster with each row kind and state — live, settled
 * and isolated, failed and needing you, provider-native, and archived. Right-click a row for its
 * verbs; ⌘/Ctrl-click delegated rows to select them beside sessions.
 */
export const SubagentRows: Story = {
  ...BranchIndicators,
  args: {
    ...BranchIndicators.args,
    sessions: PARITY_SESSIONS,
    collapsedThreadIds: ["sess-parity"],
    subagentThreadIds: ["sess-parity"],
    currentSessionId: "sess-notes",
    sessionActions: { ...BranchIndicators.args!.sessionActions!, onDeleteMany: fn() },
  },
};

const subagentRow = async (canvasElement: HTMLElement, title: string, parentId = "sess-parity") =>
  within(
    await within(canvasElement).findByTestId(`session-sidebar-subagents-${parentId}`)
  ).findByRole("button", { name: new RegExp(`^Open ${title} · `) });

const SELECTED_SUBAGENTS = [
  "Map webhook retry paths",
  "Review refund edge cases",
  "Trace failed captures",
];

/** Right-clicks a row at its center, so the menu opens beside it as a real pointer would. */
const openRowMenu = async (row: HTMLElement) => {
  const box = row.getBoundingClientRect();
  await fireEvent.contextMenu(row, {
    clientX: box.left + box.width / 2,
    clientY: box.top + box.height / 2,
  });
};

/** ⌘-clicks each titled subagent row, as the rail's toggle gesture. */
const selectSubagents = async (canvasElement: HTMLElement, titles: readonly string[]) => {
  for (const title of titles) {
    await fireEvent.click(await subagentRow(canvasElement, title), { metaKey: true });
  }
};

/** A settled, isolated delegated row's menu: Rename, Copy ▸ with branch and PR, Archive, Delete. */
export const SubagentRowMenu: Story = {
  ...SubagentRows,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    await openRowMenu(await subagentRow(canvasElement, "Review refund edge cases"));
    const body = within(canvasElement.ownerDocument.body);
    await expect(await body.findByRole("menuitem", { name: "Archive subagent" })).toBeVisible();
  },
};

const archivedShelfView = sessionListViewFixture({
  sort: "last_activity",
  shelf: "archive",
  setSort: fn(),
  setShelf: fn(),
  ownerOf: () => ({ id: "default", name: "default", archived: false }),
});

/**
 * The Archived shelf: an archived subagent session of an active parent nests under that parent,
 * and its session menu offers Unarchive, since the parent's subagent list hides it.
 */
export const ArchivedSubagentMenu: Story = {
  ...SubagentRows,
  tags: ["play-fn"],
  args: {
    ...SubagentRows.args,
    view: archivedShelfView,
    sessions: ARCHIVED_SHELF_SESSIONS,
    collapsedThreadIds: [],
    subagentThreadIds: [],
    currentSessionId: "sess-old-notes",
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const row = await canvas.findByTestId("session-sidebar-session-sess-backfill");
    await expect(canvas.getByTestId("session-sidebar-thread-sess-parity")).toContainElement(row);
    await openRowMenu(row);
    const body = within(canvasElement.ownerDocument.body);
    await expect(await body.findByRole("menuitem", { name: "Unarchive session" })).toBeVisible();
  },
};

/**
 * The Archived shelf: an archived parent lists its archived subagents. They cannot unarchive
 * before their parent, so the row offers no Unarchive; Copy, Rename and Delete stay.
 */
export const ArchivedParentSubagentMenu: Story = {
  ...SubagentRows,
  tags: ["play-fn"],
  args: {
    ...SubagentRows.args,
    view: archivedShelfView,
    sessions: ARCHIVED_PARITY_SESSIONS,
    collapsedThreadIds: ["sess-parity-archived"],
    subagentThreadIds: ["sess-parity-archived"],
    currentSessionId: "sess-old-notes",
  },
  play: async ({ canvasElement }) => {
    await openRowMenu(
      await subagentRow(canvasElement, "Backfill audit rows", "sess-parity-archived")
    );
    const body = within(canvasElement.ownerDocument.body);
    await expect(await body.findByRole("menuitem", { name: "Delete subagent" })).toBeVisible();
    await expect(body.getByRole("menuitem", { name: "Rename subagent" })).toBeVisible();
    await expect(body.queryByRole("menuitem", { name: "Unarchive subagent" })).toBeNull();
  },
};

/** A provider-native row follows its parent turn: Copy only. */
export const ProviderNativeMenu: Story = {
  ...SubagentRows,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    await openRowMenu(await subagentRow(canvasElement, "Explore the ledger schema"));
    const body = within(canvasElement.ownerDocument.body);
    await expect(await body.findByRole("menuitem", { name: "Copy" })).toBeVisible();
    await expect(body.queryByRole("menuitem", { name: "Delete subagent" })).toBeNull();
  },
};

/** One selected subagent row: its checkbox takes the status mark's place. */
export const SelectedSubagent: Story = {
  ...SubagentRows,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    await selectSubagents(canvasElement, ["Map webhook retry paths"]);
    await expect(
      within(canvasElement).getByTestId("session-sidebar-selection-count")
    ).toHaveTextContent("1 selected");
  },
};

/** Three subagents and one session in one selection: one count, one set of verbs. */
export const MixedSelection: Story = {
  ...SubagentRows,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    await selectSubagents(canvasElement, SELECTED_SUBAGENTS);
    await fireEvent.click(within(canvasElement).getByTestId("session-sidebar-session-sess-notes"), {
      metaKey: true,
    });
    await expect(
      within(canvasElement).getByTestId("session-sidebar-selection-count")
    ).toHaveTextContent("4 selected");
  },
};

/** Inside a multi-selection, a selected subagent row's menu offers the selection's verbs. */
export const SelectionMenu: Story = {
  ...SubagentRows,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    await selectSubagents(canvasElement, SELECTED_SUBAGENTS);
    await fireEvent.click(within(canvasElement).getByTestId("session-sidebar-session-sess-notes"), {
      metaKey: true,
    });
    await openRowMenu(await subagentRow(canvasElement, "Review refund edge cases"));
    const body = within(canvasElement.ownerDocument.body);
    await expect(await body.findByTestId("session-sidebar-selection-menu-count")).toBeVisible();
  },
};

/** A subagent-only bulk delete confirms once and lists each row. */
export const BulkDeleteSubagents: Story = {
  ...SubagentRows,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    await selectSubagents(canvasElement, SELECTED_SUBAGENTS);
    await fireEvent.click(within(canvasElement).getByTestId("session-sidebar-selection-delete"));
    const body = within(canvasElement.ownerDocument.body);
    await expect(await body.findByRole("dialog", { name: "Delete 3 subagents" })).toBeVisible();
  },
};

/** Rename from a subagent row's menu: the dialog edits the subagent's title. */
export const RenameSubagent: Story = {
  ...SubagentRows,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    await openRowMenu(await subagentRow(canvasElement, "Review refund edge cases"));
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole("menuitem", { name: "Rename subagent" }));
    const name = await body.findByTestId("session-rename-name");
    await userEvent.clear(name);
    await userEvent.type(name, "Review refund and dispute edge cases");
  },
};
