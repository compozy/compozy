import { defineFlow } from "@protohq/cli/flow";

/** The same two cases in the two views that the operator kept: Story and Lanes. */
export const flow = defineFlow({
  title: "Case tracking: Story and Lanes",
  spec: "case-tracking-view",
  start: ["story-5", "story-7", "lanes-5", "lanes-7"],
  nodes: {
    "story-5": { proto: "case-tracking-01-story", state: "handoff" },
    "story-5-open": { proto: "case-tracking-01-story", state: "handoff-open", end: true },
    "story-5-all": { proto: "case-tracking-01-story", state: "handoff-all", end: true },
    "story-7": { proto: "case-tracking-01-story", state: "batch" },
    "story-7-open": { proto: "case-tracking-01-story", state: "batch-open", end: true },
    "story-7-all": { proto: "case-tracking-01-story", state: "batch-all", end: true },
    "lanes-5": { proto: "case-tracking-03-lanes", state: "handoff" },
    "lanes-5-open": { proto: "case-tracking-03-lanes", state: "handoff-open", end: true },
    "lanes-5-all": { proto: "case-tracking-03-lanes", state: "handoff-all", end: true },
    "lanes-7": { proto: "case-tracking-03-lanes", state: "batch" },
    "lanes-7-open": { proto: "case-tracking-03-lanes", state: "batch-open", end: true },
    "lanes-7-all": { proto: "case-tracking-03-lanes", state: "batch-all", end: true },
  },
  edges: [
    ["story-5", "story-5-open", { on: "On the way" }],
    ["story-5", "story-5-all", { on: "Everything" }],
    ["story-7", "story-7-open", { on: "Show where" }],
    ["story-7", "story-7-all", { on: "Everything" }],
    ["lanes-5", "lanes-5-open", { on: "On the way" }],
    ["lanes-5", "lanes-5-all", { on: "Everything" }],
    ["lanes-7", "lanes-7-open", { on: "Show where" }],
    ["lanes-7", "lanes-7-all", { on: "Everything" }],
  ],
});
