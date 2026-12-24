import { defineFlow } from "@protohq/cli/flow";

/**
 * Answer a member that needs the operator in Overview, check the calm run and two members that
 * wait for each other, open the member in Team, and follow up in Conversation (US-010, US-020,
 * US-021, US-022).
 */
export const flow = defineFlow({
  title: "Answer a member",
  spec: "swarm",
  description:
    "An operator answers a question in Overview, tells one of two blocked members to go first, opens the member that asks in Team, and follows up in Conversation.",
  start: ["working", "needs-you-many", "waiting-chain"],
  nodes: {
    working: { proto: "overview-working", state: "working" },
    "needs-you-many": { proto: "overview-working", state: "needs-many" },
    calm: { proto: "overview-working", state: "calm" },
    "waiting-chain": { proto: "overview-working", state: "deadlock" },
    team: { proto: "team-tab", state: "working" },
    "member-question": { proto: "member-view", state: "member-question" },
    conversation: { proto: "conversation-view", state: "highlights" },
    "conversation-sent": { proto: "conversation-view", state: "receipt-waiting", end: true },
  },
  edges: [
    ["working", "calm", { on: "Yes, share one profile" }],
    ["working", "team", { on: "Team" }],
    ["needs-you-many", "conversation", { on: "Conversation" }],
    ["calm", "team", { on: "Team" }],
    ["waiting-chain", "calm", { on: "Let s1-stream go first" }],
    ["team", "member-question", { on: "s2-native" }],
    ["member-question", "conversation", { on: "Message" }],
    ["conversation", "working", { on: "Answer" }],
    ["conversation", "conversation-sent", { on: "Send message" }],
  ],
});
