import { AlertTriangle } from "@compozy/ui/icons";

import { Chart, Empty, Panel, Section, SkeletonRegion } from "@compozy/ui";

import type { HomeOutcomesModel, HomeSurfaceStatus } from "../types";
import { HOME_OUTCOMES_HEADLINE_CLASS, HOME_OUTCOMES_LEGEND_CLASS } from "./home-zone-shape";
import { HomeOutcomesChartSkeleton } from "./home-zone-skeletons";

export interface HomeOutcomesChartProps {
  outcomes: HomeOutcomesModel;
  status?: HomeSurfaceStatus;
  errorMessage?: string | null;
}

const OUTCOME_SERIES = [
  { key: "finished", fill: "var(--color-success)", label: "Finished" },
  { key: "canceled", fill: "var(--color-viz-other)", label: "Canceled" },
  { key: "failed", fill: "var(--color-destructive)", label: "Failed" },
] as const;

function outcomeSeries(days: HomeOutcomesModel["days"]) {
  return OUTCOME_SERIES.map(entry => ({
    label: entry.label,
    color: entry.fill,
    values: days.map(day => day[entry.key]),
  }));
}

/**
 * Zone 4a — daily Loop step outcomes for the last 14 days from
 * `GET /api/loop-executions/summary`. Status colors are the data here;
 * canceled stays neutral ink and separates the two hues for color-blind readers.
 */
export function HomeOutcomesChart({
  outcomes,
  status = "ready",
  errorMessage,
}: HomeOutcomesChartProps) {
  if (status === "loading" && !outcomes.hasData) {
    return (
      <SkeletonRegion label="Loading outcomes">
        <HomeOutcomesChartSkeleton />
      </SkeletonRegion>
    );
  }

  const total = outcomes.finished + outcomes.failed + outcomes.canceled;

  return (
    <Section
      bodyClassName="flex flex-1 flex-col"
      className="flex min-h-full flex-col"
      data-slot="home-outcomes"
      label="How work ended"
      right={
        <span className="text-eyebrow text-muted-foreground">Last {outcomes.windowDays} days</span>
      }
    >
      <Panel bodyClassName="flex flex-1 flex-col gap-3" className="flex-1">
        {status === "error" ? (
          <Empty
            data-slot="home-outcomes-error"
            description={errorMessage ?? "Try again in a moment."}
            icon={AlertTriangle}
            title="Couldn't load Loop outcomes"
          />
        ) : outcomes.hasData ? (
          <>
            <div className={HOME_OUTCOMES_HEADLINE_CLASS}>
              <span className="text-kpi-value font-semibold text-fg-strong tabular-nums">
                {Math.round(outcomes.successPct)}%
              </span>
              <span className="text-small-body text-subtle">
                finished — {outcomes.finished} of {total} Loop steps
              </span>
            </div>
            <Chart
              ariaLabel={`Stacked daily bars of Loop step outcomes for the last ${outcomes.windowDays} days: ${outcomes.finished} finished, ${outcomes.failed} failed, ${outcomes.canceled} canceled`}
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
                count={outcomes.finished}
                label="Finished"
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
              Each bar counts Loop steps that ended that day.
              {outcomes.replaced > 0 ? ` ${outcomes.replaced} replaced on retry.` : ""}
            </p>
          </>
        ) : (
          <Empty
            description="Outcomes chart here once Loop steps finish."
            title={`No Loop steps ended in the last ${outcomes.windowDays} days`}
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
