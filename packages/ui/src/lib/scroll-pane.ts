/**
 * Side gutters of a scroll pane that must end where its header and footer end.
 *
 * The pane always reserves the space of its scrollbar, so its content does not
 * move when it starts to scroll. The scrollbar is 8px wide and is a part of the
 * 20px end gutter: 12px of padding and 8px of scrollbar. An engine that cannot
 * style its scrollbar keeps 20px of padding. iOS accepts the selector but always
 * overlays its scrollbar, so the touch-callout test excludes it.
 *
 * Do not add `scrollbar-width` or `scrollbar-color` to the pane. Chromium then
 * ignores the 8px width.
 */
export const SCROLL_PANE_GUTTER_CLASS = [
  "ps-5 pe-(--scroll-pane-end) [scrollbar-gutter:stable]",
  "[--scroll-pane-end:1.25rem]",
  "supports-[selector(::-webkit-scrollbar)_and_(not_(-webkit-touch-callout:none))]:[--scroll-pane-end:0.75rem]",
  "[&::-webkit-scrollbar]:w-2 [&::-webkit-scrollbar-track]:bg-transparent",
  "[&::-webkit-scrollbar-thumb]:rounded-pill [&::-webkit-scrollbar-thumb]:bg-line-strong",
].join(" ");
