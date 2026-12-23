/** Facts of the header that not every case has: other results, a batch, a signal that returned. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpRight, Layers, RotateCcw } from "@compozy/ui/icons";

import { Button, Popover, PopoverContent, PopoverTrigger } from "@compozy/ui";

import { clock, day, plural } from "../case-tracking-shared/format";
import { outcomeLabel, statedBy } from "../case-tracking-shared/labels";
import { CaseStateLabel } from "../case-tracking-shared/marks";
import type { Case } from "../case-tracking-shared/model";

const TRIGGER =
  "h-auto min-h-6 max-w-full px-1.5 py-0.5 text-left whitespace-normal text-muted-foreground";

export function OtherResults({ data }: { data: Case }) {
  const locale = useLocale();
  const others = data.other_outcomes ?? [];
  if (others.length === 0) return null;
  return (
    <Popover>
      <PopoverTrigger
        render={<Button className={TRIGGER} size="xs" type="button" variant="quiet" />}
      >
        {plural(others.length, m.cases_other_results_one, m.cases_other_results_other, locale)}
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 max-w-[calc(100vw-2rem)]">
        <h2 className="m-0 text-small-body font-medium text-fg-strong">
          {m.cases_other_results_title({}, { locale })}
        </h2>
        <ul className="m-0 flex list-none flex-col gap-2 p-0">
          {others.map(outcome => (
            <li className="flex flex-col gap-0.5 text-small-body" key={outcome.url ?? outcome.kind}>
              {outcome.url ? (
                <a
                  className="inline-flex items-center gap-1 rounded-xs text-fg outline-none hover:underline focus-visible:shadow-focus-ring"
                  href={outcome.url}
                  rel="noreferrer"
                  target="_blank"
                >
                  {outcomeLabel(outcome, locale)}
                  <ArrowUpRight aria-hidden="true" className="size-3.5 text-subtle" />
                </a>
              ) : (
                <span className="text-fg">{outcomeLabel(outcome, locale)}</span>
              )}
              <span className="text-xs text-muted-foreground">
                {statedBy(data, outcome, locale)}
                {outcome.at ? `, ${clock(outcome.at, locale)}` : null}
              </span>
            </li>
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  );
}

/** Without a shared key each signal is its own case, and the batch is how they point at each other. */
export function BatchLink({ data }: { data: Case }) {
  const locale = useLocale();
  if (!data.batch) return null;
  return (
    <Popover>
      <PopoverTrigger
        render={<Button className={TRIGGER} size="xs" type="button" variant="quiet" />}
      >
        <Layers aria-hidden="true" />
        {plural(data.batch.signal_count, m.cases_batch_one, m.cases_batch_other, locale)}
      </PopoverTrigger>
      <PopoverContent align="start" className="w-88 max-w-[calc(100vw-2rem)]">
        <div className="flex flex-col gap-1">
          <h2 className="m-0 text-small-body font-medium text-fg-strong">
            {m.cases_batch_title({}, { locale })}
          </h2>
          <p className="m-0 text-xs text-muted-foreground">{m.cases_batch_help({}, { locale })}</p>
        </div>
        <ul className="-mx-2 my-0 flex list-none flex-col p-0">
          {data.batch.cases.map(item => (
            <li key={item.case_id}>
              <a
                className="flex flex-col gap-0.5 rounded-md px-2 py-1.5 text-small-body outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
                href={`#${item.case_id}`}
              >
                <span className="wrap-anywhere text-fg">{item.title}</span>
                <CaseStateLabel className="text-xs text-muted-foreground" state={item.state} />
              </a>
            </li>
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  );
}

/** "Seen again" is not a regression. "Came back" is: the origin had confirmed the fix (BR-04). */
export function CaseNotes({ data }: { data: Case }) {
  const locale = useLocale();
  const { seen_again, periods = [], outcome, origin } = data;
  const latest = periods.at(-1);
  const live = outcome !== undefined && data.closed_at === undefined;
  const notes = [
    seen_again
      ? plural(
          seen_again.count,
          (input, options) =>
            m.cases_seen_again_one({ ...input, time: clock(seen_again.last_at, locale) }, options),
          (input, options) =>
            m.cases_seen_again_other(
              { ...input, time: clock(seen_again.last_at, locale) },
              options
            ),
          locale
        )
      : null,
    periods.length > 1 && latest
      ? m.cases_came_back({ date: day(latest.started_at, locale) }, { locale })
      : null,
    live ? m.cases_live_after_result({}, { locale }) : null,
    origin.accessible ? null : m.cases_origin_denied_help({}, { locale }),
  ].flatMap(note => note ?? []);
  if (notes.length === 0) return null;
  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-0 text-small-body text-muted-foreground">
      {notes.map(note => (
        <li className="flex items-start gap-2" key={note}>
          {origin.accessible ? (
            <RotateCcw aria-hidden="true" className="mt-0.75 size-3.5 shrink-0 text-subtle" />
          ) : null}
          <span className="min-w-0 wrap-anywhere">{note}</span>
        </li>
      ))}
    </ul>
  );
}
