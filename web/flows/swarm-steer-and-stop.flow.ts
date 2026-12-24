import { defineFlow } from "@protohq/cli/flow";

/**
 * Pause and resume a swarm, change its limits, react to a usage limit, an archived lead, or a run
 * where nobody works, finish the swarm, and open an earlier one (US-011, US-013, US-014, US-016, US-025).
 */
export const flow = defineFlow({
  title: "Steer, limit, and stop a swarm",
  spec: "swarm",
  description:
    "An operator pauses and resumes a swarm, changes its limits, handles a usage limit, an archived lead, or a run where nobody works, finishes the swarm, and opens an earlier one.",
  start: ["overview-working", "usage-partial", "paused-limit", "lead-archived", "quiet"],
  nodes: {
    "overview-working": { proto: "overview-working", state: "working" },
    "usage-partial": { proto: "overview-working", state: "partial-facts" },
    "limits-form": { proto: "overview-working", state: "limits" },
    "limits-error": { proto: "overview-working", state: "limits-error" },
    "earlier-swarms": { proto: "overview-working", state: "earlier-swarms" },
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
    ["overview-working", "limits-form", { on: "Limits", kind: "overlay" }],
    [
      "overview-working",
      "earlier-swarms",
      { on: "Better browser inside the app", kind: "overlay" },
    ],
    ["usage-partial", "limits-form", { on: "Limits", kind: "overlay" }],
    ["limits-form", "limits-error", { on: "Save limits" }],
    ["limits-form", "overview-working", { on: "Save limits" }],
    ["limits-error", "overview-working", { on: "Save limits" }],
    ["earlier-swarms", "overview-finished", { on: "Auth token rotation" }],
    ["overview-working", "finish-dialog", { on: "Finish the swarm", kind: "overlay" }],
    ["paused-operator", "messages-paused", { on: "Conversation" }],
    ["paused-operator", "overview-working", { on: "Resume the swarm" }],
    ["messages-paused", "overview-working", { on: "Resume swarm" }],
    ["paused-limit", "limits-form", { on: "Raise the limit", kind: "overlay" }],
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
