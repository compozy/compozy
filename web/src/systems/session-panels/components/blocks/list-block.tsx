import { cn, Empty, Eyebrow, useVirtualList, VirtualList } from "@compozy/ui";
import { ChevronRight, ListChecks } from "@compozy/ui/icons";
import { useState } from "react";

import type { PanelBlock, PanelRow } from "../../types";
import { PanelListRow } from "./list-row";

type PanelRowGroup = NonNullable<PanelBlock["groups"]>[number];

/**
 * Above this many rows a group mounts only the rows near its viewport, so a long group (82
 * previous members) resolves its session bindings lazily.
 */
const PANEL_LIST_VIRTUAL_THRESHOLD = 40;

/** A long group mounts only the rows near its viewport. */
function VirtualRows({ rows, blockId }: { rows: readonly PanelRow[]; blockId?: string }) {
  const list = useVirtualList({ items: rows, getKey: row => row.id, estimateSize: () => 48 });
  return (
    <VirtualList
      className="max-h-[min(32rem,60vh)]"
      data-testid="panel-list-virtual"
      list={list}
      renderItem={row => <PanelListRow blockId={blockId} row={row} />}
    />
  );
}

function GroupRows({ rows, blockId }: { rows: readonly PanelRow[]; blockId?: string }) {
  if (rows.length > PANEL_LIST_VIRTUAL_THRESHOLD)
    return <VirtualRows blockId={blockId} rows={rows} />;
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      {rows.map(row => (
        <PanelListRow blockId={blockId} key={row.id} row={row} />
      ))}
    </div>
  );
}

/** A group keeps its fold state by title and first row, so reordered groups keep it too. */
function groupKey(group: PanelRowGroup): string {
  return `${group.title}:${group.rows[0]?.id ?? ""}`;
}

function PanelListGroup({ group, blockId }: { group: PanelRowGroup; blockId?: string }) {
  const [collapsed, setCollapsed] = useState(Boolean(group.collapsed));
  return (
    <section
      className="flex min-w-0 flex-col border-t border-line-soft pt-2 first:border-t-0 first:pt-0"
      data-collapsed={collapsed || undefined}
      data-slot="panel-list-group"
    >
      {group.title ? (
        <button
          aria-expanded={!collapsed}
          className="group flex h-7 w-full items-center gap-1.5 rounded-sm px-1 text-left outline-none focus-visible:shadow-focus-ring"
          onClick={() => setCollapsed(previous => !previous)}
          type="button"
        >
          <ChevronRight
            aria-hidden="true"
            className={cn(
              "size-3.5 shrink-0 text-subtle transition-transform duration-fast ease-out motion-reduce:transition-none",
              !collapsed && "rotate-90"
            )}
          />
          <Eyebrow className="text-muted-foreground group-hover:text-fg">{group.title}</Eyebrow>
          <span className="ml-auto text-micro text-subtle tabular-nums">
            {group.count.toLocaleString()}
          </span>
        </button>
      ) : null}
      {collapsed ? null : (
        <div className="mt-0.5 min-w-0">
          <GroupRows blockId={blockId} rows={group.rows} />
        </div>
      )}
    </section>
  );
}

/**
 * `list` (`_dx.md` "Block catalog (v1)"): flat hairline groups that fold behind their count,
 * rows with nested children and an inline detail, and session-bound rows that the host fills
 * live (US-031).
 */
export function ListBlock({ block }: { block: PanelBlock }) {
  const groups = block.groups ?? [];
  if (groups.every(group => group.rows.length === 0 && group.count === 0)) {
    return (
      <div data-slot="panel-list-block">
        <Empty framed icon={ListChecks} size="compact" title="No items yet" />
      </div>
    );
  }
  return (
    <div className="flex min-w-0 flex-col gap-2" data-slot="panel-list-block">
      {groups.map(group => (
        <PanelListGroup blockId={block.id} group={group} key={groupKey(group)} />
      ))}
    </div>
  );
}
