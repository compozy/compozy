import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Take control and return it",
  description: "An agent uses a page or needs you to sign in. You take control and give it back.",
  spec: "browser-ux",
  start: ["request", "two", "agent"],
  nodes: {
    request: { proto: "browser-ux-01-session", state: "sign-in" },
    two: { proto: "browser-ux-01-session", state: "two-sign-ins" },
    expired: { proto: "browser-ux-01-session", state: "sign-in-expired", end: true },
    done: { proto: "browser-ux-01-session", state: "sign-in-done", end: true },
    folded: { proto: "browser-ux-02-tabs", state: "folded-attention" },
    page: { proto: "browser-ux-04-control", state: "sign-in" },
    agent: { proto: "browser-ux-04-control", state: "agent" },
    blocked: { proto: "browser-ux-04-control", state: "blocked" },
    waiting: { proto: "browser-ux-04-control", state: "you-waiting" },
    you: { proto: "browser-ux-04-control", state: "you", end: true },
  },
  edges: [
    ["request", "page", { on: "Open tab" }],
    ["two", "page", { on: "Open tab" }],
    ["request", "expired", { on: "No answer in time" }],
    ["folded", "page", { on: "Unfold and select the tab" }],
    ["two", "folded", { on: "Look at the Browser" }],
    ["page", "done", { on: "Done signing in" }],
    ["agent", "blocked", { on: "Click the page", kind: "overlay" }],
    ["agent", "waiting", { on: "Take control" }],
    ["blocked", "waiting", { on: "Take control" }],
    ["waiting", "agent", { on: "Return to agent, or 30 s without input" }],
    ["waiting", "you", { on: "The agent stops waiting" }],
  ],
});
