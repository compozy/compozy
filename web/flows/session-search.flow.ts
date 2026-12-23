import { defineFlow } from "@protohq/cli/flow";

/**
 * From something said in an old session to that message: ⌘K or the session list finds the words,
 * the preview confirms the talk around them, and the session opens there.
 */
export const flow = defineFlow({
  title: "Find what was said in a session",
  spec: "session-search",
  description:
    "A person remembers a sentence, not a title. They find it from the palette or the session list and land on the message.",
  start: ["palette", "list"],
  nodes: {
    palette: { proto: "session-search-01-palette", state: "results" },
    file: { proto: "session-search-01-palette", state: "file-name" },
    view: { proto: "session-search-02-sessions-view", state: "results" },
    browse: { proto: "session-search-02-sessions-view", state: "browse-matches" },
    mine: { proto: "session-search-02-sessions-view", state: "from-me" },
    files: { proto: "session-search-02-sessions-view", state: "file" },
    list: { proto: "session-search-03-list", state: "results" },
    shelf: { proto: "session-search-03-list", state: "archive-shelf" },
    message: { proto: "session-search-04-conversation", state: "opened" },
    last: { proto: "session-search-04-conversation", state: "words-apart", end: true },
  },
  edges: [
    ["palette", "message", { on: "Enter on a message" }],
    ["palette", "view", { on: "Show all results in Sessions" }],
    ["palette", "file", { on: "Type a file name" }],
    ["file", "files", { on: "Sessions that used tokens.css" }],
    ["view", "browse", { on: "Press →" }],
    ["view", "mine", { on: "Type from:me" }],
    ["browse", "message", { on: "Enter" }],
    ["mine", "message", { on: "Enter" }],
    ["files", "message", { on: "Enter" }],
    ["list", "message", { on: "Click a message" }],
    ["list", "shelf", { on: "Open Archived, then type" }],
    ["shelf", "list", { on: "Search all sessions" }],
    ["message", "last", { on: "Next match" }],
  ],
});
