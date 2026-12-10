/**
 * Shared copy and chrome classes for the generic host session window drafts.
 * Kept apart from components so Fast Refresh can keep component state.
 */
export const DEFAULT_HOST_COMPOSER_PLACEHOLDER = "Message session or type / for commands…";
export const DEFAULT_SIBLING_TAB_TITLE = "Topbar PR chip (web slice)";

export const COMPACT_MENUBAR_CLASS = [
  "[&_[data-slot=os-menubar-safe-area]]:gap-1.5",
  "[&_[data-slot=os-menubar-menus]]:hidden",
  "[&_[data-slot=os-menubar-identity]+span]:hidden",
  "[&_[data-slot=os-menubar-logo]]:shrink-0",
  "[&_[data-slot=os-menubar-workspace]]:shrink-0",
  "[&_[data-slot=os-menubar-workspace]]:whitespace-nowrap",
  "[&_[data-slot=os-menubar-tray]]:shrink-0",
].join(" ");
