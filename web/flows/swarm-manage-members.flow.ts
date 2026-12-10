import { defineFlow } from "@protohq/cli/flow";

/**
 * Inspect and manage members across the roster list, grid view, nested helpers, member detail,
 * model changes, turn stops, retirements (including failure), previous members, and deleted
 * sessions (US-003, US-004, US-012, US-015, US-022).
 */
export const flow = defineFlow({
  title: "Manage swarm members",
  spec: "swarm",
  description:
    "An operator opens member detail, changes a rate-limited member's model, stops a running turn, retires a member, and browses previous members and 86-member volume views.",
  start: ["lead-only", "default", "mixed", "helpers", "volume-rail"],
  nodes: {
    "lead-only": { proto: "swarm-08-members", state: "lead-only" },
    default: { proto: "swarm-08-members", state: "default" },
    mixed: { proto: "swarm-08-members", state: "mixed" },
    helpers: { proto: "swarm-08-members", state: "helpers" },
    detail: { proto: "swarm-08-members", state: "detail" },
    "actions-menu": { proto: "swarm-08-members", state: "actions-menu" },
    "change-model": { proto: "swarm-08-members", state: "change-model" },
    "stop-turn-dialog": { proto: "swarm-08-members", state: "stop-turn-dialog" },
    "retire-dialog": { proto: "swarm-08-members", state: "retire-dialog" },
    "retire-failed": { proto: "swarm-08-members", state: "retire-failed", end: true },
    "volume-rail": { proto: "swarm-01-session-list", state: "volume-86" },
    "volume-overview": { proto: "swarm-05-overview", state: "volume-80" },
    "volume-grid": { proto: "swarm-08-members", state: "volume-86-grid" },
    "long-names": { proto: "swarm-08-members", state: "long-names", end: true },
    "previous-members": { proto: "swarm-08-members", state: "previous-members" },
    "detail-deleted": { proto: "swarm-08-members", state: "detail-deleted", end: true },
  },
  edges: [
    ["lead-only", "default", { on: "Members" }],
    ["default", "detail", { on: "rollout" }],
    ["default", "actions-menu", { on: "Actions for schema", kind: "overlay" }],
    ["mixed", "change-model", { on: "Actions for backfill", kind: "overlay" }],
    ["helpers", "detail", { on: "rollout" }],
    ["actions-menu", "stop-turn-dialog", { on: "Stop turn", kind: "overlay" }],
    ["actions-menu", "change-model", { on: "Change model", kind: "overlay" }],
    ["actions-menu", "retire-dialog", { on: "Retire", kind: "overlay" }],
    ["detail", "change-model", { on: "Change model", kind: "overlay" }],
    ["detail", "retire-dialog", { on: "Retire", kind: "overlay" }],
    ["detail", "default", { on: "Members" }],
    ["change-model", "default", { on: "Save model" }],
    ["stop-turn-dialog", "default", { on: "Stop turn" }],
    ["retire-dialog", "retire-failed", { on: "Retire" }],
    ["retire-dialog", "previous-members", { on: "Retire" }],
    ["volume-rail", "volume-overview", { on: "View in panel" }],
    ["volume-overview", "volume-grid", { on: "Members" }],
    ["volume-grid", "long-names", { on: "List view" }],
    ["volume-grid", "previous-members", { on: "List view" }],
    ["previous-members", "detail-deleted", { on: "tax-lines-01" }],
  ],
});
