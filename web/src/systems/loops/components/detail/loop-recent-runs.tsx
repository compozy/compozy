import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { ChevronRight } from "@compozy/ui/icons";

import { formatRelativeTime, Time, useRelativeTick } from "@compozy/ui";

import { useNowTick } from "../../hooks/use-now-tick";
import { loopStatusLabel } from "../../lib/loop-formatters";
import { formatClockDuration, runElapsedSeconds } from "../../lib/loop-run-usage";
import type { LoopRun } from "../../types";
import { LoopStatusMark } from "../loop-status-mark";
import { RECENT_RUN_ROW_CLASS, RECENT_RUNS_CLASS } from "./loop-recent-runs-classes";
import { useWindowBindingSearch } from "@/systems/workspace";

interface LoopRecentRunsProps {
  runs: readonly LoopRun[];
}

/**
 * Recent runs of one Loop as a compact row list: status, when it started, and how
 * long it ran. Run ids, rounds, and scores live on the run page each row opens.
 */
export function LoopRecentRuns({ runs }: LoopRecentRunsProps) {
  const locale = useLocale();

  const bindingSearch = useWindowBindingSearch();
  const nowMs = useNowTick(runs.some(run => run.status === "running"));
  const startedNow = useRelativeTick(runs[0]?.created_at ?? "");

  if (runs.length === 0) {
    return (
      <div
        className="rounded-lg bg-sunken px-4 py-6 text-center text-small-body text-subtle"
        data-testid="loop-recent-runs-empty"
      >
        {m.loops_this_loop_has_not_run_yet({}, { locale })}
      </div>
    );
  }
  return (
    <div className={RECENT_RUNS_CLASS} data-testid="loop-recent-runs">
      {runs.map(run => (
        <Link
          key={run.id}
          aria-label={m.loops_value_run_started_value2(
            {
              value: loopStatusLabel(run.status, locale),
              value2: formatRelativeTime(run.created_at, startedNow, locale),
            },
            { locale }
          )}
          search={bindingSearch}
          to="/loop-runs/$runId"
          params={{ runId: run.id }}
          className={`${RECENT_RUN_ROW_CLASS} transition-colors hover:bg-surface-2`}
          data-testid="loop-recent-run-row"
          title={run.id}
        >
          <LoopStatusMark status={run.status} />
          <span className="min-w-0 truncate text-form-hint text-subtle">
            <Time iso={run.created_at} />
          </span>
          <span
            className="text-right font-mono text-mono-id tabular-nums text-faint"
            data-testid="loop-recent-run-duration"
          >
            {formatClockDuration(runElapsedSeconds(run, nowMs), locale)}
          </span>
          <ChevronRight aria-hidden="true" className="size-3.5 text-faint" />
        </Link>
      ))}
    </div>
  );
}
