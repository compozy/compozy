/**
 * Light-page SVG product captures for operational & verification series:
 * - `renderLedgerLagSvg`: Replication lag line chart with threshold & batch-size tuning diffs
 * - `renderWebhookRetriesSvg`: Queue depth & exponential backoff bar chart
 * - `renderCutoverChecklistSvg`: Runbook markdown page with progressive checkboxes + SQL snippet
 * - `renderSmokeReportSvg`: Staging smoke test suite summary
 */
import { escSvg, wrapLightPageSvg } from "./svg-chrome";

export function renderLedgerLagSvg(step: number, width = 1440, height = 900): string {
  const sidebarW = 210;
  const x = sidebarW + 32;
  const w = width - sidebarW - 64;
  const topY = 152;
  const tuned = step >= 1;
  const steady = step >= 2;
  const hasThreshold = step >= 2;

  const kpis = [
    {
      label: "p95 replication lag",
      value: steady ? "18 ms" : tuned ? "84 ms" : "412 ms",
      ink: steady ? "#047857" : tuned ? "#b45309" : "#b91c1c",
    },
    { label: "Batch size", value: tuned ? "1,000 rows" : "5,000 rows", ink: "#0f172a" },
    {
      label: "Throughput",
      value: steady ? "14.2k rows/s" : tuned ? "11.8k rows/s" : "6.4k rows/s",
      ink: "#0f172a",
    },
  ];
  const cardW = Math.floor((w - 32) / 3);
  const kpiSvg = kpis
    .map((k, i) => {
      const cx = x + i * (cardW + 16);
      return [
        `<rect x="${cx}" y="${topY}" width="${cardW}" height="82" rx="8" fill="#f8fafc" stroke="#e2e8f0" stroke-width="1" />`,
        `<text x="${cx + 18}" y="${topY + 28}" fill="#64748b" font-family="system-ui,sans-serif" font-size="13" font-weight="500">${k.label}</text>`,
        `<text x="${cx + 18}" y="${topY + 62}" fill="${k.ink}" font-family="ui-monospace,SFMono-Regular,monospace" font-size="26" font-weight="700">${k.value}</text>`,
      ].join("");
    })
    .join("");

  const chartY = topY + 104;
  const chartH = height - chartY - 48;
  const plotX = x + 64;
  const plotW = w - 96;
  const plotY = chartY + 56;
  const plotH = chartH - 104;

  // Data series normalized 0..500ms
  const seriesPoints = steady
    ? [36, 28, 24, 20, 19, 18, 17, 18, 19, 18]
    : tuned
      ? [380, 340, 290, 210, 140, 110, 96, 88, 84, 82]
      : [180, 240, 310, 390, 440, 412, 395, 425, 418, 412];

  const coords = seriesPoints.map((val, i) => {
    const px = Math.round(plotX + (i / (seriesPoints.length - 1)) * plotW);
    const py = Math.round(plotY + plotH - (val / 500) * plotH);
    return `${px},${py}`;
  });
  const lineColor = steady ? "#059669" : tuned ? "#d97706" : "#dc2626";
  const areaFill = steady ? "#d1fae5" : tuned ? "#fef3c7" : "#fee2e2";
  const areaPath = `M ${plotX},${plotY + plotH} L ${coords.join(" L ")} L ${plotX + plotW},${plotY + plotH} Z`;
  const thresholdY = Math.round(plotY + plotH - (250 / 500) * plotH);

  const gridLines = [0, 125, 250, 375, 500]
    .map(ms => {
      const gy = Math.round(plotY + plotH - (ms / 500) * plotH);
      return [
        `<line x1="${plotX}" y1="${gy}" x2="${plotX + plotW}" y2="${gy}" stroke="#f1f5f9" stroke-width="1" />`,
        `<text x="${plotX - 10}" y="${gy + 4}" text-anchor="end" fill="#94a3b8" font-family="ui-monospace,SFMono-Regular,monospace" font-size="11">${ms}ms</text>`,
      ].join("");
    })
    .join("");

  const chartSvg = [
    `<rect x="${x}" y="${chartY}" width="${w}" height="${chartH}" rx="10" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
    `<text x="${x + 24}" y="${chartY + 34}" fill="#0f172a" font-family="system-ui,sans-serif" font-size="15" font-weight="600">Replication lag over time (ledger_v2_replica)</text>`,
    gridLines,
    `<path d="${areaPath}" fill="${areaFill}" opacity="0.55" />`,
    `<polyline points="${coords.join(" ")}" fill="none" stroke="${lineColor}" stroke-width="3" stroke-linejoin="round" />`,
    hasThreshold
      ? [
          `<line x1="${plotX}" y1="${thresholdY}" x2="${plotX + plotW}" y2="${thresholdY}" stroke="#ef4444" stroke-width="1.5" stroke-dasharray="6 4" />`,
          `<rect x="${plotX + plotW - 144}" y="${thresholdY - 26}" width="136" height="22" rx="4" fill="#fef2f2" stroke="#fecaca" stroke-width="1" />`,
          `<text x="${plotX + plotW - 76}" y="${thresholdY - 11}" text-anchor="middle" fill="#b91c1c" font-family="system-ui,sans-serif" font-size="11" font-weight="600">Alert threshold 250ms</text>`,
        ].join("")
      : "",
  ].join("");

  return wrapLightPageSvg({
    width,
    height,
    url: "metrics.acme-billing.test/dashboards/ledger-lag",
    activeNav: "Ledger Lag",
    title: "Ledger replication lag",
    subtitle: steady
      ? "Steady 18ms p95 after index tuning and 1k batch sizing"
      : tuned
        ? "Batch size lowered to 1,000 rows, lag draining"
        : "Initial replication lag spike during chunk 1 backfill",
    badge: steady
      ? { text: "Healthy · 18ms", tone: "success" }
      : tuned
        ? { text: "Draining · 84ms", tone: "warn" }
        : { text: "Lag spike · 412ms", tone: "warn" },
    body: `${kpiSvg}${chartSvg}`,
  }).uri;
}

export function renderWebhookRetriesSvg(step: number, width = 1440, height = 900): string {
  const sidebarW = 210;
  const x = sidebarW + 32;
  const w = width - sidebarW - 64;
  const topY = 152;
  const clean = step >= 2;
  const bars = clean ? [92, 6, 2, 0, 0] : step === 1 ? [68, 22, 10, 4, 1] : [42, 34, 26, 18, 14];
  const labels = [
    "Attempt 1 (0s)",
    "Attempt 2 (2s)",
    "Attempt 3 (8s)",
    "Attempt 4 (32s)",
    "Dead-letter",
  ];
  const chartH = 380;
  const barW = Math.floor((w - 160) / bars.length);

  const barSvg = bars
    .map((val, idx) => {
      const bx = x + 44 + idx * (barW + 22);
      const bh = Math.round((val / 100) * 240);
      const by = topY + 300 - bh;
      const fill = idx === 4 && val > 0 ? "#ef4444" : idx === 0 ? "#2563eb" : "#64748b";
      return [
        `<rect x="${bx}" y="${by}" width="${barW}" height="${Math.max(4, bh)}" rx="6" fill="${fill}" />`,
        `<text x="${bx + barW / 2}" y="${by - 10}" text-anchor="middle" fill="#0f172a" font-family="ui-monospace,SFMono-Regular,monospace" font-size="14" font-weight="700">${val}</text>`,
        `<text x="${bx + barW / 2}" y="${topY + 328}" text-anchor="middle" fill="#64748b" font-family="system-ui,sans-serif" font-size="12">${labels[idx]}</text>`,
      ].join("");
    })
    .join("");

  const body = [
    `<rect x="${x}" y="${topY}" width="${w}" height="${chartH}" rx="10" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
    `<text x="${x + 24}" y="${topY + 34}" fill="#0f172a" font-family="system-ui,sans-serif" font-size="15" font-weight="600">Webhook delivery attempts by backoff bucket</text>`,
    `<line x1="${x + 32}" y1="${topY + 300}" x2="${x + w - 32}" y2="${topY + 300}" stroke="#e2e8f0" stroke-width="1" />`,
    barSvg,
    `<rect x="${x}" y="${topY + chartH + 24}" width="${w}" height="120" rx="10" fill="${clean ? "#ecfdf5" : "#f8fafc"}" stroke="${clean ? "#a7f3d0" : "#e2e8f0"}" stroke-width="1" />`,
    `<text x="${x + 24}" y="${topY + chartH + 62}" fill="${clean ? "#065f46" : "#0f172a"}" font-family="system-ui,sans-serif" font-size="16" font-weight="700">${clean ? "0 dead-letter events remaining after exponential backoff replay" : `${bars[4]} dead-letter events queued for replay`}</text>`,
    `<text x="${x + 24}" y="${topY + chartH + 92}" fill="#64748b" font-family="ui-monospace,SFMono-Regular,monospace" font-size="13">policy: jitter=full · base=2s · max_attempts=5 · signature=v2-hmac</text>`,
  ].join("");

  return wrapLightPageSvg({
    width,
    height,
    url: "ops.acme-billing.test/webhooks/retries",
    activeNav: "Webhooks",
    title: "Webhook retry monitor",
    subtitle: "Delivery queue depth and dead-letter replay verification",
    badge: clean
      ? { text: "0 dead-letter", tone: "success" }
      : { text: `${bars[4]} dead-letter`, tone: "warn" },
    body,
  }).uri;
}

export function renderCutoverChecklistSvg(step: number, width = 1440, height = 900): string {
  const sidebarW = 210;
  const x = sidebarW + 32;
  const w = width - sidebarW - 64;
  const topY = 152;
  const checkedCount = Math.min(5, 2 + step);
  const items = [
    "Freeze legacy schema migrations on billing-primary",
    "Verify dual-write trigger lag < 25ms for 15 minutes",
    "Run SQL parity check across invoices and settlements",
    "Flip read feature flag ledger_v2_read=100%",
    "Confirm rollback trigger tested on staging snapshot",
  ];

  const listSvg = items
    .map((text, idx) => {
      const done = idx < checkedCount;
      const ry = topY + 24 + idx * 54;
      return [
        `<rect x="${x + 24}" y="${ry}" width="22" height="22" rx="5" fill="${done ? "#10b981" : "#ffffff"}" stroke="${done ? "#10b981" : "#cbd5e1"}" stroke-width="1.5" />`,
        done
          ? `<path d="M ${x + 29} ${ry + 11} L ${x + 33} ${ry + 15} L ${x + 41} ${ry + 7}" fill="none" stroke="#ffffff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" />`
          : "",
        `<text x="${x + 60}" y="${ry + 16}" fill="${done ? "#0f172a" : "#475569"}" font-family="system-ui,sans-serif" font-size="15" font-weight="${done ? "600" : "400"}">${escSvg(text)}</text>`,
      ].join("");
    })
    .join("");

  const sqlY = topY + 328;
  const showSql = step >= 1;
  const sqlBox = showSql
    ? [
        `<rect x="${x}" y="${sqlY}" width="${w}" height="156" rx="10" fill="#f8fafc" stroke="#e2e8f0" stroke-width="1" />`,
        `<text x="${x + 24}" y="${sqlY + 32}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="700">SQL VERIFICATION COMMAND</text>`,
        `<rect x="${x + 24}" y="${sqlY + 48}" width="${w - 48}" height="84" rx="6" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
        `<text x="${x + 40}" y="${sqlY + 78}" fill="#0f172a" font-family="ui-monospace,SFMono-Regular,monospace" font-size="13">SELECT count(*) AS drift FROM invoices i LEFT JOIN ledger_v2 l</text>`,
        `<text x="${x + 40}" y="${sqlY + 104}" fill="#047857" font-family="ui-monospace,SFMono-Regular,monospace" font-size="13">  ON l.invoice_id = i.id WHERE i.amount_cents != l.amount_cents; -- 0 rows</text>`,
      ].join("")
    : "";

  const body = [
    `<rect x="${x}" y="${topY}" width="${w}" height="304" rx="10" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
    listSvg,
    sqlBox,
  ].join("");

  return wrapLightPageSvg({
    width,
    height,
    url: "docs.acme-billing.test/runbooks/ledger-v2-cutover",
    activeNav: "Runbooks",
    title: "Cutover checklist",
    subtitle: `${checkedCount} of ${items.length} cutover gates verified for release`,
    badge:
      checkedCount === items.length
        ? { text: "Ready for cutover", tone: "success" }
        : { text: `${checkedCount}/${items.length} complete`, tone: "info" },
    body,
  }).uri;
}

export function renderSmokeReportSvg(width = 1440, height = 900): string {
  const sidebarW = 210;
  const x = sidebarW + 32;
  const w = width - sidebarW - 64;
  const topY = 152;
  const checks = [
    { name: "Schema migration idempotency", ms: "142 ms" },
    { name: "Dual-write trigger consistency", ms: "318 ms" },
    { name: "Invoice totals currency parity", ms: "204 ms" },
    { name: "Webhook HMAC signature rotation", ms: "89 ms" },
    { name: "Rollback dry-run snapshot restore", ms: "412 ms" },
  ];

  const rows = checks
    .map((c, idx) => {
      const ry = topY + 96 + idx * 72;
      return [
        `<rect x="${x}" y="${ry}" width="${w}" height="60" rx="8" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
        `<circle cx="${x + 26}" cy="${ry + 30}" r="8" fill="#10b981" />`,
        `<text x="${x + 48}" y="${ry + 35}" fill="#0f172a" font-family="system-ui,sans-serif" font-size="15" font-weight="600">${c.name}</text>`,
        `<rect x="${x + w - 180}" y="${ry + 18}" width="72" height="24" rx="12" fill="#ecfdf5" />`,
        `<text x="${x + w - 144}" y="${ry + 34}" text-anchor="middle" fill="#047857" font-family="system-ui,sans-serif" font-size="12" font-weight="600">Passed</text>`,
        `<text x="${x + w - 24}" y="${ry + 35}" text-anchor="end" fill="#64748b" font-family="ui-monospace,SFMono-Regular,monospace" font-size="13">${c.ms}</text>`,
      ].join("");
    })
    .join("");

  const banner = [
    `<rect x="${x}" y="${topY}" width="${w}" height="74" rx="10" fill="#ecfdf5" stroke="#a7f3d0" stroke-width="1" />`,
    `<text x="${x + 24}" y="${topY + 34}" fill="#065f46" font-family="system-ui,sans-serif" font-size="18" font-weight="700">All 5 staging smoke checks passed</text>`,
    `<text x="${x + 24}" y="${topY + 56}" fill="#047857" font-family="system-ui,sans-serif" font-size="13">Baseline verification run completed in 1.16s against staging-eu-1</text>`,
  ].join("");

  return wrapLightPageSvg({
    width,
    height,
    url: "ci.acme-billing.test/runs/staging-smoke-409",
    activeNav: "Smoke Tests",
    title: "Staging smoke report",
    subtitle: "Pre-cutover automated verification suite",
    badge: { text: "5 / 5 Passed", tone: "success" },
    body: `${banner}${rows}`,
  }).uri;
}
