import { defineFlow } from "@protohq/cli/flow";

/**
 * Delivery merge-readiness journey and ADR-006 v2 Block Catalog inspection covering
 * all 8 states of `spec-cycle-06-delivery` and all 8 states of `spec-cycle-07-block-catalog`.
 */
export const flow = defineFlow({
  title: "Deliver pull request and inspect block catalog",
  spec: "spec-cycle-panel",
  description:
    "An operator tracks automated checks, autonomous check repairs, product journeys, and review bots through operator merge authorization, and inspects each proposed ADR-006 v2 generic block with its v1 fallback.",
  start: ["delivery-not-started", "no-forge", "catalog-all"],
  nodes: {
    "delivery-not-started": { proto: "spec-cycle-06-delivery", state: "not-started" },
    "checks-running": { proto: "spec-cycle-06-delivery", state: "checks-running" },
    "ci-red": { proto: "spec-cycle-06-delivery", state: "ci-red" },
    "qa-in-progress": { proto: "spec-cycle-06-delivery", state: "qa-in-progress" },
    "bots-pending": { proto: "spec-cycle-06-delivery", state: "review-bots-pending" },
    "ready-to-merge": { proto: "spec-cycle-06-delivery", state: "ready-to-merge" },
    merged: { proto: "spec-cycle-06-delivery", state: "merged", end: true },
    "no-forge": { proto: "spec-cycle-06-delivery", state: "no-forge", end: true },
    "catalog-all": { proto: "spec-cycle-07-block-catalog", state: "all-blocks" },
    "cat-stage": { proto: "spec-cycle-07-block-catalog", state: "stage-track" },
    "cat-path": { proto: "spec-cycle-07-block-catalog", state: "critical-path" },
    "cat-budget": { proto: "spec-cycle-07-block-catalog", state: "budget-meter" },
    "cat-dag": { proto: "spec-cycle-07-block-catalog", state: "dag" },
    "cat-branch": { proto: "spec-cycle-07-block-catalog", state: "branch-graph" },
    "cat-findings": { proto: "spec-cycle-07-block-catalog", state: "findings" },
    "cat-delivery": {
      proto: "spec-cycle-07-block-catalog",
      state: "checks-and-transit",
      end: true,
    },
  },
  edges: [
    ["delivery-not-started", "checks-running", { on: "Delivery" }],
    ["checks-running", "ci-red", { on: "Web type check" }],
    ["ci-red", "qa-in-progress", { on: "Conductor fix lands" }],
    ["qa-in-progress", "bots-pending", { on: "Delivery" }],
    ["bots-pending", "ready-to-merge", { on: "Open pull request" }],
    ["ready-to-merge", "merged", { on: "Operator merges pull request #418" }],
    ["catalog-all", "cat-stage", { on: "stage_track" }],
    ["cat-stage", "cat-path", { on: "critical_path" }],
    ["cat-path", "cat-budget", { on: "budget_meter" }],
    ["cat-budget", "cat-dag", { on: "dag" }],
    ["cat-dag", "cat-branch", { on: "branch_graph" }],
    ["cat-branch", "cat-findings", { on: "findings" }],
    ["cat-findings", "cat-delivery", { on: "checks" }],
  ],
});
