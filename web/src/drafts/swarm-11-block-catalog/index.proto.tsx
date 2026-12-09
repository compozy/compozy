/**
 * Generic v1 session panel block catalog prototype (`swarm-11-block-catalog`, S4).
 * Uses the fictional "Release checks" extension ("v2.4 mobile release") to prove that
 * every v1 block renders cleanly inside the real CompozyOS shell without any swarm concept.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { BASE_CATALOG_PRESET, CATALOG_PRESETS } from "./catalog-presets";
import { CatalogScreen } from "./catalog-screen";

export const meta = definePrototype({
  title: "Panel · Block catalog",
  spec: "swarm",
  surface: "S4",
  route: "/sessions/$id",
  states: [
    { id: "header-tabs", label: "S4 - Header, tabs, section, and split" },
    { id: "list", label: "S4 - List with groups, children, and detail" },
    { id: "list-session-rows", label: "S4 - List bound to live, deleted, and restricted sessions" },
    { id: "feed", label: "S4 - Feed with unread divider, clamp, and citation" },
    { id: "feed-no-match", label: "S4 - Feed search with no match and filter row" },
    { id: "attention", label: "S4 - Attention queue with question, approval, and program item" },
    { id: "progress-metrics", label: "S4 - Metric grid and segmented progress" },
    { id: "timeline", label: "S4 - Timeline lanes with replay scrubber" },
    { id: "graph", label: "S4 - Dependency graph, compact mode, and table" },
    { id: "media", label: "S4 - Media strip with captions and failed image" },
    { id: "compare", label: "S4 - Image compare and size mismatch notice" },
    { id: "form", label: "S4 - Form fields, validation error, and submit in flight" },
    { id: "action", label: "S4 - Actions, confirm dialog, policy lock, and in flight" },
    {
      id: "text-banner-empty",
      label: "S4 - Text spans, banners, empty, and unsupported block",
    },
  ],
});

export default function BlockCatalogPrototype({ state }: PrototypeProps) {
  return <CatalogScreen key={state} preset={CATALOG_PRESETS[state] ?? BASE_CATALOG_PRESET} />;
}
