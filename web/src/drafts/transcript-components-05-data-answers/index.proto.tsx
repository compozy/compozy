/**
 * Screen 05 (`transcript-components-05-data-answers`): generic data-answer cards across
 * developer, finance, cloud ops, revenue, marketing, and sales workflows (`visualization-map-v2.md` §5).
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { ComponentBlockView } from "../transcript-components-shared/component-block-view";
import {
  AgentTurn,
  TranscriptSessionFrame,
  TranscriptToolRow,
  UserTurn,
} from "../transcript-components-shared/session-transcript-frame";
import {
  AWS_COST_PROVENANCE,
  BUDGET_VS_ACTUAL_BLOCK,
  FINANCE_SHEET_BLOCK,
  GITHUB_ISSUES_PROVENANCE,
  GITHUB_OPEN_TASKS_BLOCK,
  PRS_LAST_MONTH_BLOCK,
  SHEETS_PROVENANCE,
} from "./fixtures-data";
import {
  CAMPAIGN_PERFORMANCE_BLOCK,
  HUBSPOT_PROVENANCE,
  META_ADS_PROVENANCE,
  MRR_BLOCK,
  SALES_PIPELINE_BLOCK,
  STRIPE_PROVENANCE,
} from "./fixtures-data-biz";

export const meta = definePrototype({
  title: "05 · Data answers",
  spec: "transcript-components",
  surface: "S5",
  states: [
    { id: "github-open-tasks", label: "GitHub open tasks" },
    { id: "prs-last-month", label: "PRs last month (agent fence)" },
    { id: "finance-sheet", label: "Q3 P&L finance sheet" },
    { id: "budget-vs-actual", label: "Cloud budget vs actual" },
    { id: "mrr", label: "Stripe MRR" },
    { id: "campaign-performance", label: "Meta Ads campaign vs last week" },
    { id: "sales-pipeline", label: "HubSpot sales pipeline" },
  ],
});

function DataAnswerFrame({
  sessionTitle,
  prompt,
  toolRow,
  card,
  agentReply,
}: {
  sessionTitle: string;
  prompt: string;
  toolRow?: { name: string; arg: string; duration: string; payload: string };
  card: React.ReactNode;
  agentReply: string;
}) {
  return (
    <TranscriptSessionFrame
      prFacts={null}
      project="acme-ops"
      secondTabTitle="Q4 metrics notes"
      title={sessionTitle}
    >
      <UserTurn>{prompt}</UserTurn>
      <div className="flex flex-col gap-3">
        {toolRow ? (
          <TranscriptToolRow
            arg={toolRow.arg}
            duration={toolRow.duration}
            name={toolRow.name}
            payload={toolRow.payload}
          />
        ) : null}
        {card}
        <AgentTurn>{agentReply}</AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

export default function DataAnswersPrototype({ state }: PrototypeProps) {
  switch (state) {
    case "prs-last-month":
      return (
        <DataAnswerFrame
          agentReply="Activity clustered mid-week with faster review turnaround than October; the ledger CSV exporter was your largest change."
          card={<ComponentBlockView block={PRS_LAST_MONTH_BLOCK} />}
          prompt="How many PRs and how much code did I open last month?"
          sessionTitle="November engineering review"
          toolRow={{
            name: "github.list_prs",
            arg: "author:@marcus-okafor created:2026-11-01..2026-11-30",
            duration: "290 ms",
            payload: JSON.stringify(
              {
                author: "marcus-okafor",
                window: "2026-11-01..2026-11-30",
                count: 38,
                merged: 35,
                additions: 4120,
                deletions: 1236,
                median_review_seconds: 18000,
              },
              null,
              2
            ),
          }}
        />
      );

    case "finance-sheet":
      return (
        <DataAnswerFrame
          agentReply="Margin widened every month as revenue grew faster than fixed payroll; you can copy the table straight into a spreadsheet."
          card={
            <ComponentBlockView block={FINANCE_SHEET_BLOCK} provenance={SHEETS_PROVENANCE} />
          }
          prompt="Show me the Q3 P&L from the finance sheet"
          sessionTitle="Q3 finance close"
          toolRow={{
            name: "sheets.read_range",
            arg: "Finance 2026!A1:F6",
            duration: "185 ms",
            payload: JSON.stringify(
              {
                spreadsheet: "Finance 2026",
                range: "P&L!A1:F6",
                currency: "USD",
                q3_revenue: 1355000,
                q3_expenses: 995000,
                q3_net: 360000,
              },
              null,
              2
            ),
          }}
        />
      );

    case "budget-vs-actual":
      return (
        <DataAnswerFrame
          agentReply="Still under the monthly cap, though the last two weeks ran above weekly pace because of extra GPU inference capacity."
          card={
            <ComponentBlockView
              block={BUDGET_VS_ACTUAL_BLOCK}
              provenance={AWS_COST_PROVENANCE}
            />
          }
          prompt="Are we over budget on cloud this month?"
          sessionTitle="December cloud spend"
          toolRow={{
            name: "aws.cost_explorer",
            arg: "period:2026-12 group_by:service",
            duration: "340 ms",
            payload: JSON.stringify(
              {
                period: "2026-12",
                budget_usd: 18000,
                mtd_usd: 15840,
                weekly_cap_usd: 4500,
                weeks_over_cap: ["2026-11-30", "2026-12-07"],
              },
              null,
              2
            ),
          }}
        />
      );

    case "mrr":
      return (
        <DataAnswerFrame
          agentReply="December stepped up more steeply than earlier months after two annual enterprise upgrades converted mid-cycle."
          card={<ComponentBlockView block={MRR_BLOCK} provenance={STRIPE_PROVENANCE} />}
          prompt="What's our MRR?"
          sessionTitle="Revenue pulse"
          toolRow={{
            name: "stripe.metrics",
            arg: "metric:mrr window:12m currency:USD",
            duration: "160 ms",
            payload: JSON.stringify(
              {
                metric: "mrr",
                currency: "USD",
                current: 148600,
                previous_month: 136400,
                active_accounts: 412,
                net_logo_churn_pct: 1.4,
              },
              null,
              2
            ),
          }}
        />
      );

    case "campaign-performance":
      return (
        <DataAnswerFrame
          agentReply="Retargeting drove the efficiency gain while broad EU spend stayed expensive — worth shifting budget there before the weekend."
          card={
            <ComponentBlockView
              block={CAMPAIGN_PERFORMANCE_BLOCK}
              provenance={META_ADS_PROVENANCE}
            />
          }
          prompt="How did the spring campaign do vs last week?"
          sessionTitle="Spring Launch growth"
          toolRow={{
            name: "meta_ads.insights",
            arg: "campaign:spring_launch_26 compare:prev_7d",
            duration: "245 ms",
            payload: JSON.stringify(
              {
                campaign: "Spring Launch",
                window: "2026-12-02..2026-12-08",
                ctr_pct: 3.4,
                spend_usd: 4820,
                conversions: 214,
              },
              null,
              2
            ),
          }}
        />
      );

    case "sales-pipeline":
      return (
        <DataAnswerFrame
          agentReply="Kestrel Health and Nordic Grid are closest to signature before year-end; both have cleared security review."
          card={
            <ComponentBlockView
              block={SALES_PIPELINE_BLOCK}
              provenance={HUBSPOT_PROVENANCE}
            />
          }
          prompt="Pipeline by stage this quarter"
          sessionTitle="Q4 pipeline review"
          toolRow={{
            name: "hubspot.pipeline",
            arg: "quarter:2026-Q4 currency:USD",
            duration: "195 ms",
            payload: JSON.stringify(
              {
                quarter: "2026-Q4",
                open_deals: 26,
                total_usd: 740000,
                previous_quarter_usd: 615000,
              },
              null,
              2
            ),
          }}
        />
      );

    default:
      return (
        <DataAnswerFrame
          agentReply="Three older items are past their milestone date — billing-api holds the largest share if you want to triage from the top."
          card={
            <ComponentBlockView
              block={GITHUB_OPEN_TASKS_BLOCK}
              provenance={GITHUB_ISSUES_PROVENANCE}
            />
          }
          prompt="How many open tasks do I have on GitHub?"
          sessionTitle="Weekly backlog triage"
          toolRow={{
            name: "github.search_issues",
            arg: "assignee:@sofia-mendes is:issue is:open",
            duration: "210 ms",
            payload: JSON.stringify(
              {
                total_count: 47,
                previous_week_count: 53,
                overdue_count: 3,
                by_repo: {
                  "acme/billing-api": 19,
                  "acme/web-studio": 14,
                  "acme/sdk-ts": 9,
                  "acme/infra-terraform": 5,
                },
              },
              null,
              2
            ),
          }}
        />
      );
  }
}
