import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";

import { Metric, MetricGrid, SkeletonText, Sparkline, type MetricGridColumns } from "@compozy/ui";

import { formatHomeTokens } from "../lib/home-formatters";
import type { HomeFinishedTodayModel, HomeOverview } from "../types";
import { HOME_KPI_LABELS, HOME_KPI_SPARKLINE_HEIGHT, homeUsageLabel } from "./home-zone-shape";

export interface HomeKpiStripProps {
  overview: HomeOverview;
  /** `null` when the live-work reads failed: the tile prints a dash and never a zero. */
  workingNowTotal: number | null;
  workingNowDetail: string;
  /** True when live Loops are running and no live sessions are; directs Working now to Loop runs. */
  workingNowLoopsOnly?: boolean;
  /**
   * The live-work reads have not answered yet: the Working now tile waits in text blocks instead
   * of claiming zero. The Working now zone below carries the one loading status.
   */
  workingNowLoading?: boolean;
  /**
   * True only when nothing waits and Needs you answered cleanly: the empty Needs you tile shows
   * only when nothing waits, otherwise the Needs you zone sits right above.
   */
  showEmptyNeedsYou?: boolean;
  /** Today's finished sessions and Loop steps; falls back to `overview.today` when omitted. */
  finishedToday?: HomeFinishedTodayModel;
}

function finishedDetail(finished: HomeFinishedTodayModel, locale: Locale = getLocale()): string {
  const parts: string[] = [];
  if (!finished.sessionsKnown) {
    parts.push(m.dashboard_sessions_unavailable({}, { locale }));
  } else if (finished.sessions > 0) {
    parts.push(
      finished.sessions === 1
        ? m.dashboard_one_sessions({}, { locale })
        : m.dashboard_many_sessions({ count: finished.sessions }, { locale })
    );
  }
  if (!finished.loopsKnown) {
    parts.push(m.dashboard_loop_steps_unavailable({}, { locale }));
  } else if (finished.loopSteps > 0) {
    parts.push(
      finished.loopSteps === 1
        ? m.dashboard_one_steps({}, { locale })
        : m.dashboard_many_steps({ count: finished.loopSteps }, { locale })
    );
  }
  if (finished.loopsKnown && finished.failed > 0) {
    parts.push(m.dashboard_failed_failed({ failed: finished.failed }, { locale }));
  }
  return parts.length > 0 ? parts.join(" · ") : m.dashboard_nothing_ended_yet({}, { locale });
}

function usageCostDetail(overview: HomeOverview, locale: Locale = getLocale()): string {
  const cost = overview.usage.estimated_cost;
  if (cost === undefined || cost === null) {
    return overview.usage.cost_status === "included"
      ? m.dashboard_cost_included_in_plan({}, { locale })
      : m.dashboard_cost_unavailable({}, { locale });
  }
  return m
    .dashboard_value_value_1_estimated(
      {
        value: cost.toLocaleString(getLocale(), {
          minimumFractionDigits: 2,
          maximumFractionDigits: 2,
          useGrouping: false,
        }),
        value_1: String(overview.usage.cost_currency ?? ""),
      },
      { locale }
    )
    .trimEnd();
}

function resolveKpiStripModel(
  overview: HomeOverview,
  finishedToday: HomeFinishedTodayModel | undefined,
  showEmptyNeedsYou: boolean
) {
  const finished: HomeFinishedTodayModel = finishedToday ?? {
    sessions: overview.today.sessions_finished,
    loopSteps: overview.today.runs_completed,
    failed: overview.today.runs_failed,
    sessionsKnown: true,
    loopsKnown: true,
    loading: false,
  };
  const finishedTotal = finished.sessions + finished.loopSteps;
  const showFinishedToday =
    finished.loading ||
    finishedTotal > 0 ||
    finished.failed > 0 ||
    !finished.sessionsKnown ||
    !finished.loopsKnown;
  const columns = (2 +
    (showEmptyNeedsYou ? 1 : 0) +
    (showFinishedToday ? 1 : 0)) as MetricGridColumns;
  const finishedTo: "/loop-runs" | "/sessions" =
    finished.sessions === 0 && (finished.loopSteps > 0 || finished.failed > 0)
      ? "/loop-runs"
      : "/sessions";
  const usageValues = overview.usage.days.map(day => day.tokens);

  return {
    finished,
    finishedTotal,
    showFinishedToday,
    columns,
    finishedTo,
    usageValues,
    hasUsageSparkline: usageValues.some(value => value > 0),
  };
}

// A linked tile lifts its own card on hover — the wrapping link has no fill of its own.
const KPI_LINK_METRIC =
  "h-full [&_[data-slot=metric-subtext]]:whitespace-normal transition-colors duration-fast group-hover/kpi:bg-surface-2 group-focus-visible/kpi:bg-surface-2";
const KPI_LINK_CLASS =
  "group/kpi min-w-0 rounded-lg focus-visible:shadow-focus-ring focus-visible:outline-none";

function HomeFinishedTodayTile({
  finished,
  total,
  to,
}: {
  finished: HomeFinishedTodayModel;
  total: number;
  to: "/loop-runs" | "/sessions";
}) {
  const locale = useLocale();

  return (
    <Link className={KPI_LINK_CLASS} to={to}>
      <Metric
        className={KPI_LINK_METRIC}
        label={HOME_KPI_LABELS.finishedToday({}, { locale })}
        subtext={
          finished.loading ? <SkeletonText className="w-28" /> : finishedDetail(finished, locale)
        }
        value={finished.loading ? <SkeletonText className="w-12" /> : total}
      />
    </Link>
  );
}

/**
 * Zone 2 — at-a-glance counters. Needs you appears as a tile only while nothing
 * waits (otherwise its list sits right above). Finished today counts sessions
 * and Loop steps and leaves when nothing ended today, giving its room to the
 * remaining tiles.
 */
export function HomeKpiStrip({
  overview,
  workingNowTotal,
  workingNowDetail,
  workingNowLoopsOnly = false,
  workingNowLoading = false,
  showEmptyNeedsYou = false,
  finishedToday,
}: HomeKpiStripProps) {
  const locale = useLocale();

  const model = resolveKpiStripModel(overview, finishedToday, showEmptyNeedsYou);

  return (
    <MetricGrid columns={model.columns} data-slot="home-kpi-strip">
      <Link className={KPI_LINK_CLASS} to={workingNowLoopsOnly ? "/loop-runs" : "/sessions"}>
        <Metric
          className={KPI_LINK_METRIC}
          label={HOME_KPI_LABELS.workingNow({}, { locale })}
          subtext={workingNowLoading ? <SkeletonText className="w-28" /> : workingNowDetail}
          value={workingNowLoading ? <SkeletonText className="w-12" /> : (workingNowTotal ?? "—")}
        />
      </Link>
      {showEmptyNeedsYou ? (
        <div className="min-w-0 rounded-lg" data-slot="home-kpi-needs-you">
          <Metric
            className="h-full"
            label={HOME_KPI_LABELS.needsYou({}, { locale })}
            subtext={m.dashboard_nothing_waiting({}, { locale })}
            value={0}
          />
        </div>
      ) : null}
      {model.showFinishedToday ? (
        <HomeFinishedTodayTile
          finished={model.finished}
          to={model.finishedTo}
          total={model.finishedTotal}
        />
      ) : null}
      <div className="min-w-0 rounded-lg" data-slot="home-kpi-usage">
        <Metric
          className="h-full [&_[data-slot=metric-value-row]]:flex-wrap [&_[data-slot=metric-subtext]]:whitespace-normal"
          label={homeUsageLabel(overview.usage.window_days, locale)}
          subtext={usageCostDetail(overview, locale)}
          detail={
            model.hasUsageSparkline ? (
              <Sparkline
                ariaLabel={m.dashboard_tokens_per_day_over_the_last_window_days(
                  { window_days: overview.usage.window_days },
                  { locale }
                )}
                className="w-16"
                height={HOME_KPI_SPARKLINE_HEIGHT}
                values={model.usageValues}
              />
            ) : undefined
          }
          value={formatHomeTokens(overview.usage.total_tokens, locale)}
        />
      </div>
    </MetricGrid>
  );
}
