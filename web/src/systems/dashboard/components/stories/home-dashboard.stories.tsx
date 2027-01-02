import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";

import { DataSurface } from "@compozy/ui";

import { createSessionCreateStore, SessionCreateProvider } from "@/systems/session";

import { useHomeAttentionActions } from "../../hooks/use-home-attention-actions";
import { homeWorkingNowDetail, homeWorkingNowTotal } from "../../lib/home-working-now";
import type { HomeSurfaceStatus, HomeWorkingNowStatus } from "../../types";
import { HomeActivityFeed } from "../home-activity-feed";
import { HomeAgentsPanel } from "../home-agents-panel";
import { HomeAttentionZone } from "../home-attention-zone";
import { HomeDashboardSkeleton } from "../home-dashboard-skeleton";
import { HomeFirstRun } from "../home-first-run";
import { HomeKpiStrip } from "../home-kpi-strip";
import { HomeOutcomesChart } from "../home-outcomes-chart";
import { HomePageMeta } from "../home-page-meta";
import { HomePulseHeatmap } from "../home-pulse-heatmap";
import { HomeSystemPanel } from "../home-system-panel";
import { HomeUsageChart } from "../home-usage-chart";
import { HomeWorkingNow } from "../home-working-now";
import { HOME_ZONE_PAIR_CLASS, HOME_ZONE_STACK_CLASS } from "../home-zone-shape";
import {
  STORY_NOW,
  storyActivityEvents,
  storyAgentRows,
  storyEmptyOutcomesModel,
  storyFinishedTodayForMode,
  storyFullNeedsYou,
  storyLoopCards,
  storyOutcomesModel,
  storyOverview,
  storyQuietNeedsYou,
  storySafetyHookOnlyNeedsYou,
  storySessionCards,
  storySystemModel,
  type HomeDashboardStoryMode,
} from "./home-dashboard-story-fixtures";

const STORY_SESSION_CREATE_STORE = createSessionCreateStore();

interface HomeDashboardStoryProps {
  systemOpen?: boolean;
  workingNowStatus?: HomeWorkingNowStatus;
  workingNowErrorMessage?: string;
  activityStatus?: HomeSurfaceStatus;
  agentsLoading?: boolean;
  systemLoading?: boolean;
  mode?: HomeDashboardStoryMode;
}

function storyNeedsYouForMode(mode: HomeDashboardStoryMode) {
  if (mode === "quiet") return storyQuietNeedsYou;
  if (mode === "safety-hook-only") return storySafetyHookOnlyNeedsYou;
  return storyFullNeedsYou;
}

function HomeDashboardStory({
  systemOpen = false,
  workingNowStatus = "ready",
  workingNowErrorMessage,
  activityStatus = "ready",
  agentsLoading = false,
  systemLoading = false,
  mode = "full",
}: HomeDashboardStoryProps) {
  const locale = useLocale();
  const attentionActions = useHomeAttentionActions();
  const workingNowIsEmpty = workingNowStatus === "error" || workingNowStatus === "loading";
  const sessionsKnown = workingNowStatus !== "error";
  const loopsKnown = sessionsKnown && workingNowStatus !== "partial";
  const sessions = workingNowIsEmpty || mode === "loops-only" ? [] : storySessionCards;
  const loops = workingNowIsEmpty || !loopsKnown || mode === "sessions-only" ? [] : storyLoopCards;
  const cards = [...sessions, ...loops];
  const workingNow = {
    total: cards.length,
    sessionCount: sessions.length,
    loopCount: loops.length,
    sessionsKnown,
    loopsKnown,
  };
  const needsYou = storyNeedsYouForMode(mode);
  const outcomes = mode === "sessions-only" ? storyEmptyOutcomesModel : storyOutcomesModel;
  const finishedToday = storyFinishedTodayForMode(mode);

  return (
    <SessionCreateProvider store={STORY_SESSION_CREATE_STORE}>
      <div className="mx-auto w-full max-w-[1240px] px-9 pt-6 pb-20">
        <HomePageMeta today={new Date(STORY_NOW)} workspaceName="launch-hq" />
        <div className={HOME_ZONE_STACK_CLASS}>
          <HomeAttentionZone
            actions={attentionActions}
            needsYou={needsYou}
            notificationScope={{ profile: "default", receipt_profile: "default", surface: "bell" }}
          />
          <HomeKpiStrip
            finishedToday={finishedToday}
            overview={storyOverview}
            showEmptyNeedsYou={needsYou.total === 0 && needsYou.status === "ready"}
            workingNowDetail={homeWorkingNowDetail(workingNow, locale)}
            workingNowLoading={workingNowStatus === "loading"}
            workingNowLoopsOnly={sessions.length === 0 && loops.length > 0}
            workingNowTotal={homeWorkingNowTotal(workingNow)}
          />
          <HomeWorkingNow
            cards={cards}
            errorMessage={workingNowErrorMessage}
            loopCount={loops.length}
            loops={loops}
            onRetry={() => {}}
            sessionCount={sessions.length}
            sessions={sessions}
            status={workingNowStatus}
            total={cards.length}
          />
          <HomePulseHeatmap pulse={storyOverview.pulse} />
          {outcomes.hasData ? (
            <div className={HOME_ZONE_PAIR_CLASS}>
              <HomeOutcomesChart outcomes={outcomes} />
              <HomeUsageChart onWindowChange={() => {}} usage={storyOverview.usage} window={30} />
            </div>
          ) : (
            <div className="grid min-w-0">
              <HomeUsageChart onWindowChange={() => {}} usage={storyOverview.usage} window={30} />
            </div>
          )}
          <div className={HOME_ZONE_PAIR_CLASS}>
            <HomeAgentsPanel loading={agentsLoading} rows={agentsLoading ? [] : storyAgentRows} />
            <HomeActivityFeed
              events={activityStatus === "loading" ? [] : storyActivityEvents}
              status={activityStatus}
            />
          </div>
          <HomeSystemPanel
            loading={systemLoading}
            onOpenChange={() => {}}
            open={systemOpen}
            system={storySystemModel}
          />
        </div>
      </div>
    </SessionCreateProvider>
  );
}

const meta: Meta<typeof HomeDashboardStory> = {
  title: "systems/dashboard/components/HomeDashboard",
  component: HomeDashboardStory,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The 7-zone end-user home: needs-you (sessions, Loop requests, quarantined nodes, safety hooks), KPI strip, working-now (sessions & Loops), pulse heatmap, Loop outcomes | usage, agents | activity, and the folded system row.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const FullPage: Story = {};

/** At the four-column threshold the token total and daily series must both stay readable. */
export const LargeUsageTotal: Story = {
  render: () => (
    <div className="mx-auto w-full max-w-3xl">
      <HomeKpiStrip
        finishedToday={storyFinishedTodayForMode("quiet")}
        overview={{
          ...storyOverview,
          usage: {
            ...storyOverview.usage,
            total_tokens: 1_234_567_890,
            days: storyOverview.usage.days.map((day, index) => ({
              ...day,
              tokens: 26_652_263 + index * 1_000_000,
            })),
          },
        }}
        showEmptyNeedsYou
        workingNowDetail="2 sessions · 1 Loop"
        workingNowTotal={3}
      />
    </div>
  ),
};

export const QuietNeedsYou: Story = {
  args: { mode: "quiet" },
};

export const SessionsOnly: Story = {
  args: { mode: "sessions-only" },
};

export const LoopsOnly: Story = {
  args: { mode: "loops-only" },
};

export const SafetyHookAlone: Story = {
  args: { mode: "safety-hook-only" },
};

/** Aggregate profile reads add the labeled per-profile share beneath the truthful usage totals. */
export const AggregateProfileUsage: Story = {
  args: {} as never,
  render: () => (
    <div className="mx-auto min-h-screen w-full max-w-180 bg-canvas px-9 py-16">
      <HomeUsageChart
        onWindowChange={() => {}}
        profileAggregate
        usage={storyOverview.usage}
        window={30}
      />
    </div>
  ),
};

export const SystemExpanded: Story = {
  render: () => <HomeDashboardStory systemOpen />,
};

/** The Loop runs read failed: the tile names the gap, and the section prints no exact total. */
export const WorkingNowPartial: Story = {
  args: { workingNowStatus: "partial" },
};

/** Fresh install: the overview reports no work at all, so the seven zones give way to one small task. */
export const FirstRun: Story = {
  render: () => (
    <SessionCreateProvider store={STORY_SESSION_CREATE_STORE}>
      <div className="mx-auto flex w-full max-w-[1240px] flex-col px-9 pt-6 pb-20">
        <HomePageMeta today={new Date(STORY_NOW)} workspaceName="launch-hq" />
        <HomeFirstRun
          target={{
            scope: { profile: "default", workspace: "ws-launch-hq" },
            projectName: "launch-hq",
          }}
          workspaceName="launch-hq"
        />
      </div>
    </SessionCreateProvider>
  ),
};

/** No source answered: the tile prints a dash, and the section offers Retry. */
export const WorkingNowError: Story = {
  args: {
    workingNowStatus: "error",
    workingNowErrorMessage: "CompozyOS did not return active work.",
  },
};

export const Loading: Story = {
  render: () => (
    <div className="mx-auto w-full max-w-[1240px] px-9 pt-6 pb-20">
      <HomePageMeta today={new Date(STORY_NOW)} workspaceName="launch-hq" />
      <DataSurface state="loading">
        <DataSurface.Loading className={HOME_ZONE_STACK_CLASS} label="Loading home dashboard">
          <HomeDashboardSkeleton usageWindow={30} />
        </DataSurface.Loading>
      </DataSurface>
    </div>
  ),
};

export const ZonesLoading: Story = {
  args: {
    workingNowStatus: "loading",
    activityStatus: "loading",
    agentsLoading: true,
    systemLoading: true,
  },
};
