import { defineFlow } from "@protohq/cli/flow";

/**
 * Answer a member that needs the operator directly in Overview, handle send failure and retry,
 * verify the calm queue and waiting chain, inspect the member in Members, and follow up in
 * Messages (US-010, US-020, US-021, US-022).
 */
export const flow = defineFlow({
  title: "Answer a member",
  spec: "swarm",
  description:
    "An operator opens a pending question in Overview, sends or retries the answer, checks who waits on whom, inspects the member in Members, and follows up in Messages.",
  start: ["working", "needs-you-many", "waiting-chain"],
  nodes: {
    working: { proto: "swarm-05-overview", state: "working" },
    "needs-you-one": { proto: "swarm-05-overview", state: "needs-you-one" },
    "needs-you-many": { proto: "swarm-05-overview", state: "needs-you-many" },
    "answer-sending": { proto: "swarm-05-overview", state: "answer-sending" },
    "answer-failed": { proto: "swarm-05-overview", state: "answer-failed" },
    calm: { proto: "swarm-05-overview", state: "calm" },
    "waiting-chain": { proto: "swarm-05-overview", state: "waiting-chain" },
    "members-default": { proto: "swarm-08-members", state: "default" },
    "member-detail": { proto: "swarm-08-members", state: "detail" },
    "messages-mentions": { proto: "swarm-07-messages", state: "filter-mentions" },
    "messages-compose": { proto: "swarm-07-messages", state: "compose-mention" },
    "messages-live": { proto: "swarm-07-messages", state: "live", end: true },
  },
  edges: [
    [
      "working",
      "needs-you-one",
      { on: "How should nightly partner webhooks behave during the 90-second cutover?" },
    ],
    [
      "needs-you-one",
      "answer-sending",
      { on: "Queue webhooks in the outbox and flush after cutover" },
    ],
    [
      "needs-you-one",
      "answer-failed",
      { on: "Queue webhooks in the outbox and flush after cutover" },
    ],
    ["needs-you-one", "members-default", { on: "Members" }],
    ["answer-failed", "answer-sending", { on: "Retry" }],
    ["answer-sending", "calm", { on: "Overview" }],
    [
      "needs-you-many",
      "answer-sending",
      { on: "Queue webhooks in the outbox and flush after cutover" },
    ],
    ["needs-you-many", "messages-mentions", { on: "Messages" }],
    ["calm", "members-default", { on: "Members" }],
    ["waiting-chain", "members-default", { on: "api" }],
    ["members-default", "member-detail", { on: "rollout" }],
    ["member-detail", "messages-compose", { on: "Message" }],
    ["member-detail", "messages-live", { on: "Open in Messages" }],
    ["messages-compose", "messages-live", { on: "Send message" }],
    ["messages-mentions", "messages-live", { on: "All messages" }],
  ],
});
