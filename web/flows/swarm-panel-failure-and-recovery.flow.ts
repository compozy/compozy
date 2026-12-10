import { defineFlow } from "@protohq/cli/flow";

/**
 * Host failure and recovery around any extension session panel: unhealthy toggle, opening
 * skeleton, open timeout, provider crash, quiet reconnecting, protocol major mismatch,
 * missing capability, unsupported and invalid blocks, and extension disabled while open
 * (US-019 EC-2, US-029 EC-3, US-032, US-033).
 */
export const flow = defineFlow({
  title: "Panel failure and recovery",
  spec: "swarm",
  description:
    "An operator encounters panel timeouts, crashes, reconnecting, version or capability mismatches, invalid or unsupported blocks, or a disabled extension, and recovers without breaking the session.",
  start: ["closed-attention", "unhealthy", "disabled"],
  nodes: {
    "closed-attention": { proto: "swarm-02-session-head", state: "closed-attention" },
    unhealthy: { proto: "swarm-02-session-head", state: "unhealthy" },
    opening: { proto: "swarm-04-panel-states", state: "opening" },
    timeout: { proto: "swarm-04-panel-states", state: "timeout" },
    crashed: { proto: "swarm-04-panel-states", state: "crashed" },
    reconnecting: { proto: "swarm-04-panel-states", state: "reconnecting" },
    "version-mismatch": { proto: "swarm-04-panel-states", state: "version-mismatch" },
    "missing-capability": { proto: "swarm-04-panel-states", state: "missing-capability" },
    "unsupported-block": { proto: "swarm-04-panel-states", state: "unsupported-block", end: true },
    "invalid-block": { proto: "swarm-04-panel-states", state: "invalid-block" },
    disabled: { proto: "swarm-04-panel-states", state: "disabled", end: true },
    recovered: { proto: "swarm-05-overview", state: "working", end: true },
  },
  edges: [
    ["closed-attention", "opening", { on: "Swarm" }],
    ["closed-attention", "timeout", { on: "Swarm" }],
    ["closed-attention", "version-mismatch", { on: "Swarm" }],
    ["closed-attention", "missing-capability", { on: "Swarm" }],
    ["closed-attention", "unsupported-block", { on: "Swarm" }],
    ["closed-attention", "invalid-block", { on: "Swarm" }],
    ["unhealthy", "crashed", { on: "Swarm" }],
    ["unhealthy", "reconnecting", { on: "Swarm" }],
    ["opening", "closed-attention", { on: "Close Swarm panel" }],
    ["reconnecting", "closed-attention", { on: "Close Swarm panel" }],
    ["timeout", "recovered", { on: "Retry" }],
    ["crashed", "reconnecting", { on: "Retry" }],
    ["crashed", "recovered", { on: "Retry" }],
    ["version-mismatch", "recovered", { on: "Retry" }],
    ["missing-capability", "recovered", { on: "Retry" }],
    ["invalid-block", "recovered", { on: "Retry" }],
  ],
});
