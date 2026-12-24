/** The messages of the team, as the Conversation tab reads them. */
import type { PanelBlock } from "../../types";
import type { TeamImage, TeamText } from "./types";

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
  | "not_delivered"
  | "unknown";

export interface TeamReceipt {
  member: string;
  state: TeamReceiptState;
  cause?: string;
}

export interface TeamMessage {
  type: "message";
  number: number;
  at?: number;
  /** The name of the member, or `operator`. */
  from: string;
  /** The operator wrote it in this panel, and not on another surface. */
  fromPanel?: boolean;
  to: readonly string[];
  kind: TeamMessageKind;
  /** The program still waits for the answer to this question. */
  open?: boolean;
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
  /** Messages exist after `last`, because the reader went to an earlier message. */
  newer?: boolean;
  /** Number of the first unread message. */
  unreadFrom?: number;
  /** IDs of the filters that the program accepts. */
  filters?: readonly string[];
  /** The field that writes to the team. Absent when nobody can read. */
  composer?: PanelBlock;
}
