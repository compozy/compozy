/**
 * Truthful per-state member actions dropdown menu (`_uiux.md` §S9, US-022 AC-4).
 * Shows only operations valid for the member's current state:
 * - Open conversation (omitted when session was deleted)
 * - Message (live members only)
 * - Stop turn (only while `state === "working"`)
 * - Change model (live members only)
 * - Retire (live non-lead members only)
 */
import {
  ArrowUpRight,
  Cpu,
  MessageSquare,
  MoreHorizontal,
  Square,
  UserCheck,
} from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@compozy/ui";

import type { SwarmMember } from "../model";

export interface MemberActionHandlers {
  onOpenConversation: (member: SwarmMember) => void;
  onMessage: (member: SwarmMember) => void;
  onStopTurn: (member: SwarmMember) => void;
  onChangeModel: (member: SwarmMember) => void;
  onRetire: (member: SwarmMember) => void;
}

export interface MemberActionsMenuProps {
  member: SwarmMember;
  handlers: MemberActionHandlers;
  triggerLabel?: string;
}

export function MemberActionsMenu({
  member,
  handlers,
  triggerLabel,
}: MemberActionsMenuProps) {
  const canOpenConversation = !member.sessionDeleted;
  const isLive = !member.retired;
  const canStopTurn = isLive && member.state === "working";
  const canRetire = isLive && member.role !== "lead";

  if (!canOpenConversation && !isLive) return null;

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={triggerLabel ?? `Actions for ${member.name}`}
        data-testid={`member-actions-${member.name}`}
        onClick={event => event.stopPropagation()}
        render={<Button size="icon-xs" type="button" variant="quiet" />}
      >
        <MoreHorizontal aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-44">
        {canOpenConversation ? (
          <DropdownMenuItem onClick={() => handlers.onOpenConversation(member)}>
            <ArrowUpRight aria-hidden="true" className="size-3.5" />
            Open conversation
          </DropdownMenuItem>
        ) : null}

        {isLive ? (
          <DropdownMenuItem onClick={() => handlers.onMessage(member)}>
            <MessageSquare aria-hidden="true" className="size-3.5" />
            Message
          </DropdownMenuItem>
        ) : null}

        {canStopTurn ? (
          <DropdownMenuItem onClick={() => handlers.onStopTurn(member)}>
            <Square aria-hidden="true" className="size-3.5" />
            Stop turn
          </DropdownMenuItem>
        ) : null}

        {isLive ? (
          <DropdownMenuItem onClick={() => handlers.onChangeModel(member)}>
            <Cpu aria-hidden="true" className="size-3.5" />
            Change model
          </DropdownMenuItem>
        ) : null}

        {canRetire ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={() => handlers.onRetire(member)}
              variant="destructive"
            >
              <UserCheck aria-hidden="true" className="size-3.5" />
              Retire
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
