/**
 * Revenue, marketing, and sales data-answer fixtures for Screen 05 (`mrr`,
 * `campaign-performance`, `sales-pipeline`). Every total, delta, and avatar is locally bundled
 * and internally consistent with today = Wednesday, 2026-12-09.
 */
import danielImg from "../transcript-components-shared/assets/assignee-daniel.jpg";
import marcusImg from "../transcript-components-shared/assets/person-marcus.jpg";
import priyaImg from "../transcript-components-shared/assets/person-priya.jpg";
import sofiaImg from "../transcript-components-shared/assets/person-sofia.jpg";
import type { ComponentProvenance, TranscriptBlock } from "../transcript-components-shared/types";

export const STRIPE_PROVENANCE: ComponentProvenance = {
  extensionId: "stripe",
  extensionTitle: "Stripe",
  extensionVersion: "0.9.0",
  status: "active",
  componentId: "ext.stripe.mrr_card",
  description: "Query live subscription MRR, ARPA, churn, and cohort growth from Stripe Billing.",
  sourceUrl: "https://dashboard.stripe.com/billing/analytics",
  sourceLabel: "Stripe",
};

export const META_ADS_PROVENANCE: ComponentProvenance = {
  extensionId: "meta",
  extensionTitle: "Meta Ads",
  extensionVersion: "0.4.1",
  status: "active",
  componentId: "ext.meta_ads.campaign_insights",
  description: "Inspect paid campaign CTR, spend, conversions, and ad set efficiency.",
  sourceUrl: "https://adsmanager.facebook.com/adsmanager/manage/campaigns",
  sourceLabel: "Meta Ads",
};

export const HUBSPOT_PROVENANCE: ComponentProvenance = {
  extensionId: "hubspot",
  extensionTitle: "HubSpot",
  extensionVersion: "0.6.2",
  status: "active",
  componentId: "ext.hubspot.pipeline_summary",
  description: "Review open deal value by stage, owner assignments, and close dates.",
  sourceUrl: "https://app.hubspot.com/contacts/deals/board",
  sourceLabel: "HubSpot",
};

/** State 5 (`mrr`): Hero MRR $148,600 (+8.9% vs Nov $136,400) + 12-month line chart. */
export const MRR_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Stripe",
  root: {
    type: "card",
    props: {
      icon: "stripe",
      title: "Monthly recurring revenue",
      subtitle: "Jan – Dec 2026 · USD · active subscriptions · excludes trials and refunds",
      badge: { label: "Net +$12.2k", tone: "success" },
    },
    children: [
      {
        type: "stat",
        props: {
          label: "Current MRR",
          icon: "coins",
          value: 148600,
          previous: 136400,
          format: "currency:USD",
          goodWhen: "up",
          deltaLabel: "vs Nov",
          size: "hero",
          caption: "412 active accounts · $361 ARPA · 1.4% net logo churn",
        },
      },
      {
        type: "chart",
        props: {
          kind: "line",
          labels: [
            "Jan",
            "Feb",
            "Mar",
            "Apr",
            "May",
            "Jun",
            "Jul",
            "Aug",
            "Sep",
            "Oct",
            "Nov",
            "Dec",
          ],
          tooltipLabels: [
            "Jan 2026",
            "Feb 2026",
            "Mar 2026",
            "Apr 2026",
            "May 2026",
            "Jun 2026",
            "Jul 2026",
            "Aug 2026",
            "Sep 2026",
            "Oct 2026",
            "Nov 2026",
            "Dec 2026",
          ],
          series: [
            {
              label: "MRR",
              values: [
                84200, 88900, 93400, 97800, 103100, 109600, 114200, 119800, 125400, 130900, 136400,
                148600,
              ],
            },
          ],
          format: "currency:USD",
          zero: false,
          height: 164,
        },
      },
    ],
  },
};

/** State 6 (`campaign-performance`): 3 KPI stats + current vs dashed previous line + ad sets table. */
export const CAMPAIGN_PERFORMANCE_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Meta Ads",
  root: {
    type: "card",
    props: {
      icon: "meta",
      title: "Spring Launch campaign",
      subtitle: "Dec 2 – Dec 8 vs Nov 25 – Dec 1, 2026 · USD · 3 active ad sets",
      badge: { label: "Delivering", tone: "success" },
    },
    children: [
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
              deltaLabel: "vs last wk",
            },
          },
          {
            type: "stat",
            props: {
              label: "Ad spend",
              icon: "coins",
              value: 4820,
              previous: 5240,
              format: "currency:USD",
              goodWhen: "down",
              deltaLabel: "vs last wk",
            },
          },
          {
            type: "stat",
            props: {
              label: "Conversions",
              icon: "zap",
              value: 214,
              previous: 186,
              format: "number",
              goodWhen: "up",
              deltaLabel: "vs last wk",
            },
          },
        ],
      },
      {
        type: "chart",
        props: {
          kind: "line",
          labels: ["Wed", "Thu", "Fri", "Sat", "Sun", "Mon", "Tue"],
          tooltipLabels: [
            "Wed Dec 2",
            "Thu Dec 3",
            "Fri Dec 4",
            "Sat Dec 5",
            "Sun Dec 6",
            "Mon Dec 7",
            "Tue Dec 8",
          ],
          series: [
            { label: "This week", values: [28, 31, 35, 29, 24, 32, 35] },
            { label: "Last week", values: [24, 26, 29, 25, 22, 28, 32], previous: true },
          ],
          format: "number",
          height: 148,
          caption: "Daily conversions — solid line is Dec 2 – 8, dashed line is prior 7 days",
        },
      },
      {
        type: "table",
        props: {
          copyable: true,
          highlight: "retarget",
          columns: [
            { key: "adset", label: "Ad set" },
            {
              key: "spend",
              label: "Spend",
              kind: "number",
              format: "currency:USD",
              align: "right",
            },
            { key: "ctr", label: "CTR", kind: "number", format: "percent", align: "right" },
            { key: "conv", label: "Conv.", kind: "number", format: "number", align: "right" },
            { key: "cpa", label: "CPA", kind: "number", format: "currency:USD", align: "right" },
          ],
          rows: [
            {
              id: "retarget",
              cells: { adset: "Site visitors (14d)", spend: 1940, ctr: 4.2, conv: 104, cpa: 18.65 },
            },
            {
              id: "lookalike",
              cells: { adset: "Lookalike 2% · SaaS", spend: 1780, ctr: 3.1, conv: 74, cpa: 24.05 },
            },
            {
              id: "broad",
              cells: { adset: "Broad · Founders EU", spend: 1100, ctr: 2.4, conv: 36, cpa: 30.56 },
            },
          ],
          totals: {
            adset: "Total",
            spend: 4820,
            ctr: 3.4,
            conv: 214,
            cpa: 22.52,
          },
        },
      },
    ],
  },
};

/** State 7 (`sales-pipeline`): Breakdown bar ($740k = 185+242+198+115) + top deals with avatars. */
export const SALES_PIPELINE_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From HubSpot",
  root: {
    type: "card",
    props: {
      icon: "hubspot",
      title: "Q4 2026 sales pipeline",
      subtitle: "Oct 1 – Dec 31, 2026 · USD · open enterprise and mid-market deals",
      badge: { label: "26 open deals", tone: "info" },
    },
    children: [
      {
        type: "breakdown",
        props: {
          variant: "bar",
          format: "currency:USD",
          previous: 615000,
          goodWhen: "up",
          totalLabel: "Total open pipeline across 4 stages (vs $615k in Q3)",
          items: [
            { id: "proposal", label: "Proposal", value: 242000 },
            { id: "negotiation", label: "Negotiation", value: 198000 },
            { id: "discovery", label: "Discovery", value: 185000 },
            { id: "contract", label: "Contract review", value: 115000, tone: "success" },
          ],
        },
      },
      {
        type: "list",
        props: {
          items: [
            {
              id: "deal-kestrel",
              title: "Kestrel Health · Annual Platform",
              subtitle: "Sofia Mendes · closes Dec 18",
              lead: { kind: "avatar", name: "Sofia Mendes", image: sofiaImg },
              trailing: {
                value: 68000,
                format: "currency:USD",
                badge: { label: "Contract", tone: "success" },
              },
              href: "https://app.hubspot.com/contacts/deals/kestrel-health",
            },
            {
              id: "deal-meridian",
              title: "Meridian Freight · 180 seats",
              subtitle: "Marcus Okafor · closes Dec 22",
              lead: { kind: "avatar", name: "Marcus Okafor", image: marcusImg },
              trailing: {
                value: 54000,
                format: "currency:USD",
                badge: { label: "Negotiation", tone: "info" },
              },
              href: "https://app.hubspot.com/contacts/deals/meridian-freight",
            },
            {
              id: "deal-loomis",
              title: "Loomis Bio · Enterprise API",
              subtitle: "Priya Nair · closes Dec 29",
              lead: { kind: "avatar", name: "Priya Nair", image: priyaImg },
              trailing: {
                value: 48000,
                format: "currency:USD",
                badge: { label: "Proposal", tone: "neutral" },
              },
              href: "https://app.hubspot.com/contacts/deals/loomis-bio",
            },
            {
              id: "deal-nordic",
              title: "Nordic Grid · Ops Hub",
              subtitle: "Daniel Park · closes Dec 19",
              lead: { kind: "avatar", name: "Daniel Park", image: danielImg },
              trailing: {
                value: 42000,
                format: "currency:USD",
                badge: { label: "Negotiation", tone: "info" },
              },
              href: "https://app.hubspot.com/contacts/deals/nordic-grid",
            },
          ],
        },
      },
    ],
  },
};
