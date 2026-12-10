/**
 * The Sessions rail with the new toolbar: Archived · Later · Pinned, then the fold menu, the
 * Filter button and View options. Active filters sit as chips under the search field.
 */
import { Monitor, type LucideIcon } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { Button, Icon, SearchInput, type Filter } from "@compozy/ui";

import { SessionListGroupToggle } from "@/systems/session/components/session-list/session-list-group-toggle";
import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";
import type { SessionListGroupBy } from "@/systems/session/lib/session-list-preferences";
import type { SessionFoldAll } from "@/systems/session/lib/session-sidebar-scope";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";
import type { SessionPayload } from "@/systems/session/types";

import { SessionFilterButton, SessionFilterChips } from "./filter-control";
import { matchesFilters } from "./filter-model";
import { buildThreads, type Thread } from "./threads";
import { FlatToday, Threads } from "./tree";
import { TreeLookContext } from "./tree-look";

const noop = () => undefined;

export interface RailData {
  active: readonly SessionPayload[];
  archived: readonly SessionPayload[];
  /** Parents outside the archive that hold archived rows. */
  archiveContext: readonly SessionPayload[];
}

export interface FilterRailProps {
  data: RailData;
  initialShelf: SessionListShelf;
  initialFilters: Filter<string>[];
  /** Threads whose branch starts open. */
  expanded?: readonly string[];
  /** Today's archive, for comparison: flat rows, today's toolbar. */
  today?: boolean;
  viewOptionsIcon?: LucideIcon;
  currentRow?: string | null;
  /** Under the toolbar, above the rows: an annotation for the review state. */
  note?: ReactNode;
  /** Only the toolbar, for side-by-side comparisons. */
  compact?: boolean;
}

function countRows(threads: readonly Thread[]) {
  return threads.reduce(
    (total, thread) =>
      total + (thread.context ? 0 : 1) + thread.children.length + thread.subagents.length,
    0
  );
}

export function FilterRail({
  data,
  initialShelf,
  initialFilters,
  expanded = [],
  today = false,
  viewOptionsIcon,
  currentRow = null,
  note,
  compact = false,
}: FilterRailProps) {
  const [shelf, setShelf] = useState<SessionListShelf>(initialShelf);
  const [filters, setFilters] = useState<Filter<string>[]>(initialFilters);
  const [foldAll, setFoldAll] = useState<SessionFoldAll>(null);
  const [groupBy, setGroupBy] = useState<SessionListGroupBy>("project");
  const archive = shelf === "archive";
  const rows = archive ? data.archived : data.active;
  const threads = buildThreads(rows, archive ? data.archiveContext : [], session =>
    matchesFilters(session, filters)
  );
  const expandedSet = new Set(foldAll === "expanded" ? threads.map(t => t.root.id) : expanded);
  const filter = today ? undefined : (
    <SessionFilterButton filters={filters} onChange={setFilters} projects />
  );
  const matched = countRows(threads);
  const toolbar = (
    <SessionListToolbar
      filter={filter}
      foldAll={foldAll}
      groupBy={groupBy}
      groupByOptions={["none", "project", "profile"]}
      onFoldAllChange={setFoldAll}
      onGroupByChange={setGroupBy}
      onNewSession={noop}
      onShelfChange={setShelf}
      onShowAutomationChange={noop}
      onShowEmptyProjectsChange={noop}
      onSortChange={noop}
      shelf={shelf}
      showAutomation={false}
      showEmptyProjects={false}
      sort="created"
      testIdPrefix="draft-rail"
      viewOptionsIcon={viewOptionsIcon}
    />
  );
  if (compact) {
    return (
      <div className="bg-sunken py-1.5" style={{ width: SESSION_SIDEBAR_DEFAULT_WIDTH }}>
        {toolbar}
      </div>
    );
  }
  return (
    <aside
      aria-label="Sessions"
      className="flex h-full shrink-0 flex-col overflow-hidden bg-sunken pt-1.5"
      style={{ width: SESSION_SIDEBAR_DEFAULT_WIDTH }}
    >
      {toolbar}
      <div className="px-3 pb-1.5">
        <SearchInput
          aria-label="Filter sessions"
          containerClassName="min-w-0"
          onChange={noop}
          placeholder="Filter sessions…"
          value=""
        />
      </div>
      <SessionFilterChips filters={filters} matched={matched} onChange={setFilters} projects />
      {note}
      <TreeLookContext
        value={{ archive, currentRow, expanded: expandedSet, filtering: filters.length > 0 }}
      >
        <div className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto px-2.5 pt-0.5 pb-2">
          <div className="flex min-h-7 min-w-0 shrink-0 items-center">
            <SessionListGroupToggle
              collapsed={false}
              count={today ? rows.length : matched}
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
            ) : threads.length > 0 ? (
              <Threads key={`${shelf}:${foldAll}`} threads={threads} />
            ) : (
              <NoMatch onClear={() => setFilters([])} />
            )}
          </div>
        </div>
      </TreeLookContext>
    </aside>
  );
}

function NoMatch({ onClear }: { onClear: () => void }) {
  return (
    <div
      className="flex flex-col items-center gap-2 px-6 py-10 text-center"
      data-testid="draft-rail-no-match"
    >
      <p className="m-0 text-small-body text-fg">No sessions match these filters</p>
      <p className="m-0 text-eyebrow text-subtle">
        Remove a filter, or clear them all to see every session.
      </p>
      <Button className="mt-1" onClick={onClear} size="sm" type="button" variant="outline">
        Clear filters
      </Button>
    </div>
  );
}
