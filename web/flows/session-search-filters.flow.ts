import { defineFlow } from "@protohq/cli/flow";

/**
 * The Sessions view opens without text. The person types words and `key:value` filters, takes a
 * suggested value, and clears the filters when they leave nothing.
 */
export const flow = defineFlow({
  title: "Narrow the results with filters",
  spec: "session-search",
  description:
    "A person narrows a search by project, by author or by a command. A filter that leaves nothing is one click from being cleared.",
  start: ["view"],
  nodes: {
    view: { proto: "session-search-02-sessions-view", state: "empty" },
    suggest: { proto: "session-search-02-sessions-view", state: "suggest-project" },
    unknown: { proto: "session-search-02-sessions-view", state: "unknown-project" },
    mine: { proto: "session-search-02-sessions-view", state: "from-me" },
    nothing: { proto: "session-search-02-sessions-view", state: "no-match" },
    command: { proto: "session-search-02-sessions-view", state: "command" },
    results: { proto: "session-search-02-sessions-view", state: "results" },
    message: { proto: "session-search-04-conversation", state: "opened", end: true },
  },
  edges: [
    ["view", "suggest", { on: "Type timeout project:", kind: "overlay" }],
    ["view", "mine", { on: "Type timeout from:me", kind: "overlay" }],
    ["view", "command", { on: 'Type cmd:"make gate"', kind: "overlay" }],
    ["suggest", "results", { on: "worqio-platform", kind: "overlay" }],
    ["suggest", "unknown", { on: "Type nope", kind: "overlay" }],
    ["unknown", "results", { on: "Clear filters", kind: "overlay" }],
    ["mine", "nothing", { on: "Type project:proto", kind: "overlay" }],
    ["nothing", "results", { on: "Clear filters", kind: "overlay" }],
    ["mine", "message", { on: "Enter" }],
    ["command", "message", { on: "Enter" }],
    ["results", "message", { on: "Enter" }],
  ],
});
