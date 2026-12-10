import type { HomeAgentRow } from "../../hooks/use-home-agents";
import { projectLoopExecutionOutcomes } from "../../lib/home-summaries";
import type { HomeSystemModel } from "../../lib/home-system";
import { makeHomeOverview } from "../../mocks/fixtures";
import type {
  HomeActivityEvent,
  HomeFinishedTodayModel,
  HomeNeedsYouModel,
  HomeOutcomesModel,
  HomeRunCardModel,
} from "../../types";

export const STORY_NOW = Date.parse("2026-07-23T12:00:00Z");
const STORY_TODAY_DATE = new Date(2026, 6, 23, 12, 0, 0);

function formatStoryDay(date: Date): string {
  const year = String(date.getFullYear()).padStart(4, "0");
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

export const storyOverview = makeHomeOverview({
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

export const storyOutcomesModel: HomeOutcomesModel = projectLoopExecutionOutcomes(
  {
    days: Array.from({ length: 14 }, (_, index) => ({
      date: formatStoryDay(new Date(2026, 6, 23 - (13 - index), 12, 0, 0)),
      finished: 5 + ((index * 3) % 7),
      failed: index % 4 === 1 ? 1 : 0,
      canceled: index % 6 === 3 ? 1 : 0,
      replaced: index === 12 ? 2 : 0,
    })),
  },
  STORY_TODAY_DATE
);

export const storyEmptyOutcomesModel: HomeOutcomesModel = projectLoopExecutionOutcomes(
  { days: [] },
  STORY_TODAY_DATE
);

export const storySessionCards: HomeRunCardModel[] = [
  {
    key: "session:sess-1",
    kind: "session",
    agentName: "writer",
    title: "Draft launch announcement",
    subtitle: "Running Write",
    elapsedBaseSeconds: 728,
    baseAtMs: STORY_NOW,
    sessionLink: { agentName: "writer", sessionId: "sess-1" },
  },
  {
    key: "session:sess-2",
    kind: "session",
    agentName: "researcher",
    title: "Compare billing webhooks",
    subtitle: "Running WebFetch",
    elapsedBaseSeconds: 48,
    baseAtMs: STORY_NOW,
    sessionLink: { agentName: "researcher", sessionId: "sess-2" },
  },
];

export const storyLoopCards: HomeRunCardModel[] = [
  {
    key: "loop:lr-nightly",
    kind: "loop_run",
    agentName: "",
    title: "Nightly bug triage",
    subtitle: "Round 3 · 5 of 8 steps",
    elapsedBaseSeconds: 4_260,
    baseAtMs: STORY_NOW,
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
    baseAtMs: STORY_NOW,
    loopStatus: "waiting",
    stepsDone: 2,
    stepsTotal: 6,
    loopRunLink: { runId: "lr-release", workspaceId: "ws_compozy" },
  },
];

export const storyFullNeedsYou: HomeNeedsYouModel = {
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
      occurredAt: new Date(STORY_NOW - 4 * 60_000).toISOString(),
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
      occurredAt: new Date(STORY_NOW - 18 * 60_000).toISOString(),
      expiresAt: new Date(STORY_NOW + 90 * 60_000).toISOString(),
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
      occurredAt: new Date(STORY_NOW - 44 * 60_000).toISOString(),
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
      occurredAt: new Date(STORY_NOW - 65 * 60_000).toISOString(),
      actionLabel: "Review hook",
      link: { kind: "hooks" },
      notificationId: "notif-safety-1",
      canMarkRead: true,
      skipsClearAll: true,
    },
  ],
};

export const storyQuietNeedsYou: HomeNeedsYouModel = {
  items: [],
  total: 0,
  hasMoreTotal: false,
  status: "ready",
  errorMessage: null,
};

export const storySafetyHookOnlyNeedsYou: HomeNeedsYouModel = {
  items: [storyFullNeedsYou.items[3]!],
  total: 1,
  hasMoreTotal: false,
  snapshot: "snap-safety",
  status: "ready",
  errorMessage: null,
};

export const storyAgentRows: HomeAgentRow[] = [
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
    timestamp: new Date(STORY_NOW - minutesAgo * 60_000).toISOString(),
  } as HomeActivityEvent;
}

export const storyActivityEvents: HomeActivityEvent[] = [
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

export const storySystemModel: HomeSystemModel = {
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

export type HomeDashboardStoryMode =
  | "full"
  | "quiet"
  | "sessions-only"
  | "loops-only"
  | "safety-hook-only";

export function storyFinishedTodayForMode(mode: HomeDashboardStoryMode): HomeFinishedTodayModel {
  if (mode === "sessions-only") {
    return {
      sessions: 9,
      loopSteps: 0,
      failed: 0,
      sessionsKnown: true,
      loopsKnown: true,
      loading: false,
    };
  }
  if (mode === "loops-only") {
    return {
      sessions: 0,
      loopSteps: 14,
      failed: 1,
      sessionsKnown: true,
      loopsKnown: true,
      loading: false,
    };
  }
  return {
    sessions: 9,
    loopSteps: 14,
    failed: 1,
    sessionsKnown: true,
    loopsKnown: true,
    loading: false,
  };
}

export function storyWorkingNowDetail(sessionCount: number, loopCount: number): string {
  if (sessionCount + loopCount === 0) return "no live work";
  return [
    sessionCount > 0 ? `${sessionCount} session${sessionCount === 1 ? "" : "s"}` : "",
    loopCount > 0 ? `${loopCount} Loop${loopCount === 1 ? "" : "s"}` : "",
  ]
    .filter(Boolean)
    .join(" · ");
}
