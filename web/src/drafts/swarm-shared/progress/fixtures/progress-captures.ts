/**
 * Domain-authentic light-page SVG capture series fixtures for S11 Progress (`swarm-10-progress`).
 * Every capture's `messageSeq` and `takenAt` is pulled directly from `NORMAL_MESSAGES` or
 * `VOLUME_MESSAGES` so capture timestamps and `#seq` links always agree with the Messages feed
 * and rise monotonically together.
 */
import { NORMAL_MESSAGES, VOLUME_MESSAGES } from "../../fixtures/messages";
import type { SwarmCapture, SwarmCaptureSeries, SwarmMessage } from "../../model";
import { renderInvoicesTableSvg, renderPaymentHistorySvg } from "./svg-billing-pages";
import {
  renderCutoverChecklistSvg,
  renderLedgerLagSvg,
  renderSmokeReportSvg,
  renderWebhookRetriesSvg,
} from "./svg-ops-pages";

type SeriesRenderer = (step: number, width: number, height: number) => string;

interface ProgressSeriesSpec {
  readonly id: string;
  readonly title: string;
  readonly memberName: string;
  readonly messageSeqs: readonly number[];
  readonly feed: readonly SwarmMessage[];
  readonly captions: readonly string[];
  readonly render: SeriesRenderer;
  readonly failedIndex?: number;
  readonly compactLastSize?: boolean;
}

function lookupMessage(feed: readonly SwarmMessage[], seq: number): SwarmMessage {
  const found = feed[seq - 1];
  if (found && found.seq === seq) return found;
  return feed.find(msg => msg.seq === seq) ?? feed[feed.length - 1]!;
}

function buildProgressSeries(spec: ProgressSeriesSpec): SwarmCaptureSeries {
  const captures: SwarmCapture[] = spec.messageSeqs.map((seq, i) => {
    const msg = lookupMessage(spec.feed, seq);
    const isCompactLast = Boolean(spec.compactLastSize) && i === spec.messageSeqs.length - 1;
    const width = isCompactLast ? 960 : 1440;
    const height = isCompactLast ? 720 : 900;
    const baseCaption = spec.captions[i % spec.captions.length]!;
    const caption = isCompactLast
      ? "Compact tablet viewport (960 × 720) after sidebar collapse"
      : i >= spec.captions.length
        ? `${baseCaption} (pass ${i + 1})`
        : baseCaption;
    const src = spec.render(i, width, height);
    const failed = spec.failedIndex === i ? true : undefined;

    return {
      id: `cap-${spec.id}-${i + 1}`,
      seriesId: spec.id,
      index: i + 1,
      caption,
      author: spec.memberName,
      takenAt: msg.time,
      messageSeq: msg.seq,
      src,
      width,
      height,
      bytes: Math.max(24_000, src.length * 4),
      failed,
    };
  });

  return {
    id: spec.id,
    title: spec.title,
    memberName: spec.memberName,
    captures,
  };
}

const INVOICES_CAPTIONS = [
  "Legacy invoices empty state before Ledger V2 backfill",
  "Dual-read rows populated with Status column",
  "Ledger reference column and currency formatting applied",
  "Final verified table on staging with parity banner",
  "Paginated ledger rows (page 2 of 9)",
  "Filtered overdue billing slice on staging",
] as const;

const PAYMENT_CAPTIONS = [
  "Baseline payment settlements feed before drawer work",
  "Payment detail drawer opened for partial refund",
  "Settlement timestamp aligned to UTC with indented refund line",
  "Ledger reference id and verified badge added to drawer footer",
] as const;

const LAG_CAPTIONS = [
  "Initial replication lag spike (412ms) during chunk 1",
  "Batch size lowered from 5k to 1k rows, lag draining",
  "Steady 18ms p95 lag with 250ms alert threshold line",
  "Post-cutover soak curve holding steady below 20ms",
] as const;

const WEBHOOK_CAPTIONS = [
  "Dead-letter queue spike before backoff tuning",
  "Exponential backoff curve replaying queued events",
  "Zero dead-letter events remaining after replay",
] as const;

const CUTOVER_CAPTIONS = [
  "Draft rollback steps rendered in cutover runbook",
  "Added SQL parity verification query block",
  "Final cutover checklist verified for release",
] as const;

/**
 * Normal 3-series Progress set (10 captures), linked directly to `NORMAL_MESSAGES` (`#1..#42`).
 * `Invoices table` owns the newest capture (`#42`) so it opens by default at the top.
 */
export const PROGRESS_NORMAL_SERIES: readonly SwarmCaptureSeries[] = [
  buildProgressSeries({
    id: "invoices-table",
    title: "Invoices table",
    memberName: "qa-web",
    messageSeqs: [16, 22, 36, 42],
    feed: NORMAL_MESSAGES,
    captions: INVOICES_CAPTIONS,
    render: (step, w, h) => renderInvoicesTableSvg(step, w, h),
  }),
  buildProgressSeries({
    id: "payment-history",
    title: "Payment history",
    memberName: "qa-web",
    messageSeqs: [19, 31, 37],
    feed: NORMAL_MESSAGES,
    captions: PAYMENT_CAPTIONS,
    render: (step, w, h) => renderPaymentHistorySvg(step, w, h),
  }),
  buildProgressSeries({
    id: "ledger-lag-chart",
    title: "Ledger lag panel",
    memberName: "metrics",
    messageSeqs: [21, 28, 40],
    feed: NORMAL_MESSAGES,
    captions: LAG_CAPTIONS,
    render: (step, w, h) => renderLedgerLagSvg(step, w, h),
  }),
];

/** Single-capture series for `single-capture` state (no Compare button). */
export const PROGRESS_SINGLE_SERIES: readonly SwarmCaptureSeries[] = [
  buildProgressSeries({
    id: "smoke-report",
    title: "Staging smoke report",
    memberName: "schema",
    messageSeqs: [39],
    feed: NORMAL_MESSAGES,
    captions: ["Single baseline capture before cutover"],
    render: (_step, w, h) => renderSmokeReportSvg(w, h),
  }),
];

/** Different-sizes series (`1440 × 900` desktop vs `960 × 720` compact tablet) for `compare-sizes`. */
export const PROGRESS_COMPARE_SIZES_SERIES: readonly SwarmCaptureSeries[] = [
  buildProgressSeries({
    id: "invoices-table",
    title: "Invoices table",
    memberName: "qa-web",
    messageSeqs: [16, 22, 36, 42],
    feed: NORMAL_MESSAGES,
    captions: INVOICES_CAPTIONS,
    render: (step, w, h) => renderInvoicesTableSvg(step, w, h),
    compactLastSize: true,
  }),
  PROGRESS_NORMAL_SERIES[1]!,
  PROGRESS_NORMAL_SERIES[2]!,
];

/** Failed-image series with `Payment history` first and capture #3 failed (`image-failed`). */
export const PROGRESS_FAILED_SERIES: readonly SwarmCaptureSeries[] = [
  buildProgressSeries({
    id: "payment-history",
    title: "Payment history",
    memberName: "qa-web",
    messageSeqs: [19, 31, 37, 41],
    feed: NORMAL_MESSAGES,
    captions: PAYMENT_CAPTIONS,
    render: (step, w, h) => renderPaymentHistorySvg(step, w, h),
    failedIndex: 2,
  }),
  PROGRESS_NORMAL_SERIES[0]!,
  PROGRESS_NORMAL_SERIES[2]!,
];

/**
 * Volume set: 6 series with 40 captures (12, 9, 8, 5, 5, 1) for `volume-40`.
 * Every capture links directly to a Today message in `VOLUME_MESSAGES` (`#118..#294`)
 * whose timestamp and author align with the 298-message feed.
 */
export const PROGRESS_VOLUME_SERIES: readonly SwarmCaptureSeries[] = [
  buildProgressSeries({
    id: "invoices-table",
    title: "Invoices table",
    memberName: "qa-web",
    messageSeqs: [118, 134, 150, 166, 182, 198, 214, 230, 246, 262, 278, 294],
    feed: VOLUME_MESSAGES,
    captions: INVOICES_CAPTIONS,
    render: (step, w, h) => renderInvoicesTableSvg(step, w, h),
  }),
  buildProgressSeries({
    id: "payment-history",
    title: "Payment history",
    memberName: "qa-web",
    messageSeqs: [126, 142, 158, 174, 190, 206, 222, 238, 270],
    feed: VOLUME_MESSAGES,
    captions: PAYMENT_CAPTIONS,
    render: (step, w, h) => renderPaymentHistorySvg(step, w, h),
    failedIndex: 3,
  }),
  buildProgressSeries({
    id: "ledger-lag-chart",
    title: "Ledger lag panel",
    memberName: "metrics",
    messageSeqs: [152, 168, 184, 200, 216, 232, 248, 288],
    feed: VOLUME_MESSAGES,
    captions: LAG_CAPTIONS,
    render: (step, w, h) => renderLedgerLagSvg(step, w, h),
  }),
  buildProgressSeries({
    id: "webhook-retries",
    title: "Webhook retry monitor",
    memberName: "rollout",
    messageSeqs: [175, 199, 223, 247, 279],
    feed: VOLUME_MESSAGES,
    captions: WEBHOOK_CAPTIONS,
    render: (step, w, h) => renderWebhookRetriesSvg(step, w, h),
  }),
  buildProgressSeries({
    id: "cutover-runbook",
    title: "Cutover checklist",
    memberName: "docs",
    messageSeqs: [163, 187, 211, 235, 259],
    feed: VOLUME_MESSAGES,
    captions: CUTOVER_CAPTIONS,
    render: (step, w, h) => renderCutoverChecklistSvg(step, w, h),
  }),
  buildProgressSeries({
    id: "smoke-report",
    title: "Staging smoke report",
    memberName: "schema",
    messageSeqs: [251],
    feed: VOLUME_MESSAGES,
    captions: ["Single baseline capture before cutover"],
    render: (_step, w, h) => renderSmokeReportSvg(w, h),
  }),
];
