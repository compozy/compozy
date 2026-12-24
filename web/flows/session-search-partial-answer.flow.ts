import { defineFlow } from "@protohq/cli/flow";

/**
 * A search does not wait for the whole answer. Titles show first, one quiet line says what is
 * missing, and the person still opens a session from what is there.
 */
export const flow = defineFlow({
  title: "Search before every message can answer",
  spec: "session-search",
  description:
    "A person searches while the first answer loads, while the index is not complete, while message search is off, or while one computer is too old. They still reach a session.",
  start: ["loading", "list"],
  nodes: {
    loading: { proto: "session-search-01-palette", state: "loading" },
    complete: { proto: "session-search-01-palette", state: "results" },
    building: { proto: "session-search-01-palette", state: "building" },
    unavailable: { proto: "session-search-01-palette", state: "unavailable" },
    older: { proto: "session-search-01-palette", state: "older-computer" },
    "view-building": { proto: "session-search-02-sessions-view", state: "building" },
    list: { proto: "session-search-03-list", state: "empty" },
    "list-building": { proto: "session-search-03-list", state: "building" },
    "list-unavailable": { proto: "session-search-03-list", state: "unavailable" },
    "list-older": { proto: "session-search-03-list", state: "older-computer" },
    message: { proto: "session-search-04-conversation", state: "opened", end: true },
  },
  edges: [
    ["loading", "complete", { on: "The messages answer", kind: "overlay" }],
    ["loading", "building", { on: "The index is not complete", kind: "overlay" }],
    ["loading", "unavailable", { on: "Message search is off", kind: "overlay" }],
    ["loading", "older", { on: "devbox is too old to search messages", kind: "overlay" }],
    ["complete", "message", { on: "Enter on a message" }],
    ["building", "view-building", { on: "Show all results in Sessions" }],
    ["view-building", "message", { on: "Enter" }],
    ["unavailable", "message", { on: "Enter on a title" }],
    ["older", "message", { on: "Enter on a message" }],
    ["list", "list-building", { on: "Type gateway timeout", kind: "overlay" }],
    ["list", "list-unavailable", { on: "Type gateway timeout", kind: "overlay" }],
    ["list", "list-older", { on: "Type gateway timeout", kind: "overlay" }],
    ["list-building", "message", { on: "Click a message" }],
    ["list-unavailable", "list", { on: "Press Esc", kind: "overlay" }],
    ["list-older", "message", { on: "Click a message" }],
  ],
});
