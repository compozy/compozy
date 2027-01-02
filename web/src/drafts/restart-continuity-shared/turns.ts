/** The transcripts behind the restart screens, in the handoff transcript's turn shape. */
import type { HandoffTurn } from "../session-machine-handoff-shared/handoff-transcript";

const COUPON_ASK =
  "A 15% coupon on R$ 33.90 charges one cent too much. Find the rounding error and fix it.";

export const COUPON_TURNS: readonly HandoffTurn[] = [
  { id: "ask", role: "user", text: COUPON_ASK },
  {
    id: "found",
    role: "agent",
    worked: "Worked for 2m 06s",
    tools: [
      {
        id: "read",
        kind: "read",
        verb: "Read",
        object: "internal/cart/discount.go",
        status: "success",
      },
      {
        id: "edit",
        kind: "edit",
        verb: "Edited",
        object: "internal/cart/discount.go",
        status: "success",
        additions: 9,
        deletions: 4,
      },
    ],
    text: "The discount rounds each line before the sum. It now rounds once, on the cart total.",
  },
  {
    id: "suite",
    role: "user",
    text: "Run the whole test suite and keep the storefront open on 5173.",
  },
];

/** The turn that the restart cut. */
export const COUPON_CUT: readonly HandoffTurn[] = [
  ...COUPON_TURNS,
  {
    id: "cut",
    role: "agent",
    tools: [
      { id: "dev", kind: "run", verb: "Started", object: "bun dev", status: "success" },
      { id: "test", kind: "run", verb: "Started", object: "go test ./...", status: "success" },
    ],
    text: "The storefront runs on port 5173. The suite takes about 6 minutes. I report the failures when it ends.",
  },
];

export const REFUND_TURNS: readonly HandoffTurn[] = [
  {
    id: "ask",
    role: "user",
    text: "Add partial refunds to the payments API. Keep the ledger entries balanced.",
  },
  {
    id: "plan",
    role: "agent",
    worked: "Worked for 3m 41s",
    tools: [
      {
        id: "read",
        kind: "read",
        verb: "Read",
        object: "internal/ledger/entries.go",
        status: "success",
      },
    ],
    text: "The ledger stores the order currency and the payout currency. A partial refund can use either one, so I need your decision before I write the entries.",
  },
];

export const WEBHOOK_TURNS: readonly HandoffTurn[] = [
  {
    id: "ask",
    role: "user",
    text: "Failed webhooks stop after one attempt. Retry them with a growing delay.",
  },
  {
    id: "done",
    role: "agent",
    worked: "Worked for 7m 12s",
    tools: [
      {
        id: "edit",
        kind: "edit",
        verb: "Edited",
        object: "internal/webhooks/deliver.go",
        status: "success",
        additions: 64,
        deletions: 11,
      },
      {
        id: "test",
        kind: "run",
        verb: "Ran",
        object: "go test ./internal/webhooks",
        status: "success",
      },
    ],
    text: "Failed deliveries retry after 1, 5 and 30 minutes. After the third failure the delivery shows as failed, with its last response. The tests pass.",
  },
];

export const RELEASE_TURNS: readonly HandoffTurn[] = [
  { id: "ask", role: "user", text: "Write the notes for release 2.8 and watch pull request #412." },
  {
    id: "done",
    role: "agent",
    worked: "Worked for 1m 52s",
    text: "The notes are in docs/releases/2.8.md. I watch pull request #412 and add its change when it merges.",
  },
];

export const SEARCH_TURNS: readonly HandoffTurn[] = [
  {
    id: "ask",
    role: "user",
    text: "Let support find an order by its number, also without the dash.",
  },
  {
    id: "cut",
    role: "agent",
    tools: [
      {
        id: "read",
        kind: "read",
        verb: "Read",
        object: "internal/search/query.go",
        status: "success",
      },
      {
        id: "edit",
        kind: "edit",
        verb: "Edited",
        object: "internal/search/query.go",
        status: "success",
        additions: 31,
        deletions: 6,
      },
    ],
    text: "The query now accepts both forms. Next I add the index, so the search stays fast.",
  },
];

export const BILLING_TURNS: readonly HandoffTurn[] = [
  { id: "ask", role: "user", text: "Rename the billing module to invoicing in all imports." },
  {
    id: "cut",
    role: "agent",
    tools: [
      { id: "read", kind: "read", verb: "Read", object: "billing/module.go", status: "success" },
    ],
    text: "42 files import the module. I start with the package itself, then the imports.",
  },
];

/** What the agent says when it picks the turn up again. */
export const COUPON_RESUMED =
  "The restart ended the test suite, so I run it again. The storefront is back on port 5173.";
export const REFUND_RESUMED =
  "I use BRL for the refund. The ledger entries get the order currency, and the payout keeps its own.";
