/**
 * Shared light-page browser and SaaS app shell chrome for Progress capture SVGs.
 * Captures render as a bright light product page so they read immediately as
 * captured content rather than part of the CompozyOS host shell.
 */

export interface LightPageShellOptions {
  readonly width: number;
  readonly height: number;
  readonly url: string;
  readonly activeNav: string;
  readonly title: string;
  readonly subtitle: string;
  readonly badge?: {
    readonly text: string;
    readonly tone: "neutral" | "success" | "warn" | "info";
  };
  readonly primaryAction?: string;
  readonly body: string;
}

const NAV_ITEMS = [
  "Overview",
  "Invoices",
  "Payments",
  "Ledger Lag",
  "Webhooks",
  "Runbooks",
  "Smoke Tests",
] as const;

export function escSvg(value: string): string {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function badgeColors(tone: "neutral" | "success" | "warn" | "info"): {
  bg: string;
  stroke: string;
  ink: string;
} {
  switch (tone) {
    case "success":
      return { bg: "#ecfdf5", stroke: "#a7f3d0", ink: "#047857" };
    case "warn":
      return { bg: "#fffbeb", stroke: "#fde68a", ink: "#b45309" };
    case "info":
      return { bg: "#eff6ff", stroke: "#bfdbfe", ink: "#1d4ed8" };
    default:
      return { bg: "#f1f5f9", stroke: "#cbd5e1", ink: "#334155" };
  }
}

export function encodeSvgDataUri(svg: string): string {
  return `data:image/svg+xml;utf8,${encodeURIComponent(svg)}`;
}

/**
 * Wraps page-specific SVG content inside a crisp light-theme browser + app chrome.
 * Narrow viewports (`width <= 1040`, e.g. `960 × 720` tablet captures) collapse the
 * left sidebar automatically so responsive size-comparison diffs are realistic.
 */
export function wrapLightPageSvg({
  width,
  height,
  url,
  activeNav,
  title,
  subtitle,
  badge,
  primaryAction,
  body,
}: LightPageShellOptions): { uri: string; contentX: number; contentW: number } {
  const compact = width <= 1040;
  const sidebarW = compact ? 0 : 210;
  const topBarH = 44;
  const contentX = sidebarW + 32;
  const contentW = width - sidebarW - 64;

  const sidebar = compact
    ? ""
    : [
        `<rect x="0" y="${topBarH}" width="${sidebarW}" height="${height - topBarH}" fill="#f8fafc" />`,
        `<line x1="${sidebarW}" y1="${topBarH}" x2="${sidebarW}" y2="${height}" stroke="#e2e8f0" stroke-width="1" />`,
        `<rect x="20" y="${topBarH + 20}" width="26" height="26" rx="6" fill="#0f172a" />`,
        `<text x="33" y="${topBarH + 38}" text-anchor="middle" fill="#ffffff" font-family="system-ui,sans-serif" font-size="13" font-weight="700">A</text>`,
        `<text x="56" y="${topBarH + 38}" fill="#0f172a" font-family="system-ui,sans-serif" font-size="15" font-weight="700">Acme Billing</text>`,
        ...NAV_ITEMS.map((item, idx) => {
          const y = topBarH + 74 + idx * 36;
          const active = item === activeNav;
          return [
            active
              ? `<rect x="12" y="${y - 20}" width="${sidebarW - 24}" height="30" rx="6" fill="#e2e8f0" />`
              : "",
            `<text x="24" y="${y}" fill="${active ? "#0f172a" : "#64748b"}" font-family="system-ui,sans-serif" font-size="13" font-weight="${active ? "600" : "500"}">${escSvg(item)}</text>`,
          ].join("");
        }),
      ].join("");

  let rightEdge = contentX + contentW;
  const headerControls: string[] = [];
  if (primaryAction) {
    const btnW = Math.max(112, primaryAction.length * 8 + 28);
    rightEdge -= btnW;
    headerControls.push(
      `<rect x="${rightEdge}" y="${topBarH + 30}" width="${btnW}" height="32" rx="6" fill="#2563eb" />`,
      `<text x="${rightEdge + btnW / 2}" y="${topBarH + 51}" text-anchor="middle" fill="#ffffff" font-family="system-ui,sans-serif" font-size="13" font-weight="600">${escSvg(primaryAction)}</text>`
    );
    rightEdge -= 12;
  }
  if (badge) {
    const colors = badgeColors(badge.tone);
    const pillW = Math.max(96, badge.text.length * 7.5 + 24);
    rightEdge -= pillW;
    headerControls.push(
      `<rect x="${rightEdge}" y="${topBarH + 33}" width="${pillW}" height="26" rx="13" fill="${colors.bg}" stroke="${colors.stroke}" stroke-width="1" />`,
      `<text x="${rightEdge + pillW / 2}" y="${topBarH + 50}" text-anchor="middle" fill="${colors.ink}" font-family="system-ui,sans-serif" font-size="12" font-weight="600">${escSvg(badge.text)}</text>`
    );
  }

  const urlBarW = Math.min(480, Math.round(width * 0.45));
  const urlBarX = Math.round((width - urlBarW) / 2);

  const svg = [
    `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">`,
    `<rect width="${width}" height="${height}" fill="#ffffff" />`,
    // Browser top chrome
    `<rect width="${width}" height="${topBarH}" fill="#f1f5f9" />`,
    `<line x1="0" y1="${topBarH}" x2="${width}" y2="${topBarH}" stroke="#e2e8f0" stroke-width="1" />`,
    `<circle cx="22" cy="22" r="5.5" fill="#cbd5e1" />`,
    `<circle cx="40" cy="22" r="5.5" fill="#cbd5e1" />`,
    `<circle cx="58" cy="22" r="5.5" fill="#cbd5e1" />`,
    `<rect x="${urlBarX}" y="9" width="${urlBarW}" height="26" rx="6" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
    `<text x="${urlBarX + 12}" y="26" fill="#64748b" font-family="ui-monospace,SFMono-Regular,monospace" font-size="12">${escSvg(url)}</text>`,
    sidebar,
    // Page header
    `<text x="${contentX}" y="${topBarH + 46}" fill="#0f172a" font-family="system-ui,sans-serif" font-size="24" font-weight="700">${escSvg(title)}</text>`,
    `<text x="${contentX}" y="${topBarH + 70}" fill="#64748b" font-family="system-ui,sans-serif" font-size="14">${escSvg(subtitle)}</text>`,
    ...headerControls,
    `<line x1="${contentX}" y1="${topBarH + 88}" x2="${contentX + contentW}" y2="${topBarH + 88}" stroke="#e2e8f0" stroke-width="1" />`,
    body,
    `</svg>`,
  ].join("");

  return { uri: encodeSvgDataUri(svg), contentX, contentW };
}
