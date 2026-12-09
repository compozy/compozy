/**
 * Agent `openui` fence fixtures for Screen 02 (`transcript-components-02-agent-fences`).
 *
 * Includes the partial mid-stream `TranscriptBlock v1` snapshot (preserving the 3-column stat grid
 * track count so painted stats never shift when the 3rd stat lands, F12), the inert-runtime
 * stripped block (F26), the unmistakably malformed `openui` fence (F22), and the 20 rendered
 * Linear issue nodes + 4 limit fallbacks for US-004.EC-3 (F13).
 */
import type { TranscriptBlock, TranscriptTone } from "../transcript-components-shared/types";

/** Mid-stream frame: card header + first two completed stats in a reserved 3-col strip (F12). */
export const STREAMING_RELEASE_SUMMARY_BLOCK: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "release",
      title: "Release v0.9.4 readiness",
      subtitle: "Branch fix/checkout-flake · 2 blockers remaining",
      badge: { label: "Blocked", tone: "warning" },
    },
    children: [
      {
        type: "stack",
        props: { direction: "horizontal", gap: "md", columns: 3 },
        children: [
          {
            type: "stat",
            props: {
              label: "Tests passing",
              value: "1,417",
              delta: "+12",
              tone: "success",
            },
          },
          {
            type: "stat",
            props: {
              label: "Coverage",
              value: "81.4%",
              delta: "+0.6%",
              tone: "success",
            },
          },
        ],
      },
    ],
  },
};

/**
 * Valid static structure remaining after `Query(...)`, `@Run(...)`, and `$selectedSuite` runtime
 * constructs are silently stripped from an agent `openui` fence (US-004.EC-8).
 */
export const INERT_RUNTIME_RESULT_BLOCK: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "release",
      title: "Release v0.9.4 readiness",
      subtitle: "Branch fix/checkout-flake · 2 blockers remaining",
      badge: { label: "Blocked", tone: "warning" },
    },
    children: [
      {
        type: "stack",
        props: { direction: "horizontal", gap: "md", columns: 3 },
        children: [
          {
            type: "stat",
            props: { label: "Tests passing", value: "1,417", delta: "+12", tone: "success" },
          },
          {
            type: "stat",
            props: { label: "Coverage", value: "81.4%", delta: "+0.6%", tone: "success" },
          },
          {
            type: "stat",
            props: { label: "Build time", value: "3m 12s", delta: "−18% vs main", tone: "success" },
          },
        ],
      },
      {
        type: "table",
        props: {
          columns: [
            { key: "suite", label: "Failing suite" },
            { key: "status", label: "Status" },
            { key: "retries", label: "Retries", align: "right" },
          ],
          rows: [
            {
              id: "s1",
              cells: {
                suite: "checkout/payment-submit.spec.ts",
                status: { text: "Failed", tone: "danger" },
                retries: "2",
              },
            },
            {
              id: "s2",
              cells: {
                suite: "checkout/retry-backoff.spec.ts",
                status: { text: "Failed", tone: "danger" },
                retries: "1",
              },
            },
          ],
        },
      },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "open-milestone-inert",
              title: "Open milestone",
              kind: "url",
              url: "https://linear.app/compozy/milestone/v094",
            },
            {
              id: "copy-inert",
              title: "Copy summary",
              kind: "copy",
              content: "Release v0.9.4: 1,417 tests passing, 81.4% coverage, 2 failing specs.",
            },
          ],
        },
      },
    ],
  },
};

/**
 * Unmistakably broken `openui` fence (unclosed bracket and truncated string mid-statement) that
 * falls back to the standard product `CodeBlock` (US-004.EC-2, F22).
 */
export const MALFORMED_OPENUI_FENCE = [
  'root = Card("Release v0.9.4 readiness", [stats, checklist, blockers])',
  'stats = Stack("horizontal", "md", [',
  '  Stat("Tests passing", "1,417", "+12", "success"),',
  '  Stat("Coverage", "81.4%", "+0.6%", "success"),',
  '  Stat("Build time", "3m 12s", "−18% vs m',
].join("\n");

/** Parent card for `limit-fallback` (US-004.EC-3): 20 extension nodes render, then 4 fallbacks. */
export const LIMIT_FALLBACK_SUMMARY_BLOCK: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "release",
      title: "Cycle 42 · Checkout issues",
      subtitle: "Engineering · Checkout · Cycle 42",
      badge: { label: "24 issues", tone: "neutral" },
    },
    children: [
      {
        type: "progress",
        props: {
          value: 17 / 24,
          label: "17 of 24 issues closed in Cycle 42",
          tone: "info",
        },
      },
    ],
  },
};

const CYCLE_42_ISSUES: ReadonlyArray<{
  readonly id: string;
  readonly title: string;
  readonly status: string;
  readonly tone: TranscriptTone;
}> = [
  {
    id: "COMP-2481",
    title: "Checkout test times out on slow runners",
    status: "In Progress",
    tone: "warning",
  },
  {
    id: "COMP-2479",
    title: "Retry backoff skips jitter on 429 webhook responses",
    status: "In Review",
    tone: "info",
  },
  {
    id: "COMP-2478",
    title: "Persist cart coupon discount across payment retries",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2477",
    title: "Guard duplicate Stripe intent submission on double click",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2476",
    title: "Emit runner CPU load in Playwright trace metadata",
    status: "In Review",
    tone: "info",
  },
  {
    id: "COMP-2475",
    title: "Surface currency mismatch before confirming card charge",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2474",
    title: "Split checkout fixture seed by Playwright worker index",
    status: "In Progress",
    tone: "warning",
  },
  {
    id: "COMP-2473",
    title: "Normalize tax rounding for multi-seat annual renewals",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2472",
    title: "Clear stale idempotency key after cart line item edit",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2471",
    title: "Retry Stripe stub startup when ephemeral port collides",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2470",
    title: "Trim checkout summary DOM before Playwright snapshot",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2469",
    title: "Log payment intent latency histogram in staging metrics",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2468",
    title: "Preserve billing address fields on 3DS redirect return",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2467",
    title: "Cancel pending coupon validation when drawer closes",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2466",
    title: "Show inline error when postal code fails AVS check",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2465",
    title: "Stabilize invoice download locator in webkit CI shard",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2464",
    title: "Deduplicate webhook delivery audit rows per event ID",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2463",
    title: "Cap checkout session poll interval on background tabs",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2462",
    title: "Verify VAT receipt PDF totals against ledger entries",
    status: "Done",
    tone: "success",
  },
  {
    id: "COMP-2461",
    title: "Reset payment button focus after declined card recovery",
    status: "Done",
    tone: "success",
  },
];

/** The first 20 compact Linear issue cards rendered before the US-004.EC-3 node limit kicks in. */
export const LIMIT_FALLBACK_ISSUES: readonly TranscriptBlock[] = CYCLE_42_ISSUES.map(item => ({
  block: "v1",
  footer: "From Linear",
  root: {
    type: "card",
    id: `limit-issue-${item.id}`,
    props: {
      icon: "linear",
      title: `${item.id} · ${item.title}`,
      subtitle: "Engineering · Checkout · Cycle 42",
      badge: { label: item.status, tone: item.tone },
    },
    children: [],
  },
}));

/** Number of extension nodes beyond the 20-node limit (nodes 21–24). */
export const LIMIT_FALLBACK_OVERFLOW_COUNT = 4;
