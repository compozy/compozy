import { useState } from "react";

import {
  FEED_EVENT,
  FEED_RANGE_TIMEOUT_MS,
  feedEarlierRange,
  type PanelWindow,
} from "../lib/panel-feed";
import type { PanelFeedSend } from "./use-panel-feed-filters";

/** One "Load earlier" request, open until the window's first item moves. */
interface EarlierRequest {
  from: number;
  timedOut: boolean;
}

export type PanelFeedEarlierStatus = "idle" | "loading" | "failed";

/**
 * The "Load earlier" request of one feed: it asks the program for the range before the window.
 * It is loading until the window's first item moves, and fails after the range timeout.
 */
export function usePanelFeedEarlier(feedWindow: PanelWindow | null, send: PanelFeedSend) {
  const [earlier, setEarlier] = useState<EarlierRequest | null>(null);

  const request = (through?: number) => {
    const range = feedEarlierRange(feedWindow, through);
    if (!range || !feedWindow) return;
    const from = feedWindow.first;
    setEarlier({ from, timedOut: false });
    send(FEED_EVENT.range, { first: range.first, last: range.last });
    window.setTimeout(() => {
      setEarlier(current => (current?.from === from ? { from, timedOut: true } : current));
    }, FEED_RANGE_TIMEOUT_MS);
  };

  const pending = earlier !== null && feedWindow !== null && earlier.from === feedWindow.first;
  let status: PanelFeedEarlierStatus = "idle";
  if (pending) status = earlier?.timedOut ? "failed" : "loading";
  return { request, status };
}
