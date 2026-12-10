/**
 * Content, publishing, research, and decision fixtures for Screen 06 (`content-calendar`,
 * `launch-post`, `social-performance`, `research-sources`, `choose-plan`).
 * Anchored on Wednesday, 2026-12-09. All thumbnails are locally bundled.
 */
import benchmarksImg from "../transcript-components-shared/assets/social-benchmarks.jpg";
import demoReelImg from "../transcript-components-shared/assets/social-demo-reel.jpg";
import founderNoteImg from "../transcript-components-shared/assets/social-founder-note.jpg";
import type { ComponentProvenance, TranscriptBlock } from "../transcript-components-shared/types";

export const BUFFER_PROVENANCE: ComponentProvenance = {
  extensionId: "buffer",
  extensionTitle: "Buffer",
  extensionVersion: "0.5.3",
  status: "active",
  componentId: "ext.buffer.weekly_posts",
  description: "Measure published social post impressions, engagement rate, and link clicks.",
  sourceUrl: "https://analyze.buffer.com/overview",
  sourceLabel: "Buffer",
};

/** State 4 (`content-calendar`): agent `openui` fence — next week Mon Dec 14 – Fri Dec 18. */
export const CONTENT_CALENDAR_BLOCK: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "megaphone",
      title: "Content schedule · Dec 14 – Dec 18",
      subtitle: "Next week · 5 posts across X, Blog, LinkedIn, and Newsletter · WET times",
      badge: { label: "Draft plan", tone: "neutral" },
    },
    children: [
      {
        type: "timeline",
        props: {
          variant: "agenda",
          entries: [
            {
              id: "cc-mon",
              time: "Mon Dec 14",
              end: "10:00",
              title: "Transcript cards launch thread",
              detail: "60 s walkthrough clip + changelog link",
              state: "upcoming",
              tag: { label: "X", tone: "info" },
            },
            {
              id: "cc-tue",
              time: "Tue Dec 15",
              end: "09:30",
              title: "Why agent UI needs a closed vocabulary",
              detail: "Engineering deep dive with architecture notes",
              state: "upcoming",
              tag: { label: "Blog", tone: "success" },
            },
            {
              id: "cc-wed",
              time: "Wed Dec 16",
              end: "11:00",
              title: "Founder note on local-first design",
              detail: "Short essay linking to Tuesday's benchmark table",
              state: "upcoming",
              tag: { label: "LinkedIn", tone: "info" },
            },
            {
              id: "cc-thu",
              time: "Thu Dec 17",
              end: "16:00",
              title: "Extension SDK starter template",
              detail: "Minimal manifest + 3-step setup card",
              state: "upcoming",
              tag: { label: "X", tone: "info" },
            },
            {
              id: "cc-fri",
              time: "Fri Dec 18",
              end: "10:00",
              title: "Weekly changelog #48",
              detail: "Shipped highlights + community links",
              state: "upcoming",
              tag: "Newsletter",
            },
          ],
        },
      },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "draft-mon-thread",
              title: "Draft Monday's thread",
              kind: "prompt_session",
              primary: true,
              content:
                "Draft Monday Dec 14's launch thread for X based on the content schedule, keeping each post under 260 characters.",
            },
            {
              id: "copy-schedule",
              title: "Copy schedule",
              kind: "copy",
              content: [
                "Mon Dec 14 10:00 [X] Transcript cards launch thread",
                "Tue Dec 15 09:30 [Blog] Why agent UI needs a closed vocabulary",
                "Wed Dec 16 11:00 [LinkedIn] Founder note on local-first design",
                "Thu Dec 17 16:00 [X] Extension SDK starter template",
                "Fri Dec 18 10:00 [Newsletter] Weekly changelog #48",
              ].join("\n"),
            },
          ],
        },
      },
    ],
  },
};

const LINKEDIN_POST_BODY = [
  "Most agent replies still dump JSON or wall-of-text summaries when you ask a structured question.",
  "Today we are shipping **structured transcript cards** in CompozyOS. Whether you ask for Q3 P&L from Google Sheets, open GitHub tasks, or tonight's calendar, extensions and agents render charts, ranked breakdowns, and clean actions right inside the thread — rendered locally with zero third-party iframes.",
  "Everything stays inspectable, copyable as TSV, and keyboard accessible.",
].join("\n\n");

const X_THREAD_BODY = [
  "**1/3** Most agent transcripts still answer numeric questions with a wall of prose. Today CompozyOS adds structured transcript cards: charts, breakdowns, timelines, and typed tables rendered natively inside the thread.",
  "**2/3** Extensions return a small declarative JSON tree — no untrusted scripts, no iframe sandboxes, and every card inherits the workspace theme and provenance footer.",
  "**3/3** Full spec and starter templates are live in the changelog. Reply with the first tool card you want to build.",
].join("\n\n");

/** State 5 (`launch-post`): agent `openui` fence — `draft` with 2 channel variants + Copy / Send. */
export const LAUNCH_POST_BLOCK: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "send",
      title: "Launch post draft",
      subtitle: "Structured transcript cards release · switch channel variant below",
      badge: { label: "2 variants", tone: "neutral" },
    },
    children: [
      {
        type: "draft",
        props: {
          kind: "post",
          fields: [
            { label: "Channel", value: "LinkedIn · Company + Founder" },
            { label: "Length", value: "74 words · 30 s read" },
          ],
          body: LINKEDIN_POST_BODY,
          variants: [
            {
              id: "linkedin",
              label: "LinkedIn",
              fields: [
                { label: "Channel", value: "LinkedIn · Company + Founder" },
                { label: "Length", value: "74 words · 30 s read" },
              ],
              body: LINKEDIN_POST_BODY,
            },
            {
              id: "x-thread",
              label: "X thread",
              fields: [
                { label: "Channel", value: "X · 3-post thread" },
                { label: "Length", value: "3 posts · under 260 chars each" },
              ],
              body: X_THREAD_BODY,
            },
          ],
        },
      },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "send-launch-draft",
              title: "Send to session",
              kind: "prompt_session",
              primary: true,
              content: "$active_draft",
            },
            {
              id: "copy-launch-draft",
              title: "Copy draft",
              kind: "copy",
              content: "$active_draft",
            },
          ],
        },
      },
    ],
  },
};

/** State 6 (`social-performance`): 46.8k total = 22.4k + 15.2k + 9.2k; 612 clicks = 312+194+106. */
export const SOCIAL_PERFORMANCE_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Buffer",
  root: {
    type: "card",
    props: {
      icon: "buffer",
      title: "Social performance · Dec 1 – Dec 7",
      subtitle: "LinkedIn and X · 3 published posts · organic impressions",
      badge: { label: "+24% reach", tone: "success" },
    },
    children: [
      {
        type: "stat",
        props: {
          label: "Total impressions",
          icon: "megaphone",
          value: 46800,
          previous: 37740,
          format: "compact",
          goodWhen: "up",
          deltaLabel: "vs prior week",
          caption: "4.3% average engagement · 612 link clicks",
        },
      },
      {
        type: "list",
        props: {
          items: [
            {
              id: "post-demo",
              title: "60-second demo: local-first agent workspaces",
              subtitle: "LinkedIn · Dec 3 · 312 clicks",
              lead: { kind: "image", url: demoReelImg, alt: "Desk laptop demo thumbnail" },
              trailing: { value: 22400, format: "compact", subtext: "5.1% eng" },
              barShare: 1,
              href: "https://analyze.buffer.com/posts/demo-reel",
            },
            {
              id: "post-bench",
              title: "Latency benchmarks across 4 ACP providers",
              subtitle: "X · Dec 5 · 194 clicks",
              lead: { kind: "image", url: benchmarksImg, alt: "Ascending aluminum bars visual" },
              trailing: { value: 15200, format: "compact", subtext: "4.2% eng" },
              barShare: 0.68,
              href: "https://analyze.buffer.com/posts/latency-benchmarks",
            },
            {
              id: "post-sqlite",
              title: "Why we keep SQLite on disk instead of syncing",
              subtitle: "LinkedIn · Dec 1 · 106 clicks",
              lead: { kind: "image", url: founderNoteImg, alt: "Notebook and espresso cup photo" },
              trailing: { value: 9200, format: "compact", subtext: "3.1% eng" },
              barShare: 0.41,
              href: "https://analyze.buffer.com/posts/local-sqlite",
            },
          ],
        },
      },
    ],
  },
};

/** State 8 (`research-sources`): agent `openui` fence — `markdown` with `[1]`/`[2]`/`[3]` + `sources`. */
export const RESEARCH_SOURCES_BLOCK: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "scale",
      title: "EU AI Act · December 2026 updates",
      subtitle: "Published Dec 1 – Dec 9, 2026 · 3 official European regulatory sources",
      badge: { label: "3 sources", tone: "neutral" },
    },
    children: [
      {
        type: "markdown",
        props: {
          content: [
            "The European AI Office finalized its **high-risk conformity templates** on December 3, giving enterprise deployers a single audit checklist ahead of the August 2027 enforcement milestone [1].",
            "- **GPAI model transparency:** Providers releasing updated weights must publish training-data summaries using the standardized Annex XI schema within 14 days of release [1][2].\n- **Joint regulatory sandboxes:** Portugal, Spain, and France opened cross-border sandboxes so SMEs can validate HR and credit-scoring models once across all three markets [3].",
          ].join("\n\n"),
        },
      },
      {
        type: "sources",
        props: {
          items: [
            {
              id: "ai-office",
              site: "European AI Office",
              title: "Final High-Risk Conformity Assessment Templates (2026/12)",
              url: "https://digital-strategy.ec.europa.eu/en/policies/ai-office",
              date: "Dec 3, 2026",
              quote:
                "Deployers of Annex III high-risk systems may adopt the unified conformity checklist immediately to prepare for the August 2, 2027 application date.",
              highlight: ["unified conformity checklist", "August 2, 2027"],
            },
            {
              id: "eur-lex",
              site: "Official Journal EU",
              title: "Implementing Regulation on Annex XI Training-Data Summaries",
              url: "https://eur-lex.europa.eu/eli/reg_impl/2026/2419",
              date: "Dec 5, 2026",
              quote:
                "General-purpose AI model providers shall publish an updated Annex XI summary within 14 calendar days of making material weight revisions available on the Union market.",
              highlight: ["Annex XI summary", "14 calendar days"],
            },
            {
              id: "cnil-sandbox",
              site: "CNIL & ANACOM",
              title: "Iberian–French Cross-Border AI Regulatory Sandbox Charter",
              url: "https://www.cnil.fr/en/cross-border-ai-sandbox-2026",
              date: "Dec 8, 2026",
              quote:
                "Participating SMEs receive mutual recognition of technical documentation tested across Portugal, Spain, and France for employment and creditworthiness use cases.",
              highlight: ["mutual recognition", "Portugal, Spain, and France"],
            },
          ],
        },
      },
    ],
  },
};

/** State 9 (`choose-plan`): agent `openui` fence — `choice` with 3 options, 1 recommended. */
export const CHOOSE_PLAN_BLOCK: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "compass",
      title: "Hosting tier comparison",
      subtitle: "Sized for 18 seats · 4.2M monthly API calls · SOC 2 Type II required",
      badge: { label: "Decision", tone: "info" },
    },
    children: [
      {
        type: "choice",
        props: {
          question: "Which annual hosting plan should I prepare the order form for?",
          options: [
            {
              id: "growth",
              title: "Growth · $490/mo (billed yearly)",
              summary:
                "Covers up to 25 seats, 10M API calls, and SOC 2 Type II report without enterprise overhead.",
              recommended: true,
              prompt:
                "Proceed with the Growth annual plan ($490/mo) and draft the procurement summary for Finance.",
            },
            {
              id: "starter",
              title: "Starter · $190/mo (billed yearly)",
              summary:
                "Lowest base price, but caps calls at 2M/mo — you would hit overages inside two weeks.",
              prompt:
                "Pick the Starter annual plan ($190/mo) and model expected overage fees at 4.2M calls.",
            },
            {
              id: "enterprise",
              title: "Enterprise · $1,250/mo (custom)",
              summary:
                "Adds dedicated VPC peering and 99.99% SLA; only needed if Kestrel Health requires single-tenant isolation.",
              prompt:
                "Request an Enterprise quote ($1,250/mo) with single-tenant VPC terms for Kestrel Health.",
            },
          ],
        },
      },
    ],
  },
};
