import type { Meta, StoryObj } from "@storybook/react-vite";
import { userEvent, within } from "storybook/test";

import { enableAllProjects } from "@/systems/workspace";

import { OsCommandPalette } from "../os-command-palette";
import {
  OPEN_ARGS,
  PaletteStory,
  paletteSearchHandlers,
  paletteViewLoader,
  renderPalette,
  resetPaletteScope,
  setPaletteQuery,
} from "./_palette-fixture";

async function allProjects() {
  enableAllProjects();
  return {};
}

const meta: Meta<typeof OsCommandPalette> = {
  title: "systems/os/components/OsCommandPaletteSearch",
  component: OsCommandPalette,
  parameters: { layout: "fullscreen" },
  loaders: [resetPaletteScope],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Types a text in the root and waits for what the state shows. */
function searching(text: string, shown: string): NonNullable<Story["play"]> {
  return async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await setPaletteQuery(canvas, text);
    await canvas.findByTestId(shown);
  };
}

/** Two words: the titles that have them, then the sessions where somebody said them. */
export const Results: Story = {
  args: OPEN_ARGS,
  parameters: paletteSearchHandlers(),
  loaders: [allProjects, paletteViewLoader([])],
  tags: ["play-fn"],
  render: renderPalette,
  play: searching("gateway timeout", "os-palette-show-all-results"),
};

/** No title has the words, and a message answers. */
export const MessageOnly: Story = {
  ...Results,
  play: searching("friday staging", "os-palette-section-messages"),
};

/** Words without accents find the text with them. */
export const Accents: Story = {
  ...Results,
  play: searching("sessao arquivada", "os-palette-section-messages"),
};

/** One project is in scope, and the last row sends the text to every project. */
export const OneProject: Story = {
  ...Results,
  loaders: [paletteViewLoader([])],
  play: searching("gateway timeout", "os-palette-search-all-projects"),
};

/** The text can be the name of a file, so the root offers the sessions that used it. */
export const FileName: Story = {
  ...Results,
  play: searching("tokens.css", "os-palette-sessions-that-used"),
};

/** The same text after "Search all projects": each result names its project. */
export const OneProjectWidened: Story = {
  ...OneProject,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await setPaletteQuery(canvas, "gateway timeout");
    await userEvent.click(await canvas.findByTestId("os-palette-search-all-projects"));
    await canvas.findByTestId("os-palette-session-search-raise");
  },
};

/** The first answer is on its way: two rows wait in "In messages". */
export const Loading: Story = {
  ...Results,
  parameters: paletteSearchHandlers({ loading: true }),
  play: searching("gateway timeout", "os-palette-section-messages"),
};

/** The index is not complete, and the note says how far it is. */
export const IndexBuilding: Story = {
  ...Results,
  parameters: paletteSearchHandlers({
    index: { state: "building", indexed_sessions: 1_240, total_sessions: 5_200 },
  }),
};

/** Some sessions could not go to the index. */
export const IndexDegraded: Story = {
  ...Results,
  parameters: paletteSearchHandlers({
    index: { state: "degraded", indexed_sessions: 5_188, total_sessions: 5_200 },
  }),
};

/** Message search is off, and the titles still answer. */
export const IndexUnavailable: Story = {
  ...Results,
  parameters: paletteSearchHandlers({
    index: { state: "unavailable", indexed_sessions: 0, total_sessions: 5_200 },
  }),
};

/** A linked computer is too old to search messages. */
export const OlderComputer: Story = {
  ...Results,
  parameters: paletteSearchHandlers({ olderComputers: true }),
  render: args => <PaletteStory args={args} linkedComputers />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await setPaletteQuery(canvas, "gateway timeout");
    await canvas.findByText(/devbox shows title matches only/);
  },
};

/** No session has the words in this project, and the wider search is one key away. */
export const NoMatch: Story = {
  ...OneProject,
  play: searching("kubernetes", "os-palette-empty"),
};
