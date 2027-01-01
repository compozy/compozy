/** What the 15:02 update did, and the restarts before it. */
import { COUPON, REFUND, RELEASE, TRANSLATE } from "./fixtures";
import type { RestartRecord, RestartReportItem } from "./model";

export const REPORT_CONTINUED: readonly RestartReportItem[] = [
  {
    id: "r-coupon",
    kind: "turn",
    outcome: "continued",
    label: COUPON.title,
    project: "storefront",
  },
  {
    id: "r-translate",
    kind: "turn",
    outcome: "continued",
    label: TRANSLATE.title,
    project: "docs-site",
  },
  {
    id: "r-bun",
    kind: "terminal",
    outcome: "relaunched",
    label: "bun dev",
    session: COUPON.title,
    project: "storefront",
    reason: "Ready on port 5173",
  },
  {
    id: "r-question",
    kind: "question",
    outcome: "reopened",
    label: "Which currency does the refund use?",
    session: REFUND.title,
    project: "payments-api",
  },
  {
    id: "r-monitor",
    kind: "monitor",
    outcome: "reopened",
    label: "Pull request #412",
    session: RELEASE.title,
    project: "storefront",
  },
  {
    id: "r-go",
    kind: "terminal",
    outcome: "ended",
    label: "go test ./...",
    session: COUPON.title,
    project: "storefront",
    action: "run_again",
  },
];

const ORDERS_ITEM: RestartReportItem = {
  id: "n-orders",
  kind: "turn",
  outcome: "needs_you",
  label: "Import orders from CSV",
  project: "payments-api",
  reason: "The agent did not start. Codex is signed out.",
  action: "continue",
};
const STRIPE_ITEM: RestartReportItem = {
  id: "n-stripe",
  kind: "terminal",
  outcome: "needs_you",
  label: "stripe listen",
  session: REFUND.title,
  project: "payments-api",
  reason: "Port 4242 is in use by node.",
  action: "run_again",
};
const BILLING_ITEM: RestartReportItem = {
  id: "n-billing",
  kind: "turn",
  outcome: "needs_you",
  label: "Rename the billing module",
  project: "billing",
  reason: "The project folder is missing.",
  action: "open",
};
/** It stays open from an earlier restart, so the newest report lists it too. */
export const SEARCH_ITEM: RestartReportItem = {
  id: "n-search",
  kind: "turn",
  outcome: "needs_you",
  label: "Search by order number",
  project: "storefront",
  reason: "It stopped on Saturday, more than 24 hours ago.",
  action: "continue",
};

export const REPORT_NEEDS_YOU: readonly RestartReportItem[] = [
  ORDERS_ITEM,
  BILLING_ITEM,
  STRIPE_ITEM,
  SEARCH_ITEM,
];

export const REPORT_NEEDS_YOU_MANY: readonly RestartReportItem[] = [
  ...REPORT_NEEDS_YOU,
  ...[
    "Flaky checkout spec",
    "Upgrade the payment SDK",
    "Remove the legacy cart",
    "Rate limits for the public API that partners call from their own back offices",
    "Accessibility pass on the product page",
    "Nightly export to the warehouse",
    "Move the image pipeline to workers",
  ].map((label, index): RestartReportItem => ({
    id: `n-many-${index}`,
    kind: "turn",
    outcome: "needs_you",
    label,
    project: index % 2 === 0 ? "storefront" : "payments-api",
    reason: "The agent did not start. Codex is signed out.",
    action: "continue",
  })),
];

const past = (
  id: string,
  outcome: RestartReportItem["outcome"],
  label: string,
  project: string,
  kind: RestartReportItem["kind"] = "turn"
): RestartReportItem => ({ id, kind, outcome, label, project });

export const EARLIER_RESTARTS: readonly RestartRecord[] = [
  {
    id: "rst-7d0e55",
    when: "Yesterday at 09:40",
    title: "The computer restarted",
    cause: "System",
    counts: { continued: 2, ended: 1 },
    items: [
      past("p1", "continued", "Retry failed webhooks", "payments-api"),
      past("p2", "continued", "Dark theme for invoices", "storefront"),
      past("p3", "ended", "pnpm build", "storefront", "terminal"),
    ],
  },
  {
    id: "rst-6b20f1",
    when: "Saturday at 18:21",
    title: "Updated to 0.14.2",
    cause: "You",
    counts: { needs_you: 1, relaunched: 1, reopened: 1 },
    items: [
      past("p4", "needs_you", "Search by order number", "storefront"),
      past("p5", "relaunched", "pnpm storybook", "storefront", "terminal"),
      past("p6", "reopened", "Pull request #398", "storefront", "monitor"),
    ],
  },
  {
    id: "rst-5a11c8",
    when: "Dec 28 at 11:07",
    title: "CompozyOS stopped unexpectedly",
    cause: "Crash",
    counts: { continued: 1, ended: 1 },
    items: [
      past("p7", "continued", "Upgrade the payment SDK", "payments-api"),
      past("p8", "ended", "zsh", "payments-api", "terminal"),
    ],
  },
  {
    id: "rst-49f0aa",
    when: "Dec 27 at 16:45",
    title: "Restarted to apply settings",
    cause: "You",
    counts: {},
    items: [],
  },
];

/** The same history after every item has a result. */
export const EARLIER_RESTARTS_SETTLED: readonly RestartRecord[] = EARLIER_RESTARTS.map(record =>
  record.counts.needs_you
    ? {
        ...record,
        counts: { ...record.counts, needs_you: undefined, continued: record.counts.needs_you },
        items: record.items.map(item =>
          item.outcome === "needs_you" ? { ...item, outcome: "continued" } : item
        ),
      }
    : record
);
