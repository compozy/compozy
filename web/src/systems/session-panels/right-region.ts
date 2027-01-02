// Narrow public entry for the session window's right region (ADR-011).
//
// `systems/session` and `systems/os` read the Review and Inspector state from this store, and the
// panel host in this system imports `systems/session`. This entry depends on nothing in
// `systems/session` at runtime, so those imports never form a module cycle.

export {
  COMPANION_PANEL_DEFAULT_SIZE,
  EMPTY_RIGHT_REGION,
  percentSize,
  RIGHT_REGION_DEFAULT_SIZE,
  rightRegionShows,
  rightRegionToggleTarget,
  type RightRegionDiffMode,
  type RightRegionKind,
  type RightRegionReviewPatch,
  type RightRegionReviewPreference,
  type SessionRightRegion,
} from "./lib/right-region";
export {
  LEGACY_INSPECTOR_STORAGE_KEY,
  LEGACY_REVIEW_PANEL_STORAGE_KEY,
  migrateLegacyRightRegion,
} from "./lib/right-region-migration";
export { openSwarmPanel } from "./lib/swarm-panel";
export {
  requestSessionPanelToggle,
  subscribeSessionPanelToggle,
} from "./lib/session-panel-toggle-request";
export {
  SESSION_RIGHT_REGION_STORAGE_KEY,
  sessionRightRegion,
  sessionRightRegionStore,
  sessionRightRegionTransitions,
  type SessionRightRegionContext,
} from "./stores/right-region-store";
export {
  toggleSessionPanel,
  useSessionPanelToggleShortcut,
} from "./hooks/use-session-panel-toggle-shortcut";
export {
  useSessionRightRegion,
  type UseSessionRightRegionResult,
} from "./hooks/use-session-right-region";
