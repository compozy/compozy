import { defineFlow } from "@protohq/cli/flow";

/**
 * Look at the team from the lead alone to 26 members with helpers, and open a member that works,
 * that stopped, or that finished and left (US-003, US-004, US-012, US-015, US-022).
 */
export const flow = defineFlow({
  title: "Manage swarm members",
  spec: "swarm",
  description:
    "An operator sees the team grow from the lead to 26 members with helpers, and opens a member that works, a member that its provider limit stopped, and a member that finished.",
  start: ["lead-only", "stopped", "volume-rail"],
  nodes: {
    "lead-only": { proto: "team-tab", state: "starting" },
    default: { proto: "team-tab", state: "working" },
    detail: { proto: "member-view", state: "member" },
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
