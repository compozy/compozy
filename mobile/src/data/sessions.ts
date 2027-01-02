import type { components } from "@compozy/client";
import type {
  PromptAttachmentRef,
  PromptSend,
  SendPromptResult,
  SessionStreamCursor,
  TranscriptEntry,
  TranscriptPageResponse,
} from "@compozy/client-core";
import type { DayCard } from "@compozy/client-core/always-on";
import type { AgentAppearance } from "@compozy/client-core/identity";

import type { ComputerApiError } from "./api-error";
import type { SessionActionsApi, SessionLabelCatalog } from "./session-actions";
import type { SessionSummary } from "./session-summary";
import type { AccountComputer } from "./types";

type Schemas = components["schemas"];

export type SessionPayload = Schemas["SessionPayload"];
/** The state that a stop answers. A slow stop answers before the session ends. */
export type SessionStopState = Schemas["SessionStopPayload"]["state"];
export type QueuedInput = Schemas["SessionInputPayload"];

/** One transcript message. Its parts carry the text, tool calls, files, and events of a turn. */
export type TranscriptMessage = Schemas["UIMessage"];
export type TranscriptMessagePart = Schemas["UIMessagePart"];
export type TranscriptPageData = TranscriptPageResponse<TranscriptMessage>;

/** Names one session. Every session route of a computer needs the workspace too. */
export interface SessionRef {
  computerId: string;
  workspaceId: string;
  sessionId: string;
}

export type { SessionSummary };

export interface SessionListPage {
  sessions: SessionSummary[];
  /** Parents of the listed sessions that are not on this page. They give the rows their thread. */
  ancestors?: SessionSummary[];
  nextCursor: string | null;
  /** The projects of the computer, in the order of its project list. */
  projects?: SessionProjectOption[];
}

/** The orders of the desktop list, without the manual one, which needs a drag on the desktop. */
export const SESSION_SORTS = ["created", "name", "last_activity", "attention"] as const;

export type SessionSort = (typeof SESSION_SORTS)[number];

/** The order of the pages. `labelGroupId` sorts by the labels of that group, then the newest. */
export type SessionListOrder = { sort: SessionSort } | { labelGroupId: string };

/** The kinds of a session, as the computer names them. */
export const SESSION_KINDS = ["root", "child", "subagent", "always_on"] as const;

export type SessionKind = (typeof SESSION_KINDS)[number];

export type FacetMatch = "is" | "is_not";

/** `is` keeps the sessions with one of the values, and `is_not` drops them. */
export interface FacetQuery<Value extends string = string> {
  match: FacetMatch;
  values: readonly Value[];
}

/** What a list read selects on the computer. Every given field must match. */
export interface SessionListQuery {
  /** Part of a title, agent, provider, branch, or pull request number. */
  text?: string;
  /** Workspace IDs. */
  projects?: FacetQuery;
  kinds?: FacetQuery<SessionKind>;
  agents?: FacetQuery;
  /** `provider/model`, or `provider/*` for each model of a provider. */
  models?: FacetQuery;
  /** The labels of one group combine with OR, and the groups with AND. */
  labelIds?: readonly string[];
  excludedLabelIds?: readonly string[];
  /** Groups that the session has no label of. */
  withoutLabelGroupIds?: readonly string[];
  /** Only the sessions without a label. */
  unlabeled?: boolean;
  /** Adds the sessions that an automation started. */
  automation?: boolean;
}

export interface SessionListOptions {
  cursor?: string | null;
  limit?: number;
  /** Without it, the sessions that need the user come first. */
  order?: SessionListOrder;
  /** Reads only the sessions with an open permission request or question, subagents included. */
  waiting?: boolean;
  /** Reads only the pinned sessions. */
  pinned?: boolean;
  /** Reads only the sessions that need the user or work now. */
  active?: boolean;
  /**
   * Reads only the main sessions of the always-on agents. A computer with an earlier release
   * ignores it and answers with every session.
   */
  alwaysOn?: boolean;
  /** The name of the only profile to read. Without it, the page has every profile. */
  profile?: string;
  query?: SessionListQuery;
}

/** The last known rows of one computer. The phone shows them while it cannot reach the computer. */
export interface CachedSessionList {
  /** The last record of the account, so the rows also show while the cloud does not answer. */
  computer: AccountComputer;
  sessions: SessionSummary[];
  /** The label groups, for a list that sorts or groups by one. */
  labelCatalog?: SessionLabelCatalog;
  /** The names of the profiles of the computer that the phone knows. */
  profiles?: string[];
  /** ISO time of the read. */
  savedAt: string;
}

export interface SessionProjectOption {
  id: string;
  name: string;
}

export interface SessionAgentOption {
  name: string;
  displayName: string;
  /** Null when the computer sends no face. The name then makes one. */
  appearance: AgentAppearance | null;
  /** The runtime that a new session of this agent starts with. */
  provider: string | null;
  model: string | null;
  reasoningEffort: string | null;
  isDefault: boolean;
}

/** What one computer offers for a new session. The last used project comes first. */
export interface SessionOptions {
  projects: SessionProjectOption[];
  agents: SessionAgentOption[];
}

export interface NewSessionInput {
  workspaceId: string;
  agentName: string;
  /** A repeat with the same key gets the session of the first call. */
  idempotencyKey: string;
}

/** A JPEG file on the phone, ready to upload. */
export interface PreparedImage {
  uri: string;
  name: string;
  mimeType: "image/jpeg";
  bytes: number;
  width: number;
  height: number;
}

/** An image of a session, as `expo-image` reads it. */
export interface AttachmentImage {
  uri: string;
}

/** One frame of the transcript stream. `cursor` is the sequence of the event, 0 without one. */
export type TranscriptFrame =
  | {
      kind: "snapshot";
      cursor: number;
      snapshot: Omit<Schemas["TranscriptSnapshotPayload"], "entries"> & {
        entries: TranscriptEntry<TranscriptMessage>[];
      };
    }
  | {
      kind: "delta";
      cursor: number;
      delta: Omit<Schemas["TranscriptDeltaPayload"], "entries"> & {
        entries: TranscriptEntry<TranscriptMessage>[];
      };
    };

export interface StreamHandlers<Event> {
  onEvent(event: Event): void;
  /** The connection dropped or the computer refused. The source can still reconnect by itself. */
  onError(error: ComputerApiError): void;
  /** The source stopped. Always the last callback, except after `close()`. */
  onClose(): void;
}

export interface StreamHandle {
  close(): void;
}

/** A change in the session list of a computer. */
export interface SessionListChange {
  /** The sessions that changed. Empty when the change can concern every session. */
  sessionIds: readonly string[];
  /** More than the named sessions changed: the labels, the folders, or a deleted session. */
  wholeList?: boolean;
  /**
   * A running turn only used a tool or made progress. The state and the requests of the session are
   * the same. A computer with an earlier release never says it.
   */
  activityOnly?: boolean;
  /** An always-on agent changed. Only a list read has its new state. */
  alwaysOn?: boolean;
}

/**
 * Sessions of the user's computers (US-012 to US-016). Every method talks to one computer and
 * throws `ComputerApiError`. `createComputerSessionsApi` implements it over a transport; the
 * fixtures implement it in memory.
 */
export interface SessionsApi extends SessionActionsApi {
  /**
   * One page of a computer's sessions, in the order of `options.order`. Automation runs and
   * subagents stay out, as in the desktop list. A text search also finds subagents, archived
   * sessions, and sessions in Later. A computer without the named profile gives an empty page.
   */
  list(computerId: string, options?: SessionListOptions): Promise<SessionListPage>;
  /**
   * Reports that some session of the computer changed. It has no new values: read them again. Every
   * caller shares one stream of the computer. After an error, call it again for a new stream.
   */
  watchList(computerId: string, handlers: StreamHandlers<SessionListChange>): StreamHandle;
  /** The encrypted list cache (Business Rule 35). Sign-out deletes it with the rest of the cache. */
  readCache(): Promise<CachedSessionList[]>;
  writeCache(lists: CachedSessionList[]): Promise<void>;

  get(ref: SessionRef): Promise<SessionSummary>;
  /** Clears the "done" and "failed" marks of a session the user opened. */
  markSeen(ref: SessionRef, options?: { acknowledgeBlockers: true }): Promise<void>;
  markFamilySeen(
    ref: SessionRef
  ): Promise<
    Pick<
      Schemas["SessionMarkSeenBatchResponse"],
      "marked" | "acknowledged" | "skipped" | "failures"
    >
  >;
  subagents(ref: SessionRef, cursor?: string): Promise<Schemas["SubagentListPayload"]>;
  /** The day cards of an always-on agent, the newest day first. At most 90 days. */
  dayCards(computerId: string, instanceId: string, limit: number): Promise<DayCard[]>;
  /** Stops the session and its running turn. A new message starts it again. */
  stop(ref: SessionRef): Promise<SessionStopState>;

  /** One page of the transcript: the newest, or the one before `beforeSequence`. */
  transcript(
    ref: SessionRef,
    options?: { beforeSequence?: number; limit?: number }
  ): Promise<TranscriptPageData>;
  /** Opens the live transcript. `cursor` is `transcriptStreamCursor` of the applied pages. */
  openTranscript(
    ref: SessionRef,
    cursor: SessionStreamCursor,
    handlers: StreamHandlers<TranscriptFrame>
  ): StreamHandle;

  /** Sends a prompt. The same `PromptSend` can go twice: its key makes the repeat harmless. */
  sendPrompt(ref: SessionRef, send: PromptSend): Promise<SendPromptResult>;
  /** Prompts that wait for the running turn to end, in order. */
  queuedPrompts(ref: SessionRef): Promise<QueuedInput[]>;
  /** Stops the running turn ("Stop"). The session stays open. */
  cancelTurn(ref: SessionRef): Promise<void>;

  uploadImage(ref: SessionRef, image: PreparedImage): Promise<PromptAttachmentRef>;
  /** Reads an image of the session as a local or `data:` URI. */
  attachmentImage(ref: SessionRef, attachmentId: string): Promise<AttachmentImage>;

  /**
   * Projects and agents for a new session (`GET /api/mobile/session-options`). With a workspace the
   * agents are its own over the global ones, and only those can start a session there. Without one
   * they are the global agents.
   */
  options(computerId: string, workspaceId?: string): Promise<SessionOptions>;
  /** Creates an empty session with the project and agent defaults. */
  create(computerId: string, input: NewSessionInput): Promise<SessionSummary>;
}
