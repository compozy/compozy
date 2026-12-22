/**
 * Classes for the head of a Browser window. The tab strip takes the free width. In a narrow window
 * the title is for screen readers only, and the app icon stays. The window is `@container/browser`.
 */
export const browserWindowHead =
  "gap-3 [&_[data-slot=topbar-context]]:h-full [&_[data-slot=topbar-context]]:flex-1 [&_[data-slot=topbar-context]]:shrink [&_[data-slot=topbar-flex]]:hidden [&_[data-slot=topbar-identity]]:shrink-0 [&_[data-slot=topbar-controls-vsep]]:mx-0 @max-[880px]/browser:[&_[data-slot=topbar-title]]:sr-only";
