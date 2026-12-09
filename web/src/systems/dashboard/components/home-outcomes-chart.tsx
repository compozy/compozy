import { Chart, Empty, Panel, Section } from "@compozy/ui";

import type { HomeOverview } from "../types";
import { HOME_OUTCOMES_HEADLINE_CLASS, HOME_OUTCOMES_LEGEND_CLASS } from "./home-zone-shape";

export interface HomeOutcomesChartProps {
  outcomes: HomeOverview["outcomes"];
}

const OUTCOME_SERIES = [
  { key: "completed", fill: "var(--color-success)", label: "Completed" },
  { key: "canceled", fill: "var(--color-viz-other)", label: "Canceled" },
  { key: "failed", fill: "var(--color-destructive)", label: "Failed" },
] as const;

function outcomeSeries(days: HomeOverview["outcomes"]["days"]) {
  return OUTCOME_SERIES.map(entry => ({
    label: entry.label,
    color: entry.fill,
    values: days.map(day => day[entry.key]),
  }));
}

/**
 * Zone 4a — daily run outcomes for the last 14 days. Status colors are the
 * data here (the one sanctioned signal-color use in home charts); canceled
 * stays neutral ink and separates the two hues for color-blind readers.
 */
export function HomeOutcomesChart({ outcomes }: HomeOutcomesChartProps) {
  const total = outcomes.completed + outcomes.failed + outcomes.canceled;
  const hasData = outcomes.days.some(
    day => day.completed > 0 || day.failed > 0 || day.canceled > 0
  );

  return (
    <Section
      bodyClassName="flex flex-1 flex-col"
      className="flex min-h-full flex-col"
      data-slot="home-outcomes"
      label="How work ended"
      right={<span className="text-eyebrow text-muted-foreground">Last 14 days</span>}
    >
      <Panel bodyClassName="flex flex-1 flex-col gap-3" className="flex-1">
        {hasData ? (
          <>
            <div className={HOME_OUTCOMES_HEADLINE_CLASS}>
              <span className="text-kpi-value font-semibold text-fg-strong tabular-nums">
                {Math.round(outcomes.success_pct)}%
              </span>
              <span className="text-small-body text-subtle">
                success — {outcomes.completed} of {total} runs completed
              </span>
            </div>
            <Chart
              ariaLabel={`Stacked daily bars of run outcomes for the last 14 days: ${outcomes.completed} completed, ${outcomes.failed} failed, ${outcomes.canceled} canceled`}
              className="min-h-[120px] flex-1"
              height="fill"
              kind="stacked"
              labels={outcomes.days.map(day => day.date)}
              legend={false}
              series={outcomeSeries(outcomes.days)}
            />
            <div className={HOME_OUTCOMES_LEGEND_CLASS}>
              <LegendEntry
                color="var(--color-success)"
                count={outcomes.completed}
                label="Completed"
              />
              <LegendEntry
                color="var(--color-viz-other)"
                count={outcomes.canceled}
                label="Canceled"
              />
              <LegendEntry
                color="var(--color-destructive)"
                count={outcomes.failed}
                label="Failed"
              />
            </div>
            <p className="text-micro leading-relaxed text-faint">
              Each bar counts task runs that ended that day.
            </p>
          </>
        ) : (
          <Empty
            description="Run outcomes chart here once task runs finish."
            title="No runs ended in the last 14 days"
          />
        )}
      </Panel>
    </Section>
  );
}

function LegendEntry({ color, count, label }: { color: string; count: number; label: string }) {
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden="true" className="size-2 rounded-xs" style={{ background: color }} />
      {label} <span className="text-eyebrow tabular-nums text-subtle">{count}</span>
    </span>
  );
}
