/** The contract between the parts client and the views. */
import type { TeamActivityPage } from "./activity-types";
import type { PanelBlock } from "../../types";
import type { TeamMessage } from "./conversation-types";
import type { TeamAttention, TeamImage, TeamMember, TeamPair, TeamText } from "./types";

/** A session that a restart of the member replaced. */
export interface TeamEarlierSession {
  id: string;
  /** Absent when the panel cannot open the session. */
  sessionId?: string;
  /** End time in the words of the program. */
  title: string;
  endedAt?: number;
  tokens?: number;
}

/** The title and the text are words of the program. The text counts the restarts, also of deleted sessions. */
export interface TeamEarlierSessions {
  title: string;
  text: string;
  sessions: readonly TeamEarlierSession[];
}

/** The content of a member part. The row of the member is in `member`. */
export interface TeamMemberDetail {
  member: TeamMember;
  needs: readonly TeamAttention[];
  brief?: TeamText;
  result?: TeamText;
  messages: readonly TeamMessage[];
  images: readonly TeamImage[];
  /** Absent when the member did not restart. */
  earlier?: TeamEarlierSessions;
  /** The form that changes the model. The program sends it only for a member that can still work. */
  modelForm?: PanelBlock;
}

/** A complete text. A message also has all its images, because its list item can have fewer. */
export interface TeamTextContent {
  text: string;
  images: readonly TeamImage[];
}

export interface TeamPartContent {
  text: TeamTextContent;
  member: TeamMemberDetail;
  activity: TeamActivityPage;
  pairs: readonly TeamPair[];
  notes: readonly TeamMessage[];
  /** The messages between two members, oldest first. */
  talk: readonly TeamMessage[];
}

export type TeamPartKind = keyof TeamPartContent;

export interface TeamPartState<K extends TeamPartKind> {
  /** `ready` is complete for a text. A page list is `ready` when no request runs. */
  status: "idle" | "loading" | "ready" | "failed";
  /** All pages from the first cursor, joined. A text has its content only when each chunk arrived. */
  content?: TeamPartContent[K];
  /** Another page exists. */
  more: boolean;
  /** Cursor of that page. */
  next?: string;
  loadMore: () => void;
  /** Asks again for the request that failed. */
  retry: () => void;
}
