/** The heartbeats of one open group, from the check-ins read, in pages. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";

import { Button, Skeleton } from "@compozy/ui";

import {
  periodRange,
  readCheckIns,
  type QuietFacts,
  type QuietPeriod,
} from "../case-tracking-shared/fixtures/quiet";
import { clock, day, number } from "../case-tracking-shared/format";
import type { CheckInRow, QuietCheckGroup } from "../case-tracking-shared/model";
import { QuietError } from "./quiet-placeholders";

const PAGE = 72;

/** Heartbeats under their day, newest first. */
function byDay(rows: readonly CheckInRow[]): [string, CheckInRow[]][] {
  const days = new Map<string, CheckInRow[]>();
  for (const row of rows) {
    const key = row.created_at.slice(0, 10);
    const items = days.get(key);
    if (items) items.push(row);
    else days.set(key, [row]);
  }
  return [...days];
}

/** The fields of the group and the period of the screen give exactly the rows of the group. */
function pageOf(group: QuietCheckGroup, period: QuietPeriod, facts: QuietFacts, cursor?: string) {
  return readCheckIns(
    {
      agent_instance_id: group.agent_instance_id,
      quiet_reason: group.reason,
      raw_reason: group.raw_reason,
      evidence: group.evidence,
      ...periodRange(period, facts),
      cursor,
      limit: PAGE,
    },
    facts
  );
}

interface GroupRead {
  group: QuietCheckGroup;
  period: QuietPeriod;
  facts: QuietFacts;
}

function CheckInTimes({ group, period, facts }: GroupRead) {
  const locale = useLocale();
  const list = useRef<HTMLDivElement>(null);
  const [pages, setPages] = useState(() => [pageOf(group, period, facts)]);
  const rows = pages.flatMap(page => page.check_ins);
  const cursor = pages.at(-1)?.next_cursor;
  const showMore = () => {
    const next = pageOf(group, period, facts, cursor);
    setPages([...pages, next]);
    // The button leaves with the last page, and the focus must not leave with it.
    if (!next.next_cursor) list.current?.focus();
  };
  return (
    <div
      aria-label={m.cases_quiet_times({}, { locale })}
      className="flex flex-col gap-3 rounded-md outline-none focus-visible:shadow-focus"
      ref={list}
      role="group"
      tabIndex={-1}
    >
      {byDay(rows).map(([key, items]) => (
        <div className="flex flex-col gap-1" key={key}>
          <span className="text-xs font-medium text-fg-2">{day(key, locale)}</span>
          <ol
            aria-label={day(key, locale)}
            className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(3em,1fr))] gap-x-2 gap-y-1 p-0 text-xs text-muted-foreground tabular-nums"
          >
            {items.map(row => (
              <li key={row.id}>
                <time dateTime={row.created_at}>{clock(row.created_at, locale)}</time>
              </li>
            ))}
          </ol>
        </div>
      ))}
      {cursor ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <Button onClick={showMore} size="sm" type="button" variant="secondary">
            {m.cases_load_more(
              { count: number(Math.min(PAGE, group.count - rows.length), locale) },
              { locale }
            )}
          </Button>
          <span role="status">
            {m.cases_loaded_of(
              { loaded: number(rows.length, locale), total: number(group.count, locale) },
              { locale }
            )}
          </span>
        </div>
      ) : null}
    </div>
  );
}

export function QuietCheckIns({
  group,
  period,
  facts,
  read,
}: GroupRead & { read?: "loading" | "error" }) {
  const locale = useLocale();
  const [retried, setRetried] = useState(false);
  if (read === "loading") {
    return (
      <div
        aria-busy="true"
        aria-label={m.cases_quiet_loading({}, { locale })}
        className="flex flex-col gap-2"
        role="status"
      >
        <Skeleton className="h-3.5 w-24" />
        <Skeleton className="h-3.5 w-full" />
        <Skeleton className="h-3.5 w-2/3" />
      </div>
    );
  }
  if (read === "error" && !retried) return <QuietError onRetry={() => setRetried(true)} />;
  return <CheckInTimes facts={facts} group={group} period={period} />;
}
