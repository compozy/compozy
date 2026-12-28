/** Paint and glyph of each work state (`_uiux.md` "Signal & state mapping"). */
import type { AgentAvatarState } from "@compozy/client-core/identity";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_overview";

import type { TeamMember, WorkState } from "./types";

/** Waits are hatched everywhere: bars, lanes and legends. The ink follows the text color. */
export const TEAM_HATCH_CLASS =
  "bg-[repeating-linear-gradient(-45deg,color-mix(in_srgb,currentColor_70%,transparent)_0_1.5px,transparent_1.5px_5px)]";

export interface WorkStateLook {
  avatar: AgentAvatarState;
  /** Solid paint of a bar segment. */
  segment: string;
  /** Ink of the glyph. Live work is blue in this panel, so it never reads as done. */
  ink: string;
  badge: string;
}

export const WORK_STATE_LOOK: Record<WorkState, WorkStateLook> = {
  needs_you: {
    avatar: "needs-you",
    segment: "bg-attn",
    ink: "text-attn",
    badge: "bg-attn-tint text-attn",
  },
  failed: {
    avatar: "failed",
    segment: "bg-destructive",
    ink: "text-destructive",
    badge: "bg-destructive-tint text-destructive",
  },
  working: {
    avatar: "working",
    segment: "bg-brand",
    ink: "text-brand-strong",
    badge: "bg-brand-tint text-brand-strong",
  },
  waiting: {
    avatar: "paused",
    segment: `${TEAM_HATCH_CLASS} bg-surface-2 text-indicator`,
    ink: "text-muted-foreground",
    badge: "bg-surface-2 text-fg-2",
  },
  idle: {
    avatar: "paused",
    segment: "bg-brand/15 ring-1 ring-brand/40 ring-inset",
    ink: "text-subtle",
    badge: "bg-surface-2 text-fg-2",
  },
  restarting: {
    avatar: "paused",
    segment: "bg-surface-2 ring-1 ring-line-strong ring-inset",
    ink: "text-muted-foreground",
    badge: "bg-surface-2 text-fg-2",
  },
  unknown: {
    avatar: "idle",
    segment: "bg-surface-2 ring-1 ring-line-strong ring-inset",
    ink: "text-subtle",
    badge: "bg-surface-2 text-fg-2",
  },
  finished: {
    avatar: "idle",
    segment: "bg-success",
    ink: "text-success",
    badge: "bg-success-tint text-success",
  },
  closed: {
    avatar: "idle",
    segment: "bg-indicator",
    ink: "text-subtle",
    badge: "bg-surface-2 text-muted-foreground",
  },
  ready: {
    avatar: "idle",
    segment: "bg-surface-2",
    ink: "text-faint",
    badge: "bg-surface-2 text-muted-foreground",
  },
};

/** Order of need: what the operator must see first. */
export const WORK_STATE_ORDER: readonly WorkState[] = [
  "needs_you",
  "failed",
  "working",
  "waiting",
  "restarting",
  "unknown",
  "idle",
  "ready",
  "finished",
  "closed",
];

const STATE_WORD: Record<WorkState, (locale: Locale) => string> = {
  needs_you: locale => m.swarm_overview_state_needs_you({}, { locale }),
  failed: locale => m.swarm_overview_state_failed({}, { locale }),
  working: locale => m.swarm_overview_state_working({}, { locale }),
  waiting: locale => m.swarm_overview_state_waiting({}, { locale }),
  idle: locale => m.swarm_overview_state_idle({}, { locale }),
  ready: locale => m.swarm_overview_state_ready({}, { locale }),
  finished: locale => m.swarm_overview_state_finished({}, { locale }),
  closed: locale => m.swarm_overview_state_closed({}, { locale }),
  restarting: locale => m.swarm_overview_state_restarting({}, { locale }),
  unknown: locale => m.swarm_overview_state_unknown({}, { locale }),
};

/** The state word of a task. `text` has the words of the program for an unknown state. */
export function workStateWord(state: WorkState, locale: Locale, text?: string): string {
  return (state === "unknown" && text) || STATE_WORD[state](locale);
}

/** The state word of a member. Some languages use another form for a member than for a task. */
export function memberStateWord(state: WorkState, locale: Locale, text?: string): string {
  if (state === "finished") return m.swarm_overview_member_state_finished({}, { locale });
  if (state === "closed") return m.swarm_overview_member_state_closed({}, { locale });
  return workStateWord(state, locale, text);
}

const STATE_LEGEND: Record<WorkState, (locale: Locale) => string> = {
  needs_you: locale => m.swarm_overview_legend_need_you({}, { locale }),
  failed: locale => m.swarm_overview_legend_failed({}, { locale }),
  working: locale => m.swarm_overview_legend_working({}, { locale }),
  waiting: locale => m.swarm_overview_legend_waiting({}, { locale }),
  idle: locale => m.swarm_overview_legend_idle({}, { locale }),
  ready: locale => m.swarm_overview_legend_ready({}, { locale }),
  finished: locale => m.swarm_overview_legend_finished({}, { locale }),
  closed: locale => m.swarm_overview_legend_closed({}, { locale }),
  restarting: locale => m.swarm_overview_legend_restarting({}, { locale }),
  unknown: locale => m.swarm_overview_legend_unknown({}, { locale }),
};

/** The states whose words are different after a count of one. */
const ONE_STATE_LEGEND: Partial<typeof STATE_LEGEND> = {
  needs_you: locale => m.swarm_overview_legend_needs_you({}, { locale }),
  failed: locale => m.swarm_overview_legend_failed_one({}, { locale }),
  ready: locale => m.swarm_overview_legend_ready_one({}, { locale }),
  finished: locale => m.swarm_overview_legend_finished_one({}, { locale }),
  closed: locale => m.swarm_overview_legend_closed_one({}, { locale }),
};

/** The words after a count of tasks, such as "3 working". */
export function workStateLegend(state: WorkState, count: number, locale: Locale): string {
  const one = count === 1 ? ONE_STATE_LEGEND[state] : undefined;
  return (one ?? STATE_LEGEND[state])(locale);
}

/** The words after a count of members, such as "1 finished". */
export function memberStateLegend(state: WorkState, count: number, locale: Locale): string {
  const one = count === 1;
  switch (state) {
    case "failed":
      return one
        ? m.swarm_overview_member_legend_failed_one({}, { locale })
        : m.swarm_overview_member_legend_failed({}, { locale });
    case "finished":
      return one
        ? m.swarm_overview_member_legend_finished_one({}, { locale })
        : m.swarm_overview_member_legend_finished({}, { locale });
    case "closed":
      return one
        ? m.swarm_overview_member_legend_closed_one({}, { locale })
        : m.swarm_overview_member_legend_closed({}, { locale });
    default:
      return workStateLegend(state, count, locale);
  }
}

/** The task ended, with or without a report. */
export function isOver(member: Pick<TeamMember, "state">): boolean {
  return member.state === "finished" || member.state === "closed";
}

export function countWorkStates(members: readonly TeamMember[]): Record<WorkState, number> {
  const counts: Record<WorkState, number> = {
    needs_you: 0,
    failed: 0,
    working: 0,
    waiting: 0,
    idle: 0,
    ready: 0,
    finished: 0,
    closed: 0,
    restarting: 0,
    unknown: 0,
  };
  for (const member of members) {
    if (member.role === "member") counts[member.state] += 1;
  }
  return counts;
}
