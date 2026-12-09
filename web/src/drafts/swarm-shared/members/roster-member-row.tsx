/**
 * Fixed 40 px member roster row combining `SUBAGENT_ROSTER_ROW_FRAME`, Worqio `StatusLine`
 * single-line responsiveness, AffectUI `agent-crew-clean.tsx` resting step-back, and
 * `agent-tree-clean.tsx` "+N" helper fold toggle.
 * - One state mark per row: `StateGlyph` carries semantic tone; avatar carries no state dot.
 * - Section-scoped state word: omitted under single-state section headers; kept for Lead,
 *   "Idle" under Standing by, and inside combined "Failed and stuck".
 * - One consistent fold chip format (`+N`) in both folded and open states.
 */
import { ChevronDown, ChevronRight } from "@compozy/ui/icons";

import { StateGlyph, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import {
  SUBAGENT_ROSTER_MAIN_FRAME,
  SUBAGENT_ROSTER_ROW_FRAME,
} from "@/systems/session/components/subagents/subagent-roster-frame";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { swarmMemberSignal, type SwarmMember } from "../model";
import { MemberActionsMenu, type MemberActionHandlers } from "./member-actions-menu";
import { formatHelperCount, rosterActivityLine } from "./roster-model";

export interface HelperFoldSpec {
  count: number;
  folded: boolean;
  onToggle: () => void;
}

export interface RosterMemberRowProps {
  member: SwarmMember;
  rowDensity?: "member" | "helper";
  /** State word printed beside the glyph; pass `null` when the section header already names the state. */
  stateLabel?: string | null;
  selected?: boolean;
  surfacedHelper?: boolean;
  helperFold?: HelperFoldSpec;
  onSelect: (member: SwarmMember) => void;
  actions: MemberActionHandlers;
}

function HelperFoldChip({
  parentName,
  fold,
}: {
  parentName: string;
  fold: HelperFoldSpec;
}) {
  return (
    <button
      aria-expanded={!fold.folded}
      aria-label={
        fold.folded
          ? `Show ${formatHelperCount(fold.count)} of ${parentName}`
          : `Fold ${formatHelperCount(fold.count)} of ${parentName}`
      }
      className={cn(
        "inline-flex h-5 shrink-0 items-center gap-0.5 rounded-pill border border-line bg-surface-2 px-1.5 text-micro font-medium text-muted-foreground tabular-nums outline-none",
        "transition-colors duration-fast ease-out motion-reduce:transition-none",
        "hover:border-line-strong hover:text-fg-strong focus-visible:shadow-focus-ring"
      )}
      data-testid={`member-helpers-fold-${parentName}`}
      onClick={event => {
        event.stopPropagation();
        fold.onToggle();
      }}
      type="button"
    >
      <span>+{fold.count}</span>
      {fold.folded ? (
        <ChevronRight aria-hidden="true" className="size-2.5" />
      ) : (
        <ChevronDown aria-hidden="true" className="size-2.5" />
      )}
    </button>
  );
}

export function RosterMemberRow({
  member,
  rowDensity = "member",
  stateLabel,
  selected = false,
  surfacedHelper = false,
  helperFold,
  onSelect,
  actions,
}: RosterMemberRowProps) {
  const signal = swarmMemberSignal(member.state, member.waitingOn);
  const resting = member.state === "standing_by" || member.retired;
  const isHelperRow = rowDensity === "helper";
  const activityLine = rosterActivityLine(member);
  const visibleStateWord = stateLabel === undefined ? signal.word : stateLabel;

  return (
    <div
      className={cn(
        "@container/row min-w-0",
        SUBAGENT_ROSTER_ROW_FRAME,
        "h-10 items-center",
        selected && "bg-selected",
        resting && "text-muted-foreground"
      )}
      data-member={member.name}
      data-rest={resting || undefined}
      data-selected={selected || undefined}
      data-slot="swarm-roster-row"
    >
      <Tooltip>
        <TooltipTrigger
          render={
            <button
              aria-label={`${member.name}: ${signal.word}. ${activityLine}`}
              aria-pressed={selected}
              className={cn(
                SUBAGENT_ROSTER_MAIN_FRAME,
                isHelperRow
                  ? "h-10 min-h-0 grid-cols-[20px_minmax(0,1fr)] items-center gap-2 py-0"
                  : "h-10 min-h-0 grid-cols-[24px_minmax(0,1fr)] items-center gap-2.5 py-0"
              )}
              data-testid={`member-row-${member.name}`}
              onClick={() => onSelect(member)}
              type="button"
            />
          }
        >
          <AgentAvatar
            appearance={{ avatar: "generated", seed: member.name }}
            label={member.name}
            quietIdle
            size={isHelperRow ? 20 : 24}
            state="idle"
            still
          />

          <span className="flex min-w-0 flex-col">
            <span className="flex min-w-0 items-center gap-1.5 leading-tight">
              <span
                className={cn(
                  "min-w-0 flex-[0_1_auto] truncate text-small-body font-medium",
                  resting ? "text-fg" : "text-fg-strong"
                )}
              >
                {member.name}
              </span>
              <StateGlyph
                className="shrink-0"
                size="sm"
                state={signal.glyph}
                still={member.state !== "working"}
              />
              {visibleStateWord ? (
                <span className="min-w-0 flex-[0_9999_auto] truncate text-micro text-muted-foreground">
                  {visibleStateWord}
                </span>
              ) : null}
              {member.rateLimited ? (
                <span className="min-w-0 flex-[0_9999_auto] truncate text-micro text-subtle">
                  · Rate limited
                </span>
              ) : null}
              {surfacedHelper && member.helperOf ? (
                <span className="hidden min-w-0 flex-[0_9999_auto] truncate text-micro text-subtle @[400px]/row:inline">
                  · helper of {member.helperOf}
                </span>
              ) : null}
            </span>

            <span className="flex min-w-0 items-center gap-1.5 text-meta leading-tight text-muted-foreground">
              <span className="min-w-0 flex-1 truncate">{activityLine}</span>
              <span className="hidden shrink-0 text-micro text-subtle @[460px]/row:inline">
                {member.model}
              </span>
            </span>
          </span>
        </TooltipTrigger>
        <TooltipContent className="max-w-72 whitespace-normal" side="top">
          <div className="flex flex-col gap-0.5">
            <span className="font-medium text-fg-strong break-all">{member.name}</span>
            <span className="text-micro text-muted-foreground">{signal.word}</span>
            <span className="text-micro text-subtle">
              {member.assignmentTitle} · {member.model}
            </span>
          </div>
        </TooltipContent>
      </Tooltip>

      <div className="flex shrink-0 items-center gap-1.5">
        {helperFold && helperFold.count > 0 ? (
          <HelperFoldChip fold={helperFold} parentName={member.name} />
        ) : null}
        <span className="text-micro text-subtle tabular-nums">{member.elapsedLabel}</span>
        <MemberActionsMenu handlers={actions} member={member} />
      </div>
    </div>
  );
}
