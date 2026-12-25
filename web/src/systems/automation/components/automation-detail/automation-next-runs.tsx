import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";

import { cn } from "@compozy/ui";

import type { AutomationNextRun } from "../../lib/automation-schedule-time";

/** A single upcoming fire time: faint index, relative label, absolute stamp in the schedule's zone. */
function NextRunRow({ run }: { run: AutomationNextRun }) {
  const locale = useLocale();

  return (
    <li className="flex min-h-7 flex-wrap items-center gap-x-2.5 gap-y-0.5 py-1 border-t border-line-soft text-eyebrow text-muted-foreground first:border-t-0">
      <span className="w-4 font-mono text-badge text-faint">{run.index}</span>
      <span className="min-w-21.5 font-medium text-fg">
        {run.relative}
        {run.oneTime ? m.automation_one_time({}, { locale }) : ""}
      </span>
      <span className="ms-auto text-meta text-muted-foreground tabular-nums">{run.absolute}</span>
    </li>
  );
}

interface AutomationNextRunsProps extends Omit<ComponentProps<"ol">, "children"> {
  runs: readonly AutomationNextRun[];
}

/**
 * Upcoming fire times of a schedule, shared by the detail Starts row and the
 * editor preview. Renders nothing for an empty list; the caller owns the
 * reason (Off, past, counted from turn-on).
 */
export function AutomationNextRuns({ runs, className, ...props }: AutomationNextRunsProps) {
  const locale = useLocale();

  if (runs.length === 0) return null;
  return (
    <ol
      aria-label={m.automation_next_runs({}, { locale })}
      className={cn("flex flex-col", className)}
      data-testid="automation-next-runs"
      {...props}
    >
      {runs.map(run => (
        <NextRunRow key={run.index} run={run} />
      ))}
    </ol>
  );
}
