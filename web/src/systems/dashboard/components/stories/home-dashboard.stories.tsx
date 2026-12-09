import type { Meta, StoryObj } from "@storybook/react-vite";

import { DataSurface } from "@compozy/ui";

import { createSessionCreateStore, SessionCreateProvider } from "@/systems/session";

import type { HomeAgentRow } from "../../hooks/use-home-agents";
import { useHomeAttentionActions } from "../../hooks/use-home-attention-actions";
import { projectLoopExecutionOutcomes } from "../../lib/home-summaries";
import type { HomeSystemModel } from "../../lib/home-system";
import { makeHomeOverview } from "../../mocks/fixtures";
import type {
  HomeActivityEvent,
  HomeFinishedTodayModel,
  HomeNeedsYouModel,
  HomeOutcomesModel,
  HomeRunCardModel,
  HomeSurfaceStatus,
  HomeWorkingNowStatus,
} from "../../types";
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

const NOW = Date.parse("2026-07-23T12:00:00Z");
const STORY_SESSION_CREATE_STORE = createSessionCreateStore();

const overview = makeHomeOverview({
  pulse: {
    window_days: 14,
    buckets: Array.from({ length: 7 * 24 }, (_, index) => {
      const weekday = Math.floor(index / 24);
      const hour = index % 24;
      const working = weekday >= 1 && weekday <= 5 && hour >= 9 && hour <= 18;
      const events = working
        ? 6 + ((weekday * 31 + hour * 17) % 13)
        : hour >= 11 && hour <= 15
          ? 2
          : 0;
      return { weekday, hour, events: weekday === 2 && hour === 14 ? 42 : events };
    }),
    busiest: { weekday: 2, hour: 14, events: 42 },
    longest_session: {
      session_id: "sess-long",
      agent_name: "writer",
      duration_seconds: 8040,
      date: "2026-07-22",
    },
  },
  usage: {
    window_days: 30,
    retention_days: 60,
    truncated: false,
    total_tokens: 1_400_000,
    estimated_cost: 21.4,
    cost_currency: "USD",
    cost_status: "estimated",
    days: Array.from({ length: 30 }, (_, index) => ({
      date: `Jun ${index + 1}`,
      tokens: 18_000 + ((index * 37) % 11) * 6_500,
    })),
    agent_share: [
      { agent_name: "writer", tokens: 644_000, fraction: 0.46 },
      { agent_name: "researcher", tokens: 434_000, fraction: 0.31 },
      { agent_name: "ops", tokens: 210_000, fraction: 0.15 },
      { agent_name: "other", tokens: 112_000, fraction: 0.08 },
    ],
    profiles: [
      {
        profile_id: "00000000000000000000000000",
        profile_name: "default",
        profile_color: "#8a8f98",
        profile_icon: "user-round",
        profile_archived: false,
        tokens: 868_000,
      },
      {
        profile_id: "01J9MARKETING00000000000000",
        profile_name: "marketing",
        profile_color: "#c26ad6",
        profile_icon: "megaphone",
        profile_archived: false,
        tokens: 378_000,
      },
      {
        profile_id: "01J9OLDAGENCY00000000000000",
        profile_name: "old agency",
        profile_color: "#b58e5f",
        profile_icon: "folder",
        profile_archived: true,
        tokens: 154_000,
      },
    ],
  },
});

const outcomesModel: HomeOutcomesModel = projectLoopExecutionOutcomes(
  {
    days: Array.from({ length: 14 }, (_, index) => ({
      date: new Date(NOW - (13 - index) * 86_400_000).toISOString().slice(0, 10),
      finished: 5 + ((index * 3) % 7),
      failed: index % 4 === 1 ? 1 : 0,
      canceled: index % 6 === 3 ? 1 : 0,
      replaced: index === 12 ? 2 : 0,
    })),
  },
  new Date(NOW)
);

const emptyOutcomesModel: HomeOutcomesModel = projectLoopExecutionOutcomes(
  { days: [] },
  new Date(NOW)
);

const sessionCards: HomeRunCardModel[] = [
  {
    key: "session:sess-1",
    kind: "session",
    agentName: "writer",
    title: "Draft launch announcement",
    subtitle: "Running Write",
    elapsedBaseSeconds: 728,
    baseAtMs: NOW,
    sessionLink: { agentName: "writer", sessionId: "sess-1" },
  },
  {
    key: "session:sess-2",
    kind: "session",
    agentName: "researcher",
    title: "Compare billing webhooks",
    subtitle: "Running WebFetch",
    elapsedBaseSeconds: 48,
    baseAtMs: NOW,
    sessionLink: { agentName: "researcher", sessionId: "sess-2" },
  },
];

const loopCards: HomeRunCardModel[] = [
  {
    key: "loop:lr-nightly",
    kind: "loop_run",
    agentName: "",
    title: "Nightly bug triage",
    subtitle: "Round 3 · 5 of 8 steps",
    elapsedBaseSeconds: 4_260,
    baseAtMs: NOW,
    loopStatus: "running",
    stepsDone: 5,
    stepsTotal: 8,
    loopRunLink: { runId: "lr-nightly", workspaceId: "ws_compozy" },
  },
  {
    key: "loop:lr-release",
    kind: "loop_run",
    agentName: "",
    title: "Release checks",
    subtitle: "Waiting on you · 2 of 6 steps",
    elapsedBaseSeconds: 1_180,
    baseAtMs: NOW,
    loopStatus: "waiting",
    stepsDone: 2,
    stepsTotal: 6,
    loopRunLink: { runId: "lr-release", workspaceId: "ws_compozy" },
  },
];

const fullNeedsYou: HomeNeedsYouModel = {
  total: 4,
  hasMoreTotal: false,
  snapshot: "snap-story",
  status: "ready",
  errorMessage: null,
  items: [
    {
      id: "session:sess-copy",
      kind: "session_question",
      title: "Rewrite the install guide",
      sentence: "Which package manager should appear first?",
      occurredAt: new Date(NOW - 4 * 60_000).toISOString(),
      workspaceId: "ws_compozy",
      actionLabel: "Answer",
      link: { kind: "session", agentName: "writer", sessionId: "sess-copy" },
      notificationId: "notif-sess-copy",
      canMarkRead: true,
    },
    {
      id: "loop-request:ws_compozy:lr-release:approve_notes:0",
      kind: "loop_review",
      title: "Release checks",
      sentence: "Check the release notes before publishing",
      occurredAt: new Date(NOW - 18 * 60_000).toISOString(),
      expiresAt: new Date(NOW + 90 * 60_000).toISOString(),
      workspaceId: "ws_compozy",
      actionLabel: "Review",
      link: { kind: "loop_run", runId: "lr-release", workspaceId: "ws_compozy" },
      canMarkRead: false,
    },
    {
      id: "loop-node:ws_compozy:lr-deps:update_lockfile:0",
      kind: "loop_quarantined",
      title: "Dependency upgrades",
      sentence: "update lockfile needs a decision after 3 failed tries",
      occurredAt: new Date(NOW - 44 * 60_000).toISOString(),
      workspaceId: "ws_compozy",
      actionLabel: "Retry",
      link: { kind: "loop_run", runId: "lr-deps", workspaceId: "ws_compozy" },
      canMarkRead: false,
      retryTarget: {
        workspaceId: "ws_compozy",
        runId: "lr-deps",
        nodeId: "update_lockfile",
        itemIndex: 0,
      },
    },
    {
      id: "safety-hook:notif-safety-1",
      kind: "safety_hook",
      title: "Safety hook retired: task.run.pre_claim",
      sentence:
        "1 retired task.run.pre_claim safety hook no longer runs. Migrate to loop.execution.pre_claim.",
      occurredAt: new Date(NOW - 65 * 60_000).toISOString(),
      actionLabel: "Review hook",
      link: { kind: "hooks" },
      notificationId: "notif-safety-1",
      canMarkRead: true,
      skipsClearAll: true,
    },
  ],
};

const quietNeedsYou: HomeNeedsYouModel = {
  items: [],
  total: 0,
  hasMoreTotal: false,
  status: "ready",
  errorMessage: null,
};

const safetyHookOnlyNeedsYou: HomeNeedsYouModel = {
  items: [fullNeedsYou.items[3]!],
  total: 1,
  hasMoreTotal: false,
  snapshot: "snap-safety",
  status: "ready",
  errorMessage: null,
};

const agentRows: HomeAgentRow[] = [
  { name: "writer", active: 1, sessions: 14, failed: 1, runtimeSeconds: 15_120, runtimeShare: 1 },
  {
    name: "researcher",
    active: 1,
    sessions: 9,
    failed: 0,
    runtimeSeconds: 7_560,
    runtimeShare: 0.5,
  },
  { name: "ops", active: 0, sessions: 6, failed: 1, runtimeSeconds: 3_600, runtimeShare: 0.24 },
  {
    name: "publisher",
    active: 1,
    sessions: 3,
    failed: 0,
    runtimeSeconds: 1_440,
    runtimeShare: 0.1,
  },
];

function activityEvent(
  id: string,
  type: string,
  agent: string,
  summary: string,
  minutesAgo: number,
  outcome = "info"
): HomeActivityEvent {
  return {
    id,
    type,
    agent_name: agent,
    session_id: "sess-1",
    spawn_depth: 0,
    summary,
    outcome,
    timestamp: new Date(NOW - minutesAgo * 60_000).toISOString(),
  } as HomeActivityEvent;
}

const activityEvents: HomeActivityEvent[] = [
  activityEvent(
    "evt-1",
    "loop.execution.completed",
    "writer",
    "Finished “Campaign brief v2” step",
    2,
    "success"
  ),
  activityEvent("evt-2", "session.started", "researcher", "Started a session", 12),
  activityEvent(
    "evt-3",
    "loop.request_opened",
    "",
    "Release checks is waiting for your review",
    45,
    "warning"
  ),
  activityEvent(
    "evt-4",
    "session.completed",
    "writer",
    "Finished landing copy polish",
    64,
    "success"
  ),
  activityEvent(
    "evt-5",
    "loop.execution.failed",
    "publisher",
    "Update lockfile in Dependency upgrades needs a decision",
    180,
    "failure"
  ),
  activityEvent("evt-6", "tool_call", "writer", "used Write twice on the brief draft", 300),
  activityEvent("evt-7", "config.read", "ops", "read workspace config", 360),
  activityEvent("evt-8", "hook.dispatch.complete", "", "ran 2 hooks on session start", 420),
];

const systemModel: HomeSystemModel = {
  allNormal: true,
  summary: "Running for 2d 4h · 3 of 3 providers ready",
  tiles: [
    {
      key: "daemon",
      label: "CompozyOS",
      value: "Running",
      detail: "Running for 2d 4h",
      tone: "success",
    },
    {
      key: "providers",
      label: "Providers",
      value: "3 of 3 ready",
      detail: "anthropic · openai · google",
      tone: "success",
    },
    {
      key: "loop_executions",
      label: "Loop runner",
      value: "Ready",
      detail: "2 active",
      tone: "success",
    },
    {
      key: "automations",
      label: "Automations",
      value: "On",
      detail: "Next run 09:57",
      tone: "success",
    },
    {
      key: "hooks",
      label: "Hooks",
      value: "24 runs today",
      detail: "None failed",
      tone: "success",
    },
    {
      key: "retention",
      label: "Data kept",
      value: "60 days",
      detail: "Activity, usage, and approvals",
    },
  ],
};

interface HomeDashboardStoryProps {
  systemOpen?: boolean;
  workingNowStatus?: HomeWorkingNowStatus;
  workingNowErrorMessage?: string;
  activityStatus?: HomeSurfaceStatus;
  agentsLoading?: boolean;
  systemLoading?: boolean;
  mode?: "full" | "quiet" | "sessions-only" | "loops-only" | "safety-hook-only";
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
  const attentionActions = useHomeAttentionActions();
  const workingNowIsEmpty = workingNowStatus === "error" || workingNowStatus === "loading";
  const sessions = workingNowIsEmpty || mode === "loops-only" ? [] : sessionCards;
  const loops = workingNowIsEmpty || mode === "sessions-only" ? [] : loopCards;
  const cards = [...sessions, ...loops];

  const needsYou =
    mode === "quiet"
      ? quietNeedsYou
      : mode === "safety-hook-only"
        ? safetyHookOnlyNeedsYou
        : fullNeedsYou;
  const outcomes = mode === "sessions-only" ? emptyOutcomesModel : outcomesModel;
  const finishedToday: HomeFinishedTodayModel =
    mode === "sessions-only"
      ? {
          sessions: 9,
          loopSteps: 0,
          failed: 0,
          sessionsKnown: true,
          loopsKnown: true,
          loading: false,
        }
      : mode === "loops-only"
        ? {
            sessions: 0,
            loopSteps: 14,
            failed: 1,
            sessionsKnown: true,
            loopsKnown: true,
            loading: false,
          }
        : {
            sessions: 9,
            loopSteps: 14,
            failed: 1,
            sessionsKnown: true,
            loopsKnown: true,
            loading: false,
          };

  const detail =
    sessions.length + loops.length === 0
      ? "no live work"
      : [
          sessions.length > 0
            ? `${sessions.length} session${sessions.length === 1 ? "" : "s"}`
            : "",
          loops.length > 0 ? `${loops.length} Loop${loops.length === 1 ? "" : "s"}` : "",
        ]
          .filter(Boolean)
          .join(" · ");

  return (
    <SessionCreateProvider store={STORY_SESSION_CREATE_STORE}>
      <div className="mx-auto w-full max-w-[1240px] px-9 pt-6 pb-20">
        <HomePageMeta today={new Date(NOW)} workspaceName="launch-hq" />
        <div className="flex flex-col gap-6">
          <HomeAttentionZone
            actions={attentionActions}
            needsYou={needsYou}
            notificationScope={{ profile: "default", receipt_profile: "default", surface: "bell" }}
          />
          <HomeKpiStrip
            finishedToday={finishedToday}
            overview={overview}
            showEmptyNeedsYou={needsYou.total === 0 && needsYou.status === "ready"}
            workingNowDetail={detail}
            workingNowLoading={workingNowStatus === "loading"}
            workingNowLoopsOnly={sessions.length === 0 && loops.length > 0}
            workingNowTotal={cards.length}
          />
          <HomeWorkingNow
            cards={cards}
            errorMessage={workingNowErrorMessage}
            loopCount={loops.length}
            loops={loops}
            sessionCount={sessions.length}
            sessions={sessions}
            status={workingNowStatus}
            total={cards.length}
          />
          <HomePulseHeatmap pulse={overview.pulse} />
          {outcomes.hasData ? (
            <div className={HOME_ZONE_PAIR_CLASS}>
              <HomeOutcomesChart outcomes={outcomes} />
              <HomeUsageChart onWindowChange={() => {}} usage={overview.usage} window={30} />
            </div>
          ) : (
            <div className="grid min-w-0">
              <HomeUsageChart onWindowChange={() => {}} usage={overview.usage} window={30} />
            </div>
          )}
          <div className={HOME_ZONE_PAIR_CLASS}>
            <HomeAgentsPanel loading={agentsLoading} rows={agentsLoading ? [] : agentRows} />
            <HomeActivityFeed
              events={activityStatus === "loading" ? [] : activityEvents}
              status={activityStatus}
            />
          </div>
          <HomeSystemPanel
            loading={systemLoading}
            onOpenChange={() => {}}
            open={systemOpen}
            system={systemModel}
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
        usage={overview.usage}
        window={30}
      />
    </div>
  ),
};

export const SystemExpanded: Story = {
  render: () => <HomeDashboardStory systemOpen />,
};

export const WorkingNowPartial: Story = {
  args: { workingNowStatus: "partial" },
};

/** Fresh install: the overview reports no work at all, so the seven zones give way to one start. */
export const FirstRun: Story = {
  render: () => (
    <SessionCreateProvider store={STORY_SESSION_CREATE_STORE}>
      <div className="mx-auto flex w-full max-w-[1240px] flex-col px-9 pt-6 pb-20">
        <HomePageMeta today={new Date(NOW)} workspaceName="launch-hq" />
        <HomeFirstRun workspaceName="launch-hq" />
      </div>
    </SessionCreateProvider>
  ),
};

export const WorkingNowError: Story = {
  args: {
    workingNowStatus: "error",
    workingNowErrorMessage: "CompozyOS did not return active work.",
  },
};

export const Loading: Story = {
  render: () => (
    <div className="mx-auto w-full max-w-[1240px] px-9 pt-6 pb-20">
      <HomePageMeta today={new Date(NOW)} workspaceName="launch-hq" />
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
