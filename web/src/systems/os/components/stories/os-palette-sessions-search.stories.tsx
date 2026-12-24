import type { Meta, StoryObj } from "@storybook/react-vite";
import { userEvent, waitFor, within } from "storybook/test";

import { enableAllProjects } from "@/systems/workspace";

import type { PaletteViewSearch } from "../../lib/palette-view-stack";
import { OsCommandPalette } from "../os-command-palette";
import {
  OPEN_ARGS,
  paletteSearchHandlers,
  paletteViewLoader,
  renderPalette,
  resetPaletteScope,
} from "./_palette-fixture";

/** Opens the Sessions view over every project, on a search or with an empty field. */
function openView(search?: PaletteViewSearch) {
  const load = paletteViewLoader([
    search === undefined ? { viewId: "sessions" } : { viewId: "sessions", search },
  ]);
  return async () => {
    enableAllProjects();
    return load();
  };
}

/**
 * Every result of a session search, in a frame that keeps its size while the operator types. The
 * root opens it from "Show all results in Sessions", with the same text.
 */
const meta: Meta<typeof OsCommandPalette> = {
  title: "systems/os/components/OsPaletteSessionsSearch",
  component: OsCommandPalette,
  parameters: { layout: "fullscreen", ...paletteSearchHandlers() },
  loaders: [resetPaletteScope],
  args: OPEN_ARGS,
  render: renderPalette,
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Titles, then messages. The first title has the selection. */
export const TitleSelected: Story = {
  loaders: [openView({ query: "gateway timeout", searchAllProjects: false })],
};

/** The arrows move to a message result. */
export const MessageSelected: Story = {
  ...TitleSelected,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    const message = await canvas.findByTestId("os-palette-message-view-search-websocket");
    await userEvent.hover(message);
    await waitFor(() => {
      if (message.getAttribute("aria-selected") !== "true") throw new Error("Not selected yet.");
    });
  },
};

/** One state of the results, from the filters over them. */
export const StateFilter: Story = {
  ...TitleSelected,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByTestId("os-palette-session-filter-working"));
  },
};

/** No text: the sessions of the scope, with their states and the archive. */
export const EmptyField: Story = { loaders: [openView()] };

/** The first answer is on its way. */
export const Loading: Story = {
  ...TitleSelected,
  parameters: paletteSearchHandlers({ loading: true }),
};

/** The index is not complete, and the note stays under the results. */
export const IndexBuilding: Story = {
  ...TitleSelected,
  parameters: paletteSearchHandlers({
    index: { state: "building", indexed_sessions: 1_240, total_sessions: 5_200 },
  }),
};

/** No session has the words. */
export const NoMatch: Story = {
  loaders: [openView({ query: "kubernetes", searchAllProjects: false })],
};
