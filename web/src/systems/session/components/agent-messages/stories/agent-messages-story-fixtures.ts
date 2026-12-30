import type { ThreadMessage } from "@assistant-ui/react";
import { QueryClient } from "@tanstack/react-query";

import type { AgentIdentitySource } from "@/systems/agent";
import {
  ANSWER,
  LONG_MESSAGE,
  QUESTION,
  STORY_WORKSPACE_ID,
  at,
} from "@/systems/session/components/session-messages/stories/session-message-story-fixtures";
import {
  transcriptRowKey,
  type AgentMessageDerivedText,
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessagePeer,
  type AgentMessageSection,
  type TranscriptRowKey,
} from "@/systems/session/lib/agent-message-types";
import { sessionDetailOptions } from "@/systems/session/lib/query-options";
import { SESSION_MESSAGE_PART_NAME } from "@/systems/session/lib/session-message-payload";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";

export const STORY_SESSION_ID = "sess-general-lead";
export const EMPTY_DURABLE_IDS: ReadonlySet<string> = new Set<string>();
export const EMPTY_INTERACTIONS: ReadonlyMap<string, never> = new Map<string, never>();

export const PEER_BILLING: AgentMessagePeer = {
  sessionId: "sess-7f3a2c11d09e4b58",
  workspaceId: STORY_WORKSPACE_ID,
  agentName: "billing",
  titleAtSend: "Refactor billing",
};

export const PEER_REVIEWER: AgentMessagePeer = {
  sessionId: "sess-c03f9d61b2e84a07",
  workspaceId: STORY_WORKSPACE_ID,
  agentName: "reviewer",
  titleAtSend: "Billing reviewer",
};

export const PEER_DOCS: AgentMessagePeer = {
  sessionId: "sess-91d0aa3c55e7b201",
  workspaceId: "ws_site",
  agentName: "docs",
  titleAtSend: "Docs sweep",
};

const STORY_AGENTS: readonly AgentIdentitySource[] = [
  {
    name: "general",
    label: "General",
    resolved_appearance: { version: 1, avatar: "icon", icon: "sparkles", color: "#8a8f98" },
  },
  {
    name: "billing",
    label: "Billing",
    resolved_appearance: {
      version: 1,
      avatar: "character",
      character: "robots/magnet",
      color: "#e8b04a",
    },
  },
  {
    name: "reviewer",
    label: "Reviewer",
    resolved_appearance: {
      version: 1,
      avatar: "character",
      character: "animals/owl",
      color: "#6898e8",
    },
  },
  {
    name: "docs",
    label: "Docs",
    resolved_appearance: {
      version: 1,
      avatar: "character",
      character: "animals/cat",
      color: "#63b98f",
    },
  },
];

export const storyCatalog = () => STORY_AGENTS;

export function makeMessage(
  id: string,
  role: "user" | "assistant" | "system",
  content: unknown[],
  custom?: Record<string, unknown>
): ThreadMessage {
  return {
    id,
    role,
    content,
    createdAt: new Date(at(0)),
    metadata: { custom: custom ?? {} },
  } as unknown as ThreadMessage;
}

export function makeIndex(
  sections: readonly AgentMessageSection[],
  textByRow: ReadonlyMap<TranscriptRowKey, AgentMessageDerivedText> = new Map()
): AgentMessageIndex {
  const itemByKey = new Map<string, AgentMessageItem>();
  for (const section of sections) {
    for (const item of section.items) {
      itemByKey.set(item.key, item);
    }
  }
  return {
    marks: [],
    sections,
    markByAnchor: new Map(),
    hidden: new Set(),
    markOfItem: new Map(),
    itemByKey,
    textByRow,
  };
}

export function makeItem(
  overrides: Partial<AgentMessageItem> & Pick<AgentMessageItem, "key" | "row">
): AgentMessageItem {
  return {
    source: "received",
    direction: "in",
    verb: "tells",
    peers: [PEER_BILLING],
    timestampMs: at(0),
    answers: [],
    wait: null,
    interim: false,
    held: false,
    send: null,
    receipt: null,
    ...overrides,
  };
}

export function makeQueryClient(): QueryClient {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  for (const peer of [PEER_BILLING, PEER_REVIEWER, PEER_DOCS]) {
    client.setQueryData(sessionDetailOptions(peer.workspaceId, peer.sessionId).queryKey, {
      ...primarySessionFixture,
      id: peer.sessionId,
      name: peer.titleAtSend ?? peer.sessionId,
      agent_name: peer.agentName ?? "claude",
      workspace_id: peer.workspaceId,
    });
  }
  return client;
}

const OP_MOMENT_MSG = makeMessage("m-op-1", "user", [
  { type: "text", text: "Coordinate the retry budget split before opening both PRs." },
]);
const AGENT_MOMENT_MSG = makeMessage("m-agent-1", "assistant", [
  {
    type: "text",
    id: "txt-agent-1",
    text: "Checking with Billing reviewer and Docs sweep now.",
    timestamp: new Date(at(2)).toISOString(),
  },
]);
const OPENING_MSG = makeMessage("m-open", "user", [{ type: "text", text: QUESTION }], {
  origin: {
    kind: "session",
    session_id: PEER_BILLING.sessionId,
    workspace_id: PEER_BILLING.workspaceId,
    agent_name: PEER_BILLING.agentName,
    title_at_send: PEER_BILLING.titleAtSend,
    notify_on_complete: true,
  },
});
const DOCS_MSG = makeMessage("m-docs", "user", [
  { type: "text", text: "I also noticed the billing docs mention a per-job cap of 5." },
]);
const ANSWER_QUOTED_MSG = makeMessage("m-ans", "assistant", [
  { type: "text", id: "txt-ans", text: ANSWER, timestamp: new Date(at(3)).toISOString() },
]);
const SENT_CONTEXT_MSG = makeSentMessage(
  "m-sent-ctx",
  "call-ctx",
  PEER_DOCS,
  "Update the table once PR 2 lands so the docs match."
);
const SENT_FOLLOWUP_MSG = makeSentMessage(
  "m-sent-2",
  "call-2",
  PEER_DOCS,
  "Keep the old section until the flag is removed."
);
const LONG_MSG = makeMessage("m-long", "user", [{ type: "text", text: LONG_MESSAGE }]);
const FILES_MSG = makeMessage(
  "m-files",
  "user",
  [
    { type: "text", text: "Attached the current retry config and notes." },
    {
      type: "data",
      name: "compozy-attachment",
      data: { id: "att-1", name: "billing.toml", mime_type: "text/plain", bytes: 812 },
    },
  ],
  { attachments: [{ id: "att-1", bytes: 812 }] }
);

const WAITING_MSG = makeSentMessage(
  "m-wait",
  "call-wait",
  PEER_REVIEWER,
  "Does webhook retry share the same budget?",
  { replyWatchId: "rw-wait", useGenericDataPart: true }
);

const FAILED_SEND_MSG = makeSentMessage(
  "m-send-fail",
  "call-fail",
  PEER_REVIEWER,
  "Ping when the migration completes.",
  { state: "error", error: "Target session is closed." }
);

function makeSentMessage(
  id: string,
  toolCallId: string,
  target: AgentMessagePeer,
  message: string,
  options: {
    state?: string;
    error?: string;
    replyWatchId?: string;
    useGenericDataPart?: boolean;
  } = {}
): ThreadMessage {
  const dataPayload = {
    tool_call_id: toolCallId,
    target_session_id: target.sessionId,
    target_workspace_id: target.workspaceId,
    ...(options.replyWatchId ? { reply_watch_id: options.replyWatchId } : {}),
    state: options.state ?? "done",
  };
  const dataPart = options.useGenericDataPart
    ? { type: "data", name: SESSION_MESSAGE_PART_NAME.replace(/^data-/, ""), data: dataPayload }
    : { type: "data-compozy-session-message", data: dataPayload };
  return makeMessage(id, "assistant", [
    {
      type: "tool-call",
      toolCallId,
      toolName: "compozy__session_prompt",
      args: { message },
      ...(options.error ? { isError: true, result: { error: { message: options.error } } } : {}),
    },
    dataPart,
  ]);
}

function replyMessage(id: string, outcome: string, text: string, truncated = false): ThreadMessage {
  return makeMessage(id, "system", [], {
    synthetic: {
      kind: "session_reply",
      wake_event_id: `rw-${id}`,
      child_session_id: PEER_REVIEWER.sessionId,
      child_workspace_id: PEER_REVIEWER.workspaceId,
      child_agent_name: PEER_REVIEWER.agentName,
      child_title: PEER_REVIEWER.titleAtSend,
      reason: outcome,
      summary: text,
      reply_truncated: truncated,
    },
  });
}

export const CORE_MESSAGES: readonly ThreadMessage[] = [
  OPENING_MSG,
  OP_MOMENT_MSG,
  DOCS_MSG,
  AGENT_MOMENT_MSG,
  ANSWER_QUOTED_MSG,
  SENT_CONTEXT_MSG,
  SENT_FOLLOWUP_MSG,
  LONG_MSG,
  FILES_MSG,
];

export const CORE_INDEX = makeIndex(
  [
    {
      moment: null,
      items: [
        makeItem({
          key: "opening",
          source: "received",
          direction: "in",
          verb: "asks",
          peers: [PEER_BILLING],
          timestampMs: at(0),
          row: transcriptRowKey(OPENING_MSG.id, null),
        }),
      ],
    },
    {
      moment: { row: transcriptRowKey(OP_MOMENT_MSG.id, null), writer: "operator" },
      items: [
        makeItem({
          key: "docs-note",
          source: "received",
          direction: "in",
          verb: "tells",
          peers: [PEER_DOCS],
          timestampMs: at(1),
          row: transcriptRowKey(DOCS_MSG.id, null),
        }),
      ],
    },
    {
      moment: { row: transcriptRowKey(AGENT_MOMENT_MSG.id, "text:txt-agent-1"), writer: "agent" },
      items: [
        makeItem({
          key: "ans-quoted",
          source: "answer",
          direction: "out",
          verb: "answers",
          peers: [PEER_BILLING, PEER_DOCS],
          timestampMs: at(3),
          row: transcriptRowKey(ANSWER_QUOTED_MSG.id, "text:txt-ans"),
          answers: ["opening"],
        }),
        makeItem({
          key: "sent-ctx",
          source: "sent",
          direction: "out",
          verb: "tells",
          peers: [PEER_DOCS],
          timestampMs: at(4),
          row: transcriptRowKey(SENT_CONTEXT_MSG.id, "session-message:call-ctx"),
          send: "sent",
        }),
        makeItem({
          key: "sent-cont",
          source: "sent",
          direction: "out",
          verb: "tells",
          peers: [PEER_DOCS],
          timestampMs: at(5),
          row: transcriptRowKey(SENT_FOLLOWUP_MSG.id, "session-message:call-2"),
          send: "sent",
        }),
        makeItem({
          key: "long-body",
          source: "received",
          direction: "in",
          verb: "tells",
          peers: [PEER_BILLING],
          timestampMs: at(12),
          row: transcriptRowKey(LONG_MSG.id, null),
        }),
        makeItem({
          key: "files-msg",
          source: "received",
          direction: "in",
          verb: "tells",
          peers: [PEER_BILLING],
          timestampMs: at(14),
          row: transcriptRowKey(FILES_MSG.id, null),
        }),
      ],
    },
  ],
  new Map([
    [
      transcriptRowKey(AGENT_MOMENT_MSG.id, "text:txt-agent-1"),
      { text: "Checking with Billing reviewer and Docs sweep now.", timestampMs: at(2) },
    ],
    [transcriptRowKey(ANSWER_QUOTED_MSG.id, "text:txt-ans"), { text: ANSWER, timestampMs: at(3) }],
  ])
);

export const OUTCOMES_MESSAGES: readonly ThreadMessage[] = [
  WAITING_MSG,
  FAILED_SEND_MSG,
  replyMessage("m-rep-interim", "completed", "Checking webhook middleware first…"),
  replyMessage("m-rep-cut", "completed", ANSWER, true),
  replyMessage("m-rep-fail", "failed", "Provider error: rate limit exceeded (429)."),
  replyMessage("m-rep-cancel", "canceled", "Stopped after checking retry.go."),
  replyMessage("m-rep-drop", "dropped", ""),
  replyMessage("m-rep-exp", "expired", ""),
  replyMessage("m-rep-unk", "unknown", ""),
];

function outcomeReplyItem(
  key: string,
  msgId: string,
  minute: number,
  extra: Partial<AgentMessageItem> = {}
): AgentMessageItem {
  return makeItem({
    key,
    source: "reply",
    direction: "in",
    verb: "answers",
    peers: [PEER_REVIEWER],
    timestampMs: at(minute),
    row: transcriptRowKey(msgId, null),
    ...extra,
  });
}

export const OUTCOMES_INDEX = makeIndex([
  {
    moment: null,
    items: [
      makeItem({
        key: "waiting",
        source: "sent",
        direction: "out",
        verb: "asks",
        peers: [PEER_REVIEWER],
        timestampMs: at(0),
        row: transcriptRowKey(WAITING_MSG.id, "session-message:call-wait"),
        wait: "open",
        held: true,
        send: "sent",
      }),
      makeItem({
        key: "failed-send",
        source: "sent",
        direction: "out",
        verb: "tells",
        peers: [PEER_REVIEWER],
        timestampMs: at(1),
        row: transcriptRowKey(FAILED_SEND_MSG.id, "session-message:call-fail"),
        send: "failed",
      }),
      outcomeReplyItem("interim", "m-rep-interim", 2, { interim: true }),
      outcomeReplyItem("cut-reply", "m-rep-cut", 3),
      outcomeReplyItem("failed-reply", "m-rep-fail", 4, { wait: "failed" }),
      outcomeReplyItem("canceled-reply", "m-rep-cancel", 5, { wait: "canceled" }),
      outcomeReplyItem("dropped-reply", "m-rep-drop", 6, { wait: "dropped" }),
      outcomeReplyItem("expired-reply", "m-rep-exp", 7, { wait: "expired" }),
      outcomeReplyItem("unknown-reply", "m-rep-unk", 8, { wait: "unknown" }),
    ],
  },
]);

export function buildLiveAppendScene(count: number): {
  messages: readonly ThreadMessage[];
  index: AgentMessageIndex;
} {
  const messages: ThreadMessage[] = Array.from({ length: count }, (_, idx) =>
    makeMessage(`m-live-${idx}`, "user", [
      { type: "text", text: `Live update #${idx + 1} from Refactor billing.` },
    ])
  );
  const items: AgentMessageItem[] = messages.map((msg, idx) =>
    makeItem({
      key: `live-${idx}`,
      source: "received",
      direction: idx % 2 === 0 ? "in" : "out",
      verb: "tells",
      peers: [PEER_BILLING],
      timestampMs: at(idx * 5),
      row: transcriptRowKey(msg.id, null),
    })
  );
  return { messages, index: makeIndex([{ moment: null, items }]) };
}
