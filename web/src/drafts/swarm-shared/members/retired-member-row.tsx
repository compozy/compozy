/**
 * Flat 40 px single-line row for retired ("Previous members") rows:
 * 24 px avatar (no state dot), name with full-name tooltip, optional uncommon
 * reason ("Session deleted", "Failed", "Unmerged work"), clock time only ("12:44")
 * with full date on hover and focus (`FeedClockTime`), and a single "Open conversation"
 * button only when the session exists (no actions menu).
 */
import { ArrowUpRight } from "@compozy/ui/icons";

import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { SwarmMember } from "../model";
import { FeedClockTime } from "../swarm-time";
import { uncommonRetiredReason } from "./roster-model";

export interface RetiredMemberRowProps {
  member: SwarmMember;
  onSelect: (member: SwarmMember) => void;
  onOpenConversation: (member: SwarmMember) => void;
}

export function RetiredMemberRow({
  member,
  onSelect,
  onOpenConversation,
}: RetiredMemberRowProps) {
  const reason = uncommonRetiredReason(member);
  const retiredIso = member.retiredAt ?? member.updatedAt;

  return (
    <div
      className="flex h-10 min-w-0 items-center gap-2 rounded-md px-2 text-muted-foreground transition-colors hover:bg-surface-2"
      data-member={member.name}
      data-retired="true"
      data-slot="swarm-retired-row"
    >
      <Tooltip>
        <TooltipTrigger
          render={
            <button
              aria-label={reason ? `${member.name}, ${reason}` : `${member.name}, retired`}
              className="flex h-10 min-w-0 flex-1 items-center gap-2.5 text-left outline-none focus-visible:shadow-focus-ring"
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
            size={24}
            state="idle"
            still
          />
          <span className="min-w-0 flex-[0_1_auto] truncate text-small-body text-muted-foreground">
            {member.name}
          </span>
          {reason ? (
            <span className="shrink-0 text-micro text-subtle">· {reason}</span>
          ) : null}
        </TooltipTrigger>
        <TooltipContent className="max-w-72 whitespace-normal" side="top">
          <div className="flex flex-col gap-0.5">
            <span className="font-medium text-fg-strong break-all">{member.name}</span>
            <span className="text-micro text-muted-foreground">{member.assignmentTitle}</span>
            {member.retiredReason ? (
              <span className="text-micro text-subtle">{member.retiredReason}</span>
            ) : null}
          </div>
        </TooltipContent>
      </Tooltip>

      <FeedClockTime className="shrink-0 text-micro text-subtle" iso={retiredIso} />

      {!member.sessionDeleted ? (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                aria-label={`Open conversation for ${member.name}`}
                className="text-subtle hover:text-fg"
                data-testid={`member-open-conversation-${member.name}`}
                onClick={() => onOpenConversation(member)}
                size="icon-xs"
                type="button"
                variant="quiet"
              />
            }
          >
            <ArrowUpRight aria-hidden="true" className="size-3.5" />
          </TooltipTrigger>
          <TooltipContent side="left">Open conversation</TooltipContent>
        </Tooltip>
      ) : (
        <span aria-hidden="true" className="size-6 shrink-0" />
      )}
    </div>
  );
}
