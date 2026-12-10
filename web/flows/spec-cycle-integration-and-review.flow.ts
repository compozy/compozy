import { defineFlow } from "@protohq/cli/flow";

/**
 * Integration squash graph and Review findings journey covering all 8 states of
 * `spec-cycle-04-integration` and all 8 states of `spec-cycle-05-review`.
 */
export const flow = defineFlow({
  title: "Integrate slices and settle review findings",
  spec: "spec-cycle-panel",
  description:
    "An operator watches the conductor combine parts onto the shared branch and resolve file overlaps automatically, then inspects independent reviewer findings and automatic repairs.",
  start: ["empty-no-commits", "integration-volume", "review-not-started", "review-volume"],
  nodes: {
    "empty-no-commits": { proto: "spec-cycle-04-integration", state: "empty-no-commits" },
    integrating: { proto: "spec-cycle-04-integration", state: "integrating" },
    "commit-expanded": { proto: "spec-cycle-04-integration", state: "commit-expanded" },
    "conflict-open": { proto: "spec-cycle-04-integration", state: "conflict-open" },
    "conflict-resolved": { proto: "spec-cycle-04-integration", state: "conflict-resolved" },
    "failed-squash": { proto: "spec-cycle-04-integration", state: "failed-squash", end: true },
    "all-landed": { proto: "spec-cycle-04-integration", state: "all-landed" },
    "integration-volume": { proto: "spec-cycle-04-integration", state: "volume-24", end: true },
    "review-not-started": { proto: "spec-cycle-05-review", state: "not-started" },
    "open-blockers": { proto: "spec-cycle-05-review", state: "open-blockers" },
    "finding-expanded": { proto: "spec-cycle-05-review", state: "finding-expanded" },
    "reviewer-filtered": { proto: "spec-cycle-05-review", state: "reviewer-filtered" },
    "agreement-overlap": { proto: "spec-cycle-05-review", state: "agreement-overlap" },
    "repair-round": { proto: "spec-cycle-05-review", state: "repair-round" },
    "all-verified": { proto: "spec-cycle-05-review", state: "all-verified", end: true },
    "review-volume": { proto: "spec-cycle-05-review", state: "volume-findings", end: true },
  },
  edges: [
    ["empty-no-commits", "integrating", { on: "Integration" }],
    ["integrating", "commit-expanded", { on: "HTTP export endpoints" }],
    ["commit-expanded", "conflict-open", { on: "Async export queue runner" }],
    ["conflict-open", "conflict-resolved", { on: "Conductor resolves overlap" }],
    ["conflict-open", "failed-squash", { on: "Test failure during combine" }],
    ["conflict-resolved", "all-landed", { on: "Integration" }],
    ["all-landed", "open-blockers", { on: "Review" }],
    ["review-not-started", "open-blockers", { on: "Review" }],
    [
      "open-blockers",
      "finding-expanded",
      { on: "Expired download links return an empty file instead of an error" },
    ],
    ["finding-expanded", "reviewer-filtered", { on: "Security reviewer" }],
    ["reviewer-filtered", "agreement-overlap", { on: "Both agree (1)" }],
    ["agreement-overlap", "repair-round", { on: "Round 1 fix" }],
    ["repair-round", "all-verified", { on: "Verified" }],
  ],
});
