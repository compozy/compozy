import type { SiteId } from "./model";

function tile(fill: string, mark: string): string {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="${fill}"/>${mark}</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

const letter = (text: string, size: number, color = "#fff") =>
  `<text x="32" y="${32 + size * 0.36}" font-family="Helvetica,Arial,sans-serif" font-weight="700" font-size="${size}" text-anchor="middle" fill="${color}">${text}</text>`;

const PACK =
  '<path d="M24 20v-4a8 8 0 0 1 16 0v4M16 28q0-10 16-10t16 10v22q-16 5-32 0z" fill="none" stroke="#fff" stroke-width="5" stroke-linejoin="round"/><path d="M23 39h18" stroke="#fff" stroke-width="5"/>';

/** Site icons for the fixtures, as the data URIs that the daemon serves in production. */
const ICONS: Partial<Record<SiteId, string>> = {
  store: tile("#20554a", PACK),
  staging: tile("#7a5a1e", PACK),
  orders: tile("#2b4a7d", PACK),
  storybook: tile("#d8437c", letter("S", 42)),
  stripe: tile("#5b52e0", '<path d="M16 26 48 16v11L16 38zM16 42l32-10v10L16 52z" fill="#fff"/>'),
  w3c: tile("#1d5f9e", letter("W3", 28)),
  maps: tile("#3b6b3e", letter("M", 38)),
};

export function siteIcon(site: SiteId): string | undefined {
  return ICONS[site];
}
