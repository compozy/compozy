/**
 * Developer & finance data-answer fixtures for Screen 05 (`github-open-tasks`, `prs-last-month`,
 * `finance-sheet`, `budget-vs-actual`). Every total, delta, and date is internally consistent
 * with today = Wednesday, 2026-12-09.
 */
import type { ComponentProvenance, TranscriptBlock } from "../transcript-components-shared/types";

export const GITHUB_ISSUES_PROVENANCE: ComponentProvenance = {
  extensionId: "github",
  extensionTitle: "GitHub",
  extensionVersion: "0.7.1",
  status: "active",
  componentId: "ext.github.open_tasks",
  description: "Search assigned GitHub issues, pull requests, and repository backlogs.",
  sourceUrl: "https://github.com/issues/assigned",
  sourceLabel: "GitHub",
};

export const SHEETS_PROVENANCE: ComponentProvenance = {
  extensionId: "sheets",
  extensionTitle: "Google Sheets",
  extensionVersion: "0.5.0",
  status: "active",
  componentId: "ext.sheets.range_summary",
  description: "Read financial models and tabular ranges from connected Google Sheets.",
  sourceUrl: "https://docs.google.com/spreadsheets/d/q3-pnl-2026",
  sourceLabel: "Google Sheets",
};

export const AWS_COST_PROVENANCE: ComponentProvenance = {
  extensionId: "aws",
  extensionTitle: "AWS Cost Explorer",
  extensionVersion: "0.4.0",
  status: "active",
  componentId: "ext.aws.budget_status",
  description: "Track monthly cloud budgets, service breakdowns, and weekly run-rate alerts.",
  sourceUrl: "https://console.aws.amazon.com/cost-management",
  sourceLabel: "AWS Console",
};

/** State 1 (`github-open-tasks`): 47 open (−6 vs 53 last week), 19+14+9+5 = 47, 5 oldest. */
export const GITHUB_OPEN_TASKS_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From GitHub",
  root: {
    type: "card",
    props: {
      icon: "github",
      title: "Open GitHub issues",
      subtitle: "Assigned to @sofia-mendes · across 4 repositories · as of Dec 9, 2026",
      badge: { label: "3 overdue", tone: "warning" },
    },
    children: [
      {
        type: "stat",
        props: {
          label: "Open issues",
          icon: "issue",
          value: 47,
          previous: 53,
          goodWhen: "down",
          delta: "−6 vs last week",
          size: "hero",
          spark: [56, 54, 53, 52, 50, 49, 47],
          sparkLabels: ["Dec 3", "Dec 4", "Dec 5", "Dec 6", "Dec 7", "Dec 8", "Dec 9"],
        },
      },
      {
        type: "breakdown",
        props: {
          variant: "bar",
          totalLabel: "Open issues by repository",
          items: [
            { id: "billing", label: "acme/billing-api", value: 19 },
            { id: "web", label: "acme/web-studio", value: 14 },
            { id: "sdk", label: "acme/sdk-ts", value: 9 },
            { id: "infra", label: "acme/infra-terraform", value: 5 },
          ],
        },
      },
      {
        type: "list",
        props: {
          items: [
            {
              id: "gh-1104",
              title: "Tax invoice PDF clips long Portuguese VAT IDs",
              subtitle: "acme/billing-api · #1104",
              lead: { kind: "icon", icon: "bug", tone: "warning" },
              trailing: { text: "41d", badge: { label: "Overdue", tone: "warning" } },
              href: "https://github.com/acme/billing-api/issues/1104",
            },
            {
              id: "gh-889",
              title: "Table column resize resets after clearing filters",
              subtitle: "acme/web-studio · #889",
              lead: { kind: "icon", icon: "issue", tone: "warning" },
              trailing: { text: "34d", badge: { label: "Overdue", tone: "warning" } },
              href: "https://github.com/acme/web-studio/issues/889",
            },
            {
              id: "gh-412",
              title: "Retry-After header ignored on 429 batch writes",
              subtitle: "acme/sdk-ts · #412",
              lead: { kind: "icon", icon: "bug", tone: "warning" },
              trailing: { text: "29d", badge: { label: "Overdue", tone: "warning" } },
              href: "https://github.com/acme/sdk-ts/issues/412",
            },
            {
              id: "gh-1131",
              title: "Idempotency key TTL expires during manual review",
              subtitle: "acme/billing-api · #1131",
              lead: { kind: "icon", icon: "issue", tone: "neutral" },
              trailing: { text: "19d", tone: "muted" },
              href: "https://github.com/acme/billing-api/issues/1131",
            },
            {
              id: "gh-208",
              title: "Staging NAT gateway lacks egress alert rule",
              subtitle: "acme/infra-terraform · #208",
              lead: { kind: "icon", icon: "shield", tone: "neutral" },
              trailing: { text: "14d", tone: "muted" },
              href: "https://github.com/acme/infra-terraform/issues/208",
            },
          ],
        },
      },
    ],
  },
};

const NOV_LABELS = Array.from({ length: 30 }, (_, i) => `Nov ${i + 1}`);
/** Sums cleanly to 38 PRs across November 2026. */
const NOV_PR_DAILY: readonly number[] = [
  0, 2, 1, 3, 2, 1, 0, 0, 2, 1, 2, 3, 1, 0, 0, 2, 1, 2, 1, 2, 0, 0, 2, 1, 3, 2, 1, 0, 1, 2,
];

/** State 2 (`prs-last-month`): agent `openui` fence (no extension footer). */
export const PRS_LAST_MONTH_BLOCK: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "git-pr",
      title: "November 2026 pull requests",
      subtitle: "Nov 1 – Nov 30, 2026 · author @marcus-okafor · merged and open PRs",
      badge: { label: "35 merged", tone: "success" },
    },
    children: [
      {
        type: "stack",
        props: { direction: "horizontal", gap: "md", columns: 3 },
        children: [
          {
            type: "stat",
            props: {
              label: "PRs opened",
              icon: "git-pr",
              value: 38,
              previous: 32,
              goodWhen: "up",
              deltaLabel: "vs Oct",
            },
          },
          {
            type: "stat",
            props: {
              label: "Lines changed",
              icon: "terminal",
              value: "+4,120 / −1,236",
              delta: "+2,884 net",
              tone: "neutral",
            },
          },
          {
            type: "stat",
            props: {
              label: "Median review",
              icon: "clock",
              value: 18000,
              previous: 24000,
              format: "duration",
              goodWhen: "down",
              deltaLabel: "vs Oct",
            },
          },
        ],
      },
      {
        type: "chart",
        props: {
          kind: "area",
          labels: NOV_LABELS,
          series: [{ label: "PRs opened", values: NOV_PR_DAILY }],
          format: "number",
          height: 140,
          caption: "Daily pull requests opened (Nov 1 – Nov 30)",
        },
      },
      {
        type: "list",
        props: {
          items: [
            {
              id: "pr-1492",
              title: "Streaming CSV exporter for ledger queries",
              subtitle: "acme/billing-api · #1492 · merged Nov 25",
              lead: { kind: "rank", rank: 1 },
              trailing: { text: "+1,040 / −218", subtext: "14 files" },
              href: "https://github.com/acme/billing-api/pull/1492",
            },
            {
              id: "pr-1461",
              title: "Connection pool drain on graceful shutdown",
              subtitle: "acme/billing-api · #1461 · merged Nov 12",
              lead: { kind: "rank", rank: 2 },
              trailing: { text: "+684 / −312", subtext: "9 files" },
              href: "https://github.com/acme/billing-api/pull/1461",
            },
            {
              id: "pr-1438",
              title: "Keyboard matrix navigation for plan table",
              subtitle: "acme/web-studio · #1438 · merged Nov 4",
              lead: { kind: "rank", rank: 3 },
              trailing: { text: "+512 / −164", subtext: "11 files" },
              href: "https://github.com/acme/web-studio/pull/1438",
            },
          ],
        },
      },
    ],
  },
};

/** State 3 (`finance-sheet`): Q3 P&L table (with totals + TSV copy) + stacked expense breakdown. */
export const FINANCE_SHEET_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Google Sheets",
  root: {
    type: "card",
    props: {
      icon: "sheets",
      title: "Q3 2026 P&L summary",
      subtitle: "Jul – Sep 2026 · USD · Finance 2026 / P&L tab · unaudited",
      badge: { label: "On target", tone: "success" },
    },
    children: [
      {
        type: "table",
        props: {
          copyable: true,
          highlight: "sep",
          columns: [
            { key: "month", label: "Month" },
            {
              key: "revenue",
              label: "Revenue",
              kind: "number",
              format: "currency:USD",
              align: "right",
            },
            {
              key: "expenses",
              label: "Expenses",
              kind: "number",
              format: "currency:USD",
              align: "right",
            },
            { key: "net", label: "Net", kind: "number", format: "currency:USD", align: "right" },
            {
              key: "margin",
              label: "Margin",
              kind: "delta",
              format: "percent",
              goodWhen: "up",
              align: "right",
            },
          ],
          rows: [
            {
              id: "jul",
              cells: { month: "July", revenue: 412000, expenses: 318000, net: 94000, margin: 22.8 },
            },
            {
              id: "aug",
              cells: {
                month: "August",
                revenue: 448000,
                expenses: 331000,
                net: 117000,
                margin: 26.1,
              },
            },
            {
              id: "sep",
              cells: {
                month: "September",
                revenue: 495000,
                expenses: 346000,
                net: 149000,
                margin: 30.1,
              },
            },
          ],
          totals: {
            month: "Q3 Total",
            revenue: 1355000,
            expenses: 995000,
            net: 360000,
            margin: 26.6,
          },
        },
      },
      {
        type: "chart",
        props: {
          kind: "stacked",
          labels: ["Jul", "Aug", "Sep"],
          tooltipLabels: ["July 2026", "August 2026", "September 2026"],
          format: "currency:USD",
          height: 148,
          caption: "Monthly operating expenses by category — click a legend chip to isolate",
          series: [
            { label: "Payroll", values: [196000, 202000, 208000] },
            { label: "Infrastructure", values: [54000, 58000, 62000] },
            { label: "Marketing", values: [42000, 45000, 49000] },
            { label: "Operations", values: [26000, 26000, 27000] },
          ],
        },
      },
    ],
  },
};

/** State 4 (`budget-vs-actual`): segmented meter (88% ≥ 80% warnAt) + weekly bar chart with $4.5k cap. */
export const BUDGET_VS_ACTUAL_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From AWS Cost Explorer",
  root: {
    type: "card",
    props: {
      icon: "aws",
      title: "December cloud spend vs budget",
      subtitle: "Dec 1 – Dec 9, 2026 · USD · production and staging accounts",
      badge: { label: "Above weekly pace", tone: "warning" },
    },
    children: [
      {
        type: "progress",
        props: {
          value: null,
          label: "Monthly cloud budget (month-to-date)",
          total: 18000,
          format: "currency:USD",
          warnAt: 80,
          caption: "Resets Jan 1, 2027 · $2,160 remaining before monthly cap",
          segments: [
            { label: "Compute (EKS)", value: 7840 },
            { label: "Managed DB", value: 4320 },
            { label: "Storage & CDN", value: 2160 },
            { label: "AI inference", value: 1520, tone: "warning" },
          ],
        },
      },
      {
        type: "chart",
        props: {
          kind: "bar",
          labels: ["Nov 2", "Nov 9", "Nov 16", "Nov 23", "Nov 30", "Dec 7"],
          tooltipLabels: [
            "Week of Nov 2",
            "Week of Nov 9",
            "Week of Nov 16",
            "Week of Nov 23",
            "Week of Nov 30",
            "Week of Dec 7",
          ],
          series: [{ label: "Weekly spend", values: [3820, 4110, 4290, 4460, 5180, 4890] }],
          format: "currency:USD",
          limit: { value: 4500, label: "Weekly cap · $4.5k" },
          height: 148,
          caption: "Weekly AWS spend over the last 6 weeks (portion above $4.5k highlighted)",
        },
      },
    ],
  },
};
