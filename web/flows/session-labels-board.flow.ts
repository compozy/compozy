import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Move whole conversations and recover failed drops",
  spec: "session-labels",
  start: ["status", "priority", "archived", "large", "error", "rollback", "empty"],
  nodes: {
    status: {
      proto: "session-labels-02-kanban",
      state: "status",
    },
    priority: {
      proto: "session-labels-02-kanban",
      state: "together",
    },
    tree: {
      proto: "session-labels-02-kanban",
      state: "expanded",
    },
    list: {
      proto: "session-labels-01-list",
      state: "path",
      end: true,
    },
    archived: {
      proto: "session-labels-02-kanban",
      state: "archived-column",
    },
    large: {
      proto: "session-labels-02-kanban",
      state: "volume",
    },
    error: {
      proto: "session-labels-02-kanban",
      state: "column-error",
    },
    rollback: {
      proto: "session-labels-02-kanban",
      state: "rollback",
    },
    empty: {
      proto: "session-labels-02-kanban",
      state: "no-results",
    },
    filtered: {
      proto: "session-labels-02-kanban",
      state: "shared-filter",
    },
  },
  edges: [
    [
      "status",
      "priority",
      {
        on: "Priority",
        kind: "overlay",
      },
    ],
    [
      "priority",
      "tree",
      {
        on: "1 child session",
        kind: "overlay",
      },
    ],
    [
      "tree",
      "list",
      {
        on: "Check tokens",
      },
    ],
    [
      "archived",
      "status",
      {
        on: "Status",
        kind: "overlay",
      },
    ],
    [
      "large",
      "tree",
      {
        on: "1 child session",
        kind: "overlay",
      },
    ],
    [
      "error",
      "priority",
      {
        on: "Retry",
        kind: "overlay",
      },
    ],
    [
      "rollback",
      "priority",
      {
        on: "Retry move",
        kind: "overlay",
      },
    ],
    [
      "empty",
      "priority",
      {
        on: "Clear filters",
        kind: "overlay",
      },
    ],
    [
      "priority",
      "filtered",
      {
        on: "Urgent",
        kind: "overlay",
      },
    ],
    [
      "filtered",
      "empty",
      {
        on: "High",
        kind: "overlay",
      },
    ],
  ],
});
