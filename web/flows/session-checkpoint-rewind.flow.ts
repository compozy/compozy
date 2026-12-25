import { defineFlow } from "@protohq/cli/flow";

/**
 * Core operator journeys for session checkpoint rewind:
 * 1. Message action row ("Rewind to here") → preview → confirm → post-rewind toast
 * 2. Active streaming turn / open approval → "Stop and rewind" → post-rewind toast
 * 3. Shared checkout (named & hidden conflicts), commits since checkpoint & 218 files,
 *    queued messages blocker, preview loading, and post-preview error recovery
 * 4. Composer `/rewind` slash menu → checkpoint picker (populated & empty) → confirmation
 */
export const flow = defineFlow({
  title: "Session checkpoint rewind",
  spec: "session-checkpoint-rewind",
  description:
    "Roll back mistaken turns and workspace files from a message action or /rewind picker, including active-turn stop, shared-checkout protection, large-diff paging, and recovery.",
  start: ["populated-idle", "streaming-active", "picker-empty"],
  nodes: {
    "populated-idle": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "populated-idle",
    },
    "streaming-active": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "streaming-active",
    },
    "confirm-loading": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "confirm-loading",
    },
    "confirm-files-and-conversation": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "confirm-files-and-conversation",
    },
    "confirm-stop-and-rewind": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "confirm-stop-and-rewind",
    },
    "confirm-shared-workspace": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "confirm-shared-workspace",
    },
    "confirm-hidden-conflict": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "confirm-hidden-conflict",
    },
    "confirm-head-moved-large": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "confirm-head-moved-large",
    },
    "confirm-queued-blocked": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "confirm-queued-blocked",
    },
    "confirm-error-recovery": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "confirm-error-recovery",
    },
    "composer-slash-rewind": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "composer-slash-rewind",
    },
    "picker-rewind": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "picker-rewind",
    },
    "picker-empty": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "picker-empty",
      end: true,
    },
    "rewound-toast": {
      proto: "session-checkpoint-rewind-01-thread",
      state: "rewound-toast",
      end: true,
    },
  },
  edges: [
    ["populated-idle", "confirm-loading", { on: "Rewind to here", kind: "overlay" }],
    ["confirm-loading", "confirm-files-and-conversation", { on: "Preview ready", kind: "overlay" }],
    ["confirm-loading", "populated-idle", { on: "Cancel", kind: "overlay" }],
    ["populated-idle", "confirm-files-and-conversation", { on: "Rewind to here", kind: "overlay" }],
    ["confirm-files-and-conversation", "rewound-toast", { on: "Rewind", kind: "overlay" }],
    [
      "confirm-files-and-conversation",
      "confirm-error-recovery",
      { on: "Workspace files changed since the preview", kind: "overlay" },
    ],
    [
      "confirm-error-recovery",
      "confirm-files-and-conversation",
      { on: "Refresh preview", kind: "overlay" },
    ],
    [
      "confirm-error-recovery",
      "rewound-toast",
      { on: "Switch to conversation only", kind: "overlay" },
    ],
    [
      "populated-idle",
      "confirm-shared-workspace",
      { on: "Rewind to here · shared checkout", kind: "overlay" },
    ],
    ["confirm-shared-workspace", "rewound-toast", { on: "Rewind", kind: "overlay" }],
    [
      "populated-idle",
      "confirm-hidden-conflict",
      { on: "Rewind to here · hidden conflict", kind: "overlay" },
    ],
    ["confirm-hidden-conflict", "rewound-toast", { on: "Rewind", kind: "overlay" }],
    [
      "populated-idle",
      "confirm-head-moved-large",
      { on: "Rewind to here · commits & 218 files", kind: "overlay" },
    ],
    [
      "confirm-head-moved-large",
      "rewound-toast",
      { on: "Load remaining files (200 of 218) · Rewind", kind: "overlay" },
    ],
    ["streaming-active", "confirm-stop-and-rewind", { on: "Rewind to here", kind: "overlay" }],
    ["confirm-stop-and-rewind", "rewound-toast", { on: "Stop and rewind", kind: "overlay" }],
    [
      "streaming-active",
      "confirm-queued-blocked",
      { on: "Rewind to here · queued messages", kind: "overlay" },
    ],
    ["confirm-queued-blocked", "streaming-active", { on: "Cancel", kind: "overlay" }],
    ["populated-idle", "composer-slash-rewind", { on: "/rewind", kind: "overlay" }],
    ["composer-slash-rewind", "picker-rewind", { on: "Rewind", kind: "overlay" }],
    [
      "picker-rewind",
      "confirm-files-and-conversation",
      {
        on: "#3 Add the dark-mode token overrides and rewrite the auth middleware.",
        kind: "overlay",
      },
    ],
  ],
});
