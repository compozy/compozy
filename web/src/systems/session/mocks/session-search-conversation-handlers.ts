import type { TextUIPart } from "ai";
import { HttpResponse } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";
import { sessionNotFoundResponse } from "./session-not-found";

import type { PartMetadata } from "../lib/message-part-metadata";
import { searchWords } from "../lib/session-search-text";
import type {
  SessionPayload,
  SessionTranscriptOutlineResponse,
  SessionTranscriptSearchMode,
  SessionTranscriptSearchResponse,
  TranscriptMessage,
} from "../types";
import type { SearchableMessage, SearchableSession } from "./session-search-fixtures";
import {
  searchFixtureHasWords,
  searchFixtureSegments,
  searchFixtureSnippet,
} from "./session-search-handlers";

const SESSION_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}";
const TRANSCRIPT_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript";
const SEARCH_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/search";
const GOAL_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/goal";
const INTERACTIONS_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/interactions";
const CLARIFICATIONS_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/clarifications";
const OUTLINE_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/outline";

function turnId(message: SearchableMessage): string {
  return `turn-${message.sequence}`;
}

function senderId(message: SearchableMessage): string {
  return `search-sender-${message.sequence}`;
}

function sender({ session }: SearchableSession, message: SearchableMessage) {
  return message.senderTitle === undefined
    ? undefined
    : {
        kind: "session",
        session_id: senderId(message),
        workspace_id: session.workspace_id ?? "",
        hop: 1,
        title_at_send: message.senderTitle,
      };
}

/** The sessions that this conversation reads: its own and those that sent it a message. */
function conversationSessions({
  session,
  messages,
}: SearchableSession): ReadonlyMap<string, SessionPayload> {
  const sessions = new Map([[session.id, session]]);
  for (const message of messages) {
    if (message.senderTitle === undefined) continue;
    const id = senderId(message);
    sessions.set(id, { ...session, id, name: message.senderTitle });
  }
  return sessions;
}

function transcriptMessage(
  entry: SearchableSession,
  message: SearchableMessage
): TranscriptMessage {
  const id = `message-${message.sequence}`;
  const part: TextUIPart & PartMetadata = {
    type: "text",
    text: message.text,
    state: "done",
    turnId: turnId(message),
    timestamp: message.at,
  };
  return {
    id,
    role: message.author === "agent" ? "assistant" : "user",
    metadata: {
      turn_id: turnId(message),
      message_id: id,
      timestamp: message.at,
      origin: sender(entry, message),
    },
    parts: [part],
  };
}

function searchConversation(
  messages: readonly SearchableMessage[],
  text: string,
  mode: SessionTranscriptSearchMode
): SessionTranscriptSearchResponse {
  const literal = text.trim().toLowerCase();
  const words = searchWords(text);
  const needles = mode === "words" ? words : [literal];
  const isFound = ({ text: said }: SearchableMessage) =>
    mode === "words"
      ? searchFixtureHasWords(said, words)
      : literal !== "" && said.toLowerCase().includes(literal);
  return {
    matches: messages.flatMap(message => {
      if (!isFound(message)) return [];
      const snippet = searchFixtureSnippet(message.text, needles);
      return [
        {
          role: message.author === "agent" ? "assistant" : "user",
          sequence: message.sequence,
          snippet,
          turn_id: turnId(message),
          // Each message has one part. The jump uses it to keep the text clear of the find list.
          part_index: 0,
          field: "text",
          segments: mode === "words" ? searchFixtureSegments(snippet, words) : undefined,
        },
      ];
    }),
    truncated: false,
  };
}

function outlineConversation(entry: SearchableSession): SessionTranscriptOutlineResponse {
  const { messages } = entry;
  return {
    entries: messages.flatMap((message, position) => {
      if (message.author === "agent") return [];
      const reply = messages[position + 1];
      return [
        {
          at: message.at,
          origin: sender(entry, message),
          preview: message.text,
          reply_preview: reply?.author === "agent" ? reply.text : "",
          sequence: message.sequence,
          turn_id: turnId(message),
        },
      ];
    }),
  };
}

/** The conversation of one searched session: its messages, its search and its outline. */
export function searchedConversationHandlers(entry: SearchableSession) {
  const { messages } = entry;
  const sessions = conversationSessions(entry);
  return [
    compozyApiMock.get(SESSION_ROUTE, ({ params }) => {
      const session = sessions.get(String(params.session_id));
      return session === undefined
        ? sessionNotFoundResponse(String(params.session_id))
        : HttpResponse.json({ session });
    }),
    compozyApiMock.get(GOAL_ROUTE, () => HttpResponse.json({ goal: null })),
    compozyApiMock.get(INTERACTIONS_ROUTE, () => HttpResponse.json({ interactions: [] })),
    compozyApiMock.get(CLARIFICATIONS_ROUTE, () => HttpResponse.json({ clarifications: [] })),
    // The composer asks whether it can offer dictation, and a browser with WebGPU asks for the model.
    compozyApiMock.get("/api/voice", () =>
      HttpResponse.json({ enabled: false, max_bytes: 25 * 1024 * 1024, language: "" })
    ),
    compozyApiMock.get("/api/voice/local-model", () =>
      HttpResponse.json({ state: "absent", downloaded_bytes: 0, total_bytes: 593_000_000 })
    ),
    compozyApiMock.get(TRANSCRIPT_ROUTE, () =>
      HttpResponse.json({
        entries: messages.map(message => ({
          message: transcriptMessage(entry, message),
          sequence: message.sequence,
          start_sequence: message.sequence,
        })),
        epoch: 1,
        generation: 1,
        has_older: false,
        limit: 200,
        max_sequence: messages.at(-1)?.sequence ?? 0,
      })
    ),
    compozyApiMock.get(SEARCH_ROUTE, ({ request }) => {
      const params = new URL(request.url).searchParams;
      const mode = params.get("match") === "words" ? "words" : "literal";
      return HttpResponse.json(searchConversation(messages, params.get("q") ?? "", mode));
    }),
    compozyApiMock.get(OUTLINE_ROUTE, () => HttpResponse.json(outlineConversation(entry))),
  ];
}
