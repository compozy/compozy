import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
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

const OUTCOME_SERIES = (locale: Locale) =>
  [
    {
      key: "finished",
      fill: "var(--color-success)",
      get label() {
        return m.dashboard_finished({}, { locale });
      },
    },
    {
      key: "canceled",
      fill: "var(--color-viz-other)",
      get label() {
        return m.dashboard_canceled({}, { locale });
      },
    },
    {
      key: "failed",
      fill: "var(--color-destructive)",
      get label() {
        return m.dashboard_failed({}, { locale });
      },
    },
  ] as const;

function outcomeSeries(days: HomeOutcomesModel["days"], locale: Locale = getLocale()) {
  return OUTCOME_SERIES(locale).map(entry => ({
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
  const locale = useLocale();

  if (status === "loading" && !outcomes.hasData) {
    return (
      <SkeletonRegion label={m.dashboard_loading_outcomes({}, { locale })}>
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
      label={m.dashboard_how_work_ended({}, { locale })}
      right={
        <span className="text-eyebrow text-muted-foreground">
          {m.dashboard_last({}, { locale })}
          {outcomes.windowDays}
          {m.dashboard_days({}, { locale })}
        </span>
      }
    >
      <Panel bodyClassName="flex flex-1 flex-col gap-3" className="flex-1">
        {status === "error" ? (
          <Empty
            data-slot="home-outcomes-error"
            description={errorMessage ?? m.dashboard_try_again_in_a_moment({}, { locale })}
            icon={AlertTriangle}
            title={m.dashboard_couldnt_load_loop_outcomes({}, { locale })}
          />
        ) : outcomes.hasData ? (
          <>
            <div className={HOME_OUTCOMES_HEADLINE_CLASS}>
              <span className="text-kpi-value font-semibold text-fg-strong tabular-nums">
                {Math.round(outcomes.successPct)}%
              </span>
              <span className="text-small-body text-subtle">
                {m.dashboard_finished_9({}, { locale })}
                {outcomes.finished}
                {m.dashboard_of({}, { locale })}
                {total}
                {m.dashboard_loop_steps({}, { locale })}
              </span>
            </div>
            <Chart
              ariaLabel={m.dashboard_stacked_daily_bars_of_loop_step_outcomes_for(
                {
                  window_days: outcomes.windowDays,
                  finished: outcomes.finished,
                  failed: outcomes.failed,
                  canceled: outcomes.canceled,
                },
                { locale }
              )}
              className="min-h-[120px] flex-1"
              height="fill"
              kind="stacked"
              labels={outcomes.days.map(day => day.date)}
              legend={false}
              series={outcomeSeries(outcomes.days, locale)}
            />
            <div className={HOME_OUTCOMES_LEGEND_CLASS}>
              <LegendEntry
                color="var(--color-success)"
                count={outcomes.finished}
                label={m.dashboard_finished({}, { locale })}
              />
              <LegendEntry
                color="var(--color-viz-other)"
                count={outcomes.canceled}
                label={m.dashboard_canceled({}, { locale })}
              />
              <LegendEntry
                color="var(--color-destructive)"
                count={outcomes.failed}
                label={m.dashboard_failed({}, { locale })}
              />
            </div>
            <p className="text-micro leading-relaxed text-faint">
              {m.dashboard_each_bar_counts_loop_steps_that_ended_that({}, { locale })}
              {outcomes.replaced > 0
                ? m.dashboard_replaced_replaced_on_retry(
                    { replaced: outcomes.replaced },
                    { locale }
                  )
                : ""}
            </p>
          </>
        ) : (
          <Empty
            description={m.dashboard_outcomes_chart_here_once_loop_steps_finish({}, { locale })}
            title={m.dashboard_no_loop_steps_ended_in_the_last_window(
              { window_days: outcomes.windowDays },
              { locale }
            )}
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
