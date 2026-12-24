import { defineFlow } from "@protohq/cli/flow";

/**
 * Pause and resume a swarm, react to a usage limit, an archived lead, or a run where nobody
 * works, and finish the swarm (US-011, US-013, US-014, US-016, US-025).
 */
export const flow = defineFlow({
  title: "Steer, limit, and stop a swarm",
  spec: "swarm",
  description:
    "An operator pauses and resumes a swarm, handles a usage limit, an archived lead, or a run where nobody works, and finishes the swarm.",
  start: ["overview-working", "paused-limit", "lead-archived", "quiet"],
  nodes: {
    "overview-working": { proto: "overview-working", state: "working" },
    "paused-operator": { proto: "overview-working", state: "paused" },
    "messages-paused": { proto: "swarm-07-messages", state: "paused" },
    "paused-limit": { proto: "overview-working", state: "limit" },
    "lead-archived": { proto: "overview-working", state: "lead-archived" },
    quiet: { proto: "overview-working", state: "quiet" },
    "finish-dialog": { proto: "overview-working", state: "finish-confirm" },
    "overview-finished": { proto: "overview-result", state: "delivered" },
    "messages-finished": { proto: "swarm-07-messages", state: "finished", end: true },
    "messages-compose": { proto: "swarm-07-messages", state: "compose-mention", end: true },
  },
  edges: [
    ["overview-working", "paused-operator", { on: "Pause the swarm" }],
    ["overview-working", "finish-dialog", { on: "Finish the swarm", kind: "overlay" }],
    ["paused-operator", "messages-paused", { on: "Conversation" }],
    ["paused-operator", "overview-working", { on: "Resume the swarm" }],
    ["messages-paused", "overview-working", { on: "Resume swarm" }],
    ["paused-limit", "finish-dialog", { on: "Finish the swarm", kind: "overlay" }],
    ["lead-archived", "overview-working", { on: "Bring the lead back" }],
    ["lead-archived", "overview-finished", { on: "Close the swarm" }],
    ["quiet", "overview-working", { on: "Ask the lead to continue" }],
    ["quiet", "messages-compose", { on: "Conversation" }],
    ["finish-dialog", "overview-working", { on: "Keep working" }],
    ["finish-dialog", "overview-finished", { on: "Finish the swarm" }],
    ["overview-finished", "messages-finished", { on: "Conversation" }],
  ],
});
