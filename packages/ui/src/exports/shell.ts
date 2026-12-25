// Shell chrome: topbar publication API, navigation, rails, dock, status chrome.
export {
  Topbar,
  TopbarOverflowIcon,
  TopbarSlotProvider,
  type TopbarProps,
  type TopbarSlotProviderProps,
} from "../components/custom/topbar";
export { TopbarAction, type TopbarActionProps } from "../components/custom/topbar-action";
export {
  createTopbarSlotStore,
  useTopbarSlot,
  useTopbarSlotValue,
  type TopbarCrumb,
  type TopbarSlotStore,
  type TopbarSlotValue,
} from "../components/custom/hooks/use-topbar-slot";
export { RouteNav } from "../components/custom/route-nav";
export { Dock, type DockProps, type DockStatusProps } from "../components/custom/dock";
export {
  RestartBanner,
  type RestartBannerProps,
  type RestartBannerTone,
} from "../components/custom/restart-banner";
export {
  ConnectionIndicator,
  type ConnectionIndicatorDotProps,
  type ConnectionIndicatorLabelProps,
  type ConnectionIndicatorProps,
  type ConnectionStatus,
  type ConnectionVariant,
} from "../components/custom/connection-indicator";
export { LiveBadge, type LiveBadgeProps } from "../components/custom/live-badge";
export { StarBorder, type StarBorderProps } from "../components/custom/star-border";
export { ThemeToggle, type ThemeToggleProps } from "../components/custom/theme-toggle";
export { ResizableDrawer, type ResizableDrawerProps } from "../components/custom/resizable-drawer";
export {
  TabStrip,
  TabStripAction,
  TabStripGroup,
  TabStripGroupLabel,
  TabStripGroupName,
  TabStripTab,
  type TabStripColor,
  type TabStripGroupLabelProps,
  type TabStripGroupNameProps,
  type TabStripGroupProps,
  type TabStripProps,
  type TabStripStop,
  type TabStripTabProps,
} from "../components/custom/tab-strip";
export { tabStripTabId } from "../components/custom/hooks/use-tab-strip";
