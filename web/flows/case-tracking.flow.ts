import { defineFlow } from "@protohq/cli/flow";

/** One case in three views. */
export const flow = defineFlow({
  title: "Case tracking: one case",
  spec: "case-tracking-view",
  start: ["flow-5"],
  nodes: { "flow-5": { proto: "case-tracking-02-case", state: "flow-5", end: true } },
  edges: [],
});
