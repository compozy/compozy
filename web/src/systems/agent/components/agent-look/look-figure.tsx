/** The agent in the chooser: its head on its body, or only its head when it has no body. */
import type { AgentAvatarAppearance } from "@compozy/client-core/identity";
import { AgentHead, MOOD_OF_STATE } from "@compozy/ui/agent-looks";

import { profileSpriteUrl } from "@/systems/profiles";

import { LazyAgentFigure } from "./body-lazy";
import { LOOK_POSES, type LookPose } from "./look-poses";

/** The share of the box that the head takes, alone and on a body. */
const HEAD_SHARE = { alone: 0.72, onBody: 0.5 };

export interface LookFigureProps {
  appearance: AgentAvatarAppearance;
  name: string;
  /** Only an always-on agent has a body. */
  alwaysOn: boolean;
  /** Side of the square box in pixels. */
  size: number;
  pose?: LookPose;
  /** Turns the quiet loops off. */
  still?: boolean;
}

export function LookFigure({
  appearance,
  name,
  alwaysOn,
  size,
  pose = LOOK_POSES[0]!,
  still = false,
}: LookFigureProps) {
  const share = alwaysOn ? HEAD_SHARE.onBody : HEAD_SHARE.alone;
  const head = (
    <span
      aria-hidden="true"
      className="grid shrink-0 place-items-center"
      style={{ height: size, width: size }}
    >
      <AgentHead
        look={appearance}
        mood={MOOD_OF_STATE[pose.state]}
        size={Math.round(size * share)}
        spriteUrl={profileSpriteUrl}
      />
    </span>
  );
  if (!alwaysOn) return head;
  return (
    <LazyAgentFigure
      appearance={appearance}
      head={head}
      light={pose.light}
      name={name}
      pose={pose.pose}
      size={size}
      still={still}
    />
  );
}
