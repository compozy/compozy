import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Export evidence from a closed tab",
  description:
    "Inspect logs, filter the workspace journal, and export a portable bundle for the closed tab.",
  spec: "integrated-browser",
  start: ["tab-journal", "tab-incognito", "journal-scale", "journal-empty"],
  nodes: {
    "tab-journal": { proto: "integrated-browser-03-tab", state: "journal" },
    "tab-incognito": { proto: "integrated-browser-03-tab", state: "incognito" },
    "journal-scale": { proto: "integrated-browser-06-journal", state: "scale" },
    "journal-empty": { proto: "integrated-browser-06-journal", state: "empty" },
    "tab-logs": { proto: "integrated-browser-03-tab", state: "logs" },
    "journal-all": { proto: "integrated-browser-06-journal", state: "idle" },
    "journal-exporting": { proto: "integrated-browser-06-journal", state: "exporting", end: true },
    "journal-filtered": { proto: "integrated-browser-06-journal", state: "filtered" },
    "start-idle": { proto: "integrated-browser-02-start", state: "idle" },
  },
  edges: [
    ["tab-journal", "tab-logs", { on: "Logs", kind: "overlay" }],
    ["tab-logs", "tab-journal", { on: "Journal", kind: "overlay" }],
    ["tab-journal", "journal-all", { on: "Workspace Journal" }],
    ["tab-incognito", "journal-all", { on: "Workspace Journal" }],
    [
      "journal-all",
      "journal-exporting",
      { on: "Export the closed staging tab (.zip)", kind: "overlay" },
    ],
    ["journal-scale", "journal-filtered", { on: "Filter for errors", kind: "overlay" }],
    ["journal-filtered", "journal-all", { on: "Clear filters", kind: "overlay" }],
    ["journal-empty", "start-idle", { on: "Close window" }],
    ["start-idle", "journal-all", { on: "Workspace Journal" }],
  ],
});
