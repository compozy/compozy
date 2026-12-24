import { cn } from "@compozy/ui";

import type { TeamMember } from "../../../lib/team-run/types";

export interface MemberLinkProps {
  member: Pick<TeamMember, "name" | "part">;
  onOpen: (name: string) => void;
  /** The shape and the focus of the area around the name. */
  className?: string;
}

/**
 * The name of a member. It opens the member view, and its press area fills the nearest `relative`
 * parent. A member without a view shows only its name. A long name wraps, so it is always complete.
 */
export function MemberLink({ member, onOpen, className }: MemberLinkProps) {
  if (!member.part) {
    return <span className="min-w-0 wrap-anywhere">{member.name}</span>;
  }
  return (
    <button
      className={cn(
        "min-w-0 rounded-xs wrap-anywhere text-left outline-none after:absolute after:inset-0 after:rounded-md focus-visible:after:shadow-focus-inset",
        className
      )}
      onClick={() => onOpen(member.name)}
      type="button"
    >
      {member.name}
    </button>
  );
}
