/**
 * Two-band member grid for high-volume rosters (e.g. 86 members: 4 live + 82 retired),
 * ported from AffectUI `fan-out-grid-clean.tsx`:
 * - Band 1 ("Live"): 28 px `AgentAvatar` tiles with bottom-right `StateGlyph` (neutral selection ring).
 * - Band 2 ("Previous members (N)"): compact 10 px cells with monochrome data-viz fill (`bg-viz-other`)
 *   that reads cleanly in both light and dark themes.
 * - Single filter legend lives in `MembersToolbar` (no duplicate legend under the grid).
 * - Pinned preview truncates member name while keeping the state word and "· Pinned" unclipped.
 */
import { ArrowUpRight } from "@compozy/ui/icons";
import { useId } from "react";

import {
  Button,
  Eyebrow,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { swarmMemberSignal, type SwarmMember } from "../model";
import { useFanoutGrid } from "./hooks/use-fanout-grid";
import {
  gridBucketOf,
  rosterActivityLine,
  sortMembersByUrgency,
  type GridFilterBucket,
} from "./roster-model";

export interface MemberGridViewProps {
  members: readonly SwarmMember[];
  filter?: GridFilterBucket | null;
  onInspectMember: (member: SwarmMember) => void;
}

function MemberPreviewStrip({
  member,
  pinned,
  onInspect,
}: {
  member: SwarmMember;
  pinned: boolean;
  onInspect: (member: SwarmMember) => void;
}) {
  const signal = swarmMemberSignal(member.state, member.waitingOn);
  const stepText = rosterActivityLine(member);

  return (
    <div
      className="flex items-start gap-2.5 border-t border-line pt-3"
      data-slot="swarm-grid-preview"
      data-testid="member-grid-preview"
    >
      <AgentAvatar
        appearance={{ avatar: "generated", seed: member.name }}
        label={member.name}
        quietIdle
        size={28}
        state="idle"
        still
      />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <div className="flex min-w-0 items-center gap-1.5">
          <Tooltip>
            <TooltipTrigger
              render={
                <button
                  className="min-w-0 flex-1 cursor-default truncate text-left text-small-body font-medium text-fg-strong outline-none focus-visible:shadow-focus-ring"
                  type="button"
                />
              }
            >
              {member.name}
            </TooltipTrigger>
            <TooltipContent className="max-w-72 whitespace-normal">
              <span className="font-medium break-all">{member.name}</span>
            </TooltipContent>
          </Tooltip>
          <StateGlyph
            className="shrink-0"
            size="sm"
            state={signal.glyph}
            still={member.state !== "working"}
          />
          <span className="shrink-0 whitespace-nowrap text-micro text-muted-foreground">
            {signal.word}
          </span>
          {pinned ? (
            <span className="shrink-0 whitespace-nowrap text-micro text-subtle">· Pinned</span>
          ) : null}
        </div>

        <p className="m-0 truncate text-meta leading-snug text-muted-foreground">{stepText}</p>

        <p className="m-0 truncate text-micro text-subtle tabular-nums">
          {member.model} · {member.elapsedLabel}
          {member.branch ? (
            <>
              {" · "}
              <span className="font-mono">{member.branch.name}</span>
            </>
          ) : null}
        </p>
      </div>
      <Button
        className="shrink-0"
        data-testid="member-grid-inspect"
        onClick={() => onInspect(member)}
        size="xs"
        type="button"
        variant="secondary"
      >
        Inspect
        <ArrowUpRight aria-hidden="true" className="size-3" />
      </Button>
    </div>
  );
}

/** Each cell button owns grid keys, so arrow, Enter, Space, and Escape act only on cells. */
export function MemberGridView({ members, filter = null, onInspectMember }: MemberGridViewProps) {
  const helpId = useId();
  const liveMembers = sortMembersByUrgency(members.filter(m => !m.retired));
  const retiredMembers = members.filter(m => m.retired);
  const ordered = [...liveMembers, ...retiredMembers];

  const grid = useFanoutGrid({
    members: ordered,
    initialPinnedId: ordered[0]?.id ?? null,
  });

  return (
    <div
      className="flex flex-col gap-3 px-4 py-3"
      data-slot="swarm-member-grid"
      data-testid="member-grid-view"
      onMouseLeave={() => grid.setHoveredIndex(null)}
    >
      <p className="sr-only" id={helpId}>
        Use arrow keys to move across members, Enter or Space to pin selection, and Escape to clear.
      </p>

      {liveMembers.length > 0 ? (
        <section aria-label="Live members" className="flex flex-col gap-2">
          <div className="flex items-center justify-between gap-2">
            <Eyebrow className="text-muted-foreground">Live</Eyebrow>
            <span className="text-micro text-subtle tabular-nums">{liveMembers.length}</span>
          </div>

          <div
            aria-describedby={helpId}
            aria-label={`${liveMembers.length} live swarm members`}
            className="flex flex-wrap items-center gap-2"
            data-testid="member-grid-live-cells"
            role="group"
          >
            {liveMembers.map((member, index) => {
              const bucket = gridBucketOf(member);
              const signal = swarmMemberSignal(member.state, member.waitingOn);
              const isDimmed = filter !== null && filter !== bucket;
              const isActive = grid.activeIndex === index;
              const isPinned = grid.pinnedId === member.id;

              return (
                <Tooltip key={member.id}>
                  <TooltipTrigger
                    render={
                      <button
                        aria-label={`${member.name}: ${signal.word}`}
                        aria-pressed={isPinned}
                        className={cn(
                          "relative grid size-9 shrink-0 place-items-center rounded-md border border-transparent outline-none",
                          "transition-[opacity,transform,background-color] duration-fast ease-out motion-reduce:transition-none",
                          "hover:bg-surface-2 focus-visible:shadow-focus-ring",
                          isActive && "border-line-strong bg-surface-2",
                          isPinned && "border-fg-strong bg-selected ring-1 ring-fg-strong",
                          isDimmed && "opacity-25"
                        )}
                        data-bucket={bucket}
                        data-member={member.name}
                        data-pinned={isPinned || undefined}
                        onClick={() => grid.togglePin(index)}
                        onFocus={() => grid.setFocusedIndex(index)}
                        onKeyDown={grid.handleGridKeyDown}
                        onMouseEnter={() => grid.setHoveredIndex(index)}
                        ref={grid.registerCell(member.id)}
                        tabIndex={grid.activeIndex === index ? 0 : -1}
                        type="button"
                      />
                    }
                  >
                    <AgentAvatar
                      appearance={{ avatar: "generated", seed: member.name }}
                      label={member.name}
                      quietIdle
                      size={28}
                      state="idle"
                      still
                    />
                    <span
                      aria-hidden="true"
                      className="pointer-events-none absolute right-0 bottom-0 grid size-3.5 place-items-center rounded-full bg-canvas ring-2 ring-canvas"
                    >
                      <StateGlyph
                        size="sm"
                        state={signal.glyph}
                        still={member.state !== "working"}
                      />
                    </span>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">
                    <span className="font-medium text-fg-strong">{member.name}</span>
                    <span className="text-muted-foreground"> · {signal.word}</span>
                  </TooltipContent>
                </Tooltip>
              );
            })}
          </div>
        </section>
      ) : null}

      {retiredMembers.length > 0 ? (
        <section
          aria-label={`Previous members (${retiredMembers.length})`}
          className={cn(
            "flex flex-col gap-2",
            liveMembers.length > 0 && "border-t border-line pt-3"
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <Eyebrow className="text-muted-foreground">
              Previous members ({retiredMembers.length})
            </Eyebrow>
          </div>

          <div
            aria-describedby={helpId}
            aria-label={`${retiredMembers.length} previous swarm members`}
            className="grid grid-cols-[repeat(auto-fill,10px)] gap-1"
            data-testid="member-grid-previous-cells"
            role="group"
          >
            {retiredMembers.map((member, offset) => {
              const index = liveMembers.length + offset;
              const isDimmed = filter !== null && filter !== "retired";
              const isActive = grid.activeIndex === index;
              const isPinned = grid.pinnedId === member.id;

              return (
                <button
                  aria-label={`${member.name}: Retired`}
                  aria-pressed={isPinned}
                  className={cn(
                    "size-2.5 rounded-xxs border border-transparent bg-viz-other outline-none",
                    "transition-[opacity,transform] duration-fast ease-out motion-reduce:transition-none",
                    "hover:z-10 hover:scale-125 focus-visible:z-10 focus-visible:scale-125 focus-visible:shadow-focus-ring",
                    member.branch?.keptReason && "bg-viz-line",
                    isActive && "z-10 scale-125 border-fg-strong",
                    isPinned && "ring-2 ring-fg-strong",
                    isDimmed && "opacity-20"
                  )}
                  data-bucket="retired"
                  data-member={member.name}
                  data-pinned={isPinned || undefined}
                  key={member.id}
                  onClick={() => grid.togglePin(index)}
                  onFocus={() => grid.setFocusedIndex(index)}
                  onKeyDown={grid.handleGridKeyDown}
                  onMouseEnter={() => grid.setHoveredIndex(index)}
                  ref={grid.registerCell(member.id)}
                  tabIndex={grid.activeIndex === index ? 0 : -1}
                  type="button"
                />
              );
            })}
          </div>
        </section>
      ) : null}

      {grid.activeMember ? (
        <MemberPreviewStrip
          member={grid.activeMember}
          onInspect={onInspectMember}
          pinned={grid.pinnedId === grid.activeMember.id}
        />
      ) : null}
    </div>
  );
}
