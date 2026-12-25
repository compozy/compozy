/**
 * Classes for the head of a Browser window. The tab strip is the context of the head and takes the
 * free width. In a narrow window the title is for screen readers only, and the app icon stays. A
 * head without a strip, such as the Journal, keeps the standard layout.
 */
export const browserWindowHead = [
  "@container/browser has-[>[data-slot=topbar-context]]:gap-3",
  "[&_[data-slot=topbar-context]]:h-full [&_[data-slot=topbar-context]]:flex-1 [&_[data-slot=topbar-context]]:shrink",
  "[&_[data-slot=topbar-context]~[data-slot=topbar-flex]]:hidden",
  "[&_[data-slot=topbar-context]~[data-slot=topbar-controls-vsep]]:mx-0",
  "[&_[data-slot=topbar-identity]:has(~[data-slot=topbar-context])]:shrink-0",
  "@max-[880px]/browser:[&_[data-slot=topbar-identity]:has(~[data-slot=topbar-context])_[data-slot=topbar-title]]:sr-only",
].join(" ");
