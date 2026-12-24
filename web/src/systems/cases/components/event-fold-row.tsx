/** A run of noise as one row: its type, its count, and its first and last time. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight, Layers } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { cn } from "@compozy/ui";

import type { EventItem } from "../lib/event-folds";
import { clock, day, number, plural } from "../lib/format";

const TEXT = {
  repeated_signals: {
    one: m.cases_fold_repeated_one,
    other: m.cases_fold_repeated_other,
    more: m.cases_fold_repeated_more,
  },
  messages: {
    one: m.cases_fold_messages_one,
    other: m.cases_fold_messages_other,
    more: m.cases_fold_messages_more,
  },
} as const;

function foldText({ noise, events, continues }: EventItem, locale: Locale): string {
  const text = TEXT[noise ?? "messages"];
  if (continues) return text.more({ count: number(events.length, locale) }, { locale });
  return plural(events.length, text.one, text.other, locale);
}

/** The last time names its day when the run passes midnight. */
function rangeOf(from: string, to: string, locale: Locale): string {
  const end = clock(to, locale);
  return m.cases_quiet_range(
    {
      from: clock(from, locale),
      to: day(from, locale) === day(to, locale) ? end : `${day(to, locale)}, ${end}`,
    },
    { locale }
  );
}

export function EventFoldRow({
  item,
  open,
  onToggle,
  children,
}: {
  item: EventItem;
  open: boolean;
  onToggle: () => void;
  /** Every event of the run. */
  children: ReactNode;
}) {
  const locale = useLocale();
  const from = item.events[0].at;
  const to = item.events.at(-1)?.at;
  return (
    <li className="border-b border-line-soft last:border-b-0">
      <button
        aria-expanded={open}
        className="grid w-full grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 rounded-md px-2 py-3 text-left text-small-body outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring @md/case:grid-cols-[max(3rem,3.6em)_1.5rem_minmax(0,1fr)_auto]"
        data-nav={item.id}
        onClick={onToggle}
        type="button"
      >
        <time
          className="hidden pt-0.5 text-xs text-subtle tabular-nums @md/case:block"
          dateTime={from}
        >
          {from ? clock(from, locale) : null}
        </time>
        <Layers
          aria-hidden="true"
          className="mx-auto mt-0.5 hidden size-3.5 text-subtle @md/case:block"
        />
        <span className="flex min-w-0 flex-wrap items-center gap-x-2">
          <span className="text-fg-2">{foldText(item, locale)}</span>
          {from && to && !item.continues ? (
            <span className="text-xs text-subtle tabular-nums">{rangeOf(from, to, locale)}</span>
          ) : null}
        </span>
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "mt-1 size-3.5 text-subtle transition-transform duration-fast motion-reduce:transition-none",
            open && "rotate-90"
          )}
        />
      </button>
      {open ? (
        <ol className="m-0 mb-2 ml-3 list-none border-l border-line p-0 pl-2">{children}</ol>
      ) : null}
    </li>
  );
}
