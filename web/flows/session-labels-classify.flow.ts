import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Classify a session and find its descendants",
  spec: "session-labels",
  start: ["list", "first", "quick", "loading", "volume"],
  nodes: {
    list: {
      proto: "session-labels-01-list",
      state: "populated",
    },
    first: {
      proto: "session-labels-01-list",
      state: "first-label",
    },
    quick: {
      proto: "session-labels-01-list",
      state: "create-failure",
    },
    picker: {
      proto: "session-labels-01-list",
      state: "picker",
    },
    combined: {
      proto: "session-labels-01-list",
      state: "combined",
    },
    path: {
      proto: "session-labels-01-list",
      state: "path",
      end: true,
    },
    empty: {
      proto: "session-labels-01-list",
      state: "no-results",
    },
    loading: {
      proto: "session-labels-01-list",
      state: "loading",
    },
    volume: {
      proto: "session-labels-01-list",
      state: "volume",
    },
    settings: {
      proto: "session-labels-03-settings",
      state: "catalog",
      end: true,
    },
  },
  edges: [
    [
      "list",
      "picker",
      {
        on: "Labels",
        kind: "overlay",
      },
    ],
    [
      "first",
      "picker",
      {
        on: "Create and apply",
        kind: "overlay",
      },
    ],
    [
      "quick",
      "picker",
      {
        on: "Retry",
        kind: "overlay",
      },
    ],
    [
      "picker",
      "settings",
      {
        on: "Manage labels",
      },
    ],
    [
      "picker",
      "combined",
      {
        on: "Filter",
        kind: "overlay",
      },
    ],
    [
      "combined",
      "path",
      {
        on: "Search sessions",
        kind: "overlay",
      },
    ],
    [
      "combined",
      "empty",
      {
        on: "No Priority",
        kind: "overlay",
      },
    ],
    [
      "empty",
      "list",
      {
        on: "Clear filters",
        kind: "overlay",
      },
    ],
    [
      "loading",
      "path",
      {
        on: "Search sessions",
        kind: "overlay",
      },
    ],
    [
      "volume",
      "combined",
      {
        on: "Filter",
        kind: "overlay",
      },
    ],
  ],
});
