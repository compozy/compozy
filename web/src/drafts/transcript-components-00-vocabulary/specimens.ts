/**
 * Core specimen trees for `transcript-components-00-vocabulary` (Text, Numbers, Actions).
 * Every specimen runs through the single `ComponentBlockView` at 640 px transcript width.
 */
import sofiaImg from "../transcript-components-shared/assets/person-sofia.jpg";
import { ELENA_AVATAR_URL } from "../transcript-components-shared/fixtures";
import type { TranscriptBlock } from "../transcript-components-shared/types";

export const TEXT_AND_CALLOUT_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "file-text",
      title: "Text, callout & compact markdown",
      subtitle: "Weights 400 and 500 · semantic tones · one-line callout notice · clamped markdown",
    },
    children: [
      {
        type: "stack",
        props: { direction: "vertical", gap: "sm" },
        children: [
          {
            type: "text",
            props: {
              content:
                "Default regular (400) — body prose inside a card keeps calm reading contrast.",
              tone: "default",
              weight: "regular",
            },
          },
          {
            type: "text",
            props: {
              content: "Default medium (500) — subtle emphasis without bold weight jumps.",
              tone: "default",
              weight: "medium",
            },
          },
          {
            type: "text",
            props: {
              content: "Muted — secondary context, dates, and scope captions.",
              tone: "muted",
              weight: "regular",
            },
          },
        ],
      },
      {
        type: "text",
        props: {
          variant: "callout",
          tone: "warning",
          content: "Callout notice — monthly cloud spend reached 88% of budget with 22 days left.",
        },
      },
      {
        type: "markdown",
        props: {
          truncated: true,
          content: [
            "Compact markdown renders **emphasis**, `inline code`, and lists without inflating the card:",
            "- Preserves exact code tokens like `POST /api/payments/intent` and `[data-test=pay]`.",
            "- Keeps prose calm and scannable above or beside data visuals.",
            "Long passages clamp automatically around 220 px with a card-matched bottom fade and an in-place **Show more** toggle, avoiding nested scrollbars inside the transcript column.",
            "Expanding reveals the complete text inline and flips the toggle to **Show less** without shifting surrounding cards.",
          ].join("\n\n"),
        },
      },
    ],
  },
};

export const BADGE_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "tag",
      title: "Badges — 5 semantic tones",
      subtitle: "Non-neutral tones lead with a 6 px status dot; neutral omits the dot",
    },
    children: [
      {
        type: "stack",
        props: { direction: "horizontal", gap: "sm" },
        children: [
          { type: "badge", props: { label: "In Review", tone: "info" } },
          { type: "badge", props: { label: "On target", tone: "success" } },
          { type: "badge", props: { label: "Over pace", tone: "warning" } },
          { type: "badge", props: { label: "Failed", tone: "danger" } },
          { type: "badge", props: { label: "Queued", tone: "neutral" } },
          { type: "badge", props: { label: "Lisbon", tone: "neutral" } },
        ],
      },
    ],
  },
};

export const HERO_AND_STAT_STRIP_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "coins",
      title: "Hero stat & KPI strip",
      subtitle: "Raw numbers + format · previous-period delta via goodWhen · inline sparkline",
      badge: { label: "USD", tone: "neutral" },
    },
    children: [
      {
        type: "stat",
        props: {
          label: "Monthly recurring revenue",
          icon: "coins",
          value: 148600,
          previous: 136400,
          format: "currency:USD",
          goodWhen: "up",
          deltaLabel: "vs Nov",
          size: "hero",
          caption: "412 active accounts · $361 ARPA",
          spark: [109600, 114200, 119800, 125400, 130900, 136400, 148600],
          sparkLabels: ["Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"],
        },
      },
      {
        type: "stack",
        props: { direction: "horizontal", gap: "md", columns: 3 },
        children: [
          {
            type: "stat",
            props: {
              label: "Link CTR",
              icon: "target",
              value: 3.4,
              previous: 2.9,
              format: "percent",
              goodWhen: "up",
              deltaLabel: "vs wk",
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
          {
            type: "stat",
            props: {
              label: "Unmeasured",
              icon: "activity",
              value: Number.NaN,
            },
          },
        ],
      },
    ],
  },
};

export const METADATA_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "briefcase",
      title: "Metadata — fact strip & key/value list",
      subtitle: "Icons, bundled local avatars, semantic value tones · hairline rows",
    },
    children: [
      {
        type: "metadata",
        props: {
          items: [
            {
              label: "Owner",
              value: "Sofia Mendes",
              image: { url: sofiaImg, alt: "Sofia Mendes" },
            },
            { label: "Priority", value: "High", tone: "warning", icon: "alert" },
            { label: "Cycle", value: "Cycle 42", icon: "clock" },
          ],
        },
      },
      {
        type: "metadata",
        props: {
          items: [
            {
              label: "Assignee",
              value: "Elena Vasquez",
              image: { url: ELENA_AVATAR_URL, alt: "Elena Vasquez" },
            },
            { label: "Region", value: "EU-West · Lisbon (WET)", icon: "globe" },
            { label: "Renewal window", value: "Dec 18, 2026 · Annual billing", icon: "calendar" },
            {
              label: "Security review",
              value: "SOC 2 Type II cleared",
              tone: "success",
              icon: "shield",
            },
          ],
        },
      },
    ],
  },
};

export const PROGRESS_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "aws",
      title: "Progress — segmented usage meter, ring & bar",
      subtitle:
        "AffectUI UsageMeter segments with warnAt 80%, ProjectCard arc ring, and linear bar",
    },
    children: [
      {
        type: "progress",
        props: {
          value: null,
          label: "Monthly API quota",
          total: 10000,
          unit: "k calls",
          warnAt: 80,
          caption: "Resets Jan 1, 2027 · 1,400 k calls left",
          segments: [
            { label: "Production", value: 5200 },
            { label: "Staging", value: 2100 },
            { label: "Batch jobs", value: 1300, tone: "warning" },
          ],
        },
      },
      {
        type: "stack",
        props: { columns: 2, gap: "md" },
        children: [
          {
            type: "progress",
            props: {
              variant: "ring",
              value: 0.72,
              label: "Q4 onboarding",
              caption: "18 of 25 teams migrated",
            },
          },
          {
            type: "progress",
            props: {
              variant: "ring",
              value: 0.92,
              warnAt: 80,
              label: "Storage pool",
              caption: "920 GB of 1 TB allocated",
            },
          },
        ],
      },
      {
        type: "progress",
        props: {
          value: null,
          label: "Indeterminate sync · pulling latest ledger rows",
        },
      },
    ],
  },
};

export const BREAKDOWN_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "hubspot",
      title: "Breakdown — bar & ring variants",
      subtitle:
        "AffectUI CompactBreakdown · hover cross-links bar/ring, big figure, and ranked rows",
    },
    children: [
      {
        type: "breakdown",
        props: {
          variant: "bar",
          format: "currency:USD",
          previous: 615000,
          goodWhen: "up",
          totalLabel: "Pipeline by stage (bar variant)",
          items: [
            { id: "p", label: "Proposal", value: 242000 },
            { id: "n", label: "Negotiation", value: 198000 },
            { id: "d", label: "Discovery", value: 185000 },
            { id: "c", label: "Contract review", value: 115000, tone: "success" },
          ],
        },
      },
      {
        type: "breakdown",
        props: {
          variant: "ring",
          totalLabel: "Support tickets by channel (ring variant)",
          items: [
            { id: "email", label: "Email", value: 58 },
            { id: "chat", label: "In-app chat", value: 31 },
            { id: "slack", label: "Shared Slack", value: 14 },
            { id: "other", label: "API webhook", value: 1 },
          ],
        },
      },
    ],
  },
};

export const ACTIONS_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "terminal",
      title: "Actions — primary, secondary, link, copy & overflow",
      subtitle: "Max 1 primary · max 3 visible · extras fold into overflow menu",
    },
    children: [
      {
        type: "actions",
        props: {
          items: [
            {
              id: "demo-primary",
              title: "Re-run failed jobs",
              kind: "tool",
              tool: "rerun_failed_jobs",
              primary: true,
            },
            {
              id: "demo-link",
              title: "Open run",
              kind: "url",
              url: "https://github.com/compozy/compozy/actions/runs/4821",
            },
            {
              id: "demo-copy",
              title: "Copy link",
              kind: "copy",
              content: "https://github.com/compozy/compozy/actions/runs/4821",
            },
            {
              id: "demo-secondary",
              title: "Send failure summary",
              kind: "prompt_session",
              content: "Summarize failing jobs in run #4821.",
            },
            {
              id: "demo-destructive",
              title: "Cancel workflow",
              kind: "tool",
              tool: "cancel_run",
              destructive: true,
            },
          ],
        },
      },
    ],
  },
};
