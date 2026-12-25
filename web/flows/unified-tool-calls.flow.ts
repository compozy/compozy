import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Unified tool calls",
  spec: "unified-tool-calls",
  start: ["cross-harness"],
  nodes: {
    "cross-harness": { proto: "unified-tool-calls-01-rows", state: "cross-harness" },
    "native-tools": { proto: "unified-tool-calls-01-rows", state: "native-tools" },
    "mcp-tools": { proto: "unified-tool-calls-01-rows", state: "mcp-tools" },
    "failed-shell": { proto: "unified-tool-calls-01-rows", state: "failed-shell" },
    outcomes: { proto: "unified-tool-calls-01-rows", state: "outcomes" },
    "smart-disclosure": { proto: "unified-tool-calls-01-rows", state: "smart-disclosure" },

    "before-after": { proto: "unified-tool-calls-02-live-and-groups", state: "before-after" },
    "mixed-group-collapsed": {
      proto: "unified-tool-calls-02-live-and-groups",
      state: "mixed-group-collapsed",
    },
    "mixed-group-expanded": {
      proto: "unified-tool-calls-02-live-and-groups",
      state: "mixed-group-expanded",
    },
    "failed-internal-read": {
      proto: "unified-tool-calls-02-live-and-groups",
      state: "failed-internal-read",
      end: true,
    },
    "live-stream": { proto: "unified-tool-calls-02-live-and-groups", state: "live-stream" },

    "quiet-matched-approval": {
      proto: "unified-tool-calls-03-permissions-and-inspector",
      state: "quiet-matched-approval",
    },
    "turn-permissions-audit": {
      proto: "unified-tool-calls-03-permissions-and-inspector",
      state: "turn-permissions-audit",
    },
    "visible-decisions": {
      proto: "unified-tool-calls-03-permissions-and-inspector",
      state: "visible-decisions",
    },
    "expanded-inspector": {
      proto: "unified-tool-calls-03-permissions-and-inspector",
      state: "expanded-inspector",
      end: true,
    },
  },
  edges: [
    ["cross-harness", "native-tools", { on: "Search for scheduling tools" }],
    ["native-tools", "mcp-tools", { on: "List scheduled posts" }],
    ["mcp-tools", "smart-disclosure", { on: "Review local changes" }],
    ["cross-harness", "failed-shell", { on: "Script duration check fails" }],
    ["failed-shell", "outcomes", { on: "Compare the failure with a declined call" }],
    ["outcomes", "visible-decisions", { on: "Review permission decisions" }],
    ["smart-disclosure", "before-after", { on: "Compare work summaries for the AGY session" }],

    ["before-after", "mixed-group-collapsed", { on: "View the updated summary" }],
    ["mixed-group-collapsed", "mixed-group-expanded", { on: "Expand the work group" }],
    ["mixed-group-expanded", "mixed-group-collapsed", { on: "Collapse the work group" }],
    ["mixed-group-expanded", "failed-internal-read", { on: "A schema read fails" }],
    ["mixed-group-expanded", "live-stream", { on: "A new tool call starts" }],
    ["live-stream", "quiet-matched-approval", { on: "Inspect the approved search" }],

    ["quiet-matched-approval", "turn-permissions-audit", { on: "Provider omits the call ID" }],
    ["turn-permissions-audit", "visible-decisions", { on: "Operator approves a file write" }],
    ["visible-decisions", "expanded-inspector", { on: "Publish post" }],
  ],
});
