import {
  Button,
  CriticalPath,
  Disclosure,
  HelpTip,
  MonoId,
  StageTrack,
  StateGlyph,
  TickMeter,
  toast,
  type CriticalPathLane,
  type CriticalPathSpan,
  type TickMeterSegment,
} from "@compozy/ui";
import { ArrowRight, ArrowUpRight, GitMerge } from "@compozy/ui/icons";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import {
  selectSpecCounts,
  sliceStateToCriticalStatus,
} from "../spec-cycle-shared/fixtures/snapshots";
import { formatTokens, formatUsd } from "../spec-cycle-shared/fixtures/time";
import { goToDraft } from "../spec-cycle-shared/go-to-state";
import type { SpecConductorNotice, SpecCycleSnapshot, SpecSlice } from "../spec-cycle-shared/model";
import { SpecAttentionQueue } from "../spec-cycle-shared/spec-attention-queue";
import { PinnedElapsed, PinnedRelative } from "../spec-cycle-shared/spec-time";

const SLICE_LANES: readonly CriticalPathLane[] = [
  { id: "backend", label: "Backend" },
  { id: "frontend", label: "Interface" },
  { id: "docs", label: "Guide" },
];

export interface OverviewBodyProps {
  snapshot: SpecCycleSnapshot;
  defaultSelectedStageId?: string | null;
  defaultSelectedLoopId?: string | null;
  defaultSelectedSliceId?: string | null;
  defaultCriticalOnly?: boolean;
}

/** One plain-language sentence answering what is happening and whether you need to act. */
function overviewStorySentence(snapshot: SpecCycleSnapshot): string {
  const counts = selectSpecCounts(snapshot);

  switch (snapshot.state) {
    case "authoring":
      return "The plan is being written right now. Nothing needs your attention yet.";
    case "plan_waiting":
      return "The build plan is ready and waiting for your approval in the chat before work begins.";
    case "blocked":
      return "Building paused on a blocker only you can settle. Reply in the chat so work can resume.";
    case "review":
      return snapshot.delivery.openBlockers > 0
        ? `All ${counts.slicesTotal} parts are combined and reviewers are checking the work. Two must-fix issues were sent back for repair.`
        : `All ${counts.slicesTotal} parts are combined and reviewers are checking the work. Nothing needs you right now.`;
    case "delivering":
      if (snapshot.delivery.checksFailed > 0) {
        return `A check failed before shipping. The conductor sent it back to ${snapshot.conductorNotice?.partLabel ?? "the part"} for a fix.`;
      }
      if (snapshot.attention.some(item => item.kind === "merge_ready")) {
        return snapshot.delivery.prNumber
          ? "Every automated check, review, and product journey passed. Waiting for you to merge."
          : "Every local check and product journey passed. Waiting for you to merge locally.";
      }
      return `All ${counts.slicesTotal} parts passed review and automated checks are running now. Nothing needs you yet.`;
    case "delivered":
      return "Everything is finished, verified, and shipped. No further action is needed.";
    case "failed":
      return "Work stopped after a part hit its retry limit. Previously landed parts are intact; reply in the chat to guide next steps.";
    case "running": {
      if (snapshot.conductorNotice?.kind === "conflict") {
        return "The conductor is combining two parts that edited the same file. No input is needed.";
      }
      const hasRepair = snapshot.slices.some(
        slice => slice.state === "running" && slice.sendBacks > 0
      );
      if (hasRepair) {
        return `${counts.slicesIntegrated} of ${counts.slicesTotal} parts are done while one part is being fixed and re-checked. You do not need to do anything right now.`;
      }
      return `${counts.slicesIntegrated} of ${counts.slicesTotal} parts are done and ${counts.slicesRunning} are being built in parallel right now. Everything is moving smoothly.`;
    }
  }
}

/** Quiet one-line preview shown on the right of the closed `Technical details` disclosure. */
function technicalDetailsHint(snapshot: SpecCycleSnapshot): string {
  const parts: string[] = ["Branch"];
  if (snapshot.integrationHead) parts.push("commit");
  parts.push("plan folder");
  return parts.join(" · ");
}

function buildCriticalSpans(slices: readonly SpecSlice[]): CriticalPathSpan[] {
  return slices.map(slice => ({
    id: slice.id,
    code: slice.id,
    shortLabel: slice.shortScope,
    label: slice.scope,
    lane: slice.layer,
    status: sliceStateToCriticalStatus(slice.state),
    durationMs: slice.durationMs,
    estimatedSlot: slice.estimatedSlot,
    deps: slice.dependsOn,
    owner: slice.implementerName ? (
      <AgentAvatar
        appearance={{ avatar: "generated", seed: slice.implementerName }}
        label={slice.implementerName}
        quietIdle
        size={18}
        still
      />
    ) : undefined,
    ownerName: slice.implementerName,
    detail: slice.statusLine,
    rounds: slice.sendBacks > 0 ? slice.sendBacks + 1 : undefined,
  }));
}

function buildUsageSegments(snapshot: SpecCycleSnapshot): TickMeterSegment[] {
  const { usage } = snapshot;
  return [
    {
      id: "implementers",
      label: "Building",
      value: usage.implementersTokens,
      formatted: formatTokens(usage.implementersTokens),
      secondary: formatUsd(usage.implementersCostUsd),
      tone: "strong",
    },
    {
      id: "reviewers",
      label: "Reviewing",
      value: usage.reviewersTokens,
      formatted: formatTokens(usage.reviewersTokens),
      secondary: formatUsd(usage.reviewersCostUsd),
      tone: "mid",
    },
    {
      id: "conductor",
      label: "Coordinating",
      value: usage.conductorTokens,
      formatted: formatTokens(usage.conductorTokens),
      secondary: formatUsd(usage.conductorCostUsd),
      tone: "soft",
    },
  ];
}

function DeliveredSummary({ snapshot }: { snapshot: SpecCycleSnapshot }) {
  const { delivery } = snapshot;
  return (
    <section
      aria-label="Merge details"
      className="flex flex-col gap-3 rounded-lg border border-line bg-canvas-soft p-4"
      data-slot="spec-delivery-summary"
    >
      <div className="flex items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2 text-small-body font-medium text-fg-strong">
          <GitMerge aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
          <span className="truncate">
            {delivery.prNumber
              ? `Merged pull request #${delivery.prNumber}`
              : "Verified on local branch"}
          </span>
        </div>
        {snapshot.finishedAt ? (
          <PinnedRelative className="shrink-0 text-xs text-subtle" iso={snapshot.finishedAt} />
        ) : null}
      </div>

      <p className="m-0 text-small-body text-muted-foreground tabular-nums">
        {delivery.checksPassed} automated checks passed · {delivery.reviewRound} review rounds
      </p>

      {delivery.prNumber ? (
        <div className="flex items-center">
          <Button
            onClick={() => toast.message(`Opened pull request #${delivery.prNumber}.`)}
            size="sm"
            type="button"
            variant="secondary"
          >
            <span>Open pull request</span>
            <ArrowUpRight aria-hidden="true" className="size-3.5" />
          </Button>
        </div>
      ) : null}
    </section>
  );
}

function TechnicalDetailsList({ snapshot }: { snapshot: SpecCycleSnapshot }) {
  return (
    <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-5 gap-y-2 p-4 text-meta">
      <dt className="text-subtle">Branch</dt>
      <dd className="m-0 min-w-0 truncate text-fg">
        <MonoId value={snapshot.integrationBranch} />
      </dd>
      {snapshot.integrationHead ? (
        <>
          <dt className="text-subtle">Latest commit</dt>
          <dd className="m-0 min-w-0 text-fg">
            <MonoId value={snapshot.integrationHead} />
          </dd>
        </>
      ) : null}
      {snapshot.delivery.prNumber && snapshot.state !== "delivered" ? (
        <>
          <dt className="text-subtle">Pull request</dt>
          <dd className="m-0 text-fg tabular-nums">#{snapshot.delivery.prNumber}</dd>
        </>
      ) : null}
      <dt className="text-subtle">Plan folder</dt>
      <dd className="m-0 min-w-0 truncate text-fg">
        <MonoId value={`.compozy/tasks/${snapshot.slug}/`} />
      </dd>
      <dt className="text-subtle">Elapsed</dt>
      <dd className="m-0 text-fg tabular-nums">
        <PinnedElapsed endIso={snapshot.finishedAt} iso={snapshot.startedAt} />
      </dd>
    </dl>
  );
}

function ConductorNoticeCard({ notice }: { notice: SpecConductorNotice }) {
  const isFailureGlyph = notice.kind === "ci_fix" || notice.kind === "stopped";
  const heading = notice.kind === "stopped" ? "Run stopped" : "Handled by conductor";

  const navigate = () => {
    if (notice.linkDraft === "integration") {
      goToDraft("spec-cycle-04-integration", "conflict-open");
    } else if (notice.linkDraft === "review") {
      goToDraft("spec-cycle-05-review", "open-blockers");
    } else if (notice.linkDraft === "delivery") {
      goToDraft("spec-cycle-06-delivery", "ci-red");
    } else {
      toast.message(`Opened session for ${notice.partLabel ?? "part"}.`);
    }
  };

  return (
    <section aria-label={heading} className="flex flex-col gap-3" data-slot="spec-conductor-notice">
      <div className="flex items-center gap-1">
        <h3 className="m-0 text-meta font-medium text-muted-foreground">{heading}</h3>
        <HelpTip label={`About ${heading.toLowerCase()}`}>
          {notice.kind === "stopped"
            ? "Work stopped after exhausting retries. Previously landed changes remain intact."
            : "The conductor resolves file overlaps, review fixes, and failed checks on its own without blocking you."}
        </HelpTip>
      </div>

      <div className="flex flex-col gap-3 rounded-lg border border-line bg-canvas-soft p-4">
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          <StateGlyph
            aria-hidden="true"
            size="sm"
            state={isFailureGlyph ? "failed" : "running"}
            still={isFailureGlyph}
          />
          <span className="truncate font-medium text-muted-foreground">{notice.category}</span>
          <PinnedRelative className="ml-auto shrink-0 text-xs text-subtle" iso={notice.since} />
        </div>

        <h4 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
          {notice.title}
        </h4>

        <p className="m-0 text-small-body leading-relaxed text-muted-foreground">
          {notice.summary}
        </p>

        {notice.excerpt || notice.sliceId ? (
          <Disclosure label="Technical details" size="sm" variant="inline">
            <div className="flex flex-col gap-2 text-xs text-muted-foreground">
              {notice.sliceId ? (
                <div className="flex items-center gap-1.5">
                  <span>Part</span>
                  <MonoId
                    className="rounded-xs bg-surface-2 px-1.5 py-0.5 text-fg"
                    preserveCase
                    value={notice.sliceId}
                  />
                </div>
              ) : null}
              {notice.excerpt ? (
                <pre className="m-0 overflow-x-auto rounded-md border border-line bg-canvas px-3 py-2 font-mono leading-relaxed whitespace-pre-wrap text-fg">
                  {notice.excerpt}
                </pre>
              ) : null}
            </div>
          </Disclosure>
        ) : null}

        {notice.linkLabel ? (
          <div className="flex items-center">
            <Button onClick={navigate} size="xs" type="button" variant="secondary">
              <span>{notice.linkLabel}</span>
              <ArrowRight aria-hidden="true" className="size-3" />
            </Button>
          </div>
        ) : null}
      </div>
    </section>
  );
}

/**
 * Overview body (`spec-cycle-01-overview`):
 * Story sentence -> `StageTrack` -> read-only `SpecAttentionQueue` (3 real operator wait cases)
 * or `ConductorNoticeCard` / `DeliveredSummary` -> always-visible `CriticalPath` and `TickMeter`
 * -> collapsed `Technical details`.
 */
export function OverviewBody({
  snapshot,
  defaultSelectedStageId = null,
  defaultSelectedLoopId = null,
  defaultSelectedSliceId = null,
  defaultCriticalOnly,
}: OverviewBodyProps) {
  const counts = selectSpecCounts(snapshot);
  const criticalSpans = buildCriticalSpans(snapshot.slices);
  const usageSegments = buildUsageSegments(snapshot);
  const liveRun =
    snapshot.state === "running" ||
    snapshot.state === "authoring" ||
    snapshot.state === "review" ||
    snapshot.state === "delivering";

  return (
    <div
      className="@container/spec-overview flex flex-col gap-7 px-4 py-5 @min-[26rem]/spec-overview:px-6"
      data-testid="spec-overview-body"
    >
      <p className="m-0 text-body leading-relaxed text-fg" data-testid="spec-overview-story">
        {overviewStorySentence(snapshot)}
      </p>

      <StageTrack
        ariaLabel="Run progress stages"
        defaultSelectedLoopId={defaultSelectedLoopId}
        defaultSelectedStageId={defaultSelectedStageId}
        headerAccessory={
          <HelpTip label="About progress stages">
            Work moves through six stages from Spec to Ship. Click any stage or fix chip to see what
            happened there.
          </HelpTip>
        }
        loops={snapshot.sendBacks}
        stages={snapshot.phases}
        title="Progress"
      />

      {snapshot.state === "delivered" ? (
        <DeliveredSummary snapshot={snapshot} />
      ) : (
        <>
          <SpecAttentionQueue
            items={snapshot.attention}
            prNumber={snapshot.delivery.prNumber}
            slices={snapshot.slices}
          />
          {snapshot.conductorNotice ? (
            <ConductorNoticeCard notice={snapshot.conductorNotice} />
          ) : null}
        </>
      )}

      <CriticalPath
        ariaLabel="Path to finish"
        defaultCriticalOnly={defaultCriticalOnly}
        defaultSelectedId={defaultSelectedSliceId}
        emptyMessage="Parts appear here once the plan is broken down."
        headerAccessory={
          <HelpTip label="About path to finish">
            Shows which parts wait on earlier ones so you can see what sets the finish time.
          </HelpTip>
        }
        inspectActionLabel="Open part"
        lanes={SLICE_LANES}
        onInspectAction={() => goToDraft("spec-cycle-02-slices", "slice-selected")}
        spans={criticalSpans}
        title="Path to finish"
      />

      <TickMeter
        ariaLabel="AI usage across roles"
        complete={snapshot.usage.complete}
        headerAccessory={
          <HelpTip label="About usage">
            AI token usage and estimated spend across building, reviewing, and coordinating this
            run.
          </HelpTip>
        }
        limit={snapshot.usage.limitTokens}
        limitLabel={
          snapshot.usage.limitTokens !== null ? formatTokens(snapshot.usage.limitTokens) : undefined
        }
        live={liveRun}
        missingSources={snapshot.usage.missingSources}
        segments={usageSegments}
        summaryNote={formatUsd(counts.totalCostUsd)}
        title="Usage"
        totalLabel={formatTokens(counts.totalTokens)}
      />

      <Disclosure
        label={
          <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
            <span className="text-small-body font-medium text-fg-2">Technical details</span>
            <span className="truncate text-xs font-normal text-subtle">
              {technicalDetailsHint(snapshot)}
            </span>
          </span>
        }
        size="md"
        triggerProps={{ "data-testid": "spec-overview-more-details" }}
        variant="framed"
      >
        <TechnicalDetailsList snapshot={snapshot} />
      </Disclosure>
    </div>
  );
}
