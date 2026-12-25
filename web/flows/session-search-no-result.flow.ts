import { defineFlow } from "@protohq/cli/flow";

/**
 * The first words find nothing. The text stays in the field, and the person changes the words or
 * widens the search to every project.
 */
export const flow = defineFlow({
  title: "Continue after a search finds nothing",
  spec: "session-search",
  description:
    "A person gets no session for their words. They try other words, then search all projects from the palette, or start again in the session list.",
  start: ["none", "list-none"],
  nodes: {
    none: { proto: "session-search-01-palette", state: "no-match" },
    project: { proto: "session-search-01-palette", state: "one-project" },
    everywhere: { proto: "session-search-01-palette", state: "results" },
    "list-none": { proto: "session-search-03-list", state: "no-match" },
    list: { proto: "session-search-03-list", state: "empty" },
    "list-results": { proto: "session-search-03-list", state: "results" },
    message: { proto: "session-search-04-conversation", state: "opened", end: true },
  },
  edges: [
    ["none", "project", { on: "Type gateway timeout", kind: "overlay" }],
    ["project", "everywhere", { on: "Search all projects", kind: "overlay" }],
    ["everywhere", "message", { on: "Enter on a message" }],
    ["list-none", "list", { on: "Press Esc", kind: "overlay" }],
    ["list", "list-results", { on: "Type gateway timeout", kind: "overlay" }],
    ["list-results", "message", { on: "Click a message" }],
  ],
});
