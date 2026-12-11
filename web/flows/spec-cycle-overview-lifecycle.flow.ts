import { defineFlow } from "@protohq/cli/flow";

/**
 * Spec Cycle Overview lifecycle flow covering all 13 states of `spec-cycle-01-overview`:
 * from opening the panel and authoring the plan through plan approval, active build,
 * fix rounds, blockers, merge conflict, review, automated checks, volume stress, recovery,
 * and final shipping.
 */
export const flow = defineFlow({
  title: "Spec Cycle overview lifecycle",
  spec: "spec-cycle-panel",
  description:
    "An operator opens the read-only Spec Cycle panel on a conductor session, replies in chat for plan approval or real blockers, watches the conductor handle overlaps, review fixes, and check repairs automatically, recovers from a panel crash, and merges once shipped.",
  start: ["loading", "authoring", "volume-24"],
  nodes: {
    loading: { proto: "spec-cycle-01-overview", state: "loading" },
    authoring: { proto: "spec-cycle-01-overview", state: "authoring" },
    "plan-waiting": { proto: "spec-cycle-01-overview", state: "plan-waiting" },
    running: { proto: "spec-cycle-01-overview", state: "running" },
    "send-back": { proto: "spec-cycle-01-overview", state: "send-back" },
    blocked: { proto: "spec-cycle-01-overview", state: "blocked" },
    "integration-conflict": { proto: "spec-cycle-01-overview", state: "integration-conflict" },
    "review-open": { proto: "spec-cycle-01-overview", state: "review-open" },
    "ci-red": { proto: "spec-cycle-01-overview", state: "ci-red" },
    delivered: { proto: "spec-cycle-01-overview", state: "delivered", end: true },
    failed: { proto: "spec-cycle-01-overview", state: "failed", end: true },
    "volume-24": { proto: "spec-cycle-01-overview", state: "volume-24", end: true },
    error: { proto: "spec-cycle-01-overview", state: "error" },
  },
  edges: [
    ["loading", "running", { on: "Spec Cycle", kind: "redirect" }],
    ["authoring", "plan-waiting", { on: "Plan" }],
    ["plan-waiting", "running", { on: "Reply in chat: accept plan" }],
    ["running", "send-back", { on: "2 fixes" }],
    ["running", "blocked", { on: "Build" }],
    ["running", "error", { on: "Spec Cycle" }],
    ["error", "running", { on: "Retry" }],
    ["send-back", "integration-conflict", { on: "Combine" }],
    ["blocked", "failed", { on: "Build" }],
    ["blocked", "running", { on: "Reply in chat: unblock" }],
    ["integration-conflict", "review-open", { on: "Combine" }],
    ["review-open", "ci-red", { on: "Ship" }],
    ["ci-red", "delivered", { on: "Ship" }],
  ],
});
