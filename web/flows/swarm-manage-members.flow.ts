import { defineFlow } from "@protohq/cli/flow";

/**
 * Look at the team from the lead alone to 26 members with helpers, open a member that works, that
 * stopped, or that finished, stop a turn, and remove a member (also when that fails) (US-003, US-004, US-012, US-015, US-022).
 */
export const flow = defineFlow({
  title: "Manage swarm members",
  spec: "swarm",
  description:
    "An operator sees the team grow from the lead to 26 members with helpers, opens a member that works, stopped, or finished, stops a turn, and removes a member.",
  start: ["lead-only", "stopped", "volume-rail"],
  nodes: {
    "lead-only": { proto: "team-tab", state: "starting" },
    default: { proto: "team-tab", state: "working" },
    detail: { proto: "member-view", state: "member" },
    "actions-menu": { proto: "member-view", state: "member-menu" },
    "stop-turn-dialog": { proto: "member-view", state: "member-stop-turn" },
    "remove-dialog": { proto: "member-view", state: "member-remove" },
    "remove-failed": { proto: "member-view", state: "member-remove-failed", end: true },
    "detail-closed": { proto: "member-view", state: "member-closed", end: true },
    "detail-finished": { proto: "member-view", state: "member-finished", end: true },
    stopped: { proto: "overview-working", state: "stopped" },
    "detail-stopped": { proto: "member-view", state: "member-stopped", end: true },
    "volume-rail": { proto: "swarm-01-session-list", state: "volume-86" },
    "volume-overview": { proto: "overview-working", state: "volume" },
    "volume-team": { proto: "team-tab", state: "volume" },
  },
  edges: [
    ["lead-only", "default", { on: "Team" }],
    ["default", "detail", { on: "s1-stream" }],
    ["default", "detail-finished", { on: "s3-contracts" }],
    ["detail", "default", { on: "Back to Team" }],
    ["detail", "actions-menu", { on: "More actions for s1-stream", kind: "overlay" }],
    ["actions-menu", "stop-turn-dialog", { on: "Stop the turn", kind: "overlay" }],
    ["actions-menu", "remove-dialog", { on: "Remove from the swarm", kind: "overlay" }],
    ["stop-turn-dialog", "default", { on: "Stop the turn" }],
    ["remove-dialog", "detail-closed", { on: "Remove from the swarm" }],
    ["remove-dialog", "remove-failed", { on: "Remove from the swarm" }],
    [
      "stopped",
      "detail-stopped",
      { on: "Keep a history of images and downloads. s4-media-journal, Stopped" },
    ],
    ["volume-rail", "volume-overview", { on: "View in panel" }],
    ["volume-overview", "volume-team", { on: "See all in Team" }],
    ["volume-team", "detail", { on: "s1-stream" }],
  ],
});
