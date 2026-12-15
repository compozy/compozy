import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Share a filter and move a session on omarchy",
  spec: "session-labels",
  start: ["urgent", "separate", "partial", "offline", "viewer"],
  nodes: {
    urgent: {
      proto: "session-labels-01-list",
      state: "shared-filter",
    },
    board: {
      proto: "session-labels-02-kanban",
      state: "shared-filter",
    },
    separate: {
      proto: "session-labels-02-kanban",
      state: "separate",
    },
    together: {
      proto: "session-labels-02-kanban",
      state: "together",
    },
    remote: {
      proto: "session-labels-02-kanban",
      state: "create-remote",
    },
    partial: {
      proto: "session-labels-02-kanban",
      state: "partial-move",
    },
    offline: {
      proto: "session-labels-02-kanban",
      state: "offline",
    },
    viewer: {
      proto: "session-labels-02-kanban",
      state: "permission",
      role: "viewer",
    },
    read: {
      proto: "session-labels-03-settings",
      state: "catalog",
      role: "viewer",
      end: true,
    },
    saved: {
      proto: "session-labels-03-settings",
      state: "offline",
    },
    list: {
      proto: "session-labels-01-list",
      state: "populated",
      end: true,
    },
  },
  edges: [
    ["together", "list", { on: "List" }],
    [
      "urgent",
      "board",
      {
        on: "Kanban",
      },
    ],
    [
      "board",
      "together",
      {
        on: "Clear",
        kind: "overlay",
      },
    ],
    [
      "separate",
      "together",
      {
        on: "Together",
        kind: "overlay",
      },
    ],
    [
      "together",
      "remote",
      {
        on: "Normal",
        kind: "overlay",
      },
    ],
    [
      "remote",
      "together",
      {
        on: "Cancel",
        kind: "overlay",
      },
    ],
    [
      "remote",
      "separate",
      {
        on: "Create and move",
        kind: "overlay",
      },
    ],
    [
      "partial",
      "together",
      {
        on: "Retry move",
        kind: "overlay",
      },
    ],
    [
      "offline",
      "together",
      {
        on: "Reconnect",
        kind: "overlay",
      },
    ],
    [
      "offline",
      "saved",
      {
        on: "Settings",
      },
    ],
    [
      "saved",
      "list",
      {
        on: "Sessions",
      },
    ],
    [
      "viewer",
      "read",
      {
        on: "Settings",
      },
    ],
  ],
});
