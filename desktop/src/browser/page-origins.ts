import type { WebContents } from "electron";

import { parseURL } from "./navigation";

export function site(raw: string): string | null {
  const url = parseURL(raw);
  return url && ["http:", "https:"].includes(url.protocol) ? url.origin : null;
}

function documents(wc: WebContents): string[] {
  try {
    return wc.mainFrame.framesInSubtree.map(frame => frame.origin);
  } catch {
    // Electron refuses a frame that goes away.
    return [];
  }
}

/**
 * Tells whether a page is from an origin. A service worker can fetch the next document before the
 * page shows it, so an address counts from the start of its navigation.
 */
export function watchOrigins(wc: WebContents): (origin: string) => boolean {
  const started = new Set<string>();
  const start = ({ url, isSameDocument }: { url: string; isSameDocument: boolean }) => {
    const origin = isSameDocument ? null : site(url);
    if (origin) started.add(origin);
  };
  wc.on("did-start-navigation", start);
  wc.on("did-redirect-navigation", start);
  wc.on("did-navigate", () => started.clear());
  return origin => started.has(origin) || documents(wc).includes(origin);
}
