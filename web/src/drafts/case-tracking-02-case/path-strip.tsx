/** The whole path in one block, so it reads before any scroll. Each stop moves to its chapter. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import { number } from "../case-tracking-shared/format";
import { outcomeCount, pathTitle, stepLabel } from "../case-tracking-shared/labels";
import { EvidenceLine, OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case } from "../case-tracking-shared/model";
import {
  badOutcomes,
  pathStops,
  stopOutcomes,
  type PathStop,
} from "../case-tracking-shared/selectors";
import { outcomeOf } from "../case-tracking-shared/statement";
import { useRovingRegion } from "../case-tracking-shared/use-roving-region";

/** A result that nobody's work produced has a place after the path, and no line into it. */
function Connector({ stop }: { stop: PathStop }) {
  if (stop.step.kind === "outcome" && !stop.inbound)
    return <span aria-hidden="true" className="w-4" />;
  return <EvidenceLine evidence={stop.inbound?.evidence ?? "unknown"} />;
}

export function PathStrip({ data, onJump }: { data: Case; onJump: (stepId: string) => void }) {
  const locale = useLocale();
  const { ref, onKeyDown } = useRovingRegion<HTMLElement>();
  return (
    <nav
      aria-label={m.cases_strip_label({}, { locale })}
      className="flex flex-col gap-1 rounded-lg bg-sunken px-2.5 pt-2.5 pb-1.5"
      onKeyDown={onKeyDown}
      ref={ref}
    >
      <span className="px-1.5 text-xs text-muted-foreground">
        {pathTitle(data.path_kind, locale)}
      </span>
      <ol className="m-0 flex list-none flex-wrap items-center p-0">
        {pathStops(data).map((stop, index) => (
          <li className="flex min-w-0 max-w-full items-center" key={stop.step.id}>
            {index > 0 ? <Connector stop={stop} /> : null}
            <button
              className="flex min-h-9 min-w-0 items-center gap-1.5 rounded-md px-1.5 text-left text-small-body font-medium text-fg outline-none transition-colors duration-fast hover:bg-surface-2 focus-visible:shadow-focus-ring"
              data-nav={`strip-${stop.step.id}`}
              onClick={() => onJump(stop.step.id)}
              type="button"
            >
              <StepFace result={outcomeOf(data, stop.step)} size={20} step={stop.step} />
              <span className="min-w-0 wrap-anywhere">{stepLabel(data, stop.step, locale)}</span>
              {badOutcomes(stopOutcomes(data, stop)).map(({ status, count }) => (
                <span
                  className="inline-flex items-center gap-0.5 text-xs font-normal text-muted-foreground tabular-nums"
                  key={status}
                  title={outcomeCount(status, count, locale)}
                >
                  <OutcomeMark className="size-3" status={status} />
                  <span aria-hidden="true">{number(count, locale)}</span>
                  <span className="sr-only">{outcomeCount(status, count, locale)}</span>
                </span>
              ))}
            </button>
          </li>
        ))}
      </ol>
    </nav>
  );
}
