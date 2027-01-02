import { makeDetailJob } from "@/systems/automation/mocks/detail-fixtures";
import { agentInstanceFixture } from "@/systems/agent/mocks/instance-fixtures";
import type { AlwaysOnCompanionPanelViewProps } from "../components/always-on/companion/always-on-companion-panel-view";
import type { CompanionProposalItem } from "../components/always-on/companion/always-on-companion-types";
import { companionActivityFixture } from "./companion-activity";
import { companionBudgetFixture } from "./companion-budget";
import {
  companionTodayFixture,
  incompleteDayCardFixture,
  noticesDayCardFixture,
  quietDayCardFixture,
  unreadDayCardFixture,
} from "./companion-day-card";
import { companionFollowUpsFixture, companionWaitsFixture } from "./companion-follow-ups";
import { companionIncompleteCheckFixture } from "./companion-checks";
import { companionNeedsFixture } from "./companion-needs";
import { companionUncertainFixture } from "./companion-uncertain";

const quiet = () => undefined;

const base: AlwaysOnCompanionPanelViewProps = {
  instance: agentInstanceFixture({
    id: "ainst-1",
    main_session_id: "session-1",
    follow_ups_enabled: true,
    daily_budget: { usd: 5 },
    daily_budget_usage: {
      day: "2026-12-29",
      tokens: 8400,
      known_usd: "3.20",
      has_unpriced_usage: false,
    },
  }),
  proposals: [],
  jobs: [],
  checkIns: [],
  memoryRulesCount: 2,
  memoryNotesCount: 4,
  mcpServers: [{ name: "Gmail", canWrite: true }],
  preview: { phase: "idle" },
  now: new Date("2026-12-29T15:00:00Z"),
  onCheckNow: quiet,
  onRetryReports: quiet,
  onClose: quiet,
  onTogglePause: quiet,
  onPreviewRead: quiet,
  onDismissPreview: quiet,
  proposalHandlers: { onPick: quiet, onSnooze: quiet, onUnsnooze: quiet, onDismiss: quiet },
};

const proposals: CompanionProposalItem[] = [
  "Draft the release notes",
  "Summarize the build failure",
  "Compare the two estimates",
  "Review the open issues",
].map((title, index) => ({
  id: `report-release:${index}`,
  reportId: "report-release",
  index,
  title,
  body: "Prepare a summary for the release owner.",
  fact: "Three pull requests merged after the last release.",
  source: "Merged pull requests",
  sourceURL: "https://github.com/compozy/compozy/pulls?q=is%3Apr+is%3Amerged",
  actionText: index === 0 ? "Draft the notes" : undefined,
  createdAt: "2026-12-29T14:55:00Z",
  picksTracked: true,
  state: "pending",
}));

export const companionPanelFixture: AlwaysOnCompanionPanelViewProps = {
  ...base,
  needs: {
    ...companionNeedsFixture,
    ref: { ...companionNeedsFixture.ref, id: base.instance.id },
    suspicious: companionNeedsFixture.suspicious.map(row => ({
      ...row,
      instance_id: base.instance.id,
    })),
  },
  uncertain: companionUncertainFixture,
  today: companionTodayFixture,
  followUps: companionFollowUpsFixture,
  activity: companionActivityFixture,
  monthlyBudget: companionBudgetFixture,
  proposals: proposals.slice(0, 1),
  skillReviews: [
    { reviewId: "skill-release", name: "release-checklist", when: "10m ago", onReview: quiet },
  ],
};

export function companionPanelState(state: string): AlwaysOnCompanionPanelViewProps {
  switch (state) {
    case "scheduled":
      return {
        ...base,
        jobs: [
          makeDetailJob({
            name: "Morning digest",
            target_kind: "agent_instance",
            delivery_mode: "act",
            last_run: { id: "run-digest", status: "completed" },
          }),
        ],
        activity: companionActivityFixture,
        monthlyBudget: companionBudgetFixture,
      };
    case "empty":
      return {
        ...base,
        today: { ...companionTodayFixture, card: null },
        followUps: { ...companionFollowUpsFixture, items: [], due: [], pendingCount: 0 },
      };
    case "team":
      return {
        ...companionPanelState("empty"),
        instance: {
          ...base.instance,
          team: { swarm_id: "sw_1", state: "active", live: 3, limit: 4 },
        },
      };
    case "team-limit":
      return {
        ...companionPanelState("empty"),
        instance: {
          ...base.instance,
          team: { swarm_id: "sw_1", state: "paused", reason: "daily_budget", live: 0, limit: 4 },
        },
      };
    case "waits":
      return {
        ...base,
        followUps: {
          ...companionFollowUpsFixture,
          items: Object.values(companionWaitsFixture),
          due: [],
          pendingCount: 0,
        },
      };
    case "incomplete":
      return {
        ...base,
        instance: { ...base.instance, next_wake_at: "2026-12-29T15:30:00Z" },
        checkIns: [companionIncompleteCheckFixture],
        unsatisfiedReads: companionIncompleteCheckFixture.unsatisfied_reads,
      };
    case "day-incomplete":
      return { ...base, today: { ...companionTodayFixture, card: incompleteDayCardFixture } };
    case "day-unread":
      return { ...base, today: { ...companionTodayFixture, card: unreadDayCardFixture } };
    case "day-quiet":
      return { ...base, today: { ...companionTodayFixture, card: quietDayCardFixture } };
    case "day-limit":
      return {
        ...base,
        today: {
          ...companionTodayFixture,
          card: noticesDayCardFixture,
          notices: { used: 6, limit: 6, onChangeLimit: quiet },
        },
      };
    case "day-unavailable":
      return { ...base, today: { ...companionTodayFixture, card: null, failed: true } };
    case "loading":
      return {
        ...base,
        reportsState: "loading",
        today: { ...companionTodayFixture, card: null, loading: true },
      };
    case "partial":
      return { ...companionPanelFixture, reportsState: "error", proposals: [], skillReviews: [] };
    case "many":
      return { ...companionPanelFixture, proposals };
    case "offline":
      return {
        ...companionPanelFixture,
        readOnly: true,
        canOpenSettings: false,
        followUps: { ...companionFollowUpsFixture, readOnly: true },
        uncertain: { ...companionUncertainFixture, onResolve: undefined },
      };
    default:
      return companionPanelFixture;
  }
}
