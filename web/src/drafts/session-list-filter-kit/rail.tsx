/**
 * The Sessions rail with the production toolbar, Filter button, chips and empty state. The draft
 * keeps only the state the live list reads from its window store and the daemon.
 */
import { Monitor } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { Icon, SearchInput } from "@compozy/ui";

import {
  SessionListFilterButton,
  SessionListFilterChips,
  SessionListFilterEmpty,
} from "@/systems/session/components/session-list/session-list-filter";
import { useSessionListAgentOptions } from "@/systems/session/hooks/use-session-list-filter-sources";
import { SessionListGroupToggle } from "@/systems/session/components/session-list/session-list-group-toggle";
import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";
import {
  DEFAULT_SESSION_LIST_FILTERS,
  sessionListFiltering,
  type SessionListFilterState,
} from "@/systems/session/lib/session-list-filter";
import { SessionListLookContext } from "@/systems/session/lib/session-list-look";
import type { SessionListGroupBy } from "@/systems/session/lib/session-list-preferences";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";
import {
  buildSessionListThreads,
  countThreadSessions,
} from "@/systems/session/lib/session-list-threads";
import {
  sessionThreadFolds,
  type SessionFoldAll,
} from "@/systems/session/lib/session-sidebar-scope";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";

import { listRows, type RailData } from "./catalog";
import { PROJECTS } from "./fixtures";
import { FlatToday, Threads } from "./tree";
import { TreeLookContext } from "./tree-look";

export type { RailData } from "./catalog";

const noop = () => undefined;
const TEST_ID_PREFIX = "draft-rail";
const PROJECT_OPTIONS = Object.entries(PROJECTS).map(([id, name]) => ({ id, name }));

export interface FilterRailProps {
  data: RailData;
  initialShelf: SessionListShelf;
  initialFilters?: SessionListFilterState;
  /** Threads whose branch starts open. */
  expanded?: readonly string[];
  /** Today's archive, for comparison: flat rows, today's toolbar. */
  today?: boolean;
  currentRow?: string | null;
  /** Under the toolbar, above the rows: an annotation for the review state. */
  note?: ReactNode;
}

export function FilterRail({
  data,
  initialShelf,
  initialFilters = DEFAULT_SESSION_LIST_FILTERS,
  expanded = [],
  today = false,
  currentRow = null,
  note,
}: FilterRailProps) {
  const [shelf, setShelf] = useState<SessionListShelf>(initialShelf);
  const [filters, setFilters] = useState(initialFilters);
  const [foldAll, setFoldAll] = useState<SessionFoldAll>(null);
  const [groupBy, setGroupBy] = useState<SessionListGroupBy>("project");
  const agents = useSessionListAgentOptions();
  const archive = shelf === "archive";
  const filtering = sessionListFiltering(filters);
  const rows = today ? data.archived : listRows(data, shelf, filters);
  const threads = buildSessionListThreads(rows, "");
  const { collapsedThreads } = sessionThreadFolds({
    collapsedThreadIds: [],
    openThreadIds: expanded,
    subagentThreadIds: [],
    foldAll,
    filtering: false,
    archive,
    contextOpen: filtering,
  });
  const filterProps = {
    agents,
    projects: PROJECT_OPTIONS,
    filters,
    onChange: setFilters,
    testIdPrefix: TEST_ID_PREFIX,
  };
  return (
    <aside
      aria-label="Sessions"
      className="flex h-full shrink-0 flex-col overflow-hidden bg-sunken pt-1.5"
      style={{ width: SESSION_SIDEBAR_DEFAULT_WIDTH }}
    >
      <SessionListToolbar
        filter={today ? undefined : <SessionListFilterButton {...filterProps} />}
        foldAll={foldAll}
        groupBy={groupBy}
        groupByOptions={["none", "project", "profile"]}
        onFoldAllChange={setFoldAll}
        onGroupByChange={setGroupBy}
        onNewSession={noop}
        onShelfChange={setShelf}
        onShowEmptyProjectsChange={noop}
        onSortChange={noop}
        shelf={shelf}
        showEmptyProjects={false}
        sort="created"
        testIdPrefix={TEST_ID_PREFIX}
      />
      <div className="px-3 pb-1.5">
        <SearchInput
          aria-label="Filter sessions"
          containerClassName="min-w-0"
          onChange={noop}
          placeholder="Filter sessions…"
          value=""
        />
      </div>
      <SessionListFilterChips {...filterProps} />
      {note}
      <SessionListLookContext value={{ archive, later: false, filtering }}>
        <TreeLookContext value={{ currentRow, folds: collapsedThreads }}>
          {filtering && threads.length === 0 ? (
            <SessionListFilterEmpty
              onClear={() => setFilters(DEFAULT_SESSION_LIST_FILTERS)}
              testIdPrefix={TEST_ID_PREFIX}
            />
          ) : (
            <div className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto px-2.5 pt-0.5 pb-2">
              <div className="flex min-h-7 min-w-0 shrink-0 items-center">
                <SessionListGroupToggle
                  collapsed={false}
                  count={today ? rows.length : countThreadSessions(threads)}
                  identity={
                    <span className="flex min-w-0 items-center gap-1.5 font-medium text-fg">
                      <Icon as={Monitor} className="text-subtle" size="sm" />
                      This computer
                    </span>
                  }
                />
              </div>
              <div className="flex shrink-0 flex-col gap-0.5">
                {today ? (
                  <FlatToday rows={rows} />
                ) : (
                  <Threads key={`${shelf}:${foldAll}`} threads={threads} />
                )}
              </div>
            </div>
          )}
        </TreeLookContext>
      </SessionListLookContext>
    </aside>
  );
}
