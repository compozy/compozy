import { defineFlow } from "@protohq/cli/flow";

/**
 * A search ends inside a session, with Find in conversation on the same words. A person who is
 * already in the session opens Find with ⌘F, and it keeps its exact text search. Esc closes Find
 * and the message stays in view.
 */
export const flow = defineFlow({
  title: "Read on from the match in the conversation",
  spec: "session-search",
  description:
    "A person lands on a message, their own or one from another session, goes through the matches, and closes Find to read on.",
  start: ["list", "exact"],
  nodes: {
    list: { proto: "session-search-03-list", state: "results" },
    opened: { proto: "session-search-04-conversation", state: "opened" },
    last: { proto: "session-search-04-conversation", state: "words-apart" },
    other: { proto: "session-search-04-conversation", state: "from-another-session" },
    exact: { proto: "session-search-04-conversation", state: "exact-text" },
    closed: { proto: "session-search-04-conversation", state: "closed", end: true },
  },
  edges: [
    ["list", "opened", { on: "Diagnose /api/live/ws WebSocket failure in staging" }],
    ["list", "other", { on: "Merge train and release: squash the pending PRs" }],
    ["opened", "last", { on: "Next match", kind: "overlay" }],
    ["opened", "closed", { on: "Press Esc", kind: "overlay" }],
    ["last", "closed", { on: "Press Esc", kind: "overlay" }],
    ["other", "closed", { on: "Press Esc", kind: "overlay" }],
    ["exact", "closed", { on: "Press Esc", kind: "overlay" }],
  ],
});
