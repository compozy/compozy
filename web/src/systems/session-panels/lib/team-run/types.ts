/**
 * View model of the team presentation (`presentation: "team"`). `toTeamRun` is the only mapper from
 * the panel tree, and every team view reads this model. Each time is a number of milliseconds since
 * the epoch, and each length is a number of milliseconds.
 */
import type { PanelAction } from "../../types";

/** The wire IDs of the root tabs. The titles are Overview, Activity, Conversation and Team. */
export type TeamTabId = "overview" | "activity" | "messages" | "members";

/**
 * `closed` is a task that ended without a report from its member. `ready` has no turn yet. `idle`
 * began and now stands still, because the swarm is paused or nobody gave it more work.
 */
export type WorkState =
  | "needs_you"
  | "failed"
  | "working"
  | "waiting"
  | "idle"
  | "ready"
  | "finished"
  | "closed";

export type TeamRunState = "starting" | "open" | "paused" | "quiet" | "finished";

export type TeamPauseCause =
  | "manual"
  | "limit"
  | "lead_stopped"
  | "lead_archived"
  | "lead_unavailable"
  | "finishing"
  | "other";

/** `undefined` on a result means that the lead reported no outcome. The panel never derives one. */
export type TeamOutcome = "delivered" | "partly" | "cancelled";

export type TeamGroupKind =
  | "research"
  | "build"
  | "review"
  | "check"
  | "docs"
  | "design"
  | "mobile"
  | "other";

export type TeamCauseCode =
  | "rate_limited"
  | "sign_in"
  | "crashed"
  | "stopped_by_you"
  | "stopped_by_lead"
  | "unknown";

/** Why a member stopped. The views write the text for the code. */
export interface TeamCause {
  code: TeamCauseCode;
  /** When a provider limit ends, if the provider reported it. */
  until?: number;
  /** Raw provider text. It shows only behind "Details". */
  detail?: string;
}

/**
 * A text that the tree can cut. `part` is the opaque reference of the complete text. Read it with
 * `useTeamPart("text", part)`, never parse it.
 */
export interface TeamText {
  text: string;
  truncated: boolean;
  part?: string;
}

export interface TeamGroup {
  id: string;
  title: string;
  kind?: TeamGroupKind;
}

export interface TeamMember {
  /** The roster name. It is the identity in every list, lane, edge and message. */
  name: string;
  role: "lead" | "member";
  /** Absent for the lead, and for a member that has no group. */
  groupId?: string;
  /** The member that added this helper. */
  parent?: string;
  state: WorkState;
  /** Plain task title. */
  task: string;
  /** One plain line: what it does now, or its result after the end. */
  headline?: string;
  /** Start of the current state. */
  since?: number;
  waitingFor?: string;
  cause?: TeamCause;
  sessionId?: string;
  provider?: string;
  model?: string;
  /** `undefined` means that the provider reported no usage. Zero is a report. */
  tokens?: number;
  /** Opaque reference of the member view. Without it, the member view cannot open. */
  part?: string;
  actions: readonly PanelAction[];
}

/** Items that only the operator can settle, in the order of the program (R4). */
export type TeamAttentionCode =
  | "question"
  | "member_stopped"
  | "lead_archived"
  | "lead_unavailable"
  | "limit"
  | "closing"
  | "undelivered"
  | "wait_cycle"
  | "quiet"
  | "other";

export interface TeamAttention {
  id: string;
  code: TeamAttentionCode;
  title: string;
  detail?: string;
  member?: string;
  sessionId?: string;
  since?: number;
  cause?: TeamCause;
  /** Only actions that can work now. */
  actions: readonly PanelAction[];
}

export interface TeamTasks {
  total: number;
  finished: number;
  closed: number;
}

export interface TeamLink {
  label: string;
  url: string;
}

export interface TeamLeftItem {
  id: string;
  title: string;
  detail?: string;
  handled: boolean;
  /** Changes the handled mark. Absent when it cannot run. */
  action?: PanelAction;
}

/** An image of the run. The assets are references of the extension, resolved by `assetUrl`. */
export interface TeamImage {
  id: string;
  title: string;
  /** The bounded preview. */
  asset: string;
  /** The image at full size, for the viewer. */
  original?: string;
  before?: string;
  member?: string;
  at?: number;
}

export interface TeamKeptFolder {
  member: string;
  path: string;
  reason: string;
}

export interface TeamResult {
  outcome?: TeamOutcome;
  /** One sentence for a person without technical knowledge. */
  sentence?: string;
  links: readonly TeamLink[];
  proof?: string;
  left: readonly TeamLeftItem[];
  images: readonly TeamImage[];
  summary?: TeamText;
  kept: readonly TeamKeptFolder[];
}

export type TeamSpanKind = "work" | "wait" | "needs_you" | "failed";

/** One turn in Activity, or one work interval in Overview and Team. */
export interface TeamSpan {
  /** Stable entry ID. In Activity it is the ID of the turn. */
  id: string;
  member: string;
  from: number;
  /** `null` runs to the live edge. */
  to: number | null;
  kind: TeamSpanKind;
  label?: string;
  model?: string;
  tokens?: number;
}

export interface TeamLane {
  /** The member name. */
  id: string;
  title: string;
  groupId?: string;
  sessionId?: string;
  /** The member is not in the swarm now. */
  left: boolean;
}

/** A message on the time axis. */
export interface TeamMark {
  id: string;
  /** The author lane. */
  member: string;
  /** The lanes of the readers. */
  to: readonly string[];
  at: number;
  kind: TeamMessageKind;
  /** The message number. */
  number: number;
  headline: string;
  /** The message that this one answers. */
  replyTo?: number;
  /** Opaque reference of the complete text, for `useTeamPart("text", part)`. */
  part?: string;
}

/** `from` is the time of the oldest entry, or the start of the run when nothing is older. */
export interface TeamTimeline {
  from: number;
  to: number;
  lanes: readonly TeamLane[];
  spans: readonly TeamSpan[];
  marks: readonly TeamMark[];
}

export interface TeamTimeSplit {
  work: number;
  waiting: number;
  idle: number;
}

/** `from` waits for `to`. `number` is the message that started the wait. */
export interface TeamWait {
  from: string;
  to: string;
  since?: number;
  number?: number;
}

export interface TeamUsage {
  tokens: number;
  /** `null` means no limit. */
  limit: number | null;
}

/** Each value is absent when the program has none. The tile then does not show. */
export interface TeamTiles {
  waiting?: number;
  workTime?: number;
  tokens?: number;
  images?: number;
}

export interface TeamOverview {
  tiles: TeamTiles;
  run?: TeamTimeline;
  timeSplit?: TeamTimeSplit;
  waits: readonly TeamWait[];
  images: readonly TeamImage[];
  /** Tokens of each member, on a finished run. */
  tokens?: readonly TeamTokenRow[];
  /** Sessions whose own questions and approvals the operator answers here. */
  askSessions: readonly string[];
}

/** The messages between two members. `a` sorts before `b`. */
export interface TeamPair {
  a: string;
  b: string;
  /** Messages from `a` to `b`. */
  ab: number;
  /** Messages from `b` to `a`. */
  ba: number;
}

/** Tokens of one member. */
export interface TeamTokenRow {
  member: string;
  groupId?: string;
  model?: string;
  state: WorkState;
  tokens?: number;
}

export interface TeamActivity {
  timeline: TeamTimeline;
  /** Reference and cursor of the page before the oldest held entry. */
  part?: string;
  next?: string;
  pairs: readonly TeamPair[];
  pairsPart?: string;
  pairsNext?: string;
  tokens: readonly TeamTokenRow[];
}

/** `problem` is a `blocked` or an `error` message. `system` is a line of Swarm itself. */
export type TeamMessageKind =
  | "question"
  | "decision"
  | "handoff"
  | "problem"
  | "result"
  | "note"
  | "system";

export type TeamReceiptState =
  | "waiting"
  | "waiting_for_resume"
  | "read"
  | "not_notified"
  | "not_confirmed"
  | "not_delivered";

export interface TeamReceipt {
  member: string;
  state: TeamReceiptState;
  cause?: string;
}

export interface TeamMessage {
  type: "message";
  number: number;
  at?: number;
  /** `you` is the operator in the panel. `operator` is the operator on another surface. */
  from: string;
  to: readonly string[];
  kind: TeamMessageKind;
  headline: string;
  body: TeamText;
  replyTo?: number;
  receipts: readonly TeamReceipt[];
  images: readonly TeamImage[];
}

/** Messages between two highlights, as one closed row. `part` holds them. */
export interface TeamNotes {
  type: "notes";
  id: string;
  count: number;
  first: number;
  last: number;
  part?: string;
}

export type TeamFeedEntry = TeamMessage | TeamNotes;

export interface TeamConversation {
  feedId: string;
  entries: readonly TeamFeedEntry[];
  first: number;
  last: number;
  total: number;
  hasEarlier: boolean;
  /** Number of the first unread message. */
  unreadFrom?: number;
}

export interface TeamRoster {
  run?: TeamTimeline;
  waits: readonly TeamWait[];
}

/** The content of a member part. The row of the member is in `member`. */
export interface TeamMemberDetail {
  member: TeamMember;
  needs: readonly TeamAttention[];
  brief?: TeamText;
  result?: TeamText;
  messages: readonly TeamMessage[];
  images: readonly TeamImage[];
}

/**
 * - `ready`: the tab has its content from the current revision.
 * - `stale`: the tab has its last content while the new one loads. Its actions are disabled.
 * - `loading`: the tab has no content yet.
 * - `standard`: a required block is absent, so the standard block renderer draws the tab.
 */
export type TeamTabStatus = "ready" | "stale" | "loading" | "standard";

export interface TeamTabInfo {
  id: TeamTabId;
  title: string;
  status: TeamTabStatus;
  /** Counts only what the operator must handle. */
  badge?: number;
  /** New messages between members: a dot, never a number. */
  unread: boolean;
}

/** An earlier swarm of the same lead. */
export interface TeamEarlierRun {
  id: string;
  title: string;
}

/** The actions of the whole swarm. Each one is absent when it cannot work now. */
export interface TeamControls {
  pause?: PanelAction;
  resume?: PanelAction;
  /** It needs no text. The view asks for the confirmation. */
  finish?: PanelAction;
  /** Actions that this Web does not know, such as one that stops the sessions. */
  other: readonly PanelAction[];
}

export interface TeamRun {
  id: string;
  title: string;
  state: TeamRunState;
  pauseCause?: TeamPauseCause;
  /** The state sentence of the program, for a state that this Web does not know. */
  sentence?: string;
  objective?: string;
  startedAt?: number;
  endedAt?: number;
  tasks: TeamTasks;
  groups: readonly TeamGroup[];
  /** The lead comes first when it is known. It has no task, so it never counts as one. */
  members: readonly TeamMember[];
  attention: readonly TeamAttention[];
  usage?: TeamUsage;
  /** The number of members that can live at the same time. */
  memberLimit?: number;
  controls?: TeamControls;
  /** Absent when this is the only swarm of the lead. */
  earlier?: readonly TeamEarlierRun[];
  /** Present on a finished run only. */
  result?: TeamResult;
  tabs: readonly TeamTabInfo[];
  /** Each section is absent until its tab has content. */
  overview?: TeamOverview;
  activity?: TeamActivity;
  conversation?: TeamConversation;
  team?: TeamRoster;
}

/** The charts of the Activity tab. */
export type TeamActivityView = "timeline" | "trace" | "map" | "messages" | "tokens";

/**
 * What another surface asked a tab to show. `key` changes for each request, so the same request can
 * run two times. A tab reads it, and it owns its own state after that.
 */
export type TeamFocus =
  | {
      tab: "activity";
      key: number;
      view?: TeamActivityView;
      /** The held moment of the clock. */
      at?: number;
      /** A turn to select, by its span ID. */
      turn?: string;
    }
  | { tab: "messages"; key: number; message: number };

/** All moves between the tabs, a member and a session. Views never change the tab by another way. */
export interface TeamNav {
  openTab: (tab: TeamTabId) => void;
  openActivity: (target?: { view?: TeamActivityView; at?: number; turn?: string }) => void;
  openMessage: (number: number) => void;
  /** Puts the member view over the tab. Back returns to the tab and to the opener. */
  openMember: (name: string) => void;
  /** Absent for a session that this panel cannot open. */
  openSession?: (sessionId: string) => void;
  /** Opens the form of the limits. Absent when the limits cannot change now. */
  openLimits?: () => void;
}

/** The props that the frame gives to each tab. */
export interface TeamTabProps {
  run: TeamRun;
  nav: TeamNav;
  /** The live edge of every clock. It stops at the end of a finished run. */
  now: number;
  /** Set only when the request names this tab. */
  focus?: TeamFocus;
}

export interface TeamMemberProps extends Omit<TeamTabProps, "focus"> {
  /** From the roster, then from the part when it arrived. */
  member: TeamMember;
  /** The tab to return to. */
  from: TeamTabId;
  onBack: () => void;
}

/** One page of older entries. */
export interface TeamActivityPage {
  /** Time of the oldest entry of the page, or the start of the run when nothing is older. */
  from?: number;
  spans: readonly TeamSpan[];
  marks: readonly TeamMark[];
  lanes: readonly TeamLane[];
}

export interface TeamPartContent {
  text: string;
  member: TeamMemberDetail;
  activity: TeamActivityPage;
  pairs: readonly TeamPair[];
  notes: readonly TeamMessage[];
}

export type TeamPartKind = keyof TeamPartContent;

export interface TeamPartState<K extends TeamPartKind> {
  /** `ready` is complete for a text. A page list is `ready` when no request runs. */
  status: "idle" | "loading" | "ready" | "failed";
  /** All pages so far, joined. A text has its content only when each chunk arrived. */
  content?: TeamPartContent[K];
  /** Another page exists. */
  more: boolean;
  /** Cursor of that page. */
  next?: string;
  loadMore: () => void;
  /** Asks again for the request that failed. */
  retry: () => void;
}
