import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Side Chat v2 end-to-end journeys",
  spec: "side-chat-v2",
  start: ["more-actions", "empty-new", "selection-ask", "btw-attachments"],
  nodes: {
    // S1 — Tabs & Lifecycle
    "more-actions": { proto: "side-chat-v2-01-tabs-lifecycle", state: "more-actions-menu" },
    "multi-parallel": { proto: "side-chat-v2-01-tabs-lifecycle", state: "multi-parallel" },
    "empty-new": { proto: "side-chat-v2-01-tabs-lifecycle", state: "empty-new" },
    "overflow-20": { proto: "side-chat-v2-01-tabs-lifecycle", state: "overflow-20", end: true },
    "inline-rename": { proto: "side-chat-v2-01-tabs-lifecycle", state: "inline-rename" },
    stopped: { proto: "side-chat-v2-01-tabs-lifecycle", state: "stopped", end: true },
    "closed-popover": { proto: "side-chat-v2-01-tabs-lifecycle", state: "closed-popover" },
    "delete-confirm": { proto: "side-chat-v2-01-tabs-lifecycle", state: "delete-confirm" },
    "delete-conflict": {
      proto: "side-chat-v2-01-tabs-lifecycle",
      state: "delete-family-changed",
      end: true,
    },
    "promoted-toast": {
      proto: "side-chat-v2-01-tabs-lifecycle",
      state: "promoted-toast",
      end: true,
    },

    // S2 / S3 — Draft & Active Composers
    "draft-full": { proto: "side-chat-v2-02-composers", state: "draft-full-composer" },
    "draft-override": {
      proto: "side-chat-v2-02-composers",
      state: "draft-agent-override-attachments",
    },
    "draft-failed": { proto: "side-chat-v2-02-composers", state: "draft-create-failed" },
    "active-composer": { proto: "side-chat-v2-02-composers", state: "active-full-composer" },
    "active-mcp": { proto: "side-chat-v2-02-composers", state: "active-mcp-popover", end: true },
    "agent-switch": {
      proto: "side-chat-v2-02-composers",
      state: "agent-switch-in-place",
      end: true,
    },
    "agent-refusal": {
      proto: "side-chat-v2-02-composers",
      state: "agent-switch-busy-refusal",
      end: true,
    },

    // S5 / S6 / S7 / S8 — Subagents & Main Bridges
    "subagent-delegated": {
      proto: "side-chat-v2-03-subagents-bridges",
      state: "subagent-delegated-approval",
      end: true,
    },
    "subagent-native": {
      proto: "side-chat-v2-03-subagents-bridges",
      state: "subagent-provider-native",
      end: true,
    },
    "selection-ask": { proto: "side-chat-v2-03-subagents-bridges", state: "selection-ask-in-side" },
    "send-to-main": {
      proto: "side-chat-v2-03-subagents-bridges",
      state: "send-to-main",
      end: true,
    },
    "btw-attachments": {
      proto: "side-chat-v2-03-subagents-bridges",
      state: "btw-with-attachments",
    },
  },
  edges: [
    // Opening from More session actions & navigating multi-tab strip
    ["more-actions", "multi-parallel", { on: "Side chats" }],
    ["multi-parallel", "overflow-20", { on: "All open side chats" }],
    ["multi-parallel", "inline-rename", { on: "Rename", kind: "overlay" }],
    ["inline-rename", "stopped", { on: "Stop" }],
    ["multi-parallel", "closed-popover", { on: "Closed", kind: "overlay" }],
    ["closed-popover", "delete-confirm", { on: "Delete", kind: "overlay" }],
    ["delete-confirm", "delete-conflict", { on: "Delete side chat", kind: "overlay" }],
    ["multi-parallel", "promoted-toast", { on: "Promote to session" }],

    // Creating with full draft composer, agent/runtime override, attachments & failure retry
    ["empty-new", "draft-full", { on: "New side chat" }],
    ["multi-parallel", "draft-full", { on: "New side chat" }],
    ["draft-full", "draft-override", { on: "Code Reviewer" }],
    ["draft-override", "draft-failed", { on: "Ask in side chat" }],
    ["draft-failed", "active-composer", { on: "Retry" }],

    // Active composer: MCP, in-place agent switch & busy refusal
    ["active-composer", "active-mcp", { on: "MCP servers", kind: "overlay" }],
    ["active-composer", "agent-switch", { on: "Send to switch agents" }],
    ["active-composer", "agent-refusal", { on: "Schema Architect" }],

    // Subagent drill-ins & Main <-> Side bridges
    [
      "active-composer",
      "subagent-delegated",
      { on: "Verify EXPLAIN QUERY PLAN on composite index" },
    ],
    [
      "multi-parallel",
      "subagent-native",
      { on: "Map WAL checkpoint contention across store tests" },
    ],
    ["selection-ask", "draft-full", { on: "Ask in side chat" }],
    ["multi-parallel", "send-to-main", { on: "Send to main" }],
    ["btw-attachments", "active-composer", { on: "Send to main session" }],
  ],
});
