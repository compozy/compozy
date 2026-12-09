/**
 * Header member strip and legend filter bar ported from AffectUI `fan-out-grid-clean.tsx`
 * and `agent-time-split-clean.tsx`.
 * - Up to 10 live members: non-overlapping 20 px `AgentAvatar`s with a 4 px gap in `_uiux.md`
 *   aggregate urgency order, bottom-right state dot with a 2 px surface ring, plus "+N retired".
 * - Above 10 live members: falls back to neutral state cells.
 * - Legend counts render as compact filter chips with strict plural agreement.
 */
import "./swarm.css";

import { useReducedMotionConfig } from "motion/react";

import { Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { memberHeaderBucket, type HeaderMemberBucket } from "./fixtures/selectors";
import {
  SWARM_MEMBER_STATE_ORDER,
  swarmMemberSignal,
  type SwarmMember,
} from "./model";
import { NumberTicker } from "./number-ticker";

export interface MemberStripProps {
  members: readonly SwarmMember[];
  retiredCount: number;
  selectedBucket: HeaderMemberBucket | null;
  onSelectBucket?: (bucket: HeaderMemberBucket | null) => void;
  onSelectMember?: (member: SwarmMember) => void;
  paused?: boolean;
}

const AVATAR_FALLBACK_LIMIT = 10;

const BUCKET_ORDER: readonly HeaderMemberBucket[] = [
  "needs_you",
  "failed",
  "working",
  "waiting",
  "standing_by",
];

const BUCKET_META: Record<
  HeaderMemberBucket,
  { cellClass: string; dotClass: string; label: (count: number) => string }
> = {
  needs_you: {
    cellClass: "bg-fg-2 border-fg-2",
    dotClass: "bg-fg-2",
    label: count => (count === 1 ? "needs you" : "need you"),
  },
  failed: {
    cellClass: "bg-destructive border-destructive",
    dotClass: "bg-destructive",
    label: () => "failed",
  },
  working: {
    cellClass: "bg-success border-success",
    dotClass: "bg-success",
    label: () => "working",
  },
  waiting: {
    cellClass: "bg-indicator border-indicator",
    dotClass: "bg-indicator",
    label: () => "waiting",
  },
  standing_by: {
    cellClass: "bg-canvas border-indicator",
    dotClass: "border-[1.5px] border-indicator bg-canvas",
    label: () => "standing by",
  },
};

function sortMembersByUrgency(members: readonly SwarmMember[]): SwarmMember[] {
  const rank = new Map(SWARM_MEMBER_STATE_ORDER.map((state, idx) => [state, idx]));
  return [...members].sort(
    (a, b) => (rank.get(a.state) ?? 99) - (rank.get(b.state) ?? 99)
  );
}

/** Row-3 left piece: non-overlapping 20 px avatars (4 px gap) or cells (> 10), plus "+N retired". */
export function MemberAvatarStrip({
  members,
  retiredCount,
  selectedBucket,
  onSelectMember,
  paused = false,
}: Omit<MemberStripProps, "onSelectBucket">) {
  const reduced = useReducedMotionConfig() ?? false;
  const live = sortMembersByUrgency(members.filter(member => !member.retired));

  if (live.length === 0 && retiredCount === 0) {
    return (
      <span className="text-micro text-subtle" data-slot="swarm-member-strip">
        No members yet
      </span>
    );
  }

  const useAvatars = live.length <= AVATAR_FALLBACK_LIMIT;

  return (
    <div
      aria-label={`${live.length} live ${live.length === 1 ? "member" : "members"}`}
      className="flex max-w-full flex-wrap items-center gap-1"
      data-slot="swarm-member-strip"
      role="group"
    >
      {live.map(member => {
        const bucket = memberHeaderBucket(member);
        const signal = swarmMemberSignal(member.state, member.waitingOn);
        const dimmed = selectedBucket !== null && selectedBucket !== bucket;
        const animateRunning = bucket === "working" && !paused && !reduced;
        const dotClass = BUCKET_META[bucket].dotClass;

        return (
          <Tooltip key={member.id}>
            <TooltipTrigger
              render={
                <button
                  aria-label={`${member.name}: ${signal.word}`}
                  className={cn(
                    "relative shrink-0 outline-none transition-[opacity,transform] duration-fast ease-out motion-reduce:transition-none",
                    "focus-visible:shadow-focus-ring",
                    useAvatars
                      ? "grid size-5 place-items-center rounded-full hover:scale-110 focus-visible:scale-110"
                      : cn(
                          "h-3 w-3 overflow-hidden rounded-xxs border hover:scale-125 focus-visible:scale-125",
                          BUCKET_META[bucket].cellClass
                        ),
                    dimmed && "opacity-25"
                  )}
                  data-bucket={bucket}
                  data-testid={`header-member-${member.name}`}
                  onClick={() => onSelectMember?.(member)}
                  type="button"
                />
              }
            >
              {useAvatars ? (
                <>
                  <span className="grid size-5 place-items-center overflow-hidden rounded-full">
                    <AgentAvatar
                      appearance={{ avatar: "generated", seed: member.name }}
                      label={member.name}
                      quietIdle
                      size={20}
                      state="idle"
                      still
                    />
                  </span>
                  {dotClass ? (
                    <span
                      aria-hidden="true"
                      className={cn(
                        "pointer-events-none absolute right-0 bottom-0 size-1.5 rounded-full ring-2 ring-canvas",
                        dotClass
                      )}
                      data-slot="member-avatar-dot"
                    />
                  ) : null}
                </>
              ) : animateRunning ? (
                <span
                  aria-hidden="true"
                  className="swarm-running-sheen pointer-events-none absolute inset-y-0 left-0 w-1.5 bg-canvas/45"
                />
              ) : null}
            </TooltipTrigger>
            <TooltipContent side="bottom">
              <div className="flex max-w-60 flex-col gap-0.5">
                <span className="font-medium text-fg-strong">
                  {member.name} · {signal.word}
                </span>
                <span className="text-micro text-muted-foreground">{member.statusLine}</span>
              </div>
            </TooltipContent>
          </Tooltip>
        );
      })}

      {retiredCount > 0 ? (
        <span className="ml-1 shrink-0 text-micro text-subtle tabular-nums">
          +{retiredCount} retired
        </span>
      ) : null}
    </div>
  );
}

/** Row-4 left piece: clickable legend filter chips with plural-correct counts. */
export function MemberLegendBar({
  members,
  selectedBucket,
  onSelectBucket,
}: Pick<MemberStripProps, "members" | "selectedBucket" | "onSelectBucket">) {
  const live = members.filter(member => !member.retired);
  const counts: Record<HeaderMemberBucket, number> = {
    needs_you: 0,
    failed: 0,
    working: 0,
    waiting: 0,
    standing_by: 0,
  };
  for (const member of live) counts[memberHeaderBucket(member)] += 1;

  if (live.length === 0) return null;

  const activeBuckets = BUCKET_ORDER.filter(bucket => counts[bucket] > 0);

  return (
    <div
      aria-label="Filter by member state"
      className={cn(
        "flex min-w-0 flex-wrap items-center gap-x-1 gap-y-0.5 @max-[420px]/swarm-header:gap-x-0.5",
        activeBuckets.length >= 5 &&
          "@max-[380px]/swarm-header:grid @max-[380px]/swarm-header:w-full @max-[380px]/swarm-header:grid-cols-3",
        activeBuckets.length === 4 &&
          "@max-[310px]/swarm-header:grid @max-[310px]/swarm-header:w-full @max-[310px]/swarm-header:grid-cols-2"
      )}
      data-slot="swarm-member-legend"
      role="group"
    >
      {activeBuckets.map(bucket => {
        const count = counts[bucket];
        const active = selectedBucket === bucket;
        const faded = selectedBucket !== null && !active;
        return (
          <button
            aria-pressed={active}
            className={cn(
              "inline-flex h-5.5 shrink-0 items-center gap-1 rounded-sm px-1 text-micro text-muted-foreground outline-none tabular-nums",
              "transition-opacity duration-fast ease-out motion-reduce:transition-none",
              "hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring",
              active && "bg-selected text-fg-strong",
              faded && "opacity-45"
            )}
            data-testid={`member-strip-filter-${bucket}`}
            key={bucket}
            onClick={() => onSelectBucket?.(active ? null : bucket)}
            type="button"
          >
            <span
              aria-hidden="true"
              className={cn("size-1.5 shrink-0 rounded-pill", BUCKET_META[bucket].dotClass)}
            />
            <span className="whitespace-nowrap">
              <NumberTicker className="font-medium text-fg" value={count} />{" "}
              {BUCKET_META[bucket].label(count)}
            </span>
          </button>
        );
      })}
    </div>
  );
}

/** Convenience stack for callers that want avatars + legend together. */
export function MemberStrip(props: MemberStripProps) {
  return (
    <div className="flex flex-col gap-1.5">
      <MemberAvatarStrip {...props} />
      <MemberLegendBar
        members={props.members}
        onSelectBucket={props.onSelectBucket}
        selectedBucket={props.selectedBucket}
      />
    </div>
  );
}
