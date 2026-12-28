import { useLocale } from "@compozy/i18n/react";
import { cn, StateGlyph } from "@compozy/ui";
import {
  Circle,
  CircleHelp,
  CircleMinus,
  Hand,
  Hourglass,
  OctagonX,
  RotateCcw,
  type LucideIcon,
} from "@compozy/ui/icons";

import type { WorkState } from "../../../lib/team-run/types";
import { WORK_STATE_LOOK, memberStateWord } from "../../../lib/team-run/work-state";

/** The states whose glyph is an icon. The other two are the ring and the check of `StateGlyph`. */
const STATE_ICON: Partial<Record<WorkState, LucideIcon>> = {
  needs_you: Hand,
  failed: OctagonX,
  waiting: Hourglass,
  idle: Circle,
  ready: Circle,
  closed: CircleMinus,
  restarting: RotateCcw,
  unknown: CircleHelp,
};

export interface StateMarkProps {
  state: WorkState;
  /** Set it where the glyph stands without its word. */
  label?: string;
  /** Turns the ring of a working member. Use it only while the swarm works. */
  live?: boolean;
  className?: string;
}

/** The state of a member as a glyph. Blue turns while work runs, and amber is only for the user. */
export function StateMark({ state, label, live = false, className }: StateMarkProps) {
  const { ink } = WORK_STATE_LOOK[state];
  const Icon = STATE_ICON[state];
  if (Icon) {
    return (
      <Icon
        aria-hidden={label ? undefined : "true"}
        aria-label={label}
        className={cn("size-3.5 shrink-0", ink, className)}
        role={label ? "img" : undefined}
      />
    );
  }
  return (
    <StateGlyph
      className={cn("shrink-0", ink, className)}
      label={label}
      state={state === "finished" ? "done" : "running"}
      still={!live}
    />
  );
}

export interface StateBadgeProps {
  state: WorkState;
  /** The words of the program for an unknown state. */
  text?: string;
  live?: boolean;
  className?: string;
}

/** The glyph with its word on a tint. */
export function StateBadge({ state, text, live, className }: StateBadgeProps) {
  const locale = useLocale();
  return (
    <span
      className={cn(
        "inline-flex h-6 shrink-0 items-center gap-1.5 rounded-sm px-2 text-meta font-medium",
        WORK_STATE_LOOK[state].badge,
        className
      )}
    >
      <StateMark live={live} state={state} />
      {memberStateWord(state, locale, text)}
    </span>
  );
}
