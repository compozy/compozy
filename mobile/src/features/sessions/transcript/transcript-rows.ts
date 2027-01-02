import type { DaySection, ReportDay } from "@compozy/client-core/always-on";
import type { AgentMessageMarkSummary } from "@compozy/client-core/transcript";

import type { PlanStep } from "./plan-model";
import type { ToolCallView } from "./tool-call-model";
import type { ChangedFile } from "./work-summary";

export interface TranscriptAttachment {
  id: string;
  name: string;
  width: number | null;
  height: number | null;
  isImage: boolean;
}

/** What happened to a message that reached a turn in progress. The view gives it its words. */
export type SteerStatus =
  | "waits-for-tool"
  | "waits-for-turn"
  | "delivered"
  | "after-tool"
  | "replaced-turn"
  | "superseded"
  | "from-queue";

/** How a message reached a turn that was in progress. */
export interface SteerNote {
  status: SteerStatus;
  /** Its place in the queue, when the computer recorded it. */
  position: string | null;
  kind: "steer" | "interrupt" | "queue";
  /** A later message replaced this one. */
  superseded: boolean;
}

export interface UserRow {
  kind: "user";
  key: string;
  messageId: string;
  text: string;
  attachments: TranscriptAttachment[];
  sentAt: number | null;
  steer: SteerNote | null;
  /** The card that sent the message for the user. */
  via: string | null;
}

export interface TextRow {
  kind: "text";
  key: string;
  text: string;
}

export interface ThoughtRow {
  kind: "thought";
  key: string;
  text: string;
  /** The agent thinks now. */
  active: boolean;
}

export interface ToolRow {
  kind: "tool";
  key: string;
  tool: ToolCallView;
}

/** Calls and thoughts that one line sums up. A tap opens them in order. */
export interface WorkRow {
  kind: "work";
  key: string;
  label: string;
  /** The calls run now. */
  live: boolean;
  items: readonly (ToolRow | ThoughtRow)[];
}

export interface PlanRow {
  kind: "plan";
  key: string;
  steps: PlanStep[];
  /** The turn of the plan is in progress. */
  live: boolean;
}

export interface ChangesRow {
  kind: "changes";
  key: string;
  files: readonly ChangedFile[];
}

export interface SubagentView {
  delegated?: boolean;
  id: string;
  title: string;
  agentName: string;
  model: string | null;
  /** Null when the transcript does not say how the agent stands. */
  state: "working" | "done" | "failed" | "stopped" | null;
  calls: readonly ToolCallView[];
}

export interface SubagentsRow {
  kind: "subagents";
  key: string;
  label: string;
  live: boolean;
  agents: readonly SubagentView[];
}

/** The work of a finished turn behind one line: "Worked for 2m 14s · Ran 6 commands". */
export interface FoldRow {
  kind: "fold";
  key: string;
  label: string;
  rows: readonly TranscriptRow[];
}

/** How a turn ended when it did not finish. */
export interface TurnEndRow {
  kind: "turn-end";
  key: string;
  tone: "warning" | "destructive";
  text: string;
}

export interface NoticeRow {
  kind: "notice";
  key: string;
  tone: "error" | "warning" | "info";
  text: string;
  /** Equal notices in a row show once, with their number. */
  count: number;
  /** Names the event, so only equal neighbors join. */
  event: string;
}

/** A line across the transcript for a change of the whole session. */
export interface DividerRow {
  kind: "divider";
  key: string;
  icon: "move" | "compaction" | "monitor" | "agent" | "origin";
  tone: "default" | "error";
  text: string;
  /** Markdown behind the line, such as the summary of a compaction. */
  detail: string | null;
  busy: boolean;
}

/** Messages between agents. The line opens them as one conversation. */
export interface MarkRow {
  kind: "mark";
  key: string;
  summary: AgentMessageMarkSummary;
  /** The newest message behind the mark. */
  lastItemKey: string;
}

/** The message of another session that opened this one, or a message of an automation. */
export interface SessionMessageRow {
  kind: "session-message";
  key: string;
  direction: "received" | "automated";
  title: string;
  agentName: string | null;
  text: string;
  /** Earlier messages of the same sender, oldest first. */
  earlier: readonly string[];
  /** Short facts: "Steered", "Reply requested". */
  facts: readonly string[];
  /** Same sender, same group. */
  sender: string;
}

/** What the user or a rule decided about a request of the agent. */
export interface ReceiptRow {
  kind: "receipt";
  key: string;
  allowed: boolean;
  text: string;
  /** The command or file of the request. */
  subject: string | null;
}

/** Questions of the agent with the answers of the user. */
export interface AnswerRow {
  kind: "answer";
  key: string;
  items: readonly { id: string; question: string; answer: string | null }[];
}

/** A report that an always-on agent sent to the user. */
export interface ReportRow {
  kind: "report";
  key: string;
  title: string;
  text: string;
  /** `note` says what happened to the proposal. Null while it waits for the user. */
  proposals: readonly { title: string; text: string; note: string | null }[];
  /** The day that this report belongs to. Null for a report without a day card. */
  day: Pick<ReportDay, "day" | "anchorId"> | null;
  /** It asks the user something, so the card of its day does not replace it. */
  asks: boolean;
}

/** The day of an always-on agent: one card with the present items of each schedule. */
export interface DayCardRow {
  kind: "day-card";
  key: string;
  /** "Monday, January 4". */
  title: string;
  /** Null until the computer answers. */
  content: { sections: readonly DaySection[]; fresh: number; checkedAt: number | null } | null;
}

/** Copy, share, and quote for the answer above. */
export interface ActionsRow {
  kind: "actions";
  key: string;
  text: string;
  sentAt: number | null;
}

/** One row of the transcript list. */
export type TranscriptRow =
  | UserRow
  | TextRow
  | ThoughtRow
  | ToolRow
  | WorkRow
  | PlanRow
  | ChangesRow
  | SubagentsRow
  | FoldRow
  | TurnEndRow
  | NoticeRow
  | DividerRow
  | MarkRow
  | SessionMessageRow
  | ReceiptRow
  | AnswerRow
  | ReportRow
  | DayCardRow
  | ActionsRow;

/** The rows that the list draws: an open fold puts its rows below its line. */
export function visibleRows(
  rows: readonly TranscriptRow[],
  open: ReadonlySet<string>
): TranscriptRow[] {
  return rows.flatMap(row =>
    row.kind === "fold" && open.has(row.key) ? [row, ...row.rows] : [row]
  );
}

/** Work that runs now, so the reader already sees that the agent is busy. */
export function isLiveRow(row: TranscriptRow): boolean {
  switch (row.kind) {
    case "tool":
      return row.tool.state === "running";
    case "thought":
      return row.active;
    case "work":
    case "subagents":
      return row.live;
    case "divider":
      return row.busy;
    default:
      return false;
  }
}

const NEWS: ReadonlySet<TranscriptRow["kind"]> = new Set([
  "user",
  "text",
  "session-message",
  "mark",
  "answer",
  "report",
  "day-card",
  "turn-end",
]);

/**
 * The rows that say something to the reader. Tool calls and markers do not count as unread. A mark
 * counts again when it gets a new message. Older messages move its first one, so they do not count.
 */
export function newsKeys(rows: readonly TranscriptRow[]): string[] {
  return rows
    .filter(row => NEWS.has(row.kind))
    .map(row => (row.kind === "mark" ? `mark:${row.lastItemKey}` : row.key));
}

/** The news after the last row that the reader saw. An older page adds nothing to it. */
export function unreadCount(rows: readonly TranscriptRow[], seen: ReadonlySet<string>): number {
  const keys = newsKeys(rows);
  return keys.length - 1 - keys.findLastIndex(key => seen.has(key));
}
