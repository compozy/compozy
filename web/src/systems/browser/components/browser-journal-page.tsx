import { useEffect, useEffectEvent, useState } from "react";
import { useJournalRows, useJournalSelection } from "../hooks/use-browser-journal-view";
import {
  Alert,
  AlertTitle,
  Button,
  Empty,
  Eyebrow,
  ListingRowSkeleton,
  ResizableDrawer,
  Timeline,
  VirtualList,
  useVirtualList,
} from "@compozy/ui";
import { AlertCircle, History, SearchX } from "@compozy/ui/icons";
import { JournalToolbar, type ToolbarProps } from "./browser-journal-toolbar";
import { JournalDetails, JournalEvent, type JournalActions } from "./browser-journal-event";
import type { JournalItem, JournalRow } from "./browser-journal-rows";

export interface JournalProps extends ToolbarProps, JournalActions {
  items: JournalItem[];
  total?: number;
  loading?: boolean;
  failed?: boolean;
  fetching?: boolean;
  more?: boolean;
  onStart?: () => void;
  onMore: () => void;
  onRetry: () => void;
}

export function BrowserJournalPage(props: JournalProps) {
  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-canvas">
      <JournalToolbar {...props} />
      {props.failed && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>The journal could not load.</AlertTitle>
          <Button
            size="sm"
            className="justify-self-start"
            variant="secondary"
            onClick={props.onRetry}
          >
            Retry
          </Button>
        </Alert>
      )}
      {props.loading ? (
        <Timeline ariaLabel="Loading Journal" className="mx-6">
          <li>
            <ListingRowSkeleton count={8} />
          </li>
        </Timeline>
      ) : props.items.length ? (
        <JournalContent key={JSON.stringify(props.filters)} {...props} />
      ) : (
        !props.failed && <JournalEmpty {...props} />
      )}
    </div>
  );
}

function JournalEmpty({ lockedTab, filters, onChange, onStart }: JournalProps) {
  const filtered = Object.entries(filters).some(
    ([name, value]) => value && !(name === "tab_id" && lockedTab)
  );
  if (filtered)
    return (
      <Empty
        icon={SearchX}
        title="No matching entries"
        action={
          <Button
            size="sm"
            variant="secondary"
            onClick={() => onChange(lockedTab ? { tab_id: filters.tab_id } : {})}
          >
            Clear filters
          </Button>
        }
      />
    );
  return (
    <Empty
      icon={History}
      title="No journal entries yet"
      description="The journal records what agents and you do in tabs."
      action={
        onStart && (
          <Button size="sm" onClick={onStart}>
            Open Browser
          </Button>
        )
      }
    />
  );
}

function JournalContent(props: JournalProps) {
  const { items, filters, tabs, lockedTab, onChange } = props;
  const timeline = useJournalRows(items);
  const visible = timeline.rows.flatMap(row => (row.run ? [] : [row.item]));
  const { item, setSelected, width, setWidth, bindDrawer } = useJournalSelection(visible);
  const title = filters.tab_id
    ? (tabs.find(t => t.value === filters.tab_id)?.label ?? items[0]?.tab)
    : "All tabs";
  const total = props.total ?? items.length;
  const actions: JournalActions = {
    ...props,
    onSelectTab: lockedTab ? undefined : tab_id => onChange({ ...filters, tab_id }),
  };
  return (
    <ResizableDrawer
      open={Boolean(item)}
      onOpenChange={open => {
        if (!open) setSelected(undefined);
      }}
      width={width}
      onWidthChange={setWidth}
      inlineBreakpoint={840}
      breakpointBasis="container"
      title="Entry details"
      content={item && <JournalDetails ref={bindDrawer} item={item} actions={actions} />}
    >
      <div className="flex min-w-0 flex-1 flex-col px-5 pb-2">
        <div className="flex items-center justify-between gap-3 py-3">
          <h2 className="truncate text-body font-medium">{title}</h2>
          <Eyebrow className="shrink-0">
            {total.toLocaleString()}
            {props.more && props.total == null ? "+" : ""}{" "}
            {total === 1 && !props.more ? "entry" : "entries"} · {items[0]?.day}
          </Eyebrow>
        </div>
        <JournalTimeline
          {...props}
          timeline={timeline}
          selected={item?.entry.id}
          actions={actions}
          onSelect={setSelected}
        />
      </div>
    </ResizableDrawer>
  );
}

type TimelineRow = JournalRow | { id: "footer" | "start" };
function rowHeight(row: TimelineRow) {
  if (!("item" in row)) return row.id === "start" ? 1 : 36;
  return (row.item.entry.artifact_id ? 148 : 56) + (row.heading ? 28 : 0);
}
function JournalTimeline({
  items,
  timeline,
  selected,
  actions,
  onSelect,
  more,
  fetching,
  onMore,
  failed,
}: JournalProps & {
  timeline: ReturnType<typeof useJournalRows>;
  selected?: string;
  actions: JournalActions;
  onSelect: (id: string) => void;
}) {
  const { rows, offset, toggle, setAnchor } = timeline;
  const list = useVirtualList<TimelineRow>({
    items: [{ id: "start" }, ...rows, { id: "footer" }],
    getKey: r => r.id,
    estimateSize: rowHeight,
  });
  const reveal = useEffectEvent((id: string) => list.scrollToKey(id, "auto"));
  useEffect(() => {
    if (selected) reveal(selected);
  }, [selected]);
  const atEnd = list.visibleKeys.includes("footer");
  const loadOlder = useEffectEvent(onMore);
  useEffect(() => {
    if (atEnd && more && !fetching && !failed) loadOlder();
  }, [atEnd, more, fetching, failed]);
  const [scrollTop, setScrollTop] = useState(0);
  const visible = list.virtualItems.find(r => r.end > scrollTop);
  const day = rows[Math.max(0, (visible?.index ?? 1) - 1)]?.day ?? rows.at(-1)?.day;
  function scroll(event: React.UIEvent<HTMLDivElement>) {
    const top = event.currentTarget.scrollTop;
    setScrollTop(top);
    if (top <= 1) setAnchor(undefined);
    else if (!offset) setAnchor(items[0]?.entry.id);
  }

  return (
    <Timeline ariaLabel="Journal" className="min-h-0 flex-1">
      <li role="presentation" className="relative flex min-h-0 flex-1 flex-col">
        {offset > 0 && (
          <Button
            size="sm"
            variant="secondary"
            className="absolute top-1 z-20 self-center rounded-full shadow-pop"
            onClick={() => {
              setAnchor(undefined);
              list.scrollToKey("start", "start");
            }}
          >
            {offset} new {offset === 1 ? "entry" : "entries"}
          </Button>
        )}
        <VirtualList
          list={list}
          className="min-h-0 flex-1"
          onScrollCapture={scroll}
          header={
            scrollTop > 28 && (
              <div className="sticky top-0 z-10 h-0">
                <Eyebrow className="block h-7 bg-canvas py-1">{day}</Eyebrow>
              </div>
            )
          }
          renderItem={row =>
            row.id === "start" ? (
              <div className="h-px" />
            ) : "item" in row ? (
              <div className="flex flex-col" style={{ height: rowHeight(row) }}>
                {row.heading && <Eyebrow className="block h-7 bg-canvas py-1">{row.day}</Eyebrow>}
                <JournalEvent
                  row={row}
                  current={row.id === selected}
                  {...actions}
                  onSelect={onSelect}
                  onToggle={toggle}
                />
              </div>
            ) : (
              <p className="px-6 py-2 text-meta text-muted-foreground" role="status">
                {more ? (failed ? "" : "Loading older entries…") : "Start of the journal"}
              </p>
            )
          }
        />
      </li>
    </Timeline>
  );
}
