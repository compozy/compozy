import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Export evidence from a closed tab",
  description:
    "Inspect logs, filter the workspace journal, and export a portable bundle for the closed tab.",
  spec: "integrated-browser",
  start: ["tab-journal", "tab-incognito", "journal-volume", "journal-empty"],
  nodes: {
    "tab-journal": { proto: "integrated-browser-03-tab", state: "journal" },
    "tab-incognito": { proto: "integrated-browser-03-tab", state: "incognito" },
    "journal-volume": { proto: "integrated-browser-06-journal", state: "volume" },
    "journal-empty": { proto: "integrated-browser-06-journal", state: "empty" },
    "tab-logs": { proto: "integrated-browser-03-tab", state: "logs" },
    "journal-all": { proto: "integrated-browser-06-journal", state: "all" },
    "journal-closed": { proto: "integrated-browser-06-journal", state: "closed" },
    "journal-exported": { proto: "integrated-browser-06-journal", state: "exported", end: true },
    "journal-range": { proto: "integrated-browser-06-journal", state: "range" },
    "journal-errors": { proto: "integrated-browser-06-journal", state: "errors" },
    "start-idle": { proto: "integrated-browser-02-start", state: "idle" },
  },
  edges: [
    ["tab-journal", "tab-logs", { on: "Logs", kind: "overlay" }],
    ["tab-logs", "tab-journal", { on: "Journal", kind: "overlay" }],
    ["tab-journal", "journal-all", { on: "Workspace Journal" }],
    ["tab-incognito", "journal-all", { on: "Workspace Journal" }],
    ["journal-all", "journal-closed", { on: "Select the closed staging tab", kind: "overlay" }],
    [
      "journal-closed",
      "journal-exported",
      { on: "Export portable bundle (.zip)", kind: "overlay" },
    ],
    ["journal-volume", "journal-range", { on: "Set the time range", kind: "overlay" }],
    ["journal-range", "journal-errors", { on: "Filter for errors", kind: "overlay" }],
    ["journal-errors", "journal-all", { on: "Clear filters", kind: "overlay" }],
    ["journal-empty", "start-idle", { on: "Close window" }],
    ["start-idle", "journal-all", { on: "Workspace Journal" }],
  ],
});
