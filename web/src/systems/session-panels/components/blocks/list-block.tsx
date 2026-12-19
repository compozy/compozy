import { memberGroupLabel } from "../../lib/panel-member-roster";
import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { cn, Empty, Eyebrow, useVirtualList, VirtualList } from "@compozy/ui";
import { ChevronRight, ListChecks } from "@compozy/ui/icons";
import { useState } from "react";

import type { PanelBlock, PanelRow } from "../../types";
import { PanelListRow } from "./list-row";
import { waitReports } from "../../lib/panel-wait-chain";
import { WaitChain } from "./wait-chain";

type PanelRowGroup = NonNullable<PanelBlock["groups"]>[number];

interface ListRowsProps {
  blockId?: string;
  onInspect?: (row: PanelRow) => void;
}

/**
 * Above this many rows a group mounts only the rows near its viewport, so a long group (82
 * previous members) resolves its session bindings lazily.
 */
const PANEL_LIST_VIRTUAL_THRESHOLD = 40;

/** A long group mounts only the rows near its viewport. */
function VirtualRows({ rows, ...props }: ListRowsProps & { rows: readonly PanelRow[] }) {
  const list = useVirtualList({
    items: rows,
    getKey: row => row.id,
    estimateSize: row => (row.session_id ? 84 : 48),
  });
  return (
    <VirtualList
      className="max-h-[min(32rem,60vh)]"
      data-testid="panel-list-virtual"
      list={list}
      renderItem={row => <PanelListRow {...props} row={row} />}
    />
  );
}

function GroupRows({ rows, ...props }: ListRowsProps & { rows: readonly PanelRow[] }) {
  if (rows.length > PANEL_LIST_VIRTUAL_THRESHOLD) return <VirtualRows {...props} rows={rows} />;
  return (
    <div
      className={cn(
        "flex min-w-0 flex-col gap-0.5",
        props.onInspect && "divide-y divide-line-soft"
      )}
    >
      {rows.map(row => (
        <PanelListRow {...props} key={row.id} row={row} />
      ))}
    </div>
  );
}

/** A group keeps its fold state by title and first row, so reordered groups keep it too. */
function groupKey(group: PanelRowGroup): string {
  return `${group.title}:${group.rows[0]?.id ?? ""}`;
}

function PanelListHeading({
  group,
  inspect,
  collapsed,
  toggle,
}: {
  group: PanelRowGroup;
  inspect: boolean;
  collapsed: boolean;
  toggle: () => void;
}) {
  const locale = useLocale();
  if (!group.title) return null;
  if (inspect && !group.collapsed)
    return (
      <div className="flex min-h-8 items-center gap-2 px-2">
        <Eyebrow className="text-muted-foreground">{memberGroupLabel(group.title, locale)}</Eyebrow>
        <span className="text-micro text-subtle tabular-nums">
          {group.count.toLocaleString(locale)}
        </span>
      </div>
    );
  return (
    <button
      aria-expanded={!collapsed}
      className="group flex h-7 w-full items-center gap-1.5 rounded-sm px-1 text-left outline-none focus-visible:shadow-focus-ring"
      onClick={toggle}
      type="button"
    >
      <ChevronRight
        aria-hidden="true"
        className={cn(
          "size-3.5 shrink-0 text-subtle transition-transform duration-fast ease-out motion-reduce:transition-none",
          !collapsed && "rotate-90"
        )}
      />
      <Eyebrow className="text-muted-foreground group-hover:text-fg">
        {inspect ? memberGroupLabel(group.title, locale) : group.title}
        {inspect ? ` (${group.count.toLocaleString(locale)})` : null}
      </Eyebrow>
      <span className="ml-auto text-micro text-subtle tabular-nums">
        {inspect
          ? collapsed
            ? m.panels_show({}, { locale })
            : m.panels_hide({}, { locale })
          : group.count.toLocaleString(locale)}
      </span>
    </button>
  );
}

function PanelListGroup({ group, ...props }: ListRowsProps & { group: PanelRowGroup }) {
  const [collapsed, setCollapsed] = useState(() => Boolean(group.collapsed));
  return (
    <section
      className="flex min-w-0 flex-col border-t border-line-soft pt-2 first:border-t-0 first:pt-0"
      data-collapsed={collapsed || undefined}
      data-slot="panel-list-group"
    >
      <PanelListHeading
        group={group}
        inspect={Boolean(props.onInspect)}
        collapsed={collapsed}
        toggle={() => setCollapsed(previous => !previous)}
      />
      {collapsed ? null : (
        <div className="mt-0.5 min-w-0">
          <GroupRows {...props} rows={group.rows} />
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
export function ListBlock({
  block,
  onInspect,
}: {
  block: PanelBlock;
  onInspect?: ListRowsProps["onInspect"];
}) {
  const locale = useLocale();

  const groups = block.groups ?? [];
  if (groups.every(group => group.rows.length === 0 && group.count === 0)) {
    return (
      <div data-slot="panel-list-block">
        <Empty
          framed
          icon={ListChecks}
          size="compact"
          title={m.panels_no_items_yet({}, { locale })}
        />
      </div>
    );
  }
  const reports = onInspect ? null : waitReports(block);
  const list = (
    <div className="flex min-w-0 flex-col gap-2" data-slot="panel-list-block">
      {groups.map(group => (
        <PanelListGroup
          blockId={block.id}
          group={group}
          key={groupKey(group)}
          onInspect={onInspect}
        />
      ))}
    </div>
  );
  return reports ? <WaitChain reports={reports}>{list}</WaitChain> : list;
}
