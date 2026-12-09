import { Button, cn, Empty, ToggleGroup, ToggleGroupItem } from "@compozy/ui";
import { ArrowLeft, LayoutGrid, LayoutList, Users } from "@compozy/ui/icons";
import { usePanelMemberRoster } from "../../hooks/use-panel-member-roster";
import { memberGroupKey, PREVIOUS_MEMBERS } from "../../lib/panel-member-roster";
import type { PanelBlock } from "../../types";
import { ListBlock } from "./list-block";
import { PanelListRow } from "./list-row";
import { MemberGrid } from "./member-grid";
import type { RosterMode } from "../../hooks/use-panel-member-roster";

const GROUP_DOT: Readonly<Record<string, string>> = {
  "Needs you": "bg-attn",
  Failed: "bg-destructive",
  Stuck: "bg-destructive",
  "Failed and stuck": "bg-destructive",
  Working: "bg-fg-3",
  Waiting: "bg-viz-bar",
  "Standing by": "border border-line-strong bg-surface-2",
  [PREVIOUS_MEMBERS]: "bg-viz-other",
};

function MemberRosterToolbar({
  counts,
  mode,
  onMode,
  filter,
  onFilter,
}: {
  counts: readonly [string, number][];
  mode: RosterMode;
  onMode: (mode: RosterMode) => void;
  filter: string | null;
  onFilter: (group: string) => void;
}) {
  const legend = counts.filter(([group]) => mode === "grid" || group !== PREVIOUS_MEMBERS);
  return (
    <div className="sticky top-0 z-10 flex h-10 shrink-0 items-center gap-1.5 border-b border-line bg-canvas px-3">
      <div
        aria-label="Filter members by state"
        className="flex min-w-0 flex-1 gap-0.5 overflow-x-auto [scrollbar-width:none]"
        role="group"
      >
        {legend.length === 0 ? (
          <span className="px-1 text-micro text-subtle">No live members</span>
        ) : null}
        {legend.map(([group, count]) => {
          const key = memberGroupKey(group);
          return (
            <button
              aria-pressed={filter === key}
              className={cn(
                "inline-flex h-6 shrink-0 items-center gap-1 rounded-sm px-1 text-micro whitespace-nowrap text-muted-foreground outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring",
                filter === key && "bg-selected text-fg-strong",
                filter && filter !== key && "opacity-60"
              )}
              key={key}
              onClick={() => onFilter(key)}
              type="button"
            >
              <span aria-hidden="true" className={cn("size-1.5 rounded-pill", GROUP_DOT[group])} />
              <span className="tabular-nums">{count}</span> {group.toLowerCase()}
            </button>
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

/** The Swarm Members tab arranges its existing list blocks in either presentation. */
export function MemberRoster({ blocks }: { blocks: readonly PanelBlock[] }) {
  const roster = usePanelMemberRoster(blocks);
  const { renderBlocks, lists, cells, counts, selected, view, filter, backButton, inspect, back } =
    roster;
  return (
    <div className="-mx-4 -my-3 flex min-h-0 min-w-0 flex-1 flex-col">
      <div className="min-h-0" hidden={Boolean(selected)}>
        <MemberRosterToolbar
          counts={counts}
          filter={filter}
          mode={view}
          onFilter={roster.toggleFilter}
          onMode={roster.changeMode}
        />
        {view === "grid" ? (
          <MemberGrid cells={cells} filter={filter} onInspect={inspect} />
        ) : (
          <div className="flex flex-col gap-2 px-3 py-2">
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
            ) : null}
            {renderBlocks(blocks.filter(block => block.type !== "list" || !block.id))}
          </div>
        )}
      </div>
      {selected ? (
        <div className="flex min-w-0 flex-col gap-2 px-3 py-2">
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
