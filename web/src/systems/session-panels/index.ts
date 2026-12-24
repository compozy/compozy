// Public barrel of the session panels system (`_spec.md` web boundaries).
export * from "./right-region";
export { SessionPanelHost, type SessionPanelHostProps } from "./components/session-panel-host";
export { LazyGraphCanvas as GraphCanvas } from "./components/graph/graph-canvas-lazy";
export type { GraphCanvasProps } from "./components/graph/graph-canvas";
export { GraphLinkEnd, GraphLinkList, GraphLinkRow } from "./components/graph/graph-link-list";
export { PANEL_TAB_SELECT_HANDLER } from "./lib/panel-session";
export { SessionPanelLinksContext, type SessionPanelLinks } from "./components/session-panel-links";
export {
  PanelMediaViewer,
  type PanelMediaViewerItem,
  type PanelMediaViewerProps,
} from "./components/panel-media-viewer";
export {
  PANEL_BLOCK_RENDERERS,
  SUPPORTED_PANEL_BLOCKS,
  type PanelBlockRenderer,
} from "./components/blocks/panel-block-registry";
export {
  unhealthyPanelReason,
  useSessionPanelsHost,
  type SessionPanelsHost,
  type SessionPanelsHostInput,
} from "./hooks/use-session-panels-host";
export { panelIcon } from "./lib/panel-icon";
export { sessionPanelKeys, sessionPanelsOptions } from "./lib/query-options";
export type { PanelBlock, PanelDescriptor, PanelTree } from "./types";
