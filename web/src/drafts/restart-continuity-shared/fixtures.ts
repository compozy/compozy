/** One afternoon of work on one computer. Every restart screen shows the same sessions. */
import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";

import { handoffSession } from "../session-machine-handoff-shared/handoff-fixtures";
import type { RestartImpactItem, RestartWaitReason } from "./model";

export const NEXT_VERSION = "0.15.0";
export const CURRENT_VERSION = "0.14.2";
export const RESTART_TIME = "15:02";

type SessionSeed = Pick<RemoteSessionRowEntry, "id" | "title" | "project" | "state"> &
  Partial<RemoteSessionRowEntry>;

function session(seed: SessionSeed): RemoteSessionRowEntry {
  return {
    ...handoffSession("idle"),
    prNumber: undefined,
    branch: undefined,
    updatedLabel: "2m",
    minutesAgo: 2,
    ...seed,
  };
}

export const COUPON: RemoteSessionRowEntry = session({
  id: "sess-coupon",
  title: "Fix the coupon rounding",
  project: "storefront",
  state: "running",
  updatedLabel: "now",
  minutesAgo: 0,
});

export const TRANSLATE: RemoteSessionRowEntry = session({
  id: "sess-translate",
  title: "Translate the update page",
  project: "docs-site",
  state: "running",
  provider: "codex",
  model: "GPT-6.3 Astra",
});

export const REFUND: RemoteSessionRowEntry = session({
  id: "sess-refund",
  title: "Partial refunds",
  project: "payments-api",
  state: "attention",
  needsYouPhrase: "Waiting for input",
  updatedLabel: "18m",
  minutesAgo: 18,
});

export const RELEASE: RemoteSessionRowEntry = session({
  id: "sess-release",
  title: "Release notes 2.8",
  project: "storefront",
  state: "idle",
  updatedLabel: "31m",
  minutesAgo: 31,
});

export const WEBHOOKS: RemoteSessionRowEntry = session({
  id: "sess-webhooks",
  title: "Retry failed webhooks",
  project: "payments-api",
  state: "done",
  updatedLabel: "44m",
  minutesAgo: 44,
});

export const INVOICES: RemoteSessionRowEntry = session({
  id: "sess-invoices",
  title: "Dark theme for invoices",
  project: "storefront",
  state: "idle",
  provider: "codex",
  model: "GPT-6.3 Astra",
  updatedLabel: "2h",
  minutesAgo: 120,
});

export const SESSIONS: readonly RemoteSessionRowEntry[] = [
  REFUND,
  COUPON,
  TRANSLATE,
  RELEASE,
  WEBHOOKS,
  INVOICES,
];

const interrupted = (seed: Pick<SessionSeed, "id" | "title" | "project">) =>
  session({ ...seed, state: "attention", needsYouPhrase: "Interrupted" });

export const SEARCH: RemoteSessionRowEntry = {
  ...interrupted({
    id: "sess-search",
    title: "Search by order number",
    project: "storefront",
  }),
  updatedLabel: "2d",
  minutesAgo: 2880,
};
export const ORDERS: RemoteSessionRowEntry = interrupted({
  id: "sess-orders",
  title: "Import orders from CSV",
  project: "payments-api",
});
export const BILLING: RemoteSessionRowEntry = interrupted({
  id: "sess-billing",
  title: "Rename the billing module",
  project: "billing",
});

/** After a restart that could not continue three turns. */
export const INTERRUPTED_SESSIONS: readonly RemoteSessionRowEntry[] = [
  SEARCH,
  ORDERS,
  BILLING,
  ...SESSIONS,
];

/** The list with one session in another state, in the same order. */
export function sessionsWith(
  changed: readonly RemoteSessionRowEntry[],
  base: readonly RemoteSessionRowEntry[] = SESSIONS
): RemoteSessionRowEntry[] {
  return base.map(entry => changed.find(item => item.id === entry.id) ?? entry);
}

export const IMPACT: readonly RestartImpactItem[] = [
  {
    id: "term-go-test",
    kind: "terminal",
    effect: "ends",
    label: "go test ./...",
    session: COUPON.title,
    project: "storefront",
    fact: "4m 12s",
  },
  {
    id: "turn-coupon",
    kind: "turn",
    effect: "continues",
    label: COUPON.title,
    project: "storefront",
  },
  {
    id: "turn-translate",
    kind: "turn",
    effect: "continues",
    label: TRANSLATE.title,
    project: "docs-site",
  },
  {
    id: "term-bun-dev",
    kind: "terminal",
    effect: "comes_back",
    label: "bun dev",
    session: COUPON.title,
    project: "storefront",
    fact: "Port 5173",
  },
  {
    id: "question-currency",
    kind: "question",
    effect: "reopens",
    label: "Which currency does the refund use?",
    session: REFUND.title,
    project: "payments-api",
  },
  {
    id: "monitor-pr",
    kind: "monitor",
    effect: "reopens",
    label: "Pull request #412",
    session: RELEASE.title,
    project: "storefront",
  },
];

const BUSY_TURNS = [
  "Rename the billing module",
  "Flaky checkout spec",
  "Import orders from CSV",
  "Upgrade the payment SDK",
  "Search by order number",
  "Remove the legacy cart",
  "Rate limits for the public API",
  "Accessibility pass on the product page",
  "Nightly export to the warehouse",
];
const BUSY_COMMANDS = [
  ["ends", "pnpm build", "Upgrade the payment SDK", "1m 40s"],
  ["ends", "npx playwright test --shard=1/4", "Flaky checkout spec", "11m 03s"],
  ["ends", "python scripts/backfill_orders.py --from 2026-01-01", "Import orders from CSV", "38m"],
  ["comes_back", "stripe listen --forward-to localhost:4242", "Partial refunds", "Port 4242"],
  ["comes_back", "pnpm storybook", "Accessibility pass on the product page", "Port 6006"],
] as const;

/** A heavy day: 20 items. */
export const IMPACT_MANY: readonly RestartImpactItem[] = [
  ...IMPACT,
  ...BUSY_TURNS.map((label, index): RestartImpactItem => ({
    id: `turn-busy-${index}`,
    kind: "turn",
    effect: "continues",
    label,
    project: index % 2 === 0 ? "storefront" : "payments-api",
  })),
  ...BUSY_COMMANDS.map(([effect, label, owner, fact], index): RestartImpactItem => ({
    id: `term-busy-${index}`,
    kind: "terminal",
    effect,
    label,
    session: owner,
    project: index % 2 === 0 ? "storefront" : "payments-api",
    fact,
  })),
];

export const IMPACT_CHANGED: readonly RestartImpactItem[] = [
  {
    id: "term-migrate",
    kind: "terminal",
    effect: "ends",
    label: "pnpm db:migrate",
    session: REFUND.title,
    project: "payments-api",
    fact: "3s",
    added: true,
  },
  ...IMPACT,
];

export const IMPACT_DEVBOX: readonly RestartImpactItem[] = [
  {
    id: "turn-devbox",
    kind: "turn",
    effect: "continues",
    label: "Run the full e2e suite",
    project: "storefront",
  },
  {
    id: "term-devbox",
    kind: "terminal",
    effect: "ends",
    label: "npx playwright test",
    session: "Run the full e2e suite",
    project: "storefront",
    fact: "14m 20s",
  },
];

export const WAITS: readonly RestartWaitReason[] = [
  {
    id: COUPON.id,
    kind: "turn",
    label: COUPON.title,
    project: "storefront",
    detail: "Agent working",
  },
  {
    id: TRANSLATE.id,
    kind: "turn",
    label: TRANSLATE.title,
    project: "docs-site",
    detail: "Agent working",
  },
];

export const WAITS_TYPING: readonly RestartWaitReason[] = [
  {
    id: "term-psql",
    kind: "typing",
    label: "psql orders",
    project: "payments-api",
    detail: "You typed a moment ago",
  },
];

export const WAITS_MANY: readonly RestartWaitReason[] = [
  ...WAITS,
  {
    id: "sub-review",
    kind: "subagent",
    label: "Review the payment diff",
    project: "payments-api",
    detail: "Subagent working",
  },
  {
    id: "auto-triage",
    kind: "automation",
    label: "Morning issue triage",
    project: "storefront",
    detail: "Automation running",
  },
  ...BUSY_TURNS.map((label, index): RestartWaitReason => ({
    id: `wait-${index}`,
    kind: "turn",
    label,
    project: index % 2 === 0 ? "storefront" : "payments-api",
    detail: "Agent working",
  })),
];
