import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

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

const GATEWAY_TIMEOUT: PaletteViewSearch = { query: "gateway timeout", searchAllProjects: false };

function searchFor(query: string) {
  return [openView({ query, searchAllProjects: false })];
}

/** Rests the selection on a result and waits for its conversation. */
async function selectResult(canvasElement: HTMLElement, testId: string) {
  const canvas = within(canvasElement.ownerDocument.body);
  const row = await canvas.findByTestId(testId);
  await userEvent.hover(row);
  await waitFor(() => expect(row).toHaveAttribute("aria-selected", "true"));
  return canvas;
}

const WEBSOCKET_MESSAGE = "os-palette-message-view-search-websocket";

/** Titles, then messages. The first title has the selection, and the preview its messages. */
export const TitleSelected: Story = { loaders: [openView(GATEWAY_TIMEOUT)] };

/** A message result: the preview opens at the message, with every word marked. */
export const MessageSelected: Story = {
  ...TitleSelected,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = await selectResult(canvasElement, WEBSOCKET_MESSAGE);
    await canvas.findByText("1 of 3");
  },
};

/** The right arrow goes to the next match of the same session. */
export const NextMatch: Story = {
  ...TitleSelected,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = await selectResult(canvasElement, WEBSOCKET_MESSAGE);
    await canvas.findByText("1 of 3");
    await userEvent.click(canvas.getByPlaceholderText("Search titles and messages…"));
    await userEvent.keyboard("{ArrowRight}");
    await canvas.findByText("2 of 3");
    await expect(canvas.getByTestId(WEBSOCKET_MESSAGE)).toHaveAttribute("aria-selected", "true");
  },
};

/** The message left the session after the search found it. */
export const MessageGone: Story = {
  ...TitleSelected,
  parameters: paletteSearchHandlers({ gone: true }),
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = await selectResult(canvasElement, WEBSOCKET_MESSAGE);
    await canvas.findByText("This message is no longer in the session.");
  },
};

/** `from:me` is a chip, and only the words of the operator match. */
export const WrittenByMe: Story = { loaders: searchFor("timeout from:me") };

/** The projects that the filter can take, each with the sessions that stay. */
export const SuggestProject: Story = { loaders: searchFor("timeout project:") };

/** The sessions that used a file, the last use first. */
export const FileUsed: Story = { loaders: searchFor("file:tokens.css") };

/** The sessions that ran a command. */
export const CommandUsed: Story = { loaders: searchFor('cmd:"make gate"') };

/** The filter names a project that nobody has. */
export const UnknownProject: Story = { loaders: searchFor("timeout project:nope") };

/** The filters leave nothing, and one action removes them. */
export const NoMatchWithFilters: Story = {
  loaders: searchFor("gateway timeout from:me project:proto"),
};

/** Filters without a word: the view asks for one. */
export const FiltersAlone: Story = { loaders: searchFor("from:me is:archived") };

/** A narrow palette has the results alone. */
export const Narrow: Story = {
  ...TitleSelected,
  globals: { viewport: { value: "mobile1" } },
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

/** No text: the sessions of the scope, and the last messages of the selected one. */
export const EmptyField: Story = { loaders: [openView()] };

/** The first answer is on its way. */
export const Loading: Story = {
  ...TitleSelected,
  parameters: paletteSearchHandlers({ loading: true }),
};

/** The search failed, and nobody knows if a session has the words. */
export const Failed: Story = {
  ...TitleSelected,
  parameters: paletteSearchHandlers({ failed: true }),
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
  loaders: searchFor("kubernetes"),
};
