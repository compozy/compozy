/** The head of an agent: a library character, or the look that the agent has now. */
import type { CSSProperties } from "react";

import type { AgentAvatarState } from "@compozy/client-core/identity";

import { AgentAvatar, type AgentAvatarProps } from "../../components/custom/agent-avatar";
import type { AgentLook, HeadMood } from "../contract";
import "./avatar.css";
import { CharacterHead, type HeadGround } from "./character-head";

const STATE_OF_MOOD: Readonly<Record<HeadMood, AgentAvatarState>> = {
  awake: "unknown",
  working: "working",
  asks: "needs-you",
  problem: "failed",
  asleep: "paused",
};

export interface AgentHeadProps {
  look: AgentLook;
  mood?: HeadMood;
  size: number;
  /** `map` keeps the outline dark in each theme. */
  ground?: HeadGround;
  /** The Lucide sprite of an `icon` look. */
  spriteUrl?: AgentAvatarProps["spriteUrl"];
}

/** Only the head: no dot, no mark and no badge. */
export function AgentHead({ look, mood = "awake", size, ground, spriteUrl }: AgentHeadProps) {
  if (look.avatar === "character")
    return <CharacterHead ground={ground} look={look} mood={mood} size={size} />;
  return (
    <span
      aria-hidden="true"
      className="agent-head-now block shrink-0"
      data-ground={ground}
      style={{ height: size, width: size, "--head-line": `${size * 0.028}px` } as CSSProperties}
    >
      <AgentAvatar
        appearance={look}
        label=""
        size={size}
        spriteUrl={spriteUrl}
        state={STATE_OF_MOOD[mood]}
      />
    </span>
  );
}
