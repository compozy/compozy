import type {
  RestartCounts,
  RestartReport,
  RestartReportItem,
  RestartSummary,
} from "@/systems/settings/types";

const NO_COUNTS: RestartCounts = {
  needs_you: 0,
  pending: 0,
  continued: 0,
  relaunched: 0,
  reopened: 0,
  ended: 0,
};

/** A time of the day, some days before today, so the page always says the same words. */
function dayTime(daysAgo: number, hours: number, minutes: number): string {
  const at = new Date();
  at.setDate(at.getDate() - daysAgo);
  at.setHours(hours, minutes, 0, 0);
  return at.toISOString();
}

const STOREFRONT = { workspace_id: "ws_storefront", workspace_name: "storefront" };
const PAYMENTS = { workspace_id: "ws_payments", workspace_name: "payments-api" };
const COUPON = { session_id: "sess_coupon", session_name: "Fix the coupon rounding" };
const REFUND = { session_id: "sess_refund", session_name: "Partial refunds" };

const NEWEST_ID = "rst-9f2c10";
const SATURDAY_ID = "rst-6b20f1";
const PROFILE = { profile_id: "00000000000000000000000000" };

/** What the newest restart settled: two agents, a dev server, a question, a monitor and a build. */
export const restartReportSettledItemsFixture: RestartReportItem[] = [
  {
    ...PROFILE,
    ...STOREFRONT,
    ...COUPON,
    id: "turn_coupon",
    restart_id: NEWEST_ID,
    kind: "turn",
    outcome: "continued",
    label: "Fix the coupon rounding",
    can_continue: false,
  },
  {
    ...PROFILE,
    id: "turn_translate",
    restart_id: NEWEST_ID,
    kind: "turn",
    outcome: "continued",
    label: "Translate the update page",
    session_id: "sess_translate",
    session_name: "Translate the update page",
    workspace_id: "ws_docs",
    workspace_name: "docs-site",
    can_continue: false,
  },
  {
    ...PROFILE,
    ...STOREFRONT,
    ...COUPON,
    id: "term_bun_dev",
    restart_id: NEWEST_ID,
    kind: "terminal",
    outcome: "relaunched",
    label: "bun dev",
    can_continue: false,
  },
  {
    ...PROFILE,
    ...PAYMENTS,
    ...REFUND,
    id: "permission_refund",
    restart_id: NEWEST_ID,
    kind: "question",
    outcome: "reopened",
    label: "Which currency does the refund use?",
    can_continue: false,
  },
  {
    ...PROFILE,
    ...STOREFRONT,
    id: "monitor_pr",
    restart_id: NEWEST_ID,
    kind: "monitor",
    outcome: "reopened",
    label: "Pull request #412",
    session_id: "sess_release",
    session_name: "Release notes 2.8",
    can_continue: false,
  },
  {
    ...PROFILE,
    ...STOREFRONT,
    ...COUPON,
    id: "term_go_test",
    restart_id: NEWEST_ID,
    kind: "terminal",
    outcome: "ended",
    label: "go test ./...",
    run: 1,
    can_run_again: true,
    can_continue: false,
  },
];

/** A turn that waits for a person, in the newest restart unless the test says otherwise. */
export function restartOpenTurnFixture(
  id: string,
  label: string,
  overrides: Partial<RestartReportItem> = {}
): RestartReportItem {
  return {
    ...PROFILE,
    ...PAYMENTS,
    id: `turn_${id}`,
    restart_id: NEWEST_ID,
    kind: "turn",
    outcome: "needs_you",
    label,
    session_id: `sess_${id}`,
    session_name: label,
    interruption_id: `int_${id}`,
    interrupted_at: dayTime(0, 15, 2),
    reason: "provider_unavailable",
    can_continue: true,
    ...overrides,
  };
}

/** Two turns can continue, one needs its folder, and one command can run again. */
export const restartReportOpenItemsFixture: RestartReportItem[] = [
  restartOpenTurnFixture("orders", "Import orders from CSV"),
  restartOpenTurnFixture("billing", "Rename the billing module", {
    workspace_id: "ws_billing",
    workspace_name: "billing",
    reason: "directory_missing",
    can_continue: false,
  }),
  {
    ...PROFILE,
    ...PAYMENTS,
    ...REFUND,
    id: "term_stripe",
    restart_id: NEWEST_ID,
    kind: "terminal",
    outcome: "ended",
    reason: "port_in_use",
    label: "stripe listen",
    run: 2,
    can_run_again: true,
    can_continue: false,
  },
  restartOpenTurnFixture("search", "Search by order number", {
    ...STOREFRONT,
    restart_id: SATURDAY_ID,
    interrupted_at: dayTime(3, 18, 21),
    reason: "interruption_too_old",
  }),
];

export const restartReportManyItemsFixture: RestartReportItem[] = [
  ...restartReportOpenItemsFixture,
  ...[
    "Flaky checkout spec",
    "Upgrade the payment SDK",
    "Remove the legacy cart",
    "Rate limits for the public API that partners call from their own back offices",
    "Accessibility pass on the product page",
    "Nightly export to the warehouse",
    "Move the image pipeline to workers",
  ].map((label, index) => restartOpenTurnFixture(`many_${index}`, label)),
];

/** A report with these items. Its counts follow them, without the processes. */
export function restartReportFixture(
  items: RestartReportItem[],
  overrides: Partial<RestartReport> = {}
): RestartReport {
  const counts = { ...NO_COUNTS };
  let earlier = 0;
  for (const item of items) {
    if (item.restart_id !== NEWEST_ID) earlier += 1;
    else if (item.kind !== "process") counts[item.outcome] += 1;
  }
  return {
    id: NEWEST_ID,
    kind: "planned",
    cause: "update",
    from_version: "0.14.2",
    to_version: "0.15.0",
    stopped_at: dayTime(0, 15, 2),
    ready_at: dayTime(0, 15, 3),
    settled_at: counts.pending > 0 ? null : dayTime(0, 15, 4),
    counts,
    hidden: { items: 0 },
    earlier: { needs_you: earlier },
    items,
    ...overrides,
  };
}

function earlierReport(
  summary: Pick<RestartSummary, "id" | "kind" | "cause"> & { to_version?: string },
  at: string,
  items: RestartReportItem[]
): RestartReport {
  const own = items.map(item => ({ ...item, restart_id: summary.id }));
  const counts = { ...NO_COUNTS };
  for (const item of own) counts[item.outcome] += 1;
  return {
    ...summary,
    stopped_at: at,
    ready_at: at,
    settled_at: at,
    counts,
    hidden: { items: 0 },
    earlier: { needs_you: 0 },
    items: own,
  };
}

function past(
  id: string,
  outcome: RestartReportItem["outcome"],
  label: string,
  overrides: Partial<RestartReportItem> = {}
): RestartReportItem {
  return restartOpenTurnFixture(id, label, {
    outcome,
    reason: undefined,
    can_continue: false,
    ...overrides,
  });
}

export const earlierRestartsFixture: RestartReport[] = [
  earlierReport({ id: "rst-7d0e55", kind: "system", cause: "signal" }, dayTime(1, 9, 40), [
    past("webhooks", "continued", "Retry failed webhooks"),
    past("invoices", "continued", "Dark theme for invoices", STOREFRONT),
    past("pnpm", "ended", "pnpm build", { ...STOREFRONT, kind: "terminal" }),
  ]),
  earlierReport(
    { id: SATURDAY_ID, kind: "planned", cause: "update", to_version: "0.14.2" },
    dayTime(3, 18, 21),
    [
      past("search", "needs_you", "Search by order number", STOREFRONT),
      past("storybook", "relaunched", "pnpm storybook", { ...STOREFRONT, kind: "terminal" }),
      past("pr", "reopened", "Pull request #398", { ...STOREFRONT, kind: "monitor" }),
    ]
  ),
  earlierReport({ id: "rst-5a11c8", kind: "crash", cause: "" }, dayTime(9, 11, 7), [
    past("sdk", "continued", "Upgrade the payment SDK"),
    past("zsh", "ended", "zsh", { kind: "terminal" }),
  ]),
  earlierReport({ id: "rst-49f0aa", kind: "planned", cause: "settings" }, dayTime(10, 16, 45), []),
];
