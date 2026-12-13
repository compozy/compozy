/**
 * Session list: the archive keeps threads, and Filter gets its own button.
 *
 * - Archive: threads fold by default (subagents too). An archived row whose parent still runs
 *   nests under it, drawn quieter and marked "Not archived". Only a parent that was deleted
 *   leaves a row on its own, labelled.
 * - Toolbar: Archived · Later · Pinned, then the fold menu, Filter, and View options (Sort by,
 *   Group by, Computers) under a Settings2 icon. Filter facets: Type, Agent, Model, Project,
 *   Automation runs. Model reuses the runtime selector's picker: search, provider chips, rows.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { AgentIdentityCatalogContext } from "@/systems/agent/lib/agent-identity-context";
import { SessionListModelCatalogContext } from "@/systems/session/hooks/use-session-list-filter-sources";
import {
  DEFAULT_SESSION_LIST_FILTERS,
  type SessionListFacet,
  type SessionListFilterState,
} from "@/systems/session/lib/session-list-filter";
import { agentCatalog } from "@/systems/session/mocks/session-list-declutter-fixtures";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";

import {
  ACTIVE,
  ARCHIVED,
  ARCHIVED_TODAY,
  ARCHIVE_CONTEXT,
  RUNTIME_MODELS,
  RUNTIME_PROVIDERS,
  VOLUME,
} from "../session-list-filter-kit/fixtures";
import { FilterRail, type RailData } from "../session-list-filter-kit/rail";
import { useOpenOnMount, type OpenStep } from "../session-list-filter-kit/use-open-on-mount";
import { FilterWindow } from "../session-list-filter-kit/window";

export const meta = definePrototype({
  title: "Session list: archive threads and Filter",
  surface: "Sessions List",
  route: "/sessions",
  states: [
    { id: "archive-threads", label: "Archived: threads folded, children inside their parent" },
    { id: "archive-open", label: "Archived: one thread open on its child sessions" },
    {
      id: "archive-running-parent",
      label: "Archived children of a running session: the parent holds them, quieter",
    },
    { id: "archive-today", label: "Today, for comparison: every archived row flat" },
    { id: "toolbar", label: "Active list: Filter has its own button after the fold" },
    { id: "view-options", label: "View options: Sort by, Group by, Computers" },
    { id: "filter-menu", label: "Filter menu: Type, Agent, Model, Project, Automation runs" },
    { id: "filter-model", label: "Model: the runtime selector's picker, multi-select" },
    { id: "filter-model-provider", label: "Model: a provider chip offers any model of it" },
    { id: "filter-type", label: "Type: started by you, child session, subagent, always-on" },
    { id: "filter-applied", label: "Two filters: chips under the search, count on the button" },
    { id: "filter-context", label: "Only children match: their parent stays as context" },
    { id: "filter-archive", label: "Filters in the archive: a model across threads" },
    { id: "filter-empty", label: "Nothing matches: clear the filters" },
    { id: "filter-volume", label: "120 sessions, filtered to one agent" },
  ],
});

interface Preset {
  shelf: SessionListShelf;
  filters?: SessionListFilterState;
  expanded?: string[];
  open?: OpenStep[];
  today?: boolean;
  data?: RailData;
}

const DATA: RailData = { active: ACTIVE, archived: ARCHIVED, archiveContext: ARCHIVE_CONTEXT };
const TODAY: RailData = { ...DATA, archived: ARCHIVED_TODAY };
const is = (...values: string[]): SessionListFacet => ({ match: "is", values });
const filtersOf = (patch: Partial<SessionListFilterState>): SessionListFilterState => ({
  ...DEFAULT_SESSION_LIST_FILTERS,
  ...patch,
});
const MODEL_CATALOG = { providers: RUNTIME_PROVIDERS, models: RUNTIME_MODELS };

const FILTER_TRIGGER = '[data-testid="draft-rail-filter-trigger"]';
const MENU_OPTION = '[role="option"]';

const PRESETS: Record<string, Preset> = {
  "archive-threads": { shelf: "archive" },
  "archive-open": { shelf: "archive", expanded: ["r2"] },
  "archive-running-parent": { shelf: "archive", expanded: ["a1"] },
  "archive-today": { shelf: "archive", today: true, data: TODAY },
  toolbar: { shelf: "active" },
  "view-options": {
    shelf: "active",
    open: [{ selector: '[data-testid="draft-rail-view-options-trigger"]' }],
  },
  "filter-menu": { shelf: "active", open: [{ selector: FILTER_TRIGGER }] },
  "filter-model": {
    shelf: "active",
    open: [{ selector: FILTER_TRIGGER }, { selector: MENU_OPTION, text: "Model" }],
  },
  "filter-model-provider": {
    shelf: "active",
    filters: filtersOf({ model: is("claude/claude-opus-5-5") }),
    open: [
      { selector: FILTER_TRIGGER },
      { selector: MENU_OPTION, text: "Model" },
      { selector: '[data-rail="codex"]', click: true },
    ],
  },
  "filter-type": {
    shelf: "active",
    open: [{ selector: FILTER_TRIGGER }, { selector: MENU_OPTION, text: "Type" }],
  },
  "filter-applied": {
    shelf: "active",
    filters: filtersOf({
      type: is("root"),
      model: is("claude/claude-opus-5-5", "codex/gpt-6.2-sol"),
    }),
  },
  "filter-context": { shelf: "active", filters: filtersOf({ agent: is("code_implementer") }) },
  "filter-archive": {
    shelf: "archive",
    filters: filtersOf({ model: is("claude/claude-haiku-5-5") }),
  },
  "filter-empty": {
    shelf: "active",
    filters: filtersOf({ agent: is("reviewer"), model: is("agy/*") }),
  },
  "filter-volume": {
    shelf: "active",
    filters: filtersOf({ agent: is("code_implementer") }),
    data: { ...DATA, active: [...ACTIVE, ...VOLUME] },
  },
};

function Screen({ preset }: { preset: Preset }) {
  useOpenOnMount(preset.open);
  return (
    <FilterRail
      currentRow="a2"
      data={preset.data ?? DATA}
      expanded={preset.expanded}
      initialFilters={preset.filters}
      initialShelf={preset.shelf}
      today={preset.today}
    />
  );
}

export default function SessionListFilterDraft({ state }: PrototypeProps) {
  const catalog = agentCatalog();
  return (
    <AgentIdentityCatalogContext value={() => catalog}>
      <SessionListModelCatalogContext value={() => MODEL_CATALOG}>
        <FilterWindow>
          <Screen key={state} preset={PRESETS[state] ?? PRESETS["archive-threads"]!} />
        </FilterWindow>
      </SessionListModelCatalogContext>
    </AgentIdentityCatalogContext>
  );
}
