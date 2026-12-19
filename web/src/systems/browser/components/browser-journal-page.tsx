import { useEffect, useState } from "react";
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
import { journalRows, type JournalItem, type JournalRow } from "./browser-journal-rows";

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

function useJournalSelection(items: JournalItem[]) {
  const [selected, setSelected] = useState<string>();
  const [width, setWidth] = useState(420);
  const index = items.findIndex(i => i.entry.id === selected);
  const item = items[index];
  useEffect(() => {
    if (!item) return;
    function move(event: KeyboardEvent) {
      if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
      if (
        event.target instanceof HTMLElement &&
        event.target.closest("input,textarea,[contenteditable=true]")
      )
        return;
      const next = items[index + (event.key === "ArrowDown" ? 1 : -1)];
      if (!next) return;
      event.preventDefault();
      setSelected(next.entry.id);
    }
    document.addEventListener("keydown", move);
    return () => document.removeEventListener("keydown", move);
  }, [index, item, items]);
  return { item, setSelected, width, setWidth };
}
function JournalContent(props: JournalProps) {
  const { items, filters, tabs, lockedTab, onChange } = props;
  const { item, setSelected, width, setWidth } = useJournalSelection(items);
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
      content={item && <JournalDetails item={item} actions={actions} />}
    >
      <div className="flex min-w-0 flex-1 flex-col px-5 pb-2">
        <div className="flex items-center justify-between gap-3 py-3">
          <h2 className="truncate text-body font-medium">{title}</h2>
          <Eyebrow className="shrink-0">
            {total.toLocaleString()} {total === 1 ? "entry" : "entries"} · {items[0]?.day}
          </Eyebrow>
        </div>
        <JournalTimeline {...props} actions={actions} onSelect={setSelected} />
      </div>
    </ResizableDrawer>
  );
}

function useJournalRows(items: JournalItem[]) {
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => new Set());
  const [anchor, setAnchor] = useState<string>();
  const offset = anchor
    ? Math.max(
        0,
        items.findIndex(item => item.entry.id === anchor)
      )
    : 0;
  const rows = journalRows(offset ? items.slice(offset) : items, expanded);
  function toggle(id: string) {
    setExpanded(prev => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  }
  return { rows, toggle, offset, setAnchor };
}

type TimelineRow = JournalRow | { id: "footer" | "start" };
function rowHeight(row: TimelineRow) {
  if (!("item" in row)) return row.id === "start" ? 1 : 36;
  return (row.item.entry.artifact_id ? 148 : 56) + (row.heading ? 28 : 0);
}
function JournalTimeline({
  items,
  actions,
  onSelect,
  more,
  fetching,
  onMore,
  failed,
}: JournalProps & { actions: JournalActions; onSelect: (id: string) => void }) {
  const { rows, offset, toggle, setAnchor } = useJournalRows(items);
  const list = useVirtualList<TimelineRow>({
    items: [{ id: "start" }, ...rows, { id: "footer" }],
    getKey: r => r.id,
    estimateSize: rowHeight,
  });
  const [scrollTop, setScrollTop] = useState(0);
  const visible = list.virtualItems.find(r => r.end > scrollTop);
  const day = rows[Math.max(0, (visible?.index ?? 1) - 1)]?.day ?? rows.at(-1)?.day;
  const atEnd = list.visibleKeys.includes("footer");
  useEffect(() => {
    if (atEnd && more && !fetching && !failed) onMore();
  }, [atEnd, more, fetching, failed, onMore]);
  function scroll(event: React.UIEvent<HTMLDivElement>) {
    const top = event.currentTarget.scrollTop;
    setScrollTop(top);
    if (top <= 1) setAnchor(undefined);
    else if (!offset) setAnchor(items[0]?.entry.id);
  }

  return (
    <Timeline ariaLabel="Journal" className="min-h-0 flex-1">
      <li className="relative flex min-h-0 flex-1 flex-col">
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
              <div style={{ height: rowHeight(row) }}>
                {row.heading && <Eyebrow className="block h-7 bg-canvas py-1">{row.day}</Eyebrow>}
                <JournalEvent row={row} {...actions} onSelect={onSelect} onToggle={toggle} />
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
