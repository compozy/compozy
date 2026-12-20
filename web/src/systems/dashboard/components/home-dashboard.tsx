import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { AlertTriangle } from "@compozy/ui/icons";

import { cn, DataSurface, PAGE_CONTENT_GUTTER } from "@compozy/ui";

import { AgentIdentityLabel } from "@/systems/agent/components/agent-identity-mark";

import { useHomeDashboard, type HomeDashboardModel } from "../hooks/use-home-dashboard";
import type { HomeOverview, HomeSurfaceStatus } from "../types";
import { HomeActivityFeed } from "./home-activity-feed";
import { HomeAgentsPanel } from "./home-agents-panel";
import { HomeAttentionZone } from "./home-attention-zone";
import { HomeDashboardSkeleton } from "./home-dashboard-skeleton";
import { HomeFirstRun } from "./home-first-run";
import { HomeKpiStrip } from "./home-kpi-strip";
import { HomeOutcomesChart } from "./home-outcomes-chart";
import { HomePageMeta } from "./home-page-meta";
import { HomePulseHeatmap } from "./home-pulse-heatmap";
import { HomeSystemPanel } from "./home-system-panel";
import { HomeUsageChart } from "./home-usage-chart";
import { HomeWorkingNow } from "./home-working-now";
import { HOME_BODY_CLASS, HOME_ZONE_PAIR_CLASS, HOME_ZONE_STACK_CLASS } from "./home-zone-shape";

/**
 * The 7-zone end-user home. Zone order is the design contract: page meta →
 * needs-you (only when something waits) → KPI strip (only once work exists) →
 * working-now → pulse → outcomes | usage → agents | activity → system.
 */
export interface HomeDashboardProps extends ComponentProps<"div"> {
  liveEnabled?: boolean;
  onOpenActivity?: () => void;
}

function resolveDashboardMeta(
  model: HomeDashboardModel,
  locale: Locale = getLocale()
): {
  overviewState: HomeSurfaceStatus;
  projectName: string | null;
  workspaceName: string | null;
  scopeLabel: string;
  bindItemsToOwner: boolean;
} {
  return {
    overviewState:
      model.overviewStatus === "ready" && model.overview ? "ready" : model.overviewStatus,
    projectName: model.scope.dataScope.kind === "project" ? model.activeWorkspaceName : null,
    workspaceName: model.scope.dataScope.kind === "all" ? null : model.activeWorkspaceName,
    scopeLabel: model.activeWorkspaceName ?? m.dashboard_selected_project({}, { locale }),
    bindItemsToOwner: model.scope.dataScope.kind === "all",
  };
}

function HomeOutcomesAndUsageRow({
  model,
  overview,
}: {
  model: HomeDashboardModel;
  overview: HomeOverview;
}) {
  const showOutcomes = model.outcomesStatus !== "ready" || model.outcomes.hasData;
  const usageChart = (
    <HomeUsageChart
      onWindowChange={model.setUsageWindow}
      profileAggregate={model.profileAggregate}
      usage={overview.usage}
      window={model.usageWindow}
    />
  );

  if (!showOutcomes) {
    return <div className="grid min-w-0">{usageChart}</div>;
  }

  return (
    <div className={HOME_ZONE_PAIR_CLASS}>
      <HomeOutcomesChart
        errorMessage={model.outcomesErrorMessage}
        outcomes={model.outcomes}
        status={model.outcomesStatus}
      />
      {usageChart}
    </div>
  );
}

function HomeDashboardZones({
  model,
  overview,
  liveEnabled,
  onOpenActivity,
}: {
  model: HomeDashboardModel;
  overview: HomeOverview;
  liveEnabled: boolean;
  onOpenActivity?: () => void;
}) {
  const locale = useLocale();

  const { workingNow, needsYou, agents, system } = model;
  const showEmptyNeedsYou = needsYou.total === 0 && needsYou.status === "ready";
  const workingNowLoopsOnly = workingNow.sessionCount === 0 && workingNow.loopCount > 0;

  return (
    <>
      <HomeKpiStrip
        finishedToday={model.finishedToday}
        overview={overview}
        showEmptyNeedsYou={showEmptyNeedsYou}
        workingNowDetail={workingNowDetail(workingNow.sessionCount, workingNow.loopCount, locale)}
        workingNowLoading={workingNow.status === "loading"}
        workingNowLoopsOnly={workingNowLoopsOnly}
        workingNowTotal={workingNow.total}
      />
      <HomeWorkingNow
        cards={workingNow.cards}
        errorMessage={workingNow.errorMessage}
        liveEnabled={liveEnabled}
        loopCount={workingNow.loopCount}
        loops={workingNow.loops}
        sessionCount={workingNow.sessionCount}
        sessions={workingNow.sessions}
        status={workingNow.status}
        total={workingNow.total}
      />
      <HomePulseHeatmap
        pulse={overview.pulse}
        renderAgent={name => <AgentIdentityLabel name={name} />}
      />
      <HomeOutcomesAndUsageRow model={model} overview={overview} />
      <div className={HOME_ZONE_PAIR_CLASS}>
        <HomeAgentsPanel loading={agents.loading} rows={agents.rows} />
        <HomeActivityFeed
          errorMessage={model.activityErrorMessage}
          events={model.activity ?? []}
          onOpenAll={onOpenActivity}
          status={model.activityStatus}
        />
      </div>
      <HomeSystemPanel
        loading={model.systemLoading}
        onOpenChange={model.setSystemOpen}
        open={model.systemOpen}
        system={system}
      />
    </>
  );
}

export function HomeDashboard({
  className,
  liveEnabled = true,
  onOpenActivity,
  ...props
}: HomeDashboardProps) {
  const locale = useLocale();

  const model = useHomeDashboard({ liveEnabled });
  const meta = resolveDashboardMeta(model, locale);
  const overview = model.overview;

  return (
    <div
      className={cn(PAGE_CONTENT_GUTTER, HOME_BODY_CLASS, className)}
      data-testid="home-body"
      {...props}
    >
      <HomePageMeta workspaceName={meta.projectName} />
      <DataSurface state={meta.overviewState}>
        <DataSurface.Loading
          className={HOME_ZONE_STACK_CLASS}
          label={m.dashboard_loading_home_dashboard({}, { locale })}
        >
          <HomeDashboardSkeleton usageWindow={model.usageWindow} />
        </DataSurface.Loading>
        <DataSurface.Error
          description={
            model.overviewErrorMessage ?? m.dashboard_try_again_in_a_moment({}, { locale })
          }
          icon={AlertTriangle}
          title={m.dashboard_unable_to_load_the_home_overview({}, { locale })}
        />
        <DataSurface.Content>
          {overview ? (
            <div className={HOME_ZONE_STACK_CLASS}>
              <HomeAttentionZone
                actions={model.attentionActions}
                bindItemsToOwner={meta.bindItemsToOwner}
                needsYou={model.needsYou}
                notificationScope={model.notificationScope}
                scopeLabel={meta.scopeLabel}
              />
              {model.hasNoWork ? (
                <HomeFirstRun workspaceName={meta.workspaceName} />
              ) : (
                <HomeDashboardZones
                  liveEnabled={liveEnabled}
                  model={model}
                  onOpenActivity={onOpenActivity}
                  overview={overview}
                />
              )}
            </div>
          ) : null}
        </DataSurface.Content>
      </DataSurface>
    </div>
  );
}

function workingNowDetail(sessions: number, loops: number, locale: Locale = getLocale()): string {
  if (sessions + loops === 0) {
    return m.dashboard_no_live_work({}, { locale });
  }
  const sessionLabel =
    sessions === 1
      ? m.dashboard_one_sessions({}, { locale })
      : m.dashboard_many_sessions({ count: sessions }, { locale });
  const loopLabel =
    loops === 1
      ? m.dashboard_one_loops({}, { locale })
      : m.dashboard_many_loops({ count: loops }, { locale });
  if (loops === 0) {
    return sessionLabel;
  }
  if (sessions === 0) {
    return loopLabel;
  }
  return `${sessionLabel} · ${loopLabel}`;
}
