/**
 * Combined preset table and shared tab model for all 14 states of `swarm-11-block-catalog`.
 * Every state lives inside the same "Release checks" panel with the same header and tabs bar.
 */
import type { CatalogBlock } from "../swarm-shared/catalog/catalog-types";
import { RELEASE_SNAPSHOT } from "../swarm-shared/catalog/fixtures-release";
import type { PanelFrameTab } from "../swarm-shared/panel-frame";
import { BASE_CATALOG_PRESET, CORE_CATALOG_PRESETS } from "./catalog-presets-core";
import { VIZ_CATALOG_PRESETS } from "./catalog-presets-viz";

export type ReleasePanelTabId = "checks" | "log" | "pipeline" | "captures" | "settings";

export function buildReleasePanelTabs(
  checksCount: number = RELEASE_SNAPSHOT.needsOperator,
  unreadLogCount: number = RELEASE_SNAPSHOT.unreadLog
): readonly PanelFrameTab<ReleasePanelTabId>[] {
  return [
    { value: "checks", label: "Checks", count: checksCount > 0 ? checksCount : undefined },
    { value: "log", label: "Log", count: unreadLogCount > 0 ? unreadLogCount : undefined },
    { value: "pipeline", label: "Pipeline" },
    { value: "captures", label: "Captures" },
    { value: "settings", label: "Settings" },
  ];
}

export const RELEASE_TAB_PRIMARY_STATE: Record<ReleasePanelTabId, string> = {
  checks: "header-tabs",
  log: "feed",
  pipeline: "timeline",
  captures: "media",
  settings: "form",
};

export interface CatalogPreset {
  activeTab: ReleasePanelTabId;
  headerDensity?: "full" | "condensed";
  attentionCount?: number;
  unreadLogCount?: number;
  scrollBody?: boolean;
  topBanner?: Extract<CatalogBlock, { type: "banner" }>;
  blocks: readonly CatalogBlock[];
}

export { BASE_CATALOG_PRESET };

export const CATALOG_PRESETS: Record<string, CatalogPreset> = {
  ...CORE_CATALOG_PRESETS,
  ...VIZ_CATALOG_PRESETS,
};
