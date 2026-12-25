// What the reader opened and closed in the transcripts. A transcript mounts only the rows near its
// viewport, and a session switch mounts all of them again, so a row cannot own the reader's choice.
// It stays in memory only: a new app starts with every transcript folded.

import type { QueryClient } from "@tanstack/react-query";

import type { SessionWorkGroupAnchor } from "@/components/assistant-ui/session-timeline-group-identity";

/** The sessions that keep their choices. The session the reader left first loses them first. */
const MAX_REMEMBERED_SESSIONS = 50;

/** What is open in one message: its groups of work, its turns and its changed files. */
export interface MessageExpansion {
  expandedWorkGroups: ReadonlySet<string>;
  /** Keeps an open group open while its calls change around it. */
  workGroupAnchors: ReadonlyMap<string, SessionWorkGroupAnchor>;
  expandedTurns: ReadonlySet<string>;
  expandedChangedFiles: ReadonlySet<string>;
}

/** The choices of one session's transcript. A disclosure without an entry has its default. */
export interface TranscriptDisclosures {
  /** By the path of the disclosure: its message, the part that holds it, its name there. */
  choices: Map<string, boolean>;
  /** By message id. */
  messages: Map<string, MessageExpansion>;
  /** The open groups of messages that one session sent. */
  inboundGroups: ReadonlySet<string>;
}

const sessionsByClient = new WeakMap<QueryClient, Map<string, TranscriptDisclosures>>();

/** The remembered choices of a session: the same object while the session is remembered. */
export function transcriptDisclosures(
  client: QueryClient,
  sessionId: string
): TranscriptDisclosures {
  const sessions = sessionsByClient.get(client) ?? new Map<string, TranscriptDisclosures>();
  sessionsByClient.set(client, sessions);
  const disclosures: TranscriptDisclosures = sessions.get(sessionId) ?? {
    choices: new Map(),
    messages: new Map(),
    inboundGroups: new Set(),
  };
  sessions.delete(sessionId);
  sessions.set(sessionId, disclosures);
  for (const oldest of sessions.keys()) {
    if (sessions.size <= MAX_REMEMBERED_SESSIONS) break;
    sessions.delete(oldest);
  }
  return disclosures;
}

export function rememberChoice(
  disclosures: TranscriptDisclosures | null,
  path: string | null,
  open: boolean
): void {
  if (path !== null) disclosures?.choices.set(path, open);
}

/** Holds what is open in a message, and nothing for a message that is folded. */
export function rememberMessageExpansion(
  disclosures: TranscriptDisclosures,
  messageId: string,
  expansion: MessageExpansion
): void {
  const open =
    expansion.expandedWorkGroups.size > 0 ||
    expansion.expandedTurns.size > 0 ||
    expansion.expandedChangedFiles.size > 0;
  if (open) disclosures.messages.set(messageId, expansion);
  else disclosures.messages.delete(messageId);
}

export function rememberInboundGroups(
  disclosures: TranscriptDisclosures,
  expanded: ReadonlySet<string>
): void {
  disclosures.inboundGroups = expanded;
}
