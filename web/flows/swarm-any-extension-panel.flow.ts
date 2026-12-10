import { defineFlow } from "@protohq/cli/flow";

/**
 * A second, non-swarm extension ("Release checks" for "v2.4 mobile release") exercising every
 * v1 block in the generic session panel catalog across one cohesive panel and its five tabs
 * (US-028, US-029, US-030, US-031, US-032, US-034).
 */
export const flow = defineFlow({
  title: "Any extension panel (Release checks)",
  spec: "swarm",
  description:
    "An operator works through the Release checks extension panel across Checks, Log, Pipeline, Captures, and Settings using only the generic v1 block catalog.",
  start: ["header-tabs"],
  nodes: {
    "header-tabs": { proto: "swarm-11-block-catalog", state: "header-tabs" },
    list: { proto: "swarm-11-block-catalog", state: "list" },
    "list-session-rows": { proto: "swarm-11-block-catalog", state: "list-session-rows", end: true },
    attention: { proto: "swarm-11-block-catalog", state: "attention", end: true },
    "progress-metrics": { proto: "swarm-11-block-catalog", state: "progress-metrics", end: true },
    action: { proto: "swarm-11-block-catalog", state: "action", end: true },
    feed: { proto: "swarm-11-block-catalog", state: "feed" },
    "feed-no-match": { proto: "swarm-11-block-catalog", state: "feed-no-match", end: true },
    "text-banner-empty": { proto: "swarm-11-block-catalog", state: "text-banner-empty", end: true },
    timeline: { proto: "swarm-11-block-catalog", state: "timeline" },
    graph: { proto: "swarm-11-block-catalog", state: "graph", end: true },
    media: { proto: "swarm-11-block-catalog", state: "media" },
    compare: { proto: "swarm-11-block-catalog", state: "compare", end: true },
    form: { proto: "swarm-11-block-catalog", state: "form", end: true },
  },
  edges: [
    ["header-tabs", "list", { on: "Checks" }],
    ["header-tabs", "list-session-rows", { on: "Checks" }],
    ["header-tabs", "progress-metrics", { on: "Checks" }],
    ["header-tabs", "action", { on: "Submit build", kind: "overlay" }],
    ["header-tabs", "feed", { on: "Log" }],
    ["header-tabs", "timeline", { on: "Pipeline" }],
    ["header-tabs", "media", { on: "Captures" }],
    ["header-tabs", "form", { on: "Settings" }],
    ["list", "attention", { on: "Open crash trace" }],
    ["feed", "feed-no-match", { on: "Search…" }],
    ["feed", "text-banner-empty", { on: "Log" }],
    ["timeline", "graph", { on: "Pipeline" }],
    ["media", "compare", { on: "Captures" }],
  ],
});
