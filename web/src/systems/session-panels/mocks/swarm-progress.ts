import { bypass, http, HttpResponse } from "msw";

import baseline from "../../../../../internal/demoseed/captures/pix-baseline.png?url";
import revised from "../../../../../internal/demoseed/captures/pix-revised.png?url";
import incident from "../../../../../internal/demoseed/captures/pix-route-incident.png?url";
import replay from "../../../../../internal/demoseed/captures/pix-route-replay.png?url";
import ledger from "../../../../../internal/demoseed/captures/pix-ledger.png?url";

import type { PanelMedia, PanelMediaSeries, PanelTab } from "../types";
import { completeWindow, messages } from "./swarm-activity";
import { timestamp } from "./swarm-release";

// Reuse the product demo's capture files, served at the same origin through the
// extension asset route. The production host still resolves both asset ids.
const assets = new Map<string, string>();

function capture(number: number, url: string, caption: string): PanelMedia {
  const message = messages[number - 1];
  if (!message) throw new Error("Missing capture message #" + number);
  const asset = "pix-" + number;
  assets.set(asset, url);
  assets.set(asset + "-thumb", url);
  return {
    asset: asset + "-thumb",
    ref: String(number),
    time: timestamp(message.minute),
    meta: message.author,
    caption,
  };
}

function series(title: string, ...items: PanelMedia[]): PanelMediaSeries {
  return { id: title, title, items, originals: items.map(item => "pix-" + item.ref) };
}

const captures = [
  series(
    "Pix checkout",
    capture(7, baseline, "The order summary pushes the code down."),
    capture(13, revised, "Copy the Pix code before expanding order details.")
  ),
  series(
    "Route timeouts",
    capture(8, incident, "Serra crosses the 1% timeout limit."),
    capture(14, replay, "Costa stays below the limit across four windows.")
  ),
  series("Settlement", capture(10, ledger, "Three duplicate entries in the journal.")),
];

export const releaseProgress: PanelTab = {
  id: "progress",
  title: "Progress",
  blocks: [
    {
      type: "media_strip",
      id: "progress-captures",
      series: captures,
      title: "No captures yet.",
      text: "Members add captures when they change something you can see.",
      window: completeWindow(captures.reduce((sum, entry) => sum + entry.items.length, 0)),
    },
  ],
};

export const captureHandler = http.get(
  "*/api/workspaces/:workspace/extensions/swarm/assets/:asset",
  async ({ params, request }) => {
    const url = assets.get(String(params.asset));
    if (!url) return new HttpResponse(null, { status: 404 });
    return fetch(bypass(new URL(url, request.url)));
  }
);
