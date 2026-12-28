import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { expect, fn, within } from "storybook/test";

import { compozyApiMock } from "@/storybook/openapi-msw";
import { workspaceBadgeIdentity } from "@/systems/workspace";

import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { workspaceFolderFixture } from "../../mocks/workspace-layout-handlers";
import type { SessionPayload } from "../../types";
import { SessionSidebar } from "../session-sidebar";
import { sidebarSession } from "./session-sidebar-fixtures";
import sidebarMeta, { ProvenanceThreads } from "./session-sidebar.stories";

const meta: Meta<typeof SessionSidebar> = {
  ...sidebarMeta,
  title: "systems/session/components/SessionSidebar/Pinned",
};

export default meta;
type Story = StoryObj<typeof meta>;

const PROJECT = "ws_northstar_payments_platform";
const OTHER = "ws_launch_notes";
const NAMES = new Map([
  [PROJECT, "northstar-payments-platform"],
  [OTHER, "launch-notes"],
]);
const TIME = "2026-11-18T09:00:00Z";

const pin = (
  id: string,
  name: string,
  workspaceId: string,
  folderId: string | undefined,
  position: number
): SessionPayload => ({
  ...sidebarSession(id, name, "claude", "idle"),
  workspace_id: workspaceId,
  folder_id: folderId,
  pinned_at: `2026-11-18T0${position}:00:00Z`,
});

/** Long names on purpose: the project folder and session folder give way before the project. */
const PINS = [
  pin("pin-deep", "Rehearse the cutover", PROJECT, "sf-queue", 3),
  pin("pin-root", "Plan the launch announcement", OTHER, undefined, 2),
];

const LOCATION_HANDLERS = [
  compozyApiMock.get("/api/workspaces/{workspace_id}/session-folders", ({ params }) =>
    HttpResponse.json({
      folders:
        String(params.workspace_id) === PROJECT
          ? [
              {
                id: "sf-queue",
                name: "Queue cutover and settlement reconciliation",
                position: 0,
                profile_id: "default",
                session_count: 1,
                workspace_id: PROJECT,
                created_at: TIME,
                updated_at: TIME,
              },
            ]
          : [],
    })
  ),
  compozyApiMock.get("/api/workspace-folders", () =>
    HttpResponse.json({
      folders: [workspaceFolderFixture("wf-clients", "Client engagements and partner programs")],
      placements: [{ workspace_id: PROJECT, folder_id: "wf-clients", position: 0 }],
    })
  ),
];

/**
 * All projects with two pins: each Pinned row names where it lives on its own line, project
 * folder › project › session folder, and drops what does not apply. In the narrow rail the project
 * folder and the session folder elide first and the project stays readable; the row's tooltip
 * carries the full path. The rows below Pinned keep their usual lines.
 */
export const PinnedLocation: Story = {
  tags: ["play-fn"],
  parameters: { msw: { handlers: LOCATION_HANDLERS } },
  args: {
    ...ProvenanceThreads.args,
    view: sessionListViewFixture({
      ...ProvenanceThreads.args!.view!,
      allProjects: true,
      pinned: { sessions: PINS, loading: false, failed: false, more: false, retry: fn() },
    }),
  },
  render: function PinnedSidebar(args) {
    const locale = useLocale();
    const view = sessionListViewFixture({
      ...args.view,
      badgeOf: session => workspaceBadgeIdentity(session.workspace_id, NAMES, locale),
    });
    return <SessionSidebar {...args} view={view} />;
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const line = await canvas.findByTestId("session-row-location-pin-deep");
    await expect(
      await within(line).findByText(/Queue cutover and settlement reconciliation/)
    ).toBeInTheDocument();
    await expect(canvas.getByTestId("session-row-location-pin-root")).toHaveTextContent(
      "launch-notes"
    );
  },
};

/** The Pinned shelf: the pins alone, with their location lines, and the toggle pressed. */
export const PinnedShelf: Story = {
  parameters: { msw: { handlers: LOCATION_HANDLERS } },
  args: {
    ...PinnedLocation.args,
    view: sessionListViewFixture({ ...PinnedLocation.args!.view!, shelf: "pinned" }),
  },
};

/** An empty Pinned shelf says how to pin. */
export const PinnedShelfEmpty: Story = {
  args: {
    ...ProvenanceThreads.args,
    view: sessionListViewFixture({
      ...ProvenanceThreads.args!.view!,
      shelf: "pinned",
      pinned: { sessions: [], loading: false, failed: false, more: false, retry: fn() },
    }),
  },
};

export const NeedsYouAndPinned: Story = {
  parameters: {
    msw: {
      handlers: [
        ...LOCATION_HANDLERS,
        compozyApiMock.post("/api/sessions/mark-seen", () =>
          HttpResponse.json({
            marked: 120,
            matched: 120,
            acknowledged: 1,
            unchanged: 0,
            skipped: 0,
            skip_counts: {},
            failures: [],
            dry_run: false,
          })
        ),
      ],
    },
  },
  args: {
    ...ProvenanceThreads.args,
    sessionActions: {
      ...ProvenanceThreads.args!.sessionActions!,
      onMarkSeen: fn(),
      onMarkSeenMany: fn(),
    },
    view: sessionListViewFixture({
      sort: "last_activity",
      focusedWorkspaceId: PROJECT,
      pinned: { sessions: PINS, loading: false, more: false, failed: false, retry: fn() },
      needsYou: {
        sessions: [{ ...PINS[0]!, board_column: "needs_you", attention_acknowledgeable: true }],
        loading: false,
        more: true,
        total: 120,
      },
    }),
  },
};
