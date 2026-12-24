import type { Meta, StoryObj } from "@storybook/react-vite";

import { CenteredSurface } from "@/storybook/story-layout";

import { SessionSearchNote } from "../session-search-note";
import { SessionSearchSkeleton } from "../session-search-skeleton";

/** What the search cannot answer now. A complete index says nothing. */
const meta: Meta<typeof SessionSearchNote> = {
  title: "systems/session/components/SessionSearch/Note",
  component: SessionSearchNote,
  parameters: { layout: "centered" },
  args: { index: { state: "ready", indexed_sessions: 5_200, total_sessions: 5_200 } },
  render: args => (
    <CenteredSurface>
      <div className="w-[720px]">
        <SessionSearchNote {...args} />
      </div>
    </CenteredSurface>
  ),
};

export default meta;
type Story = StoryObj<typeof meta>;

/** The first build of the index, with its progress. */
export const Building: Story = {
  args: { index: { state: "building", indexed_sessions: 1_240, total_sessions: 5_200 } },
};

/** Some sessions could not go to the index. */
export const Degraded: Story = {
  args: { index: { state: "degraded", indexed_sessions: 5_188, total_sessions: 5_200 } },
};

/** The titles still answer. */
export const Unavailable: Story = {
  args: { index: { state: "unavailable", indexed_sessions: 0, total_sessions: 5_200 } },
};

/** A connected computer whose version has no message search. */
export const OlderComputer: Story = { args: { olderComputers: ["devbox"] } };

/** Linked computers with an incomplete answer, or without one. */
export const IncompleteComputers: Story = {
  args: {
    incompleteComputers: [
      {
        id: "cmp_studio",
        name: "studio",
        index: { state: "building", indexed_sessions: 310, total_sessions: 900 },
      },
      { id: "cmp_devbox", name: "devbox", index: null },
    ],
  },
};

/** The search has a limit and did not read every message. */
export const Limited: Story = { args: { truncated: true } };

/** A filter word with a value that nobody has. */
export const UnknownFilter: Story = {
  args: { filterProblems: ["No project named “nope”"] },
};

/** The first search, before any answer. */
export const FirstSearch: Story = {
  render: () => (
    <CenteredSurface>
      <div className="w-[720px]">
        <SessionSearchSkeleton />
      </div>
    </CenteredSurface>
  ),
};
