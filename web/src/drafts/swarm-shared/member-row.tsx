/**
 * Session-bound member row shared by Overview, Members, and Block catalog lanes.
 * Reuses `SUBAGENT_ROSTER_ROW_FRAME` and `SUBAGENT_ROSTER_MAIN_FRAME` so density
 * matches the production subagent roster. Fixed height; holds geometry on text swaps.
 */
import type { ReactNode } from "react";

import { StateGlyph, cn } from "@compozy/ui";

import {
  SUBAGENT_ROSTER_MAIN_FRAME,
  SUBAGENT_ROSTER_ROW_FRAME,
} from "@/systems/session/components/subagents/subagent-roster-frame";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { swarmMemberSignal, type SwarmMember } from "./model";

export interface MemberRowProps {
  member: SwarmMember;
  selected?: boolean;
  dimmed?: boolean;
  onSelect?: (member: SwarmMember) => void;
  trailing?: ReactNode;
  className?: string;
}

function avatarStateFor(member: SwarmMember): "working" | "needs-you" | "failed" | "idle" {
  if (member.state === "needs_answer" || member.state === "needs_approval") return "needs-you";
  if (member.state === "failed" || member.state === "stuck") return "failed";
  if (member.state === "working") return "working";
  return "idle";
}

export function MemberRow({
  member,
  selected = false,
  dimmed = false,
  onSelect,
  trailing,
  className,
}: MemberRowProps) {
  const signal = swarmMemberSignal(member.state, member.waitingOn);
  const wordClass =
    signal.tone === "attn"
      ? "text-attn"
      : signal.tone === "destructive"
        ? "text-destructive"
        : "text-muted-foreground";

  return (
    <div
      className={cn(
        SUBAGENT_ROSTER_ROW_FRAME,
        "h-12 items-center",
        selected && "bg-selected",
        dimmed && "opacity-45",
        className
      )}
      data-member={member.name}
      data-selected={selected || undefined}
      data-slot="swarm-member-row"
    >
      <button
        aria-pressed={selected}
        className={cn(SUBAGENT_ROSTER_MAIN_FRAME, "h-12 items-center py-0")}
        onClick={() => onSelect?.(member)}
        type="button"
      >
        <AgentAvatar
          appearance={{ avatar: "generated", seed: member.name }}
          label={member.name}
          quietIdle
          size={28}
          state={avatarStateFor(member)}
          still={member.state !== "working"}
        />
        <span className="flex min-w-0 flex-col gap-0.5">
          <span className="flex min-w-0 items-center gap-1.5">
            <span
              className="max-w-[32ch] min-w-0 truncate text-small-body font-medium text-fg-strong"
              title={member.name}
            >
              {member.name}
            </span>
            <StateGlyph size="sm" state={signal.glyph} still={member.state !== "working"} />
            <span className={cn("shrink-0 text-micro font-medium", wordClass)}>{signal.word}</span>
            {member.rateLimited ? (
              <span className="shrink-0 text-micro text-subtle">· Rate limited</span>
            ) : null}
          </span>
          <span
            className="min-w-0 truncate text-meta text-muted-foreground"
            title={member.statusLine}
          >
            {member.statusLine}
          </span>
        </span>
      </button>
      <div className="flex shrink-0 items-center gap-1.5">
        <span className="font-sans text-micro text-subtle tabular-nums">{member.elapsedLabel}</span>
        {trailing}
      </div>
    </div>
  );
}
