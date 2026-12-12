import { Link } from "@tanstack/react-router";

import { Metric, MetricGrid, SkeletonText, Sparkline, type MetricGridColumns } from "@compozy/ui";

import { formatHomeTokens } from "../lib/home-formatters";
import type { HomeFinishedTodayModel, HomeOverview } from "../types";
import { HOME_KPI_LABELS, HOME_KPI_SPARKLINE_HEIGHT, homeUsageLabel } from "./home-zone-shape";

export interface HomeKpiStripProps {
  overview: HomeOverview;
  workingNowTotal: number;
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

const plural = (count: number, noun: string) => `${count} ${noun}${count === 1 ? "" : "s"}`;

function finishedDetail(finished: HomeFinishedTodayModel): string {
  const parts: string[] = [];
  if (!finished.sessionsKnown) {
    parts.push("Sessions unavailable");
  } else if (finished.sessions > 0) {
    parts.push(plural(finished.sessions, "session"));
  }
  if (!finished.loopsKnown) {
    parts.push("Loop steps unavailable");
  } else if (finished.loopSteps > 0) {
    parts.push(plural(finished.loopSteps, "Loop step"));
  }
  if (finished.loopsKnown && finished.failed > 0) {
    parts.push(`${finished.failed} failed`);
  }
  return parts.length > 0 ? parts.join(" · ") : "nothing ended yet";
}

function usageCostDetail(overview: HomeOverview): string {
  const cost = overview.usage.estimated_cost;
  if (cost === undefined || cost === null) {
    return overview.usage.cost_status === "included" ? "cost included in plan" : "cost unavailable";
  }
  return `≈ ${cost.toFixed(2)} ${overview.usage.cost_currency ?? ""} estimated`.trimEnd();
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
  return (
    <Link className={KPI_LINK_CLASS} to={to}>
      <Metric
        className={KPI_LINK_METRIC}
        label={HOME_KPI_LABELS.finishedToday}
        subtext={finished.loading ? <SkeletonText className="w-28" /> : finishedDetail(finished)}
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
  const model = resolveKpiStripModel(overview, finishedToday, showEmptyNeedsYou);

  return (
    <MetricGrid columns={model.columns} data-slot="home-kpi-strip">
      <Link className={KPI_LINK_CLASS} to={workingNowLoopsOnly ? "/loop-runs" : "/sessions"}>
        <Metric
          className={KPI_LINK_METRIC}
          label={HOME_KPI_LABELS.workingNow}
          subtext={workingNowLoading ? <SkeletonText className="w-28" /> : workingNowDetail}
          value={workingNowLoading ? <SkeletonText className="w-12" /> : workingNowTotal}
        />
      </Link>
      {showEmptyNeedsYou ? (
        <div className="min-w-0 rounded-lg" data-slot="home-kpi-needs-you">
          <Metric
            className="h-full"
            label={HOME_KPI_LABELS.needsYou}
            subtext="nothing waiting"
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
          label={homeUsageLabel(overview.usage.window_days)}
          subtext={usageCostDetail(overview)}
          detail={
            model.hasUsageSparkline ? (
              <Sparkline
                ariaLabel={`Tokens per day over the last ${overview.usage.window_days} days`}
                className="w-16"
                height={HOME_KPI_SPARKLINE_HEIGHT}
                values={model.usageValues}
              />
            ) : undefined
          }
          value={formatHomeTokens(overview.usage.total_tokens)}
        />
      </div>
    </MetricGrid>
  );
}
