/**
 * The avatar of a session: the head of an agent, the same as on the map, or the mark of the
 * provider for every other session.
 */
import { KindIcon, cn, providerKindIconRegistry, type AgentAvatarState } from "@compozy/ui";
import { LookAvatar } from "@compozy/ui/agent-looks";

import { profileSpriteUrl } from "@/systems/profiles/lib/profile-identity";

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
/** The mark in its circle, as a share of the avatar. */
const MARK = 0.62;

export interface SessionAvatarProps {
  session: FleetSession;
  /** Its computer answers. */
  online: boolean;
  size: number;
  className?: string;
}

/** The words beside it name the session and its state, so a screen reader skips the picture. */
export function SessionAvatar({ session, online, size, className }: SessionAvatarProps) {
  if (!session.look) {
    const mark = { width: size * MARK, height: size * MARK };
    return (
      <span
        aria-hidden="true"
        className={cn(
          "grid shrink-0 place-items-center rounded-full bg-surface-2",
          !online && "opacity-60",
          className
        )}
        data-slot="session-avatar"
        style={{ width: size, height: size }}
      >
        <KindIcon kind={session.provider} registry={providerKindIconRegistry} style={mark} />
      </span>
    );
  }
  const paused = !online || session.alwaysOn?.pausedReason !== undefined;
  return (
    <LookAvatar
      aria-hidden="true"
      className={className}
      label={session.title}
      look={session.look}
      quietIdle
      size={size}
      spriteUrl={profileSpriteUrl}
      state={paused ? "paused" : STATE[session.state]}
    />
  );
}
