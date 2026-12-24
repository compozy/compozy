import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { fn } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import { CenteredSurface } from "@/storybook/story-layout";
import { AgentIdentityCatalogContext } from "@/systems/agent";
import { computersListOptions } from "@/systems/computers/lib/query-options";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import { SessionList } from "@/systems/session/components/session-list/session-list";
import { SessionRuntimeCatalogContext } from "@/systems/session/hooks/use-session-catalog-metadata";
import { DEFAULT_SESSION_LIST_FILTERS } from "@/systems/session/lib/session-list-filter";
import { projectSessionGroup } from "@/systems/session/lib/session-list-groups";
import { localMessageScopes } from "@/systems/session/lib/session-list-message-scopes";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";
import { sessionListGroupFiltersFor } from "@/systems/session/lib/session-list-view-helpers";
import {
  sessionListSearchHandlers,
  sessionListSearchModels,
  sessionListSearchPopulationFixture,
  sessionListSearchProjects,
  sessionListSearchWorkspacesHandler,
  sessionListViewFixture,
  sessionSearchHandler,
  sessionSearchTalkFixtures,
} from "@/systems/session/mocks";
import { agentCatalog } from "@/systems/session/mocks/session-list-declutter-fixtures";
import { sessionLifecycleActionsFixture } from "@/systems/session/mocks/session-row-fixtures";
import { enableAllProjects, workspaceBadgeIdentity } from "@/systems/workspace";
import { handlers as workspaceHandlers } from "@/systems/workspace/mocks";

/**
 * The session list's search, on the production `SessionList` over a mocked daemon. The field is
 * live: titles stay in their project, archived sessions and sessions in Later included, and the
 * sessions where only a message has the text come below them, in "In messages".
 */

const LENS = { profile: "default" };
const PROJECT_NAMES = new Map(sessionListSearchProjects.map(({ id, name }) => [id, name]));
const AGENTS = agentCatalog();
const RUNTIME_CATALOG = { providers: undefined, models: sessionListSearchModels };
const FOLDED = ["search-merge", "search-filters"];

/** The linked computer of the registry, which the shell reads before a list opens. */
function LinkedComputer({ children }: { children: ReactNode }) {
  const client = useQueryClient();
  useState(() => client.setQueryData(computersListOptions().queryKey, DEFAULT_COMPUTERS_LIST));
  return children;
}

function SessionListSearchStory({
  text = "",
  startShelf = "active",
}: {
  text?: string;
  startShelf?: SessionListShelf;
}) {
  const locale = useLocale();
  const [search, setSearch] = useState(text);
  const [shelf, setShelf] = useState(startShelf);
  const groupFilters = sessionListGroupFiltersFor(
    search,
    undefined,
    shelf,
    DEFAULT_SESSION_LIST_FILTERS
  );
  const rows = sessionListSearchPopulationFixture(groupFilters.archive, groupFilters.later);
  const groups = sessionListSearchProjects.flatMap(({ id }) => {
    const all = rows.filter(row => row.workspace_id === id).length;
    if (all === 0) return [];
    return projectSessionGroup(
      id,
      { all, working: 0, needs_you: 0 },
      { workspaces: sessionListSearchProjects, lens: LENS },
      locale
    );
  });
  return (
    <AgentIdentityCatalogContext value={() => AGENTS}>
      <SessionRuntimeCatalogContext value={() => RUNTIME_CATALOG}>
        <div className="flex h-160 w-90 overflow-hidden rounded-lg border border-line bg-canvas-soft">
          <SessionList
            sessions={[]}
            disconnected={false}
            collapsedThreadIds={FOLDED}
            subagentThreadIds={[]}
            currentSessionId="search-archive"
            view={sessionListViewFixture({
              storedGroupBy: "project",
              groupBy: "project",
              groupByOptions: ["none", "project"],
              computers: "together",
              allProjects: true,
              badgeOf: session =>
                workspaceBadgeIdentity(session.workspace_id, PROJECT_NAMES, locale),
              groups,
              groupFilters,
              messageScopes: localMessageScopes({
                scope: { kind: "all" },
                lens: LENS,
                shelf,
                filters: groupFilters,
                labelView: undefined,
                labelSources: undefined,
              }),
              search,
              setSearch,
              shelf,
              setShelf,
            })}
            onThreadBranchChange={fn()}
            onSelectSession={fn()}
            onNewSession={fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            testIdPrefix="list-search"
          />
        </div>
      </SessionRuntimeCatalogContext>
    </AgentIdentityCatalogContext>
  );
}

const meta: Meta<typeof SessionListSearchStory> = {
  title: "systems/session/components/SessionListSearch",
  component: SessionListSearchStory,
  parameters: {
    layout: "fullscreen",
    ...storybookMswParameters({ session: sessionListSearchHandlers() }),
  },
  decorators: [
    Story => (
      <CenteredSurface>
        <Story />
      </CenteredSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Titles in their project, one in Later and one archived, then "In messages". */
export const Results: Story = {
  args: { text: "gateway timeout" },
};

/** No title has the words, so "In messages" is alone. */
export const MessageOnly: Story = {
  args: { text: "scroll position" },
};

/** A file without a word: the sessions that used it, each at its last use. */
export const Files: Story = {
  args: { text: "file:tokens.css" },
  parameters: storybookMswParameters({
    session: [
      sessionSearchHandler({ sessions: sessionSearchTalkFixtures }),
      ...sessionListSearchHandlers(),
    ],
  }),
};

/** A command without a word, in the same group. */
export const Commands: Story = {
  args: { text: 'cmd:"make gate"' },
  parameters: Files.parameters,
};

/** On the Archived shelf the search stays there, and the last row carries it to every session. */
export const ArchiveShelf: Story = {
  args: { text: "gateway timeout", startShelf: "archive" },
};

/** On the Later shelf the search stays there too. */
export const LaterShelf: Story = {
  args: { text: "gateway timeout", startShelf: "later" },
};

/** No text: the list as it is without a search. */
export const NoText: Story = {};

/** The first build of the index: the rows that are ready show, with the progress above them. */
export const Building: Story = {
  args: { text: "gateway timeout" },
  parameters: storybookMswParameters({
    session: sessionListSearchHandlers({
      index: { state: "building", indexed_sessions: 1_240, total_sessions: 5_200 },
    }),
  }),
};

/** The index cannot answer, so the titles answer alone. */
export const Unavailable: Story = {
  args: { text: "gateway timeout" },
  parameters: storybookMswParameters({
    session: sessionListSearchHandlers({
      index: { state: "unavailable", indexed_sessions: 0, total_sessions: 5_200 },
    }),
  }),
};

/** A linked computer whose version has no message search. */
export const OlderComputer: Story = {
  args: { text: "gateway timeout" },
  beforeEach: () => enableAllProjects(),
  parameters: storybookMswParameters({
    session: sessionListSearchHandlers({ olderComputers: true }),
    workspace: [sessionListSearchWorkspacesHandler, ...workspaceHandlers],
  }),
  decorators: [
    Story => (
      <LinkedComputer>
        <Story />
      </LinkedComputer>
    ),
  ],
};

/** No title and no message has the text, so the list names it. */
export const NoMatch: Story = {
  args: { text: "kubernetes" },
};
