import type { TextUIPart } from "ai";
import { HttpResponse } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";

import type { PartMetadata } from "../lib/message-part-metadata";
import { searchWords } from "../lib/session-search-text";
import type {
  SessionTranscriptOutlineResponse,
  SessionTranscriptSearchMode,
  SessionTranscriptSearchResponse,
  TranscriptMessage,
} from "../types";
import type { SearchableMessage, SearchableSession } from "./session-search-fixtures";
import { searchFixtureHasWords, searchFixtureSegments } from "./session-search-handlers";

const SESSION_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}";
const TRANSCRIPT_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript";
const SEARCH_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/search";
const OUTLINE_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/outline";

function turnId(message: SearchableMessage): string {
  return `turn-${message.sequence}`;
}

function sender(message: SearchableMessage) {
  return message.senderTitle === undefined
    ? undefined
    : {
        kind: "session",
        session_id: "search-sender",
        workspace_id: "",
        hop: 1,
        title_at_send: message.senderTitle,
      };
}

function transcriptMessage(message: SearchableMessage): TranscriptMessage {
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
      origin: sender(message),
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
  const isFound = ({ text: said }: SearchableMessage) =>
    mode === "words"
      ? searchFixtureHasWords(said, words)
      : literal !== "" && said.toLowerCase().includes(literal);
  return {
    matches: messages.flatMap(message =>
      isFound(message)
        ? [
            {
              role: message.author === "agent" ? "assistant" : "user",
              sequence: message.sequence,
              snippet: message.text,
              turn_id: turnId(message),
              segments: mode === "words" ? searchFixtureSegments(message.text, words) : undefined,
            },
          ]
        : []
    ),
    truncated: false,
  };
}

function outlineConversation(
  messages: readonly SearchableMessage[]
): SessionTranscriptOutlineResponse {
  return {
    entries: messages.flatMap((message, position) => {
      if (message.author === "agent") return [];
      const reply = messages[position + 1];
      return [
        {
          at: message.at,
          origin: sender(message),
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
export function searchedConversationHandlers({ session, messages }: SearchableSession) {
  return [
    compozyApiMock.get(SESSION_ROUTE, () => HttpResponse.json({ session })),
    compozyApiMock.get(TRANSCRIPT_ROUTE, () =>
      HttpResponse.json({
        entries: messages.map(message => ({
          message: transcriptMessage(message),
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
    compozyApiMock.get(OUTLINE_ROUTE, () => HttpResponse.json(outlineConversation(messages))),
  ];
}
