/** The avatar of an always-on agent in lists and heads: the same head as in its helmet. */
import type { AgentAvatarState } from "@compozy/ui";

import { profileSpriteUrl } from "@/systems/profiles/lib/profile-identity";

import { LookAvatar } from "../../agent-avatars-shared/library/avatar";
import type { FleetSession, FleetSessionState } from "../contract";

const STATE: Readonly<Record<FleetSessionState, AgentAvatarState>> = {
  working: "working",
  needs_you: "needs-you",
  waiting: "idle",
  done: "idle",
  failed: "failed",
  idle: "idle",
  asleep: "paused",
};

export interface SessionAvatarProps {
  session: FleetSession;
  online: boolean;
  size: number;
  className?: string;
}

/** The words beside it name the agent and its state, so a screen reader skips the picture. */
export function SessionAvatar({ session, online, size, className }: SessionAvatarProps) {
  if (!session.look) return null;
  const paused = !online || session.alwaysOn?.pausedReason !== undefined;
  return (
    <LookAvatar
      aria-hidden="true"
      className={className}
      label={session.title}
      look={session.look}
      quietIdle
      spriteUrl={profileSpriteUrl}
      size={size}
      state={paused ? "paused" : STATE[session.state]}
    />
  );
}
