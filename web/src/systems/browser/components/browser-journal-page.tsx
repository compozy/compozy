import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useEffectEvent, useState } from "react";
import { useLoadOlderEntries } from "../hooks/use-load-older-entries";
import { useJournalRows, useJournalSelection } from "../hooks/use-browser-journal-view";
import {
  Alert,
  AlertActions,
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
  resultsKey?: string;
  total?: number;
  loading?: boolean;
  failed?: boolean;
  unsupported?: boolean;
  fetching?: boolean;
  more?: boolean;
  onStart?: () => void;
  onMore: () => void;
  onRetry: () => void;
}

export function BrowserJournalPage(props: JournalProps) {
  const locale = useLocale();

  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-canvas">
      <JournalToolbar {...props} />
      {props.failed && (
        <Alert className="mx-4 mt-3 w-auto" variant="destructive">
          <AlertCircle />
          <AlertTitle>
            {props.unsupported
              ? m.browser_this_computer_does_not_support_the_selected_filters({}, { locale })
              : m.browser_the_journal_could_not_load({}, { locale })}
          </AlertTitle>
          {!props.unsupported && (
            <AlertActions className="justify-start">
              <Button size="sm" variant="secondary" onClick={props.onRetry}>
                {m.browser_retry({}, { locale })}
              </Button>
            </AlertActions>
          )}
        </Alert>
      )}
      {props.loading ? (
        <Timeline ariaLabel={m.browser_loading_journal({}, { locale })} className="mx-6">
          <li>
            <ListingRowSkeleton count={8} />
          </li>
        </Timeline>
      ) : props.items.length ? (
        <JournalContent key={props.resultsKey} {...props} />
      ) : (
        !props.failed && <JournalEmpty {...props} />
      )}
    </div>
  );
}

function JournalEmpty({ filters, onChange, onStart }: JournalProps) {
  const locale = useLocale();

  const filtered = Object.values(filters).some(Boolean);
  if (filtered)
    return (
      <Empty
        icon={SearchX}
        title={m.browser_no_matching_entries({}, { locale })}
        action={
          <Button size="sm" variant="secondary" onClick={() => onChange({})}>
            {m.browser_clear_filters({}, { locale })}
          </Button>
        }
      />
    );
  return (
    <Empty
      icon={History}
      title={m.browser_no_journal_entries_yet({}, { locale })}
      description={m.browser_the_journal_records_what_agents_and_you_do({}, { locale })}
      action={
        onStart && (
          <Button size="sm" onClick={onStart}>
            {m.browser_open_browser({}, { locale })}
          </Button>
        )
      }
    />
  );
}

function JournalContent(props: JournalProps) {
  const locale = useLocale();

  const { items, filters, tabs, onChange } = props;
  const timeline = useJournalRows(items);
  const visible = timeline.rows.flatMap(row => (row.run ? [] : [row.item]));
  const { item, setSelected, width, setWidth, bindDrawer } = useJournalSelection(visible);
  const title = filters.tab_id
    ? (tabs.find(t => t.value === filters.tab_id)?.label ?? items[0]?.tab)
    : m.browser_all_tabs({}, { locale });
  const total = props.total ?? items.length;
  const actions: JournalActions = {
    ...props,
    onSelectTab: tab_id => onChange({ ...filters, tab_id }),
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
      title={m.browser_entry_details({}, { locale })}
      content={item && <JournalDetails ref={bindDrawer} item={item} actions={actions} />}
    >
      <div className="flex min-w-0 flex-1 flex-col px-5 pb-2">
        <div className="flex items-center justify-between gap-3 py-3">
          <h2 className="truncate text-body font-medium">{title}</h2>
          <Eyebrow className="shrink-0">
            {total.toLocaleString(locale)}
            {props.more && props.total == null ? "+" : ""}{" "}
            {total === 1 && !props.more
              ? m.browser_entry({}, { locale })
              : m.browser_entries({}, { locale })}{" "}
            · {items[0]?.day}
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
  const locale = useLocale();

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
  useLoadOlderEntries(list.visibleKeys.includes("footer") && more && !fetching && !failed, onMore);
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
    <div className="relative flex min-h-0 flex-1 flex-col">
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
          {offset === 1
            ? m.browser_count_new_entry({ count: offset }, { locale })
            : m.browser_count_new_entries({ count: offset }, { locale })}
        </Button>
      )}
      <VirtualList
        list={list}
        listElement={Timeline}
        aria-label={m.browser_journal({}, { locale })}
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
              {more
                ? failed
                  ? ""
                  : m.browser_loading_older_entries({}, { locale })
                : m.browser_start_of_the_journal({}, { locale })}
            </p>
          )
        }
      />
    </div>
  );
}
