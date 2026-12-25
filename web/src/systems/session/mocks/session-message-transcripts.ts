import type { components } from "@compozy/client";
import type { TranscriptMessage } from "../types";
import { primarySessionFixture } from "./fixtures";

const workspace = primarySessionFixture.workspace_id ?? "ws_alpha";
const peer = "sess-c03f9d61b2e84a07";
const at = (minute: number) => new Date(Date.UTC(2026, 11, 11, 19, minute)).toISOString();

export const swarmNotice = [
  "[swarm sw_demo1] Updates for the lead:",
  "- Wake to reviewer: session stopped",
  "Read the feed with ext__swarm__read.",
].join("\n");

function prompt(id: string, text: string, minute: number, origin?: unknown): TranscriptMessage {
  return {
    id,
    role: "user",
    metadata: { message_id: id, turn_id: `turn-${id}`, timestamp: at(minute), origin },
    parts: [{ type: "text", text, state: "done" }],
  };
}

function accepted(id: string, minute: number): TranscriptMessage {
  const marker = {
    kind: "transcript_marker.prompt_accepted",
    summary: "Queued input accepted for dispatch.",
    occurred_at: at(minute),
    evidence: {
      queue_entry_id: `queue-${id}`,
      queue_position: 1,
      message_id: id,
      authored_text: swarmNotice,
      mode: "queue",
    },
  };
  return {
    id: `accepted-${id}`,
    role: "assistant",
    parts: [
      {
        type: "data-compozy-event",
        data: {
          type: "transcript_marker.created",
          session_id: primarySessionFixture.id,
          turn_id: `turn-${id}`,
          timestamp: at(minute),
          title: marker.kind,
          text: marker.summary,
          raw: marker,
        },
      },
    ],
  };
}

export const swarmAndOperatorTranscript: TranscriptMessage[] = [
  prompt("notice", swarmNotice, 10, { kind: "extension", provenance: "extension:swarm" }),
  accepted("notice", 10),
  {
    id: "turn-notice",
    role: "assistant",
    parts: [
      {
        type: "text",
        text: "The reviewer stopped before receiving the update. I’ll check the feed.",
        state: "done",
      },
    ],
  },
  prompt("literal", swarmNotice, 11, { kind: "operator" }),
  accepted("literal", 11),
];

export const billingPeer = {
  ...primarySessionFixture,
  id: peer,
  agent_name: "codex",
  name: "Billing reviewer",
};

export const interleavedExchangesTranscript: TranscriptMessage[] = [
  prompt("request", "Check the retry budget with the billing reviewer.", 12),
  {
    id: "msg-budget-send",
    role: "assistant",
    metadata: { turn_id: "turn-request" },
    parts: [
      {
        type: "tool-compozy__session_prompt",
        toolCallId: "send-budget",
        state: "output-available",
        input: {
          session_id: peer,
          message:
            "Is the retry budget per request or per job?\nPlease include the setting that controls it.",
        },
        output: { status: "accepted" },
      },
      {
        type: "data-compozy-session-message",
        timestamp: at(12),
        data: {
          tool_call_id: "send-budget",
          message_id: "ask-budget",
          target_session_id: peer,
          target_workspace_id: workspace,
          reply_watch_id: "watch-budget",
          state: "done",
        },
      },
    ] as unknown as TranscriptMessage["parts"],
  },
  prompt("progress", "I found the setting. I’m checking how retries share it.", 13, {
    kind: "session",
    session_id: peer,
    workspace_id: workspace,
    title_at_send: billingPeer.name,
    agent_name: billingPeer.agent_name,
    in_reply_to: "ask-budget",
    hop: 1,
  }),
  {
    id: "reply-budget",
    role: "system",
    metadata: {
      timestamp: at(14),
      synthetic: {
        kind: "session_reply",
        wake_event_id: "watch-budget",
        child_session_id: peer,
        child_workspace_id: workspace,
        child_agent_name: billingPeer.agent_name,
        reason: "completed",
        summary: "Per job. All requests share the same `retry_budget` counter.",
      },
    },
    parts: [{ type: "text", text: "Session reply received.", state: "done" }],
  },
];

function sentAnswer(turn: string, text: string, interim: boolean) {
  return {
    id: turn,
    role: "assistant",
    parts: [{ type: "text", text, state: "done" }],
    sent_replies: [
      {
        watch_id: "watch-retries",
        message_id: "retries",
        answer_id: `answer-${turn}`,
        turn_id: turn,
        sender_session_id: peer,
        sender_workspace_id: workspace,
        sender_title: billingPeer.name,
        outcome: "completed",
        interim,
      },
    ],
  } satisfies TranscriptMessage & { sent_replies: components["schemas"]["SessionReplySent"][] };
}

export const sentRepliesTranscript = [
  prompt("retries", "Can you check whether the retry limit applies to each job?", 15, {
    kind: "session",
    session_id: peer,
    workspace_id: workspace,
    title_at_send: billingPeer.name,
    agent_name: billingPeer.agent_name,
    hop: 1,
    notify_on_complete: true,
    reply_watch_id: "watch-retries",
  }),
  sentAnswer(
    "turn-retries",
    "The limit applies to each job. I’m waiting for the retry tests to finish.",
    true
  ),
  sentAnswer(
    "turn-results",
    "All 12 tests passed. Requests in the same job share one retry counter.",
    false
  ),
];
