/**
 * Built-in components catalog sheet (`transcript-components-00-vocabulary`, map v2 §6).
 *
 * Single-column, generous spacing, grouped by role (Text, Numbers, Charts, Lists & time, Media,
 * Actions, Chrome & states), showing every node and every `chart` kind at real 640 px card width.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";
import type { ReactNode } from "react";

import { Eyebrow } from "@compozy/ui";

import {
  BUDGET_VS_ACTUAL_BLOCK,
  AWS_COST_PROVENANCE,
  FINANCE_SHEET_BLOCK,
  SHEETS_PROVENANCE,
} from "../transcript-components-05-data-answers/fixtures-data";
import {
  MRR_BLOCK,
  STRIPE_PROVENANCE,
} from "../transcript-components-05-data-answers/fixtures-data-biz";
import {
  CHOOSE_PLAN_BLOCK,
  LAUNCH_POST_BLOCK,
  RESEARCH_SOURCES_BLOCK,
} from "../transcript-components-06-everyday/fixtures-content";
import {
  RESTAURANT_PICKS_BLOCK,
  PLACES_PROVENANCE,
  WEATHER_LISBON_BLOCK,
  WEATHER_PROVENANCE,
} from "../transcript-components-06-everyday/fixtures-everyday";
import {
  ComponentBlockFailureNotice,
  ComponentBlockSkeleton,
  ComponentBlockView,
} from "../transcript-components-shared/component-block-view";
import { TranscriptTokenIcon } from "../transcript-components-shared/extension-mark";
import {
  CI_RUN_TIMELINE,
  GITHUB_PROVENANCE,
  LINEAR_ISSUE_BLOCK,
  LINEAR_PROVENANCE,
} from "../transcript-components-shared/fixtures";
import type { TranscriptIconToken } from "../transcript-components-shared/types";
import {
  ACTIONS_SPECIMEN,
  BADGE_SPECIMEN,
  BREAKDOWN_SPECIMEN,
  HERO_AND_STAT_STRIP_SPECIMEN,
  METADATA_SPECIMEN,
  PROGRESS_SPECIMEN,
  TEXT_AND_CALLOUT_SPECIMEN,
} from "./specimens";
import {
  CHART_BAR_STACKED_SPECIMEN,
  CHART_LINE_AND_AREA_SPECIMEN,
  CHART_SPARKLINE_HEATMAP_EMPTY_SPECIMEN,
  LIST_AND_CHECKLIST_SPECIMEN,
  MEDIA_AND_GALLERY_SPECIMEN,
  TIMELINE_AND_TABLE_SPECIMEN,
} from "./specimens-extended";

export const meta = definePrototype({
  title: "00 · Built-in vocabulary",
  spec: "transcript-components",
  surface: "S4",
  states: [
    { id: "all-nodes", label: "Vocabulary by role" },
    { id: "real-cards", label: "Cross-domain cards" },
    { id: "chrome-and-states", label: "Chrome, live & failures" },
  ],
});

function SheetFrame({
  title,
  subtitle,
  children,
}: {
  title: string;
  subtitle: string;
  children: ReactNode;
}) {
  return (
    <div className="min-h-dvh bg-canvas px-4 py-8 text-fg sm:px-8 sm:py-10">
      <div className="mx-auto flex w-full max-w-[680px] flex-col gap-12">
        <header className="flex flex-col gap-1.5 border-b border-line-soft pb-5">
          <Eyebrow className="text-subtle">TranscriptBlock v1 (expanded) · catalog</Eyebrow>
          <h1 className="m-0 text-detail-h1 font-medium tracking-detail-h1 text-fg-strong">
            {title}
          </h1>
          <p className="m-0 text-small-body leading-5 text-muted-foreground">{subtitle}</p>
        </header>
        {children}
      </div>
    </div>
  );
}

function RoleGroup({
  icon,
  title,
  description,
  children,
}: {
  icon: TranscriptIconToken;
  title: string;
  description: string;
  children: ReactNode;
}) {
  return (
    <section className="flex min-w-0 flex-col gap-6">
      <div className="flex items-start gap-2.5 border-b border-line-soft pb-3">
        <span className="mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-sm bg-surface-2 text-muted-foreground shadow-hairline-inset">
          <TranscriptTokenIcon className="size-3.5" token={icon} />
        </span>
        <div className="min-w-0">
          <h2 className="m-0 text-item-title font-medium text-fg-strong">{title}</h2>
          <p className="m-0 mt-0.5 text-meta leading-4 text-muted-foreground">{description}</p>
        </div>
      </div>
      <div className="flex flex-col gap-7">{children}</div>
    </section>
  );
}

function SpecimenItem({ caption, children }: { caption: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <p className="m-0 text-meta font-medium text-subtle">{caption}</p>
      {children}
    </div>
  );
}

function AllNodesSheet() {
  return (
    <SheetFrame
      subtitle="Single-column catalog grouped by role. Every node renders inside one ComponentBlockView at 640 px transcript width."
      title="Vocabulary by role"
    >
      <RoleGroup
        description="Body copy, semantic callouts, compact markdown, status badges, and grounded citations."
        icon="file-text"
        title="Text"
      >
        <SpecimenItem caption="text (body + callout) · markdown (clamped)">
          <ComponentBlockView block={TEXT_AND_CALLOUT_SPECIMEN} />
        </SpecimenItem>
        <SpecimenItem caption="badge · 5 semantic tones">
          <ComponentBlockView block={BADGE_SPECIMEN} />
        </SpecimenItem>
        <SpecimenItem caption="markdown [n] + sources · linked citations with quote preview">
          <ComponentBlockView block={RESEARCH_SOURCES_BLOCK} />
        </SpecimenItem>
      </RoleGroup>

      <RoleGroup
        description="Hero figures, KPI strips, typed metadata, segmented usage meters, and share breakdowns."
        icon="coins"
        title="Numbers"
      >
        <SpecimenItem caption="stat (hero + md strip) · auto-computed previous deltas & inline sparkline">
          <ComponentBlockView block={HERO_AND_STAT_STRIP_SPECIMEN} provenance={STRIPE_PROVENANCE} />
        </SpecimenItem>
        <SpecimenItem caption="metadata · fact strip (≤ 3 short) and key/value list with icons & avatars">
          <ComponentBlockView block={METADATA_SPECIMEN} provenance={LINEAR_PROVENANCE} />
        </SpecimenItem>
        <SpecimenItem caption="progress · segmented meter (warnAt 80%), arc rings & indeterminate glint">
          <ComponentBlockView block={PROGRESS_SPECIMEN} provenance={AWS_COST_PROVENANCE} />
        </SpecimenItem>
        <SpecimenItem caption="breakdown · stacked bar & segmented ring with hover cross-linking">
          <ComponentBlockView block={BREAKDOWN_SPECIMEN} />
        </SpecimenItem>
      </RoleGroup>

      <RoleGroup
        description="Plain-SVG AffectUI ports in CompozyOS viz ink — zero rainbow hues, zero first-view animation."
        icon="chart-bar"
        title="Charts"
      >
        <SpecimenItem caption="chart · line (current vs dashed previous) & area (zoomed range)">
          <ComponentBlockView block={CHART_LINE_AND_AREA_SPECIMEN} />
        </SpecimenItem>
        <SpecimenItem caption="chart · bar with over-limit warning cap & stacked bars with legend chips">
          <ComponentBlockView block={CHART_BAR_STACKED_SPECIMEN} />
        </SpecimenItem>
        <SpecimenItem caption="chart · sparkline tag, dot-grid heatmap & quiet empty state">
          <ComponentBlockView block={CHART_SPARKLINE_HEATMAP_EMPTY_SPECIMEN} />
        </SpecimenItem>
      </RoleGroup>

      <RoleGroup
        description="Hairline-divided rows, ranked bar fills, interactive checklists, step/agenda timelines, and typed tables."
        icon="calendar"
        title="Lists & time"
      >
        <SpecimenItem caption="list · rows (image, avatar, rank, barShare, N more) & checklist">
          <ComponentBlockView block={LIST_AND_CHECKLIST_SPECIMEN} />
        </SpecimenItem>
        <SpecimenItem caption="timeline (steps + agenda) · table (typed columns, totals, Copy as spreadsheet)">
          <ComponentBlockView block={TIMELINE_AND_TABLE_SPECIMEN} provenance={SHEETS_PROVENANCE} />
        </SpecimenItem>
      </RoleGroup>

      <RoleGroup
        description="Responsive 2–3 column card grids (never carousels) and aspect-locked images with local bundled photos."
        icon="places"
        title="Media"
      >
        <SpecimenItem caption="gallery (3-column grid) · image (wide)">
          <ComponentBlockView block={MEDIA_AND_GALLERY_SPECIMEN} provenance={PLACES_PROVENANCE} />
        </SpecimenItem>
      </RoleGroup>

      <RoleGroup
        description="Button groups with overflow, channel-variant drafts, and numbered decision choices."
        icon="send"
        title="Actions"
      >
        <SpecimenItem caption="actions · primary, link, copy (drawn check) & overflow menu">
          <ComponentBlockView block={ACTIONS_SPECIMEN} provenance={GITHUB_PROVENANCE} />
        </SpecimenItem>
        <SpecimenItem caption="draft · segmented channel switcher wired to Copy & Send to session">
          <ComponentBlockView block={LAUNCH_POST_BLOCK} />
        </SpecimenItem>
        <SpecimenItem caption="choice · numbered options with Recommended tag">
          <ComponentBlockView block={CHOOSE_PLAN_BLOCK} />
        </SpecimenItem>
      </RoleGroup>
    </SheetFrame>
  );
}

function RealCardsSheet() {
  return (
    <SheetFrame
      subtitle="Six real multi-domain cards rendered from pure TranscriptBlock v1 (expanded) trees."
      title="Cross-domain cards"
    >
      <SpecimenItem caption="Stripe · Monthly recurring revenue (hero stat + 12-month line)">
        <ComponentBlockView block={MRR_BLOCK} provenance={STRIPE_PROVENANCE} />
      </SpecimenItem>
      <SpecimenItem caption="Google Sheets · Q3 P&L table (totals + TSV copy) + stacked expenses">
        <ComponentBlockView block={FINANCE_SHEET_BLOCK} provenance={SHEETS_PROVENANCE} />
      </SpecimenItem>
      <SpecimenItem caption="AWS Cost Explorer · Segmented cloud budget (warnAt 80%) + weekly cap bar">
        <ComponentBlockView block={BUDGET_VS_ACTUAL_BLOCK} provenance={AWS_COST_PROVENANCE} />
      </SpecimenItem>
      <SpecimenItem caption="Weather · Lisbon forecast (hero temp + 24h area + 7-day list)">
        <ComponentBlockView block={WEATHER_LISBON_BLOCK} provenance={WEATHER_PROVENANCE} />
      </SpecimenItem>
      <SpecimenItem caption="Places · Dinner near Chiado (3-col photo gallery + 1 more)">
        <ComponentBlockView block={RESTAURANT_PICKS_BLOCK} provenance={PLACES_PROVENANCE} />
      </SpecimenItem>
      <SpecimenItem caption="Linear · COMP-2481 issue card (metadata icons + avatar + markdown)">
        <ComponentBlockView block={LINEAR_ISSUE_BLOCK} provenance={LINEAR_PROVENANCE} />
      </SpecimenItem>
    </SheetFrame>
  );
}

function ChromeAndStatesSheet() {
  return (
    <SheetFrame
      subtitle="Live indicator (LiveBadge), action pending/resolved morph, extension lifecycle footers, folded-turn attribution, skeleton, and failure markers."
      title="Chrome & states"
    >
      <RoleGroup
        description="Live update lifecycle, action execution states, and daemon-owned extension chrome."
        icon="activity"
        title="Chrome & states"
      >
        <SpecimenItem caption="Live connected · LiveBadge in header">
          <ComponentBlockView
            block={CI_RUN_TIMELINE.midFlight.block}
            live={{ status: "connected" }}
            provenance={GITHUB_PROVENANCE}
          />
        </SpecimenItem>
        <SpecimenItem caption="Live paused · indicator still, snapshot frozen">
          <ComponentBlockView
            block={CI_RUN_TIMELINE.oneFailed.block}
            live={{ status: "paused" }}
            provenance={GITHUB_PROVENANCE}
          />
        </SpecimenItem>
        <SpecimenItem caption="Live closed · frozen snapshot with freshness footer">
          <ComponentBlockView
            block={CI_RUN_TIMELINE.oneFailed.block}
            live={{ status: "closed", updatedLabel: "Stream closed · Updated 2 min ago" }}
            provenance={GITHUB_PROVENANCE}
          />
        </SpecimenItem>
        <SpecimenItem caption="Action pending · button holds width with spinner while siblings dim">
          <ComponentBlockView
            actionFeedback={{ status: "pending", actionId: "rerun-failed" }}
            block={CI_RUN_TIMELINE.settledFailed.block}
            provenance={GITHUB_PROVENANCE}
          />
        </SpecimenItem>
        <SpecimenItem caption="Action resolved · one-line check record with remaining actions">
          <ComponentBlockView
            actionFeedback={{
              status: "resolved",
              actionId: "rerun-failed",
              summary: "Re-run started",
              timestamp: "just now",
            }}
            block={CI_RUN_TIMELINE.rerunQueued.block}
            live={{ status: "connected" }}
            provenance={GITHUB_PROVENANCE}
          />
        </SpecimenItem>
        <SpecimenItem caption="Folded-turn attribution (Decision D1) · from linear.get_issue">
          <ComponentBlockView
            block={LINEAR_ISSUE_BLOCK}
            provenance={{ ...LINEAR_PROVENANCE, sourceToolName: "linear.get_issue" }}
          />
        </SpecimenItem>
        <SpecimenItem caption="Extension disabled · owner actions absent, link & copy stay">
          <ComponentBlockView
            block={LINEAR_ISSUE_BLOCK}
            provenance={{ ...LINEAR_PROVENANCE, status: "inactive" }}
          />
        </SpecimenItem>
        <SpecimenItem caption="Extension removed · footer shows extension · removed">
          <ComponentBlockView
            block={LINEAR_ISSUE_BLOCK}
            provenance={{ ...LINEAR_PROVENANCE, status: "removed" }}
          />
        </SpecimenItem>
        <SpecimenItem caption="Pending skeleton & failure markers (timeout, invalid, unavailable, disabled, interrupted)">
          <div className="flex flex-col gap-4">
            <ComponentBlockSkeleton label="Loading Stripe MRR" provenance={STRIPE_PROVENANCE} />
            <div className="flex flex-col gap-1.5">
              <ComponentBlockFailureNotice componentTitle="Stripe MRR" reason="timeout" />
              <ComponentBlockFailureNotice componentTitle="Q3 P&L sheet" reason="invalid" />
              <ComponentBlockFailureNotice
                componentTitle="Meta Ads insights"
                reason="unavailable"
              />
              <ComponentBlockFailureNotice componentTitle="Linear issue" reason="disabled" />
              <ComponentBlockFailureNotice componentTitle="CI run" reason="interrupted" />
            </div>
          </div>
        </SpecimenItem>
      </RoleGroup>
    </SheetFrame>
  );
}

export default function TranscriptComponentsVocabularyPrototype({ state }: PrototypeProps) {
  switch (state) {
    case "real-cards":
      return <RealCardsSheet />;
    case "chrome-and-states":
      return <ChromeAndStatesSheet />;
    default:
      return <AllNodesSheet />;
  }
}
