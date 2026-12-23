import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

/** Layout width of a live page: the pane's own width, or a fixed number of CSS pixels. */
export const HTML_PREVIEW_WIDTHS = ["fit", "390", "768", "1280"] as const;

export type HtmlPreviewWidth = (typeof HTML_PREVIEW_WIDTHS)[number];

export const DEFAULT_HTML_PREVIEW_WIDTH: HtmlPreviewWidth = "fit";

export function isHtmlPreviewWidth(value: unknown): value is HtmlPreviewWidth {
  return HTML_PREVIEW_WIDTHS.some(width => width === value);
}

/** The width in CSS pixels; `undefined` when the page takes the pane's width. */
export function htmlPreviewPageWidth(width: HtmlPreviewWidth): number | undefined {
  return width === "fit" ? undefined : Number(width);
}

/**
 * Whether this client reaches the daemon's preview pages. They answer only on the daemon's own
 * loopback address, so a remote computer and the hosted app keep the static preview.
 */
export function canPreviewLive(computerId: ComputerId): boolean {
  return !isRemoteComputerId(computerId) && !isHostedBrowserMode();
}
