import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { AlertTriangle } from "@compozy/ui/icons";

import { cn, DataSurface, Empty, PAGE_CONTENT_GUTTER, SkeletonRegion } from "@compozy/ui";

import { AgentIdentityLabel } from "@/systems/agent/components/agent-identity-mark";

import { useHomeDashboard, type HomeDashboardModel } from "../hooks/use-home-dashboard";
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
import {
  HomeKpiStripSkeleton,
  HomePulseHeatmapSkeleton,
  HomeUsageChartSkeleton,
} from "./home-zone-skeletons";

/**
 * The 7-zone end-user home. Zone order is the design contract: page meta →
 * needs-you (only when something waits) → KPI strip (only once work exists) →
 * working-now → pulse → outcomes | usage → agents | activity → system.
 *
 * Each zone waits for its own read. The overview counts the telemetry ledger, so it can answer
 * last: only the KPI strip, the pulse, the usage chart and the system verdict wait for it.
 */
export interface HomeDashboardProps extends ComponentProps<"div"> {
  liveEnabled?: boolean;
  onOpenActivity?: () => void;
}

type HomeOverviewState = "loading" | "error" | "ready";

function resolveOverviewState(model: HomeDashboardModel): HomeOverviewState {
  if (model.overview) return "ready";
  return model.overviewStatus === "error" ? "error" : "loading";
}

function resolveDashboardMeta(
  model: HomeDashboardModel,
  locale: Locale = getLocale()
): {
  overviewState: HomeOverviewState;
  zonesState: "loading" | "ready";
  projectName: string | null;
  workspaceName: string | null;
  scopeLabel: string;
  bindItemsToOwner: boolean;
} {
  const overviewState = resolveOverviewState(model);
  return {
    overviewState,
    // Until a read reports work, Home can still be a first run: one loading shape holds the page,
    // so a fresh install never shows empty zones that then give way to the start screen.
    zonesState: overviewState === "loading" && !model.hasSeenWork ? "loading" : "ready",
    projectName: model.scope.dataScope.kind === "project" ? model.activeWorkspaceName : null,
    workspaceName: model.scope.dataScope.kind === "all" ? null : model.activeWorkspaceName,
    scopeLabel: model.activeWorkspaceName ?? m.dashboard_selected_project({}, { locale }),
    bindItemsToOwner: model.scope.dataScope.kind === "all",
  };
}

/**
 * Zone 2 — the number strip. It speaks for every zone that waits for the overview: it carries
 * their one loading status, and their one error when the read fails.
 */
function HomeKpiZone({
  model,
  overviewState,
}: {
  model: HomeDashboardModel;
  overviewState: HomeOverviewState;
}) {
  const locale = useLocale();

  const { overview, workingNow, needsYou } = model;
  if (!overview) {
    return overviewState === "error" ? (
      <Empty
        data-slot="home-overview-error"
        description={
          model.overviewErrorMessage ?? m.dashboard_try_again_in_a_moment({}, { locale })
        }
        icon={AlertTriangle}
        title={m.dashboard_unable_to_load_the_home_overview({}, { locale })}
      />
    ) : (
      <SkeletonRegion label={m.dashboard_loading_home_dashboard({}, { locale })}>
        <HomeKpiStripSkeleton usageWindow={model.usageWindow} />
      </SkeletonRegion>
    );
  }

  return (
    <HomeKpiStrip
      finishedToday={model.finishedToday}
      overview={overview}
      showEmptyNeedsYou={needsYou.total === 0 && needsYou.status === "ready"}
      workingNowDetail={workingNowDetail(workingNow.sessionCount, workingNow.loopCount, locale)}
      workingNowLoading={workingNow.status === "loading"}
      workingNowLoopsOnly={workingNow.sessionCount === 0 && workingNow.loopCount > 0}
      workingNowTotal={workingNow.total}
    />
  );
}

function HomePulseZone({
  model,
  overviewState,
}: {
  model: HomeDashboardModel;
  overviewState: HomeOverviewState;
}) {
  if (!model.overview) {
    return overviewState === "loading" ? <HomePulseHeatmapSkeleton /> : null;
  }
  return (
    <HomePulseHeatmap
      pulse={model.overview.pulse}
      renderAgent={name => <AgentIdentityLabel name={name} />}
    />
  );
}

function HomeUsageZone({ model }: { model: HomeDashboardModel }) {
  if (!model.overview) {
    return <HomeUsageChartSkeleton />;
  }
  return (
    <HomeUsageChart
      onWindowChange={model.setUsageWindow}
      profileAggregate={model.profileAggregate}
      usage={model.overview.usage}
      window={model.usageWindow}
    />
  );
}

function HomeOutcomesAndUsageRow({
  model,
  overviewState,
}: {
  model: HomeDashboardModel;
  overviewState: HomeOverviewState;
}) {
  const showOutcomes = model.outcomesStatus !== "ready" || model.outcomes.hasData;
  const showUsage = overviewState !== "error";

  if (!showOutcomes && !showUsage) {
    return null;
  }
  if (!showOutcomes) {
    return (
      <div className="grid min-w-0">
        <HomeUsageZone model={model} />
      </div>
    );
  }

  return (
    <div className={showUsage ? HOME_ZONE_PAIR_CLASS : "grid min-w-0"}>
      <HomeOutcomesChart
        errorMessage={model.outcomesErrorMessage}
        outcomes={model.outcomes}
        status={model.outcomesStatus}
      />
      {showUsage ? <HomeUsageZone model={model} /> : null}
    </div>
  );
}

function HomeDashboardZones({
  model,
  overviewState,
  liveEnabled,
  onOpenActivity,
}: {
  model: HomeDashboardModel;
  overviewState: HomeOverviewState;
  liveEnabled: boolean;
  onOpenActivity?: () => void;
}) {
  const { workingNow, agents, system } = model;

  return (
    <>
      <HomeKpiZone model={model} overviewState={overviewState} />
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
      <HomePulseZone model={model} overviewState={overviewState} />
      <HomeOutcomesAndUsageRow model={model} overviewState={overviewState} />
      <div className={HOME_ZONE_PAIR_CLASS}>
        <HomeAgentsPanel loading={agents.loading} rows={agents.rows} />
        <HomeActivityFeed
          errorMessage={model.activityErrorMessage}
          events={model.activity ?? []}
          onOpenAll={onOpenActivity}
          status={model.activityStatus}
        />
      </div>
      {/* The verdict counts today's hook failures, so without the overview it cannot say "normal". */}
      {overviewState === "error" ? null : (
        <HomeSystemPanel
          loading={model.systemLoading || overviewState === "loading"}
          onOpenChange={model.setSystemOpen}
          open={model.systemOpen}
          system={system}
        />
      )}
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

  return (
    <div
      className={cn(PAGE_CONTENT_GUTTER, HOME_BODY_CLASS, className)}
      data-testid="home-body"
      {...props}
    >
      <HomePageMeta workspaceName={meta.projectName} />
      <DataSurface state={meta.zonesState}>
        <DataSurface.Loading
          className={HOME_ZONE_STACK_CLASS}
          label={m.dashboard_loading_home_dashboard({}, { locale })}
        >
          <HomeDashboardSkeleton usageWindow={model.usageWindow} />
        </DataSurface.Loading>
        <DataSurface.Content>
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
                overviewState={meta.overviewState}
              />
            )}
          </div>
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
