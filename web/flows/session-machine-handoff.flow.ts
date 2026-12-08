import { defineFlow } from "@protohq/cli/flow";

/**
 * Continue a running session on another computer: open the session menu, choose devbox, wait
 * for the turn to end, then follow the move until the session runs on devbox.
 */
export const flow = defineFlow({
  title: "Continue on another computer",
  spec: "session-machine-handoff",
  description:
    "A person moves a working session from the MacBook to devbox from its menu, sees what moves and what stops, and follows the move to the end.",
  start: ["at-rest"],
  nodes: {
    "at-rest": { proto: "session-machine-handoff-01-move-from-session", state: "at-rest" },
    "menu-move": { proto: "session-machine-handoff-01-move-from-session", state: "menu-move" },
    palette: { proto: "session-machine-handoff-01-move-from-session", state: "palette" },
    "dialog-devbox": { proto: "session-machine-handoff-01-move-from-session", state: "dialog-devbox" },
    "dialog-unavailable": { proto: "session-machine-handoff-01-move-from-session", state: "dialog-unavailable", end: true },
    "dialog-project-missing": { proto: "session-machine-handoff-01-move-from-session", state: "dialog-project-missing", end: true },
    "dialog-warnings": { proto: "session-machine-handoff-01-move-from-session", state: "dialog-warnings", end: true },
    "dialog-refusal": { proto: "session-machine-handoff-01-move-from-session", state: "dialog-refusal", end: true },
    "dialog-no-computers": { proto: "session-machine-handoff-01-move-from-session", state: "dialog-no-computers", end: true },
    "dialog-pro": { proto: "session-machine-handoff-01-move-from-session", state: "dialog-pro", end: true },
    "pending-after-turn": { proto: "session-machine-handoff-01-move-from-session", state: "pending-after-turn" },
    "writers-changed": { proto: "session-machine-handoff-01-move-from-session", state: "writers-changed" },
    progress: { proto: "session-machine-handoff-01-move-from-session", state: "progress" },
    failed: { proto: "session-machine-handoff-01-move-from-session", state: "failed" },
    "on-devbox": {
      external: "other",
      label: "Session runs on devbox (screen 02)",
      end: true,
    },
  },
  edges: [
    ["at-rest", "menu-move", { on: "Session actions", kind: "overlay" }],
    ["at-rest", "palette", { on: "⌘K · continue on", kind: "overlay" }],
    ["menu-move", "dialog-devbox", { on: "Continue on another computer…", kind: "overlay" }],
    ["palette", "dialog-devbox", { on: "Continue on another computer…", kind: "overlay" }],
    ["menu-move", "dialog-unavailable", { on: "Fleet with unavailable computers", kind: "overlay" }],
    ["menu-move", "dialog-project-missing", { on: "devbox has no project", kind: "overlay" }],
    ["menu-move", "dialog-warnings", { on: "Ignored files and branch clash", kind: "overlay" }],
    ["menu-move", "dialog-refusal", { on: "Changes over the limit", kind: "overlay" }],
    ["menu-move", "dialog-no-computers", { on: "No other computer", kind: "overlay" }],
    ["menu-move", "dialog-pro", { on: "Free plan", kind: "overlay" }],
    ["dialog-devbox", "pending-after-turn", { on: "Move to devbox", kind: "overlay" }],
    ["pending-after-turn", "writers-changed", { on: "New process started", kind: "overlay" }],
    ["pending-after-turn", "progress", { on: "Turn ends", kind: "overlay" }],
    ["pending-after-turn", "at-rest", { on: "Cancel", kind: "overlay" }],
    ["writers-changed", "progress", { on: "Stop and move", kind: "overlay" }],
    ["progress", "failed", { on: "Prepare on devbox fails", kind: "overlay" }],
    ["progress", "on-devbox", { on: "Move finishes", kind: "external" }],
    ["failed", "progress", { on: "Try again", kind: "overlay" }],
  ],
});
