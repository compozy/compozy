import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";

import { Button, cn, Empty, Pill, Time } from "@compozy/ui";

import type {
  LoopGenerationProgressState,
  LoopGenerationRow,
} from "../../../lib/loop-generation-presentation";
import { formatTokenCount } from "../../../lib/loop-runs-view";

interface LoopGenerationHistoryProps extends Omit<ComponentProps<"ul">, "children"> {
  rows: readonly LoopGenerationRow[];
  onCompare?: (generation: number) => void;
  onFork?: (generation: number) => void;
}

/**
 * How the run converged, round by round.
 *
 * Scores appear only where the loop defines scoring. A loop with no gate metric
 * gets no score at all rather than a dash, because an empty column invites the
 * reader to wonder what they are missing.
 *
 * A round interrupted by a crash keeps whatever it actually recorded. Filling in
 * a completion it never reached would be the single most misleading thing this
 * view could do.
 */
const progressLabelsForLocale = (
  locale = getLocale()
): Record<LoopGenerationProgressState, string | null> => ({
  settled: null,
  "in-progress": m.loops_still_running({}, { locale }),
  partial: m.loops_partly_settled({}, { locale }),
  interrupted: m.loops_interrupted_before_it_finished({}, { locale }),
});

export function LoopGenerationHistory({
  rows,
  onCompare,
  onFork,
  className,
  ...props
}: LoopGenerationHistoryProps) {
  const locale = useLocale();

  if (rows.length === 0) {
    return (
      <Empty
        data-testid="loop-generation-history-empty"
        description={m.loops_this_run_has_not_completed_a_round_yet({}, { locale })}
        title={m.loops_no_rounds_yet({}, { locale })}
      />
    );
  }
  return (
    <ul
      className={cn("flex flex-col divide-y divide-line-soft", className)}
      data-testid="loop-generation-history"
      {...props}
    >
      {rows.map(row => {
        const progressLabel = progressLabelsForLocale(locale)[row.progressState];
        return (
          <li
            className="flex flex-wrap items-center gap-x-3 gap-y-1.5 px-4 py-3"
            data-generation={row.generation}
            data-progress={row.progressState}
            data-testid={`loop-generation-${row.generation}`}
            id={`loop-generation-${row.generation}`}
            key={row.generation}
          >
            <span className="font-mono text-mono-id text-subtle">
              {m.loops_round({}, { locale })} {row.generation}
            </span>
            <Pill tone={row.tone}>{row.outcomeLabel}</Pill>
            {row.isBest ? <Pill tone="success">{m.loops_best({}, { locale })}</Pill> : null}
            {progressLabel ? (
              <span
                className="text-form-hint text-muted-foreground"
                data-testid={`loop-generation-progress-${row.generation}`}
              >
                {progressLabel}
              </span>
            ) : null}
            {/* Only a loop that defines scoring gets a score. */}
            {row.scoreLabel ? (
              <span
                className="font-mono text-mono-id text-subtle"
                data-testid={`loop-generation-score-${row.generation}`}
              >
                {m.loops_score({}, { locale })} {row.scoreLabel}
              </span>
            ) : null}
            <span className="text-form-hint text-faint">{row.originLabel}</span>
            <span className="text-form-hint text-faint">
              {row.stepResults}{" "}
              {row.stepResults === 1
                ? m.loops_step_result({}, { locale })
                : m.loops_step_results({}, { locale })}
            </span>
            {row.tokens !== null ? (
              <span
                className="font-mono text-mono-id text-subtle"
                data-testid={`loop-generation-usage-${row.generation}`}
              >
                {formatTokenCount(row.tokens, locale)}
                {row.costLabel ? (
                  <span className="text-faint">
                    {" "}
                    · {row.costLabel} {m.loops_est({}, { locale })}
                  </span>
                ) : null}
              </span>
            ) : null}
            {row.endedAt ? (
              <span className="text-form-hint text-faint">
                <Time iso={row.endedAt} />
              </span>
            ) : null}
            <span className="ml-auto flex items-center gap-1.5">
              {onCompare ? (
                <Button
                  data-testid={`loop-generation-compare-${row.generation}`}
                  onClick={() => onCompare(row.generation)}
                  size="sm"
                  type="button"
                  variant="ghost"
                >
                  {m.loops_compare({}, { locale })}
                </Button>
              ) : null}
              {onFork ? (
                <Button
                  data-testid={`loop-generation-fork-${row.generation}`}
                  onClick={() => onFork(row.generation)}
                  size="sm"
                  type="button"
                  variant="ghost"
                >
                  {m.loops_fork_from_here({}, { locale })}
                </Button>
              ) : null}
            </span>
          </li>
        );
      })}
    </ul>
  );
}
