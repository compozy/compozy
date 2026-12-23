/** Complete tracking: every event of the case in time order. Only noise folds, into a counted row. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlert } from "@compozy/ui/icons";
import { useSelector } from "@xstate/store-react";
import { useState } from "react";

import { Alert, AlertAction, AlertTitle, Button, Skeleton } from "@compozy/ui";

import { useCaseEvents } from "../hooks/use-case-events";
import { useEventSelection, type EventSelection } from "../hooks/use-event-selection";
import type { CaseViewModel } from "../hooks/use-case-view";
import { useRovingRegion } from "../hooks/use-roving-region";
import { foldEvents, type EventItem } from "../lib/event-folds";
import { list, day, number, plural } from "../lib/format";
import { eventLabel } from "../lib/labels";
import { caseMemory } from "../lib/view-memory";
import type { CaseEvent } from "../types";
import { GapList } from "./case-gaps";
import { EventFilter } from "./event-filter";
import { EventFoldRow } from "./event-fold-row";
import { EventRow } from "./event-row";

type Events = ReturnType<typeof useCaseEvents>;

/** A run belongs to the day of its first event. An event without a time stays with the one before. */
function byDay(items: readonly EventItem[], locale: Locale) {
  const days: { label: string; items: EventItem[] }[] = [];
  let label = "";
  for (const item of items) {
    const at = item.events[0].at;
    if (at) label = day(at, locale);
    const last = days.at(-1);
    if (last && last.label === label) last.items.push(item);
    else days.push({ label, items: [item] });
  }
  return days;
}

function EventList({
  model,
  items,
  selection,
}: {
  model: CaseViewModel;
  items: readonly EventItem[];
  selection: EventSelection;
}) {
  const locale = useLocale();
  const [openFolds, setOpenFolds] = useState<ReadonlySet<string>>(() => new Set());
  const row = (event: CaseEvent, group?: string) => (
    <EventRow
      data={model.data}
      event={event}
      group={group}
      key={event.id}
      onToggle={() => selection.toggle(event)}
      open={selection.openId === event.id}
      selected={
        (model.selectedId !== null && event.attempt_id === model.selectedId) ||
        model.pickedSteps.has(event.step_id ?? "")
      }
    />
  );
  const fold = (item: EventItem) => {
    // A run that holds the selection is open, so the selection is always in sight.
    const holds = item.events.some(event => event.id === selection.openId);
    const open = holds || openFolds.has(item.id);
    return (
      <EventFoldRow
        item={item}
        key={item.id}
        onToggle={() => {
          if (holds) selection.close();
          setOpenFolds(previous => {
            const next = new Set(previous);
            if (open) next.delete(item.id);
            else next.add(item.id);
            return next;
          });
        }}
        open={open}
      >
        {item.events.map(event => row(event, item.id))}
      </EventFoldRow>
    );
  };
  return byDay(items, locale).map(group => (
    <section aria-label={group.label} key={`${group.label}-${group.items[0]?.id}`}>
      <h3 className="m-0 px-2 pb-1 text-xs font-medium text-muted-foreground">{group.label}</h3>
      <ol className="m-0 flex list-none flex-col p-0">
        {group.items.map(item => (item.noise ? fold(item) : row(item.events[0])))}
      </ol>
    </section>
  ));
}

function LogHeader({
  read,
  kinds,
  onKinds,
}: {
  read: Events;
  kinds: readonly string[];
  onKinds: (kinds: string[]) => void;
}) {
  const locale = useLocale();
  const { total, totalUnfiltered } = read;
  return (
    <header className="flex flex-wrap items-center justify-between gap-3 px-2">
      <h2 className="m-0 text-item-title font-medium text-fg" role="status">
        {read.loading
          ? m.cases_events_label({}, { locale })
          : kinds.length === 0
            ? plural(total, m.cases_events_total_one, m.cases_events_total_other, locale)
            : m.cases_events_filtered(
                {
                  count: number(total, locale),
                  total: number(totalUnfiltered, locale),
                  hidden: number(totalUnfiltered - total, locale),
                },
                { locale }
              )}
      </h2>
      <span className="flex flex-wrap items-center gap-2">
        {kinds.length > 0 ? (
          <>
            <span className="text-xs text-muted-foreground">
              {list(
                kinds.map(kind => eventLabel(kind, locale)),
                locale
              )}
            </span>
            <Button onClick={() => onKinds([])} size="sm" type="button" variant="quiet">
              {m.cases_clear_filters({}, { locale })}
            </Button>
          </>
        ) : null}
        <EventFilter kinds={kinds} onChange={onKinds} />
      </span>
    </header>
  );
}

function ReadNotice({ read }: { read: Events }) {
  const locale = useLocale();
  if (!read.failed) return null;
  return (
    <Alert variant="destructive">
      <CircleAlert aria-hidden="true" />
      <AlertTitle>{m.cases_events_failed({}, { locale })}</AlertTitle>
      <AlertAction>
        <Button
          disabled={read.fetching}
          onClick={read.retry}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.cases_try_again({}, { locale })}
        </Button>
      </AlertAction>
    </Alert>
  );
}

/** What is between the two loaded stretches, with the way to load it. */
function Unloaded({ read }: { read: Events }) {
  const locale = useLocale();
  if (!read.hasMore) return null;
  const count = Math.max(1, Math.min(50, read.unloaded || 50));
  return (
    <div className="flex flex-wrap items-center gap-3 border-y border-dashed border-line-strong px-2 py-2 text-xs text-muted-foreground">
      <Button
        aria-disabled={read.fetching}
        onClick={() => {
          if (!read.fetching) read.loadMore();
        }}
        size="sm"
        type="button"
        variant="secondary"
      >
        {m.cases_load_more({ count: number(count, locale) }, { locale })}
      </Button>
      <span>
        {m.cases_events_loaded(
          {
            loaded: number(read.events.length + read.newest.length, locale),
            total: number(read.total, locale),
          },
          { locale }
        )}
      </span>
    </div>
  );
}

export function CaseLog({
  model,
  kinds,
  onKinds,
}: {
  model: CaseViewModel;
  kinds: readonly string[];
  onKinds: (kinds: string[]) => void;
}) {
  const locale = useLocale();
  const { data } = model;
  const read = useCaseEvents(data.id, kinds);
  const noise = useSelector(caseMemory, state => state.context.noise);
  const selection = useEventSelection(model, [...read.events, ...read.newest]);
  const { ref, onKeyDown } = useRovingRegion<HTMLElement>(selection.close);
  const items = foldEvents(data, read.events, noise, { end: read.hasMore });
  const newest = foldEvents(data, read.newest, noise, { start: read.unloaded > 0 });
  // The daemon gives the case's own start when nothing expired; only a later date is a limit.
  const from =
    read.completeFrom && Date.parse(read.completeFrom) > Date.parse(data.opened_at)
      ? read.completeFrom
      : null;
  return (
    <section
      aria-label={m.cases_events_label({}, { locale })}
      className="flex min-w-0 flex-col gap-3"
      onKeyDown={onKeyDown}
      ref={ref}
    >
      <LogHeader kinds={kinds} onKinds={onKinds} read={read} />
      <ReadNotice read={read} />
      {from ? (
        <p className="m-0 border-l-2 border-dotted border-line-focus px-3 text-small-body text-muted-foreground">
          {m.cases_events_history({ date: day(from, locale) }, { locale })}
        </p>
      ) : null}
      <GapList data={data} gaps={data.gaps} />
      {read.loading ? (
        <div aria-busy="true" aria-label={m.cases_events_loading({}, { locale })} role="status">
          <Skeleton className="h-32 w-full" />
        </div>
      ) : read.totalUnfiltered === 0 && !read.failed ? (
        <p className="m-0 px-2 text-small-body text-muted-foreground">
          {m.cases_events_empty({}, { locale })}
        </p>
      ) : null}
      <EventList items={items} model={model} selection={selection} />
      <Unloaded read={read} />
      <EventList items={newest} model={model} selection={selection} />
    </section>
  );
}
