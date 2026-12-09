/**
 * Sentry error (`CHECKOUT-7Q`, 100 releases) and agent release readiness summary fixtures (map §5).
 *
 * Totals in `SENTRY_RELEASE_ROWS` are mathematically exact: all 100 rows sum to 1,284 events and
 * 312 affected users (F14). `RELEASE_SUMMARY_BLOCK` uses 1,417 tests passing (F24) and lists only
 * the 2 failing checkout suites (F18).
 */
import type { TableRowData, TranscriptBlock } from "./types";

/**
 * Exact 100-row event distribution (monotonically descending, sum = 1,284):
 * - Rows 0..7 (8 visible): 214, 186, 142, 108, 84, 62, 46, 34  (sum = 876)
 * - Rows 8..11:            24, 21, 18, 15                      (sum = 78)
 * - Rows 12..19:           12, 11, 10, 9, 8, 8, 7, 7           (sum = 72)
 * - Rows 20..99:           6×10, 5×12, 4×12, 3×12, 2×20, 1×14  (sum = 258)
 */
const SENTRY_EVENT_COUNTS: readonly number[] = [
  214,
  186,
  142,
  108,
  84,
  62,
  46,
  34,
  24,
  21,
  18,
  15,
  12,
  11,
  10,
  9,
  8,
  8,
  7,
  7,
  ...Array<number>(10).fill(6),
  ...Array<number>(12).fill(5),
  ...Array<number>(12).fill(4),
  ...Array<number>(12).fill(3),
  ...Array<number>(20).fill(2),
  ...Array<number>(14).fill(1),
];

/**
 * Exact 100-row affected user distribution (monotonically descending, sum = 312):
 * - Rows 0..7 (8 visible): 48, 41, 31, 24, 19, 14, 11, 8       (sum = 196)
 * - Rows 8..18:            6, 5, 4, 4, 3, 3, 2, 2, 2, 2, 2     (sum = 35)
 * - Rows 19..99:           1×81                                (sum = 81)
 */
const SENTRY_USER_COUNTS: readonly number[] = [
  48,
  41,
  31,
  24,
  19,
  14,
  11,
  8,
  6,
  5,
  4,
  4,
  3,
  3,
  2,
  2,
  2,
  2,
  2,
  ...Array<number>(81).fill(1),
];

function buildSentryReleaseRows(): readonly TableRowData[] {
  return SENTRY_EVENT_COUNTS.map((events, i) => {
    const buildNum = 1042 - i;
    const patch = Math.max(0, 4 - Math.floor(i / 25));
    const users = SENTRY_USER_COUNTS[i] ?? 1;
    const status =
      i < 2
        ? ({ text: "Failed", tone: "danger" } as const)
        : i < 6
          ? ({ text: "Degraded", tone: "warning" } as const)
          : ({ text: "Healthy", tone: "success" } as const);
    return {
      id: `rel-${buildNum}`,
      cells: {
        release: `compozy-web@0.9.${patch}+${buildNum}`,
        status,
        events: events.toLocaleString("en-US"),
        users: users.toLocaleString("en-US"),
      },
    };
  });
}

export const SENTRY_RELEASE_ROWS: readonly TableRowData[] = buildSentryReleaseRows();

/** Sentry `CHECKOUT-7Q` with 100 affected releases (8 shown + "92 more", map §5). */
export const SENTRY_ERROR_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Sentry",
  root: {
    type: "card",
    props: {
      icon: "sentry",
      title: "CHECKOUT-7Q",
      subtitle:
        "TimeoutError: waiting for selector [data-test=pay] · first seen 3d ago, last seen 4 min ago",
      badge: { label: "Unresolved", tone: "danger" },
    },
    children: [
      {
        type: "stack",
        props: { direction: "horizontal", gap: "md", columns: 2 },
        children: [
          {
            type: "stat",
            props: {
              label: "Events (24h)",
              icon: "activity",
              value: "1,284",
              delta: "+32%",
              tone: "danger",
            },
          },
          {
            type: "stat",
            props: {
              label: "Affected users",
              icon: "users",
              value: "312",
              delta: "+14%",
              tone: "warning",
            },
          },
        ],
      },
      {
        type: "table",
        props: {
          visibleRows: 8,
          columns: [
            { key: "release", label: "Release" },
            { key: "status", label: "Health" },
            { key: "events", label: "Events", align: "right" },
            { key: "users", label: "Users", align: "right" },
          ],
          rows: SENTRY_RELEASE_ROWS,
        },
      },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "investigate-sentry",
              title: "Send stack trace to session",
              kind: "prompt_session",
              content:
                "Investigate Sentry CHECKOUT-7Q (1,284 events, 312 users in the last 24h): TimeoutError waiting for selector [data-test=pay].",
              primary: true,
            },
            {
              id: "open-sentry",
              title: "Open in Sentry",
              kind: "url",
              url: "https://sentry.io/organizations/compozy/issues/CHECKOUT-7Q",
            },
            {
              id: "copy-sentry",
              title: "Copy issue ID",
              kind: "copy",
              content: "CHECKOUT-7Q",
            },
          ],
        },
      },
    ],
  },
};

/** Agent-authored release readiness summary (`openui` fence target, map §5). No extension footer. */
export const RELEASE_SUMMARY_BLOCK: TranscriptBlock = {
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
              icon: "check",
              value: "1,417",
              delta: "+12",
              tone: "success",
            },
          },
          {
            type: "stat",
            props: {
              label: "Coverage",
              icon: "shield",
              value: "81.4%",
              delta: "+0.6%",
              tone: "success",
            },
          },
          {
            type: "stat",
            props: {
              label: "Build time",
              icon: "clock",
              value: "3m 12s",
              delta: "−18% vs main",
              tone: "success",
            },
          },
        ],
      },
      {
        type: "progress",
        props: {
          value: 5 / 7,
          label: "Release checklist · 5 of 7 complete",
          tone: "info",
        },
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
              id: "open-milestone",
              title: "Open milestone",
              kind: "url",
              url: "https://linear.app/compozy/milestone/v094",
            },
            {
              id: "copy-summary",
              title: "Copy summary",
              kind: "copy",
              content:
                "Release v0.9.4: 1,417 tests passing (+12), 81.4% coverage (+0.6%), 3m 12s build (−18%), 5/7 checklist items complete, blocked by COMP-2481 and COMP-2479.",
            },
          ],
        },
      },
    ],
  },
};
