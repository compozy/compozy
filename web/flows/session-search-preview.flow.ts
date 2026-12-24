import { defineFlow } from "@protohq/cli/flow";

/**
 * The preview shows the talk around the selected result, so the person knows that it is the right
 * session before they open it. A message removed after the search says so there.
 */
export const flow = defineFlow({
  title: "Check the conversation before opening it",
  spec: "session-search",
  description:
    "A person moves through the results and reads the preview of each one. They open the session that has the right talk.",
  start: ["results"],
  nodes: {
    results: { proto: "session-search-02-sessions-view", state: "results" },
    title: { proto: "session-search-02-sessions-view", state: "title-match" },
    gone: { proto: "session-search-02-sessions-view", state: "message-gone" },
    next: { proto: "session-search-02-sessions-view", state: "browse-matches" },
    message: { proto: "session-search-04-conversation", state: "opened", end: true },
  },
  edges: [
    ["results", "next", { on: "Next match", kind: "overlay" }],
    ["results", "title", { on: "Press ↑ to a title", kind: "overlay" }],
    ["title", "gone", { on: "Press ↓ to a removed message", kind: "overlay" }],
    ["gone", "title", { on: "Press ↑ to a title", kind: "overlay" }],
    ["title", "message", { on: "Enter" }],
    ["next", "message", { on: "Enter" }],
  ],
});
