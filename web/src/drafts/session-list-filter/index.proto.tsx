/**
 * Session list: the archive keeps threads, and Filter gets its own button.
 *
 * - Archive: threads fold by default (subagents too). An archived row whose parent still runs
 *   nests under it, drawn quieter and marked "Not archived". Only a parent that was deleted
 *   leaves a row on its own, labelled.
 * - Toolbar: Archived · Later · Pinned, then the fold menu, Filter, and View options (Sort by,
 *   Group by, Computers). Filter facets: Type, Agent, Model, Provider, Project, Automation runs.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";
import {
  ArrowDownUp,
  ListOrdered,
  Settings2,
  SlidersHorizontal,
  type LucideIcon,
} from "@compozy/ui/icons";

import { Eyebrow, type Filter } from "@compozy/ui";

import { AgentIdentityCatalogContext } from "@/systems/agent/lib/agent-identity-context";
import { agentCatalog } from "@/systems/session/mocks/session-list-declutter-fixtures";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";

import {
  ACTIVE,
  ARCHIVED,
  ARCHIVED_TODAY,
  ARCHIVE_CONTEXT,
  VOLUME,
} from "../session-list-filter-kit/fixtures";
import { chip } from "../session-list-filter-kit/filter-model";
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
    { id: "filter-menu", label: "Filter menu: Type, Agent, Model, Provider, Project" },
    { id: "filter-model", label: "Model: search every provider's models" },
    { id: "filter-type", label: "Type: started by you, child session, subagent, always-on" },
    { id: "filter-applied", label: "Two filters: chips under the search, count on the button" },
    { id: "filter-context", label: "Only children match: their parent stays as context" },
    { id: "filter-archive", label: "Filters in the archive: a model across threads" },
    { id: "filter-empty", label: "Nothing matches: clear the filters" },
    { id: "filter-volume", label: "120 sessions, filtered to one agent" },
    { id: "icon-options", label: "View options icon: three candidates" },
  ],
});

interface Preset {
  shelf: SessionListShelf;
  filters?: Filter<string>[];
  expanded?: string[];
  open?: OpenStep[];
  today?: boolean;
  data?: RailData;
}

const DATA: RailData = { active: ACTIVE, archived: ARCHIVED, archiveContext: ARCHIVE_CONTEXT };
const TODAY: RailData = { ...DATA, archived: ARCHIVED_TODAY };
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
  "filter-type": {
    shelf: "active",
    open: [{ selector: FILTER_TRIGGER }, { selector: MENU_OPTION, text: "Type" }],
  },
  "filter-applied": {
    shelf: "active",
    filters: [chip("model", ["claude-opus-5-5", "gpt-6.2-sol"]), chip("type", ["root"])],
  },
  "filter-context": { shelf: "active", filters: [chip("agent", ["code_implementer"])] },
  "filter-archive": { shelf: "archive", filters: [chip("model", ["claude-haiku-5-5"])] },
  "filter-empty": {
    shelf: "active",
    filters: [chip("agent", ["reviewer"]), chip("provider", ["agy"])],
  },
  "filter-volume": {
    shelf: "active",
    filters: [chip("agent", ["code_implementer"])],
    data: { ...DATA, active: [...ACTIVE, ...VOLUME] },
  },
};

const ICONS: { key: string; icon: LucideIcon; name: string; note: string }[] = [
  { key: "A", icon: ArrowDownUp, name: "Arrows", note: "Reads as order, the first section." },
  { key: "B", icon: Settings2, name: "Settings", note: "Reads as view settings in general." },
  { key: "C", icon: ListOrdered, name: "Ordered list", note: "Reads as the list's arrangement." },
  {
    key: "Today",
    icon: SlidersHorizontal,
    name: "Sliders",
    note: "Reads as filters: the reason it moves.",
  },
];

function IconOptions() {
  return (
    <div
      className="flex shrink-0 flex-col gap-4 bg-sunken py-3"
      style={{ width: SESSION_SIDEBAR_DEFAULT_WIDTH }}
    >
      {ICONS.map(option => (
        <section className="flex flex-col gap-1.5" key={option.key}>
          <div className="flex items-baseline gap-2 px-3">
            <Eyebrow>{option.key}</Eyebrow>
            <span className="text-small-body text-fg">{option.name}</span>
            <span className="truncate text-eyebrow text-subtle">{option.note}</span>
          </div>
          <FilterRail
            compact
            data={DATA}
            initialFilters={[]}
            initialShelf="active"
            viewOptionsIcon={option.icon}
          />
        </section>
      ))}
    </div>
  );
}

function Screen({ preset }: { preset: Preset }) {
  useOpenOnMount(preset.open);
  return (
    <FilterRail
      currentRow="a2"
      data={preset.data ?? DATA}
      expanded={preset.expanded}
      initialFilters={preset.filters ?? []}
      initialShelf={preset.shelf}
      today={preset.today}
    />
  );
}

export default function SessionListFilterDraft({ state }: PrototypeProps) {
  const catalog = agentCatalog();
  return (
    <AgentIdentityCatalogContext value={() => catalog}>
      <FilterWindow>
        {state === "icon-options" ? (
          <IconOptions />
        ) : (
          <Screen key={state} preset={PRESETS[state] ?? PRESETS["archive-threads"]!} />
        )}
      </FilterWindow>
    </AgentIdentityCatalogContext>
  );
}
