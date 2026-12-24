import { AgentAvatar } from "@compozy/ui";

import type { WorkState } from "../../../lib/team-run/types";
import { WORK_STATE_LOOK } from "../../../lib/team-run/work-state";

export interface MemberMarkProps {
  name: string;
  /** Omit it where only the identity matters. The mark then stays calm and has no label. */
  state?: WorkState;
  provider?: string;
  size?: number;
  className?: string;
}

/** The face of a member. The same face stands for it in every view. */
export function MemberMark({ name, state, provider, size = 24, className }: MemberMarkProps) {
  // The face has no pose for a state that this Web does not know.
  const look = state && state !== "unknown" ? WORK_STATE_LOOK[state] : undefined;
  return (
    <AgentAvatar
      // Without a state the mark only repeats the name next to it.
      aria-hidden={look ? undefined : "true"}
      appearance={{ avatar: "generated", seed: name }}
      className={className}
      label={name}
      provider={provider}
      quietIdle
      size={size}
      state={look?.avatar ?? "idle"}
    />
  );
}
