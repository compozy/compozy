import { defineFlow } from "@protohq/cli/flow";

/**
 * Slices DAG and Activity swimlane journey covering all 8 states of `spec-cycle-02-slices`
 * and all 8 states of `spec-cycle-03-activity`.
 */
export const flow = defineFlow({
  title: "Inspect slices DAG and replay session activity",
  spec: "spec-cycle-panel",
  description:
    "An operator inspects the proposed and running slice dependency DAG, switches to table view, examines blockers and send backs, and scrubs the session activity timeline.",
  start: ["plan-proposed", "empty-authoring", "slices-volume", "activity-volume"],
  nodes: {
    "plan-proposed": { proto: "spec-cycle-02-slices", state: "plan-proposed" },
    "slices-running": { proto: "spec-cycle-02-slices", state: "running" },
    "slice-selected": { proto: "spec-cycle-02-slices", state: "slice-selected" },
    "slices-send-back": { proto: "spec-cycle-02-slices", state: "send-back" },
    "slices-blocked": { proto: "spec-cycle-02-slices", state: "blocked" },
    "slices-table": { proto: "spec-cycle-02-slices", state: "table-view", end: true },
    "slices-integrated": { proto: "spec-cycle-02-slices", state: "all-integrated", end: true },
    "slices-volume": { proto: "spec-cycle-02-slices", state: "volume-24", end: true },
    "empty-authoring": { proto: "spec-cycle-03-activity", state: "empty-authoring" },
    "activity-running": { proto: "spec-cycle-03-activity", state: "running" },
    "send-back-arc": { proto: "spec-cycle-03-activity", state: "send-back-arc" },
    "replay-mid": { proto: "spec-cycle-03-activity", state: "replay-mid" },
    "span-inspected": { proto: "spec-cycle-03-activity", state: "span-inspected" },
    "review-round": { proto: "spec-cycle-03-activity", state: "review-round" },
    "activity-delivered": { proto: "spec-cycle-03-activity", state: "delivered", end: true },
    "activity-volume": { proto: "spec-cycle-03-activity", state: "volume-60", end: true },
  },
  edges: [
    ["plan-proposed", "slices-running", { on: "Slices" }],
    ["slices-running", "slice-selected", { on: "S5" }],
    ["slices-running", "slices-table", { on: "Table" }],
    ["slice-selected", "slices-send-back", { on: "S5" }],
    ["slices-send-back", "slices-blocked", { on: "S5" }],
    ["slices-blocked", "slices-integrated", { on: "Slices" }],
    ["slice-selected", "activity-running", { on: "Activity" }],
    ["empty-authoring", "activity-running", { on: "Activity" }],
    ["activity-running", "send-back-arc", { on: "Send back S5" }],
    ["send-back-arc", "replay-mid", { on: "Mid" }],
    ["replay-mid", "span-inspected", { on: "Live" }],
    ["span-inspected", "review-round", { on: "Activity" }],
    ["review-round", "activity-delivered", { on: "Live" }],
  ],
});
