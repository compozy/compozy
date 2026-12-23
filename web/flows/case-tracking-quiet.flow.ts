import { defineFlow } from "@protohq/cli/flow";

/** Heartbeats that called no model, and a source that failed. */
export const flow = defineFlow({
  title: "Case tracking: quiet heartbeats",
  spec: "case-tracking-view",
  description:
    "A person checks that a silent agent was working, and sees a failed source as a failure.",
  start: ["list", "quiet-pt"],
  nodes: {
    list: { proto: "case-tracking-01-list", state: "default" },
    default: { proto: "case-tracking-03-quiet", state: "default" },
    "group-open": { proto: "case-tracking-03-quiet", state: "group-open", end: true },
    "source-failed": { proto: "case-tracking-03-quiet", state: "source-failed" },
    "source-failed-week": {
      proto: "case-tracking-03-quiet",
      state: "source-failed-week",
      end: true,
    },
    "called-model": { proto: "case-tracking-03-quiet", state: "called-model", end: true },
    "not-recorded": { proto: "case-tracking-03-quiet", state: "not-recorded", end: true },
    history: { proto: "case-tracking-03-quiet", state: "history", end: true },
    paused: { proto: "case-tracking-03-quiet", state: "paused", end: true },
    empty: { proto: "case-tracking-03-quiet", state: "empty", end: true },
    loading: { proto: "case-tracking-03-quiet", state: "loading" },
    error: { proto: "case-tracking-03-quiet", state: "error" },
    "quiet-pt": { proto: "case-tracking-03-quiet", state: "default-pt" },
    "quiet-failed-pt": { proto: "case-tracking-03-quiet", state: "source-failed-pt", end: true },
  },
  edges: [
    ["list", "loading", { on: "Quiet heartbeats" }],
    ["loading", "default", { on: "The read ends", kind: "overlay" }],
    ["loading", "error", { on: "The read fails", kind: "overlay" }],
    ["error", "default", { on: "Try again", kind: "overlay" }],
    ["loading", "empty", { on: "No heartbeat ran yet", kind: "overlay" }],
    ["default", "group-open", { on: "Nothing found", kind: "overlay" }],
    ["default", "source-failed", { on: "A source fails", kind: "overlay" }],
    ["source-failed", "source-failed-week", { on: "Last 7 days", kind: "overlay" }],
    ["default", "not-recorded", { on: "Last 7 days", kind: "overlay" }],
    ["default", "history", { on: "Last 7 days", kind: "overlay" }],
    ["default", "called-model", { on: "A heartbeat finds work", kind: "overlay" }],
    ["default", "paused", { on: "An agent is paused", kind: "overlay" }],
    ["quiet-pt", "quiet-failed-pt", { on: "Uma origem falha", kind: "overlay" }],
  ],
});
