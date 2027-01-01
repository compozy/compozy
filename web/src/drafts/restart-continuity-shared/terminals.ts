/** Two terminals of one session: a test run that a restart cut, and a dev server that returns. */
import {
  AGENT_RUNNING_TERMINAL,
  DEV_SERVER_TERMINAL,
} from "@/systems/terminal/mocks/terminal-fixtures";
import type { TerminalInfo } from "@/systems/terminal";

import type { TerminalLine } from "./ended-terminal";

const STOPPED_AT = "2027-01-04T15:02:11Z";

const ENDED = {
  state: "exited",
  viewers: 1,
  foreground: undefined,
  exit: { cause: "signaled", code: null, signal: "TERM", at: STOPPED_AT },
} as const satisfies Partial<TerminalInfo>;

const AGENT: TerminalInfo = {
  ...AGENT_RUNNING_TERMINAL,
  cwd: "~/dev/storefront",
  created_at: "2027-01-04T14:57:59Z",
};

export const GO_TEST: TerminalInfo = {
  ...AGENT,
  id: "term-1b2c3d4e5f6a",
  title: "go test ./...",
  mode: "pty",
  ...ENDED,
};

export const GO_TEST_LIVE: TerminalInfo = {
  ...GO_TEST,
  state: "running",
  exit: null,
  foreground: { command: "go", started_at: "2027-01-04T15:03:02Z" },
};

export const BUN_DEV: TerminalInfo = {
  ...AGENT,
  id: "term-0a1b2c3d4e5f",
  title: "bun dev",
  foreground: { command: "bun", started_at: "2027-01-04T15:02:31Z" },
};

export const BUN_DEV_ENDED: TerminalInfo = { ...BUN_DEV, ...ENDED };

export const STRIPE_ENDED: TerminalInfo = {
  ...BUN_DEV_ENDED,
  id: "term-3c4d5e6f7a8b",
  title: "stripe listen",
  cwd: "~/dev/payments-api",
};

export const SHELL_ENDED: TerminalInfo = {
  ...DEV_SERVER_TERMINAL,
  id: "term-2b3c4d5e6f7a",
  title: "zsh",
  cwd: "~/dev/payments-api",
  ...ENDED,
};

const TEST_COMMAND: TerminalLine = { text: "~/dev/storefront $ go test ./...", tone: "prompt" };

export const COMMAND_ONLY: readonly TerminalLine[] = [TEST_COMMAND];

export const GO_TEST_LINES: readonly TerminalLine[] = [
  TEST_COMMAND,
  { text: "ok      storefront/internal/cart        4.218s", tone: "ok" },
  { text: "ok      storefront/internal/catalog     11.904s", tone: "ok" },
  { text: "ok      storefront/internal/checkout    38.112s", tone: "ok" },
  { text: "--- FAIL: TestShippingQuote/express (0.03s)", tone: "bad" },
  { text: "    quote_test.go:88: got 2490, want 2390" },
  { text: "FAIL", tone: "bad" },
  { text: "FAIL    storefront/internal/shipping    6.377s", tone: "bad" },
  { text: "ok      storefront/internal/search      52.640s", tone: "ok" },
];

const PACKAGES = ["tax", "users", "webhooks", "wishlist", "orders", "media", "mail", "jobs"];

export const GO_TEST_TAIL: readonly TerminalLine[] = [
  ...Array.from({ length: 22 }, (_, index): TerminalLine => {
    const name = `${PACKAGES[index % PACKAGES.length]}/v${(index % 3) + 1}`;
    return {
      text: `ok      storefront/internal/${name.padEnd(14)} ${(2.1 + index * 1.37).toFixed(3)}s`,
      tone: "ok",
    };
  }),
  ...GO_TEST_LINES.slice(4),
];

export const GO_TEST_AGAIN: readonly TerminalLine[] = [
  TEST_COMMAND,
  { text: "ok      storefront/internal/cart        (cached)", tone: "ok" },
  { text: "ok      storefront/internal/catalog     (cached)", tone: "ok" },
];

export const BUN_LINES: readonly TerminalLine[] = [
  { text: "~/dev/storefront $ bun dev", tone: "prompt" },
  { text: "$ vite --port 5173", tone: "muted" },
  { text: "  VITE v7.1.4  ready in 412 ms", tone: "ok" },
  { text: "  ➜  Local:   http://localhost:5173/" },
  { text: "14:59:07 [vite] hmr update /src/cart/summary.tsx", tone: "muted" },
];

export const BUN_AGAIN: readonly TerminalLine[] = [
  { text: "~/dev/storefront $ bun dev", tone: "prompt" },
  { text: "$ vite --port 5173", tone: "muted" },
  { text: "  VITE v7.1.4  ready in 388 ms", tone: "ok" },
  { text: "  ➜  Local:   http://localhost:5173/" },
];

export const BUN_SLOW: readonly TerminalLine[] = [
  { text: "~/dev/storefront $ bun dev", tone: "prompt" },
  { text: "$ vite --port 5173", tone: "muted" },
  { text: "Re-optimizing dependencies because lockfile has changed", tone: "muted" },
];

export const BUN_BROKEN: readonly TerminalLine[] = [
  { text: "~/dev/storefront $ bun dev", tone: "prompt" },
  { text: "$ vite --port 5173", tone: "muted" },
  {
    text: 'error when starting dev server: Cannot find module "@vitejs/plugin-react"',
    tone: "bad",
  },
  { text: 'error: script "dev" exited with code 1', tone: "bad" },
];

export const STRIPE_LINES: readonly TerminalLine[] = [
  {
    text: "~/dev/payments-api $ stripe listen --api-key ••••••• --forward-to localhost:4242",
    tone: "prompt",
  },
  { text: "> Ready! You are using Stripe API Version 2026-11-18" },
  { text: "2027-01-04 14:41:52   --> charge.refunded [evt_1Q8]", tone: "muted" },
  { text: "2027-01-04 14:41:52  <--  [200] POST http://localhost:4242 [evt_1Q8]", tone: "ok" },
];

export const SHELL_LINES: readonly TerminalLine[] = [
  { text: "~/dev/payments-api $ git status --short", tone: "prompt" },
  { text: " M internal/ledger/entries.go" },
  { text: "~/dev/payments-api $ psql orders -c 'select count(*) from refunds'", tone: "prompt" },
  { text: " count" },
  { text: "-------" },
  { text: "   318" },
  { text: "(1 row)" },
  { text: "~/dev/payments-api $", tone: "prompt" },
];
