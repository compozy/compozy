/**
 * Swarm header strip (S6) shared by every tab of the Swarm panel.
 * Supports two densities:
 * - `full` (Overview, ~132 px): 4 compact rows (title + state + icon controls, one-line
 *   objective, member avatars/cells + inline usage meter, legend chips + undelivered wakes).
 * - `condensed` (other tabs, 44 px): one row with title, state, elapsed time, the same
 *   three icon buttons, and a chevron that expands to `full` in place.
 * Pause cause rides in the state word; no banners or Last activity line inside the header.
 */
import { useState } from "react";

import { StateGlyph, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { selectCounts, type HeaderMemberBucket } from "./fixtures/selectors";
import { formatTokens } from "./fixtures/time";
import { MemberAvatarStrip, MemberLegendBar } from "./member-strip";
import {
  swarmLifecycleSignal,
  type EarlierSwarmRef,
  type SwarmMember,
  type SwarmSnapshot,
} from "./model";
import { HeaderIconControls, SwarmTitleControl } from "./swarm-header-controls";
import { PinnedElapsed } from "./swarm-time";
import { UsageMeter } from "./usage-meter";

export type SwarmHeaderDensity = "full" | "condensed";

export interface SwarmHeaderProps {
  swarm: SwarmSnapshot;
  density?: SwarmHeaderDensity;
  selectedBucket?: HeaderMemberBucket | null;
  onSelectBucket?: (bucket: HeaderMemberBucket | null) => void;
  onSelectMember?: (member: SwarmMember) => void;
  onPauseToggle?: () => void;
  onMessageEveryone?: () => void;
  onStopSwarm?: () => void;
  onFinishSwarm?: () => void;
  onOpenLimits?: () => void;
  onOpenWakes?: () => void;
  onSelectEarlierSwarm?: (earlier: EarlierSwarmRef) => void;
  readOnlyEarlier?: boolean;
}

function headerStateWord(swarm: SwarmSnapshot, baseWord: string): string {
  if (swarm.state !== "paused") return baseWord;
  if (swarm.pauseCause === "limit_reached") return "Paused: limit reached";
  if (swarm.pauseCause === "lead_stopped") return "Paused: lead stopped";
  return "Paused by you";
}

function displayTitleFor(swarm: SwarmSnapshot): string {
  if (swarm.hasPlan) return swarm.title;
  return swarm.objective.length > 60 ? `${swarm.objective.slice(0, 59)}…` : swarm.objective;
}

function SwarmHeaderState({ swarm }: { swarm: SwarmSnapshot }) {
  const signal = swarmLifecycleSignal(swarm.state);
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1 text-micro tabular-nums",
        signal.tone === "destructive" ? "text-destructive" : "text-muted-foreground"
      )}
      data-testid="swarm-header-state"
    >
      <StateGlyph size="sm" state={signal.glyph} still={swarm.state !== "open"} />
      <span className="max-w-44 truncate font-medium">{headerStateWord(swarm, signal.word)}</span>
      <span aria-hidden="true" className="text-subtle">
        ·
      </span>
      <PinnedElapsed className="text-subtle" endIso={swarm.finishedAt} iso={swarm.startedAt} />
    </span>
  );
}

function FinishedHeaderSummary({ swarm }: { swarm: SwarmSnapshot }) {
  const counts = selectCounts(swarm);
  return (
    <div className="flex flex-col gap-1 pt-0.5 text-micro text-muted-foreground">
      {swarm.finalSummary ? (
        <p className="m-0 line-clamp-2 text-small-body leading-snug text-fg">
          {swarm.finalSummary}
        </p>
      ) : null}
      <span className="text-subtle tabular-nums">
        {counts.assignmentsFinished} of {counts.assignmentsTotal} assignments finished ·{" "}
        {counts.retired} members retired · {formatTokens(swarm.usage.totalTokens)} tokens
      </span>
    </div>
  );
}

function LiveHeaderRows({
  swarm,
  selectedBucket,
  onSelectBucket,
  onSelectMember,
  onOpenWakes,
}: Pick<SwarmHeaderProps, "swarm" | "onSelectBucket" | "onSelectMember" | "onOpenWakes"> & {
  selectedBucket: HeaderMemberBucket | null;
}) {
  const counts = selectCounts(swarm);
  const undeliveredWakes = swarm.wakes.refused + swarm.wakes.lost;
  return (
    <>
      <div className="flex min-h-6 flex-wrap items-center justify-between gap-x-3 gap-y-1.5">
        <MemberAvatarStrip
          members={swarm.members}
          onSelectMember={onSelectMember}
          paused={swarm.state === "paused"}
          retiredCount={counts.retired}
          selectedBucket={selectedBucket}
        />
        <UsageMeter spendLimitTokens={swarm.limits.spendTokens} usage={swarm.usage} />
      </div>

      <div className="flex min-h-6 flex-wrap items-center justify-between gap-x-2 gap-y-1">
        <MemberLegendBar
          members={swarm.members}
          onSelectBucket={onSelectBucket}
          selectedBucket={selectedBucket}
        />
        {undeliveredWakes > 0 ? (
          <button
            className="ml-auto shrink-0 text-micro text-subtle underline decoration-line-strong underline-offset-3 transition-colors hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
            data-testid="swarm-wakes-not-delivered"
            onClick={onOpenWakes}
            type="button"
          >
            {undeliveredWakes} {undeliveredWakes === 1 ? "wake" : "wakes"} not delivered
          </button>
        ) : null}
      </div>
    </>
  );
}

export function SwarmHeader({
  swarm,
  density = "full",
  selectedBucket = null,
  onSelectBucket,
  onSelectMember,
  onPauseToggle,
  onMessageEveryone,
  onStopSwarm,
  onFinishSwarm,
  onOpenLimits,
  onOpenWakes,
  onSelectEarlierSwarm,
  readOnlyEarlier = false,
}: SwarmHeaderProps) {
  const [expanded, setExpanded] = useState(false);
  const displayTitle = displayTitleFor(swarm);
  const isFinished = swarm.state === "finished" || readOnlyEarlier;
  const isCondensed = density === "condensed" && !expanded;
  const stateMeta = <SwarmHeaderState swarm={swarm} />;

  const controls = (
    <HeaderIconControls
      expanded={expanded}
      isFinished={isFinished}
      onFinishSwarm={onFinishSwarm}
      onMessageEveryone={onMessageEveryone}
      onOpenLimits={onOpenLimits}
      onPauseToggle={onPauseToggle}
      onStopSwarm={onStopSwarm}
      onToggleExpanded={() => setExpanded(prev => !prev)}
      showExpandToggle={density === "condensed"}
      swarm={swarm}
    />
  );

  if (isCondensed) {
    return (
      <header className="@container/swarm-header" data-density="condensed" data-slot="swarm-header">
        <div className="flex h-11 items-center gap-2 px-4 @max-[420px]/swarm-header:gap-1.5 @max-[420px]/swarm-header:px-3">
          <div className="flex min-w-0 flex-1 items-center gap-2 @max-[420px]/swarm-header:gap-1.5">
            <SwarmTitleControl
              earlierSwarms={swarm.earlierSwarms}
              onSelectEarlier={onSelectEarlierSwarm}
              title={displayTitle}
            />
            {stateMeta}
          </div>
          {controls}
        </div>
      </header>
    );
  }

  return (
    <header className="@container/swarm-header" data-density="full" data-slot="swarm-header">
      <div className="flex flex-col gap-1.5 px-4 py-2.5 @max-[420px]/swarm-header:px-3">
        <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-0.5 @[420px]/swarm-header:flex @[420px]/swarm-header:h-7">
          <div className="col-start-1 row-start-1 flex min-w-0 items-center @[420px]/swarm-header:contents">
            <SwarmTitleControl
              earlierSwarms={swarm.earlierSwarms}
              onSelectEarlier={onSelectEarlierSwarm}
              title={displayTitle}
            />
          </div>
          <div className="col-span-2 row-start-2 flex h-4.5 shrink-0 items-center @[420px]/swarm-header:h-auto">
            {stateMeta}
          </div>
          <div className="col-start-2 row-start-1 flex shrink-0 items-center @[420px]/swarm-header:ml-auto">
            {controls}
          </div>
        </div>

        <p className="m-0 flex h-4.5 min-w-0 text-small-body leading-4.5 text-muted-foreground">
          <Tooltip>
            <TooltipTrigger
              render={
                <button
                  className="min-w-0 cursor-default truncate text-left focus-visible:shadow-focus-ring focus-visible:outline-none"
                  type="button"
                />
              }
            >
              {swarm.hasPlan ? swarm.objective : "No plan recorded yet."}
            </TooltipTrigger>
            <TooltipContent className="max-w-80 whitespace-normal">
              {swarm.objective}
            </TooltipContent>
          </Tooltip>
        </p>

        {isFinished ? (
          <FinishedHeaderSummary swarm={swarm} />
        ) : (
          <LiveHeaderRows
            onOpenWakes={onOpenWakes}
            onSelectBucket={onSelectBucket}
            onSelectMember={onSelectMember}
            selectedBucket={selectedBucket}
            swarm={swarm}
          />
        )}
      </div>
    </header>
  );
}
