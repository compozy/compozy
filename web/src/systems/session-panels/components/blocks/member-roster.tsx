import { Button, cn, Empty, ToggleGroup, ToggleGroupItem } from "@compozy/ui";
import { ArrowLeft, LayoutGrid, LayoutList, Users } from "@compozy/ui/icons";
import type { Ref } from "react";
import { usePanelMemberRoster } from "../../hooks/use-panel-member-roster";
import { isRosterList, memberGroupKey, PREVIOUS_MEMBERS } from "../../lib/panel-member-roster";
import type { PanelBlock } from "../../types";
import { ListBlock } from "./list-block";
import { PanelListRow } from "./list-row";
import { MemberGrid } from "./member-grid";
import type { RosterMode } from "../../hooks/use-panel-member-roster";

function MemberRosterToolbar({
  counts,
  mode,
  onMode,
  filter,
  filterGroup,
  onFilter,
  onClear,
}: {
  counts: readonly [string, number][];
  mode: RosterMode;
  onMode: (mode: RosterMode) => void;
  filter: string | null;
  filterGroup: Ref<HTMLDivElement>;
  onFilter: (group: string) => void;
  onClear: () => void;
}) {
  const legend = counts.filter(([group]) => mode === "grid" || group !== PREVIOUS_MEMBERS);
  return (
    <div className="sticky top-0 z-10 flex min-h-12 shrink-0 items-center gap-2 border-b border-line-soft bg-canvas px-4 py-2">
      <div
        aria-label="Filter members by state"
        ref={filterGroup}
        tabIndex={-1}
        className="flex min-w-0 flex-1 flex-wrap items-center gap-1 rounded-sm outline-none focus-visible:shadow-focus-ring"
        role="group"
      >
        {legend.length === 0 ? (
          <span className="px-1 text-micro text-subtle">No live members</span>
        ) : null}
        {legend.length > 0 ? (
          <Button
            size="xs"
            type="button"
            variant={filter === null ? "secondary" : "quiet"}
            aria-pressed={filter === null}
            onClick={onClear}
          >
            All
          </Button>
        ) : null}
        {legend.map(([group, count]) => {
          const key = memberGroupKey(group);
          return (
            <Button
              aria-pressed={filter === key}
              className="max-w-full"
              size="xs"
              variant={filter === key ? "secondary" : "quiet"}
              key={key}
              onClick={() => onFilter(key)}
              type="button"
            >
              <span className="truncate">{group}</span>
              <span className={cn("tabular-nums", filter !== key && "text-subtle")}>{count}</span>
            </Button>
          );
        })}
      </div>
      <ToggleGroup
        aria-label="Member view"
        className="shrink-0"
        multiple={false}
        onValueChange={([view]) => {
          if (view === "list" || view === "grid") onMode(view);
        }}
        size="sm"
        value={[mode]}
      >
        <ToggleGroupItem aria-label="List view" value="list">
          <LayoutList aria-hidden="true" />
        </ToggleGroupItem>
        <ToggleGroupItem aria-label="Grid view" disabled={counts.length === 0} value="grid">
          <LayoutGrid aria-hidden="true" />
        </ToggleGroupItem>
      </ToggleGroup>
    </div>
  );
}

/** A tab whose lists set the `roster` hint draws them in either presentation. */
export function MemberRoster({ blocks }: { blocks: readonly PanelBlock[] }) {
  const roster = usePanelMemberRoster(blocks);
  const { renderBlocks, lists, cells, counts, selected, view, filter, backButton, inspect, back } =
    roster;
  const siblings = blocks.filter(block => !isRosterList(block));
  return (
    <div className="-mx-4 -my-3 flex min-h-0 min-w-0 flex-1 flex-col">
      <div className="min-h-0" hidden={Boolean(selected)}>
        <MemberRosterToolbar
          counts={counts}
          filter={filter}
          filterGroup={roster.filterGroup}
          mode={view}
          onFilter={roster.toggleFilter}
          onClear={roster.clearFilter}
          onMode={roster.changeMode}
        />
        {filter && !counts.some(([group]) => memberGroupKey(group) === filter) ? (
          <Empty
            action={
              <Button onClick={roster.clearFilter} size="xs" variant="secondary">
                Show all members
              </Button>
            }
            icon={Users}
            size="compact"
            title="No members match this state"
          />
        ) : view === "grid" ? (
          <MemberGrid cells={cells} filter={filter} onInspect={inspect} />
        ) : (
          <div className="flex flex-col gap-3 px-3 py-3">
            {lists.map(block => {
              const groups = (block.groups ?? []).filter(
                group => !filter || memberGroupKey(group.title) === filter
              );
              if (groups.length === 0) return null;
              return (
                <ListBlock
                  block={{ ...block, groups }}
                  key={block.id}
                  onInspect={row => {
                    const cell = cells.find(candidate => candidate.row.id === row.id);
                    if (cell) inspect(cell);
                  }}
                />
              );
            })}
          </div>
        )}
        {view === "list" && siblings.length > 0 ? (
          <div className="flex flex-col gap-3 px-3 pb-3">{renderBlocks(siblings)}</div>
        ) : null}
      </div>
      {selected ? (
        <div className="flex min-w-0 flex-col gap-3 px-4 py-3">
          <Button
            className="self-start"
            onClick={back}
            ref={backButton}
            size="xs"
            type="button"
            variant="quiet"
          >
            <ArrowLeft aria-hidden="true" /> Members
          </Button>
          <PanelListRow
            blockId={selected.blockId}
            initiallyExpanded
            key={selected.row.id}
            row={selected.row}
          />
        </div>
      ) : null}
    </div>
  );
}
