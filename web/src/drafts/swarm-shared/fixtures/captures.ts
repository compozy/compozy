/**
 * Capture and series fixtures for the Progress tab (S11) and Messages capture cards.
 * Uses 6 copied real product screenshots for series covers and synthetic `image/svg+xml`
 * data URIs with two visible differences per series so `ImageCompare` shows real changes.
 */
import desktopsShot from "../assets/s-desktops.jpg";
import filesShot from "../assets/s-files.jpg";
import sessionShot from "../assets/s-session.jpg";
import tasksShot from "../assets/s-tasks.jpg";
import terminalShot from "../assets/s-terminal.jpg";
import workspacesShot from "../assets/s-workspaces.jpg";
import type { SwarmCapture, SwarmCaptureSeries } from "../model";
import { isoAgo } from "./time";

interface SyntheticScene {
  label: string;
  subtitle: string;
  barWidth: number;
  highlightRow: number;
  badgeText: string;
  badgeChanged: boolean;
  columns: number;
}

function makeCaptureSvgDataUri(scene: SyntheticScene, width: number, height: number): string {
  const rowCount = 4;
  const rows = Array.from({ length: rowCount }, (_, i) => {
    const y = 112 + i * 42;
    const active = i === scene.highlightRow;
    const fill = active ? "#232323" : "#1a1a1a";
    const stroke = active ? "#383838" : "#262626";
    const colWidths = scene.columns === 4 ? [150, 90, 90, 70] : [190, 120, 90];
    const bars = colWidths
      .map((w, c) => {
        const x = 56 + colWidths.slice(0, c).reduce((sum, prev) => sum + prev + 16, 0);
        const colFill = c === colWidths.length - 1 && active ? "#34d399" : "#3a3a3f";
        return `<rect x="${x}" y="${y + 13}" width="${w}" height="8" rx="3" fill="${colFill}" />`;
      })
      .join("");
    return `<rect x="40" y="${y}" width="${width - 80}" height="34" rx="6" fill="${fill}" stroke="${stroke}" stroke-width="1" />${bars}`;
  }).join("");

  const badgeFill = scene.badgeChanged ? "#1e342c" : "#2e2e2e";
  const badgeInk = scene.badgeChanged ? "#34d399" : "#bababa";
  const svg = [
    `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">`,
    `<rect width="${width}" height="${height}" fill="#131313" />`,
    `<rect x="20" y="20" width="${width - 40}" height="${height - 40}" rx="10" fill="#1a1a1a" stroke="#262626" stroke-width="1" />`,
    `<text x="40" y="54" fill="#ececec" font-family="system-ui,sans-serif" font-size="16" font-weight="600">${scene.label}</text>`,
    `<text x="40" y="76" fill="#989898" font-family="system-ui,sans-serif" font-size="12">${scene.subtitle}</text>`,
    `<rect x="${width - 170}" y="38" width="130" height="24" rx="12" fill="${badgeFill}" />`,
    `<text x="${width - 105}" y="54" text-anchor="middle" fill="${badgeInk}" font-family="monospace" font-size="11">${scene.badgeText}</text>`,
    `<rect x="40" y="90" width="${width - 80}" height="8" rx="4" fill="#232323" />`,
    `<rect x="40" y="90" width="${scene.barWidth}" height="8" rx="4" fill="${scene.badgeChanged ? "#1f87fc" : "#7a7a80"}" />`,
    rows,
    `</svg>`,
  ].join("");
  return `data:image/svg+xml;utf8,${encodeURIComponent(svg)}`;
}

interface SeriesBlueprint {
  id: string;
  title: string;
  memberName: string;
  coverSrc: string;
  count: number;
  baseSeq: number;
  captions: readonly string[];
}

const VOLUME_BLUEPRINTS: readonly SeriesBlueprint[] = [
  {
    id: "invoices-table",
    title: "Invoices table",
    memberName: "qa-web",
    coverSrc: sessionShot,
    count: 12,
    baseSeq: 14,
    captions: [
      "Legacy invoices view before ledger swap",
      "Dual-read column alignment check",
      "Empty state with zero pending rows",
      "Paginated ledger rows (page 2 of 9)",
      "Status column after currency formatter fix",
      "Final verified table on staging",
    ],
  },
  {
    id: "payment-history",
    title: "Payment history",
    memberName: "qa-web",
    coverSrc: filesShot,
    count: 9,
    baseSeq: 48,
    captions: [
      "Baseline payment detail drawer",
      "Settlement timestamp aligned to UTC",
      "Refund line item indentation fix",
      "Ledger reference id added to footer",
    ],
  },
  {
    id: "ledger-lag-chart",
    title: "Ledger lag panel",
    memberName: "metrics",
    coverSrc: terminalShot,
    count: 8,
    baseSeq: 88,
    captions: [
      "Initial replication lag spike during chunk 1",
      "Batch size lowered from 5k to 1k rows",
      "Steady 18ms p95 lag after index tuning",
      "Alert threshold line added at 250ms",
    ],
  },
  {
    id: "webhook-retries",
    title: "Webhook retry monitor",
    memberName: "rollout",
    coverSrc: tasksShot,
    count: 5,
    baseSeq: 132,
    captions: [
      "Queue depth before cutover dry-run",
      "Exponential backoff curve verified",
      "Zero dead-letter events after replay",
    ],
  },
  {
    id: "cutover-runbook",
    title: "Cutover checklist",
    memberName: "docs",
    coverSrc: workspacesShot,
    count: 5,
    baseSeq: 185,
    captions: [
      "Draft rollback steps rendered in docs",
      "Added SQL verification commands",
      "Final checklist reviewed by lead",
    ],
  },
  {
    id: "smoke-report",
    title: "Staging smoke report",
    memberName: "schema",
    coverSrc: desktopsShot,
    count: 1,
    baseSeq: 260,
    captions: ["Single baseline capture before cutover"],
  },
];

function buildSeries(blueprint: SeriesBlueprint, seriesIdx: number): SwarmCaptureSeries {
  const captures: SwarmCapture[] = [];
  for (let i = 0; i < blueprint.count; i++) {
    const isCover = i === 0;
    const isDifferentSize = seriesIdx === 0 && i === blueprint.count - 1;
    const isFailed = seriesIdx === 1 && i === 3;
    const width = isDifferentSize ? 1280 : 1440;
    const height = isDifferentSize ? 800 : 900;
    const caption =
      blueprint.captions[i % blueprint.captions.length]! +
      (i >= blueprint.captions.length ? ` (pass ${i + 1})` : "");
    const changed = i >= Math.floor(blueprint.count / 2);
    const src = isCover
      ? blueprint.coverSrc
      : makeCaptureSvgDataUri(
          {
            label: `${blueprint.title} · #${i + 1}`,
            subtitle: caption,
            barWidth: Math.min(540, 120 + i * 38),
            highlightRow: i % 4,
            badgeText: changed ? "LEDGER V2" : "LEGACY V1",
            badgeChanged: changed,
            columns: changed ? 4 : 3,
          },
          640,
          360
        );
    captures.push({
      id: `cap-${blueprint.id}-${i + 1}`,
      seriesId: blueprint.id,
      index: i + 1,
      caption,
      author: blueprint.memberName,
      takenAt: isoAgo(44 - Math.min(42, seriesIdx * 4 + i * 2)),
      messageSeq: blueprint.baseSeq + i * 2,
      src,
      width,
      height,
      bytes: isCover ? 168_420 : 14_200 + i * 640,
      failed: isFailed || undefined,
    });
  }
  return {
    id: blueprint.id,
    title: blueprint.title,
    memberName: blueprint.memberName,
    captures,
  };
}

/** 6 series with 40 captures (12, 9, 8, 5, 5, 1) for volume and Progress states. */
export const VOLUME_CAPTURE_SERIES: readonly SwarmCaptureSeries[] =
  VOLUME_BLUEPRINTS.map(buildSeries);

/** 3 series for the normal swarm state (Invoices table, Payment history, Ledger lag panel). */
export const NORMAL_CAPTURE_SERIES: readonly SwarmCaptureSeries[] = VOLUME_CAPTURE_SERIES.slice(
  0,
  3
).map((series, idx) => ({
  ...series,
  captures: series.captures.slice(0, idx === 0 ? 4 : 3).map((cap, capIdx) => ({
    ...cap,
    failed: undefined,
    messageSeq: 18 + idx * 7 + capIdx * 2,
  })),
}));
