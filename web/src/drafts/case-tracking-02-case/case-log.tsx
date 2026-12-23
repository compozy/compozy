/** Complete tracking: every event of the case in time order. Only noise folds, into a counted row. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, cn, PillGroup } from "@compozy/ui";

import { clock, day, facts, number, plural } from "../case-tracking-shared/format";
import {
  eventLabel,
  outcomeLabel,
  statedBy,
  stepLabel,
  type CountedStatus,
} from "../case-tracking-shared/labels";
import { EvidenceTag, OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case, CaseEvent } from "../case-tracking-shared/model";
import { findRow } from "../case-tracking-shared/selectors";
import { useRovingRegion } from "../case-tracking-shared/use-roving-region";
import { AttemptDetail } from "./attempt-detail";
import { EventFoldRow } from "./event-fold-row";
import { foldEvents, type LogItem } from "./event-folds";
import type { Noise } from "./use-case-options";
import type { CaseViewModel } from "./use-case-view";

const EVENT_MARK: Partial<Record<CaseEvent["kind"], CountedStatus>> = {
  failed: "failed",
  rejected: "failed",
  stalled: "stalled",
  interrupted: "interrupted",
  waiting_operator: "needs_you",
};

/** A result that was withdrawn has no step on the path any more. */
const RESULT = { kind: "outcome", label: "" } as const;

/** Verbatim words of a record. A known event without any gets a sentence of its own. */
function eventText(data: Case, event: CaseEvent, locale: Locale): string | null {
  if (event.outcome) {
    const result = outcomeLabel(event.outcome, locale);
    const by = statedBy(data, event.outcome, locale);
    return facts(event.summary ? [result, by, event.summary] : [result, by]);
  }
  const signal = data.origin.signals.find(item => item.key === event.signal_key);
  if (signal) return signal.title;
  if (event.kind === "signal_collected" && data.origin.accessible) {
    const source = data.origin.label;
    return plural(
      data.batch?.signal_count ?? data.origin.signals.length,
      (input, options) => m.cases_found_signals_one({ ...input, source }, options),
      (input, options) => m.cases_found_signals_other({ ...input, source }, options),
      locale
    );
  }
  if (event.summary || event.evidence !== "unknown") return event.summary ?? null;
  const step = data.steps.find(item => item.id === event.step_id);
  const to = step ? stepLabel(data, step, locale) : "";
  return m.cases_link_unknown({ to }, { locale });
}

function EventRow({
  model,
  event,
  group,
  open,
  onToggle,
}: {
  model: CaseViewModel;
  event: CaseEvent;
  /** The run that holds the event. */
  group?: string;
  open: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();
  const { selectedId, full: data } = model;
  const step = data.steps.find(item => item.id === event.step_id);
  const row = findRow(data, event.attempt_id);
  const mark = EVENT_MARK[event.kind];
  const active = Boolean(selectedId) && event.attempt_id === selectedId;
  const text = eventText(data, event, locale);
  return (
    <li className="border-b border-line-soft last:border-b-0">
      <button
        aria-expanded={row ? open : undefined}
        className={cn(
          "grid w-full grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 rounded-md px-2 py-3 text-left text-small-body outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring disabled:cursor-default @md/case:grid-cols-[max(3rem,3.6em)_1.5rem_minmax(0,1fr)_auto]",
          active && "bg-selected"
        )}
        data-attempt={event.attempt_id}
        data-nav={event.id}
        data-nav-group={group}
        disabled={!row}
        onClick={onToggle}
        type="button"
      >
        {event.at ? (
          <time
            className="hidden pt-0.5 text-xs text-subtle tabular-nums @md/case:block"
            dateTime={event.at}
          >
            {clock(event.at, locale)}
          </time>
        ) : (
          <span aria-hidden="true" className="hidden @md/case:block" />
        )}
        <span className="hidden @md/case:block">
          {step || event.outcome ? (
            <StepFace result={event.outcome} size={20} step={step ?? RESULT} />
          ) : null}
        </span>
        <span className="flex min-w-0 flex-col gap-0.5">
          <span className="flex flex-wrap items-center gap-x-2 text-small-body">
            {event.at ? (
              <span className="text-xs text-subtle tabular-nums @md/case:hidden">
                {clock(event.at, locale)}
              </span>
            ) : null}
            {step ? (
              <span className="font-medium text-fg-strong">{stepLabel(data, step, locale)}</span>
            ) : null}
            <span className="inline-flex items-center gap-1.5 text-muted-foreground">
              {mark ? <OutcomeMark className="size-3" status={mark} /> : null}
              {eventLabel(event.kind, locale)}
            </span>
            {event.at ? null : (
              <span className="text-xs text-subtle">{m.cases_event_no_time({}, { locale })}</span>
            )}
          </span>
          {text ? <span className="text-small-body wrap-anywhere text-fg-2">{text}</span> : null}
        </span>
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "mt-1 size-3.5 text-subtle transition-transform duration-fast motion-reduce:transition-none",
            open && "rotate-90",
            !row && "invisible"
          )}
        />
      </button>
      {event.evidence === "recorded" || open ? null : (
        <div className="-mt-1.5 pb-2.5 pl-2 text-small-body @md/case:pl-[calc(max(3rem,3.6em)+3.5rem)]">
          <EvidenceTag evidence={event.evidence} />
        </div>
      )}
      {open && row ? (
        <AttemptDetail
          attempt={row.attempt}
          className="px-2 pt-1 pb-5 @md/case:pl-26"
          data={data}
          owner={event.id}
        />
      ) : null}
    </li>
  );
}

type EventFilter = "all" | "problems";

/** The time that places an event: its own, or the one of the event before it. */
function placesOf(events: readonly CaseEvent[]): ReadonlyMap<string, string> {
  let last = "";
  return new Map(
    events.map(event => {
      last = event.at ?? last;
      return [event.id, last];
    })
  );
}

/** A run belongs to the day of its first event. */
function byDay(items: readonly LogItem[], places: ReadonlyMap<string, string>, locale: Locale) {
  const days = new Map<string, LogItem[]>();
  for (const item of items) {
    const key = day(places.get(item.events[0].id) ?? "", locale);
    days.set(key, [...(days.get(key) ?? []), item]);
  }
  return [...days];
}

const NO_NOISE: ReadonlySet<Noise> = new Set();

export function CaseLog({ model }: { model: CaseViewModel }) {
  const locale = useLocale();
  const { data, selectedId } = model;
  const [filter, setFilter] = useState<EventFilter>("all");
  // The attempt that was selected in another view opens at its first event.
  const [openId, setOpenId] = useState<string | null>(
    () => data.events.find(event => event.attempt_id === selectedId)?.id ?? null
  );
  const [openFolds, setOpenFolds] = useState<ReadonlySet<string>>(() => new Set());
  const { ref, onKeyDown } = useRovingRegion<HTMLElement>(() => setOpenId(null));
  // Records that expired are not events, so the read starts at the date that the server gives.
  const from = data.events_complete_from;
  const places = placesOf(model.full.events);
  const since = (event: CaseEvent) => !from || (places.get(event.id) ?? "") >= from;
  const events = data.events.filter(since);
  const total = data.events_total ?? events.length;
  const shown =
    filter === "all"
      ? events
      : model.full.events.filter(
          event => since(event) && (EVENT_MARK[event.kind] || event.evidence === "unknown")
        );
  const hasMore = filter === "all" && events.length < total;
  const noise = filter === "all" ? model.options.noise : NO_NOISE;
  const items = foldEvents(model.full, shown, noise, hasMore);

  const eventRow = (event: CaseEvent, group?: string) => (
    <EventRow
      event={event}
      group={group}
      key={event.id}
      model={model}
      onToggle={() => {
        const closing = openId === event.id;
        setOpenId(closing ? null : event.id);
        model.select(closing ? null : (event.attempt_id ?? null));
      }}
      open={openId === event.id}
    />
  );
  const foldRow = (item: LogItem) => {
    const place = (event?: CaseEvent) => places.get(event?.id ?? "") ?? "";
    const holdsOpen = item.events.some(event => event.id === openId);
    const open = holdsOpen || openFolds.has(item.id);
    const days = byDay(foldEvents(model.full, item.events, NO_NOISE, false), places, locale);
    return (
      <EventFoldRow
        from={place(item.events[0])}
        item={item}
        key={item.id}
        onToggle={() => {
          if (holdsOpen) setOpenId(null);
          setOpenFolds(previous => {
            const next = new Set(previous);
            if (open) next.delete(item.id);
            else next.add(item.id);
            return next;
          });
        }}
        open={open}
        to={place(item.events.at(-1))}
      >
        {days.map(([label, group]) => (
          <section aria-label={label} key={label}>
            {days.length > 1 ? (
              <h4 className="m-0 px-2 pt-2 pb-1 text-xs font-medium text-muted-foreground">
                {label}
              </h4>
            ) : null}
            <ol className="m-0 flex list-none flex-col p-0">
              {group.map(({ events: [event] }) => eventRow(event, item.id))}
            </ol>
          </section>
        ))}
      </EventFoldRow>
    );
  };
  return (
    <section
      aria-label={m.cases_events_label({}, { locale })}
      className="flex min-w-0 flex-col gap-3"
      onKeyDown={onKeyDown}
      ref={ref}
    >
      <header className="flex flex-wrap items-center justify-between gap-3 px-2">
        <h2 className="m-0 text-item-title font-medium text-fg" role="status">
          {filter === "all"
            ? plural(total, m.cases_events_total_one, m.cases_events_total_other, locale)
            : m.cases_events_filtered(
                {
                  count: number(shown.length, locale),
                  total: number(total, locale),
                  hidden: number(total - shown.length, locale),
                },
                { locale }
              )}
        </h2>
        <PillGroup
          aria-label={m.cases_events_filter({}, { locale })}
          items={[
            { value: "all", label: m.cases_events_all({}, { locale }) },
            { value: "problems", label: m.cases_events_problems({}, { locale }) },
          ]}
          onChange={setFilter}
          size="sm"
          value={filter}
        />
      </header>
      {from ? (
        <p className="m-0 border-l-2 border-dotted border-line-focus px-3 text-small-body text-muted-foreground">
          {m.cases_events_history({ date: day(from, locale) }, { locale })}
        </p>
      ) : null}
      {byDay(items, places, locale).map(([label, group]) => (
        <section aria-label={label} key={label}>
          <h3 className="m-0 px-2 pb-1 text-xs font-medium text-muted-foreground">{label}</h3>
          <ol className="m-0 flex list-none flex-col p-0">
            {group.map(item => (item.noise ? foldRow(item) : eventRow(item.events[0])))}
          </ol>
        </section>
      ))}
      {hasMore ? (
        <div className="flex flex-wrap items-center gap-3 px-2 text-xs text-muted-foreground">
          <Button onClick={model.loadEvents} size="sm" type="button" variant="secondary">
            {m.cases_load_more(
              { count: number(Math.min(50, total - events.length), locale) },
              { locale }
            )}
          </Button>
          <span>
            {m.cases_events_loaded(
              { loaded: number(events.length, locale), total: number(total, locale) },
              { locale }
            )}
          </span>
        </div>
      ) : null}
    </section>
  );
}
