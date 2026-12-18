import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Organize a family and edit a selection",
  spec: "session-labels",
  start: ["list", "pins", "failed"],
  nodes: {
    list: {
      proto: "session-labels-01-list",
      state: "populated",
    },
    pins: {
      proto: "session-labels-01-list",
      state: "pinned-family",
    },
    grouped: {
      proto: "session-labels-01-list",
      state: "grouped",
    },
    bulk: {
      proto: "session-labels-01-list",
      state: "bulk",
    },
    failed: {
      proto: "session-labels-01-list",
      state: "bulk-failure",
    },
    labels: {
      proto: "session-labels-01-list",
      state: "picker",
      end: true,
    },
    board: {
      proto: "session-labels-02-kanban",
      state: "expanded",
      end: true,
    },
  },
  edges: [
    [
      "list",
      "pins",
      {
        on: "Expand all",
        kind: "overlay",
      },
    ],
    [
      "pins",
      "grouped",
      {
        on: "Unpin",
        kind: "overlay",
      },
    ],
    [
      "grouped",
      "bulk",
      {
        on: "Labels",
        kind: "overlay",
      },
    ],
    [
      "bulk",
      "grouped",
      {
        on: "Apply to 2 sessions",
        kind: "overlay",
      },
    ],
    [
      "failed",
      "grouped",
      {
        on: "Retry",
        kind: "overlay",
      },
    ],
    [
      "grouped",
      "board",
      {
        on: "Kanban",
      },
    ],
    [
      "pins",
      "labels",
      {
        on: "Labels",
        kind: "overlay",
      },
    ],
  ],
});
