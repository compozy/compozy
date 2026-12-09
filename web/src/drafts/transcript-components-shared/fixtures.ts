/**
 * Realistic, cross-screen-consistent `TranscriptBlock v1` fixtures (visualization-map §5).
 *
 * Every card fixture is a pure `TranscriptBlock v1` JSON tree built strictly from the 11 built-in
 * node types. Numbers agree across screens and carry thousand separators.
 */
import {
  COMPUTERS_PRO,
  type ComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import type { SessionPullRequestFacts } from "@/systems/session/lib/session-pull-request";

import assigneeDanielImg from "./assets/assignee-daniel.jpg";
import assigneeElenaImg from "./assets/assignee-elena.jpg";
import type { ComponentProvenance, TranscriptBlock } from "./types";

/** Linked computer fixture (`devbox` connected over SSH) for Screen 01 state 7. */
export const DEVBOX_COMPUTER: ComputerFixture = COMPUTERS_PRO[2]!;

export {
  CI_FAILURE_SUMMARY_ONE_FAILED_TEXT,
  CI_FAILURE_SUMMARY_TEXT,
  CI_RUN_TIMELINE,
  GITHUB_CI_RUN_BLOCK,
  GITHUB_CI_RUN_MIDFLIGHT_BLOCK,
  GITHUB_CI_RUN_ONE_FAILED_BLOCK,
  GITHUB_CI_RUN_RERUN_QUEUED_BLOCK,
  type CiTimelineFrame,
  type CiTimelineStage,
} from "./fixtures-ci-sentry";
export {
  RELEASE_SUMMARY_BLOCK,
  SENTRY_ERROR_BLOCK,
  SENTRY_RELEASE_ROWS,
} from "./fixtures-sentry-release";

/** Bundled local teammate portrait for COMP-2481 assignee Elena Vasquez (deterministic offline). */
export const ELENA_AVATAR_URL = assigneeElenaImg;
/** Bundled local teammate portrait for COMP-2479 assignee Daniel Park (deterministic offline). */
export const DANIEL_AVATAR_URL = assigneeDanielImg;

export const CHECKOUT_SESSION_PR_FACTS: SessionPullRequestFacts = {
  branch: "fix/checkout-flake",
  pull_request: {
    provider: "github",
    number: 948,
    url: "https://github.com/compozy/compozy/pull/948",
    state: "open",
    draft: false,
    head_sha: "9c4e1a2f80",
    checks: {
      state: "failing",
      passed: 4,
      failed: 2,
      pending: 0,
      failed_names: ["e2e-chromium", "e2e-webkit"],
    },
    review_decision: "review_required",
    mergeable: "mergeable",
    ready_to_merge: false,
  },
  pull_request_lookup: {
    state: "ok",
    cause: "",
    observed_at: "2026-12-09T14:28:00Z",
    stale: false,
  },
};

export const LINEAR_PROVENANCE: ComponentProvenance = {
  extensionId: "linear",
  extensionTitle: "Linear",
  extensionVersion: "0.4.2",
  status: "active",
  componentId: "ext.linear.issue_card",
  description: "Read and update Linear issues, cycles, and assignees directly in CompozyOS.",
  sourceUrl: "https://linear.app/compozy/issue/COMP-2481",
  sourceLabel: "Linear",
};

export const GITHUB_PROVENANCE: ComponentProvenance = {
  extensionId: "github",
  extensionTitle: "GitHub Actions",
  extensionVersion: "0.7.1",
  status: "active",
  componentId: "ext.github.ci_run",
  description: "Track workflow runs, job statuses, and flaky test retries on linked pull requests.",
  sourceUrl: "https://github.com/compozy/compozy/actions/runs/4821",
  sourceLabel: "GitHub",
};

export const SENTRY_PROVENANCE: ComponentProvenance = {
  extensionId: "sentry",
  extensionTitle: "Sentry",
  extensionVersion: "0.3.0",
  status: "active",
  componentId: "ext.sentry.issue_card",
  description: "Inspect production exceptions, affected releases, and user impact counts.",
  sourceUrl: "https://sentry.io/organizations/compozy/issues/CHECKOUT-7Q",
  sourceLabel: "Sentry",
};

/** Linear `COMP-2481` — normal populated issue card (map §5). */
export const LINEAR_ISSUE_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Linear",
  root: {
    type: "card",
    props: {
      icon: "linear",
      title: "COMP-2481 · Checkout test times out on slow runners",
      subtitle: "Engineering · Checkout",
      badge: { label: "In Progress", tone: "warning" },
    },
    children: [
      {
        type: "metadata",
        props: {
          items: [
            {
              label: "Assignee",
              value: "Elena Vasquez",
              image: { url: ELENA_AVATAR_URL, alt: "Elena Vasquez" },
            },
            { label: "Priority", value: "High", tone: "warning", icon: "alert" },
            { label: "Cycle", value: "Cycle 42", icon: "clock" },
          ],
        },
      },
      {
        type: "stack",
        props: { direction: "horizontal", gap: "sm" },
        children: [
          { type: "badge", props: { label: "flaky-test", tone: "neutral" } },
          { type: "badge", props: { label: "ci", tone: "neutral" } },
          { type: "badge", props: { label: "checkout", tone: "neutral" } },
        ],
      },
      {
        type: "markdown",
        props: {
          content: [
            "Playwright checkout suites fail intermittently on GitHub-hosted Linux runners when `POST /api/payments/intent` takes longer than the default 15 s locator timeout for `[data-test=pay]`.",
            "Reproduces under 4-shard parallel runs (`e2e-chromium` and `e2e-webkit`); local runs pass consistently because the Stripe stub responds in under 80 ms.",
          ].join("\n\n"),
        },
      },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "assign",
              title: "Assign to me",
              kind: "tool",
              tool: "assign_issue",
              input: { id: "COMP-2481" },
              primary: true,
            },
            {
              id: "open",
              title: "Open in Linear",
              kind: "url",
              url: "https://linear.app/compozy/issue/COMP-2481",
            },
            {
              id: "copy-link",
              title: "Copy link",
              kind: "copy",
              content: "https://linear.app/compozy/issue/COMP-2481",
            },
          ],
        },
      },
    ],
  },
};

/** Second compact Linear issue used in the agent release readiness summary. */
export const LINEAR_SECONDARY_ISSUE_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Linear",
  root: {
    type: "card",
    props: {
      icon: "linear",
      title: "COMP-2479 · Retry backoff skips jitter on 429 webhook responses",
      subtitle: "Engineering · Billing",
      badge: { label: "In Review", tone: "info" },
    },
    children: [
      {
        type: "metadata",
        props: {
          items: [
            {
              label: "Assignee",
              value: "Daniel Park",
              image: { url: DANIEL_AVATAR_URL, alt: "Daniel Park" },
            },
            { label: "Priority", value: "Medium", icon: "layers" },
            { label: "Cycle", value: "Cycle 42", icon: "clock" },
          ],
        },
      },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "open-2479",
              title: "Open in Linear",
              kind: "url",
              url: "https://linear.app/compozy/issue/COMP-2479",
            },
          ],
        },
      },
    ],
  },
};

/** Linear `COMP-2481` stress fixture for Screen 01 state 8 (`long-content`, map §2). */
export const LINEAR_ISSUE_LONG_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Linear",
  root: {
    type: "card",
    props: {
      icon: "linear",
      title:
        "COMP-2481 · Checkout payment confirmation intermittently times out on slow Linux CI runners under parallel Playwright shards",
      subtitle: "Engineering · Checkout · Blocking release v0.9.4",
      badge: { label: "In Progress", tone: "warning" },
    },
    children: [
      {
        type: "metadata",
        props: {
          items: [
            {
              label: "Assignee",
              value: "Elena Vasquez",
              image: { url: ELENA_AVATAR_URL, alt: "Elena Vasquez" },
            },
            { label: "Priority", value: "High — release blocker", tone: "warning", icon: "alert" },
            { label: "Cycle", value: "Cycle 42 (Dec 2 – Dec 15)", icon: "clock" },
            { label: "Branch", value: "fix/checkout-flake", icon: "git-branch" },
            {
              label: "Latest CI run",
              value: "#4821 · 4 of 6 jobs passed (2 failed)",
              icon: "workflow",
            },
            {
              label: "Linked error",
              value: "Sentry CHECKOUT-7Q · 1,284 events in 24 h",
              icon: "sentry",
            },
          ],
        },
      },
      {
        type: "stack",
        props: { direction: "horizontal", gap: "sm" },
        children: [
          { type: "badge", props: { label: "flaky-test", tone: "neutral" } },
          { type: "badge", props: { label: "ci", tone: "neutral" } },
          { type: "badge", props: { label: "checkout", tone: "neutral" } },
          { type: "badge", props: { label: "playwright", tone: "neutral" } },
          { type: "badge", props: { label: "e2e-chromium", tone: "neutral" } },
          { type: "badge", props: { label: "e2e-webkit", tone: "neutral" } },
          { type: "badge", props: { label: "payments", tone: "neutral" } },
          { type: "badge", props: { label: "runner-perf", tone: "neutral" } },
          { type: "badge", props: { label: "release-blocker", tone: "warning" } },
        ],
      },
      {
        type: "markdown",
        props: {
          truncated: true,
          content: [
            "### Observed failure",
            "On 2-vCPU GitHub Actions runners, `checkout/payment-submit.spec.ts` clicks **Continue to payment** and immediately awaits `[data-test=pay]`. When four Playwright shards contend for the local SQLite lock during fixture seeding, `POST /api/payments/intent` stalls for 16–22 s and the button never mounts before the 15 s locator deadline.",
            "### Trace excerpt",
            "```text\nTimeoutError: locator.waitFor: Timeout 15000ms exceeded.\n  waiting for locator('[data-test=pay]') to be visible\n  at web/e2e/checkout/payment-submit.spec.ts:84:18\n```",
            "### Proposed fix",
            "- Wait for the `POST /api/payments/intent` response before asserting `[data-test=pay]` visibility instead of relying on an implicit timeout.",
            "- Move checkout fixture seeding into a per-worker SQLite database so parallel Playwright shards never contend on one journal file.",
            "- Add structured timing annotations to `e2e-chromium` and `e2e-webkit` reports so slow intent responses surface before timing out.",
          ].join("\n\n"),
        },
      },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "assign-long",
              title: "Assign to me",
              kind: "tool",
              tool: "assign_issue",
              input: { id: "COMP-2481" },
              primary: true,
            },
            {
              id: "open-long",
              title: "Open in Linear",
              kind: "url",
              url: "https://linear.app/compozy/issue/COMP-2481",
            },
            {
              id: "copy-long",
              title: "Copy link",
              kind: "copy",
              content: "https://linear.app/compozy/issue/COMP-2481",
            },
            {
              id: "ask-fix-long",
              title: "Ask agent to reproduce",
              kind: "prompt_session",
              content: "Reproduce COMP-2481 locally with 4 Playwright workers and share the trace.",
            },
            {
              id: "close-long",
              title: "Archive issue",
              kind: "tool",
              tool: "archive_issue",
              input: { id: "COMP-2481" },
              destructive: true,
            },
          ],
        },
      },
    ],
  },
};
