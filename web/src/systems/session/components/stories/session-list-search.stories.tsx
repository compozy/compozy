import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { useState } from "react";
import { fn } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { CenteredSurface } from "@/storybook/story-layout";
import { AgentIdentityCatalogContext } from "@/systems/agent";
import { SessionList } from "@/systems/session/components/session-list/session-list";
import { DEFAULT_SESSION_LIST_FILTERS } from "@/systems/session/lib/session-list-filter";
import { projectSessionGroup } from "@/systems/session/lib/session-list-groups";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";
import { sessionListGroupFiltersFor } from "@/systems/session/lib/session-list-view-helpers";
import { sessionListViewFixture } from "@/systems/session/mocks";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { agentCatalog } from "@/systems/session/mocks/session-list-declutter-fixtures";
import { sessionLifecycleActionsFixture } from "@/systems/session/mocks/session-row-fixtures";
import type { SessionPayload } from "@/systems/session/types";

/**
 * The session list's search, on the production `SessionList` over a mocked catalog. The field is
 * live: the text also finds archived sessions and sessions in Later, in their own project, and a
 * search on a shelf stays there until its last row carries the text to every session.
 */

const PROJECTS = [
  { id: "ws_compozy", name: "compozy" },
  { id: "ws_worqio", name: "worqio-platform" },
];

const DAY = 24 * 60;
const NOW = Date.now();
const ago = (minutes: number) => new Date(NOW - minutes * 60_000).toISOString();

function session(
  id: string,
  name: string,
  workspaceId: string,
  minutes: number,
  patch: Partial<SessionPayload> = {}
): SessionPayload {
  return {
    ...primarySessionFixture,
    lineage: undefined,
    id,
    name,
    workspace_id: workspaceId,
    agent_name: "code_implementer",
    runtime: {
      status: "ready",
      transition: "initial_bind",
      effective: { provider: "codex", model: "gpt-6.2-sol", reasoning_effort: "high" },
      selection_revision: 0,
    },
    state: "active",
    badge: "idle",
    archived_at: null,
    pull_request: null,
    linked_work: null,
    created_at: ago(minutes + 40),
    updated_at: ago(minutes),
    ...patch,
  };
}

const archived = (minutes: number): Partial<SessionPayload> => ({
  state: "stopped",
  badge: "done",
  archived_at: ago(minutes - 5),
});

const SESSIONS: readonly SessionPayload[] = [
  session("search-archive", "Archived list shows children flat", "ws_compozy", 4, {
    badge: "waiting-for-input",
  }),
  session("search-filter", "Ship the session list Filter", "ws_compozy", 30, { badge: "running" }),
  session("search-migration", "Fix migration 0385 zero-row update", "ws_worqio", 12, {
    badge: "running",
  }),
  session("search-raise", "Raise the gateway timeout for live sockets", "ws_worqio", 2 * DAY, {
    later: {
      parked_at: ago(2 * DAY),
      reason: "Wait for the staging window",
      return_at: new Date(NOW + 2 * DAY * 60_000).toISOString(),
      pending_messages: 0,
    },
  }),
  session("search-runbook", "Runbook: gateway timeouts and retries", "ws_worqio", 9 * DAY, {
    ...archived(9 * DAY),
    agent_name: "docs-writer",
  }),
  session("search-seed", "Build the staging seed for new modules", "ws_worqio", 10 * DAY, {
    ...archived(10 * DAY),
  }),
];

/** `exclude` hides the flagged rows, `only` keeps them alone, and `include` keeps every row. */
function inPopulation(mode: string | null, flagged: boolean): boolean {
  if (mode === "include") return true;
  return mode === "only" ? flagged : !flagged;
}

function population(archive: string | null, later: string | null): SessionPayload[] {
  return SESSIONS.filter(
    row => inPopulation(archive, row.archived_at !== null) && inPopulation(later, row.later != null)
  );
}

const catalogHandler = compozyApiMock.get("/api/sessions", ({ request }) => {
  const query = new URL(request.url).searchParams;
  const words = (query.get("q") ?? "").toLocaleLowerCase().split(/\s+/).filter(Boolean);
  const workspaceId = query.get("workspace_id");
  const sessions = population(query.get("archive"), query.get("later")).filter(
    row =>
      (!workspaceId || row.workspace_id === workspaceId) &&
      words.every(word => (row.name ?? "").toLocaleLowerCase().includes(word))
  );
  return HttpResponse.json({
    sessions,
    page: { has_more: false, limit: 100, total: sessions.length },
  });
});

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
  const rows = population(groupFilters.archive ?? null, groupFilters.later ?? null);
  const groups = PROJECTS.flatMap(project => {
    const all = rows.filter(row => row.workspace_id === project.id).length;
    if (all === 0) return [];
    return projectSessionGroup(
      project.id,
      { all, working: 0, needs_you: 0 },
      { workspaces: PROJECTS, lens: { profile: "default" } },
      locale
    );
  });
  const catalog = agentCatalog();
  return (
    <AgentIdentityCatalogContext value={() => catalog}>
      <div className="flex h-160 w-90 overflow-hidden rounded-lg border border-line bg-canvas-soft">
        <SessionList
          sessions={[]}
          disconnected={false}
          collapsedThreadIds={[]}
          subagentThreadIds={[]}
          view={sessionListViewFixture({
            storedGroupBy: "project",
            groupBy: "project",
            groupByOptions: ["none", "project"],
            groups,
            groupFilters,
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
    </AgentIdentityCatalogContext>
  );
}

const meta: Meta<typeof SessionListSearchStory> = {
  title: "systems/session/components/SessionListSearch",
  component: SessionListSearchStory,
  parameters: {
    layout: "fullscreen",
    ...storybookMswParameters({ session: [catalogHandler] }),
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

/** The titles that hold the words, in their project: one is in Later and one is archived. */
export const Results: Story = {
  args: { text: "gateway timeout" },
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

/** No session holds the text, so the list names it. */
export const NoMatch: Story = {
  args: { text: "kubernetes" },
};
