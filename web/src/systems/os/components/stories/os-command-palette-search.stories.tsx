import type { Meta, StoryObj } from "@storybook/react-vite";
import { userEvent, within } from "storybook/test";

import { sessionFixtures } from "@/systems/session/mocks";
import { worktreeListingFixture } from "@/systems/workspace/mocks";
import { storyDefaultWorkspaceId } from "@/storybook/fintech-scenario";

import { OsCommandPalette } from "../os-command-palette";
import {
  OPEN_ARGS,
  PALETTE_SESSIONS,
  paletteHandlers,
  paletteViewLoader,
  renderPalette,
  resetPaletteScope,
  setPaletteQuery,
  type SessionFixture,
} from "./_palette-fixture";

const DAY_MS = 24 * 60 * 60_000;
const daysAgo = (days: number) => new Date(Date.now() - days * DAY_MS).toISOString();

/** One title on the active list, one in Later and one archived, in two projects. */
const SEARCH_SESSIONS: SessionFixture[] = [
  {
    ...PALETTE_SESSIONS[0]!,
    id: "session:search-later",
    name: "Raise the gateway timeout for live sockets",
    badge: "idle",
    updated_at: daysAgo(2),
    later: {
      parked_at: daysAgo(2),
      reason: "Wait for the staging window",
      return_at: daysAgo(-2),
      pending_messages: 0,
    },
  },
  {
    ...PALETTE_SESSIONS[0]!,
    id: "session:search-running",
    name: "Gateway timeout in the live socket",
    badge: "running",
    updated_at: daysAgo(6),
  },
  {
    ...sessionFixtures.find(session => session.workspace_id !== storyDefaultWorkspaceId)!,
    id: "session:search-archived",
    name: "Runbook: gateway timeouts and retries",
    badge: "stopped",
    updated_at: daysAgo(9),
    archived_at: daysAgo(8),
  },
];

const meta: Meta<typeof OsCommandPalette> = {
  title: "systems/os/components/OsCommandPaletteSearch",
  component: OsCommandPalette,
  parameters: { layout: "fullscreen" },
  loaders: [resetPaletteScope],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** A title search in one project: Later says so, and the last row sends the text to every project. */
export const TitleSearchOneProject: Story = {
  args: OPEN_ARGS,
  parameters: paletteHandlers(SEARCH_SESSIONS, worktreeListingFixture),
  loaders: [paletteViewLoader([])],
  tags: ["play-fn"],
  render: renderPalette,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await setPaletteQuery(canvas, "gateway timeout");
    await canvas.findByTestId("os-palette-session-session:search-later");
    await canvas.findByTestId("os-palette-search-all-projects");
  },
};

/** The same text after "Search all projects": each result names its project. */
export const TitleSearchAllProjects: Story = {
  ...TitleSearchOneProject,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await setPaletteQuery(canvas, "gateway timeout");
    await userEvent.click(await canvas.findByTestId("os-palette-search-all-projects"));
    await canvas.findByTestId("os-palette-session-session:search-archived");
  },
};

/** No session has the words in this project, and the wider search is one key away. */
export const TitleSearchNoMatch: Story = {
  ...TitleSearchOneProject,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await setPaletteQuery(canvas, "kubernetes");
    await canvas.findByText("No sessions match “kubernetes”");
    await canvas.findByTestId("os-palette-search-all-projects");
  },
};
