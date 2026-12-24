import { defineFlow } from "@protohq/cli/flow";

/**
 * No title has the words, so only the messages answer. Accents and case do not matter: a sentence
 * said in Portuguese is found with plain letters.
 */
export const flow = defineFlow({
  title: "Find a session by words that are not in its title",
  spec: "session-search",
  description:
    "A person remembers what was said, not the title. They type those words, with or without accents, and open the message.",
  start: ["words", "list"],
  nodes: {
    words: { proto: "session-search-01-palette", state: "message-only" },
    accents: { proto: "session-search-01-palette", state: "accents" },
    list: { proto: "session-search-03-list", state: "empty" },
    "list-words": { proto: "session-search-03-list", state: "message-only" },
    message: { proto: "session-search-04-conversation", state: "opened", end: true },
  },
  edges: [
    ["words", "message", { on: "Enter on a message" }],
    ["words", "accents", { on: "Type sessao arquivada", kind: "overlay" }],
    ["accents", "message", { on: "Enter on a message" }],
    ["list", "list-words", { on: "Type scroll position", kind: "overlay" }],
    ["list-words", "message", { on: "Click a message" }],
  ],
});
