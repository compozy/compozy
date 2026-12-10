/**
 * Shared domain types for the Swarm prototypes.
 * Mirrors `.compozy/tasks/swarm/_uiux.md`; v1 block shapes live in `./block-model.ts`
 * and signal mappings live in `./signals.ts`.
 */
import type { PermissionRequest } from "@/systems/session/types";

export type { PanelActionSpec, PanelBlock, PanelBlockBase, PanelTextSpan } from "./block-model";
export {
  SWARM_GLYPH_URGENCY,
  SWARM_MEMBER_STATE_ORDER,
  swarmLifecycleSignal,
  swarmMemberSignal,
  type SwarmStateSignal,
} from "./signals";

export type SwarmLifecycleState = "open" | "paused" | "stalled" | "finished";
export type SwarmPauseCause = "operator" | "lead_stopped" | "limit_reached";
export type SwarmMemberRole = "lead" | "member" | "helper";
export type SwarmSignalTone = "neutral" | "attn" | "destructive";
export type SwarmAssignmentState = "open" | "waiting" | "needs_you" | "failed" | "finished";
export type SwarmMessageAuthorKind = "lead" | "member" | "helper" | "operator" | "system";
export type SwarmMessageKind = "brief" | "note" | "blocked" | "done" | "error" | "system";
export type SwarmAttentionStatus = "open" | "sending" | "answered" | "failed";

export type SwarmMemberState =
  | "working"
  | "standing_by"
  | "waiting_on"
  | "needs_answer"
  | "needs_approval"
  | "stuck"
  | "failed"
  | "starting"
  | "retired";

export type NotWokenReason =
  | "retired"
  | "stopped"
  | "paused"
  | "wake_limit"
  | "message_hop_limit"
  | "message_rate_limited"
  | "lost";

export type SwarmAttentionKind =
  | "question"
  | "approval"
  | "failed_member"
  | "stall"
  | "limit_reached"
  | "failed_add";

export interface SwarmMemberUsage {
  tokens: number | null;
  known: boolean;
}

export interface SwarmMemberBranch {
  name: string;
  ahead: number;
  uncommitted: number;
  keptReason?: string;
}

export interface SwarmMember {
  id: string;
  name: string;
  role: SwarmMemberRole;
  helperOf?: string;
  groupId?: string;
  state: SwarmMemberState;
  waitingOn?: string;
  rateLimited?: boolean;
  retired: boolean;
  retiredAt?: string;
  retiredReason?: string;
  sessionDeleted?: boolean;
  sessionId: string;
  assignmentId?: string;
  assignmentTitle: string;
  statusLine: string;
  provider: string;
  model: string;
  effort: "low" | "medium" | "high";
  startedAt: string;
  updatedAt: string;
  elapsedLabel: string;
  workspaceMode: "own" | "shared";
  branch?: SwarmMemberBranch;
  briefSeq: number;
  usage: SwarmMemberUsage;
}

export interface SwarmAssignment {
  id: string;
  groupId: string;
  title: string;
  memberName: string;
  state: SwarmAssignmentState;
  statusLine: string;
  waitingOn?: string;
  updatedAt: string;
}

export interface SwarmGroup {
  id: string;
  name: string;
  title: string;
}

export interface SwarmWakeResult {
  woken: readonly string[];
  notWoken: readonly { name: string; reason: NotWokenReason }[];
}

export interface SwarmCaptureRef {
  id: string;
  seriesId: string;
  caption: string;
  src: string;
  width: number;
  height: number;
  bytes: number;
}

export interface SwarmMessage {
  id: string;
  seq: number;
  time: string;
  author: { name: string; kind: SwarmMessageAuthorKind };
  recipients: readonly string[];
  replyTo?: number;
  kind: SwarmMessageKind;
  text: string;
  mentions: readonly string[];
  cites: readonly number[];
  captures?: readonly SwarmCaptureRef[];
  wakeResult?: SwarmWakeResult;
  heldWhilePaused?: boolean;
  deliveredAfterResume?: boolean;
}

export interface SwarmQuestionChoice {
  id: string;
  title: string;
  summary?: string;
  recommended?: boolean;
}

export interface SwarmAttentionItem {
  id: string;
  kind: SwarmAttentionKind;
  since: string;
  memberName?: string;
  sessionId?: string;
  title: string;
  detail: string;
  status: SwarmAttentionStatus;
  choices?: readonly SwarmQuestionChoice[];
  allowOwnWords?: boolean;
  permission?: PermissionRequest;
  permissionSubject?: string | null;
  answerText?: string;
  errorCause?: string;
  primaryActionLabel?: string;
  secondaryActionLabel?: string;
}

export interface SwarmPulseEvent {
  id: string;
  at: string;
  kind: "needs" | "failed" | "done" | "note";
  title: string;
  memberName: string;
  attentionId?: string;
  messageSeq?: number;
}

export interface SwarmCapture {
  id: string;
  seriesId: string;
  index: number;
  caption: string;
  author: string;
  takenAt: string;
  messageSeq: number;
  src: string;
  width: number;
  height: number;
  bytes: number;
  failed?: boolean;
}

export interface SwarmCaptureSeries {
  id: string;
  title: string;
  memberName: string;
  captures: readonly SwarmCapture[];
}

export interface SwarmLaneSpan {
  id: string;
  laneId: string;
  from: string;
  to: string;
  tone: "working" | "standing_by" | "waiting" | "needs_you" | "failed";
  label?: string;
}

export interface SwarmLaneMark {
  id: string;
  laneId: string;
  at: string;
  kind: "message" | "mention" | "needs_you" | "done" | "failed";
  refSeq?: number;
  targetLaneId?: string;
  label: string;
}

export interface SwarmMentionEdge {
  id: string;
  from: string;
  to: string;
  weight: number;
  messageSeqs: readonly number[];
}

export interface SwarmLimits {
  liveMembers: number;
  spendTokens: number | null;
  helpersEnabled: boolean;
}

export interface SwarmUsage {
  totalTokens: number;
  complete: boolean;
  missingMembers: readonly string[];
}

export interface SwarmWakeCounters {
  outstanding: number;
  held: number;
  refused: number;
  lost: number;
  lastReason?: string;
}

export interface EarlierSwarmRef {
  id: string;
  title: string;
  finishedAt: string;
  assignmentsFinished: number;
  assignmentsTotal: number;
}

export interface SwarmCounts {
  live: number;
  working: number;
  waiting: number;
  standingBy: number;
  /** Live members in `needs_answer` or `needs_approval` (rail summary, rail foot, legend). */
  membersNeedYou: number;
  /** Open attention items in `swarm.attention` (window head toggle and Overview queue). */
  needsOperator: number;
  failed: number;
  starting: number;
  retired: number;
  helpers: number;
  assignmentsFinished: number;
  assignmentsTotal: number;
}

export interface SwarmSnapshot {
  id: string;
  title: string;
  objective: string;
  hasPlan: boolean;
  state: SwarmLifecycleState;
  pauseCause?: SwarmPauseCause;
  startedAt: string;
  lastActivityAt: string;
  finishedAt?: string;
  finalSummary?: string;
  elapsedLabel: string;
  lead: SwarmMember;
  members: readonly SwarmMember[];
  groups: readonly SwarmGroup[];
  assignments: readonly SwarmAssignment[];
  attention: readonly SwarmAttentionItem[];
  pulseEvents: readonly SwarmPulseEvent[];
  limits: SwarmLimits;
  usage: SwarmUsage;
  wakes: SwarmWakeCounters;
  earlierSwarms: readonly EarlierSwarmRef[];
  unreadMessages: number;
  totalMessages: number;
}
