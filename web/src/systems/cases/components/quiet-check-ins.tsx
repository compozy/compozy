/** The heartbeats of one open group, or of one source that failed, from the check-ins read, in pages. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useRef } from "react";

import { Button, cn, Skeleton } from "@compozy/ui";

import type { QuietRowsQuery } from "../adapters/quiet-api";
import { clock, day, number } from "../lib/format";
import { QUIET_PAGE, quietRowsOptions } from "../lib/query-options";
import type { QuietCheckIn } from "../types";
import { QuietError } from "./quiet-placeholders";

/** Heartbeats under their day in the reader's time zone, newest first. */
function byDay(rows: readonly QuietCheckIn[], label: (iso: string) => string) {
  const days = new Map<string, QuietCheckIn[]>();
  for (const row of rows) {
    const key = label(row.created_at);
    const items = days.get(key);
    if (items) items.push(row);
    else days.set(key, [row]);
  }
  return [...days];
}

export function QuietCheckIns({
  instanceId,
  filter,
  total,
}: {
  instanceId: string;
  filter: Omit<QuietRowsQuery, "cursor" | "limit">;
  /** How many heartbeats the count that opened this list promised. */
  total: number;
}) {
  const locale = useLocale();
  const list = useRef<HTMLDivElement>(null);
  const read = useInfiniteQuery(quietRowsOptions(instanceId, filter));
  if (read.isPending) {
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
  const rows = read.data?.pages.flatMap(page => page.check_ins) ?? [];
  const retry = () => void (rows.length > 0 ? read.fetchNextPage() : read.refetch());
  const showMore = async () => {
    const next = await read.fetchNextPage();
    // The button leaves with the last page, and the focus must not leave with it.
    if (!next.hasNextPage && !next.isError) list.current?.focus();
  };
  return (
    <div
      aria-label={m.cases_quiet_times({}, { locale })}
      className="flex flex-col gap-3 rounded-md outline-none focus-visible:shadow-focus-ring"
      ref={list}
      role="group"
      tabIndex={-1}
    >
      {byDay(rows, iso => day(iso, locale)).map(([label, items]) => (
        <div className="flex flex-col gap-1" key={label}>
          <span className="text-xs font-medium text-fg-2">{label}</span>
          <ol
            aria-label={label}
            className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(3em,1fr))] gap-x-2 gap-y-1 p-0 text-xs text-muted-foreground tabular-nums"
          >
            {items.map(row => (
              <li className={cn(row.called_model && "col-span-full text-fg-2")} key={row.id}>
                <time dateTime={row.created_at}>{clock(row.created_at, locale)}</time>
                {row.called_model ? (
                  <span className="pl-3">{m.cases_quiet_called_model({}, { locale })}</span>
                ) : null}
              </li>
            ))}
          </ol>
        </div>
      ))}
      {read.isError ? <QuietError onRetry={retry} /> : null}
      {read.hasNextPage && !read.isError ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <Button
            disabled={read.isFetchingNextPage}
            onClick={() => void showMore()}
            size="sm"
            type="button"
            variant="secondary"
          >
            {m.cases_load_more(
              { count: number(Math.max(1, Math.min(QUIET_PAGE, total - rows.length)), locale) },
              { locale }
            )}
          </Button>
          <span role="status">
            {m.cases_loaded_of(
              { loaded: number(rows.length, locale), total: number(total, locale) },
              { locale }
            )}
          </span>
        </div>
      ) : null}
    </div>
  );
}
