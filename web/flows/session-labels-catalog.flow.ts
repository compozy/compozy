import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Manage groups, resolve conflicts and restore labels",
  spec: "session-labels",
  start: [
    "catalog",
    "empty",
    "validation",
    "conflict",
    "restore",
    "capacity",
    "stale",
    "loading",
    "failure",
  ],
  nodes: {
    catalog: {
      proto: "session-labels-03-settings",
      state: "catalog",
    },
    empty: {
      proto: "session-labels-03-settings",
      state: "empty-catalog",
    },
    newgroup: {
      proto: "session-labels-03-settings",
      state: "new-group",
    },
    edit: {
      proto: "session-labels-03-settings",
      state: "edit-label",
    },
    validation: {
      proto: "session-labels-03-settings",
      state: "validation",
    },
    conflict: {
      proto: "session-labels-03-settings",
      state: "conflict",
    },
    picker: {
      proto: "session-labels-01-list",
      state: "picker",
    },
    remove: {
      proto: "session-labels-03-settings",
      state: "delete-group",
    },
    archive: {
      proto: "session-labels-03-settings",
      state: "archived",
    },
    restore: {
      proto: "session-labels-03-settings",
      state: "restore-conflict",
    },
    capacity: {
      proto: "session-labels-03-settings",
      state: "capacity",
    },
    stale: {
      proto: "session-labels-03-settings",
      state: "stale",
    },
    loading: {
      proto: "session-labels-03-settings",
      state: "loading",
    },
    failure: {
      proto: "session-labels-03-settings",
      state: "failed",
    },
    list: {
      proto: "session-labels-01-list",
      state: "grouped",
      end: true,
    },
  },
  edges: [
    [
      "empty",
      "newgroup",
      {
        on: "New group",
        kind: "overlay",
      },
    ],
    [
      "newgroup",
      "catalog",
      {
        on: "Create group",
        kind: "overlay",
      },
    ],
    [
      "catalog",
      "edit",
      {
        on: "Edit label",
        kind: "overlay",
      },
    ],
    [
      "edit",
      "catalog",
      {
        on: "Save changes",
        kind: "overlay",
      },
    ],
    [
      "catalog",
      "remove",
      {
        on: "Delete group…",
        kind: "overlay",
      },
    ],
    [
      "remove",
      "catalog",
      {
        on: "Delete group",
        kind: "overlay",
      },
    ],
    [
      "validation",
      "catalog",
      {
        on: "Create label",
        kind: "overlay",
      },
    ],
    [
      "conflict",
      "picker",
      {
        on: "Fix login",
      },
    ],
    [
      "picker",
      "catalog",
      {
        on: "Manage labels",
      },
    ],
    [
      "catalog",
      "archive",
      {
        on: "Archived",
        kind: "overlay",
      },
    ],
    [
      "archive",
      "catalog",
      {
        on: "Restore",
        kind: "overlay",
      },
    ],
    [
      "restore",
      "catalog",
      {
        on: "Active",
        kind: "overlay",
      },
    ],
    [
      "capacity",
      "archive",
      {
        on: "Archive label",
        kind: "overlay",
      },
    ],
    [
      "stale",
      "catalog",
      {
        on: "Reload",
        kind: "overlay",
      },
    ],
    [
      "loading",
      "catalog",
      {
        on: "Labels",
        kind: "overlay",
      },
    ],
    [
      "failure",
      "catalog",
      {
        on: "Retry",
        kind: "overlay",
      },
    ],
    [
      "catalog",
      "list",
      {
        on: "Sessions",
      },
    ],
  ],
});
