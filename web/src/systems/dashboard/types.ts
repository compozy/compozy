import type { WorkspaceBadgeIdentity } from "@/systems/workspace";
import type { OperationQuery, OperationRequestBody, OperationResponse } from "@/lib/api-contract";

export type HomeOverview = OperationResponse<"getObserveOverview", 200>["overview"];
export type HomeOverviewWireFilter = OperationQuery<"getObserveOverview">;

interface HomeOverviewFilterBase {
  receiptProfile?: string;
  /** One project, or `@user`. Omitted with `allWorkspaces` unset reads User scope only. */
  workspace?: string;
  /** All projects: every registered project plus User. Mutually exclusive with `workspace`. */
  allWorkspaces?: boolean;
  usageWindow?: HomeUsageWindow;
}

export type HomeOverviewFilter =
  | (HomeOverviewFilterBase & {
      /** One profile's figures. Mutually exclusive with `allProfiles`. */
      profile?: string;
      allProfiles?: false;
    })
  | (HomeOverviewFilterBase & {
      /** The labeled aggregate: every profile's figures, each owner named. */
      profile?: never;
      allProfiles: true;
    });

export type HomeAttention = HomeOverview["attention"];
export type HomeAttentionItem = HomeAttention["items"][number];
export type HomeOutcomeDay = HomeOverview["outcomes"]["days"][number];
export type HomeUsageDay = HomeOverview["usage"]["days"][number];
export type HomeAgentShare = HomeOverview["usage"]["agent_share"][number];
export type HomeProfileUsage = HomeOverview["usage"]["profiles"][number];
export type HomePulseBucket = HomeOverview["pulse"]["buckets"][number];

export type HomeLoopExecutionsSummary = OperationResponse<"summarizeLoopExecutions", 200>;
export type HomeLoopExecutionDay = HomeLoopExecutionsSummary["days"][number];
export type HomeFinishedSessionsSummary = OperationResponse<"summarizeFinishedSessions", 200>;
export type HomeFinishedSessionDay = HomeFinishedSessionsSummary["days"][number];
export type HomeLoopAttentionNodesResponse = OperationResponse<"listLoopNodesAggregate", 200>;
export type HomeLoopAttentionNode = HomeLoopAttentionNodesResponse["items"][number];

export type HomeActivityEvent = OperationResponse<"listLogs", 200>["events"][number];
export type HomeActivityFilter = OperationQuery<"listLogs">;

export type HomeUsageWindow = 7 | 30 | 90;

export type HomeSurfaceStatus = "loading" | "error" | "ready";

// `partial` is produced by multi-source surfaces (Working now and Needs you):
// some items loaded while another source failed, so the set is shown but
// flagged incomplete rather than passed off as whole. It stays off the shared
// `HomeSurfaceStatus` so single-source consumers (overview -> DataSurface) keep
// a closed status set.
export type HomeWorkingNowStatus = HomeSurfaceStatus | "partial";

export interface HomeRunCardProject {
  badge: WorkspaceBadgeIdentity;
  binding: string;
}

export interface HomeRunCardModel {
  agentScope?: { workspace: string | null; profile?: string; enabled?: boolean };
  key: string;
  kind: "session" | "loop_run";
  agentName: string;
  title: string;
  subtitle: string;
  /** Elapsed seconds at snapshot time; the card ticks forward from `baseAtMs`. */
  elapsedBaseSeconds: number;
  baseAtMs: number;
  sessionLink?: { agentName: string; sessionId: string };
  loopRunLink?: { runId: string; workspaceId?: string };
  loopStatus?: "running" | "waiting";
  stepsDone?: number;
  stepsTotal?: number;
  /** The item's project under All projects only; the card opens in place, bound to it. */
  project?: HomeRunCardProject;
}

export interface HomeWorkingNowModel {
  /** Loaded live session cards (bounded page). */
  sessions: HomeRunCardModel[];
  /** Loaded live Loop run cards (bounded page). */
  loops: HomeRunCardModel[];
  /** Combined loaded live work cards (`sessions` followed by `loops`). */
  cards: HomeRunCardModel[];
  /** Exact server total across live sessions and live Loop runs; a failed source adds zero. */
  total: number;
  /** Exact server total of live sessions. */
  sessionCount: number;
  /** Exact server total of live Loop runs. */
  loopCount: number;
  /** False when the live sessions read failed: `sessionCount` is then a gap, not a zero. */
  sessionsKnown: boolean;
  /** False when the live Loop runs read failed: `loopCount` is then a gap, not a zero. */
  loopsKnown: boolean;
  status: HomeWorkingNowStatus;
  /** Message from the first failed source when a read errored; drives the error/partial copy. */
  errorMessage: string | null;
  /** Reads both sources again. */
  retry: () => void;
}

export type HomeNeedsYouKind =
  | "session_question"
  | "session_permission"
  | "session_failed"
  | "session_attention"
  | "loop_question"
  | "loop_review"
  | "loop_quarantined"
  | "loop_attention"
  | "safety_hook";

export type HomeNeedsYouLink =
  | { kind: "session"; agentName: string; sessionId: string; workspaceId?: string }
  | { kind: "loop_run"; runId: string; workspaceId?: string }
  | { kind: "hooks" };

export interface HomeNeedsYouRetryTarget {
  workspaceId: string;
  runId: string;
  nodeId: string;
  itemIndex: number;
}

export interface HomeNeedsYouItem {
  id: string;
  kind: HomeNeedsYouKind;
  title: string;
  sentence: string;
  occurredAt: string;
  expiresAt?: string;
  workspaceId?: string;
  project?: HomeRunCardProject;
  actionLabel: string;
  link: HomeNeedsYouLink;
  notificationId?: string;
  canMarkRead: boolean;
  /** Retired safety-hook notices skip Clear all; only individual mark-as-read clears them. */
  skipsClearAll?: boolean;
  /** Present on quarantined Loop nodes that can be retried inline without amending first. */
  retryTarget?: HomeNeedsYouRetryTarget;
}

export interface HomeNeedsYouModel {
  items: HomeNeedsYouItem[];
  /** Exact server total across sources (or lower bound when `hasMoreTotal` is true). */
  total: number;
  /** True when a cursor-paged source without a total (`loop-nodes`) has more rows. */
  hasMoreTotal: boolean;
  /** Snapshot for acknowledging clearable notifications. */
  snapshot?: string;
  status: HomeWorkingNowStatus;
  errorMessage: string | null;
}

export type HomeOutcomesDay = {
  date: string;
  finished: number;
  failed: number;
  canceled: number;
  replaced: number;
};

export interface HomeOutcomesModel {
  windowDays: number;
  days: HomeOutcomesDay[];
  finished: number;
  failed: number;
  canceled: number;
  replaced: number;
  successPct: number;
  hasData: boolean;
}

export interface HomeFinishedTodayModel {
  sessions: number;
  loopSteps: number;
  failed: number;
  sessionsKnown: boolean;
  loopsKnown: boolean;
  loading: boolean;
}

export const HOME_USAGE_WINDOWS: readonly HomeUsageWindow[] = [7, 30, 90];

export function normalizeHomeUsageWindow(value: number): HomeUsageWindow {
  return HOME_USAGE_WINDOWS.find(window => window === value) ?? 30;
}

export type FirstTaskCatalog = OperationResponse<"listFirstTasks", 200>;
export type FirstTaskOption = FirstTaskCatalog["tasks"][number];
export type FirstTaskRun = OperationResponse<"getFirstTaskRun", 200>;
export type StartFirstTaskRequest = OperationRequestBody<"startFirstTask">;
export type FirstTaskGoal = "project" | "work" | "messages";

/** Who owns a first task: one profile and one project, or `@user` for User. */
export interface FirstTaskScope {
  profile: string;
  workspace: string;
}
