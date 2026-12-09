/**
 * Story fixtures for `ComponentBlock`: one `TranscriptBlock v1` per node family, shaped exactly
 * like the transcript-components `_dx.md` node reference.
 */
import type { TranscriptBlock } from "../component-block/types";

const DAYS = [
  "Jun 1",
  "Jun 2",
  "Jun 3",
  "Jun 4",
  "Jun 5",
  "Jun 6",
  "Jun 7",
  "Jun 8",
  "Jun 9",
  "Jun 10",
  "Jun 11",
  "Jun 12",
  "Jun 13",
  "Jun 14",
];

export const LINEAR_ISSUE: TranscriptBlock = {
  block: "v1",
  footer: "From Linear",
  root: {
    type: "card",
    props: {
      title: "ENG-142 Fix the login redirect loop",
      subtitle: "Web · Cycle 24",
      icon: "linear",
      badge: { label: "In progress", tone: "info" },
    },
    children: [
      {
        type: "metadata",
        props: {
          items: [
            { label: "Assignee", value: "Ana Souza" },
            { label: "Priority", value: "High", icon: "alert" },
            { label: "Due", value: "Jun 14", icon: "clock" },
          ],
        },
      },
      {
        type: "table",
        props: {
          columns: [
            { key: "check", label: "Check" },
            { key: "state", label: "State", kind: "badge" },
            { key: "time", label: "Duration", kind: "number", format: "duration", align: "end" },
          ],
          rows: [
            {
              cells: { check: "Unit tests", state: { text: "Passed", tone: "success" }, time: 74 },
            },
            { cells: { check: "Lint", state: { text: "Passed", tone: "success" }, time: 31 } },
            { cells: { check: "E2E", state: { text: "Failed", tone: "danger" }, time: 412 } },
          ],
        },
      },
      { type: "progress", props: { value: 0.5, label: "Sub-issues done" } },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "open",
              title: "Open in Linear",
              kind: "url",
              url: "https://linear.app/acme/issue/ENG-142",
              primary: true,
            },
            {
              id: "copy",
              title: "Copy link",
              kind: "copy",
              content: "https://linear.app/acme/issue/ENG-142",
            },
            {
              id: "assign",
              title: "Assign to me",
              kind: "tool",
              tool: "linear__assign",
              input: { issue: "ENG-142" },
            },
            {
              id: "ask",
              title: "Ask the agent to fix it",
              kind: "prompt_session",
              content: "Fix ENG-142 and open a PR.",
            },
          ],
        },
      },
    ],
  },
};

export const STATS: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Revenue this week", subtitle: "Stripe · USD", icon: "coins" },
    children: [
      {
        type: "stat",
        props: {
          label: "Net revenue",
          value: 48210,
          format: "currency:USD",
          previous: 41870,
          size: "hero",
          spark: [31, 34, 33, 38, 41, 40, 44, 48],
          caption: "vs. last week",
        },
      },
      {
        type: "stack",
        props: { direction: "horizontal", gap: "md", columns: 3 },
        children: [
          {
            type: "stat",
            props: { label: "Orders", value: 1284, format: "compact", previous: 1190 },
          },
          {
            type: "stat",
            props: {
              label: "Refund rate",
              value: 1.8,
              format: "percent",
              previous: 2.4,
              goodWhen: "down",
            },
          },
          {
            type: "stat",
            props: { label: "Open bugs", value: 47, previous: 53, goodWhen: "down" },
          },
        ],
      },
    ],
  },
};

export const TABLE: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Campaign spend", icon: "megaphone" },
    children: [
      {
        type: "table",
        props: {
          columns: [
            { key: "campaign", label: "Campaign" },
            { key: "owner", label: "Owner", kind: "person" },
            { key: "spend", label: "Spend", kind: "number", format: "currency:USD", align: "end" },
            { key: "change", label: "Change", kind: "delta", format: "percent", align: "end" },
            { key: "share", label: "Share", kind: "bar" },
            { key: "trend", label: "Trend", kind: "sparkline" },
            { key: "link", label: "Report", kind: "link" },
          ],
          rows: [
            {
              cells: {
                campaign: "Spring launch",
                owner: { text: "Ana Souza" },
                spend: 12400,
                change: 8.2,
                share: 0.42,
                trend: [3, 4, 6, 5, 7, 9],
                link: { text: "Open", url: "https://ads.example.com/r/1" },
              },
            },
            {
              cells: {
                campaign: "Retargeting",
                owner: { text: "Leo Park" },
                spend: 8100,
                change: -3.1,
                share: 0.27,
                trend: [6, 6, 5, 5, 4, 4],
                link: { text: "Open", url: "https://ads.example.com/r/2" },
              },
            },
            {
              cells: {
                campaign: "Brand search",
                owner: { text: "Mia Chen" },
                spend: 5300,
                change: 1.4,
                share: 0.18,
                trend: [2, 2, 3, 3, 3, 4],
                link: { text: "Open", url: "https://ads.example.com/r/3" },
              },
            },
          ],
          totals: { cells: { campaign: "Total", spend: 25800, share: 0.87 } },
          highlight: 0,
          overflow: 9,
        },
      },
    ],
  },
};

export const PROGRESS: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Quotas", icon: "activity" },
    children: [
      { type: "progress", props: { value: 0.62, label: "Build minutes" } },
      { type: "progress", props: { value: 0.86, label: "API calls", warnAt: 0.8 } },
      { type: "progress", props: { value: 1, label: "Seats", warnAt: 0.8 } },
      { type: "progress", props: { value: null, label: "Re-indexing" } },
      {
        type: "progress",
        props: {
          value: 0.74,
          label: "Storage",
          segments: [
            { label: "Media", value: 0.41 },
            { label: "Backups", value: 0.22 },
            { label: "Logs", value: 0.11, tone: "warning" },
          ],
        },
      },
      { type: "progress", props: { value: 0.38, label: "Disk", variant: "ring" } },
    ],
  },
};

export const CHARTS: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Traffic", subtitle: "Last 14 days", icon: "chart-bar" },
    children: [
      {
        type: "chart",
        props: {
          kind: "line",
          labels: DAYS,
          format: "compact",
          series: [
            {
              label: "Visits",
              values: [
                820,
                900,
                870,
                null,
                1010,
                1180,
                1120,
                990,
                1240,
                1310,
                1290,
                1400,
                1380,
                1520,
              ],
              previous: [700, 760, 790, 810, 820, 860, 900, 880, 910, 950, 990, 1010, 1050, 1080],
            },
          ],
          limit: { value: 1450, label: "Capacity" },
          caption: "Dashed line: the previous 14 days.",
        },
      },
      {
        type: "chart",
        props: {
          kind: "area",
          labels: DAYS,
          height: "sm",
          series: [
            { label: "Signups", values: [12, 18, 15, 22, 19, 25, 30, 28, 33, 31, 36, 40, 38, 44] },
            { label: "Trials", values: [8, 9, 11, 10, 14, 13, 15, 17, 16, 19, 21, 20, 23, 25] },
          ],
        },
      },
      {
        type: "chart",
        props: {
          kind: "bar",
          labels: ["Mon", "Tue", "Wed", "Thu", "Fri"],
          format: "currency:USD",
          series: [{ label: "Spend", values: [420, 510, 380, 640, 590] }],
          limit: { value: 600, label: "Daily cap" },
        },
      },
      {
        type: "chart",
        props: {
          kind: "stacked",
          labels: DAYS,
          series: [
            {
              label: "Completed",
              values: [5, 7, 6, 8, 4, 9, 10, 7, 8, 11, 9, 12, 10, 13],
              tone: "success",
            },
            { label: "Canceled", values: [1, 0, 2, 1, 1, 0, 1, 2, 1, 0, 1, 1, 2, 0] },
            { label: "Failed", values: [0, 1, 0, 2, 1, 1, 0, 0, 1, 2, 0, 1, 0, 1], tone: "danger" },
          ],
        },
      },
      {
        type: "chart",
        props: {
          kind: "heatmap",
          labels: DAYS,
          series: [
            { label: "Bash", values: [4, 6, 2, 0, 8, 9, 3, 5, 7, 2, 1, 6, 8, 4] },
            { label: "Edit", values: [9, 7, 8, 6, 5, 4, 8, 9, 10, 7, 6, 8, 9, 11] },
            { label: "Search", values: [2, 1, 0, 3, 2, 4, 1, 0, 2, 3, 1, 2, 4, 3] },
          ],
        },
      },
    ],
  },
};

export const BREAKDOWN_AND_LIST: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Where the budget went", icon: "scale" },
    children: [
      {
        type: "breakdown",
        props: {
          format: "currency:USD",
          items: [
            { label: "Compute", value: 4200 },
            { label: "Storage", value: 1800 },
            { label: "Network", value: 950 },
            { label: "Overage", value: 400, tone: "warning" },
          ],
        },
      },
      {
        type: "breakdown",
        props: {
          variant: "ring",
          items: [
            { label: "Passed", value: 182, tone: "success" },
            { label: "Skipped", value: 14 },
            { label: "Failed", value: 4, tone: "danger" },
          ],
        },
      },
      {
        type: "list",
        props: {
          max: 3,
          items: [
            {
              title: "Ana Souza",
              subtitle: "Web",
              lead: { kind: "rank", value: 1 },
              trailing: { kind: "value", value: 38, format: "number" },
            },
            {
              title: "Leo Park",
              subtitle: "Daemon",
              lead: { kind: "rank", value: 2 },
              trailing: { kind: "delta", value: 4.2, format: "percent" },
            },
            {
              title: "Mia Chen",
              subtitle: "Site",
              lead: { kind: "avatar", value: "Mia Chen" },
              trailing: { kind: "badge", value: "On call", tone: "info" },
            },
            {
              title: "Rui Costa",
              lead: { kind: "dot", tone: "warning" },
              trailing: { kind: "text", value: "Away" },
              href: "https://example.com/rui",
            },
          ],
        },
      },
      {
        type: "list",
        props: {
          variant: "check",
          items: [
            { title: "Write the migration", lead: { kind: "check", value: true } },
            { title: "Backfill old rows", lead: { kind: "check", value: false } },
          ],
        },
      },
    ],
  },
};

export const TIMELINE_AND_GALLERY: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Release v0.9.0", icon: "release" },
    children: [
      {
        type: "timeline",
        props: {
          variant: "steps",
          entries: [
            { time: "09:10", title: "Build", state: "done", detail: "4m 12s" },
            {
              time: "09:15",
              title: "Integration tests",
              state: "failed",
              detail: "2 failures in sqlite acceptance",
              tag: "retry 1",
            },
            { time: "09:31", title: "Publish", state: "current" },
            { title: "Announce", state: "upcoming" },
          ],
        },
      },
      {
        type: "timeline",
        props: {
          variant: "agenda",
          entries: [
            {
              time: "10:00",
              end: "10:30",
              title: "Release review",
              people: [{ name: "Ana Souza" }, { name: "Leo Park" }],
            },
            { time: "14:00", end: "15:00", title: "Launch stream", tag: "public" },
          ],
        },
      },
      {
        type: "gallery",
        props: {
          columns: 3,
          max: 3,
          items: [
            {
              image: "https://picsum.photos/seed/c1/480/320",
              title: "Hero banner",
              subtitle: "1600×900",
              badge: { label: "Approved", tone: "success" },
            },
            {
              image: "https://picsum.photos/seed/c2/480/320",
              title: "Social card",
              meta: ["1200×630", "PNG"],
            },
            {
              image: "https://picsum.photos/seed/c3/480/320",
              title: "Email header",
              href: "https://example.com/assets/3",
            },
            { image: "https://picsum.photos/seed/c4/480/320", title: "App icon" },
          ],
        },
      },
    ],
  },
};

export const DRAFT: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Reply to Acme", icon: "mail" },
    children: [
      {
        type: "draft",
        props: {
          kind: "email",
          fields: [
            { label: "To", value: "ops@acme.com" },
            { label: "Subject", value: "Re: login loop" },
          ],
          body: "Hi team, we found the cause and a fix ships today.",
          variants: [
            {
              id: "short",
              label: "Short",
              body: "Hi team, we found the cause and a fix ships today.",
            },
            {
              id: "warm",
              label: "Warm",
              body: "Hello everyone,\n\nThanks for the patience. We found the cause of the **login loop**, and the fix ships today.",
            },
          ],
        },
      },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "copy-draft",
              title: "Copy draft",
              kind: "copy",
              content: "$active_draft",
              primary: true,
            },
            {
              id: "send",
              title: "Send from this session",
              kind: "prompt_session",
              content: "$active_draft",
            },
          ],
        },
      },
    ],
  },
};

export const RESEARCH: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Why retention rose", icon: "compass" },
    children: [
      {
        type: "markdown",
        props: {
          content:
            "Retention rose **6 points** after the onboarding change [1]. Most of the lift came from teams that invited a second member in week one [2].",
        },
      },
      {
        type: "sources",
        props: {
          items: [
            {
              id: "memo",
              title: "Onboarding change memo",
              site: "notion.so",
              url: "https://notion.so/acme/onboarding",
              date: "May 28",
            },
            {
              id: "report",
              title: "Retention cohort report",
              site: "metabase.io",
              url: "https://metabase.io/r/7",
            },
          ],
        },
      },
      {
        type: "choice",
        props: {
          question: "What should the agent do next?",
          options: [
            {
              id: "deep",
              title: "Break the lift down by plan",
              summary: "Adds one query per plan.",
              recommended: true,
            },
            { id: "share", title: "Write a summary for the team" },
            { id: "stop", title: "Stop here" },
          ],
        },
      },
    ],
  },
};

export const TEXT_AND_MEDIA: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Deploy notes", icon: "file-text" },
    children: [
      { type: "text", props: { content: "Rolled out to 25% of traffic.", weight: "medium" } },
      { type: "text", props: { content: "Error rate is flat.", tone: "muted" } },
      {
        type: "text",
        props: { content: "Rollback window closes at 18:00.", variant: "callout", tone: "warning" },
      },
      {
        type: "text",
        props: { content: "Health checks pass.", variant: "callout", tone: "success" },
      },
      {
        type: "markdown",
        props: { content: "## Changes\n\n- New session list\n- Faster search\n\n…" },
      },
      {
        type: "image",
        props: {
          url: "https://picsum.photos/seed/deploy/960/400",
          alt: "Traffic graph after the rollout",
          aspect: "wide",
        },
      },
      {
        type: "image",
        props: { url: "http://insecure.example.com/x.png", alt: "Dropped: not https" },
      },
      { type: "badge", props: { label: "Canary", tone: "warning" } },
    ],
  },
};

/** A block whose root is not a card: the renderer wraps it in a plain card. */
export const BARE_STACK: TranscriptBlock = {
  block: "v1",
  footer: "From CI",
  root: {
    type: "stack",
    props: { direction: "vertical", gap: "sm" },
    children: [
      { type: "text", props: { content: "Pipeline #4182 finished." } },
      { type: "badge", props: { label: "Passed", tone: "success" } },
    ],
  },
};
