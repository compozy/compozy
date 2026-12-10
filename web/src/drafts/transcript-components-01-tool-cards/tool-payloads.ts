/**
 * Raw tool call payloads backing the expandable `ToolCallRow` rows in Screen 01 (`tool-cards`).
 * Expanding any tool row reveals its real generic Input/Output payload behind the card.
 */
import type { ToolUseResult } from "@/systems/session/types";

export const LINEAR_GET_ISSUE_INPUT = {
  id: "COMP-2481",
};

export const LINEAR_GET_ISSUE_RESULT: ToolUseResult = {
  content: JSON.stringify(
    {
      id: "COMP-2481",
      title: "Checkout test times out on slow runners",
      team: "Engineering",
      project: "Checkout",
      status: "In Progress",
      priority: "High",
      assignee: "Elena Vasquez",
      cycle: "Cycle 42",
      labels: ["flaky-test", "ci", "checkout"],
      url: "https://linear.app/compozy/issue/COMP-2481",
    },
    null,
    2
  ),
};

export const GITHUB_GET_RUN_INPUT = {
  repo: "compozy/compozy",
  run_id: 4821,
};

export const GITHUB_GET_RUN_RESULT: ToolUseResult = {
  content: JSON.stringify(
    {
      run_id: 4821,
      branch: "fix/checkout-flake",
      pr: 948,
      commit: "9c4e1a2",
      duration_seconds: 402,
      passed: 4,
      total: 6,
      flaky_retries: 3,
      failed_jobs: ["e2e-chromium", "e2e-webkit"],
    },
    null,
    2
  ),
};

export const SENTRY_GET_ISSUE_INPUT = {
  issue_id: "CHECKOUT-7Q",
};

export const SENTRY_GET_ISSUE_RESULT: ToolUseResult = {
  content: JSON.stringify(
    {
      id: "CHECKOUT-7Q",
      title: "TimeoutError: waiting for selector [data-test=pay]",
      events_24h: 1284,
      users: 312,
      first_seen: "3d ago",
    },
    null,
    2
  ),
};

export const READ_CHECKOUT_SPEC_INPUT = {
  file_path: "web/e2e/checkout/payment-submit.spec.ts",
  offset: 64,
  limit: 40,
};

export const READ_CHECKOUT_SPEC_RESULT: ToolUseResult = {
  content: [
    "78:   await page.getByRole('button', { name: 'Continue to payment' }).click();",
    "79:   // Implicit 15 s locator timeout fires on slow 2-vCPU CI runners",
    "80:   await page.locator('[data-test=pay]').waitFor({ state: 'visible' });",
    "81:   await page.locator('[data-test=pay]').click();",
  ].join("\n"),
};

export const GREP_PAY_SELECTOR_INPUT = {
  pattern: "data-test=pay",
  path: "web/e2e",
};

export const GREP_PAY_SELECTOR_RESULT: ToolUseResult = {
  content: [
    "web/e2e/checkout/payment-submit.spec.ts:80",
    "web/e2e/checkout/payment-submit.spec.ts:81",
    "web/e2e/checkout/retry-backoff.spec.ts:52",
  ].join("\n"),
};
