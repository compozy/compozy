import { defineFlow } from "@protohq/cli/flow";

/** The operator states a result and withdraws it. */
export const flow = defineFlow({
  title: "Case tracking: state a result",
  spec: "case-tracking-view",
  description:
    "A person marks a case as resolved or as no action needed, and withdraws the result.",
  start: ["flow-2"],
  nodes: {
    "flow-2": { proto: "case-tracking-02-case", state: "flow-2" },
    "result-confirm": { proto: "case-tracking-02-case", state: "result-confirm" },
    "result-error": { proto: "case-tracking-02-case", state: "result-error" },
    "result-live": { proto: "case-tracking-02-case", state: "result-live" },
    "result-resolved": { proto: "case-tracking-02-case", state: "result-resolved" },
    "result-live-stated": {
      proto: "case-tracking-02-case",
      state: "result-live-stated",
      end: true,
    },
    "result-no-action": { proto: "case-tracking-02-case", state: "result-no-action", end: true },
    "result-withdrawn-events": {
      proto: "case-tracking-02-case",
      state: "result-withdrawn-events",
      end: true,
    },
  },
  edges: [
    ["flow-2", "result-confirm", { on: "Mark as resolved", kind: "overlay" }],
    ["flow-2", "result-live", { on: "State result", kind: "overlay" }],
    ["result-live", "result-live-stated", { on: "Mark as resolved", kind: "overlay" }],
    ["result-confirm", "result-resolved", { on: "Mark as resolved", kind: "overlay" }],
    ["result-confirm", "result-error", { on: "The result is not saved", kind: "overlay" }],
    ["result-error", "result-resolved", { on: "Mark as resolved", kind: "overlay" }],
    ["flow-2", "result-no-action", { on: "Mark as no action needed", kind: "overlay" }],
    ["result-resolved", "result-withdrawn-events", { on: "Withdraw result", kind: "overlay" }],
  ],
});
