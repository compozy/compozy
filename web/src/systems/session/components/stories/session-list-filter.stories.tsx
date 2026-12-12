import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn, userEvent, within } from "storybook/test";

import { AgentIdentityCatalogContext } from "@/systems/agent";
import type { RuntimeModelOption, RuntimeProviderOption } from "@/systems/runtime";
import { CenteredSurface } from "@/storybook/story-layout";
import type { SessionLifecycleActionHandlers, SessionPayload } from "@/systems/session";
import { SessionList } from "@/systems/session/components/session-list/session-list";
import { SessionListModelCatalogContext } from "@/systems/session/hooks/use-session-list-filter-sources";
import {
  DEFAULT_SESSION_LIST_FILTERS,
  type SessionListFilterState,
} from "@/systems/session/lib/session-list-filter";
import { sessionListCatalogFixture, sessionListViewFixture } from "@/systems/session/mocks";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { agentCatalog } from "@/systems/session/mocks/session-list-declutter-fixtures";

/**
 * The session list's Filter and the archive's threads, on the production `SessionList`: the
 * Filter button after the fold menu, its facets, the Model picker, the applied chips, the empty
 * result, and archived children nested under a parent that still runs.
 */

const PROVIDERS: readonly RuntimeProviderOption[] = [
  { id: "claude", name: "Claude Code" },
  { id: "codex", name: "Codex" },
  { id: "agy", name: "Google Antigravity" },
];

function model(id: string, provider: string, name: string): RuntimeModelOption {
  return {
    id,
    provider,
    name,
    efforts: ["low", "medium", "high"],
    availability: "live",
    curated: true,
  };
}

const MODELS: readonly RuntimeModelOption[] = [
  model("claude-opus-5-5", "claude", "Opus 5.5"),
  model("claude-sonnet-5-5", "claude", "Sonnet 5.5"),
  model("claude-haiku-5-5", "claude", "Haiku 5.5"),
  model("gpt-6.2-sol", "codex", "GPT-6.2 Sol"),
  model("gpt-6.1-terra", "codex", "GPT-6.1 Terra"),
  model("gemini-3.5-pro", "agy", "Gemini 3.5 Pro"),
];

const MODEL_CATALOG = { providers: PROVIDERS, models: MODELS };

const ARCHIVED_AT = "2026-12-09T18:00:00Z";

function session(
  id: string,
  name: string,
  agent: string,
  modelId: string,
  patch: Partial<SessionPayload> = {}
): SessionPayload {
  const provider = MODELS.find(option => option.id === modelId)?.provider ?? "claude";
  return {
    ...primarySessionFixture,
    // A root session unless the patch names its parent.
    lineage: undefined,
    id,
    name,
    agent_name: agent,
    runtime: {
      status: "ready",
      transition: "initial_bind",
      effective: { provider, model: modelId, reasoning_effort: "high" },
      selection_revision: 0,
    },
    state: "active",
    badge: "idle",
    archived_at: null,
    pull_request: null,
    linked_work: null,
    created_at: "2026-12-10T12:00:00Z",
    updated_at: "2026-12-10T13:00:00Z",
    ...patch,
  };
}

function childOf(parentId: string): Pick<SessionPayload, "lineage"> {
  return {
    lineage: {
      parent_session_id: parentId,
      root_session_id: parentId,
      spawn_depth: 1,
      spawn_role: "worker",
      auto_stop_on_parent: false,
      notify_creator: true,
      spawn_budget: { max_children: 4, max_depth: 1, ttl_seconds: 0 },
      permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
    },
  };
}

const archived: Partial<SessionPayload> = {
  state: "stopped",
  badge: "stopped",
  archived_at: ARCHIVED_AT,
};

const ACTIVE_ROWS: readonly SessionPayload[] = [
  session("filter-lead", "Ship the session list Filter", "orchestrator", "claude-opus-5-5", {
    badge: "running",
  }),
  session("filter-backend", "Backend: facet counts", "code_implementer", "gpt-6.2-sol", {
    ...childOf("filter-lead"),
    badge: "running",
  }),
  session("filter-frontend", "Frontend: archive threads", "code_implementer", "claude-opus-5-5", {
    ...childOf("filter-lead"),
    badge: "waiting-for-input",
  }),
  session("filter-review", "Review PR #2237", "reviewer", "claude-sonnet-5-5"),
  session("filter-notes", "Release notes for v0.8", "docs-writer", "gpt-6.1-terra", {
    badge: "done",
  }),
];

/** The rows a "Model is Opus 5.5, Type is not Child session" Filter leaves. */
const MATCHED_ROWS = ACTIVE_ROWS.filter(
  row => row.runtime.effective?.model === "claude-opus-5-5" && !row.lineage
);

/** The parent still runs: the archive reads it as context and holds its archived children. */
const ARCHIVE_ROWS: readonly SessionPayload[] = [
  {
    ...session("archive-lead", "Ship the session list Filter", "orchestrator", "claude-opus-5-5", {
      badge: "running",
    }),
    listContext: true,
  },
  session("archive-backend", "Backend: facet counts", "code_implementer", "gpt-6.2-sol", {
    ...childOf("archive-lead"),
    ...archived,
  }),
  session("archive-tests", "Port the filter tests", "code_implementer", "claude-haiku-5-5", {
    ...childOf("archive-lead"),
    ...archived,
  }),
  session("archive-spike", "Spike: facet counts in SQL", "general", "gemini-3.5-pro", archived),
  session(
    "archive-docs",
    "Docs: filter the session list",
    "docs-writer",
    "gpt-6.1-terra",
    archived
  ),
];

const ACTIONS: SessionLifecycleActionHandlers = {
  pendingAction: null,
  pendingSessionIds: [],
  onArchive: fn(),
  onDelete: fn(),
  onRename: fn(),
  onStop: fn(),
  onUnarchive: fn(),
};

const APPLIED: SessionListFilterState = {
  ...DEFAULT_SESSION_LIST_FILTERS,
  model: { match: "is", values: ["claude/claude-opus-5-5"] },
  type: { match: "is_not", values: ["child"] },
};

const NOTHING_MATCHES: SessionListFilterState = {
  ...DEFAULT_SESSION_LIST_FILTERS,
  agent: { match: "is", values: ["reviewer"] },
  model: { match: "is", values: ["agy/*"] },
};

type FilterState = "toolbar" | "applied" | "archive" | "empty";

const TEST_ID_PREFIX = "list-filter";

function storyRows(state: FilterState): readonly SessionPayload[] {
  switch (state) {
    case "applied":
      return MATCHED_ROWS;
    case "archive":
      return ARCHIVE_ROWS;
    case "empty":
      return [];
    default:
      return ACTIVE_ROWS;
  }
}

function storyFilters(state: FilterState): SessionListFilterState {
  if (state === "applied") return APPLIED;
  if (state === "empty") return NOTHING_MATCHES;
  return DEFAULT_SESSION_LIST_FILTERS;
}

function SessionListFilterStory({ state }: { state: FilterState }) {
  const rows = storyRows(state);
  const filters = storyFilters(state);
  const view = sessionListViewFixture({
    shelf: state === "archive" ? "archive" : "active",
    listFilters: filters,
    setListFilters: fn(),
    filtering: filters !== DEFAULT_SESSION_LIST_FILTERS,
    openThreadIds: state === "archive" ? ["archive-lead"] : ["filter-lead"],
    catalog: sessionListCatalogFixture({ sessions: [...rows], total: rows.length }),
  });
  const catalog = agentCatalog();
  return (
    <AgentIdentityCatalogContext value={() => catalog}>
      <SessionListModelCatalogContext value={() => MODEL_CATALOG}>
        <div className="flex h-160 w-90 overflow-hidden rounded-lg border border-line bg-canvas-soft">
          <SessionList
            sessions={rows}
            disconnected={false}
            collapsedThreadIds={[]}
            subagentThreadIds={[]}
            view={view}
            onThreadBranchChange={fn()}
            onSelectSession={fn()}
            onNewSession={fn()}
            sessionActions={ACTIONS}
            testIdPrefix={TEST_ID_PREFIX}
          />
        </div>
      </SessionListModelCatalogContext>
    </AgentIdentityCatalogContext>
  );
}

const meta: Meta<typeof SessionListFilterStory> = {
  title: "systems/session/components/SessionListFilter",
  component: SessionListFilterStory,
  parameters: { layout: "fullscreen" },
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

async function openFilterMenu(canvasElement: HTMLElement) {
  const body = within(canvasElement.ownerDocument.body);
  await userEvent.click(await body.findByTestId(`${TEST_ID_PREFIX}-filter-trigger`));
  return body;
}

/** The toolbar: the fold menu, then Filter, then View options. */
export const Toolbar: Story = {
  args: { state: "toolbar" },
};

/** The Filter menu lists its facets: Type, Agent, Model, and Automation runs. */
export const FilterMenu: Story = {
  args: { state: "toolbar" },
  play: async ({ canvasElement }) => {
    await openFilterMenu(canvasElement);
  },
};

/** Model reuses the runtime selector's picker: search, provider chips, and model rows. */
export const ModelPicker: Story = {
  args: { state: "toolbar" },
  play: async ({ canvasElement }) => {
    const body = await openFilterMenu(canvasElement);
    // The menu keeps focus in its search field: hovering Model opens its picker.
    await userEvent.hover(await body.findByRole("option", { name: "Model" }));
  },
};

/** Applied filters read as small chips under the search field, with Clear at the end. */
export const AppliedChips: Story = {
  args: { state: "applied" },
};

/** The archive keeps threads: archived children stay under a parent that still runs. */
export const ArchivedThreads: Story = {
  args: { state: "archive" },
};

/** Nothing matches the Filter: the list says so and offers Clear filters. */
export const NothingMatches: Story = {
  args: { state: "empty" },
};
