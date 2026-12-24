/** The search answer of `GET /api/sessions/search`, reduced to what the screens read. */
import type { SessionPayload } from "@/systems/session/types";

export interface SearchSegment {
  text: string;
  hit?: boolean;
}

/** Who wrote a message: the operator, the session's agent, or another session by title. */
export type SearchAuthor = "operator" | "agent" | { from: string };

export interface CorpusMessage {
  sequence: number;
  author: SearchAuthor;
  text: string;
  /** Age in minutes. */
  minutes: number;
  /** A child session of this one holds the message. */
  child?: { title: string; agent: string };
}

export interface CorpusTarget {
  sequence: number;
  kind: "file" | "cmd";
  action: string;
  target: string;
  uses: number;
  minutes: number;
}

export interface CorpusSession {
  session: SessionPayload;
  messages: readonly CorpusMessage[];
  targets?: readonly CorpusTarget[];
}

export interface SearchMatch {
  sequence: number;
  author: SearchAuthor;
  at: string;
  segments: readonly SearchSegment[];
  child?: { title: string; agent: string };
}

export interface SessionHit {
  session: SessionPayload;
  titleSegments: readonly SearchSegment[];
  matchCount: number;
  score: number;
}

export interface MessageHit {
  session: SessionPayload;
  match: SearchMatch;
  matchCount: number;
  score: number;
}

export interface TargetHit {
  session: SessionPayload;
  target: CorpusTarget;
  segments: readonly SearchSegment[];
  at: string;
}

export type FilterKey = "from" | "project" | "agent" | "before" | "after" | "is" | "file" | "cmd";

export interface SearchFilter {
  key: FilterKey;
  value: string;
  status: "applied" | "unknown_value";
}

export interface SearchAnswer {
  terms: readonly string[];
  filters: readonly SearchFilter[];
  sessions: readonly SessionHit[];
  messages: readonly MessageHit[];
  targets: readonly TargetHit[];
}

/** What the index can answer now, as `index.state` reports it. */
export type IndexState = "ready" | "building" | "unavailable";
